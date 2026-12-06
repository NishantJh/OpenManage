package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"
)

// Wireless meshing on a wired access point (plan pillar 7, C1d). Meshing (802.11s mesh
// point, or an AP interface with WDS) spends airtime on beacons and mesh peering and adds
// latency, which is wasted when the AP already has a cable to the router.
//
// The stored snapshot only shows that meshing is configured, not how the AP reaches the
// router, so the finding carries no promise. The Fix is offered but refuses unless a
// live read-only probe proves ALL of: the default route leaves through a wired path, the
// gateway's MAC is learned on a wired bridge port, and no mesh or WDS peer is connected
// through this AP (another AP may use it as its only link). Anything unclear: no fix.

// meshSections lists enabled wifi-iface sections that mesh: mode mesh, or AP with WDS.
func meshSections(cfg uciConfig) []string {
	var out []string
	for _, name := range sectionsOfType(cfg, "wireless", "wifi-iface") {
		p := "wireless." + name
		if dis, ok := uciBoolValue(cfg[p+".disabled"]); ok && dis {
			continue
		}
		wds, _ := uciBoolValue(cfg[p+".wds"])
		mode := cfg[p+".mode"]
		if mode == "mesh" || ((mode == "" || mode == "ap") && wds) {
			out = append(out, name)
		}
	}
	return out
}

// meshOffChange is the single setting that turns meshing off on one section: a mesh
// interface is disabled, WDS on an AP interface is set to 0. SSIDs and keys are untouched.
func meshOffChange(cfg uciConfig, section string) (key, value string, ok bool) {
	for _, s := range meshSections(cfg) {
		if s != section {
			continue
		}
		if cfg["wireless."+s+".mode"] == "mesh" {
			return "wireless." + s + ".disabled", "1", true
		}
		return "wireless." + s + ".wds", "0", true
	}
	return "", "", false
}

type meshUplink struct {
	DefaultDev, DefaultKind string
	GatewayPort, PortKind   string
	MeshPeers, WDSPeers     int
	MeshSeen, WDSSeen       bool // the count lines were present; a missing line is not "zero"
	Known                   bool
}

// meshProbeScript builds the read-only probe for a given sysfs net directory (a test
// points it at a fake tree). It prints "@@uplink" lines. A missing tool never counts as
// "no peers": the peer lines say "?" when iw cannot be read, which the parser treats as
// peers present. The gateway port is looked up with `bridge fdb`, then `brctl showmacs`
// (stock OpenWrt has neither by default); with neither, no gwport line is printed.
func meshProbeScript(sysfs string) string {
	return strings.ReplaceAll(`exec 2>/dev/null
SYS=@SYS@
cls() { if [ -d $SYS/$1/wireless ] || [ -e $SYS/$1/phy80211 ]; then echo wireless; elif [ -d $SYS/$1/bridge ]; then echo bridge; else echo wired; fi; }
echo @@uplink
set -- $(ip -4 route show default | awk '{for(i=1;i<NF;i++){if($i=="dev")d=$(i+1);if($i=="via")g=$(i+1)}if(d!=""){print d,g;exit}}')
d=$1; g=$2
if [ -n "$d" ]; then
echo "default $d $(cls $d)"
if [ -d $SYS/$d/bridge ] && [ -n "$g" ]; then
ping -c 1 -W 1 $g >/dev/null
m=$(ip neigh show $g dev $d | awk '{for(i=1;i<NF;i++)if($i=="lladdr"){print $(i+1);exit}}')
if [ -n "$m" ]; then
p=$(bridge fdb show br $d | awk -v m="$m" '$1==m && $0 !~ /self|permanent/ {for(i=1;i<NF;i++)if($i=="dev"){print $(i+1);exit}}')
if [ -z "$p" ]; then
pn=$(brctl showmacs $d | awk -v m="$m" 'tolower($2)==m && $3=="no" {print $1; exit}')
if [ -n "$pn" ]; then for q in $SYS/$d/brif/*; do [ "$(printf %d $(cat $q/port_no))" = "$pn" ] && p=${q##*/}; done; fi
fi
if [ -n "$p" ]; then echo "gwport $p $(cls $p)"; fi
fi
fi
fi
n=0; bad=0
ifs=$(iw dev) || bad=1
for i in $(echo "$ifs" | awk '$1=="Interface"{print $2}'); do
inf=$(iw dev $i info) || { bad=1; continue; }
if echo "$inf" | grep -q 'type mesh point'; then
dump=$(iw dev $i station dump) || { bad=1; continue; }
c=$(echo "$dump" | grep -c '^Station'); n=$((n+c))
fi
done
if [ $bad = 1 ]; then echo "meshpeers ?"; else echo "meshpeers $n"; fi
w=0; for f in $SYS/*.sta*; do [ -e "$f" ] && w=$((w+1)); done
echo "wdspeers $w"
true`, "@SYS@", sysfs)
}

var meshProbeCommand = meshProbeScript("/sys/class/net")

var meshProbeOperation = operation{
	Name: "mesh_uplink_probe", Label: "Mesh uplink probe", Class: operationRead,
	Roles: rolesAdmin, Timeout: healthCheckTimeout, OutputLimit: 2048,
	Audit: auditBestEffort, command: meshProbeCommand,
}

// parseMeshUplink reads the probe's "@@uplink" lines. Malformed lines are ignored, which
// can only make the proof weaker, never stronger.
func parseMeshUplink(lines []string) meshUplink {
	var u meshUplink
	validKind := func(k string) bool { return k == "wired" || k == "wireless" || k == "bridge" }
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) != 3 && !(len(f) == 2 && (f[0] == "meshpeers" || f[0] == "wdspeers")) {
			continue
		}
		switch f[0] {
		case "default":
			if uplinkNamePattern.MatchString(f[1]) && validKind(f[2]) {
				u.DefaultDev, u.DefaultKind, u.Known = f[1], f[2], true
			}
		case "gwport":
			if uplinkNamePattern.MatchString(f[1]) && validKind(f[2]) {
				u.GatewayPort, u.PortKind = f[1], f[2]
			}
		case "meshpeers", "wdspeers":
			n, err := strconv.Atoi(f[1])
			if err != nil || n < 0 {
				n = 1 << 20 // unreadable counts as "peers present"
			}
			if f[0] == "meshpeers" {
				u.MeshPeers, u.MeshSeen = n, true
			} else {
				u.WDSPeers, u.WDSSeen = n, true
			}
		}
	}
	return u
}

// meshUplinkProof says whether the AP is demonstrably cabled to the router and no other
// AP hangs off its mesh. The string is the plain-language reason when it is not.
func meshUplinkProof(u meshUplink) (bool, string) {
	if !u.Known {
		return false, "no default route was found, so the cable to the router could not be confirmed"
	}
	switch u.DefaultKind {
	case "wireless":
		return false, "this access point reaches the router over Wi-Fi (" + u.DefaultDev + "); its mesh is a real wireless link"
	case "bridge":
		if u.GatewayPort == "" {
			return false, "could not see which port the router is reached through; keeping mesh on to be safe"
		}
		if u.PortKind != "wired" {
			return false, "the router is reached through a wireless port (" + u.GatewayPort + "); its mesh is a real wireless link"
		}
	case "wired":
	default:
		return false, "the uplink could not be classified"
	}
	if !u.MeshSeen || !u.WDSSeen {
		return false, "could not count the access points linked to this one over mesh or WDS; keeping mesh on to be safe"
	}
	if u.MeshPeers > 0 || u.WDSPeers > 0 {
		return false, "other access points are connected to this one through mesh or WDS; turn meshing off only after each of them has its own cable"
	}
	return true, ""
}

// probeMeshUplink runs the read-only probe over a fresh verified SSH session.
func (a *app) probeMeshUplink(ctx context.Context, deviceID string) (meshUplink, bool) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return meshUplink{}, false
	}
	session, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		return meshUplink{}, false
	}
	defer session.Close()
	res := session.run(meshProbeOperation)
	if res.Status != "ok" {
		return meshUplink{}, false
	}
	u := parseMeshUplink(splitInventorySections(res.Output)["uplink"])
	a.ingestMeshUplink(ctx, ingestSourceRefresh, deviceID, u)
	return u, true
}

// meshOffInBatch reports whether any item turns meshing off on a section that is
// meshing now: a mesh interface disabled, or WDS cleared (or the interface disabled) on
// an AP interface with WDS. Every path that can write these goes through meshGate.
func meshOffInBatch(cfg uciConfig, items []configBatchItem) bool {
	meshing := map[string]bool{}
	for _, s := range meshSections(cfg) {
		meshing[s] = true
	}
	for _, it := range items {
		m := wirelessKeyPattern.FindStringSubmatch(it.Setting)
		if m == nil || !meshing[m[1]] {
			continue
		}
		on, ok := uciBoolValue(it.NewValue)
		switch m[2] {
		case "disabled":
			if ok && on {
				return true
			}
		case "wds":
			if ok && !on {
				return true
			}
		}
	}
	return false
}

// meshGate is the one safety check for writes that switch meshing off. It returns a
// non-zero HTTP status and a plain message unless the live probe proves the device is
// cabled to the router and nothing hangs off its mesh. Batches that do not touch mesh pass
// without a probe. probe returns false when the device could not be checked.
func meshGate(cfg uciConfig, items []configBatchItem, probe func() (meshUplink, bool)) (int, string) {
	if !meshOffInBatch(cfg, items) {
		return 0, ""
	}
	u, probed := probe()
	if !probed {
		return http.StatusBadGateway, "could not check how this device reaches the router, so meshing was left on"
	}
	if ok, why := meshUplinkProof(u); !ok {
		return http.StatusConflict, "meshing was left on: " + why
	}
	return 0, ""
}

// meshGateLive runs meshGate with a real device probe.
func (a *app) meshGateLive(ctx context.Context, deviceID string, cfg uciConfig, items []configBatchItem) (int, string) {
	return meshGate(cfg, items, func() (meshUplink, bool) { return a.probeMeshUplink(ctx, deviceID) })
}

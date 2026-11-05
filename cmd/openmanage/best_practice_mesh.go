package main

import (
	"context"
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
		if cfg[p+".mode"] == "mesh" || (cfg[p+".mode"] == "ap" && wds) {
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
	Known                   bool
}

const meshProbeCommand = `exec 2>/dev/null
cls() { if [ -d /sys/class/net/$1/wireless ] || [ -e /sys/class/net/$1/phy80211 ]; then echo wireless; elif [ -d /sys/class/net/$1/bridge ]; then echo bridge; else echo wired; fi; }
echo @@uplink
set -- $(ip -4 route show default | awk '{for(i=1;i<NF;i++){if($i=="dev")d=$(i+1);if($i=="via")g=$(i+1)}if(d!=""){print d,g;exit}}')
d=$1; g=$2
if [ -n "$d" ]; then
echo "default $d $(cls $d)"
if [ -d /sys/class/net/$d/bridge ] && [ -n "$g" ]; then
ping -c 1 -W 1 $g >/dev/null
m=$(ip neigh show $g dev $d | awk '{for(i=1;i<NF;i++)if($i=="lladdr"){print $(i+1);exit}}')
if [ -n "$m" ]; then
p=$(bridge fdb show br $d | awk -v m="$m" '$1==m && $0 !~ /self|permanent/ {for(i=1;i<NF;i++)if($i=="dev"){print $(i+1);exit}}')
if [ -n "$p" ]; then echo "gwport $p $(cls $p)"; fi
fi
fi
fi
n=0; for i in $(iw dev | awk '$1=="Interface"{print $2}'); do
if iw dev $i info | grep -q 'type mesh point'; then c=$(iw dev $i station dump | grep -c '^Station'); n=$((n+c)); fi
done
echo "meshpeers $n"
w=0; for f in /sys/class/net/*.sta*; do [ -e "$f" ] && w=$((w+1)); done
echo "wdspeers $w"
true`

var meshProbeOperation = operation{
	Name: "mesh_uplink_probe", Label: "Mesh uplink probe", Class: operationRead,
	Roles: []string{"admin"}, Timeout: healthCheckTimeout, OutputLimit: 2048,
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
				u.MeshPeers = n
			} else {
				u.WDSPeers = n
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
	return parseMeshUplink(splitInventorySections(res.Output)["uplink"]), true
}

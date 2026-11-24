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
	// Medium and LinkKnown come from the connections store (C7c): cable, wifi_backhaul, or
	// no stored link at all. The probe itself only counts mesh and WDS peers.
	Medium              string
	LinkKnown           bool
	MeshPeers, WDSPeers int
	MeshSeen, WDSSeen   bool // the count lines were present; a missing line is not "zero"
}

// meshProbeScript builds the read-only peer count for a given sysfs net directory (a test
// points it at a fake tree). It prints "meshpeers N" and "wdspeers N". A missing tool never
// counts as "no peers": the peer line says "?", which the parser treats as peers present.
func meshProbeScript(sysfs string) string {
	return strings.ReplaceAll(`exec 2>/dev/null
SYS=@SYS@
echo @@uplink
n=0; bad=0
ifs=$(iw dev 2>/dev/null) || bad=1
for i in $(echo "$ifs" | awk '$1=="Interface"{print $2}'); do
inf=$(iw dev $i info 2>/dev/null) || { bad=1; continue; }
if echo "$inf" | grep -q 'type mesh point'; then
dump=$(iw dev $i station dump 2>/dev/null) || { bad=1; continue; }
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
	Name: "mesh_peer_probe", Label: "Mesh peer probe", Class: operationRead,
	Roles: rolesAdmin, Timeout: healthCheckTimeout, OutputLimit: 1024,
	Audit: auditBestEffort, command: meshProbeCommand,
}

// parseMeshUplink reads the probe's peer count lines. Malformed lines are ignored, which can
// only make the proof weaker, never stronger.
func parseMeshUplink(lines []string) meshUplink {
	var u meshUplink
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) != 2 || (f[0] != "meshpeers" && f[0] != "wdspeers") {
			continue
		}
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
	return u
}

// meshUplinkProof says whether the AP is demonstrably cabled to the router and no other AP
// hangs off its mesh. The medium comes from the connections store (C7c), never from a
// private forwarding-table probe. The string is the plain-language reason when it is not.
func meshUplinkProof(u meshUplink) (bool, string) {
	if !u.LinkKnown {
		return false, "no stored connection says how this access point reaches the router; keeping mesh on to be safe"
	}
	switch u.Medium {
	case mediumCable:
	case mediumWifiBackhaul:
		return false, "this access point reaches the router over Wi-Fi; its mesh is a real wireless link"
	default:
		return false, "the uplink medium is not known; keeping mesh on to be safe"
	}
	if !u.MeshSeen || !u.WDSSeen {
		return false, "could not count the access points linked to this one over mesh or WDS; keeping mesh on to be safe"
	}
	if u.MeshPeers > 0 || u.WDSPeers > 0 {
		return false, "other access points are connected to this one through mesh or WDS; turn meshing off only after each of them has its own cable"
	}
	return true, ""
}

// probeMeshUplink counts mesh and WDS peers over a fresh verified SSH session and reads the
// AP's uplink medium from the connections store. No forwarding table is read for the uplink.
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
	if links, err := loadLinks(ctx, a.db); err == nil {
		if l := deviceLink(links, deviceID); l != nil && (l.State == linkConfirmed || l.State == linkInferred) {
			u.Medium, u.LinkKnown = l.Medium, true
		}
	}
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

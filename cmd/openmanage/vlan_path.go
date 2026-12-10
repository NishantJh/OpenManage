package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Tagged-path test, phase V3 (plan.md Section 10, docs/vlans.md). It writes a
// temporary VLAN interface on the router and one access point, pings across it with
// link-local addresses, then rolls both devices back. The 60 second rollback timer is
// armed on both devices before the first section is applied, so a stuck test, a lost
// server or a failed cleanup restores the old configuration by itself.
//
// The test never carries a real network: the VLAN id must be unused on every enrolled
// device and both sides only get 169.254.255.0/30 addresses. Existing VLANs and SSIDs are
// not touched. When a bridge has no bridge-vlan yet, the test turns filtering on for it
// and moves the device's address to <bridge>.1 for the duration, then restores both.

const (
	vlanPathBodyLimit    = 2 << 10
	vlanPathPreviewTTL   = 10 * time.Minute
	vlanPathRunBudget    = 3 * time.Minute
	vlanPathIface        = "omvtest"
	vlanPathVLAN1Section = "omvtest_vlan1"
	vlanPathRouterIP     = "169.254.255.1"
	vlanPathAPIP         = "169.254.255.2"
	vlanPathNetmask      = "255.255.255.252"
	vlanPathStaleAfter   = 4 * time.Minute
	// The router keeps its temporary VLAN longer than the AP so a slow AP apply and the
	// ping loop cannot race the router's rollback timer. The old equal 60 s timers made a
	// correct path fail when the AP took more than about 20 s to come back.
	vlanPathRouterRollbackSeconds = 2 * changeRollbackSeconds
	vlanPathAPRollbackSeconds     = changeRollbackSeconds + changeRollbackSeconds/2
	// The ping runs after the AP apply and is bounded by the router timer above. Keep a
	// margin for the management check and the explicit rollback.
	vlanPathPingWindow    = 40 * time.Second
	vlanPathPingGap       = 3 * time.Second
	vlanPathCleanupMargin = 30 * time.Second
	// At least this much ping time must remain after a slow AP apply; less than this is a
	// slow-device failure, not a VLAN failure.
	vlanPathMinimumPingWindow = 10 * time.Second
)

type vlanPathTest struct {
	ID             int64             `json:"id"`
	VLANID         int               `json:"vlan_id"`
	RouterDeviceID string            `json:"router_device_id"`
	RouterName     string            `json:"router_name"`
	APDeviceID     string            `json:"ap_device_id"`
	APName         string            `json:"ap_name"`
	RouterPort     string            `json:"router_port"`
	APPort         string            `json:"ap_port"`
	Status         string            `json:"status"` // previewed, running, passed, failed, blocked
	Cleanup        string            `json:"cleanup,omitempty"`
	Detail         string            `json:"detail,omitempty"`
	Findings       []vlanPlanFinding `json:"findings"`
	RouterChanges  []configChange    `json:"router_changes"`
	APChanges      []configChange    `json:"ap_changes"`
	CreatedAt      time.Time         `json:"created_at"`
	ExpiresAt      time.Time         `json:"expires_at"`
	StartedAt      *time.Time        `json:"started_at,omitempty"`
	FinishedAt     *time.Time        `json:"finished_at,omitempty"`
	routerDigest   string
	apDigest       string
}

type vlanPathPlan struct {
	VLANID int
	Router vlanPathDevicePlan
	AP     vlanPathDevicePlan
}

type vlanPathDevicePlan struct {
	DeviceID string
	Name     string
	Bridge   string
	Port     string
	IP       string
	Section  string
	Digest   string
	// VLAN1Ports is set when the device has no VLAN 1 yet (a fresh DSA bridge). The test
	// then adds it untagged/PVID on every bridge port, in the same rolled-back apply.
	VLAN1Ports string
	// TogglesFiltering is set when the device has no VLANs yet, so the test switches VLAN
	// filtering on (and off again on rollback) and moves the bare-bridge address to <bridge>.1.
	TogglesFiltering bool
	// MoveIfaces are the interfaces on the bare bridge. With filtering turned on they move
	// to <bridge>.1 for the test, or the device's own address stops answering.
	MoveIfaces []string
	// DHCPPins holds, per moved proto=dhcp interface, the MAC and client id to keep so the
	// DHCP server hands out the same address on <bridge>.1.
	DHCPPins map[string]map[string]string
	// RollbackSeconds is how long the device keeps the temporary configuration before it
	// restores the old one by itself if OpenManage stops.
	RollbackSeconds int
	Changes         []configChange
}

const vlanPathTestColumns = `id,vlan_id,router_device_id::text,ap_device_id::text,router_name,ap_name,
	router_port,ap_port,status,cleanup,detail,findings,router_changes,ap_changes,
	created_at,expires_at,started_at,finished_at,router_digest,ap_digest`

func scanVLANPathTest(row pgx.Row) (vlanPathTest, error) {
	var t vlanPathTest
	var findings, routerChanges, apChanges []byte
	err := row.Scan(&t.ID, &t.VLANID, &t.RouterDeviceID, &t.APDeviceID, &t.RouterName, &t.APName,
		&t.RouterPort, &t.APPort, &t.Status, &t.Cleanup, &t.Detail, &findings, &routerChanges, &apChanges,
		&t.CreatedAt, &t.ExpiresAt, &t.StartedAt, &t.FinishedAt, &t.routerDigest, &t.apDigest)
	if err != nil {
		return t, err
	}
	if json.Unmarshal(findings, &t.Findings) != nil {
		t.Findings = []vlanPlanFinding{}
	}
	if json.Unmarshal(routerChanges, &t.RouterChanges) != nil {
		t.RouterChanges = []configChange{}
	}
	if json.Unmarshal(apChanges, &t.APChanges) != nil {
		t.APChanges = []configChange{}
	}
	return t, nil
}

// uciPackageDigest is a stable, secret-free hash of one package's paths and values. It
// detects a device config change between preview and run without returning any value.
func uciPackageDigest(cfg uciConfig, pkg string) string {
	h := sha256.New()
	var keys []string
	prefix := pkg + "."
	for path := range cfg {
		if strings.HasPrefix(path, prefix) {
			keys = append(keys, path)
		}
	}
	sort.Strings(keys)
	for _, path := range keys {
		h.Write([]byte(path))
		h.Write([]byte{0})
		h.Write([]byte(cfg[path]))
		h.Write([]byte{1})
	}
	return hex.EncodeToString(h.Sum(nil))
}

type vlanPathRequest struct {
	VLANID *int   `json:"vlan_id"`
	APID   string `json:"ap_device_id,omitempty"`
}

// vlanPathRunRequest is the optional body of the run call. A device with no bridge-vlan
// sections has VLAN filtering off; the test turns it on and later off again, and each switch
// moves the address to <bridge>.1 for a few seconds each way. The run is refused without this opt-in.
type vlanPathRunRequest struct {
	AcceptLANDrop bool `json:"accept_lan_drop"`
}

// buildVLANPathPreview reads the live inputs and prepares the temporary changes. The
// returned message is a user-safe request error. A blocked preview has Status "blocked"
// and findings, and is never stored or runnable.
func buildVLANPathPreview(devices []vlanPlanInput, vlanID int, apID string, now time.Time) (vlanPathTest, vlanPathPlan, string) {
	t := vlanPathTest{
		VLANID: vlanID, Status: "previewed", Findings: []vlanPlanFinding{},
		RouterChanges: []configChange{}, APChanges: []configChange{}, CreatedAt: now, ExpiresAt: now.Add(vlanPathPreviewTTL),
	}
	var plan vlanPathPlan
	add := func(sev, code, id, name, text string) {
		t.Findings = append(t.Findings, vlanPlanFinding{Severity: sev, Code: code, DeviceID: id, DeviceName: name, Text: text})
	}
	if !validVLANID(vlanID) {
		return t, plan, "vlan_id must be between 1 and 4094"
	}

	v1 := make([]vlanDeviceInput, len(devices))
	for i := range devices {
		v1[i] = vlanDeviceInput{
			ID: devices[i].ID, Name: devices[i].Name, Address: devices[i].Address, Role: devices[i].Role,
			MAC:       devices[i].MAC,
			Reachable: devices[i].Reachable, Reason: devices[i].Reason, Obs: devices[i].Obs, Cfg: devices[i].Net,
		}
	}
	top := buildVLANTopology(v1, now)
	status := map[string]vlanTopologyDevice{}
	for _, d := range top.Devices {
		status[d.DeviceID] = d
	}
	var router *vlanPlanInput
	var aps []*vlanPlanInput
	for i := range devices {
		d := &devices[i]
		switch d.Role {
		case "router":
			if router == nil {
				router = d
			} else {
				add("blocker", "multiple_routers", d.ID, d.Name, "More than one device is marked as the router.")
			}
		case "access_point":
			aps = append(aps, d)
		}
	}
	if router == nil {
		add("blocker", "no_router", "", "", "No device is marked as the router.")
	}
	if router != nil && status[router.ID].Status != "ready" {
		add("blocker", "router_"+status[router.ID].Status, router.ID, router.Name, status[router.ID].Reason)
	}
	if router == nil || hasBlocker(t.Findings) {
		t.Status = "blocked"
		return t, plan, ""
	}

	macByAddress := vlanAddressMACs(devices)
	routerMAC := macByAddress[router.Address]
	// Choose the requested AP, or the first wired AP in name order.
	sort.SliceStable(aps, func(i, j int) bool { return aps[i].Name < aps[j].Name })
	var ap *vlanPlanInput
	var routerPort, apPort string
	for _, candidate := range aps {
		if apID != "" && candidate.ID != apID {
			continue
		}
		if status[candidate.ID].Status != "ready" {
			if apID != "" {
				add("blocker", "ap_"+status[candidate.ID].Status, candidate.ID, candidate.Name, status[candidate.ID].Reason)
			}
			continue
		}
		apMAC := macByAddress[candidate.Address]
		if apMAC == "" || routerMAC == "" {
			continue
		}
		rp, okRouter := router.Obs.FDB[apMAC]
		u, okAP := candidate.Obs.FDB[routerMAC]
		if !okRouter || !okAP || router.Obs.Kinds[rp] == "wifi" || candidate.Obs.Kinds[u] == "wifi" {
			continue
		}
		ap, routerPort, apPort = candidate, rp, u
		break
	}
	if ap == nil {
		if apID != "" {
			add("blocker", "ap_not_found", apID, "", "The selected access point has no wired path to the router.")
		} else {
			add("blocker", "no_wired_ap", router.ID, router.Name, "No wired access point was found for the path test.")
		}
		t.Status = "blocked"
		return t, plan, ""
	}
	t.RouterDeviceID, t.RouterName, t.RouterPort = router.ID, router.Name, routerPort
	t.APDeviceID, t.APName, t.APPort = ap.ID, ap.Name, apPort

	// The id must be unused everywhere, and both bridges need a complete VLAN 1, because
	// the test turns on VLAN filtering and must not change management.
	for i := range devices {
		if deviceHasVLAN(devices[i].Net, vlanID) {
			add("blocker", "vlan_in_use", devices[i].ID, devices[i].Name, fmt.Sprintf("VLAN %d already exists on this device. The path test must run before the VLAN is applied; to test again, undo the VLAN first or pick an unused id.", vlanID))
		}
	}
	routerVLAN1, routerOK := vlanPathVLAN1(router.Cfg, router.Net, router.Obs)
	if !routerOK {
		add("blocker", "router_vlan1", router.ID, router.Name, vlanPathVLAN1Blocker(router.Net, "the router"))
	}
	apVLAN1, apOK := vlanPathVLAN1(ap.Cfg, ap.Net, ap.Obs)
	if !apOK {
		add("blocker", "ap_vlan1", ap.ID, ap.Name, vlanPathVLAN1Blocker(ap.Net, "this access point"))
	}
	routerSection, apSection := "omvtest_"+strconv.Itoa(vlanID), "omvtest_"+strconv.Itoa(vlanID)
	if router.Net.Bridge == "" || ap.Net.Bridge == "" {
		add("blocker", "no_bridge", "", "", "A LAN bridge is missing on the router or the access point.")
	}
	if sectionExists(router.Cfg, "network", vlanPathIface) || sectionExists(router.Cfg, "network", routerSection) || sectionExists(router.Cfg, "network", vlanPathVLAN1Section) ||
		sectionExists(router.Cfg, "firewall", "omvtest_zone") {
		add("blocker", "temp_section", router.ID, router.Name, "A temporary test section already exists on the router. Remove it or wait for the rollback.")
	}
	if sectionExists(ap.Cfg, "network", vlanPathIface) || sectionExists(ap.Cfg, "network", apSection) || sectionExists(ap.Cfg, "network", vlanPathVLAN1Section) ||
		sectionExists(ap.Cfg, "firewall", "omvtest_zone") {
		add("blocker", "temp_section", ap.ID, ap.Name, "A temporary test section already exists on this access point. Remove it or wait for the rollback.")
	}
	if !vlanPortModesCompatible(router.Net) || !vlanPortModesCompatible(ap.Net) {
		add("blocker", "switch_mode", "", "", "VLAN filtering is not available on this pair.")
	}
	if hasBlocker(t.Findings) {
		t.Status = "blocked"
		return t, plan, ""
	}

	plan = vlanPathPlan{VLANID: vlanID}
	plan.Router = vlanPathDevicePlan{
		DeviceID: router.ID, Name: router.Name, Bridge: router.Net.Bridge, Port: routerPort,
		IP: vlanPathRouterIP, Section: routerSection, VLAN1Ports: routerVLAN1, Digest: uciPackageDigest(router.Cfg, "network"),
		RollbackSeconds: vlanPathRouterRollbackSeconds,
	}
	plan.AP = vlanPathDevicePlan{
		DeviceID: ap.ID, Name: ap.Name, Bridge: ap.Net.Bridge, Port: apPort,
		IP: vlanPathAPIP, Section: apSection, VLAN1Ports: apVLAN1, Digest: uciPackageDigest(ap.Cfg, "network"),
		RollbackSeconds: vlanPathAPRollbackSeconds,
	}
	plan.Router.TogglesFiltering = !bridgeFilters(router.Net)
	plan.AP.TogglesFiltering = !bridgeFilters(ap.Net)
	if plan.Router.TogglesFiltering {
		plan.Router.MoveIfaces = bareBridgeInterfaces(router.Cfg, plan.Router.Bridge)
	}
	if plan.AP.TogglesFiltering {
		plan.AP.MoveIfaces = bareBridgeInterfaces(ap.Cfg, plan.AP.Bridge)
	}
	for _, d := range []struct {
		id, name string
		cfg      uciConfig
		moved    []string
		reserved bool
	}{{router.ID, router.Name, router.Cfg, plan.Router.MoveIfaces, router.Reserved}, {ap.ID, ap.Name, ap.Cfg, plan.AP.MoveIfaces, ap.Reserved}} {
		if !d.reserved && vlanPathDUIDInterface(d.cfg, d.moved) != "" {
			add("blocker", "dhcp_duid", d.id, d.name, "This device gets its address by DHCP and sends a DUID client id that changes when its address moves to the new bridge device, so the DHCP server would hand out another address. Give the device a fixed address (a reservation on the DHCP server or a static address on the device) and run the test again.")
		}
	}
	if hasBlocker(t.Findings) {
		t.Status = "blocked"
		return t, plan, ""
	}
	plan.Router.DHCPPins = vlanPathDHCPPins(router.Cfg, plan.Router.MoveIfaces, router.MAC)
	plan.AP.DHCPPins = vlanPathDHCPPins(ap.Cfg, plan.AP.MoveIfaces, ap.MAC)
	for _, d := range []struct {
		id, name string
		on       bool
		reserved bool
	}{{router.ID, router.Name, plan.Router.TogglesFiltering, router.Reserved}, {ap.ID, ap.Name, plan.AP.TogglesFiltering, ap.Reserved}} {
		if d.on {
			lease := "a device that gets its address by DHCP keeps its lease because its MAC and client id are pinned"
			if d.reserved {
				lease = "the DHCP reservation keeps its lease"
			}
			add("warning", "lan_drop", d.id, d.name, d.name+": VLAN filtering is off on this device. The test turns it on and moves the device's address from its bare bridge to <bridge>.1 (same address; "+lease+"), and puts both back at rollback. The address does not answer for a few seconds each time. Run it only when that is acceptable.")
		}
	}
	plan.Router.Changes = tempVLANChanges(router.Cfg, plan.Router, vlanID)
	plan.AP.Changes = tempVLANChanges(ap.Cfg, plan.AP, vlanID)
	t.RouterChanges, t.APChanges = plan.Router.Changes, plan.AP.Changes
	add("note", "temporary", "", "", "Temporary only: both devices roll back within 60 seconds, even if OpenManage stops mid-test.")
	add("note", "ping", "", "", "The router pings 169.254.255.2 over the test VLAN. Only the tagged path is tested; no real network uses this VLAN.")

	// Store the digest in the response through a transient field is unnecessary; the
	// preview row carries it. Keep the response free of internal hashes.
	return t, plan, ""
}

// vlanPathVLAN1Blocker explains why the path test cannot run on a device. The common
// "VLAN 1 is incomplete" case is misleading when VLAN 1 is fine but the device's address
// still sits on the bare bridge while another VLAN already filters there: nothing in the
// test can repair that shape, and the address would be cut the moment the test toggles.
func vlanPathVLAN1Blocker(net networkConfigInfo, who string) string {
	if bridgeFilters(net) {
		for _, n := range net.Networks {
			if n.Device == net.Bridge && n.Proto != "none" && !n.Disabled {
				return fmt.Sprintf("The address of %s is on %s without a VLAN while another VLAN already filters it; it stops answering. Move %q to %s.1 first.", who, net.Bridge, n.Name, net.Bridge)
			}
		}
	}
	return "VLAN 1 is incomplete on " + who + "; finish the plan first."
}

// vlan1Ready reports whether VLAN 1 exists as untagged/PVID on every bridge port.
func vlan1Ready(cfg uciConfig, netInfo networkConfigInfo) bool {
	if len(netInfo.BridgePorts) == 0 {
		return false
	}
	return checkManagementVLAN(netInfo) == ""
}

// vlanPathLiveMembers lists the kernel's members of the bridge (wired ports, Wi-Fi
// interfaces) that the config does not name. Turning on VLAN filtering strips untagged
// traffic from any member without VLAN 1, so each of them must be in the VLAN 1 section.
func vlanPathLiveMembers(netInfo networkConfigInfo, obs vlanObservation) []string {
	var out []string
	for name, bridge := range obs.MemberBridge {
		if bridge == netInfo.Bridge && name != netInfo.Bridge && !strings.Contains(name, ".") {
			out = append(out, name)
		}
	}
	return uniqueSorted(out)
}

// vlanPathVLAN1 returns the VLAN 1 port list the test must add so that every bridge member,
// configured or live, stays untagged/PVID once filtering is on. It is empty when VLAN 1
// already covers them all. ok is false when VLAN 1 exists but is incomplete: the test never
// edits an existing section, it only adds one.
func vlanPathVLAN1(cfg uciConfig, netInfo networkConfigInfo, obs vlanObservation) (ports string, ok bool) {
	if netInfo.Bridge == "" || len(netInfo.BridgePorts) == 0 {
		return "", false
	}
	ready := vlan1Ready(cfg, netInfo)
	if !ready {
		for _, sec := range uciSections(cfg, "network", "bridge-vlan") {
			if cfg["network."+sec+".vlan"] == "1" && cfg["network."+sec+".device"] == netInfo.Bridge {
				return "", false
			}
		}
	}
	covered := map[string]bool{}
	if ready {
		for _, v := range netInfo.VLANs {
			if v.ID == 1 && vlanOnBridge(v, netInfo.Bridge) {
				for _, p := range v.Ports {
					if !p.Tagged && p.PVID {
						covered[p.Port] = true
					}
				}
			}
		}
	}
	want := uniqueSorted(append(append([]string(nil), netInfo.BridgePorts...), vlanPathLiveMembers(netInfo, obs)...))
	tokens := make([]string, 0, len(want))
	for _, port := range want {
		if !covered[port] {
			tokens = append(tokens, port+":u*")
		}
	}
	if len(tokens) == 0 {
		return "", true
	}
	ports = strings.Join(tokens, "\n")
	after := cloneUCI(cfg)
	addSection(after, "network", vlanPathVLAN1Section, "bridge-vlan", map[string]string{
		"device": netInfo.Bridge, "vlan": "1", "ports": ports,
	})
	return ports, true
}

// vlanPortModesCompatible is a placeholder for hardware that cannot filter VLANs. The
// real proof is the ping; DSA and plain bridges are accepted, swconfig is refused by the
// readiness check before this point.
func vlanPortModesCompatible(netInfo networkConfigInfo) bool {
	return netInfo.Bridge != "" && !netInfo.Swconfig && len(netInfo.BridgePorts) > 0
}

// vlanPathDHCPPins returns the MAC and client id to pin on each moved interface that gets
// its address by DHCP. Without it the new <bridge>.1 device asks as a new client and the
// server may offer another address, so the test would ping a dead address.
func vlanPathMoveValues(d vlanPathDevicePlan, sec string) map[string]any {
	vals := map[string]any{"device": d.Bridge + ".1"}
	for k, v := range d.DHCPPins[sec] {
		vals[k] = v
	}
	return vals
}

// vlanPathDUIDInterface returns the first moved proto=dhcp interface that sends a DUID
// client id (default DUID set, no explicit clientid). Its IAID follows the network device,
// so the id changes on a move and cannot be pinned without knowing the IAID.
func vlanPathDUIDInterface(cfg uciConfig, moved []string) string {
	if cfg["network.globals.dhcp_default_duid"] == "" {
		return ""
	}
	for _, sec := range moved {
		if cfg["network."+sec+".proto"] == "dhcp" && cfg["network."+sec+".clientid"] == "" {
			return sec
		}
	}
	return ""
}

func vlanPathDHCPPins(cfg uciConfig, moved []string, mac string) map[string]map[string]string {
	mac = strings.ToLower(strings.TrimSpace(mac))
	if _, err := net.ParseMAC(mac); err != nil {
		return nil
	}
	out := map[string]map[string]string{}
	for _, sec := range moved {
		if cfg["network."+sec+".proto"] != "dhcp" {
			continue
		}
		pin := map[string]string{}
		if cfg["network."+sec+".macaddr"] == "" {
			pin["macaddr"] = mac
		}
		// A DUID client has no pinnable id; its MAC reservation on the server (Reserved) keeps the lease.
		if cfg["network."+sec+".clientid"] == "" && cfg["network.globals.dhcp_default_duid"] == "" {
			pin["clientid"] = "01" + strings.ReplaceAll(mac, ":", "")
		}
		if len(pin) > 0 {
			out[sec] = pin
		}
	}
	return out
}

func tempVLANChanges(cfg uciConfig, d vlanPathDevicePlan, vlanID int) []configChange {
	after := cloneUCI(cfg)
	if d.VLAN1Ports != "" {
		addSection(after, "network", vlanPathVLAN1Section, "bridge-vlan", map[string]string{
			"device": d.Bridge, "vlan": "1", "ports": d.VLAN1Ports,
		})
	}
	addSection(after, "network", d.Section, "bridge-vlan", map[string]string{
		"device": d.Bridge, "vlan": strconv.Itoa(vlanID), "ports": d.Port + ":t",
	})
	if d.TogglesFiltering {
		for _, sec := range d.MoveIfaces {
			after["network."+sec+".device"] = d.Bridge + ".1"
			for k, v := range d.DHCPPins[sec] {
				after["network."+sec+"."+k] = v
			}
		}
	}
	addSection(after, "network", vlanPathIface, "interface", map[string]string{
		"proto": "static", "device": d.Bridge + "." + strconv.Itoa(vlanID),
		"ipaddr": d.IP, "netmask": vlanPathNetmask,
	})
	// Allow the ping to reach the router/AP itself while the test interface exists. The
	// zone carries only the test interface and is removed with the same rollback.
	addSection(after, "firewall", "omvtest_zone", "zone", map[string]string{
		"name": "omvtest", "input": "ACCEPT", "output": "ACCEPT", "forward": "REJECT", "network": vlanPathIface,
	})
	return diffUCI(cfg, after)
}

// vlanAddressMACs maps each enrolled device's address to its stored MAC (device_facts, C9). No
// ARP table is read here.
func vlanAddressMACs(devices []vlanPlanInput) map[string]string {
	out := map[string]string{}
	for _, d := range devices {
		if d.MAC != "" {
			out[d.Address] = d.MAC
		}
	}
	return out
}

// previewVLANPathTest serves POST /api/network/vlan-path-tests/preview.
func (a *app) previewVLANPathTest(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation}) {
		return
	}
	if !a.requireRouter(w, r, "preview_vlan_path_test") {
		return
	}
	var in vlanPathRequest
	if err := decodeJSONBody(w, r, vlanPathBodyLimit, &in); err != nil || in.VLANID == nil {
		writeError(w, http.StatusBadRequest, "invalid path test request")
		return
	}
	devices, status, msg := a.loadVLANPlanInputs(r.Context())
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), vlanPlanTimeout)
	defer cancel()
	devices = a.readVLANPlanDevices(ctx, devices)
	test, plan, msg := buildVLANPathPreview(devices, *in.VLANID, in.APID, time.Now().UTC())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if test.Status == "blocked" {
		writeJSON(w, http.StatusOK, test)
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	findings, _ := json.Marshal(test.Findings)
	routerChanges, _ := json.Marshal(test.RouterChanges)
	apChanges, _ := json.Marshal(test.APChanges)
	var id int64
	err := a.db.QueryRow(r.Context(), `INSERT INTO vlan_path_tests
		(vlan_id,router_device_id,ap_device_id,router_name,ap_name,router_port,ap_port,router_digest,ap_digest,
		 status,findings,router_changes,ap_changes,created_by,expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'previewed',$10,$11,$12,$13,$14) RETURNING id`,
		test.VLANID, test.RouterDeviceID, test.APDeviceID, test.RouterName, test.APName, test.RouterPort, test.APPort,
		plan.Router.Digest, plan.AP.Digest, string(findings), string(routerChanges), string(apChanges), user.ID, test.ExpiresAt).Scan(&id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the path test preview")
		return
	}
	test.ID = id
	writeJSON(w, http.StatusOK, test)
}

// runVLANPathTest serves POST /api/network/vlan-path-tests/{id}/run.
func (a *app) runVLANPathTest(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "run_v_l_a_n_path_test") {
		return
	}
	if !a.requireRouter(w, r, "run_vlan_path_test") {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid test id")
		return
	}
	stored, err := scanVLANPathTest(a.db.QueryRow(r.Context(), `SELECT `+vlanPathTestColumns+` FROM vlan_path_tests WHERE id=$1`, id))
	if err == pgx.ErrNoRows {
		writeError(w, http.StatusNotFound, "path test not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the path test")
		return
	}
	if stored.Status != "previewed" {
		writeError(w, http.StatusConflict, "this test is not a fresh preview")
		return
	}
	if time.Now().After(stored.ExpiresAt) {
		writeError(w, http.StatusConflict, "this preview expired; preview the path test again")
		return
	}
	devices, status, msg := a.loadVLANPlanInputs(r.Context())
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), vlanPlanTimeout)
	devices = a.readVLANPlanDevices(ctx, devices)
	cancel()
	_, plan, msg := buildVLANPathPreview(devices, stored.VLANID, stored.APDeviceID, time.Now().UTC())
	if msg != "" || plan.Router.DeviceID == "" {
		writeError(w, http.StatusConflict, "the devices changed since the preview; preview again")
		return
	}
	if plan.Router.DeviceID != stored.RouterDeviceID || plan.AP.DeviceID != stored.APDeviceID {
		writeError(w, http.StatusConflict, "the router or access point changed since the preview; preview again")
		return
	}
	if plan.Router.Digest != stored.routerDigest || plan.AP.Digest != stored.apDigest {
		writeError(w, http.StatusConflict, "a device config changed since the preview; preview again")
		return
	}
	if plan.Router.TogglesFiltering || plan.AP.TogglesFiltering {
		var in vlanPathRunRequest
		if raw, err := io.ReadAll(io.LimitReader(r.Body, vlanPathBodyLimit)); err == nil && len(raw) > 0 {
			_ = json.Unmarshal(raw, &in)
		}
		if !in.AcceptLANDrop {
			writeError(w, http.StatusConflict, "this test turns VLAN filtering on and off, and moves the device address to <bridge>.1; the address does not answer for a few seconds each time. Confirm that first")
			return
		}
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the path test")
		return
	}
	defer tx.Rollback(r.Context())
	// Lock both device rows in a stable order, then check for any write already running on
	// either device. Router applies, AP applies and Wi-Fi mappings take the same lock, so a
	// path test cannot stage its temporary VLAN under another change.
	lockIDs := []string{plan.Router.DeviceID, plan.AP.DeviceID}
	sort.Strings(lockIDs)
	for _, id := range lockIDs {
		if msg, err := claimDevice(r.Context(), tx, id, nil); err != nil {
			writeError(w, http.StatusInternalServerError, "could not start the path test")
			return
		} else if msg != "" {
			writeError(w, http.StatusConflict, msg)
			return
		}
	}
	var running int
	if err := tx.QueryRow(r.Context(), `SELECT COUNT(*) FROM vlan_path_tests WHERE status='running'`).Scan(&running); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the path test")
		return
	}
	if running > 0 {
		writeError(w, http.StatusConflict, "another path test is running")
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE vlan_path_tests SET status='running', started_at=NOW(), finished_at=NULL, detail='' WHERE id=$1`, id); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "another path test is running")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not start the path test")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "vlan.path_test", "device", plan.Router.DeviceID,
		map[string]any{"test_id": id, "vlan_id": stored.VLANID, "ap_device_id": plan.AP.DeviceID, "phase": "start"}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the path test")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the path test")
		return
	}
	stored.Status = "running"
	started := time.Now().UTC()
	stored.StartedAt = &started
	go func() {
		runCtx, cancel := context.WithTimeout(context.Background(), vlanPathRunBudget)
		defer cancel()
		unlock := a.vlanPathLocks.lock(plan.Router.DeviceID)
		defer unlock()
		status, detail, cleanup := a.vlanPathRun(runCtx, plan, user.ID)
		a.finishVLANPathTest(id, status, detail, cleanup, user.ID)
	}()
	writeJSON(w, http.StatusAccepted, stored)
}

// vlanPathRun is the device-side runner. Tests replace it.
func (a *app) vlanPathRun(ctx context.Context, plan vlanPathPlan, userID string) (status, detail, cleanup string) {
	if a.vlanPathDeps != nil {
		return a.vlanPathDeps(ctx, plan, userID)
	}
	return a.runVLANPathDevices(ctx, plan, userID)
}

func (a *app) finishVLANPathTest(id int64, status, detail, cleanup, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a.finishRun(ctx, fmt.Sprintf("vlan path test %d", id), func(ctx context.Context, q runResultExec) error {
		_, err := q.Exec(ctx, `UPDATE vlan_path_tests SET status=$2, detail=$3, cleanup=$4, finished_at=NOW() WHERE id=$1`,
			id, status, detail, cleanup)
		return err
	}, func(ctx context.Context, tx pgx.Tx) error {
		return insertAuditEvent(ctx, tx, userID, "vlan.path_test", "device", "",
			map[string]any{"test_id": id, "phase": "finish", "result": status, "cleanup": cleanup})
	})
}

// listVLANPathTests serves GET /api/network/vlan-path-tests.
func (a *app) listVLANPathTests(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_v_l_a_n_path_tests") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+vlanPathTestColumns+` FROM vlan_path_tests ORDER BY id DESC LIMIT 20`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load path tests")
		return
	}
	defer rows.Close()
	out := []vlanPathTest{}
	for rows.Next() {
		t, err := scanVLANPathTest(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read path tests")
			return
		}
		out = append(out, t)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read path tests")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// runVLANPathDevices applies the temporary sections, pings across and rolls both devices
// back. Status is passed/failed; cleanup is verified or timer.
func (a *app) runVLANPathDevices(ctx context.Context, plan vlanPathPlan, userID string) (status, detail, cleanup string) {
	routerStart := time.Now()
	routerHandle, msg := a.applyVLANPathDevice(ctx, plan.Router, plan.VLANID, userID)
	if msg != "" {
		return "failed", msg, ""
	}
	apHandle, msg := a.applyVLANPathDevice(ctx, plan.AP, plan.VLANID, userID)
	if msg != "" {
		if rollbackVLANPathDevice(routerHandle) {
			return "failed", msg, "verified"
		}
		return "failed", msg + "; the router rollback timer will clean up", "timer"
	}
	// Both handles exist from here on, so every exit rolls both devices back.
	rollbackAll := func() string {
		apOK := rollbackVLANPathDevice(apHandle)
		routerOK := rollbackVLANPathDevice(routerHandle)
		if !apOK || !routerOK {
			return "timer"
		}
		if !a.vlanPathClean(context.Background(), plan) {
			return "timer"
		}
		return "verified"
	}
	routerExpiry := routerStart.Add(time.Duration(vlanPathRouterRollbackSeconds) * time.Second)

	// The ping window starts after the AP apply, but it must never run past the router's
	// rollback timer. routerStart is taken before the router apply, so this deadline is
	// conservative; the margin covers the management check and the explicit rollback. A
	// slow AP previously let the router revert mid-test, which looked like a VLAN failure.
	deadline := vlanPathPingDeadline(time.Now(), routerStart)
	if !time.Now().Add(vlanPathMinimumPingWindow).Before(deadline) {
		return "failed", "the access point apply took longer than the router's temporary VLAN window; retry when the device is idle", rollbackAll()
	}

	// The test turns on VLAN filtering. The management check runs after the ping window, once
	// netifd has settled: a switch that drops VLAN 1 must fail here even when the test VLAN
	// itself carries traffic.
	//
	// Reconnect for each attempt: netifd and the Wi-Fi driver can take 20 seconds or more to
	// rebuild the bridge.
	pinged, lastPing := false, ""
	for first := true; !pinged && ctx.Err() == nil && (first || time.Now().Before(deadline)); first = false {
		if !first {
			time.Sleep(vlanPathPingGap)
		}
		target, err := a.loadDeviceTarget(ctx, plan.Router.DeviceID)
		if err != nil {
			lastPing = "could not load the router credential"
			continue
		}
		session, err := openDeviceSession(ctx, target, changeStepTimeout)
		if err != nil {
			lastPing = "router SSH not reachable yet"
			continue
		}
		res := session.runReadInput(vlanPathPingOperation, map[string]string{"address": plan.AP.IP})
		session.Close()
		if res.Status == "ok" {
			pinged = true
		} else {
			lastPing = firstNonEmpty(res.Error, "ping failed") + ": " + truncate(res.Output, 200)
		}
	}
	if !time.Now().Before(routerExpiry) {
		// The timer may already have restored the router; never report a switch fault or a
		// management pass from a test that outlived its window.
		return "failed", "the router's temporary VLAN window ran out before the test finished; retry when the devices are idle", rollbackAll()
	}
	if ctx.Err() != nil {
		return "failed", "the path test ran out of time before the management check; the device rollback timers will clean up", rollbackAll()
	}
	mgmtCtx, mgmtCancel := context.WithDeadline(ctx, routerExpiry)
	lost, why := a.vlanPathManagementLost(mgmtCtx, plan)
	mgmtCancel()
	if lost != "" {
		message := fmt.Sprintf("the management address of %s stopped answering during the test", lost)
		if why != "" {
			message = fmt.Sprintf("the management address of %s could not be checked: %s", lost, why)
		} else {
			if plan.Router.TogglesFiltering || plan.AP.TogglesFiltering {
				message += "; the test moved the device address to the VLAN 1 interface, so check that first (a rollback restores it), then " + vlanPathSwitchHint(plan)
			} else {
				message += "; " + vlanPathSwitchHint(plan)
			}
		}
		return "failed", message, rollbackAll()
	}
	if !pinged {
		// Read the evidence while the temporary configuration still exists.
		evidence := a.vlanPathEvidence(ctx, plan, lastPing)
		return "failed", fmt.Sprintf("no traffic over VLAN %d; %s\n%s", plan.VLANID, vlanPathSwitchHint(plan), evidence), rollbackAll()
	}
	cleanup = rollbackAll()
	detail = fmt.Sprintf("VLAN %d works between %s and %s; the temporary configuration was removed", plan.VLANID, plan.Router.Name, plan.AP.Name)
	if cleanup == "timer" {
		detail += "; a device rollback timer will finish the cleanup within two minutes"
	}
	return "passed", detail, cleanup
}

// vlanPathPingDeadline clamps the ping window so it ends before the router's rollback
// timer, leaving vlanPathCleanupMargin for the management check and rollback.
func vlanPathPingDeadline(now, routerStart time.Time) time.Time {
	deadline := now.Add(vlanPathPingWindow)
	routerLimit := routerStart.Add(time.Duration(vlanPathRouterRollbackSeconds)*time.Second - vlanPathCleanupMargin)
	if deadline.After(routerLimit) {
		return routerLimit
	}
	return deadline
}

// vlanPathSwitchHint names the external setting that most often breaks the test. The
// switch is never configured by OpenManage, so the failure must say what to set by hand.
func vlanPathSwitchHint(plan vlanPathPlan) string {
	return fmt.Sprintf("Check every switch or access point between %s port %s and %s port %s: VLAN %d must be tagged at both ends of the link, and VLAN 1 must stay untagged/PVID. On a switch with Access/Trunk/Hybrid modes use Hybrid, or a trunk that keeps VLAN 1 untagged as its native VLAN; a Trunk mode that tags VLAN 1 cuts management.",
		plan.Router.Name, plan.Router.Port, plan.AP.Name, plan.AP.Port, plan.VLANID)
}

// vlanPathManagementLost opens a fresh SSH session to each device after the temporary
// configuration is live. It returns the device name whose management address stopped
// answering, plus a reason when the failure was not a network dial (a credential or
// host-key problem must not be blamed on the switch). Three attempts cover the short gap
// while netifd rebuilds the bridge; a real VLAN 1 cut stays lost.
func (a *app) vlanPathManagementLost(ctx context.Context, plan vlanPathPlan) (string, string) {
	mctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	device, reason := "", ""
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-mctx.Done():
				return device, reason
			case <-time.After(2 * time.Second):
			}
		}
		if device, reason = a.vlanPathManagementLostOnce(mctx, plan); device == "" {
			return "", ""
		}
		if mctx.Err() != nil {
			return device, "the management check ran out of time"
		}
	}
	return device, reason
}

func (a *app) vlanPathManagementLostOnce(ctx context.Context, plan vlanPathPlan) (string, string) {
	for _, d := range []vlanPathDevicePlan{plan.Router, plan.AP} {
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		target, err := a.loadDeviceTarget(cctx, d.DeviceID)
		if err != nil {
			cancel()
			return d.Name, "the device credential could not be loaded"
		}
		session, err := openDeviceSession(cctx, target, 8*time.Second)
		if err != nil {
			cancel()
			var dialErr *sshDialError
			if errors.As(err, &dialErr) {
				return d.Name, ""
			}
			var timeout interface{ Timeout() bool }
			if errors.As(err, &timeout) && timeout.Timeout() {
				return d.Name, ""
			}
			return d.Name, "SSH authentication or the pinned host key failed"
		}
		session.Close()
		cancel()
	}
	return "", ""
}

// vlanPathHandle is the staged configuration left armed on one device of a path test.
type vlanPathHandle = stagedApplyHandle

func (a *app) applyVLANPathDevice(ctx context.Context, d vlanPathDevicePlan, vlanID int, userID string) (*vlanPathHandle, string) {
	target, err := a.loadDeviceTarget(ctx, d.DeviceID)
	if err != nil {
		return nil, "could not load the device credential"
	}
	session, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		return nil, "could not open a verified SSH session to " + d.Name
	}
	closeWith := func(msg string) (*vlanPathHandle, string) {
		session.Close()
		return nil, msg
	}
	if _, fail := a.captureSnapshot(ctx, d.DeviceID, userID, false); fail != nil {
		return closeWith("could not take a baseline snapshot on " + d.Name)
	}
	type stagedSection struct {
		config string
		typ    string
		name   string
		values map[string]any
	}
	handle, outcome, msg, _ := beginStagedApply(&stagedApplySpec{
		Target: target, Session: session,
		Rollback:       d.RollbackSeconds,
		SessionTimeout: d.RollbackSeconds + changeRollbackSeconds,
		Grants:         [][]string{{"network", "read"}, {"network", "write"}, {"firewall", "read"}, {"firewall", "write"}},
		GrantFailMsg:   "could not grant network access on " + d.Name,
		ApplyFailMsg:   "the device did not confirm the temporary configuration; its rollback timer will restore the old configuration if it was applied",
		OpenFailMsg:    "could not open an rpcd session on " + d.Name,
		Stage: func(rpcID string) string {
			const stageFailed = "could not stage the temporary configuration on "
			var staged []stagedSection
			if d.VLAN1Ports != "" {
				// Fresh bridge: VLAN 1 untagged/PVID on every port goes in first, in the same apply,
				// so management stays untagged when filtering turns on. The rollback removes it.
				staged = append(staged, stagedSection{"network", "bridge-vlan", vlanPathVLAN1Section,
					map[string]any{"device": d.Bridge, "vlan": "1", "ports": uciTokens(d.VLAN1Ports)}})
			}
			if d.TogglesFiltering {
				for _, sec := range d.MoveIfaces {
					if res := session.runWrite(opUCISet, map[string]any{"ubus_rpc_session": rpcID, "config": "network",
						"section": sec, "values": vlanPathMoveValues(d, sec)}); res.Status != "ok" {
						return stageFailed + d.Name
					}
				}
			}
			for _, section := range append(staged, []stagedSection{
				{"network", "bridge-vlan", d.Section, map[string]any{"device": d.Bridge, "vlan": strconv.Itoa(vlanID), "ports": d.Port + ":t"}},
				{"network", "interface", vlanPathIface, map[string]any{"proto": "static", "device": d.Bridge + "." + strconv.Itoa(vlanID),
					"ipaddr": d.IP, "netmask": vlanPathNetmask}},
				{"firewall", "zone", "omvtest_zone", map[string]any{"name": "omvtest", "input": "ACCEPT", "output": "ACCEPT",
					"forward": "REJECT", "network": vlanPathIface}},
			}...) {
				if res := session.runWrite(opUCIAdd, map[string]any{"ubus_rpc_session": rpcID, "config": section.config,
					"type": section.typ, "name": section.name, "values": section.values}); res.Status != "ok" {
					return stageFailed + d.Name
				}
			}
			return ""
		},
	})
	if outcome != "ok" {
		return closeWith(msg)
	}
	return handle, ""
}

// rollbackVLANPathDevice undoes the temporary configuration and closes the connection.
func rollbackVLANPathDevice(h *vlanPathHandle) bool {
	if h == nil {
		return true
	}
	ok := h.rollBack()
	h.session.runWrite(opSessionDestroy, map[string]string{"ubus_rpc_session": h.rpcID})
	h.session.Close()
	return ok
}

// vlanPathClean checks over fresh connections that both temporary sections are gone.
func (a *app) vlanPathClean(ctx context.Context, plan vlanPathPlan) bool {
	for _, d := range []vlanPathDevicePlan{plan.Router, plan.AP} {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		target, err := a.loadDeviceTarget(cctx, d.DeviceID)
		if err != nil {
			cancel()
			return false
		}
		session, err := openDeviceSession(cctx, target, changeStepTimeout)
		if err != nil {
			cancel()
			return false
		}
		res := session.run(withTimeout(10*time.Second, settingsExportOperation))
		session.Close()
		cancel()
		if res.Status != "ok" {
			return false
		}
		// This read follows OpenManage's own test change, so it is not drift (S4).
		a.ingestLiveExport(ctx, ingestSourceApply, d.DeviceID, "", true, res.Output)
		cfg, err := parseUCIExport(res.Output)
		if err != nil {
			return false
		}
		if sectionExists(cfg, "network", vlanPathIface) || sectionExists(cfg, "network", d.Section) ||
			sectionExists(cfg, "network", vlanPathVLAN1Section) || sectionExists(cfg, "firewall", "omvtest_zone") {
			return false
		}
	}
	return true
}

// vlanPathPingOperation pings the validated link-local address from the router. Read-only
// and bounded; the address is checked on the server and again by the case pattern.
var vlanPathPingOperation = withTimeout(15*time.Second, readOperation("vlan_path_ping", "Ping over the test VLAN",
	`read -r p && a=$(printf '%s' "$p" | jsonfilter -e '@.address' 2>/dev/null) && `+
		`case "$a" in 169.254.255.*) ping -c 3 -W 2 "$a" ;; *) exit 2 ;; esac`))

// vlanPathEvidenceOperation reads the kernel state that explains a failed path test, using
// only sysfs and /proc so it needs no extra package. `bridge vlan show` is added when the
// ip-bridge package is installed. Read-only; names are validated before use.
var vlanPathEvidenceOperation = withTimeout(15*time.Second, readOperation("vlan_path_evidence", "Read VLAN path test state",
	`read -r p; `+
		`b=$(printf '%s' "$p" | jsonfilter -e '@.bridge'); v=$(printf '%s' "$p" | jsonfilter -e '@.vlan'); q=$(printf '%s' "$p" | jsonfilter -e '@.port'); `+
		`case "$b$v$q" in ""|*[!A-Za-z0-9_.-]*) exit 2 ;; esac; `+
		`g() { cat "$1" 2>/dev/null || echo n/a; }; i="$b.$v"; `+
		`echo "vlan_filtering=$(g /sys/class/net/$b/bridge/vlan_filtering) default_pvid=$(g /sys/class/net/$b/bridge/default_pvid)"; `+
		`echo "$i operstate=$(g /sys/class/net/$i/operstate) 8021q=$([ -e /proc/net/vlan/$i ] && echo yes || echo no)"; `+
		`for n in "$i" "$q"; do echo "$n rx_packets=$(g /sys/class/net/$n/statistics/rx_packets) tx_packets=$(g /sys/class/net/$n/statistics/tx_packets)"; done; `+
		`grep '^169\.254\.255\.' /proc/net/arp; `+
		`if command -v bridge >/dev/null 2>&1; then bridge vlan show; else echo "bridge vlan: not available (install ip-bridge)"; fi`))

// vlanPathEvidence collects the failure evidence from both devices, best effort.
func (a *app) vlanPathEvidence(ctx context.Context, plan vlanPathPlan, lastPing string) string {
	var out strings.Builder
	out.WriteString("last ping: " + lastPing + "\n")
	for _, d := range []vlanPathDevicePlan{plan.Router, plan.AP} {
		fmt.Fprintf(&out, "--- %s (bridge %s, port %s) ---\n", d.Name, d.Bridge, d.Port)
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		target, err := a.loadDeviceTarget(cctx, d.DeviceID)
		if err != nil {
			out.WriteString("evidence unavailable: credential\n")
			cancel()
			continue
		}
		session, err := openDeviceSession(cctx, target, changeStepTimeout)
		if err != nil {
			out.WriteString("evidence unavailable: SSH\n")
			cancel()
			continue
		}
		res := session.runReadInput(vlanPathEvidenceOperation, map[string]string{
			"bridge": d.Bridge, "vlan": strconv.Itoa(plan.VLANID), "port": d.Port})
		session.Close()
		cancel()
		if res.Status != "ok" {
			out.WriteString("evidence unavailable: " + firstNonEmpty(res.Error, "read failed") + "\n")
			continue
		}
		out.WriteString(truncate(res.Output, 1200) + "\n")
	}
	return truncate(out.String(), 4000)
}

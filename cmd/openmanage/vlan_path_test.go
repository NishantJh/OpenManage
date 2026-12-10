package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBuildVLANPathPreview(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	test, plan, msg := buildVLANPathPreview(vlanPlanTestInputs(), 20, "", now)
	if msg != "" {
		t.Fatal(msg)
	}
	if test.Status != "previewed" || test.VLANID != 20 {
		t.Fatalf("test %#v", test)
	}
	if test.RouterPort != "lan2" || test.APPort != "lan1" || test.RouterName != "Router" || test.APName != "Attic AP" {
		t.Fatalf("ports %#v", test)
	}
	if plan.Router.IP != vlanPathRouterIP || plan.AP.IP != vlanPathAPIP {
		t.Fatalf("addresses %#v", plan)
	}
	if plan.Router.RollbackSeconds != vlanPathRouterRollbackSeconds || plan.AP.RollbackSeconds != vlanPathAPRollbackSeconds {
		t.Fatalf("rollback windows router=%d ap=%d", plan.Router.RollbackSeconds, plan.AP.RollbackSeconds)
	}
	if c, ok := planChange(test.RouterChanges, "network.omvtest_20"); !ok || c.New != "bridge-vlan" {
		t.Fatalf("router vlan change %#v", c)
	}
	if c, ok := planChange(test.RouterChanges, "network.omvtest_20.ports"); !ok || c.New != "lan2:t" {
		t.Fatalf("router trunk %#v", c)
	}
	if c, ok := planChange(test.RouterChanges, "network.omvtest.ipaddr"); !ok || c.New != vlanPathRouterIP {
		t.Fatalf("router address %#v", c)
	}
	if c, ok := planChange(test.APChanges, "network.omvtest_20.ports"); !ok || c.New != "lan1:t" {
		t.Fatalf("ap trunk %#v", c)
	}
	if c, ok := planChange(test.APChanges, "network.omvtest.ipaddr"); !ok || c.New != vlanPathAPIP {
		t.Fatalf("ap address %#v", c)
	}
	// Only temporary sections are added.
	for _, change := range append(append([]configChange{}, test.RouterChanges...), test.APChanges...) {
		if change.Path != "network.lan.device" && !strings.HasPrefix(change.Path, "network.omvtest") && !strings.HasPrefix(change.Path, "firewall.omvtest_zone") {
			t.Fatalf("unexpected change %#v", change)
		}
	}
	if c, ok := planChange(test.RouterChanges, "firewall.omvtest_zone"); !ok || c.New != "zone" {
		t.Fatalf("temp firewall zone %#v", c)
	}
	if test.ExpiresAt.Sub(test.CreatedAt) != vlanPathPreviewTTL {
		t.Fatalf("expiry %v", test.ExpiresAt.Sub(test.CreatedAt))
	}
}

func TestBuildVLANPathPreviewBlockers(t *testing.T) {
	inUse := vlanPlanTestInputs()
	inUse[0].Cfg["network.vlan20"] = "bridge-vlan"
	inUse[0].Cfg["network.vlan20.device"] = "br-lan"
	inUse[0].Cfg["network.vlan20.vlan"] = "20"
	inUse[0].Net = parseNetworkConfig(inUse[0].Cfg)
	if test, _, msg := buildVLANPathPreview(inUse, 20, "", time.Now()); msg != "" || test.Status != "blocked" || !hasCode(test.Findings, "vlan_in_use") {
		t.Fatalf("vlan in use: %#v %q", test, msg)
	}

	wireless := vlanPlanTestInputs()
	wireless[1].Obs = parseVLANObservation("release 24.10.0\nkind br-lan bridge\nlink br-lan up 0\nkind phy0-ap0 wifi\nlink phy0-ap0 up 0\nneigh 192.168.1.1 aa:bb:cc:00:00:01\nbrport br-lan phy0-ap0 3\nfdb br-lan AA:BB:CC:00:00:01 03 00\n")
	if test, _, msg := buildVLANPathPreview(wireless, 20, "", time.Now()); msg != "" || test.Status != "blocked" || !hasCode(test.Findings, "no_wired_ap") {
		t.Fatalf("wireless AP: %#v %q", test, msg)
	}

	temp := vlanPlanTestInputs()
	temp[0].Cfg["network.omvtest"] = "interface"
	temp[0].Net = parseNetworkConfig(temp[0].Cfg)
	if test, _, msg := buildVLANPathPreview(temp, 20, "", time.Now()); msg != "" || test.Status != "blocked" || !hasCode(test.Findings, "temp_section") {
		t.Fatalf("leftover temp section: %#v %q", test, msg)
	}

	if _, _, msg := buildVLANPathPreview(vlanPlanTestInputs(), 5000, "", time.Now()); !strings.Contains(msg, "vlan_id") {
		t.Fatalf("bad id: %q", msg)
	}
}

// A fresh device has no explicit VLAN 1. The test adds it itself (untagged/PVID on every
// bridge port, additively) instead of blocking, so V3 can pass before V4.
func TestBuildVLANPathPreviewAddsVLAN1OnFreshDevices(t *testing.T) {
	devices := vlanPlanTestInputs()
	for _, i := range []int{0, 1} {
		cfg := uciConfig{}
		for k, v := range devices[i].Cfg {
			if strings.HasPrefix(k, "network.vlan1") || (strings.HasPrefix(k, "network.@") && strings.Contains(k, "bridge-vlan")) {
				continue
			}
			cfg[k] = v
		}
		cfg["network.lan.device"] = "br-lan" // no VLANs yet: the address is on the bare bridge
		for _, sec := range uciSections(devices[i].Cfg, "network", "bridge-vlan") {
			for k := range cfg {
				if strings.HasPrefix(k, "network."+sec) {
					delete(cfg, k)
				}
			}
		}
		devices[i].Cfg = cfg
		devices[i].Net = parseNetworkConfig(cfg)
		if vlan1Ready(cfg, devices[i].Net) {
			t.Fatalf("device %d should start without VLAN 1", i)
		}
	}
	test, plan, msg := buildVLANPathPreview(devices, 20, "", time.Now())
	if msg != "" || test.Status != "previewed" || hasCode(test.Findings, "router_vlan1") || hasCode(test.Findings, "ap_vlan1") {
		t.Fatalf("fresh devices: %#v %q", test, msg)
	}
	if plan.Router.VLAN1Ports == "" || plan.AP.VLAN1Ports == "" {
		t.Fatalf("VLAN 1 not planned: %#v", plan)
	}
	if !plan.Router.TogglesFiltering || !plan.AP.TogglesFiltering || !hasCode(test.Findings, "lan_drop") || hasBlocker(test.Findings) {
		t.Fatalf("filtering toggle not warned: %#v", test.Findings)
	}
	for _, f := range test.Findings {
		if f.Code != "lan_drop" {
			continue
		}
		if !strings.Contains(f.Text, f.DeviceName+":") {
			t.Fatalf("warning must name the device: %q", f.Text)
		}
		if strings.Contains(f.Text, "DUID client id is refused") {
			t.Fatalf("warning must not claim a DUID client is refused: %q", f.Text)
		}
	}
	if c, ok := planChange(test.RouterChanges, "network."+vlanPathVLAN1Section); !ok || c.New != "bridge-vlan" {
		t.Fatalf("router vlan1 %#v", c)
	}
	if c, ok := planChange(test.APChanges, "network."+vlanPathVLAN1Section+".vlan"); !ok || c.New != "1" {
		t.Fatalf("ap vlan1 %#v", c)
	}
	for _, change := range append(append([]configChange{}, test.RouterChanges...), test.APChanges...) {
		if strings.HasPrefix(change.Path, "network.lan") && change.Path != "network.lan.device" {
			t.Fatalf("touched lan: %#v", change)
		}
		if change.Path != "network.lan.device" && !strings.HasPrefix(change.Path, "network.omvtest") && !strings.HasPrefix(change.Path, "firewall.omvtest_zone") {
			t.Fatalf("unexpected change %#v", change)
		}
	}
	// Filtering turning on moves the address to <bridge>.1, and only then.
	for name, changes := range map[string][]configChange{"router": test.RouterChanges, "ap": test.APChanges} {
		if c, ok := planChange(changes, "network.lan.device"); !ok || c.Old != "br-lan" || c.New != "br-lan.1" {
			t.Fatalf("%s lan device not moved: %#v", name, c)
		}
	}
	if len(plan.Router.MoveIfaces) != 1 || plan.Router.MoveIfaces[0] != "lan" {
		t.Fatalf("move list %#v", plan.Router.MoveIfaces)
	}
	// A device that already has a complete VLAN 1 gets no extra section.
	_, plan, _ = buildVLANPathPreview(vlanPlanTestInputs(), 20, "", time.Now())
	// The router fixture has a live Wi-Fi member the config does not name: only it is added.
	if plan.Router.TogglesFiltering || plan.AP.TogglesFiltering {
		t.Fatalf("filtering already on, no warning expected: %#v", plan)
	}
	if plan.Router.VLAN1Ports != "phy0-ap0:u*" || plan.AP.VLAN1Ports != "" {
		t.Fatalf("unneeded VLAN 1: %#v", plan)
	}
}

// A reserved DHCP client keeps its lease, so the warning must say that instead of claiming a
// DUID client is refused.
func TestVLANPathWarningUsesReservationCopy(t *testing.T) {
	devices := vlanPlanTestInputs()
	for _, i := range []int{0, 1} {
		cfg := uciConfig{}
		for k, v := range devices[i].Cfg {
			if strings.HasPrefix(k, "network.vlan1") || (strings.HasPrefix(k, "network.@") && strings.Contains(k, "bridge-vlan")) {
				continue
			}
			cfg[k] = v
		}
		cfg["network.lan.device"] = "br-lan"
		for _, sec := range uciSections(devices[i].Cfg, "network", "bridge-vlan") {
			for k := range cfg {
				if strings.HasPrefix(k, "network."+sec) {
					delete(cfg, k)
				}
			}
		}
		devices[i].Cfg = cfg
		devices[i].Net = parseNetworkConfig(cfg)
	}
	devices[0].Reserved = true
	test, _, msg := buildVLANPathPreview(devices, 20, "", time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	var routerWarning string
	for _, f := range test.Findings {
		if f.Code == "lan_drop" && f.DeviceID == devices[0].ID {
			routerWarning = f.Text
		}
	}
	if routerWarning == "" {
		t.Fatal("router lan_drop warning missing")
	}
	if !strings.Contains(routerWarning, "reservation keeps its lease") {
		t.Fatalf("reserved device warning must mention the reservation: %q", routerWarning)
	}
	if strings.Contains(routerWarning, "MAC and client id are pinned") {
		t.Fatalf("reserved device warning must not claim the MAC pin: %q", routerWarning)
	}
}

// A VLAN section on another bridge (br-guest) does not mean br-lan filters: the first
// bridge-vlan on br-lan still toggles filtering, so the test must move the address and
// require the LAN-drop acknowledgement even though the device already has VLANs.
func TestBuildVLANPathPreviewDetectsFilteringPerBridge(t *testing.T) {
	devices := vlanPlanTestInputs()
	cfg, err := parseUCIExport(`package network

config device
	option name 'br-guest'
	option type 'bridge'
	list ports 'lan3'

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'
	list ports 'lan2'

config bridge-vlan
	option device 'br-guest'
	option vlan '30'
	list ports 'lan3:u*'

config interface 'lan'
	option device 'br-lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'

config interface 'wan'
	option device 'eth0'
	option proto 'dhcp'
`)
	if err != nil {
		t.Fatal(err)
	}
	devices[0].Cfg = cfg
	devices[0].Net = parseNetworkConfig(cfg)
	test, plan, msg := buildVLANPathPreview(devices, 20, "", time.Now())
	if msg != "" || test.Status != "previewed" {
		t.Fatalf("two-bridge preview: %#v %q", test, msg)
	}
	if !plan.Router.TogglesFiltering || !hasCode(test.Findings, "lan_drop") {
		t.Fatalf("first bridge-vlan on br-lan must toggle filtering: %#v", test.Findings)
	}
	if len(plan.Router.MoveIfaces) != 1 || plan.Router.MoveIfaces[0] != "lan" {
		t.Fatalf("move list %#v", plan.Router.MoveIfaces)
	}
	if c, ok := planChange(test.RouterChanges, "network.lan.device"); !ok || c.Old != "br-lan" || c.New != "br-lan.1" {
		t.Fatalf("router address not moved: %#v", c)
	}
}

// An existing but incomplete VLAN 1 section is never edited by the test: it stays a blocker.
func TestBuildVLANPathPreviewKeepsIncompleteVLAN1Blocker(t *testing.T) {
	devices := vlanPlanTestInputs()
	sec := uciSections(devices[0].Cfg, "network", "bridge-vlan")[0]
	delete(devices[0].Cfg, "network."+sec+".ports")
	devices[0].Cfg["network."+sec+".ports"] = "lan1:t"
	devices[0].Net = parseNetworkConfig(devices[0].Cfg)
	test, _, msg := buildVLANPathPreview(devices, 20, "", time.Now())
	if msg != "" || test.Status != "blocked" || !hasCode(test.Findings, "router_vlan1") {
		t.Fatalf("incomplete VLAN 1: %#v %q", test, msg)
	}
}

func hasCode(findings []vlanPlanFinding, code string) bool {
	for _, f := range findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

// The router keeps its temporary VLAN longer than the AP: a slow AP apply and the ping
// loop must never race the router's rollback timer. This was the cause of a real false
// "no traffic over VLAN" failure in the lab when the router used the same 60 s timer.
func TestVLANPathRollbackWindows(t *testing.T) {
	if vlanPathRouterRollbackSeconds <= vlanPathAPRollbackSeconds {
		t.Fatalf("router window %d must exceed AP window %d", vlanPathRouterRollbackSeconds, vlanPathAPRollbackSeconds)
	}
	if vlanPathPingWindow >= time.Duration(vlanPathAPRollbackSeconds)*time.Second {
		t.Fatalf("ping window %v must end before the AP rollback", vlanPathPingWindow)
	}
	if vlanPathRunBudget <= time.Duration(vlanPathRouterRollbackSeconds)*time.Second {
		t.Fatalf("run budget %v must exceed the router rollback", vlanPathRunBudget)
	}
	if vlanPathStaleAfter <= vlanPathRunBudget {
		t.Fatalf("stale cutoff %v must exceed the run budget", vlanPathStaleAfter)
	}
	_, plan, msg := buildVLANPathPreview(vlanPlanTestInputs(), 20, "", time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	hint := vlanPathSwitchHint(plan)
	for _, want := range []string{"VLAN 20", "tagged", "VLAN 1", "Hybrid", "Trunk"} {
		if !strings.Contains(hint, want) {
			t.Errorf("switch hint missing %q: %s", want, hint)
		}
	}
}

func TestVLANPathPingDeadline(t *testing.T) {
	if vlanPathMinimumPingWindow >= vlanPathPingWindow {
		t.Fatalf("minimum ping window %v must be below the full window", vlanPathMinimumPingWindow)
	}
	if vlanPathCleanupMargin <= vlanPathMinimumPingWindow {
		t.Fatalf("cleanup margin %v must exceed the minimum ping window", vlanPathCleanupMargin)
	}
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	if got := vlanPathPingDeadline(now, now); !got.Equal(now.Add(vlanPathPingWindow)) {
		t.Fatalf("normal deadline %v", got)
	}
	// A slow AP leaves less than the ping window: stop vlanPathCleanupMargin before the
	// router timer so the management check and rollback still fit.
	start := now.Add(-60 * time.Second)
	got := vlanPathPingDeadline(now, start)
	want := start.Add(time.Duration(vlanPathRouterRollbackSeconds)*time.Second - vlanPathCleanupMargin)
	if !got.Equal(want) || !got.After(now) {
		t.Fatalf("clamped deadline %v, want future %v", got, want)
	}
	// If the margin is already gone, the deadline is in the past and the runner refuses to
	// start the ping phase rather than letting the router revert mid-test.
	late := now.Add(-100 * time.Second)
	if got := vlanPathPingDeadline(now, late); !got.Before(now) {
		t.Fatalf("expired deadline must be in the past: %v", got)
	}
}

func TestVLANChangeBusySeesRunningPathTest(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO vlan_path_tests
		(vlan_id,router_device_id,ap_device_id,router_name,ap_name,status,expires_at,started_at)
		VALUES (20,$1,$2,'Router','Attic AP','running',NOW()+INTERVAL '10 minutes',NOW())`,
		ids["AP1"], ids["AP2"]); err != nil {
		t.Fatal(err)
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if msg, err := deviceBusy(ctx, tx, ids["AP2"]); err != nil || !strings.Contains(msg, "tagged-path test") {
		t.Fatalf("busy message %q, err %v", msg, err)
	}
}

func TestUCIpackageDigest(t *testing.T) {
	a := uciConfig{"network.lan": "interface", "network.lan.proto": "static", "firewall.z": "zone"}
	b := uciConfig{"firewall.z": "zone", "network.lan.proto": "static", "network.lan": "interface"}
	if uciPackageDigest(a, "network") != uciPackageDigest(b, "network") {
		t.Fatal("digest must be order-independent")
	}
	b["network.lan.proto"] = "dhcp"
	if uciPackageDigest(a, "network") == uciPackageDigest(b, "network") {
		t.Fatal("digest must change with a value")
	}
	if uciPackageDigest(a, "network") == uciPackageDigest(a, "firewall") {
		t.Fatal("digest must be per package")
	}
}

func TestVLANPathPingOperationIsReadOnly(t *testing.T) {
	op := vlanPathPingOperation
	if op.Class != operationRead || op.Audit != auditBestEffort || op.Timeout <= 0 || op.OutputLimit <= 0 {
		t.Fatalf("bad operation %#v", op)
	}
	for _, bad := range []string{"uci set", "uci apply", "reboot", "rm ", "> /"} {
		if strings.Contains(op.command, bad) {
			t.Errorf("ping op must stay read-only, found %q", bad)
		}
	}
	if !strings.Contains(op.command, "169.254.255.") {
		t.Fatal("ping op must restrict itself to the test address range")
	}
}

func TestVLANPathHandlersRequireAdmin(t *testing.T) {
	for _, role := range []string{"operator", "readonly"} {
		for name, handler := range map[string]http.HandlerFunc{
			"preview": (&app{}).previewVLANPathTest,
			"list":    (&app{}).listVLANPathTests,
		} {
			req := httptest.NewRequest("POST", "/api/network/vlan-path-tests/preview", strings.NewReader(`{"vlan_id":20}`))
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
			rec := httptest.NewRecorder()
			handler(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s/%s: status %d", name, role, rec.Code)
			}
		}
	}
}

func TestVLANPathResultStored(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	var id int64
	if err := a.db.QueryRow(ctx, `INSERT INTO vlan_path_tests
		(vlan_id,router_device_id,ap_device_id,router_name,ap_name,router_port,ap_port,status,expires_at)
		VALUES (20,$1,$2,'Router','Attic AP','lan2','lan1','previewed',NOW()+INTERVAL '10 minutes') RETURNING id`,
		ids["AP1"], ids["AP2"]).Scan(&id); err != nil {
		t.Fatal(err)
	}
	a.finishVLANPathTest(id, "passed", "works", "verified", "")
	test, err := scanVLANPathTest(a.db.QueryRow(ctx, `SELECT `+vlanPathTestColumns+` FROM vlan_path_tests WHERE id=$1`, id))
	if err != nil {
		t.Fatal(err)
	}
	if test.Status != "passed" || test.Cleanup != "verified" || test.FinishedAt == nil {
		t.Fatalf("stored result %#v", test)
	}

	var stale int64
	if err := a.db.QueryRow(ctx, `INSERT INTO vlan_path_tests
		(vlan_id,router_device_id,ap_device_id,status,expires_at,started_at)
		VALUES (21,$1,$2,'running',NOW()+INTERVAL '10 minutes',NOW()-INTERVAL '5 minutes') RETURNING id`,
		ids["AP1"], ids["AP2"]).Scan(&stale); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/network/vlan-path-tests", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: "admin"}))
	a.listVLANPathTests(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	a.recoverInterruptedRuns(ctx) // listing never writes; the start-up recovery settles it
	test, err = scanVLANPathTest(a.db.QueryRow(ctx, `SELECT `+vlanPathTestColumns+` FROM vlan_path_tests WHERE id=$1`, stale))
	if err != nil {
		t.Fatal(err)
	}
	if test.Status != "failed" || !strings.Contains(test.Detail, "interrupted") {
		t.Fatalf("stale run %#v", test)
	}
}

func TestVLANPathEvidenceOperationIsReadOnly(t *testing.T) {
	op := vlanPathEvidenceOperation
	if op.Class != operationRead || op.Timeout <= 0 || op.OutputLimit <= 0 {
		t.Fatalf("bad operation %#v", op)
	}
	for _, bad := range []string{"uci set", "uci apply", "reboot", "rm ", "> /", "ip link set", "bridge vlan add", "bridge vlan del"} {
		if strings.Contains(op.command, bad) {
			t.Errorf("evidence op must stay read-only, found %q", bad)
		}
	}
	for _, want := range []string{"vlan_filtering", "bridge vlan show", "ip-bridge", "[!A-Za-z0-9_.-]"} {
		if !strings.Contains(op.command, want) {
			t.Errorf("evidence op missing %q", want)
		}
	}
}

// Live bridge members the config never names (Wi-Fi interfaces, extra ports) lose untagged
// traffic when filtering turns on, so the test's VLAN 1 section must list them too.
func TestVLANPathVLAN1CoversLiveBridgeMembers(t *testing.T) {
	in := vlanPlanTestInputs()[1]
	in.Obs.MemberBridge["phy0-ap0"] = in.Net.Bridge
	in.Obs.MemberBridge["phy1-ap0"] = in.Net.Bridge
	in.Obs.MemberBridge["wan9"] = "br-other"
	in.Obs.MemberBridge[in.Net.Bridge+".20"] = in.Net.Bridge

	// Complete VLAN 1 in the config: only the live extras are added.
	ports, ok := vlanPathVLAN1(in.Cfg, in.Net, in.Obs)
	if !ok || ports != "phy0-ap0:u*\nphy1-ap0:u*" {
		t.Fatalf("existing VLAN 1: ok=%v ports=%q", ok, ports)
	}

	// Fresh bridge: every configured and live member, all untagged/PVID.
	fresh := uciConfig{}
	for k, v := range in.Cfg {
		fresh[k] = v
	}
	for _, sec := range uciSections(in.Cfg, "network", "bridge-vlan") {
		for k := range fresh {
			if strings.HasPrefix(k, "network."+sec) {
				delete(fresh, k)
			}
		}
	}
	net := parseNetworkConfig(fresh)
	ports, ok = vlanPathVLAN1(fresh, net, in.Obs)
	if !ok {
		t.Fatal("fresh bridge refused")
	}
	got := strings.Split(ports, "\n")
	for _, p := range append(append([]string{}, net.BridgePorts...), "phy0-ap0", "phy1-ap0") {
		found := false
		for _, g := range got {
			found = found || g == p+":u*"
		}
		if !found {
			t.Fatalf("%s missing from %q", p, ports)
		}
	}
	for _, g := range got {
		if !strings.HasSuffix(g, ":u*") || strings.Contains(g, "wan9") || strings.Contains(g, ".20") {
			t.Fatalf("bad entry %q", g)
		}
	}
}

func TestVLANPathDHCPPins(t *testing.T) {
	cfg := uciConfig{"network.lan": "interface", "network.lan.proto": "dhcp", "network.wan.proto": "dhcp"}
	got := vlanPathDHCPPins(cfg, []string{"lan"}, "AA:BB:CC:00:11:22")
	if got["lan"]["macaddr"] != "aa:bb:cc:00:11:22" || got["lan"]["clientid"] != "01aabbcc001122" {
		t.Fatalf("pins = %v", got)
	}
	if vlanPathDHCPPins(cfg, []string{"lan"}, "") != nil {
		t.Fatal("unknown MAC must pin nothing")
	}
	cfg["network.lan.proto"] = "static"
	if len(vlanPathDHCPPins(cfg, []string{"lan"}, "aa:bb:cc:00:11:22")) != 0 {
		t.Fatal("static interface needs no pin")
	}
}

func TestVLANPathDUIDInterface(t *testing.T) {
	cfg := uciConfig{"network.lan.proto": "dhcp", "network.globals.dhcp_default_duid": "0004abcd"}
	if vlanPathDUIDInterface(cfg, []string{"lan"}) != "lan" {
		t.Fatal("DUID client must be flagged")
	}
	cfg["network.lan.clientid"] = "01aabbcc001122"
	if vlanPathDUIDInterface(cfg, []string{"lan"}) != "" {
		t.Fatal("explicit clientid is pinned already")
	}
	delete(cfg, "network.globals.dhcp_default_duid")
	delete(cfg, "network.lan.clientid")
	if vlanPathDUIDInterface(cfg, []string{"lan"}) != "" {
		t.Fatal("no DUID, no refusal")
	}
}

func TestMarkReservedDevices(t *testing.T) {
	devs := []vlanPlanInput{
		{ID: "r", MAC: "aa:bb:cc:00:00:01", Cfg: uciConfig{"dhcp.h1": "host", "dhcp.h1.mac": "AA:BB:CC:00:00:02", "dhcp.h1.ip": "192.168.2.5"}},
		{ID: "a", MAC: "aa:bb:cc:00:00:02"},
		{ID: "b", MAC: "aa:bb:cc:00:00:03"},
	}
	markReservedDevices(devs)
	if devs[0].Reserved || !devs[1].Reserved || devs[2].Reserved {
		t.Fatalf("%+v", devs)
	}
}

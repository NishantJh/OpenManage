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
		if !strings.HasPrefix(change.Path, "network.omvtest") && !strings.HasPrefix(change.Path, "firewall.omvtest_zone") {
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

	noVLAN1 := vlanPlanTestInputs()
	noVLAN1[1].Cfg = uciConfig{"network.br": "device", "network.br.name": "br-lan", "network.br.type": "bridge", "network.br.ports": "lan1"}
	noVLAN1[1].Net = parseNetworkConfig(noVLAN1[1].Cfg)
	noVLAN1[1].Obs = parseVLANObservation("release 24.10.0\nkind br-lan bridge\nlink br-lan up 0\nkind lan1 ethernet\nlink lan1 up 1000\nkind eth0 conduit\nlink eth0 up 1000\nneigh 192.168.1.1 aa:bb:cc:00:00:01\nbrport br-lan lan1 1\nfdb br-lan AA:BB:CC:00:00:01 01 00\n")
	// A bridge with no VLAN 1 section is no longer a blocker: the test adds a temporary one.
	test, plan, msg := buildVLANPathPreview(noVLAN1, 20, "", time.Now())
	if msg != "" || test.Status != "previewed" || plan.AP.VLAN1Ports != "lan1:u*" || plan.Router.VLAN1Ports != "" {
		t.Fatalf("missing VLAN 1: %#v %#v %q", test, plan, msg)
	}
	var sawVLAN1 bool
	for _, c := range test.APChanges {
		if strings.HasPrefix(c.Path, "network."+vlanPathVLAN1Section) {
			sawVLAN1 = true
		}
	}
	if !sawVLAN1 {
		t.Fatalf("temporary VLAN 1 not in the AP diff: %#v", test.APChanges)
	}

	partial := vlanPlanTestInputs()
	for k := range partial[1].Cfg {
		if strings.HasPrefix(k, "network.@bridge-vlan") || strings.HasPrefix(k, "network.cfg") {
			delete(partial[1].Cfg, k)
		}
	}
	partial[1].Cfg["network.vlan1"] = "bridge-vlan"
	partial[1].Cfg["network.vlan1.device"] = "br-lan"
	partial[1].Cfg["network.vlan1.vlan"] = "1"
	partial[1].Cfg["network.vlan1.ports"] = "lan1:t"
	partial[1].Net = parseNetworkConfig(partial[1].Cfg)
	if test, _, msg := buildVLANPathPreview(partial, 20, "", time.Now()); msg != "" || test.Status != "blocked" || !hasCode(test.Findings, "ap_vlan1") {
		t.Fatalf("partial VLAN 1: %#v %q", test, msg)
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

func hasCode(findings []vlanPlanFinding, code string) bool {
	for _, f := range findings {
		if f.Code == code {
			return true
		}
	}
	return false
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
	test, err = scanVLANPathTest(a.db.QueryRow(ctx, `SELECT `+vlanPathTestColumns+` FROM vlan_path_tests WHERE id=$1`, stale))
	if err != nil {
		t.Fatal(err)
	}
	if test.Status != "failed" || !strings.Contains(test.Detail, "interrupted") {
		t.Fatalf("stale run %#v", test)
	}
}

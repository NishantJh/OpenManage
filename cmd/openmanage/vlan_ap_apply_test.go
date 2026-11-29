package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestVLANAPApplyPlanIsNetworkOnly(t *testing.T) {
	t.Parallel()
	inputs := vlanPlanTestInputs()
	router := &inputs[0]
	ap := &inputs[1]
	ports := taggedPortsForAP(inputs, ap, router)
	if len(ports) != 1 || !ports["lan1"] {
		t.Fatalf("AP trunk ports %#v", ports)
	}
	var findings []vlanPlanFinding
	plan := planAPVLAN(ap, "guest", 20, ports, &findings)
	if plan.Status != "ready" || len(plan.Changes) == 0 {
		t.Fatalf("AP plan %#v", plan)
	}
	ops, undo, msg := buildVLANApplyOps(plan.Changes)
	if msg != "" {
		t.Fatal(msg)
	}
	for _, op := range ops {
		if op.Config != "network" {
			t.Fatalf("AP apply must be network-only: %#v", op)
		}
	}
	cfg := cloneUCI(ap.Cfg)
	before := cloneUCI(cfg)
	applyOpsForTest(cfg, ops)
	if !verifyVLANApply(cfg, ops, "") {
		t.Fatal("AP forward ops do not verify")
	}
	applyOpsForTest(cfg, undo)
	if !reflect.DeepEqual(cfg, before) {
		t.Fatalf("AP undo did not restore the config")
	}
}

func TestVLANAPApplyRefusesExistingVLAN(t *testing.T) {
	t.Parallel()
	inputs := vlanPlanTestInputs()
	router := &inputs[0]
	ap := &inputs[1]
	ap.Cfg["network.vlan20"] = "bridge-vlan"
	ap.Cfg["network.vlan20.device"] = "br-lan"
	ap.Cfg["network.vlan20.vlan"] = "20"
	ap.Cfg["network.vlan20.ports"] = "lan1:t"
	ap.Net = parseNetworkConfig(ap.Cfg)
	ports := taggedPortsForAP(inputs, ap, router)
	var findings []vlanPlanFinding
	plan := planAPVLAN(ap, "guest", 20, ports, &findings)
	if plan.Status != "blocked" || !hasCode(findings, "ap_plan") {
		t.Fatalf("existing VLAN must be refused: %#v %#v", plan, findings)
	}
}

func TestVLANAPApplyAdminOnly(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"operator", "readonly"} {
		for name, handler := range map[string]http.HandlerFunc{
			"preview": (&app{}).previewVLANAPApply,
			"list":    (&app{}).listVLANAPApplies,
		} {
			req := httptest.NewRequest("POST", "/api/network/vlan-ap-applies/preview", strings.NewReader(`{"preset":"guest"}`))
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
			rec := httptest.NewRecorder()
			handler(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s/%s: status %d", name, role, rec.Code)
			}
		}
	}
}

func TestVLANAPApplyRunStored(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	ops, err := json.Marshal([]vlanApplyOp{{Kind: "add_section", Config: "network", Section: "vlan20", Type: "bridge-vlan"}})
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := a.db.QueryRow(ctx, `INSERT INTO vlan_ap_apply_runs
		(vlan_id,name,preset,ap_device_id,ap_name,status,ops,expires_at)
		VALUES (20,'guest','guest',$1,'Attic AP','previewed',$2,NOW()+INTERVAL '10 minutes') RETURNING id`,
		ids["AP1"], string(ops)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	run, err := scanVLANAPApplyRun(a.db.QueryRow(ctx, `SELECT `+vlanAPApplyColumns+` FROM vlan_ap_apply_runs WHERE id=$1`, id))
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "previewed" || run.APName != "Attic AP" || len(run.Ops) != 1 {
		t.Fatalf("run %#v", run)
	}
	a.finishVLANAPApply(id, 20, ids["AP1"], "applied", "applied and verified", map[string]string{"network.vlan20": "abc"}, false, "")
	run, err = scanVLANAPApplyRun(a.db.QueryRow(ctx, `SELECT `+vlanAPApplyColumns+` FROM vlan_ap_apply_runs WHERE id=$1`, id))
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "applied" || run.appliedGuard["network.vlan20"] != "abc" || run.FinishedAt == nil {
		t.Fatalf("finished run %#v", run)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/network/vlan-ap-applies", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: "admin"}))
	a.listVLANAPApplies(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
}

func TestVLANAPUndoBlockedByLiveSSID(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	var apID int64
	if err := a.db.QueryRow(ctx, `INSERT INTO vlan_ap_apply_runs
		(vlan_id,name,preset,ap_device_id,ap_name,status,expires_at)
		VALUES (20,'guest','guest',$1,'Attic AP','applied',NOW()+INTERVAL '10 minutes') RETURNING id`, ids["AP1"]).Scan(&apID); err != nil {
		t.Fatal(err)
	}
	if got := a.liveVLANSSIDOnAPRun(ctx, apID); got != "" {
		t.Fatalf("no SSID yet, got %q", got)
	}
	var ssidID int64
	if err := a.db.QueryRow(ctx, `INSERT INTO vlan_ssid_runs
		(ap_apply_id,ap_device_id,ap_name,vlan_id,name,ssid,mode,status,expires_at)
		VALUES ($1,$2,'Attic AP',20,'guest','GuestNet','new','applied',NOW()+INTERVAL '10 minutes') RETURNING id`, apID, ids["AP1"]).Scan(&ssidID); err != nil {
		t.Fatal(err)
	}
	if got := a.liveVLANSSIDOnAPRun(ctx, apID); got != "GuestNet" {
		t.Fatalf("live SSID not seen: %q", got)
	}
	if _, err := a.db.Exec(ctx, `UPDATE vlan_ssid_runs SET status='undone' WHERE id=$1`, ssidID); err != nil {
		t.Fatal(err)
	}
	if got := a.liveVLANSSIDOnAPRun(ctx, apID); got != "" {
		t.Fatalf("undone SSID still blocks: %q", got)
	}
}

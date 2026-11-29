package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func planRouterChanges(t *testing.T) []configChange {
	t.Helper()
	plan, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "guest"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	for _, d := range plan.Devices {
		if d.Role == "router" {
			return d.Changes
		}
	}
	t.Fatal("no router plan")
	return nil
}

func TestBuildVLANApplyOps(t *testing.T) {
	t.Parallel()
	changes := planRouterChanges(t)
	forward, inverse, msg := buildVLANApplyOps(changes)
	if msg != "" {
		t.Fatal(msg)
	}
	if len(forward) == 0 || len(inverse) == 0 {
		t.Fatalf("ops %d %d", len(forward), len(inverse))
	}
	// Every added section is added first and deleted on undo.
	wantSections := map[string]bool{"network.vlan20": true, "network.guest": true, "dhcp.guest": true, "firewall.guest": true}
	for _, op := range forward {
		if op.Kind == "add_section" {
			delete(wantSections, op.Config+"."+op.Section)
		}
	}
	if len(wantSections) != 0 {
		t.Fatalf("missing add_section ops: %v", wantSections)
	}
	deleted := map[string]bool{}
	for _, op := range inverse {
		if op.Kind == "delete_section" {
			deleted[op.Config+"."+op.Section] = true
		}
	}
	for section := range map[string]bool{"network.vlan20": true, "network.guest": true, "dhcp.guest": true, "firewall.guest": true} {
		if !deleted[section] {
			t.Errorf("missing delete_section for %s", section)
		}
	}
	for _, op := range forward {
		if op.Kind == "set_option" && op.Option == "ports" && !op.List {
			t.Fatal("ports must be sent as a list")
		}
	}
}

func TestBuildVLANApplyOpsInverseRestores(t *testing.T) {
	t.Parallel()
	changes := planRouterChanges(t)
	changes = append(changes, configChange{Path: "network.lan.ipaddr", Kind: "changed", Old: "192.168.1.1", New: "192.168.99.1"})
	forward, inverse, msg := buildVLANApplyOps(changes)
	if msg != "" {
		t.Fatal(msg)
	}
	cfg, err := parseUCIExport(vlanPlanRouterConfig)
	if err != nil {
		t.Fatal(err)
	}
	before := cloneUCI(cfg)
	applyOpsForTest(cfg, forward)
	if !verifyVLANApply(cfg, forward, "") {
		t.Fatal("forward ops do not verify")
	}
	applyOpsForTest(cfg, inverse)
	if !reflect.DeepEqual(cfg, before) {
		t.Fatalf("inverse did not restore the config:\n got %#v\nwant %#v", cfg, before)
	}
}

func applyOpsForTest(cfg uciConfig, ops []vlanApplyOp) {
	for _, op := range ops {
		base := op.Config + "." + op.Section
		switch op.Kind {
		case "add_section":
			cfg[base] = op.Type
		case "set_option":
			cfg[base+"."+op.Option] = op.Value
		case "delete_section":
			for path := range cfg {
				if path == base || strings.HasPrefix(path, base+".") {
					delete(cfg, path)
				}
			}
		case "delete_option":
			delete(cfg, base+"."+op.Option)
		}
	}
}

func TestBuildVLANApplyOpsRejectsSecrets(t *testing.T) {
	t.Parallel()
	_, _, msg := buildVLANApplyOps([]configChange{{Path: "network.wg.private_key", Kind: "added", New: "x"}})
	if msg == "" {
		t.Fatal("a secret option must be refused")
	}
}

func TestBuildVLANApplyOpsRejectsUnsupported(t *testing.T) {
	t.Parallel()
	for _, change := range []configChange{
		{Path: "network.lan", Kind: "changed", Old: "interface", New: "device"},
		{Path: "network.lan.ipaddr.extra", Kind: "added", New: "x"},
		{Path: "network.lan.ipaddr", Kind: "weird", New: "x"},
	} {
		if _, _, msg := buildVLANApplyOps([]configChange{change}); msg == "" {
			t.Errorf("expected a refusal for %#v", change)
		}
	}
	if _, _, msg := buildVLANApplyOps(nil); msg == "" {
		t.Fatal("an empty plan must be refused")
	}
}

func TestVLANApplyGuardsIgnoreUnrelatedSections(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(vlanPlanRouterConfig)
	if err != nil {
		t.Fatal(err)
	}
	ops := []vlanApplyOp{{Kind: "add_section", Config: "network", Section: "guest", Type: "interface"}}
	guards := vlanApplyGuards(cfg, ops)
	if !vlanApplyGuardsMatch(cfg, guards) {
		t.Fatal("unchanged config must match its guards")
	}
	cfg["network.other"] = "interface"
	if !vlanApplyGuardsMatch(cfg, guards) {
		t.Fatal("an unrelated section must not invalidate the guard")
	}
	cfg["network.guest"] = "interface"
	if vlanApplyGuardsMatch(cfg, guards) {
		t.Fatal("a touched section must invalidate the guard")
	}
}

func TestVLANApplyAdminOnly(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"operator", "readonly"} {
		for name, handler := range map[string]http.HandlerFunc{
			"preview": (&app{}).previewVLANApply,
			"list":    (&app{}).listVLANApplies,
		} {
			req := httptest.NewRequest("POST", "/api/network/vlan-applies/preview", strings.NewReader(`{"preset":"guest"}`))
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
			rec := httptest.NewRecorder()
			handler(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s/%s: status %d", name, role, rec.Code)
			}
		}
	}
}

func TestVLANApplyRunStored(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	ops, err := json.Marshal([]vlanApplyOp{{Kind: "add_section", Config: "network", Section: "guest", Type: "interface"}})
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := a.db.QueryRow(ctx, `INSERT INTO vlan_apply_runs
		(vlan_id,name,preset,router_device_id,router_name,status,ops,expires_at)
		VALUES (20,'guest','guest',$1,'Router','previewed',$2,NOW()+INTERVAL '10 minutes') RETURNING id`,
		ids["AP1"], string(ops)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	run, err := scanVLANApplyRun(a.db.QueryRow(ctx, `SELECT `+vlanApplyRunColumns+` FROM vlan_apply_runs WHERE id=$1`, id))
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "previewed" || len(run.Ops) != 1 || run.Ops[0].Section != "guest" {
		t.Fatalf("run %#v", run)
	}
	a.finishVLANApply(id, 20, ids["AP1"], "applied", "applied and verified", map[string]string{"network.guest": "abc"}, false, "")
	run, err = scanVLANApplyRun(a.db.QueryRow(ctx, `SELECT `+vlanApplyRunColumns+` FROM vlan_apply_runs WHERE id=$1`, id))
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "applied" || run.appliedDigests["network.guest"] != "abc" || run.FinishedAt == nil {
		t.Fatalf("finished run %#v", run)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/network/vlan-applies", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: "admin"}))
	a.listVLANApplies(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
}

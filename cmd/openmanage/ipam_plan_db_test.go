package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestIPAMPlanEndToEnd covers roles, tagging by live address and the proposal list against
// PostgreSQL, including that a full MAC is never stored or returned.
func TestIPAMPlanEndToEnd(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	router := ids["AP1"]
	if _, err := a.db.Exec(ctx, `UPDATE devices SET dhcp_host=TRUE, role='router' WHERE id=$1`, router); err != nil {
		t.Fatal(err)
	}
	export := "package network\n\nconfig interface 'lan'\n\toption proto 'static'\n\toption ipaddr '192.168.1.1'\n\toption netmask '255.255.255.0'\n\npackage dhcp\n\nconfig dhcp 'lan'\n\toption interface 'lan'\n\toption start '100'\n\toption limit '50'\n"
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	ct, err := sealSecret(key, []byte(export), configSnapshotAAD(router))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext) VALUES($1,'d',$2,1,$3)`, router, len(export), ct); err != nil {
		t.Fatal(err)
	}
	a.ipamObs.set(router, ipamObservation{ObservedAt: time.Now(),
		Leases: []ipamLease{{MAC: "aa:bb:cc:00:00:02", IP: "192.168.1.120", Hostname: "nas"}}})

	call := func(h http.HandlerFunc, method, path, body, role string, kv ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := asRole(userRequest(method, path, body, role), role)
		for i := 0; i+1 < len(kv); i += 2 {
			req.SetPathValue(kv[i], kv[i+1])
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec
	}
	roleURL := "/api/devices/" + router + "/ipam-plan/roles/servers"
	if rec := call(a.putPlanRole, http.MethodPut, roleURL, `{"start":"192.168.1.21","end":"192.168.1.30"}`, "operator", "id", router, "name", "servers"); rec.Code != http.StatusForbidden {
		t.Fatalf("operator may not write roles: %d", rec.Code)
	}
	for _, bad := range []string{`{"start":"192.168.1.90","end":"192.168.1.110"}`, `{"start":"192.168.1.30","end":"192.168.1.21"}`, `{"start":"1.2.3.4","end":"1.2.3.5"}`} {
		if rec := call(a.putPlanRole, http.MethodPut, roleURL, bad, "admin", "id", router, "name", "servers"); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status %d", bad, rec.Code)
		}
	}
	if rec := call(a.putPlanRole, http.MethodPut, roleURL, `{"start":"192.168.1.21","end":"192.168.1.30"}`, "admin", "id", router, "name", "servers"); rec.Code != http.StatusNoContent {
		t.Fatalf("put role: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(a.putPlanRole, http.MethodPut, "/x", `{"start":"192.168.1.25","end":"192.168.1.40"}`, "admin", "id", router, "name", "iot"); rec.Code != http.StatusConflict {
		t.Fatalf("overlap: %d", rec.Code)
	}

	tagURL := "/api/devices/" + router + "/ipam-plan/tags"
	if rec := call(a.putPlanTag, http.MethodPut, tagURL, `{"ip":"192.168.1.55","role":"servers"}`, "admin", "id", router); rec.Code != http.StatusConflict {
		t.Fatalf("no device at address: %d", rec.Code)
	}
	if rec := call(a.putPlanTag, http.MethodPut, tagURL, `{"ip":"192.168.1.120","role":"nope"}`, "admin", "id", router); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown role: %d", rec.Code)
	}
	if rec := call(a.putPlanTag, http.MethodPut, tagURL, `{"ip":"192.168.1.120","role":"servers"}`, "admin", "id", router); rec.Code != http.StatusNoContent {
		t.Fatalf("tag: %d %s", rec.Code, rec.Body.String())
	}
	var stored string
	if err := a.db.QueryRow(ctx, `SELECT mac_digest||mac_hint FROM ipam_plan_tags`).Scan(&stored); err != nil || strings.Contains(stored, "00:00:02") {
		t.Fatalf("stored tag %q err %v", stored, err)
	}

	plan := func(role string) (map[string]json.RawMessage, string) {
		rec := call(a.getIPAMPlan, http.MethodGet, "/api/ipam/plan", "", role)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s plan: %d %s", role, rec.Code, rec.Body.String())
		}
		var m map[string]json.RawMessage
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return m, rec.Body.String()
	}
	m, body := plan("operator")
	var props []planProposal
	_ = json.Unmarshal(m["proposals"], &props)
	if len(props) != 1 || props[0].IP != "192.168.1.21" || !props[0].Moves || props[0].CurrentIP != "192.168.1.120" {
		t.Fatalf("proposals = %+v", props)
	}
	if strings.Contains(body, "00:00:02") {
		t.Fatal("full MAC in plan response")
	}
	if _, body := plan("readonly"); strings.Contains(body, "192.168.1.120") || !strings.Contains(body, "servers") {
		t.Fatalf("readonly plan: %s", body)
	}

	if rec := call(a.putPlanTag, http.MethodPut, tagURL, `{"ip":"192.168.1.120","role":""}`, "admin", "id", router); rec.Code != http.StatusNoContent {
		t.Fatalf("untag: %d", rec.Code)
	}
	m, _ = plan("admin")
	_ = json.Unmarshal(m["proposals"], &props)
	if len(props) != 0 {
		t.Fatalf("proposals after untag: %+v", props)
	}
	if rec := call(a.deletePlanRole, http.MethodDelete, roleURL, "", "admin", "id", router, "name", "servers"); rec.Code != http.StatusNoContent {
		t.Fatalf("delete role: %d", rec.Code)
	}
	var audits int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action LIKE 'ipam.plan.%'`).Scan(&audits); err != nil || audits != 4 {
		t.Fatalf("audit events = %d err %v", audits, err)
	}
}

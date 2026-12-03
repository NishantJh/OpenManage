package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// TestIPAMPlanAutoEndToEnd covers the Auto-mode setting API against PostgreSQL: role checks,
// the DHCP-host requirement and the read-back. No device is contacted by the setting itself.
func TestIPAMPlanAutoEndToEnd(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	router := ids["AP1"]
	if _, err := a.db.Exec(ctx, `UPDATE devices SET dhcp_host=TRUE WHERE id=$1`, router); err != nil {
		t.Fatal(err)
	}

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
	autoURL := "/api/devices/" + router + "/ipam-plan/auto"
	if rec := call(a.putPlanAuto, http.MethodPut, autoURL, `{"enabled":true}`, "operator", "id", router); rec.Code != http.StatusForbidden {
		t.Fatalf("operator may not change the setting: %d", rec.Code)
	}
	if rec := call(a.putPlanAuto, http.MethodPut, autoURL, `{"enabled":true}`, "admin", "id", ids["AP2"]); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("non-DHCP device: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(a.putPlanAuto, http.MethodPut, autoURL, `{"enabled":true,"notify_destination_id":"00000000-0000-0000-0000-000000000000"}`, "admin", "id", router); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown destination: %d", rec.Code)
	}
	if rec := call(a.putPlanAuto, http.MethodPut, autoURL, `{"enabled":true}`, "admin", "id", router); rec.Code != http.StatusNoContent {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(a.listPlanAuto, http.MethodGet, "/api/ipam/plan/auto", "", "readonly"); rec.Code != http.StatusForbidden {
		t.Fatalf("read-only may not read the setting: %d", rec.Code)
	}
	rec := call(a.listPlanAuto, http.MethodGet, "/api/ipam/plan/auto", "", "operator")
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Rules    []planAutoRuleJSON   `json:"rules"`
		Changes  []planAutoChangeJSON `json:"changes"`
		DailyCap int                  `json:"daily_cap"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range out.Rules {
		if r.DeviceID == router {
			found = true
			if !r.Enabled {
				t.Fatalf("rule not enabled: %+v", r)
			}
		}
	}
	if !found {
		t.Fatalf("router missing from rules: %+v", out.Rules)
	}
	if out.DailyCap != autoDailyCap {
		t.Fatalf("daily cap = %d, want %d", out.DailyCap, autoDailyCap)
	}
	if rec := call(a.putPlanAuto, http.MethodPut, autoURL, `{"enabled":false}`, "admin", "id", router); rec.Code != http.StatusNoContent {
		t.Fatalf("disable: %d", rec.Code)
	}

	// A failed item is the no-retry memory; an administrator can clear it to try again.
	var itemID int64
	if err := a.db.QueryRow(ctx, `INSERT INTO ipam_plan_auto_changes(device_id,ip,mac_key,mac_hint,role,status)
		VALUES($1,'192.168.1.25',repeat('a',64),'aa:bb:cc:00:00:xx','servers','failed') RETURNING id`, router).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	forgetURL := "/api/ipam/plan/auto-changes/" + strconv.FormatInt(itemID, 10)
	if rec := call(a.forgetPlanAutoChange, http.MethodDelete, forgetURL, "", "operator", "id", strconv.FormatInt(itemID, 10)); rec.Code != http.StatusForbidden {
		t.Fatalf("operator may not clear the change: %d", rec.Code)
	}
	if rec := call(a.forgetPlanAutoChange, http.MethodDelete, forgetURL, "", "admin", "id", strconv.FormatInt(itemID, 10)); rec.Code != http.StatusNoContent {
		t.Fatalf("clear failed item: %d %s", rec.Code, rec.Body.String())
	}
	var left int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM ipam_plan_auto_changes WHERE id=$1`, itemID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("item left = %d, err = %v", left, err)
	}
	if rec := call(a.forgetPlanAutoChange, http.MethodDelete, forgetURL, "", "admin", "id", strconv.FormatInt(itemID, 10)); rec.Code != http.StatusConflict {
		t.Fatalf("second clear: %d", rec.Code)
	}
}

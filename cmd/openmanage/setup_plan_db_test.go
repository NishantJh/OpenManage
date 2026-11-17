package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func previewSetup(a *app, deviceID, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/devices/"+deviceID+"/setup-plan", strings.NewReader(body))
	req.SetPathValue("id", deviceID)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "550e8400-e29b-41d4-a716-446655440000", Role: "admin"}))
	rec := httptest.NewRecorder()
	a.previewSetupPlan(rec, req)
	return rec
}

// The preview reads the stored config only, needs a role, and writes nothing.
func TestSetupPlanPreviewReadsTheStore(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	if rec := previewSetup(a, deviceID, `{}`); rec.Code != http.StatusConflict {
		t.Fatalf("no role: %d %s", rec.Code, rec.Body)
	}
	if _, err := db.Exec(ctx, `UPDATE devices SET role='access_point' WHERE id=$1`, deviceID); err != nil {
		t.Fatal(err)
	}
	if rec := previewSetup(a, deviceID, `{}`); rec.Code != http.StatusConflict {
		t.Fatalf("nothing stored: %d %s", rec.Code, rec.Body)
	}
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceBackup, deviceID, "", false, ingestWifiBase); fail != nil {
		t.Fatalf("%+v", fail)
	}
	var before int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM config_snapshots`).Scan(&before)
	rec := previewSetup(a, deviceID, `{"country":"GB","ssid":"Home","name":"Hall","address":"192.168.1.20","gateway_dns":"192.168.1.1","uplink_checked":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	var resp setupPlanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.Plan.Role != setupRoleAP || len(resp.Plan.Items) == 0 {
		t.Fatalf("plan: %v %+v", err, resp.Plan)
	}
	var after int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM config_snapshots`).Scan(&after)
	if before != after {
		t.Fatal("the preview wrote to the store")
	}
}

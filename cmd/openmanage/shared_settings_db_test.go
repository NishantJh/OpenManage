package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSharedPreviewStoresPlanAndApplyClaimsOnce(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	key, _ := encryptionKey()
	ctx := context.Background()
	profile := []sharedSetting{{Key: "system.timezone", ScopeKind: scopeAll, Value: "IST-5:30"}}
	devices := []sharedDevice{{ID: deviceID, Name: "test-router", Role: "router"}}
	live := []roamingLive{{ID: deviceID, Name: "test-router", Cfg: sharedCfg("UTC", "", true, "")}}

	run, err := a.newSharedRun(ctx, "apply", "previewing", userID, nil)
	if err != nil {
		t.Fatal(err)
	}
	run, status, msg := a.completeSharedPreview(ctx, key, userID, run.ID, devices, profile, live)
	if status != 0 || run.Status != "previewed" || len(run.Entries) != 1 || run.Entries[0].ChangeID == 0 {
		t.Fatalf("preview = %+v %d %s", run, status, msg)
	}
	if run.Summary != "1 device changes, 0 already match" {
		t.Errorf("summary = %q", run.Summary)
	}
	if _, status, _ = a.claimSharedRun(ctx, run.ID, userID, false); status != 0 {
		t.Fatalf("claim = %d", status)
	}
	if _, status, _ = a.claimSharedRun(ctx, run.ID, userID, false); status != http.StatusConflict {
		t.Errorf("second claim = %d, want 409", status)
	}
	var audits int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action IN ('shared_settings.preview','shared_settings.apply')`).Scan(&audits)
	if audits != 2 {
		t.Errorf("audit events = %d", audits)
	}
}

func TestSharedPreviewAcceptsDisruptiveProfileAndApplyNeedsAck(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	key, _ := encryptionKey()
	ctx := context.Background()
	cfg := uciConfig{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "5g",
		"wireless.default_radio0": "wifi-iface", "wireless.default_radio0.mode": "ap",
		"wireless.default_radio0.device": "radio0", "wireless.default_radio0.ssid": "Home Wi-Fi",
	}
	profile := []sharedSetting{{Key: wifiSharedKeyFor("Home Wi-Fi", "5g", "country"), ScopeKind: scopeAll, Value: "US"}}
	devices := []sharedDevice{{ID: deviceID, Name: "test-ap", Role: "access_point"}}
	run, _ := a.newSharedRun(ctx, "apply", "previewing", userID, nil)
	run, status, msg := a.completeSharedPreview(ctx, key, userID, run.ID, devices, profile,
		[]roamingLive{{ID: deviceID, Name: "test-ap", Cfg: cfg}})
	if status != 0 || run.Status != "previewed" || !run.Disruptive {
		t.Fatalf("disruptive preview = %+v %d %s", run, status, msg)
	}
	if _, status, _ = a.claimSharedRun(ctx, run.ID, userID, false); status != http.StatusBadRequest {
		t.Fatalf("apply without ack = %d", status)
	}
	if _, status, _ = a.claimSharedRun(ctx, run.ID, userID, true); status != 0 {
		t.Fatalf("apply with ack = %d", status)
	}
}

func TestSharedPreviewNothingToDoAndUnreadableBlocksApply(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	key, _ := encryptionKey()
	ctx := context.Background()
	profile := []sharedSetting{{Key: "system.timezone", ScopeKind: scopeAll, Value: "UTC"}}
	devices := []sharedDevice{{ID: deviceID, Name: "test-router", Role: "router"}}

	run, _ := a.newSharedRun(ctx, "apply", "previewing", userID, nil)
	run, status, msg := a.completeSharedPreview(ctx, key, userID, run.ID, devices, profile,
		[]roamingLive{{ID: deviceID, Name: "test-router", Cfg: sharedCfg("UTC", "", true, "")}})
	if status != 0 || run.Status != "nothing_to_do" {
		t.Fatalf("matching = %+v %d %s", run, status, msg)
	}

	run, _ = a.newSharedRun(ctx, "apply", "previewing", userID, nil)
	profile[0].Value = "EST5EDT"
	devices = append(devices, sharedDevice{ID: "00000000-0000-0000-0000-000000000009", Name: "ap-down", Role: "access_point"})
	run, status, msg = a.completeSharedPreview(ctx, key, userID, run.ID, devices, profile, []roamingLive{
		{ID: deviceID, Name: "test-router", Cfg: sharedCfg("UTC", "", true, "")},
		{ID: devices[1].ID, Name: "ap-down", ReadErr: "It could not be read."}})
	if status != 0 || run.Status != "previewed" {
		t.Fatal(status, msg)
	}
	if run.Entries[0].DeviceName != "ap-down" {
		t.Errorf("access points must come before the router: %+v", run.Entries)
	}
	if _, status, _ = a.claimSharedRun(ctx, run.ID, userID, false); status != http.StatusConflict {
		t.Errorf("claim with an unreadable device = %d, want 409", status)
	}
}

func TestSharedApplyBlockedWhileUndoPreparing(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	key, _ := encryptionKey()
	ctx := context.Background()
	run, _ := a.newSharedRun(ctx, "apply", "previewing", userID, nil)
	run, status, msg := a.completeSharedPreview(ctx, key, userID, run.ID, []sharedDevice{{ID: deviceID, Name: "r", Role: "router"}},
		[]sharedSetting{{Key: "system.timezone", ScopeKind: scopeAll, Value: "EST5EDT"}},
		[]roamingLive{{ID: deviceID, Name: "r", Cfg: sharedCfg("UTC", "", true, "")}})
	if status != 0 {
		t.Fatal(status, msg)
	}
	src := int64(run.ID)
	if _, err := a.newSharedRun(ctx, "undo", "preparing", userID, &src); err != nil {
		t.Fatal(err)
	}
	if _, status, _ = a.claimSharedRun(ctx, run.ID, userID, false); status != http.StatusConflict {
		t.Errorf("claim while an undo is preparing = %d, want 409", status)
	}
}

func TestSharedSettingSaveAnswersJSON(t *testing.T) {
	e := newAutoEnv(t)
	adminID := e.adminUser()
	req := adminReq(http.MethodPut, "/api/shared-settings",
		`{"key":"system.timezone","scope_kind":"all","scope_ref":"","value":"UTC"}`, "")
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: adminID, Role: "admin"}))
	rr := httptest.NewRecorder()
	e.a.putSharedSetting(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rr.Code, rr.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || out["ok"] != true {
		t.Fatalf("body = %q, err %v", rr.Body.String(), err)
	}
}

func TestSharedRunListMarksUndoneAfterUndoApplied(t *testing.T) {
	db := newEnrollmentTestDB(t)
	_, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ctx := context.Background()
	applied, _ := json.Marshal([]roamingEntry{{DeviceID: "d", DeviceName: "r", Status: entryApplied}})
	var srcID int64
	if err := db.QueryRow(ctx, `INSERT INTO shared_settings_runs (kind,status,entries,created_by) VALUES('apply','applied',$1,$2) RETURNING id`, applied, userID).Scan(&srcID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO shared_settings_runs (kind,status,source_run_id,entries,created_by) VALUES('undo','applied',$1,$2,$3)`, srcID, applied, userID); err != nil {
		t.Fatal(err)
	}
	runs, err := a.loadSharedRuns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range runs {
		if r.ID == srcID && (!r.Undone || r.CanUndo) {
			t.Errorf("source run after applied undo: undone=%v can_undo=%v", r.Undone, r.CanUndo)
		}
	}
}

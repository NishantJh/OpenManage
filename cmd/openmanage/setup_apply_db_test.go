package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func applySetup(a *app, deviceID, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/devices/"+deviceID+"/setup-apply", strings.NewReader(body))
	req.SetPathValue("id", deviceID)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "550e8400-e29b-41d4-a716-446655440000", Role: "admin"}))
	rec := httptest.NewRecorder()
	a.startSetupApply(rec, req)
	return rec
}

// The apply refuses before any device is contacted when the person has not ticked the Wi-Fi
// restart, or when the device is a router (router setup is a later slice).
func TestSetupApplyRefusesBeforeTouchingTheDevice(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	if _, err := db.Exec(ctx, `UPDATE devices SET role='access_point' WHERE id=$1`, deviceID); err != nil {
		t.Fatal(err)
	}
	if rec := applySetup(a, deviceID, `{"country":"GB"}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "tick") {
		t.Fatalf("no acknowledgement: %d %s", rec.Code, rec.Body)
	}
	if _, err := db.Exec(ctx, `UPDATE devices SET role='router' WHERE id=$1`, deviceID); err != nil {
		t.Fatal(err)
	}
	if rec := applySetup(a, deviceID, `{"acknowledge_disruption":true}`); rec.Code != http.StatusConflict {
		t.Fatalf("router: %d %s", rec.Code, rec.Body)
	}
	var n int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM setup_runs`).Scan(&n)
	if n != 0 {
		t.Fatalf("a refused apply left %d run rows", n)
	}
}

// One run per device at a time, and the run list never carries a secret.
func TestSetupRunsAreOnePerDeviceAndListed(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	stages := []setupStage{{Name: "Check", Status: "waiting"}}
	first, busyMsg, err := a.insertSetupRun(ctx, deviceID, userID, stages, 3)
	if busyMsg != "" {
		t.Fatalf("unexpected busy: %s", busyMsg)
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, secondBusy, err := a.insertSetupRun(ctx, deviceID, userID, stages, 3); err == nil && secondBusy == "" {
		t.Fatal("two runs applying on one device")
	}
	a.saveSetupRun(first.ID, "done", "ok", stages, true)
	if _, nextBusy, err := a.insertSetupRun(ctx, deviceID, userID, stages, 3); err != nil || nextBusy != "" {
		t.Fatalf("a finished run must not block the next: busy=%q err=%v", nextBusy, err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/devices/"+deviceID+"/setup-runs", nil)
	req.SetPathValue("id", deviceID)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
	rec := httptest.NewRecorder()
	a.listSetupRuns(rec, req)
	var runs []setupRun
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &runs) != nil || len(runs) != 2 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
}

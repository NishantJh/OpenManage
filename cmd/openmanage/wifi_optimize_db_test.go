package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestWifiOptimizeOneLiveRun covers the one-apply index: a second applying or undoing run is
// refused, while ordinary previews are still allowed alongside it.
func TestWifiOptimizeOneLiveRun(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `INSERT INTO wifi_optimize_runs(status,expires_at)
		VALUES('applying',NOW() + INTERVAL '10 minutes')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO wifi_optimize_runs(status,expires_at)
		VALUES('undoing',NOW() + INTERVAL '10 minutes')`); err == nil {
		t.Fatal("a second live run was accepted")
	}
	if _, err := db.Exec(ctx, `INSERT INTO wifi_optimize_runs(status,expires_at)
		VALUES('previewed',NOW() + INTERVAL '10 minutes')`); err != nil {
		t.Fatalf("a previewed run should be allowed: %v", err)
	}
}

// TestWifiOptimizePreviewIsSingleFlight covers the double-click guard: a preview that is still
// being prepared refuses a second one instead of reading the fleet twice.
func TestWifiOptimizePreviewIsSingleFlight(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `INSERT INTO users(id,username,password_hash,role)
		VALUES($1,'optimize','x','admin')`, testUserID); err != nil {
		t.Fatal(err)
	}
	a := &app{db: db}
	first, err := a.newOptimizeRun(ctx, testUserID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != "previewing" || first.ID == 0 {
		t.Fatalf("first run = %+v", first)
	}
	if _, err := a.newOptimizeRun(ctx, testUserID); !errors.Is(err, errOptimizePreviewBusy) {
		t.Fatalf("second run error = %v, want busy", err)
	}
}

// TestWifiOptimizeExpiredAndInterrupted covers the read-time reaper: an old preview becomes
// expired, and a preview interrupted by a restart fails with a retry hint.
func TestWifiOptimizeExpiredAndInterrupted(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	a := &app{db: db}
	var expiredID, interruptedID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_optimize_runs(status,expires_at)
		VALUES('previewed',NOW() - INTERVAL '1 minute') RETURNING id`).Scan(&expiredID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO wifi_optimize_runs(status,created_at,expires_at)
		VALUES('previewing',NOW() - INTERVAL '45 minutes',NOW() + INTERVAL '10 minutes') RETURNING id`).Scan(&interruptedID); err != nil {
		t.Fatal(err)
	}
	if err := reapWifiOptimizeRuns(ctx, db); err != nil {
		t.Fatal(err)
	}
	view, err := a.loadOptimizeRun(ctx, expiredID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != "expired" {
		t.Fatalf("expired run status = %q", view.Status)
	}
	view, err = a.loadOptimizeRun(ctx, interruptedID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != "failed" || view.Detail == "" {
		t.Fatalf("interrupted run = %+v", view)
	}
}

// TestWifiOptimizeFinishExtendsExpiry covers the review finding that a slow preview must stay
// usable for a full TTL after it is ready, not expire during preparation.
func TestWifiOptimizeFinishExtendsExpiry(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	a := &app{db: db}
	var runID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_optimize_runs(status,expires_at)
		VALUES('previewing',NOW() + INTERVAL '1 second') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	if err := a.finishOptimizePreview(ctx, runID, nil, nil, []string{"note", "note"}); err != nil {
		t.Fatal(err)
	}
	view, err := a.readOptimizeRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != "previewed" || time.Until(view.ExpiresAt) < 9*time.Minute {
		t.Fatalf("finished run = %+v", view)
	}
	if len(view.Notes) != 1 || view.Notes[0] != "note" {
		t.Fatalf("notes = %v", view.Notes)
	}
}

// TestWifiOptimizeFinishAfterReapLeavesNoItems covers the race with the reaper: if the run is
// no longer previewing, finishing must not leave orphan items behind.
func TestWifiOptimizeFinishAfterReapLeavesNoItems(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	a := &app{db: db}
	var runID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_optimize_runs(status,expires_at)
		VALUES('previewing',NOW() + INTERVAL '10 minutes') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE wifi_optimize_runs SET status='failed' WHERE id=$1`, runID); err != nil {
		t.Fatal(err)
	}
	err := a.finishOptimizePreview(ctx, runID, []optimizePlannedItem{{Kind: "roaming", SSID: "Home",
		Changes: []advisorRadioItem{{Setting: "ieee80211r", NewValue: "1"}}}}, nil, nil)
	if err == nil {
		t.Fatal("finishing a failed run was accepted")
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM wifi_optimize_items WHERE run_id=$1`, runID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("orphan items = %d", n)
	}
}

// TestWifiOptimizeRunViewShape covers the view contract the UI depends on: titles, the
// disconnect notice, every item unselected, skipped reasons and flattened roaming changes.
func TestWifiOptimizeRunViewShape(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	a := &app{db: db}
	var runID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_optimize_runs(status,expires_at,skipped,notes)
		VALUES('previewed',NOW() + INTERVAL '10 minutes',
			'[{"device_name":"Upstairs AP","item":"Transmit power","reason":"automatic"}]'::jsonb,
			'["One access point has no stored snapshot."]'::jsonb) RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO wifi_optimize_items(run_id,position,kind,ssid,changes,notice,status)
		VALUES($1,1,'roaming','Home',
			'[{"setting":"ieee80211r","label":"Living room AP · Fast roaming (802.11r)","old_value":"0","new_value":"1"}]'::jsonb,
			'Phones and laptops on Living room AP drop Wi-Fi for about 20 seconds, then reconnect.','planned')`, runID); err != nil {
		t.Fatal(err)
	}
	view, err := a.loadOptimizeRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != "previewed" || len(view.Items) != 1 || len(view.Skipped) != 1 || len(view.Notes) != 1 {
		t.Fatalf("view = %+v", view)
	}
	item := view.Items[0]
	if item.Title != "Improve roaming for Home" || item.Kind != "roaming" || item.SSID != "Home" {
		t.Fatalf("item = %+v", item)
	}
	if item.Risk != "disconnect" || item.Selected {
		t.Fatalf("risk/selected = %q/%v", item.Risk, item.Selected)
	}
	if len(item.Changes) != 1 || item.Changes[0].Setting != "ieee80211r" || item.Changes[0].NewValue != "1" {
		t.Fatalf("changes = %+v", item.Changes)
	}
	if item.Notice == "" {
		t.Fatal("notice is empty")
	}
}

// TestWifiOptimizeHandlersValidateAccess covers the small handler contract: bad ids, unknown
// runs and non-admin roles never reach the loader.
func TestWifiOptimizeHandlersValidateAccess(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	request := func(method, target, id, role string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil)
		if id != "" {
			req.SetPathValue("id", id)
		}
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: testUserID, Role: role}))
		rec := httptest.NewRecorder()
		a.getWifiOptimize(rec, req)
		return rec
	}
	if rec := request(http.MethodGet, "/api/wifi/optimize/999999", "999999", "admin"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown run = %d", rec.Code)
	}
	if rec := request(http.MethodGet, "/api/wifi/optimize/1", "1", "readonly"); rec.Code != http.StatusForbidden {
		t.Fatalf("readonly = %d", rec.Code)
	}
	if rec := request(http.MethodGet, "/api/wifi/optimize/nope", "nope", "admin"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad id = %d", rec.Code)
	}
}

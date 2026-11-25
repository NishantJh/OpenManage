package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// TestSharedWifiClaimAndSweep covers the parts that only a real schema can show: one claim
// per change, the preview lifetime being enforced, and a restart or crash not leaving a
// sealed working copy or a running row behind.
func TestSharedWifiRunClaimMovesOnce(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	var runID int64
	if err := db.QueryRow(ctx, `INSERT INTO shared_wifi_runs (status,entries,warnings) VALUES('previewed','[]','[]') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	rules := fleetClaimRules{ConflictUsed: "used", NotFound: "not found", Internal: "internal"}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	run, code, msg := claimFleetPreview(ctx, tx, "shared_wifi_runs", sharedWifiRunColumns,
		" AND status='previewed'", "", nil, runID, rules, scanSharedWifiRun)
	if code != 0 || run.Status != "applying" {
		t.Fatalf("claim = (%d, %q), status %q; want applying", code, msg, run.Status)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	tx, err = db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, code, msg := claimFleetPreview(ctx, tx, "shared_wifi_runs", sharedWifiRunColumns,
		" AND status='previewed'", "", nil, runID, rules, scanSharedWifiRun); code != http.StatusConflict || msg != "used" {
		t.Fatalf("second claim = (%d, %q), want (409, used)", code, msg)
	}
	if _, code, msg := claimFleetPreview(ctx, tx, "shared_wifi_runs", sharedWifiRunColumns,
		" AND status='previewed'", "", nil, runID+1000000, rules, scanSharedWifiRun); code != http.StatusNotFound || msg != "not found" {
		t.Fatalf("missing claim = (%d, %q), want (404, not found)", code, msg)
	}
	var previewingID int64
	if err := db.QueryRow(ctx, `INSERT INTO shared_wifi_runs (status,entries,warnings) VALUES('previewing','[]','[]') RETURNING id`).Scan(&previewingID); err != nil {
		t.Fatal(err)
	}
	if err := failFleetRunRow(ctx, db, "shared_wifi_runs", previewingID, []string{"previewing", "applying"}, "stopped"); err != nil {
		t.Fatal(err)
	}
	var status, detail string
	if err := db.QueryRow(ctx, `SELECT status,detail FROM shared_wifi_runs WHERE id=$1`, previewingID).Scan(&status, &detail); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || detail != "stopped" {
		t.Fatalf("failed row = (%q, %q), want (failed, stopped)", status, detail)
	}
}

func TestSharedWifiClaimAndSweep(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ctx := context.Background()

	var changeID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,section,ssid,options,generated,status,created_by)
		VALUES($1,'default_radio0','Home WiFi',ARRAY['key']::text[],false,'previewed',$2) RETURNING id`, deviceID, userID).Scan(&changeID); err != nil {
		t.Fatal(err)
	}
	if code, msg := a.claimFleetWifiChange(ctx, changeID, deviceID, userID); code != 0 {
		t.Fatalf("first claim = %d %s", code, msg)
	}
	if code, _ := a.claimFleetWifiChange(ctx, changeID, deviceID, userID); code != http.StatusConflict {
		t.Fatalf("second claim = %d, want 409", code)
	}

	var staleID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,section,ssid,options,generated,status,created_by,created_at,new_ciphertext,old_ciphertext)
		VALUES($1,'default_radio0','Home WiFi',ARRAY['key']::text[],false,'previewed',$2,NOW() - INTERVAL '30 minutes',$3,$4) RETURNING id`,
		deviceID, userID, []byte{1}, []byte{2}).Scan(&staleID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO shared_wifi_runs (status,started_at,created_at) VALUES
		('applying', NOW() - INTERVAL '2 hours', NOW() - INTERVAL '2 hours'),
		('previewing', NULL, NOW() - INTERVAL '1 hour')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO template_runs (source_id,target_id,status,started_at)
		VALUES($1,$1,'applying',NOW() - INTERVAL '2 hours')`, deviceID); err != nil {
		t.Fatal(err)
	}
	a.sweepSharedWifiRuns(ctx)

	var status string
	var newCT, oldCT []byte
	if err := db.QueryRow(ctx, `SELECT status,new_ciphertext,old_ciphertext FROM wifi_secret_changes WHERE id=$1`, staleID).
		Scan(&status, &newCT, &oldCT); err != nil {
		t.Fatal(err)
	}
	if status != "expired" || len(newCT) != 0 || len(oldCT) != 0 {
		t.Fatalf("stale preview = %s %v %v, want expired with wiped values", status, newCT, oldCT)
	}
	var staleRuns int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM shared_wifi_runs WHERE status='failed'`).Scan(&staleRuns); err != nil {
		t.Fatal(err)
	}
	if staleRuns != 2 {
		t.Fatalf("failed shared runs = %d, want 2", staleRuns)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM template_runs WHERE status='failed'`).Scan(&staleRuns); err != nil {
		t.Fatal(err)
	}
	if staleRuns != 1 {
		t.Fatalf("failed template runs = %d, want 1", staleRuns)
	}
}

func TestSharedWifiSweepExpiresPreviewedAndFinishEntries(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ctx := context.Background()

	var stalePreviewID, freshPreviewID, applyID int64
	if err := db.QueryRow(ctx, `INSERT INTO shared_wifi_runs (status,created_at) VALUES('previewed',NOW() - INTERVAL '15 minutes') RETURNING id`).Scan(&stalePreviewID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO shared_wifi_runs (status,created_at) VALUES('previewed',NOW() - INTERVAL '2 minutes') RETURNING id`).Scan(&freshPreviewID); err != nil {
		t.Fatal(err)
	}
	a.sweepSharedWifiRuns(ctx)

	var staleStatus, freshStatus string
	var staleFinished bool
	if err := db.QueryRow(ctx, `SELECT status, finished_at IS NOT NULL FROM shared_wifi_runs WHERE id=$1`, stalePreviewID).Scan(&staleStatus, &staleFinished); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT status FROM shared_wifi_runs WHERE id=$1`, freshPreviewID).Scan(&freshStatus); err != nil {
		t.Fatal(err)
	}
	if staleStatus != "expired" || !staleFinished || freshStatus != "previewed" {
		t.Fatalf("previewed sweep = stale(%s, finished=%v) fresh(%s), want expired/true and previewed", staleStatus, staleFinished, freshStatus)
	}

	if err := db.QueryRow(ctx, `INSERT INTO shared_wifi_runs (status,started_at) VALUES('applying',NOW()) RETURNING id`).Scan(&applyID); err != nil {
		t.Fatal(err)
	}
	entries := []sharedWifiRunEntry{{DeviceID: deviceID, DeviceName: "test-router", Section: "default_radio0", Status: "applied"}}
	a.finishFleetRunEntries("shared_wifi_runs", "shared Wi-Fi run", applyID, "applied", "all selected devices were updated", entries,
		userID, "shared_settings.wifi_network.apply", "shared_settings", "",
		map[string]any{"run_id": applyID, "phase": "finished", "status": "applied"})

	var gotStatus, gotDetail string
	var rawEntries []byte
	var finished bool
	if err := db.QueryRow(ctx, `SELECT status, detail, entries, finished_at IS NOT NULL FROM shared_wifi_runs WHERE id=$1`, applyID).
		Scan(&gotStatus, &gotDetail, &rawEntries, &finished); err != nil {
		t.Fatal(err)
	}
	var gotEntries []sharedWifiRunEntry
	if err := json.Unmarshal(rawEntries, &gotEntries); err != nil {
		t.Fatal(err)
	}
	if gotStatus != "applied" || !finished || len(gotEntries) != 1 || gotEntries[0].DeviceID != deviceID {
		t.Fatalf("finished run = (%s, finished=%v, entries=%+v)", gotStatus, finished, gotEntries)
	}
	var audits int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='shared_settings.wifi_network.apply'`).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("audit count = %d (err=%v), want 1", audits, err)
	}
}

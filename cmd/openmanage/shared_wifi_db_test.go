package main

import (
	"context"
	"net/http"
	"testing"
)

// TestSharedWifiClaimAndSweep covers the parts that only a real schema can show: one claim
// per change, the preview lifetime being enforced, and a restart or crash not leaving a
// sealed working copy or a running row behind.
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

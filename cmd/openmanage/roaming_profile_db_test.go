package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

const roamingTestPassphrase = "SUPERSECRETPASS-do-not-store"

func roamingDBLive(deviceID string) []roamingLive {
	cfg := roamingCfg("Home", "psk2", roamingTestPassphrase, "5g", map[string]string{"ieee80211r": "0"})
	return []roamingLive{{ID: deviceID, Name: "test-router", Cfg: cfg, Pkg: classifyHostapd([]string{"wpad-mbedtls"})}}
}

func TestRoamingPreviewStoresBackupWithoutPassphrasesAndApplyAcknowledges(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	key, _ := encryptionKey()
	ctx := context.Background()

	run := mustNewRun(t, a, "apply", "previewing", userID, nil)
	run, status, msg := a.completeRoamingPreview(ctx, key, userID, run.ID, "Home", roamingDBLive(deviceID))
	if status != 0 || run.ID == 0 || run.Status != "previewed" || len(run.Entries) != 1 || run.Entries[0].ChangeID == 0 {
		t.Fatalf("preview = %+v %d %s", run, status, msg)
	}
	// The backup holds the old value and "absent".
	var stored string
	if err := db.QueryRow(ctx, `SELECT entries::text FROM roaming_profile_runs WHERE id=$1`, run.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stored, `"before": "0"`) || !strings.Contains(stored, `"before": null`) {
		t.Errorf("backup missing old/absent values: %s", stored)
	}
	// No passphrase in any table the feature writes.
	for _, q := range []string{
		`SELECT COALESCE(string_agg(r::text,' '),'') FROM roaming_profile_runs r`,
		`SELECT COALESCE(string_agg(c::text,' '),'') FROM config_changes c`,
		`SELECT COALESCE(string_agg(e::text,' '),'') FROM audit_events e`,
	} {
		var text string
		if err := db.QueryRow(ctx, q).Scan(&text); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, roamingTestPassphrase) {
			t.Errorf("passphrase found by %s", q)
		}
	}
	var audit string
	if err := db.QueryRow(ctx, `SELECT details::text FROM audit_events WHERE action='wifi.roaming_profile.preview'`).Scan(&audit); err != nil || !strings.Contains(audit, deviceID) {
		t.Fatalf("audit = %q %v", audit, err)
	}
	// The per-access-point batch is stored unacknowledged.
	var acked bool
	if err := db.QueryRow(ctx, `SELECT disruption_acknowledged FROM config_changes WHERE id=$1`, run.Entries[0].ChangeID).Scan(&acked); err != nil || acked {
		t.Fatalf("batch acknowledged before the tickbox: %v %v", acked, err)
	}

	claimed, status, msg := a.claimRoamingRun(ctx, run.ID, userID)
	if status != 0 || claimed.Status != "applying" {
		t.Fatalf("claim = %+v %d %s", claimed, status, msg)
	}
	if err := db.QueryRow(ctx, `SELECT disruption_acknowledged FROM config_changes WHERE id=$1`, run.Entries[0].ChangeID).Scan(&acked); err != nil || !acked {
		t.Fatalf("apply did not record the acknowledgement: %v %v", acked, err)
	}
	if _, status, _ = a.claimRoamingRun(ctx, run.ID, userID); status != http.StatusConflict {
		t.Errorf("second claim = %d, want 409", status)
	}
}

func TestRoamingNothingToDoStoresNothing(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	key, _ := encryptionKey()
	live := roamingDBLive(deviceID)
	live[0].Pkg = classifyHostapd([]string{"wpad-mini"})
	run := mustNewRun(t, a, "apply", "previewing", userID, nil)
	run, status, _ := a.completeRoamingPreview(context.Background(), key, userID, run.ID, "Home", live)
	var n int
	_ = db.QueryRow(context.Background(), `SELECT count(*) FROM config_changes`).Scan(&n)
	if status != 0 || run.Status != "nothing_to_do" || n != 0 || run.Entries[0].Status != entrySkipped {
		t.Fatalf("run = %+v batches=%d", run, n)
	}
}

func TestRoamingUndoBuildsRestoreBatchesAndSingleRunAtATime(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	key, _ := encryptionKey()
	ctx := context.Background()

	live := roamingDBLive(deviceID)
	run := mustNewRun(t, a, "apply", "previewing", userID, nil)
	run, status, msg := a.completeRoamingPreview(ctx, key, userID, run.ID, "Home", live)
	if status != 0 {
		t.Fatal(status, msg)
	}
	if _, status, msg = a.claimRoamingRun(ctx, run.ID, userID); status != 0 {
		t.Fatal(status, msg)
	}
	// Pretend the access point applied: entries applied, live config in the applied state.
	run.Entries[0].Status = entryApplied
	a.finishRoamingRun(run.ID, userID, run, "applied", "All access points finished.")
	applied := uciConfig{}
	for k, v := range live[0].Cfg {
		applied[k] = v
	}
	for _, s := range run.Entries[0].Sections {
		for _, c := range s.Changes {
			applied["wireless."+s.Section+"."+c.Option] = *c.After
		}
	}

	runs, err := a.loadRoamingRuns(ctx)
	if err != nil || len(runs) != 1 || !runs[0].CanUndo || runs[0].Status != "applied" {
		t.Fatalf("history = %+v %v", runs, err)
	}
	pending := mustNewRun(t, a, "undo", "preparing", userID, &runs[0].ID)
	undo, status, msg := a.completeRoamingUndo(ctx, key, userID, pending.ID, runs[0], []roamingLive{{ID: deviceID, Name: "test-router", Cfg: applied}})
	if status != 0 || undo.Kind != "undo" || undo.Status != "applying" || undo.Entries[0].ChangeID == 0 {
		t.Fatalf("undo = %+v %d %s", undo, status, msg)
	}
	var batch string
	var acked bool
	if err := db.QueryRow(ctx, `SELECT batch_changes::text, disruption_acknowledged FROM config_changes WHERE id=$1`, undo.Entries[0].ChangeID).Scan(&batch, &acked); err != nil {
		t.Fatal(err)
	}
	if !acked || !strings.Contains(batch, `"remove": true`) || !strings.Contains(batch, `"new_value": "0"`) || strings.Contains(batch, roamingTestPassphrase) {
		t.Errorf("undo batch = %s acked=%v", batch, acked)
	}
	// Only one roaming run may apply at a time.
	second := mustNewRun(t, a, "undo", "preparing", userID, &runs[0].ID)
	if _, status, _ = a.completeRoamingUndo(ctx, key, userID, second.ID, runs[0], []roamingLive{{ID: deviceID, Name: "test-router", Cfg: applied}}); status != http.StatusConflict {
		t.Errorf("second concurrent run = %d, want 409", status)
	}
	// Finishing the undo marks the source as undone.
	undo.Entries[0].Status = entryApplied
	a.finishRoamingRun(undo.ID, userID, undo, "applied", "done")
	runs, _ = a.loadRoamingRuns(ctx)
	for _, r := range runs {
		if r.ID == run.ID && (r.CanUndo || !r.Undone) {
			t.Errorf("source after undo = %+v", r)
		}
	}
	var audits int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action IN ('wifi.roaming_profile.apply','wifi.roaming_profile.undo')`).Scan(&audits)
	if audits != 4 {
		t.Errorf("audit events = %d, want start+finish for apply and undo", audits)
	}
}

func mustNewRun(t *testing.T, a *app, kind, status, userID string, source *int64) roamingRun {
	t.Helper()
	run, err := a.newRoamingRun(context.Background(), kind, "Home", status, userID, source)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestRoamingApplyIsBlockedByUnreadableAccessPoints(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	key, _ := encryptionKey()
	ctx := context.Background()
	live := append(roamingDBLive(deviceID), roamingLive{ID: "other", Name: "ap-down", ReadErr: "It could not be read."})
	run := mustNewRun(t, a, "apply", "previewing", userID, nil)
	run, status, msg := a.completeRoamingPreview(ctx, key, userID, run.ID, "Home", live)
	if status != 0 || run.Status != "previewed" {
		t.Fatal(status, msg)
	}
	if _, status, _ = a.claimRoamingRun(ctx, run.ID, userID); status != http.StatusConflict {
		t.Fatalf("claim with an unreadable AP = %d, want 409", status)
	}
	var st string
	_ = db.QueryRow(ctx, `SELECT status FROM roaming_profile_runs WHERE id=$1`, run.ID).Scan(&st)
	if st != "previewed" {
		t.Errorf("run status after a refused claim = %s", st)
	}
}

func TestRoamingUndoCannotBeStartedTwice(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	key, _ := encryptionKey()
	ctx := context.Background()
	run := mustNewRun(t, a, "apply", "previewing", userID, nil)
	run, _, _ = a.completeRoamingPreview(ctx, key, userID, run.ID, "Home", roamingDBLive(deviceID))
	if _, status, msg := a.claimRoamingRun(ctx, run.ID, userID); status != 0 {
		t.Fatal(status, msg)
	}
	run.Entries[0].Status = entryApplied
	a.finishRoamingRun(run.ID, userID, run, "applied", "done")
	if _, status, msg := a.startRoamingUndo(ctx, run.ID, userID); status != 0 {
		t.Fatal(status, msg)
	}
	if _, status, _ := a.startRoamingUndo(ctx, run.ID, userID); status != http.StatusConflict {
		t.Errorf("second undo start = %d, want 409", status)
	}
}

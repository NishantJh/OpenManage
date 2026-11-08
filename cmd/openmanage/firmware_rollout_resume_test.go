package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPlanFirmwareRolloutResume(t *testing.T) {
	requeue, blockers := planFirmwareRolloutResume([]firmwareRolloutMember{
		{DeviceID: "a", DeviceName: "a", Status: "done"},
		{DeviceID: "b", DeviceName: "b", Status: "stopped"},
		{DeviceID: "c", DeviceName: "c", Status: "queued"},
	})
	if len(blockers) != 0 || len(requeue) != 1 || requeue[0] != "b" {
		t.Fatalf("stopped before flash should requeue: %v %v", requeue, blockers)
	}
	for _, m := range []firmwareRolloutMember{
		{DeviceName: "x", Status: "needs_attention"},
		{DeviceName: "x", Status: "done_with_warnings"},
		{DeviceName: "x", Status: "stopped", FlashSent: true},
		{DeviceName: "x", Status: "flashing"},
		{DeviceName: "x", Status: "verifying"},
		{DeviceName: "x", Status: "preparing"},
	} {
		if _, blockers := planFirmwareRolloutResume([]firmwareRolloutMember{m}); len(blockers) != 1 {
			t.Fatalf("%s (flash sent %v) must block resume", m.Status, m.FlashSent)
		}
	}
}

func TestFirmwareRolloutResumeStatus(t *testing.T) {
	cases := []struct {
		batch          int
		started, acked bool
		want           string
	}{
		{0, false, false, "awaiting_canary"},
		{0, true, false, "canary_running"},
		{0, true, true, "awaiting_batch"},
		{2, false, false, "batch_running"},
		{2, true, false, "batch_running"},
		{2, true, true, "awaiting_batch"},
	}
	for _, c := range cases {
		if got := firmwareRolloutResumeStatus(c.batch, c.started, c.acked); got != c.want {
			t.Errorf("batch %d started %v acked %v: got %s want %s", c.batch, c.started, c.acked, got, c.want)
		}
	}
}

func TestFirmwareRolloutGuidanceNeverSuggestsResendingFlash(t *testing.T) {
	g := firmwareRolloutRecoveryGuidance(firmwareRolloutMember{Status: "needs_attention"})
	if !strings.Contains(g, "Do not send the flash again") {
		t.Fatalf("needs_attention guidance must forbid re-flashing: %q", g)
	}
	if firmwareRolloutRecoveryGuidance(firmwareRolloutMember{Status: "stopped", FlashSent: true}) == firmwareRolloutRecoveryGuidance(firmwareRolloutMember{Status: "stopped"}) {
		t.Fatal("stopped guidance must differ by whether the flash was sent")
	}
}

type resumeFixture struct {
	db        *pgxpool.Pool
	app       *app
	userID    string
	rolloutID int64
}

// newResumeFixture seeds a paused rollout with a canary (batch 0) in canaryStatus
// and one queued member in batch 1. upgradeStatus/flashSent describe the canary job.
func newResumeFixture(t *testing.T, currentBatch int, rolloutStatus, canaryStatus, upgradeStatus string, flashSent, acked bool) resumeFixture {
	t.Helper()
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	deviceID, userID := seedDeviceAndUser(t, db)
	var otherID string
	if err := db.QueryRow(ctx, `INSERT INTO devices(name,address,model,status) VALUES('second','192.0.2.2','x','online') RETURNING id::text`).Scan(&otherID); err != nil {
		t.Fatal(err)
	}
	var rid int64
	if err := db.QueryRow(ctx, `INSERT INTO firmware_rollouts(version,status,canary_device_id,created_by,current_batch,pause_reason,started_at)
		VALUES('25.12.2',$3,$1,$2,$4,'a flash failed',NOW()) RETURNING id`, deviceID, userID, rolloutStatus, currentBatch).Scan(&rid); err != nil {
		t.Fatal(err)
	}
	var upID int64
	flash := "NULL"
	if flashSent {
		flash = "NOW()"
	}
	ack := "NULL"
	if acked {
		ack = "NOW()"
	}
	if err := db.QueryRow(ctx, `INSERT INTO firmware_upgrades(device_id,version,status,created_by,flash_sent_at,acknowledged_at)
		VALUES($1,'25.12.2',$2,$3,`+flash+`,`+ack+`) RETURNING id`, deviceID, upgradeStatus, userID).Scan(&upID); err != nil {
		t.Fatal(err)
	}
	insert := `INSERT INTO firmware_rollout_devices(rollout_id,device_id,device_id_snapshot,device_name,model,current_release,board_name,target,
		inventory_id,inventory_digest,inventory_manifest,inventory_verified_at,desired_package_set_revision,batch_number,position,status,upgrade_id)
		VALUES($1,$2,$2,$3,'x','24.10.4','generic','x86/64',1,'d','{}'::jsonb,NOW(),0,$4,0,$5,$6)`
	if _, err := db.Exec(ctx, insert, rid, deviceID, "canary", 0, canaryStatus, &upID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, insert, rid, otherID, "second", 1, "queued", nil); err != nil {
		t.Fatal(err)
	}
	return resumeFixture{db: db, app: &app{db: db}, userID: userID, rolloutID: rid}
}

func (f resumeFixture) resume(role string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.SetPathValue("rollout", strconv.FormatInt(f.rolloutID, 10))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: f.userID, Role: role}))
	rec := httptest.NewRecorder()
	f.app.resumeFirmwareRollout(rec, req)
	return rec
}

func (f resumeFixture) state(t *testing.T) (status, canaryStatus string, canaryHasJob bool, audits int) {
	t.Helper()
	ctx := context.Background()
	if err := f.db.QueryRow(ctx, `SELECT status FROM firmware_rollouts WHERE id=$1`, f.rolloutID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow(ctx, `SELECT status,upgrade_id IS NOT NULL FROM firmware_rollout_devices WHERE rollout_id=$1 AND batch_number=0`, f.rolloutID).Scan(&canaryStatus, &canaryHasJob); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='firmware.rollout_resume'`).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	return
}

func TestResumeRequeuesDeviceStoppedBeforeFlash(t *testing.T) {
	f := newResumeFixture(t, 0, "paused", "stopped", "stopped", false, false)
	if rec := f.resume("admin"); rec.Code != http.StatusOK {
		t.Fatalf("resume: %d %s", rec.Code, rec.Body)
	}
	status, canary, hasJob, audits := f.state(t)
	if status != "awaiting_canary" || canary != "queued" || hasJob || audits != 1 {
		t.Fatalf("status=%s canary=%s hasJob=%v audits=%d", status, canary, hasJob, audits)
	}
	var reason string
	_ = f.db.QueryRow(context.Background(), `SELECT pause_reason FROM firmware_rollouts WHERE id=$1`, f.rolloutID).Scan(&reason)
	if reason != "" {
		t.Fatalf("pause reason should clear: %q", reason)
	}
}

func TestResumeRefusedWhenFlashMayHaveBeenSent(t *testing.T) {
	for name, f := range map[string]resumeFixture{
		"needs_attention":    newResumeFixture(t, 0, "paused", "needs_attention", "needs_attention", true, false),
		"stopped_after_send": newResumeFixture(t, 0, "paused", "stopped", "stopped", true, false),
		"still_flashing":     newResumeFixture(t, 0, "paused", "flashing", "flashing", true, false),
	} {
		rec := f.resume("admin")
		if rec.Code != http.StatusConflict {
			t.Fatalf("%s: want 409, got %d %s", name, rec.Code, rec.Body)
		}
		status, canary, hasJob, audits := f.state(t)
		if status != "paused" || !hasJob || audits != 0 {
			t.Fatalf("%s: rollout must stay paused and untouched: status=%s canary=%s job=%v audits=%d", name, status, canary, hasJob, audits)
		}
	}
}

func TestResumeOnlyWhenPausedAndAdmin(t *testing.T) {
	f := newResumeFixture(t, 0, "canary_running", "ready", "ready", false, false)
	if rec := f.resume("admin"); rec.Code != http.StatusConflict {
		t.Fatalf("running rollout cannot be resumed: %d", rec.Code)
	}
	g := newResumeFixture(t, 0, "paused", "stopped", "stopped", false, false)
	if rec := g.resume("operator"); rec.Code != http.StatusForbidden {
		t.Fatalf("operator must not resume: %d", rec.Code)
	}
	if status, _, _, _ := g.state(t); status != "paused" {
		t.Fatalf("status changed: %s", status)
	}
}

func TestResumeKeepsStartedCanaryAndGatesNextBatch(t *testing.T) {
	// Canary prepared but not yet flashed, plan was paused by hand: back to canary_running.
	f := newResumeFixture(t, 0, "paused", "ready", "ready", false, false)
	if rec := f.resume("admin"); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if status, canary, hasJob, _ := f.state(t); status != "canary_running" || canary != "ready" || !hasJob {
		t.Fatalf("status=%s canary=%s job=%v", status, canary, hasJob)
	}
	// Canary done and acknowledged while paused: next group still needs an explicit advance.
	g := newResumeFixture(t, 0, "paused", "done", "done", true, true)
	if rec := g.resume("admin"); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if status, _, _, _ := g.state(t); status != "awaiting_batch" {
		t.Fatalf("status=%s", status)
	}
}

func TestResumeRefusedForNeverStartedPlan(t *testing.T) {
	f := newResumeFixture(t, 0, "paused", "queued", "stopped", false, false)
	if _, err := f.db.Exec(context.Background(), `UPDATE firmware_rollouts SET started_at=NULL WHERE id=$1`, f.rolloutID); err != nil {
		t.Fatal(err)
	}
	if rec := f.resume("admin"); rec.Code != http.StatusConflict {
		t.Fatalf("never-started plan must not resume: %d %s", rec.Code, rec.Body)
	}
	if status, _, _, _ := f.state(t); status != "paused" {
		t.Fatalf("status=%s", status)
	}
}

func TestCancelStaysBlockedAfterRequeue(t *testing.T) {
	f := newResumeFixture(t, 0, "paused", "stopped", "stopped", false, false)
	if rec := f.resume("admin"); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.SetPathValue("rollout", strconv.FormatInt(f.rolloutID, 10))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: f.userID, Role: "admin"}))
	rec := httptest.NewRecorder()
	f.app.cancelFirmwareRollout(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("cancel must stay blocked once a device job started: %d %s", rec.Code, rec.Body)
	}
}

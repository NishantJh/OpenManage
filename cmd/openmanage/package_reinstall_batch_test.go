package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPackageStepBusySQLOnlyOwnBatchIsExcluded(t *testing.T) {
	if strings.Contains(packageStepBusySQL(false), "package_reinstall_batches") {
		t.Error("a batch's own steps must not be blocked by the batch")
	}
	if !strings.Contains(packageStepBusySQL(true), "package_reinstall_batches") {
		t.Error("a new batch must be blocked by a running batch")
	}
	if !strings.Contains(packageInstallRunningSQL, "package_reinstall_batches") {
		t.Error("other jobs must be blocked while a batch runs between steps")
	}
}

func TestPackageReinstallBatchRequest(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	deviceID, userID := seedDeviceAndUser(t, db)
	post := func(role string, req packageReinstallBatchRequest) *httptest.ResponseRecorder {
		body, _ := json.Marshal(req)
		r := httptest.NewRequest(http.MethodPost, "/x", bytes.NewReader(body))
		r.SetPathValue("id", deviceID)
		r = r.WithContext(context.WithValue(r.Context(), userContextKey, authUser{ID: userID, Role: role}))
		w := httptest.NewRecorder()
		a.startPackageReinstallBatch(w, r)
		return w
	}
	valid := packageReinstallBatchRequest{ConfirmName: "test-router", AcknowledgeScripts: true}
	if got := post("operator", valid).Code; got != http.StatusForbidden {
		t.Fatalf("operator status=%d, want forbidden", got)
	}

	// Nothing has been flashed, so nothing is missing.
	if got := post("admin", valid).Code; got != http.StatusConflict {
		t.Fatalf("no candidates status=%d, want conflict", got)
	}

	if _, err := db.Exec(ctx, `INSERT INTO package_sources (name, version, arch, format, sha256, size, file, info, status, confirmed_at)
		VALUES ('luci-theme-fluent','2.0','noarch','apk',$1,1,'x','{}','confirmed',NOW())`, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	m := firmwareManifest{PackageManager: "apk", Arch: "x86_64"}
	if _, err := db.Exec(ctx, `INSERT INTO firmware_inventories (device_id, manifest, digest) VALUES ($1,$2,'d')`, deviceID, mustJSON(t, m)); err != nil {
		t.Fatal(err)
	}
	plan := mustJSON(t, firmwarePlan{Unavailable: []string{"luci-theme-fluent"}})
	if _, err := db.Exec(ctx, `INSERT INTO firmware_upgrades (device_id, version, status, plan, created_by) VALUES ($1,'25.12.2','done_with_warnings',$2,$3)`, deviceID, plan, userID); err != nil {
		t.Fatal(err)
	}

	var wantIDs []int64
	var sid int64
	if err := db.QueryRow(ctx, "SELECT id FROM package_sources WHERE name='luci-theme-fluent'").Scan(&sid); err != nil {
		t.Fatal(err)
	}
	wantIDs = []int64{sid}
	stale := valid
	stale.SourceIDs = []int64{sid + 1000}
	if got := post("admin", stale).Code; got != http.StatusConflict {
		t.Fatalf("stale list status=%d, want conflict", got)
	}
	valid.SourceIDs = wantIDs

	bad := valid
	bad.ConfirmName = "wrong"
	if got := post("admin", bad).Code; got != http.StatusBadRequest {
		t.Fatalf("wrong device name status=%d", got)
	}
	bad = valid
	bad.AcknowledgeScripts = false
	if got := post("admin", bad).Code; got != http.StatusBadRequest {
		t.Fatalf("missing acknowledgement status=%d", got)
	}
	var started int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM package_reinstall_batches").Scan(&started); err != nil || started != 0 {
		t.Fatalf("rejected requests must not create a batch: %d %v", started, err)
	}

	w := post("admin", valid)
	if w.Code != http.StatusAccepted {
		t.Fatalf("valid request status=%d body=%s", w.Code, w.Body)
	}
	var batch packageReinstallBatch
	if err := json.Unmarshal(w.Body.Bytes(), &batch); err != nil || len(batch.SourceIDs) != 1 {
		t.Fatalf("batch=%+v err=%v", batch, err)
	}
	// The test device is not enrolled, so the install fails and the batch stops at it.
	deadline := time.Now().Add(10 * time.Second)
	var status, detail string
	for {
		_ = db.QueryRow(ctx, "SELECT status, detail FROM package_reinstall_batches WHERE id=$1", batch.ID).Scan(&status, &detail)
		if status == "stopped" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("batch %d status=%q, want stopped", batch.ID, status)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(detail, "stopped after 0 of 1") {
		t.Errorf("detail=%q", detail)
	}
	var linked, audited int
	_ = db.QueryRow(ctx, "SELECT count(*) FROM package_installs WHERE batch_id=$1", batch.ID).Scan(&linked)
	_ = db.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE action='device.package_reinstall_batch'").Scan(&audited)
	if linked != 1 || audited != 1 {
		t.Errorf("linked installs=%d audit events=%d, want 1 and 1", linked, audited)
	}

	// A running batch blocks a second batch and a single install, and recovery ends it.
	if _, err := db.Exec(ctx, "INSERT INTO package_reinstall_batches (device_id, source_ids) VALUES ($1,'[1]')", deviceID); err != nil {
		t.Fatal(err)
	}
	if got := post("admin", valid).Code; got != http.StatusConflict {
		t.Fatalf("second batch status=%d, want conflict", got)
	}
	if err := a.recoverPackageReinstallBatches(ctx, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	var running int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM package_reinstall_batches WHERE status='running'").Scan(&running); err != nil || running != 0 {
		t.Fatalf("running batches=%d err=%v", running, err)
	}
}

// seedReinstallBatchDevice adds n confirmed apk sources, a newest inventory and a finished
// upgrade that left all of them missing.
func seedReinstallBatchDevice(t *testing.T, a *app, n int) (deviceID, userID string, sourceIDs []int64) {
	t.Helper()
	ctx := context.Background()
	deviceID, userID = seedDeviceAndUser(t, a.db)
	names := []string{}
	for i := 0; i < n; i++ {
		name := "luci-theme-" + string(rune('a'+i))
		var id int64
		if err := a.db.QueryRow(ctx, `INSERT INTO package_sources (name, version, arch, format, sha256, size, file, info, status, confirmed_at)
			VALUES ($1,'1','noarch','apk',$2,1,'x','{}','confirmed',NOW()) RETURNING id`, name, strings.Repeat(string(rune('a'+i)), 64)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		sourceIDs = append(sourceIDs, id)
		names = append(names, name)
	}
	m := firmwareManifest{PackageManager: "apk", Arch: "x86_64"}
	if _, err := a.db.Exec(ctx, `INSERT INTO firmware_inventories (device_id, manifest, digest) VALUES ($1,$2,'d')`, deviceID, mustJSON(t, m)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO firmware_upgrades (device_id, version, status, plan, created_by) VALUES ($1,'25.12.2','done_with_warnings',$2,$3)`,
		deviceID, mustJSON(t, firmwarePlan{Unavailable: names}), userID); err != nil {
		t.Fatal(err)
	}
	return deviceID, userID, sourceIDs
}

func waitBatch(t *testing.T, a *app, id int64) packageReinstallBatch {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var b packageReinstallBatch
		if err := scanPackageReinstallBatch(a.db.QueryRow(context.Background(), `SELECT `+packageReinstallBatchColumns+` FROM package_reinstall_batches WHERE id=$1`, id), &b); err != nil {
			t.Fatal(err)
		}
		if b.Status != "running" {
			return b
		}
		if time.Now().After(deadline) {
			t.Fatalf("batch %d still running", id)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestPackageReinstallBatchRunsAllInOrder(t *testing.T) {
	db := newEnrollmentTestDB(t)
	var ran []string
	a := &app{db: db}
	a.installStep = func(id int64) {
		var name string
		if err := db.QueryRow(context.Background(), `UPDATE package_installs SET status='done', step='', finished_at=NOW() WHERE id=$1 RETURNING name`, id).Scan(&name); err != nil {
			t.Error(err)
		}
		ran = append(ran, name)
	}
	deviceID, userID, ids := seedReinstallBatchDevice(t, a, 3)
	var batchID int64
	if err := db.QueryRow(context.Background(), `INSERT INTO package_reinstall_batches (device_id, source_ids, created_by) VALUES ($1,$2,$3) RETURNING id`,
		deviceID, mustJSON(t, ids), userID).Scan(&batchID); err != nil {
		t.Fatal(err)
	}
	a.runPackageReinstallBatch(batchID, userID)
	b := waitBatch(t, a, batchID)
	if b.Status != "done" || b.Completed != 3 {
		t.Fatalf("batch = %+v", b)
	}
	if strings.Join(ran, ",") != "luci-theme-a,luci-theme-b,luci-theme-c" {
		t.Errorf("installs ran in order %v", ran)
	}
	var linked int
	_ = db.QueryRow(context.Background(), "SELECT count(*) FROM package_installs WHERE batch_id=$1 AND status='done'", batchID).Scan(&linked)
	if linked != 3 {
		t.Errorf("linked done installs = %d, want 3", linked)
	}
}

func TestPackageReinstallBatchStopsAtFirstFailure(t *testing.T) {
	db := newEnrollmentTestDB(t)
	var ran []string
	a := &app{db: db}
	a.installStep = func(id int64) {
		var name string
		_ = db.QueryRow(context.Background(), `SELECT name FROM package_installs WHERE id=$1`, id).Scan(&name)
		ran = append(ran, name)
		status := "done"
		if name == "luci-theme-b" {
			status = "failed"
		}
		if _, err := db.Exec(context.Background(), `UPDATE package_installs SET status=$2, step='', detail='boom', finished_at=NOW() WHERE id=$1`, id, status); err != nil {
			t.Error(err)
		}
	}
	deviceID, userID, ids := seedReinstallBatchDevice(t, a, 3)
	var batchID int64
	if err := db.QueryRow(context.Background(), `INSERT INTO package_reinstall_batches (device_id, source_ids, created_by) VALUES ($1,$2,$3) RETURNING id`,
		deviceID, mustJSON(t, ids), userID).Scan(&batchID); err != nil {
		t.Fatal(err)
	}
	a.runPackageReinstallBatch(batchID, userID)
	b := waitBatch(t, a, batchID)
	if b.Status != "stopped" || b.Completed != 1 || !strings.Contains(b.Detail, "stopped after 1 of 3") || !strings.Contains(b.Detail, "luci-theme-b") {
		t.Fatalf("batch = %+v", b)
	}
	if len(ran) != 2 {
		t.Errorf("the third install must not run after a failure: %v", ran)
	}
}

func TestPackageReinstallBatchStopsWhenASourceIsNoLongerConfirmed(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	a.installStep = func(id int64) {
		_, _ = db.Exec(context.Background(), `UPDATE package_installs SET status='done', step='', finished_at=NOW() WHERE id=$1`, id)
	}
	deviceID, userID, ids := seedReinstallBatchDevice(t, a, 2)
	if _, err := db.Exec(context.Background(), `UPDATE package_sources SET status='pending' WHERE id=$1`, ids[1]); err != nil {
		t.Fatal(err)
	}
	var batchID int64
	if err := db.QueryRow(context.Background(), `INSERT INTO package_reinstall_batches (device_id, source_ids, created_by) VALUES ($1,$2,$3) RETURNING id`,
		deviceID, mustJSON(t, ids), userID).Scan(&batchID); err != nil {
		t.Fatal(err)
	}
	a.runPackageReinstallBatch(batchID, userID)
	b := waitBatch(t, a, batchID)
	if b.Status != "stopped" || b.Completed != 1 || !strings.Contains(b.Detail, "no longer confirmed") {
		t.Fatalf("batch = %+v", b)
	}
}

func TestNewestReinstallCandidatesIncludeDesiredSources(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	deviceID, userID, ids := seedReinstallBatchDevice(t, a, 1)
	// The plan reports a custom package only through the desired package set.
	plan := firmwarePlan{DesiredSources: []packageSetSource{{Name: "luci-theme-a", Mode: "latest", SourceID: &ids[0], Version: "1"}}}
	if _, err := db.Exec(context.Background(), `UPDATE firmware_upgrades SET plan=$2 WHERE device_id=$1`, deviceID, mustJSON(t, plan)); err != nil {
		t.Fatal(err)
	}
	_ = userID
	got, status, msg := a.newestReinstallCandidates(context.Background(), deviceID)
	if msg != "" || status != http.StatusOK || len(got) != 1 || got[0].SourceID == nil || *got[0].SourceID != ids[0] {
		t.Fatalf("candidates = %+v status=%d msg=%q", got, status, msg)
	}
}

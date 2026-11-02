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

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func triageAdminRequest(t *testing.T, method, path, body, userID string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
	return req
}

func waitTriageRun(t *testing.T, a *app, id string) triageRunView {
	t.Helper()
	for i := 0; i < 400; i++ {
		view, ok := a.triageRuns.get(id, time.Now())
		if !ok {
			t.Fatal("check disappeared before it finished")
		}
		if view.Status != "running" {
			return view
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("check did not finish")
	return triageRunView{}
}

func TestTriageCatalogRequiresAdmin(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	req := triageAdminRequest(t, http.MethodGet, "/api/triage/runbooks", "", testUserID)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: testUserID, Role: "operator"}))
	rec := httptest.NewRecorder()
	a.listTriageRunbooks(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("operator catalog = %d", rec.Code)
	}
}

func TestTriageCatalogListsRunbooksAndDevices(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	rec := httptest.NewRecorder()
	a.listTriageRunbooks(rec, triageAdminRequest(t, http.MethodGet, "/api/triage/runbooks", "", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("catalog = %d: %s", rec.Code, rec.Body)
	}
	var got triageCatalog
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Runbooks) != 3 || len(got.Devices) != 3 {
		t.Fatalf("catalog = %d runbooks, %d devices", len(got.Runbooks), len(got.Devices))
	}
	ids := map[string]bool{}
	for _, rb := range got.Runbooks {
		ids[rb.ID] = true
	}
	for _, id := range []string{"internet_down", "wifi_drops", "device_missing"} {
		if !ids[id] {
			t.Fatalf("runbook %s missing", id)
		}
	}
}

func TestTriageDeviceMissingReachable(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	a.triageReach = func(context.Context, string) error { return nil }
	var userID string
	if err := a.db.QueryRow(context.Background(), `INSERT INTO users(username,password_hash)
		VALUES('triage-admin','x') RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	body := `{"device_id":"` + ids["AP1"] + `"}`
	req := triageAdminRequest(t, http.MethodPost, "/api/triage/runbooks/device_missing/run", body, userID)
	req.SetPathValue("id", "device_missing")
	rec := httptest.NewRecorder()
	a.startTriageRun(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d: %s", rec.Code, rec.Body)
	}
	var started triageRunView
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	view := waitTriageRun(t, a, started.ID)
	if view.Status != "done" || view.Verdict == nil || view.Verdict.Code != "device_reachable" {
		t.Fatalf("run = %+v", view)
	}
	if view.DeviceName != "AP1" || len(view.Steps) != 2 || view.Steps[1].Status != "ok" {
		t.Fatalf("view = %+v", view)
	}

	// The result is readable once, then expires by time.
	got := httptest.NewRecorder()
	getReq := triageAdminRequest(t, http.MethodGet, "/api/triage/runs/"+started.ID, "", "")
	getReq.SetPathValue("id", started.ID)
	a.getTriageRun(got, getReq)
	if got.Code != http.StatusOK {
		t.Fatalf("get = %d", got.Code)
	}
	a.triageRuns.mu.Lock()
	stale := a.triageRuns.runs[started.ID]
	stale.ExpiresAt = time.Now().Add(-time.Second)
	a.triageRuns.runs[started.ID] = stale
	a.triageRuns.mu.Unlock()
	gone := httptest.NewRecorder()
	a.getTriageRun(gone, getReq)
	if gone.Code != http.StatusNotFound {
		t.Fatalf("expired get = %d", gone.Code)
	}

	var audited int
	if err := a.db.QueryRow(context.Background(), `SELECT count(*) FROM audit_events
		WHERE action='triage.run' AND resource_id='device_missing' AND details->>'verdict'='device_reachable'`).Scan(&audited); err != nil {
		t.Fatal(err)
	}
	if audited != 1 {
		t.Fatalf("audit rows = %d", audited)
	}
}

func TestTriageDeviceMissingRefusedByLock(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	a.triageReach = func(context.Context, string) error { return nil }
	unlock, ok := a.triageLocks.tryLock(ids["AP1"])
	if !ok {
		t.Fatal("lock was not free")
	}
	defer unlock()
	req := triageAdminRequest(t, http.MethodPost, "/api/triage/runbooks/device_missing/run",
		`{"device_id":"`+ids["AP1"]+`"}`, "")
	req.SetPathValue("id", "device_missing")
	rec := httptest.NewRecorder()
	a.startTriageRun(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("second start = %d", rec.Code)
	}
}

func TestTriageInternetDownNeedsRouter(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	req := triageAdminRequest(t, http.MethodPost, "/api/triage/runbooks/internet_down/run", `{}`, "")
	req.SetPathValue("id", "internet_down")
	rec := httptest.NewRecorder()
	a.startTriageRun(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("without router = %d", rec.Code)
	}

	if _, err := a.db.Exec(context.Background(), `UPDATE devices SET role='router', address='192.168.1.1' WHERE id=$1`, ids["AP3"]); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	req = triageAdminRequest(t, http.MethodPost, "/api/triage/runbooks/internet_down/run", `{}`, "")
	req.SetPathValue("id", "internet_down")
	a.startTriageRun(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("with router = %d: %s", rec.Code, rec.Body)
	}
	var started triageRunView
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	// The test router has no usable credential, so the check ends as "not ready" without
	// opening a network connection.
	view := waitTriageRun(t, a, started.ID)
	if view.Verdict == nil || view.Verdict.Code != "router_not_ready" {
		t.Fatalf("verdict = %+v", view.Verdict)
	}
	if view.DeviceName != "AP3" {
		t.Fatalf("device = %q", view.DeviceName)
	}
}

func TestTriageWifiDropsUsesStoredHistory(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	weak := []byte("triage-weak-client-key-00000000")
	healthy := []byte("triage-healthy-client-key-0000")
	for key, label := range map[string]string{string(weak): "Pixel", string(healthy): "TV"} {
		if _, err := a.db.Exec(ctx, `INSERT INTO wifi_clients(client_key,mac_ciphertext,mac_hint,label)
			VALUES($1,$2,'…:aa',$3)`, []byte(key), []byte{0}, label); err != nil {
			t.Fatal(err)
		}
	}
	hour := time.Now().UTC().Truncate(time.Hour)
	for i := 0; i < 8; i++ {
		hist := make([]int32, signalBins)
		hist[signalBin(-80)] = 1
		if _, err := a.db.Exec(ctx, `INSERT INTO wifi_signal_hourly
			(client_key,device_id,hour,samples,connected_samples,min_dbm,max_dbm,histogram)
			VALUES($1,$2,$3,1,1,-80,-80,$4)`, weak, ids["AP1"], hour.Add(-time.Duration(i)*time.Hour), hist); err != nil {
			t.Fatal(err)
		}
	}
	hist := make([]int32, signalBins)
	hist[signalBin(-50)] = 1
	for i := 0; i < 8; i++ {
		if _, err := a.db.Exec(ctx, `INSERT INTO wifi_signal_hourly
			(client_key,device_id,hour,samples,connected_samples,min_dbm,max_dbm,histogram)
			VALUES($1,$2,$3,1,1,-50,-50,$4)`, healthy, ids["AP1"], hour.Add(-time.Duration(i)*time.Hour), hist); err != nil {
			t.Fatal(err)
		}
	}

	req := triageAdminRequest(t, http.MethodPost, "/api/triage/runbooks/wifi_drops/run", `{}`, "")
	req.SetPathValue("id", "wifi_drops")
	rec := httptest.NewRecorder()
	a.startTriageRun(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d: %s", rec.Code, rec.Body)
	}
	var started triageRunView
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	view := waitTriageRun(t, a, started.ID)
	if view.Verdict == nil || view.Verdict.Code != "wifi_trouble" {
		t.Fatalf("verdict = %+v", view.Verdict)
	}
	if !strings.Contains(view.Verdict.Text, "Pixel") || strings.Contains(view.Verdict.Text, "TV") {
		t.Fatalf("text = %q", view.Verdict.Text)
	}

	// A hidden client is left out of the home-wide answer, even though its history exists.
	if _, err := a.db.Exec(ctx, `UPDATE wifi_clients SET hidden=TRUE WHERE client_key=$1`, weak); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	req = triageAdminRequest(t, http.MethodPost, "/api/triage/runbooks/wifi_drops/run", `{}`, "")
	req.SetPathValue("id", "wifi_drops")
	a.startTriageRun(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("second start = %d: %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	view = waitTriageRun(t, a, started.ID)
	if view.Verdict == nil || view.Verdict.Code != "wifi_ok" || strings.Contains(view.Verdict.Text, "Pixel") {
		t.Fatalf("hidden client leaked: %+v", view.Verdict)
	}
}

func TestTriageLockIsReleasedAfterRun(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	a.triageReach = func(context.Context, string) error { return nil }
	start := func() triageRunView {
		req := triageAdminRequest(t, http.MethodPost, "/api/triage/runbooks/device_missing/run",
			`{"device_id":"`+ids["AP1"]+`"}`, "")
		req.SetPathValue("id", "device_missing")
		rec := httptest.NewRecorder()
		a.startTriageRun(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("start = %d: %s", rec.Code, rec.Body)
		}
		var view triageRunView
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		return waitTriageRun(t, a, view.ID)
	}
	if view := start(); view.Status != "done" {
		t.Fatalf("first run = %+v", view)
	}
	if view := start(); view.Status != "done" || view.Verdict == nil || view.Verdict.Code != "device_reachable" {
		t.Fatalf("second run = %+v", view)
	}
}

func TestTriageDeviceMissingSkipsPublicAddress(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	if _, err := a.db.Exec(context.Background(), `UPDATE devices SET address='8.8.8.8' WHERE id=$1`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	a.triageReach = func(context.Context, string) error {
		t.Error("dialled a public address")
		return nil
	}
	req := triageAdminRequest(t, http.MethodPost, "/api/triage/runbooks/device_missing/run",
		`{"device_id":"`+ids["AP1"]+`"}`, "")
	req.SetPathValue("id", "device_missing")
	rec := httptest.NewRecorder()
	a.startTriageRun(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d: %s", rec.Code, rec.Body)
	}
	var started triageRunView
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	view := waitTriageRun(t, a, started.ID)
	if view.Verdict == nil || view.Verdict.Code != "device_address" {
		t.Fatalf("verdict = %+v", view.Verdict)
	}
}

func TestTriageResponseHidesAddressAndOutput(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	a.triageReach = func(context.Context, string) error { return nil }
	req := triageAdminRequest(t, http.MethodPost, "/api/triage/runbooks/device_missing/run",
		`{"device_id":"`+ids["AP1"]+`"}`, "")
	req.SetPathValue("id", "device_missing")
	rec := httptest.NewRecorder()
	a.startTriageRun(rec, req)
	body := rec.Body.String()
	for _, leak := range []string{"192.168.1.", "packet loss", "Address 1:", "MAC"} {
		if strings.Contains(body, leak) {
			t.Fatalf("start response leaked %q: %s", leak, body)
		}
	}
}

func TestTriageDeviceUnknownEndsWithVerdict(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	verdict := a.runDeviceMissingTriage(context.Background(), "00000000-0000-4000-8000-000000000000", func(string, string, string) {})
	if verdict.Code != "device_unknown" {
		t.Fatalf("verdict = %+v", verdict)
	}
}

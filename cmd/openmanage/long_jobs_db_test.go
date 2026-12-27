package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestUsualFrom(t *testing.T) {
	if usualFrom([]int{10, 20}) != nil {
		t.Fatal("two runs are not enough to call a time usual")
	}
	u := usualFrom([]int{50, 10, 30, 20, 40})
	if u == nil || u.Runs != 5 || u.LowSeconds != 10 || u.HighSeconds != 40 {
		t.Fatalf("usual = %+v", u)
	}
}

func TestLongJobRecordsProgressPerDevice(t *testing.T) {
	a := &app{db: newEnrollmentTestDB(t)}
	ctx := context.Background()
	devices := []jobDevice{{ID: "a", Name: "AP1"}, {ID: "b", Name: "AP2"}}
	job, err := a.startLongJob(ctx, "test_kind", "", devices)
	if err != nil || job == nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := a.startLongJob(ctx, "test_kind", "", devices); !errors.Is(err, errJobRunning) {
		t.Fatalf("second run of a running job: %v", err)
	}
	job.step("a", "Connecting")
	view := readJob(t, a)
	if view.Status != "running" || view.Devices[0].State != "running" || view.Devices[0].Step != "Connecting" || view.Devices[1].State != "waiting" {
		t.Fatalf("running view = %+v", view)
	}
	job.done("a", "ok", "")
	job.finish()
	view = readJob(t, a)
	if view.Status != "failed" || view.Devices[0].State != "ok" || view.Devices[1].State != "failed" || view.FinishedAt == nil {
		t.Fatalf("finished view = %+v", view)
	}
}

func TestLongJobInterruptedByRestart(t *testing.T) {
	a := &app{db: newEnrollmentTestDB(t)}
	if _, err := a.startLongJob(context.Background(), "test_kind", "", []jobDevice{{ID: "a", Name: "AP1"}}); err != nil {
		t.Fatal(err)
	}
	a.recoverLongJobs(context.Background())
	if view := readJob(t, a); view.Status != "interrupted" {
		t.Fatalf("status = %s", view.Status)
	}
}

// A tracked request keeps running when the browser goes away, and records the reply.
func TestTrackDeviceOutlivesTheBrowser(t *testing.T) {
	a := &app{db: newEnrollmentTestDB(t)}
	gone, leave := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, "/", nil).WithContext(gone)
	gone2, cancel := context.WithTimeout(gone, time.Minute)
	defer cancel()
	w, r, end, ok := a.trackDevice(httptest.NewRecorder(), req.WithContext(gone2), "test_kind", "dev", "AP1", "Working")
	if !ok {
		t.Fatal("not tracked")
	}
	leave()
	if r.Context().Err() != nil {
		t.Fatal("leaving the page cancelled the work")
	}
	writeError(w, http.StatusBadGateway, "the device did not answer")
	end()
	var raw []byte
	if err := a.db.QueryRow(context.Background(), `SELECT devices FROM long_jobs WHERE kind='test_kind'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var got []jobDevice
	if err := json.Unmarshal(raw, &got); err != nil || got[0].State != "failed" || got[0].Detail != "the device did not answer" {
		t.Fatalf("devices = %s", raw)
	}
}

func readJob(t *testing.T, a *app) longJobView {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/long-jobs?kind=test_kind", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: roleReadonly}))
	rec := httptest.NewRecorder()
	a.getLongJob(rec, req)
	var out struct {
		Job *longJobView `json:"job"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Job == nil {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	return *out.Job
}

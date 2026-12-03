package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func acPreviewGet(a *app, id int64, user authUser) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/api/wifi/auto-channel/preview/1", nil)
	req.SetPathValue("id", strconv.FormatInt(id, 10))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, user))
	w := httptest.NewRecorder()
	a.getAutoChannelPreview(w, req)
	return w
}

// A run is refused while another is live, then stores its report and a failed run keeps the
// device reason the page shows.
func TestAutoChannelPreviewRunLifecycle(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	_, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ctx := context.Background()

	run, err := a.newAutoChannelRun(ctx, userID)
	if err != nil || run.ID == 0 || run.Status != "running" || run.CreatedAt.IsZero() {
		t.Fatalf("start: %+v %v", run, err)
	}
	if _, err := a.newAutoChannelRun(ctx, userID); !errors.Is(err, errACPreviewBusy) {
		t.Fatalf("a second live run must be refused, got %v", err)
	}

	a.finishAutoChannelRun(run.ID, acReport{
		Radios: []acRadioView{{DeviceID: "d1", DeviceName: "Living room AP", Radio: "radio1", Band: "5g", Channel: 36, Action: "keep"}},
		Note:   "Hallway AP: unreachable. ",
	})
	view, err := a.loadAutoChannelRun(ctx, run.ID)
	if err != nil || view.Status != "done" || view.FinishedAt == nil || view.Result == nil {
		t.Fatalf("poll: %+v %v", view, err)
	}
	if len(view.Result.Radios) != 1 || view.Result.Radios[0].DeviceName != "Living room AP" || !strings.Contains(view.Result.Note, "unreachable") {
		t.Fatalf("result: %+v", view.Result)
	}

	failed, err := a.newAutoChannelRun(ctx, userID)
	if err != nil {
		t.Fatalf("start a second run: %v", err)
	}
	a.failAutoChannelRun(failed.ID, "Hallway AP: unreachable")
	view, err = a.loadAutoChannelRun(ctx, failed.ID)
	if err != nil || view.Status != "failed" || view.Result != nil || !strings.Contains(view.Detail, "Hallway AP") {
		t.Fatalf("failed device: %+v %v", view, err)
	}
}

// The HTTP start returns at once, and the poll reports the stored run. With no enrolled devices
// the dry cycle has nothing to scan, so it finishes without touching hardware.
func TestAutoChannelPreviewStartsAndPolls(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	_, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	admin := authUser{ID: userID, Role: "admin"}
	if _, err := db.Exec(context.Background(), `UPDATE wifi_auto_channel_settings SET enabled=TRUE, acknowledged_by=$1,
		acknowledged_at=NOW(), quiet_enabled=FALSE`, userID); err != nil {
		t.Fatal(err)
	}

	w := acRequest(a, "POST", "/api/wifi/auto-channel/preview", "", admin, a.previewAutoChannel)
	if w.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	var start acRunView
	if err := json.Unmarshal(w.Body.Bytes(), &start); err != nil || start.ID == 0 || start.Status != "running" {
		t.Fatalf("start body: %s", w.Body)
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		w = acPreviewGet(a, start.ID, admin)
		if w.Code != http.StatusOK {
			t.Fatalf("poll: %d %s", w.Code, w.Body)
		}
		var view acRunView
		if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil {
			t.Fatalf("poll body: %s", w.Body)
		}
		if view.Status != "running" {
			if view.Status != "done" || view.Result == nil {
				t.Fatalf("finished run: %+v", view)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the check never finished")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

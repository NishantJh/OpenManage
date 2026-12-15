package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

func acRequest(a *app, method, path, body string, user authUser, h http.HandlerFunc) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, user))
	w := httptest.NewRecorder()
	h(w, req)
	return w
}

func TestAutoChannelSettingsAndState(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	admin := authUser{ID: userID, Role: "admin"}

	// Off by default.
	s, err := a.loadACSettings(context.Background())
	if err != nil || s.Enabled || s.AllowDFS || s.AcknowledgedBy != nil {
		t.Fatalf("defaults %+v %v", s, err)
	}

	// Enabling without the acknowledgement is refused and changes nothing.
	body := `{"enabled":true,"allow_dfs":false,"quiet_enabled":false,"quiet_start":"00:00","quiet_end":"06:00","acknowledged_drop":false}`
	if w := acRequest(a, "PUT", "/api/wifi/auto-channel", body, admin, a.updateAutoChannel); w.Code != http.StatusBadRequest {
		t.Fatalf("no ack: %d %s", w.Code, w.Body)
	}
	if s, _ := a.loadACSettings(context.Background()); s.Enabled {
		t.Fatal("must stay off")
	}
	// Non-admin cannot change it.
	ack := strings.Replace(body, `"acknowledged_drop":false`, `"acknowledged_drop":true`, 1)
	if w := acRequest(a, "PUT", "/api/wifi/auto-channel", ack, authUser{ID: userID, Role: "operator"}, a.updateAutoChannel); w.Code != http.StatusForbidden {
		t.Fatalf("operator: %d", w.Code)
	}
	if w := acRequest(a, "PUT", "/api/wifi/auto-channel", ack, admin, a.updateAutoChannel); w.Code != http.StatusOK {
		t.Fatalf("enable: %d %s", w.Code, w.Body)
	}
	s, _ = a.loadACSettings(context.Background())
	if !s.Enabled || s.AcknowledgedBy == nil || *s.AcknowledgedBy != userID || s.AcknowledgedAt == nil {
		t.Fatalf("not recorded: %+v", s)
	}
	var audits int
	_ = db.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE action='wifi.auto_channel.settings'`).Scan(&audits)
	if audits != 1 {
		t.Fatalf("audit rows %d", audits)
	}
	// Turning it off keeps the acknowledgement record.
	off := strings.Replace(ack, `"enabled":true`, `"enabled":false`, 1)
	if w := acRequest(a, "PUT", "/api/wifi/auto-channel", off, admin, a.updateAutoChannel); w.Code != http.StatusOK {
		t.Fatalf("disable: %d", w.Code)
	}

	// State + history round trip.
	r := autochannel.Radio{DeviceID: deviceID, Radio: "radio1", Band: "5g", Channel: 36}
	a.saveACState(context.Background(), []autochannel.Decision{{Radio: r, Action: "waiting", Pending: 40, PendingN: 1, CostNow: 12, CostBest: 3, Reason: "x"}})
	h, err := a.acHistory(context.Background())
	if err != nil || h[r.Key()].PendingTarget != 40 || h[r.Key()].PendingCount != 1 {
		t.Fatalf("history %+v %v", h, err)
	}
	a.markACResult(deviceID, "radio1", true, 40)
	h, _ = a.acHistory(context.Background())
	if h[r.Key()].LastChange.IsZero() || h[r.Key()].PendingTarget != 0 || time.Since(h[r.Key()].LastChange) > time.Minute {
		t.Fatalf("after change %+v", h[r.Key()])
	}
	var gotCh int
	var gotAct string
	_ = db.QueryRow(context.Background(), `SELECT channel,last_action FROM wifi_channel_state WHERE device_id=$1`, deviceID).Scan(&gotCh, &gotAct)
	if gotCh != 40 || gotAct != "changed" {
		t.Fatalf("state after change: %d %s", gotCh, gotAct)
	}
	// A skipped or unseen radio loses its streak.
	a.saveACState(context.Background(), []autochannel.Decision{{Radio: r, Action: "waiting", Pending: 44, PendingN: 1}})
	a.saveACState(context.Background(), []autochannel.Decision{{Radio: autochannel.Radio{DeviceID: deviceID, Radio: "radio1", Band: "5g", Skip: "busy"}, Action: "skip"}})
	h, _ = a.acHistory(context.Background())
	if h[r.Key()].PendingTarget != 0 {
		t.Fatalf("streak survived a skip: %+v", h[r.Key()])
	}
	a.saveACState(context.Background(), []autochannel.Decision{{Radio: r, Action: "waiting", Pending: 44, PendingN: 1}})
	a.saveACState(context.Background(), nil)
	h, _ = a.acHistory(context.Background())
	if h[r.Key()].PendingTarget != 0 {
		t.Fatalf("streak survived an unseen radio: %+v", h[r.Key()])
	}
	a.markACResult(deviceID, "radio1", false, 40)
	h, _ = a.acHistory(context.Background())
	if h[r.Key()].LastFailure.IsZero() {
		t.Fatal("failure not stored")
	}
	a.recordACChange(deviceID, "radio1", "5g", "auto", "40", 12, 3, "r", "applied", "", "auto", userID)

	w := acRequest(a, "GET", "/api/wifi/auto-channel", "", authUser{ID: userID, Role: "readonly"}, a.autoChannelStatus)
	var out struct {
		Radios  []map[string]any `json:"radios"`
		Changes []acChangeRow    `json:"changes"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Radios) != 1 || len(out.Changes) != 1 || out.Changes[0].From != "auto" {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
}

func TestAutoChannelPreviewNeedsOptIn(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	_, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	w := acRequest(a, "POST", "/api/wifi/auto-channel/preview", "", authUser{ID: userID, Role: "admin"}, a.previewAutoChannel)
	if w.Code != http.StatusConflict {
		t.Fatalf("preview while off must not scan: %d", w.Code)
	}
}

func TestAutoChannelReadsRouterLast(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	routerID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `UPDATE devices SET role='router', name='aaa-router' WHERE id=$1`, routerID); err != nil {
		t.Fatal(err)
	}
	var apID string
	if err := db.QueryRow(ctx, `INSERT INTO devices(name,address,role) VALUES('zzz-ap','192.168.1.2','access_point') RETURNING id`).Scan(&apID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{routerID, apID} {
		if _, err := db.Exec(ctx, `INSERT INTO device_credentials(device_id,username,private_key_ciphertext,host_key_fingerprint) VALUES($1,'root','x','SHA256:x')`, id); err != nil {
			t.Fatal(err)
		}
	}
	devs, err := (&app{db: db}).readACDevices(ctx, nil, 3)
	if err != nil || len(devs) != 2 {
		t.Fatalf("both devices are read: %v %+v", err, devs)
	}
	if devs[0].ID != apID || devs[1].ID != routerID {
		t.Fatalf("the router must come last even though its name sorts first: %+v", devs)
	}
}

func TestAutoChannelPreviewHonoursQuietHours(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	_, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	now := time.Now()
	start, end := now.Add(-time.Hour).Format("15:04"), now.Add(time.Hour).Format("15:04")
	if start == end {
		t.Skip("degenerate window")
	}
	_, err := db.Exec(context.Background(), `UPDATE wifi_auto_channel_settings SET enabled=TRUE, acknowledged_by=$1, acknowledged_at=NOW(),
		quiet_enabled=TRUE, quiet_start=$2, quiet_end=$3`, userID, start, end)
	if err != nil {
		t.Fatal(err)
	}
	w := acRequest(a, "POST", "/api/wifi/auto-channel/preview", "", authUser{ID: userID, Role: "admin"}, a.previewAutoChannel)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Quiet hours") {
		t.Fatalf("preview in quiet hours: %d %s", w.Code, w.Body)
	}
}

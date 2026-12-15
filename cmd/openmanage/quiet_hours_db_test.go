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

// Needs OPENMANAGE_TEST_DATABASE_URL; skips otherwise.
func TestLearnQuietFromWANUsageAndBusyLimitSetting(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}

	// No history: not learned.
	if l := a.learnQuiet(ctx, deviceID, "UTC"); l.OK {
		t.Fatalf("learned with no history: %+v", l)
	}
	// 5 days of hourly rows: WAN quiet 14:00-16:59 UTC, LAN port always busy (must be ignored).
	if _, err := db.Exec(ctx, `INSERT INTO usage_counters(device_id,iface,rx_bytes,tx_bytes,read_at,is_wan) VALUES($1,'wan',0,0,NOW(),TRUE),($1,'lan1',0,0,NOW(),FALSE)`, deviceID); err != nil {
		t.Fatal(err)
	}
	top := time.Now().UTC().Truncate(time.Hour)
	for i := 1; i <= 5*24; i++ {
		h := top.Add(-time.Duration(i) * time.Hour)
		wan := int64(5_000_000)
		if h.Hour() >= 14 && h.Hour() < 17 {
			wan = 10
		}
		if _, err := db.Exec(ctx, `INSERT INTO usage_hourly(device_id,iface,hour,rx_bytes,tx_bytes) VALUES($1,'wan',$2,$3,0),($1,'lan1',$2,1,0)`, deviceID, h, wan); err != nil {
			t.Fatal(err)
		}
	}
	l := a.learnQuiet(ctx, deviceID, "UTC")
	if !l.OK || l.Hour != 14 {
		t.Fatalf("learned %+v, want hour 14", l)
	}

	// Defaults: auto hour on, busy limit automatic; an expert limit wins.
	set, _, err := a.loadSQMNightSettings(ctx, deviceID)
	if err != nil || !set.NightHourAuto || set.BusyLimitKbps != 0 {
		t.Fatalf("defaults %+v err %v", set, err)
	}
	auto := a.sqmBusyLimit(ctx, deviceID)
	if auto != float64(sqmBusyFloorBytesPerSec) {
		t.Fatalf("auto limit %v", auto)
	}
	if _, err := db.Exec(ctx, `INSERT INTO sqm_tuner_settings(device_id,busy_limit_kbps) VALUES($1,500)`, deviceID); err != nil {
		t.Fatal(err)
	}
	if got := a.sqmBusyLimit(ctx, deviceID); got != 62500 {
		t.Fatalf("expert limit 0.5 Mbit/s = 62500 B/s, got %v", got)
	}
	if _, err := db.Exec(ctx, `UPDATE sqm_tuner_settings SET busy_limit_kbps=50 WHERE device_id=$1`, deviceID); err == nil {
		t.Fatal("limit below 0.1 Mbit/s must be rejected by the table")
	}
}

func nightReq(a *app, method, deviceID, body string, user authUser, h http.HandlerFunc) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/devices/"+deviceID+"/sqm/night", strings.NewReader(body))
	req.SetPathValue("id", deviceID)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, user))
	w := httptest.NewRecorder()
	h(w, req)
	return w
}

// The PUT/GET round trip for the new fields, as the Expert panel uses it.
func TestSQMNightQuietHoursAndBusyLimitRoundTrip(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	admin := authUser{ID: userID, Role: "admin"}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `INSERT INTO sqm_tuner_settings(device_id,mode) VALUES($1,'auto')`, deviceID); err != nil {
		t.Fatal(err)
	}
	put := func(body string) *httptest.ResponseRecorder {
		return nightReq(a, "PUT", deviceID, body, admin, a.putSQMNight)
	}
	// Out-of-range limit refused.
	if w := put(`{"night_tune":true,"night_hour":3,"night_tz":"Asia/Kolkata","busy_limit_kbps":20,"acknowledge_disconnect":true}`); w.Code != http.StatusBadRequest {
		t.Fatalf("tiny limit: %d %s", w.Code, w.Body)
	}
	// Valid: fixed hour, 0.5 Mbit/s limit.
	if w := put(`{"night_tune":true,"night_hour":5,"night_tz":"Asia/Kolkata","night_hour_auto":false,"busy_limit_kbps":500,"acknowledge_disconnect":true}`); w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	var got struct {
		Settings      sqmNightSettings `json:"settings"`
		Quiet         quietLearn       `json:"quiet"`
		EffectiveHour int              `json:"effective_hour"`
		BusyKbps      int              `json:"busy_limit_kbps"`
	}
	get := func() {
		w := nightReq(a, "GET", deviceID, "", admin, a.getSQMNight)
		if w.Code != http.StatusOK {
			t.Fatalf("get: %d %s", w.Code, w.Body)
		}
		got = struct {
			Settings      sqmNightSettings `json:"settings"`
			Quiet         quietLearn       `json:"quiet"`
			EffectiveHour int              `json:"effective_hour"`
			BusyKbps      int              `json:"busy_limit_kbps"`
		}{}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
	}
	get()
	if got.Settings.NightHourAuto || got.EffectiveHour != 5 || got.Settings.BusyLimitKbps != 500 || got.BusyKbps != 500 || got.Quiet.OK {
		t.Fatalf("after fixed save: %+v", got)
	}
	// Omitted fields keep their values; switching to quiet hours without history falls back.
	if w := put(`{"night_tune":true,"night_hour":5,"night_tz":"Asia/Kolkata","night_hour_auto":true}`); w.Code != http.StatusOK {
		t.Fatalf("save auto: %d %s", w.Code, w.Body)
	}
	get()
	if !got.Settings.NightHourAuto || got.Settings.BusyLimitKbps != 500 || got.EffectiveHour != 5 {
		t.Fatalf("after auto save: %+v", got)
	}
	// 0 returns the limit to automatic.
	if w := put(`{"night_tune":true,"night_hour":5,"night_tz":"Asia/Kolkata","busy_limit_kbps":0}`); w.Code != http.StatusOK {
		t.Fatalf("clear limit: %d %s", w.Code, w.Body)
	}
	get()
	if got.Settings.BusyLimitKbps != 0 || got.BusyKbps != sqmBusyFloorBytesPerSec*8/1000 {
		t.Fatalf("after clear: %+v", got)
	}
}

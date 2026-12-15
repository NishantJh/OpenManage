package main

import (
	"context"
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

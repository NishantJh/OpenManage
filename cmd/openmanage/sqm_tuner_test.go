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

func TestCurrentSQMRatesNamedSection(t *testing.T) {
	cfg := uciConfig{"sqm.eth1": "queue", "sqm.eth1.enabled": "1", "sqm.eth1.download": "90000", "sqm.eth1.upload": "18000"}
	down, up := currentSQMRates(cfg)
	if down != 90000 || up != 18000 {
		t.Fatalf("currentSQMRates = %d/%d, want 90000/18000", down, up)
	}
}

func TestBuildSQMTunerSuggestionRaise(t *testing.T) {
	history := []speedTestResult{
		{DownMbps: 120, IdleMs: 10, LoadedMs: 20},
		{DownMbps: 121, IdleMs: 10, LoadedMs: 22},
		{DownMbps: 122, IdleMs: 10, LoadedMs: 21},
	}
	got := buildSQMTunerSuggestion(history, tcStats{}, 100000, 122000)
	if got.Action != "raise" || got.RecommendedKbps != 108900 {
		t.Fatalf("suggestion = %+v", got)
	}
	if got.MinKbps != 61000 || got.MaxKbps != 115900 {
		t.Fatalf("bounds = %d..%d", got.MinKbps, got.MaxKbps)
	}
}

func TestBuildSQMTunerSuggestionLower(t *testing.T) {
	history := []speedTestResult{
		{DownMbps: 120, IdleMs: 10, LoadedMs: 45},
		{DownMbps: 120, IdleMs: 10, LoadedMs: 50},
	}
	got := buildSQMTunerSuggestion(history, tcStats{}, 100000, 120000)
	if got.Action != "lower" || got.RecommendedKbps != 95000 {
		t.Fatalf("suggestion = %+v", got)
	}
}

func TestBuildSQMTunerSuggestionBounds(t *testing.T) {
	// A lower step never goes below 50% of the best measured speed.
	history := []speedTestResult{{DownMbps: 120, IdleMs: 10, LoadedMs: 60}, {DownMbps: 120, IdleMs: 10, LoadedMs: 60}}
	got := buildSQMTunerSuggestion(history, tcStats{}, 60000, 120000)
	if got.Action != "" || got.RecommendedKbps != 0 {
		t.Fatalf("at the lower bound the tuner must not lower: %+v", got)
	}
	// A raise never goes above 95% of the best measured speed.
	history = []speedTestResult{{DownMbps: 130}, {DownMbps: 130}, {DownMbps: 130}}
	got = buildSQMTunerSuggestion(history, tcStats{}, 110000, 120000)
	if got.Action != "raise" || got.RecommendedKbps != 114000 {
		t.Fatalf("at the upper bound = %+v", got)
	}
}

func TestSQMWANInterfaceUsesDevice(t *testing.T) {
	cases := map[string]struct {
		cfg  uciConfig
		want string
	}{
		"pppoe":   {uciConfig{"network.wan.proto": "pppoe", "network.wan.device": "eth1"}, "pppoe-wan"},
		"device":  {uciConfig{"network.wan.device": "eth1"}, "eth1"},
		"ifname":  {uciConfig{"network.wan.ifname": "eth0.2"}, "eth0.2"},
		"dsa wan": {uciConfig{"network.wan": "interface", "network.wan.proto": "dhcp"}, "wan"},
		"none":    {uciConfig{}, ""},
	}
	for name, tc := range cases {
		if got := sqmWANInterface(tc.cfg); got != tc.want {
			t.Errorf("%s: got %q want %q", name, got, tc.want)
		}
	}
}

func TestBuildSQMTunerSuggestionNoMeasurement(t *testing.T) {
	got := buildSQMTunerSuggestion(nil, tcStats{}, 100000, 0)
	if got.Action != "" || got.Reason == "" {
		t.Fatalf("no measurement must not suggest: %+v", got)
	}
}

func TestBuildSQMTunerSuggestionOnlyShapedTests(t *testing.T) {
	// Every stored test ran while SQM shaped the line, so none is the real line speed.
	history := []speedTestResult{
		{DownMbps: 90, IdleMs: 10, LoadedMs: 12, Shaped: true},
		{DownMbps: 91, IdleMs: 10, LoadedMs: 13, Shaped: true},
		{DownMbps: 92, IdleMs: 10, LoadedMs: 14, Shaped: true},
	}
	got := buildSQMTunerSuggestion(history, tcStats{}, 100000, bestMeasuredKbps(history, nil))
	if got.Action != "" || !strings.Contains(got.Reason, "capped rate") {
		t.Fatalf("only shaped tests must not suggest a rate: %+v", got)
	}
}

func TestSQMTunerDue(t *testing.T) {
	now := time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)
	last := now.Add(-7 * time.Hour)
	if !sqmTunerDue(last, now, true, false) {
		t.Fatal("off-peak, idle, not metered and 7 h since the last test must be due")
	}
	for _, tc := range []struct {
		name    string
		last    time.Time
		now     time.Time
		idle    bool
		metered bool
	}{
		{"metered", last, now, true, true},
		{"busy WAN", last, now, false, false},
		{"peak time", last, now.Add(9 * time.Hour), true, false},
		{"too soon", now.Add(-time.Hour), now, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if sqmTunerDue(tc.last, tc.now, tc.idle, tc.metered) {
				t.Fatal("must not be due")
			}
		})
	}
}

func TestSQMTunerNeverRunsWhileBusy(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	if _, err := db.Exec(ctx, `INSERT INTO sqm_tuner_settings(device_id,mode) VALUES($1,'auto')`, deviceID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO config_changes(device_id,setting,old_value,new_value,status,created_by)
		VALUES($1,'settings','','','applying',$2)`, deviceID, userID); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/devices/"+deviceID+"/sqm/tuner/run", nil)
	req.SetPathValue("id", deviceID)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
	rec := httptest.NewRecorder()
	a.runSQMTuner(rec, req)
	var out map[string]any
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	if out["busy"] != true || out["applied"] != false {
		t.Fatalf("busy device must not run: %v", out)
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM config_changes WHERE device_id=$1`, deviceID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("the tuner added a change row on a busy device: %d", n)
	}
}

func TestSQMTunerRoutesAreDarkWhileLocked(t *testing.T) {
	if sqmUnlocked {
		t.Skip("gate is unlocked; the tuner routes are expected")
	}
	var paths []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		paths = append(paths, pattern)
	})
	for _, p := range paths {
		if strings.Contains(p, "/sqm/tuner") {
			t.Fatalf("locked gate registered %s", p)
		}
	}
}

func TestCurrentSQMRatesIgnoresDisabledAndMissing(t *testing.T) {
	if d, u := currentSQMRates(uciConfig{}); d != 0 || u != 0 {
		t.Fatalf("no section = %d/%d", d, u)
	}
	off := uciConfig{"sqm.@queue[0]": "queue", "sqm.@queue[0].enabled": "0", "sqm.@queue[0].download": "50000", "sqm.@queue[0].upload": "9000"}
	if d, u := currentSQMRates(off); d != 0 || u != 0 {
		t.Fatalf("disabled queue = %d/%d", d, u)
	}
}

func TestTunerDoesNotLowerOnCumulativeDrops(t *testing.T) {
	history := []speedTestResult{{DownMbps: 190, IdleMs: 10, LoadedMs: 15}, {DownMbps: 195, IdleMs: 10, LoadedMs: 14}}
	got := buildSQMTunerSuggestion(history, tcStats{Dropped: 5000, Overlimits: 90000}, 180000, 195000)
	if got.Action != "" {
		t.Fatalf("drops alone must not cut the rate: %+v", got)
	}
}

func TestBuildSQMTunerSuggestionFarBelowLine(t *testing.T) {
	// 20 Mbit/s set on a measured 200 Mbit/s line: raise to 90% of it, no history needed.
	got := buildSQMTunerSuggestion(nil, tcStats{}, 20000, 200000)
	if got.Action != "raise" || got.RecommendedKbps != 180000 {
		t.Fatalf("suggestion = %+v", got)
	}
}

// Check now takes a fresh test on the device through sqmSpeedTest and stores it; a failed
// test leaves the stored history alone and says so.
func TestTunerLiveSpeedTest(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, _ := seedDeviceAndUser(t, db)
	a := &app{db: db}
	old := sqmSpeedTest
	defer func() { sqmSpeedTest = old }()
	calls := 0
	sqmSpeedTest = func(_ context.Context, _ *app, id string, _ bool) (speedTestResult, bool, error) {
		calls++
		if id != deviceID {
			t.Fatalf("tested the wrong device %s", id)
		}
		return speedTestResult{DownMbps: 180, UpMbps: 40, Host: "Cloudflare", TestedAt: time.Now().UTC()}, true, nil
	}
	if got := a.tunerLiveSpeedTest(context.Background(), deviceID); got != "ran" || calls != 1 {
		t.Fatalf("want ran, got %q (%d calls)", got, calls)
	}
	hist, err := a.loadSpeedHistory(context.Background(), deviceID)
	if err != nil || len(hist) != 1 || int(hist[0].DownMbps) != 180 {
		t.Fatalf("history not stored: %v %+v", err, hist)
	}
	sqmNightActive.Store(deviceID, true)
	defer sqmNightActive.Delete(deviceID)
	if got := a.tunerLiveSpeedTest(context.Background(), deviceID); got != "night_run" || calls != 1 {
		t.Fatalf("night run must block the test, got %q", got)
	}
	sqmNightActive.Delete(deviceID)
	sqmSpeedTest = func(context.Context, *app, string, bool) (speedTestResult, bool, error) {
		return speedTestResult{}, true, errRouterCPU
	}
	if got := a.tunerLiveSpeedTest(context.Background(), deviceID); !strings.HasPrefix(got, "failed") {
		t.Fatalf("want failed, got %q", got)
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func scoreTestDay(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func TestBuildDailyScoresCountsAndDedupes(t *testing.T) {
	from := scoreTestDay(2026, 11, 10)
	to := from.AddDate(0, 0, 1)
	var hours []scoreHour
	// 60 client-hours on day 1 (three clients, 20 hours each), six of them bad.
	for c := 0; c < 3; c++ {
		for h := 0; h < 20; h++ {
			median := -60.0
			if c == 0 && h < 6 {
				median = -80
			}
			hours = append(hours, scoreHour{
				ClientID: string(rune('a' + c)), Hour: from.Add(time.Duration(h) * time.Hour),
				Connected: 1, Median: median,
			})
		}
	}
	// The same client-hour seen by two access points counts once and uses the stronger row.
	hours = append(hours,
		scoreHour{ClientID: "a", Hour: from.Add(5 * time.Hour), Connected: 1, Median: -80},
		scoreHour{ClientID: "a", Hour: from.Add(5 * time.Hour), Connected: 3, Median: -60},
	)
	// 20 client-hours on day 2: not enough data.
	for h := 0; h < 20; h++ {
		hours = append(hours, scoreHour{ClientID: "d", Hour: to.Add(time.Duration(h) * time.Hour), Connected: 1, Median: -60})
	}
	events := []scoreEvent{
		{ClientID: "a", Kind: "roam", From: "ap1", To: "ap2", At: from.Add(10 * time.Hour)},
		{ClientID: "a", Kind: "roam", From: "ap2", To: "ap1", At: from.Add(10*time.Hour + 5*time.Minute)},
		{ClientID: "a", Kind: "disconnect", At: from.Add(11 * time.Hour)},
		{ClientID: "a", Kind: "connect", At: from.Add(11*time.Hour + 3*time.Minute)},
		{ClientID: "b", Kind: "disconnect", At: from.Add(12 * time.Hour)},
		{ClientID: "c", Kind: "disconnect", At: from.Add(13 * time.Hour)},
		{ClientID: "c", Kind: "connect", At: from.Add(13*time.Hour + 10*time.Minute)},
	}
	got := buildDailyScores(hours, events, from, to, nil)
	if len(got) != 2 {
		t.Fatalf("rows = %d: %+v", len(got), got)
	}
	d1, d2 := got[0], got[1]
	if d1.ClientHours != 60 || !d1.Enough {
		t.Fatalf("day 1 hours = %+v", d1)
	}
	if d1.BadHoursPct != 8.33 || d1.PingPongPer100 != 1.67 || d1.DropsPer100 != 1.67 {
		t.Fatalf("day 1 metrics = %+v", d1)
	}
	if d1.Score != 10 {
		t.Fatalf("day 1 score = %v, want 10", d1.Score)
	}
	if d1.Coverage == nil || *d1.Coverage != 91.67 || d1.Stability == nil || *d1.Stability != 96.66 {
		t.Fatalf("day 1 parts = %+v", d1)
	}
	if d1.Quality != 94.17 || !d1.Partial || d1.Weakest != "coverage" || d1.Cause == "" {
		t.Fatalf("day 1 quality = %+v", d1)
	}
	if d1.Speed != nil || d1.Retries != nil {
		t.Fatalf("this fixture has no station data, so speed and retries must be left out: %+v", d1)
	}
	if d2.ClientHours != 20 || d2.Enough || d2.Score != 0 {
		t.Fatalf("day 2 = %+v", d2)
	}
	if d2.Coverage == nil || *d2.Coverage != 100 || d2.Stability == nil || *d2.Stability != 100 ||
		d2.Quality != 100 || !d2.Partial || d2.Weakest != "" || d2.Cause != "" {
		t.Fatalf("day 2 quality = %+v", d2)
	}
}

func TestBuildDailyScoresIgnoresMobilePingPong(t *testing.T) {
	from := scoreTestDay(2026, 11, 10)
	to := from.AddDate(0, 0, 1)
	var hours []scoreHour
	for h := 0; h < 60; h++ {
		hours = append(hours, scoreHour{ClientID: "phone", Hour: from.Add(time.Duration(h) * time.Hour), Connected: 1, Median: -60})
	}
	events := []scoreEvent{
		{ClientID: "phone", Kind: "roam", From: "ap1", To: "ap2", At: from.Add(10 * time.Hour)},
		{ClientID: "phone", Kind: "roam", From: "ap2", To: "ap1", At: from.Add(10*time.Hour + 5*time.Minute)},
	}
	if got := buildDailyScores(hours, events, from, to, map[string]string{"phone": clientTypePhone}); got[0].PingPongPer100 != 0 {
		t.Fatalf("phone ping-pong counted: %+v", got[0])
	}
	if got := buildDailyScores(hours, events, from, to, map[string]string{"phone": clientTypeTV}); got[0].PingPongPer100 == 0 {
		t.Fatalf("static ping-pong not counted: %+v", got[0])
	}
}

func TestBuildDailyScoresEmptyDays(t *testing.T) {
	from := scoreTestDay(2026, 11, 10)
	to := from.AddDate(0, 0, 2)
	got := buildDailyScores(nil, nil, from, to, nil)
	if len(got) != 3 {
		t.Fatalf("rows = %d", len(got))
	}
	for _, d := range got {
		if d.ClientHours != 0 || d.Score != 0 || d.Enough {
			t.Fatalf("empty day = %+v", d)
		}
		if d.Coverage != nil || d.Stability != nil || d.Quality != 0 || !d.Partial || d.Weakest != "" {
			t.Fatalf("empty day quality = %+v", d)
		}
	}
	raw, err := json.Marshal(got[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"coverage"`, `"stability"`, `"speed"`, `"retries"`, `"weakest"`} {
		if bytes.Contains(raw, []byte(key)) {
			t.Fatalf("a part with no data must be left out: %s", raw)
		}
	}
	if !bytes.Contains(raw, []byte(`"partial":true`)) {
		t.Fatalf("empty day must be partial: %s", raw)
	}
}

func TestBuildDailyScoresStationParts(t *testing.T) {
	from := scoreTestDay(2026, 11, 10)
	rate := 300
	packets, retries, failed := int64(1000), int64(20), int64(10)
	hours := []scoreHour{
		{ClientID: "a", Hour: from.Add(time.Hour), Connected: 1, Median: -60,
			LinkRateMbps: &rate, TxPackets: &packets, TxRetries: &retries, TxFailed: &failed},
		{ClientID: "b", Hour: from.Add(2 * time.Hour), Connected: 1, Median: -60,
			LinkRateMbps: &rate, TxPackets: &packets, TxRetries: &retries, TxFailed: &failed},
	}
	d := buildDailyScores(hours, nil, from, from, nil)[0]
	if d.Speed == nil || d.Retries == nil {
		t.Fatalf("station parts missing: %+v", d)
	}
	// 300 Mbps is (300-10)/(400-10)*100 = 74.36; a 3% retry-and-fail share is 85.
	if *d.Speed != 74.36 || *d.Retries != 85 {
		t.Fatalf("speed = %v, retries = %v", *d.Speed, *d.Retries)
	}
	if d.Partial {
		t.Fatalf("all four parts have data: %+v", d)
	}
	if d.Weakest != "speed" || d.Cause != "Some devices connected at a low link rate." {
		t.Fatalf("weakest = %q, cause = %q", d.Weakest, d.Cause)
	}
	// The latest hour per client wins, so a reassociation reset is not summed twice.
	low, high := 100, 500
	hours = append(hours,
		scoreHour{ClientID: "a", Hour: from.Add(3 * time.Hour), Connected: 1, Median: -60,
			LinkRateMbps: &high, TxPackets: &packets, TxRetries: &retries, TxFailed: &failed},
		scoreHour{ClientID: "a", Hour: from.Add(4 * time.Hour), Connected: 1, Median: -60,
			LinkRateMbps: &low, TxPackets: &packets, TxRetries: &retries, TxFailed: &failed},
	)
	d = buildDailyScores(hours, nil, from, from, nil)[0]
	// Client a's latest hour is 100 Mbps, client b's is 300: the mean is 200 Mbps -> 48.72.
	if d.Speed == nil || *d.Speed != 48.72 {
		t.Fatalf("latest-hour speed = %v", d.Speed)
	}
}

// The weighted mean leaves out parts with no data and names the weakest one with a plain
// cause.
func TestScoreOverallParts(t *testing.T) {
	parts := func(coverage, stability float64) []scorePart {
		return []scorePart{
			{Name: "coverage", Score: coverage, Weight: scoreWeightCoverage, HasData: true},
			{Name: "stability", Score: stability, Weight: scoreWeightStability, HasData: true},
			{Name: "speed", Weight: scoreWeightSpeed},
			{Name: "retries", Weight: scoreWeightRetries},
		}
	}
	quality, partial, weakest, cause := scoreOverall(parts(70, 90), 0, 0)
	if quality != 80 || !partial || weakest != "coverage" || cause != "Some devices had weak signal for hours." {
		t.Fatalf("coverage weakest = %v %v %q %q", quality, partial, weakest, cause)
	}
	quality, _, weakest, cause = scoreOverall(parts(90, 50), 0, 3)
	if quality != 70 || weakest != "stability" || cause != "Some devices moved back and forth between access points." {
		t.Fatalf("stability weakest = %v %q %q", quality, weakest, cause)
	}
	_, _, weakest, cause = scoreOverall(parts(90, 50), 3, 0)
	if weakest != "stability" || cause != "Some devices dropped and reconnected often." {
		t.Fatalf("drops cause = %q %q", weakest, cause)
	}
	quality, partial, weakest, cause = scoreOverall(parts(100, 100), 0, 0)
	if quality != 100 || !partial || weakest != "" || cause != "" {
		t.Fatalf("perfect day invented a problem: %v %v %q %q", quality, partial, weakest, cause)
	}
	quality, partial, weakest, cause = scoreOverall([]scorePart{{Name: "coverage", Weight: 40}}, 0, 0)
	if quality != 0 || !partial || weakest != "" || cause != "" {
		t.Fatalf("no data = %v %v %q %q", quality, partial, weakest, cause)
	}
}

func TestScoreOverallSpeedAndRetriesCauses(t *testing.T) {
	parts := []scorePart{
		{Name: "coverage", Score: 100, Weight: scoreWeightCoverage, HasData: true},
		{Name: "stability", Score: 100, Weight: scoreWeightStability, HasData: true},
		{Name: "speed", Score: 50, Weight: scoreWeightSpeed, HasData: true},
		{Name: "retries", Score: 100, Weight: scoreWeightRetries, HasData: true},
	}
	_, partial, weakest, cause := scoreOverall(parts, 0, 0)
	if partial || weakest != "speed" || cause != "Some devices connected at a low link rate." {
		t.Fatalf("speed weakest = %v %q %q", partial, weakest, cause)
	}
	parts[2].Score, parts[3].Score = 100, 40
	_, _, weakest, cause = scoreOverall(parts, 0, 0)
	if weakest != "retries" || cause != "Some devices had to resend many frames." {
		t.Fatalf("retries weakest = %q %q", weakest, cause)
	}
}

func TestBuildDailyScoresIgnoresOutsideRange(t *testing.T) {
	from := scoreTestDay(2026, 11, 10)
	to := from
	got := buildDailyScores([]scoreHour{
		{ClientID: "a", Hour: from.Add(-time.Hour), Connected: 1, Median: -80},
		{ClientID: "b", Hour: from.Add(24 * time.Hour), Connected: 1, Median: -80},
	}, nil, from, to, nil)
	if len(got) != 1 || got[0].ClientHours != 0 || got[0].BadHoursPct != 0 {
		t.Fatalf("outside rows leaked: %+v", got)
	}
}

func TestWifiScoreHandlerReadsStoredHours(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	clientKey := []byte("score-test-client-key-000000000")
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_clients(client_key,mac_ciphertext,mac_hint)
		VALUES($1,$2,'…:aa')`, clientKey, []byte{0}); err != nil {
		t.Fatal(err)
	}
	hist := make([]int32, signalBins)
	hist[signalBin(-60)] = 1
	hour := time.Now().UTC().Truncate(time.Hour)
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_signal_hourly
		(client_key,device_id,hour,samples,connected_samples,min_dbm,max_dbm,histogram)
		VALUES($1,$2,$3,1,1,-60,-60,$4)`, clientKey, ids["AP1"], hour, hist); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/wifi/score?days=1", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: testUserID, Role: "operator"}))
	rec := httptest.NewRecorder()
	a.wifiScore(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var got []dayScore
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ClientHours != 1 || got[0].Enough || got[0].BadHoursPct != 0 {
		t.Fatalf("score = %+v", got)
	}
	bad := httptest.NewRequest(http.MethodGet, "/api/wifi/score?days=0", nil)
	bad = bad.WithContext(context.WithValue(bad.Context(), userContextKey, authUser{ID: testUserID, Role: "admin"}))
	rec = httptest.NewRecorder()
	a.wifiScore(rec, bad)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad days status = %d", rec.Code)
	}
}

func TestScoreWordCutoffs(t *testing.T) {
	for q, want := range map[float64]string{100: "good", 80: "good", 79.9: "fair", 60: "fair", 59.9: "poor", 0: "poor"} {
		if got := scoreWord(q); got != want {
			t.Fatalf("scoreWord(%v) = %q, want %q", q, got, want)
		}
	}
}

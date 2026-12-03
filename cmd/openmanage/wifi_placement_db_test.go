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

func rawClientList(t *testing.T, a *app) (string, []wifiClientView) {
	t.Helper()
	rec := httptest.NewRecorder()
	a.listWifiClients(rec, httptest.NewRequest(http.MethodGet, "/api/wifi-clients", nil))
	var got []wifiClientView
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	return rec.Body.String(), got
}

// Two APs hear one phone. The phone is associated to AP1 but AP2 hears it much better; after
// two rounds the estimate moves to AP2, and the API names devices without any MAC.
func TestWifiPlacementEndToEnd(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	phoneA := phone(7)
	round := func(now time.Time, ap1, ap2 int) {
		t.Helper()
		if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{{MAC: phoneA.MAC, Interface: "phy0-ap0", Signal: intp(ap1)}}); err != nil {
			t.Fatal(err)
		}
		if err := a.applySignalPoll(ctx, ids["AP1"], mergeSignalObs([]polledClient{{MAC: phoneA.MAC, Signal: intp(ap1)}}, nil), now); err != nil {
			t.Fatal(err)
		}
		heard := []usteerObs{{MAC: phoneA.MAC, Signal: ap2}}
		if err := a.applySignalPoll(ctx, ids["AP2"], mergeSignalObs(nil, heard), now); err != nil {
			t.Fatal(err)
		}
		if err := a.estimateAll(ctx, 15*time.Minute, now); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	round(now, -75, -50)
	_, got := rawClientList(t, a)
	if len(got) != 1 || got[0].EstimatedDeviceID != ids["AP2"] {
		t.Fatalf("first estimate follows the strongest AP: %+v", got)
	}
	// Now AP1 becomes much stronger. The averages need a few rounds to open a 6 dB gap, then the
	// estimate must hold for two rounds before it moves.
	var body string
	flippedAt := 0
	for i := 1; i <= 10 && flippedAt == 0; i++ {
		round(now.Add(time.Duration(i)*time.Minute), -45, -75)
		body, got = rawClientList(t, a)
		if got[0].EstimatedDeviceID == ids["AP1"] {
			flippedAt = i
		}
	}
	if flippedAt < 3 {
		t.Fatalf("estimate moved too early (round %d) or never: %+v", flippedAt, got[0])
	}
	c := got[0]
	if c.EstimatedDeviceID != ids["AP1"] || c.DeviceID != ids["AP1"] {
		t.Fatalf("estimate should move to AP1 after the hold: %+v", c)
	}
	if len(c.Signals) != 2 || c.Signals[0].DeviceName != "AP1" || !c.Signals[0].Connected || c.Signals[1].Connected {
		t.Fatalf("signals strongest first, only the associated AP connected: %+v", c.Signals)
	}
	if c.PlacementConfidence == "" || c.PlacementConfidence == "associated-only" {
		t.Fatalf("confidence: %+v", c)
	}
	// No MAC in the response: neither full, nor lowercase/uppercase variants.
	if strings.Contains(strings.ToLower(body), strings.ToLower(phoneA.MAC)) {
		t.Fatalf("response leaks the MAC: %s", body)
	}
	var macLike = strings.ToLower(body)
	if strings.Contains(macLike, phoneA.MAC[9:]) {
		t.Fatalf("response leaks part of the MAC: %s", body)
	}
}

// A device that only probes near an AP, never associated to an enrolled AP, gets no row.
func TestWifiSignalsIgnoreUnknownClients(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if err := a.applySignalPoll(ctx, ids["AP1"], mergeSignalObs(nil, []usteerObs{{MAC: "02:00:00:00:00:99", Signal: -60}}), time.Now()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_client_signals`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("passers-by must not be recorded: n=%d err=%v", n, err)
	}
}

// Smoothing is stored: a second reading moves the average by alpha, and a long gap resets it.
func TestWifiSignalsSmoothedInDB(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	p := phone(8)
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{p}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	store := func(at time.Time, dbm int) {
		t.Helper()
		if err := a.applySignalPoll(ctx, ids["AP1"], []signalObs{{MAC: p.MAC, Signal: dbm, Connected: true, Source: "hostapd"}}, at); err != nil {
			t.Fatal(err)
		}
	}
	smoothed := func() float64 {
		var v float32
		if err := a.db.QueryRow(ctx, `SELECT smoothed_dbm FROM wifi_client_signals`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return float64(v)
	}
	store(now, -60)
	store(now.Add(time.Minute), -80)
	if got := smoothed(); got < -66.1 || got > -65.9 {
		t.Fatalf("EMA of -60 then -80 is -66, got %v", got)
	}
	store(now.Add(20*time.Minute), -80)
	if got := smoothed(); got != -80 {
		t.Fatalf("a gap over 10 minutes resets the average, got %v", got)
	}
	// Clients no longer reported are marked not connected; clearing all clients removes signals.
	if err := a.applySignalPoll(ctx, ids["AP1"], nil, now.Add(21*time.Minute)); err != nil {
		t.Fatal(err)
	}
	var connected bool
	if err := a.db.QueryRow(ctx, `SELECT connected FROM wifi_client_signals`).Scan(&connected); err != nil || connected {
		t.Fatalf("connected=%v err=%v", connected, err)
	}
	if _, err := a.db.Exec(ctx, `DELETE FROM wifi_clients`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_client_signals`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("signals must cascade with the client: n=%d err=%v", n, err)
	}
}

// Without any usteer reading the API keeps today's behaviour.
func TestWifiPlacementFallsBackToAssociatedAP(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	p := phone(9)
	if err := a.applyClientPoll(ctx, ids["AP2"], []polledClient{p}); err != nil {
		t.Fatal(err)
	}
	_, got := rawClientList(t, a)
	if len(got) != 1 || got[0].EstimatedDeviceID != ids["AP2"] || got[0].PlacementConfidence != "associated-only" || got[0].Signals == nil {
		t.Fatalf("%+v", got)
	}
	if err := a.estimateAll(ctx, 15*time.Minute, time.Now()); err != nil {
		t.Fatal(err)
	}
	_, got = rawClientList(t, a)
	if got[0].EstimatedDeviceID != ids["AP2"] || got[0].PlacementConfidence != "associated-only" {
		t.Fatalf("%+v", got)
	}
}

func TestWifiPollStatusReportsUsteer(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	a.clientPolls.setStatus(ids["AP1"], true, "", 1)
	a.clientPolls.setUsteer(ids["AP1"], true, false, 4)
	a.clientPolls.setStatus(ids["AP2"], true, "", 1)
	a.clientPolls.setUsteer(ids["AP2"], false, false, 0)
	rec := httptest.NewRecorder()
	a.wifiPollStatus(rec, httptest.NewRequest(http.MethodGet, "/api/wifi-clients/status", nil))
	var got []pollStatus
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	by := map[string]pollStatus{}
	for _, s := range got {
		by[s.DeviceID] = s
	}
	if !by[ids["AP1"]].Usteer || by[ids["AP1"]].UsteerClients != 4 || by[ids["AP2"]].Usteer {
		t.Fatalf("%+v", got)
	}
}

package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Remote nodes sort before "hostapd.*" names; they must not use up the per-client node cap.
func TestParseUsteerNodeCapAppliesToLocalNodesOnly(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString(`##usteer` + "\n" + `{"02:00:00:00:00:01":{`)
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, `"10.0.0.%d#hostapd.phy0-ap0":{"connected":false,"signal":-30},`, i)
	}
	b.WriteString(`"hostapd.phy0-ap0":{"connected":true,"signal":-61}}}` + "\n")
	obs, _, _ := parseUsteerClients(b.String())
	if len(obs) != 1 || obs[0].Signal != -61 || !obs[0].Connected {
		t.Fatalf("this AP's own node must survive many remote nodes: %+v", obs)
	}
}

// One measurement seen by several rounds is one poll, not several.
func TestEstimatePlacementCountsDistinctMeasurements(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	readings := func(at time.Time) []apReading {
		return []apReading{
			{DeviceID: "A", Smoothed: -60, Source: "hostapd", ObservedAt: at},
			{DeviceID: "B", Smoothed: -50, Source: "usteer", ObservedAt: at},
		}
	}
	window := 30 * time.Minute
	p := estimatePlacement(placement{Device: "A", Since: t0}, "A", true, readings(t0), t0, window)
	if p.Device != "A" || p.CandidateCount != 1 {
		t.Fatalf("first round: %+v", p)
	}
	for i := 1; i <= 3; i++ { // same readings, later batches
		p = estimatePlacement(p, "A", true, readings(t0), t0.Add(time.Duration(i)*time.Minute), window)
		if p.Device != "A" || p.CandidateCount != 1 {
			t.Fatalf("a reused reading must not advance the hold (round %d): %+v", i, p)
		}
	}
	at := t0.Add(5 * time.Minute)
	p = estimatePlacement(p, "A", true, readings(at), at, window)
	if p.Device != "B" {
		t.Fatalf("a fresh measurement completes the hold: %+v", p)
	}
}

func TestWifiClientsOperationOutputHeadroom(t *testing.T) {
	t.Parallel()
	if wifiClientsOperation.OutputLimit < usteerOutputCap+1<<20 {
		t.Fatalf("output limit %d must leave 1 MiB for hostapd after a full usteer table", wifiClientsOperation.OutputLimit)
	}
}

// Every recent client is re-estimated, however many pages that takes.
func TestWifiEstimateAllPages(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	old := placementPageSize
	placementPageSize = 2
	defer func() { placementPageSize = old }()
	var polled []polledClient
	for n := 20; n < 27; n++ {
		polled = append(polled, phone(n))
	}
	if err := a.applyClientPoll(ctx, ids["AP1"], polled); err != nil {
		t.Fatal(err)
	}
	if err := a.estimateAll(ctx, 15*time.Minute, time.Now()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_client_state WHERE est_confidence IS NOT NULL`).Scan(&n); err != nil || n != len(polled) {
		t.Fatalf("estimated %d of %d clients: %v", n, len(polled), err)
	}
}

package main

import (
	"testing"
	"time"
)

func diagTestHour(at time.Time, device string, connected int, median float64) diagHour {
	return diagHour{DeviceID: device, Hour: at, Stats: hourSummary{Samples: 1, Connected: connected, Median: median}}
}

func TestDiagnoseClientRules(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	hour := now.Add(-2 * time.Hour)

	far := diagInput{Hours: []diagHour{
		diagTestHour(hour, "far", 1, -80), diagTestHour(hour, "near", 0, -60),
		diagTestHour(hour.Add(time.Hour), "far", 1, -80), diagTestHour(hour.Add(time.Hour), "near", 0, -60),
		diagTestHour(hour.Add(2*time.Hour), "far", 1, -80), diagTestHour(hour.Add(2*time.Hour), "near", 0, -60),
	}}
	if v := diagnoseClient(far, now); !diagHasCode(v, "far_ap") || v[0].Severity != "warning" {
		t.Fatalf("far_ap = %+v", v)
	}

	weak := diagInput{Hours: []diagHour{
		diagTestHour(hour, "ap", 1, -80), diagTestHour(hour.Add(time.Hour), "ap", 1, -80),
		diagTestHour(hour.Add(2*time.Hour), "ap", 1, -80), diagTestHour(hour.Add(3*time.Hour), "ap", 1, -60),
	}}
	if v := diagnoseClient(weak, now); len(v) != 1 || v[0].Code != "weak_signal" {
		t.Fatalf("weak_signal = %+v", v)
	}

	if v := diagnoseClient(diagInput{Disconnects24h: 7}, now); len(v) != 1 || v[0].Code != "many_drops" {
		t.Fatalf("many_drops = %+v", v)
	}
	if v := diagnoseClient(diagInput{PingPong24h: 4}, now); len(v) != 1 || v[0].Code != "ping_pong" || v[0].Severity != "note" {
		t.Fatalf("ping_pong = %+v", v)
	}
	// Phones and laptops roam naturally; only static devices get the ping-pong note.
	if v := diagnoseClient(diagInput{PingPong24h: 4, ClientType: clientTypePhone}, now); len(v) != 1 || v[0].Code != "ok" {
		t.Fatalf("phone ping_pong = %+v", v)
	}
	if v := diagnoseClient(diagInput{PingPong24h: 4, ClientType: clientTypeTV}, now); len(v) != 1 || v[0].Code != "ping_pong" {
		t.Fatalf("tv ping_pong = %+v", v)
	}
	if v := diagnoseClient(diagInput{Connected: true, LeaseChecked: true}, now); len(v) != 1 || v[0].Code != "no_lease" {
		t.Fatalf("no_lease = %+v", v)
	}
	if v := diagnoseClient(diagInput{}, now); len(v) != 1 || v[0].Code != "ok" || v[0].Action != nil {
		t.Fatalf("ok = %+v", v)
	}

	// Warnings sort before notes and the first actionable verdict is Next in the handler.
	combined := diagInput{Hours: far.Hours, Disconnects24h: 7, PingPong24h: 4}
	v := diagnoseClient(combined, now)
	if len(v) < 3 || v[0].Severity != "warning" || v[len(v)-1].Severity != "note" {
		t.Fatalf("order = %+v", v)
	}
}

func diagHasCode(v []diagVerdict, code string) bool {
	for _, item := range v {
		if item.Code == code {
			return true
		}
	}
	return false
}

func TestCountDrops(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	events := []diagEvent{
		{Kind: "disconnect", At: now.Add(-10 * time.Minute)},
		{Kind: "connect", At: now.Add(-9 * time.Minute)},
		{Kind: "disconnect", At: now.Add(-8 * time.Minute)},
		{Kind: "connect", At: now.Add(-7 * time.Minute)},
		{Kind: "disconnect", At: now.Add(-6 * time.Minute)}, // no reconnect: left home
	}
	if got := countDrops(events, now.Add(-24*time.Hour)); got != 2 {
		t.Fatalf("drops = %d, want 2", got)
	}
}

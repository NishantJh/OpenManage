package main

import (
	"testing"
	"time"
)

func TestBuildClientRoamsSummary(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	sig := -68
	events := []rawRoamEvent{
		{Kind: "connect", ToID: "ap1", ToName: "Living room", At: now.Add(-2 * time.Hour)},
		{Kind: "roam", FromID: "ap1", FromName: "Living room", ToID: "ap2", ToName: "Hall", SignalDBM: &sig, At: now.Add(-60 * time.Minute)},
		{Kind: "roam", FromID: "ap2", FromName: "Hall", ToID: "ap1", ToName: "Living room", SignalDBM: &sig, At: now.Add(-58 * time.Minute)},
	}
	res := buildClientRoamsSummary("c1", events, 7, now, clientTypeTV)
	if res.RoamCount != 2 || res.PingPongCount != 1 {
		t.Fatalf("expected 2 roams and 1 bounce, got %+v", res)
	}
	if len(res.Roams) != 2 || !res.Roams[0].Bounce || res.Roams[1].Bounce {
		t.Fatalf("expected newest roam flagged as bounce: %+v", res.Roams)
	}
	if len(res.TimeOnAP) != 2 || res.TimeOnAP[0].DeviceID != "ap1" {
		t.Fatalf("expected ap1 to have most dwell time: %+v", res.TimeOnAP)
	}
	// A phone moving between access points is normal, so it gets no bounce flags.
	phone := buildClientRoamsSummary("c1", events, 7, now, clientTypePhone)
	if phone.RoamCount != 2 || phone.PingPongCount != 0 {
		t.Fatalf("phone should not count bounces: %+v", phone)
	}
	for _, r := range phone.Roams {
		if r.Bounce {
			t.Fatalf("phone roam flagged as bounce: %+v", r)
		}
	}
}

func TestBuildClientRoamsCap50(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	events := make([]rawRoamEvent, 0, 70)
	for i := 0; i < 70; i++ {
		from, to := "ap1", "ap2"
		if i%2 == 1 {
			from, to = "ap2", "ap1"
		}
		events = append(events, rawRoamEvent{
			Kind: "roam", FromID: from, FromName: from, ToID: to, ToName: to,
			At: now.Add(-time.Duration(70-i) * time.Hour),
		})
	}
	res := buildClientRoamsSummary("c1", events, 30, now, clientTypeTV)
	if res.WindowDays != clientRoamsMaxDays {
		t.Fatalf("expected window capped at 14d, got %d", res.WindowDays)
	}
	if len(res.Roams) != clientRoamsMaxRows {
		t.Fatalf("expected roams capped at 50, got %d", len(res.Roams))
	}
}

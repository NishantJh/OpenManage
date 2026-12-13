package main

import "testing"

func TestParseInternetSamples(t *testing.T) {
	out := "@@t gateway\n64 bytes from 10.0.0.1: seq=0 ttl=64 time=1.0 ms\n64 bytes from 10.0.0.1: seq=1 ttl=64 time=3.0 ms\n4 packets transmitted, 2 packets received, 50% packet loss\n" +
		"@@t 1.1.1.1\n4 packets transmitted, 0 packets received, 100% packet loss\n"
	got := parseInternetSamples(out)
	if len(got) != 2 {
		t.Fatalf("want 2 samples, got %d", len(got))
	}
	g := got[0]
	if g.Target != "gateway" || g.Loss != 50 || g.AvgMs == nil || *g.AvgMs != 2 || g.Jitter == nil || *g.Jitter != 2 {
		t.Fatalf("bad gateway sample: %+v", g)
	}
	if got[1].Loss != 100 || got[1].AvgMs != nil || got[1].Jitter != nil {
		t.Fatalf("bad lost sample: %+v", got[1])
	}
	if len(parseInternetSamples("garbage")) != 0 {
		t.Fatal("garbage must give no samples")
	}
}

func TestInternetOutages(t *testing.T) {
	at := []internetLossAt{{0, 0}, {60, 100}, {120, 100}, {180, 100}, {240, 0}, {1000, 100}, {1060, 100}}
	got := internetOutages(at, 1100)
	if len(got) != 2 {
		t.Fatalf("want 2 outages, got %+v", got)
	}
	if got[0].Seconds != 180 || got[0].Ongoing {
		t.Fatalf("bad first outage: %+v", got[0])
	}
	if got[1].Seconds != 120 || !got[1].Ongoing {
		t.Fatalf("bad second outage: %+v", got[1])
	}
	if len(internetOutages(nil, 0)) != 0 {
		t.Fatal("no readings means no outage")
	}
}

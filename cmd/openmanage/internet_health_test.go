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

func TestInternetOutageCauses(t *testing.T) {
	outs := []internetOutage{{Start: 600, End: 660}, {Start: 2000, End: 2000}, {Start: 5000, End: 5060}, {Start: 3000, End: 3240}}
	gw := []internetLossAt{{540, 0}, {600, 0}, {660, 100}, {1990, 0}, {2000, 0},
		{3000, 0}, {3060, 0}, {3120, 0}, {3180, 0}, {3240, 100}} // merged run: gateway lost only at the end
	internetOutageCauses(outs, gw)
	want := []string{"provider_link", "beyond_provider", "unknown", "beyond_provider"}
	for i, o := range outs {
		if o.Cause != want[i] {
			t.Fatalf("outage %d: want %s, got %s", i, want[i], o.Cause)
		}
	}
}

func TestSummarizeInternet(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	if s := summarizeInternet(nil, nil); s.UptimePct != nil || s.MeasuredS != 0 || s.LastAt != nil {
		t.Fatalf("empty summary must be null: %+v", s)
	}
	min := []internetMinute{{60, 0, f(10), f(1)}, {120, 100, nil, nil}, {180, 0, f(20), f(3)}, {240, 0, f(30), nil}}
	s := summarizeInternet(min, f(15))
	if *s.UptimePct != 75 || s.MeasuredS != 240 || *s.LossPct != 25 || *s.MedianMs != 20 || *s.JitterMs != 2 || *s.LastAt != 240 || *s.BaselineMs != 15 {
		t.Fatalf("bad summary: %+v", s)
	}
	if *s.P95Ms != 29 {
		t.Fatalf("p95 want 29, got %v", *s.P95Ms)
	}
}

func TestInternetWANFrom(t *testing.T) {
	if internetWANFrom(nil) != nil || internetWANFrom(map[string]string{"result": "{}"}) != nil {
		t.Fatal("no record must give nil")
	}
	f := map[string]string{
		"result":          `{"checked_at":"2026-12-14T10:00:00Z","wan_proto":"pppoe","wan_addr":"100.64.1.2","wan_private":true,"wan_uptime_s":90,"ip_changes_7d":2,"gateway":"10.0.0.1","gateway_ping":{"sent":true,"loss_pct":0,"avg_ms":3.5},"dns":[{"server":"127.0.0.1","name":"x","ok":true,"ms":12}]}`,
		"ip_change_times": "100,200",
	}
	w := internetWANFrom(f)
	if w == nil || w.Proto != "pppoe" || !w.Private || w.IPChanges7d != 2 || *w.GatewayMs != 3.5 || *w.DNSMs != 12 || len(w.IPChangeAt) != 2 {
		t.Fatalf("bad wan: %+v", w)
	}
}

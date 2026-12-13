package main

import "testing"

func TestDiffWifiBackhaulRates(t *testing.T) {
	t.Run("unchanged read writes 0 rows", func(t *testing.T) {
		prev := map[string]int{"d1": 866, "d2": 433}
		next := map[string]int{"d1": 866, "d2": 433}
		if got := diffWifiBackhaulRates(prev, next); len(got) != 0 {
			t.Fatalf("expected 0 rows on unchanged read, got %+v", got)
		}
	})

	t.Run("delta under 25 percent writes 0 rows", func(t *testing.T) {
		prev := map[string]int{"d1": 800}
		next := map[string]int{"d1": 650} // 18.75% drop
		if got := diffWifiBackhaulRates(prev, next); len(got) != 0 {
			t.Fatalf("expected 0 rows for <25%% delta, got %+v", got)
		}
	})

	t.Run("delta at or above 25 percent writes change row", func(t *testing.T) {
		prev := map[string]int{"d1": 800, "d2": 200, "d3": 0}
		next := map[string]int{"d1": 600, "d2": 400, "d3": 866} // -25%, +100%, baseline(0)
		got := diffWifiBackhaulRates(prev, next)
		if len(got) != 2 {
			t.Fatalf("expected 2 rows, got %+v", got)
		}
		if got[0].DeviceID != "d1" || got[0].Port != wifiBackhaulEventPort || got[0].PrevSpeed != 800 || got[0].SpeedMbps != 600 {
			t.Fatalf("unexpected row 0: %+v", got[0])
		}
		if got[1].DeviceID != "d2" || got[1].PrevSpeed != 200 || got[1].SpeedMbps != 400 {
			t.Fatalf("unexpected row 1: %+v", got[1])
		}
	})

	t.Run("unchanged ethernet ports write 0 rows", func(t *testing.T) {
		obs := vlanObservation{
			Kinds: map[string]string{"lan1": "ethernet"},
			Links: map[string]vlanLinkState{"lan1": {Up: true, SpeedMbps: 1000}},
		}
		if got := diffLinkStates(obs, obs); len(got) != 0 {
			t.Fatalf("expected 0 rows for unchanged ethernet port, got %+v", got)
		}
	})
}

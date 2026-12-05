package advisor

import (
	"strings"
	"testing"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
)

func TestIndexHoursDropsSparseHours(t *testing.T) {
	hour := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	idx := IndexHours([]Hour{
		{ClientID: "c1", DeviceID: "ap1", Hour: hour, Stats: HourSummary{Samples: 2, Connected: 1, Median: -60}},
		{ClientID: "c1", DeviceID: "ap2", Hour: hour, Stats: HourSummary{Samples: 1, Connected: 1, Median: -70}},
		{ClientID: "c2", DeviceID: "ap1", Hour: hour, Stats: HourSummary{Samples: 3, Connected: 0, Median: -80}},
	})
	if len(idx) != 2 {
		t.Fatalf("index clients = %d, want 2", len(idx))
	}
	if _, ok := idx["c1"][hour]["ap2"]; ok {
		t.Error("a sparse hour must be dropped")
	}
	if got := idx["c1"][hour]["ap1"].Median; got != -60 {
		t.Errorf("median = %v, want -60", got)
	}
}

func TestConnectedAndStrongestAP(t *testing.T) {
	byDev := map[string]HourSummary{
		"ap1": {Connected: 2, Median: -80},
		"ap2": {Connected: 5, Median: -60},
		"ap3": {Connected: 0, Median: -50},
	}
	if got, ok := ConnectedAP(byDev); !ok || got != "ap2" {
		t.Errorf("ConnectedAP = %q, %v, want ap2", got, ok)
	}
	if got, med, ok := StrongestAP(byDev, "ap2"); !ok || got != "ap3" || med != -50 {
		t.Errorf("StrongestAP = %q, %v, %v, want ap3 -50", got, med, ok)
	}
	if _, _, ok := StrongestAP(map[string]HourSummary{"ap1": {}}, "ap1"); ok {
		t.Error("skipping the only AP should leave none")
	}
	if _, ok := ConnectedAP(map[string]HourSummary{"ap1": {Connected: 0}}); ok {
		t.Error("no connected AP should be false")
	}
}

func TestStickyHour(t *testing.T) {
	cases := []struct {
		name string
		by   map[string]HourSummary
		ok   bool
	}{
		{
			name: "weak and stronger",
			by: map[string]HourSummary{
				"ap1": {Connected: 5, Median: -80},
				"ap2": {Connected: 1, Median: -60},
			},
			ok: true,
		},
		{
			name: "current strong enough",
			by: map[string]HourSummary{
				"ap1": {Connected: 5, Median: -70},
				"ap2": {Connected: 1, Median: -50},
			},
			ok: false,
		},
		{
			name: "not enough margin",
			by: map[string]HourSummary{
				"ap1": {Connected: 5, Median: -80},
				"ap2": {Connected: 1, Median: -72},
			},
			ok: false,
		},
		{
			name: "no other AP",
			by: map[string]HourSummary{
				"ap1": {Connected: 5, Median: -80},
			},
			ok: false,
		},
	}
	for _, c := range cases {
		cur, other, curMed, otherMed, ok := StickyHour(c.by)
		if ok != c.ok {
			t.Errorf("%s: ok = %v, want %v", c.name, ok, c.ok)
			continue
		}
		if ok && (cur != "ap1" || other != "ap2" || curMed != -80 || otherMed != -60) {
			t.Errorf("%s: got (%q, %q, %v, %v)", c.name, cur, other, curMed, otherMed)
		}
	}
}

func TestCoverageSuffixAndChannelAdvice(t *testing.T) {
	if got := coverageSuffix("near Hall AP"); got != " near Hall AP" {
		t.Errorf("coverageSuffix near = %q", got)
	}
	if got := coverageSuffix("Living room"); got != "" {
		t.Errorf("coverageSuffix room = %q", got)
	}
	if got := channelAdvice("2g"); !strings.Contains(got, "1, 6 and 11") {
		t.Errorf("2g advice = %q", got)
	}
	if got := channelAdvice("5g"); !strings.Contains(got, "different channels") {
		t.Errorf("5g advice = %q", got)
	}
}

func TestRoamingGaps(t *testing.T) {
	cfg := ucicfg.Config{
		"wireless.@wifi-iface[0]":                "wifi-iface",
		"wireless.@wifi-iface[0].mode":           "ap",
		"wireless.@wifi-iface[0].ssid":           "Home",
		"wireless.@wifi-iface[0].ieee80211r":     "1",
		"wireless.@wifi-iface[1]":                "wifi-iface",
		"wireless.@wifi-iface[1].mode":           "ap",
		"wireless.@wifi-iface[1].ssid":           "IoT",
		"wireless.@wifi-iface[1].ieee80211r":     "1",
		"wireless.@wifi-iface[1].ieee80211k":     "1",
		"wireless.@wifi-iface[1].bss_transition": "1",
		"wireless.@wifi-iface[2]":                "wifi-iface",
		"wireless.@wifi-iface[2].mode":           "ap",
		"wireless.@wifi-iface[2].ssid":           "Guest",
		"wireless.@wifi-iface[2].disabled":       "1",
	}
	in := Input{
		Devices:         []Device{{ID: "d1", Name: "Hall AP", Cfg: cfg}},
		RoamingExcluded: map[string]bool{"IoT": true},
	}
	gaps := RoamingGaps(in, []string{"d1"})
	if len(gaps) != 2 {
		t.Fatalf("gaps = %v, want 2", gaps)
	}
	if !strings.Contains(gaps[0], "802.11k is off") || !strings.Contains(gaps[1], "802.11v is off") {
		t.Errorf("gaps = %v", gaps)
	}
	if got := RoamingGaps(in, []string{"missing"}); len(got) != 0 {
		t.Errorf("unknown device gaps = %v", got)
	}
}

func TestCountBouncesAndSortRoams(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	roams := []Roam{
		{ClientID: "c", From: "ap1", To: "ap2", At: t0.Add(25 * time.Minute)},
		{ClientID: "c", From: "ap1", To: "ap2", At: t0},
		{ClientID: "c", From: "ap2", To: "ap1", At: t0.Add(5 * time.Minute)},
	}
	sortRoams(roams)
	if !roams[0].At.Equal(t0) || !roams[1].At.Equal(t0.Add(5*time.Minute)) {
		t.Fatalf("roams not sorted: %+v", roams)
	}
	if got := CountBounces(roams); got != 1 {
		t.Errorf("CountBounces = %d, want 1", got)
	}
	// A return after the window is not a bounce.
	late := []Roam{
		{From: "ap1", To: "ap2", At: t0},
		{From: "ap2", To: "ap1", At: t0.Add(20 * time.Minute)},
	}
	if got := CountBounces(late); got != 0 {
		t.Errorf("late CountBounces = %d, want 0", got)
	}
}

func TestAnalyzeStickyClients(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	hours := []Hour{}
	for i := 0; i < 3; i++ {
		at := now.Add(-time.Duration(i+1) * time.Hour)
		hours = append(hours,
			Hour{ClientID: "c1", DeviceID: "ap1", Hour: at, Stats: HourSummary{Samples: 3, Connected: 5, Median: -80}},
			Hour{ClientID: "c1", DeviceID: "ap2", Hour: at, Stats: HourSummary{Samples: 3, Connected: 1, Median: -60}},
		)
	}
	rep := Analyze(Input{
		Hours:       hours,
		DeviceNames: map[string]string{"ap1": "Hall AP", "ap2": "Kitchen AP"},
	}, now)
	found := false
	for _, s := range rep.Suggestions {
		if s.Code == "sticky_clients" {
			found = true
			if len(s.DeviceIDs) != 1 || s.DeviceIDs[0] != "ap1" {
				t.Errorf("sticky suggestion device ids = %v", s.DeviceIDs)
			}
		}
	}
	if !found {
		t.Fatalf("no sticky_clients suggestion in %+v", rep.Suggestions)
	}
}

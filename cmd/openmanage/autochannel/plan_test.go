package autochannel

import (
	"math"
	"testing"
	"time"
)

func TestWidth(t *testing.T) {
	cases := []struct {
		htmode string
		want   int
	}{
		{"HT20", 20},
		{"VHT40", 40},
		{"VHT80", 80},
		{"HE160", 160},
		{"", 20},
		{"VHT", 20},
		{"VHT80+80", 80},
		{"EHT320", 320},
	}
	for _, c := range cases {
		if got := Width(c.htmode); got != c.want {
			t.Errorf("Width(%q) = %d, want %d", c.htmode, got, c.want)
		}
	}
}

func TestCovered(t *testing.T) {
	cases := []struct {
		name string
		band string
		ch   int
		w    int
		want []int
	}{
		{"20", "5g", 36, 20, []int{36}},
		{"40 low", "5g", 36, 40, []int{36, 40}},
		{"40 high", "5g", 40, 40, []int{36, 40}},
		{"80", "5g", 36, 80, []int{36, 40, 44, 48}},
		{"160", "5g", 36, 160, []int{36, 40, 44, 48, 52, 56, 60, 64}},
		{"80 mid", "5g", 100, 80, []int{100, 104, 108, 112}},
		{"40 tail", "5g", 165, 40, []int{165, 169}},
		{"bad width", "5g", 36, 30, nil},
		{"not a block", "5g", 38, 80, nil},
		{"6g 80", "6g", 37, 80, []int{33, 37, 41, 45}},
		{"6g 160", "6g", 37, 160, []int{33, 37, 41, 45, 49, 53, 57, 61}},
		{"6g misaligned", "6g", 38, 80, nil},
	}
	for _, c := range cases {
		got := Covered(c.band, c.ch, c.w)
		if len(got) != len(c.want) {
			t.Errorf("%s: Covered(%q, %d, %d) = %v, want %v", c.name, c.band, c.ch, c.w, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: Covered(%q, %d, %d) = %v, want %v", c.name, c.band, c.ch, c.w, got, c.want)
				break
			}
		}
	}
}

func TestStaticDFSAndWeather(t *testing.T) {
	for _, c := range []struct {
		band string
		ch   int
		want bool
	}{
		{"5g", 36, false}, {"5g", 52, true}, {"5g", 100, true},
		{"5g", 144, true}, {"5g", 149, false}, {"6g", 52, false},
	} {
		if got := StaticDFS(c.band, c.ch); got != c.want {
			t.Errorf("StaticDFS(%q, %d) = %v, want %v", c.band, c.ch, got, c.want)
		}
	}
	for _, c := range []struct {
		ch   int
		want bool
	}{{119, false}, {120, true}, {124, true}, {128, true}, {132, false}} {
		if got := Weather(c.ch); got != c.want {
			t.Errorf("Weather(%d) = %v, want %v", c.ch, got, c.want)
		}
	}
}

func TestUsable(t *testing.T) {
	r := Radio{
		Band:     "5g",
		WidthMHz: 20,
		Allowed: map[int]Channel{
			36:  {},
			40:  {},
			52:  {DFS: true},
			120: {},
			124: {},
			149: {Unavailable: true},
		},
	}
	cases := []struct {
		name string
		ch   int
		set  Settings
		ok   bool
	}{
		{"plain", 36, Settings{}, true},
		{"not allowed", 44, Settings{}, false},
		{"dfs off", 52, Settings{}, false},
		{"dfs on", 52, Settings{AllowDFS: true}, true},
		{"weather", 120, Settings{AllowDFS: true}, false},
		{"unavailable", 149, Settings{}, false},
	}
	for _, c := range cases {
		_, ok := Usable(r, c.ch, c.set)
		if ok != c.ok {
			t.Errorf("%s: Usable(%d) = %v, want %v", c.name, c.ch, ok, c.ok)
		}
	}

	wide := r
	wide.WidthMHz = 40
	if _, ok := Usable(wide, 36, Settings{}); !ok {
		t.Error("40 MHz block 36-40 should be usable")
	}
	if _, ok := Usable(wide, 52, Settings{AllowDFS: true}); ok {
		t.Error("40 MHz block 52-56 should be refused because 56 is not allowed")
	}
}

func TestCost(t *testing.T) {
	r := Radio{
		Band:     "5g",
		WidthMHz: 20,
		Neighbours: []Neighbour{
			{BSSID: "a", Channel: 36, Signal: -40, Width: 20},
			{BSSID: "b", Channel: 40, Signal: -80, Width: 20},
			{BSSID: "c", Channel: 36, Signal: -40, Width: 20, Owner: "ap2"},
		},
		Busy: map[int]float64{36: 50, 40: 0},
	}
	// Channel 36: two neighbours at -40 (10 each) plus 50% busy * 0.2.
	if got := Cost(r, 36, []int{36}, nil); math.Abs(got-30) > 1e-9 {
		t.Errorf("Cost(36) = %v, want 30", got)
	}
	// Channel 40: one faint neighbour at -80 (weight 0.9) and no busy.
	if got := Cost(r, 40, []int{40}, nil); math.Abs(got-0.9) > 1e-9 {
		t.Errorf("Cost(40) = %v, want 0.9", got)
	}
	// A fleet radio moved to 40 is counted on 40 instead of its scanned 36.
	if got := Cost(r, 36, []int{36}, map[string]int{"ap2": 40}); math.Abs(got-20) > 1e-9 {
		t.Errorf("Cost(36) with chosen = %v, want 20", got)
	}
}

func TestPlanWaitsThenChanges(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	r := Radio{
		DeviceID: "d1", DeviceName: "AP", Radio: "radio0",
		Band: "5g", Channel: 36, WidthMHz: 20,
		Allowed: map[int]Channel{36: {}, 40: {}},
		Neighbours: []Neighbour{
			{BSSID: "x", Channel: 36, Signal: -40, Width: 20},
		},
	}
	first := Plan([]Radio{r}, nil, now, Settings{})
	if len(first) != 1 || first[0].Proposed != 40 || first[0].Action != "waiting" {
		t.Fatalf("first plan = %+v, want proposal 40 and waiting", first)
	}
	hist := map[string]History{r.Key(): {PendingTarget: 40, PendingCount: 1}}
	second := Plan([]Radio{r}, hist, now, Settings{})
	if len(second) != 1 || second[0].Action != "change" || second[0].Target != 40 {
		t.Fatalf("second plan = %+v, want change to 40", second)
	}
}

func TestPlanSkipsAndKeeps(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	radios := []Radio{
		{DeviceID: "d1", Radio: "r0", Band: "5g", Channel: 36, WidthMHz: 20, Skip: "no scan"},
		{DeviceID: "d2", Radio: "r0", Band: "5g", Channel: 36, WidthMHz: 20,
			Allowed: map[int]Channel{36: {}, 40: {}}},
	}
	out := Plan(radios, nil, now, Settings{})
	if out[0].Action != "skip" || out[0].Reason != "no scan" {
		t.Errorf("skip decision = %+v", out[0])
	}
	if out[1].Action != "keep" {
		t.Errorf("quiet radio = %+v, want keep", out[1])
	}
}

func TestQuietHoursAndClock(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 5, h, m, 0, 0, time.UTC) }
	cases := []struct {
		name       string
		now        time.Time
		start, end string
		want       bool
	}{
		{"inside", at(23, 30), "23:00", "06:00", true},
		{"after midnight", at(2, 0), "23:00", "06:00", true},
		{"outside", at(12, 0), "23:00", "06:00", false},
		{"same day inside", at(13, 0), "12:00", "14:00", true},
		{"same day outside", at(15, 0), "12:00", "14:00", false},
		{"bad start", at(13, 0), "25:00", "14:00", false},
		{"bad end", at(13, 0), "12:00", "14:99", false},
		{"equal", at(13, 0), "12:00", "12:00", false},
	}
	for _, c := range cases {
		if got := InQuietHours(c.now, c.start, c.end); got != c.want {
			t.Errorf("%s: InQuietHours = %v, want %v", c.name, got, c.want)
		}
	}
	for _, c := range []struct {
		in   string
		want int
		ok   bool
	}{
		{"00:00", 0, true}, {"23:59", 1439, true}, {"12:30", 750, true},
		{"7:00", 0, false}, {"24:00", 0, false}, {"12:60", 0, false}, {"", 0, false},
	} {
		got, ok := ParseClock(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("ParseClock(%q) = (%d, %v), want (%d, %v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestUsableSkipsRepeatRadar(t *testing.T) {
	r := Radio{Band: "5g", WidthMHz: 80, Allowed: map[int]Channel{52: {DFS: true}, 56: {DFS: true}, 60: {DFS: true}, 64: {DFS: true}}}
	if _, ok := Usable(r, 52, Settings{AllowDFS: true}); !ok {
		t.Fatal("DFS allowed, no radar history: usable")
	}
	r.RadarRepeat = map[int]bool{60: true}
	if _, ok := Usable(r, 52, Settings{AllowDFS: true}); ok {
		t.Fatal("an 80 MHz block holding a repeat-radar channel must not be usable")
	}
}

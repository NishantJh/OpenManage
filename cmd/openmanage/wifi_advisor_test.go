package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/advisor"
)

var advBase = time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)

// statsOf builds a summary of n readings at dbm, connected or not.
func statsOf(dbm, n int, connected bool) signalStats {
	var s signalStats
	for i := 0; i < n; i++ {
		s.add(dbm, connected)
	}
	return s
}

func hourRow(client, dev string, hoursAgo int, dbm int, connected bool) advisorHour {
	return advisorHour{ClientID: client, DeviceID: dev, Hour: advBase.Add(-time.Duration(hoursAgo) * time.Hour), Stats: statsOf(dbm, 4, connected).summary()}
}

func advInput(hours []advisorHour) advisorInput {
	return advisorInput{Hours: hours, DeviceNames: map[string]string{"ap1": "Hall", "ap2": "Bedroom", "ap3": "Kitchen"}, Rooms: map[string]string{}}
}

func findCode(rep advisorReport, code string) []advisorSuggestion {
	var out []advisorSuggestion
	for _, s := range rep.Suggestions {
		if s.Code == code {
			out = append(out, s)
		}
	}
	return out
}

func TestSignalStatsMedianMinMaxAndMerge(t *testing.T) {
	t.Parallel()
	var s signalStats
	for _, v := range []int{-70, -60, -62, -90, -61} {
		s.add(v, v == -70)
	}
	if s.Samples != 5 || s.Min != -90 || s.Max != -60 || s.Connected != 1 {
		t.Fatalf("summary: %+v", s)
	}
	// Sorted -90 -70 -62 -61 -60: the median is -62, read from a 2 dB bucket (-63..-62 midpoint -63+1=-62).
	if m := s.median(); m < -63 || m > -61 {
		t.Fatalf("median %v not within a bucket of -62", m)
	}
	// One value repeated: min and max clamp the bucket midpoint, so the median is exact.
	one := statsOf(-67, 5, false)
	if one.median() != -67 {
		t.Fatalf("single-value median %v", one.median())
	}
	// Out-of-range readings are clamped, never panic.
	var edge signalStats
	edge.add(-200, false)
	edge.add(15, false)
	if edge.Min != -120 || edge.Max != 0 || edge.Samples != 2 {
		t.Fatalf("clamp: %+v", edge)
	}
	if (signalStats{}).median() != 0 {
		t.Fatal("empty median")
	}
	// Merging equals adding everything to one summary.
	a, b := statsOf(-50, 3, true), statsOf(-80, 3, false)
	a.merge(b)
	var all signalStats
	for i := 0; i < 3; i++ {
		all.add(-50, true)
		all.add(-80, false)
	}
	if a != all {
		t.Fatalf("merge differs: %+v vs %+v", a, all)
	}
	if signalBin(-120) != 0 || signalBin(0) != 60 || signalBin(-1) != 59 {
		t.Fatalf("bins: %d %d %d", signalBin(-120), signalBin(0), signalBin(-1))
	}
}

func TestAdvisorEmptyHistory(t *testing.T) {
	t.Parallel()
	rep := analyzeAdvisor(advInput(nil), advBase)
	if len(rep.Suggestions) != 0 || len(rep.Notes) != 1 || rep.Suggestions == nil || rep.Notes == nil {
		t.Fatalf("empty: %+v", rep)
	}
}

func TestAdvisorStickyClients(t *testing.T) {
	t.Parallel()
	var hours []advisorHour
	for h := 1; h <= 3; h++ { // three hours: connected to Hall at -80, Bedroom hears -60
		hours = append(hours, hourRow("c1", "ap1", h, -80, true), hourRow("c1", "ap2", h, -60, false))
	}
	for h := 1; h <= 2; h++ { // only two hours: not repeated enough
		hours = append(hours, hourRow("c2", "ap1", h, -82, true), hourRow("c2", "ap2", h, -55, false))
	}
	// A client on a weak AP with no better alternative, and one whose gap is only 8 dB.
	for h := 1; h <= 4; h++ {
		hours = append(hours, hourRow("c3", "ap1", h, -80, true), hourRow("c3", "ap2", h, -88, false))
		hours = append(hours, hourRow("c4", "ap1", h, -78, true), hourRow("c4", "ap2", h, -70, false))
	}
	rep := analyzeAdvisor(advInput(hours), advBase)
	got := findCode(rep, "sticky_clients")
	if len(got) != 1 {
		t.Fatalf("suggestions: %+v", rep.Suggestions)
	}
	s := got[0]
	if s.Kind != "setting" || s.Setting == "" || s.Evidence.ClientCount != 1 || len(s.ClientIDs) != 1 || s.ClientIDs[0] != "c1" {
		t.Fatalf("sticky: %+v", s)
	}
	if s.Evidence.Figures[0].Value != -80 || s.Evidence.Figures[1].Value != -60 {
		t.Fatalf("figures: %+v", s.Evidence.Figures)
	}
	if !s.Evidence.From.Equal(advBase.Add(-3*time.Hour)) || !s.Evidence.To.Equal(advBase) {
		t.Fatalf("range %v - %v", s.Evidence.From, s.Evidence.To)
	}
	if !strings.Contains(s.Title, "Hall") {
		t.Fatalf("title: %s", s.Title)
	}
}

func TestAdvisorStickyIgnoresThinHours(t *testing.T) {
	t.Parallel()
	var hours []advisorHour
	for h := 1; h <= 5; h++ {
		cur := advisorHour{ClientID: "c1", DeviceID: "ap1", Hour: advBase.Add(-time.Duration(h) * time.Hour), Stats: statsOf(-85, 1, true).summary()}
		hours = append(hours, cur, hourRow("c1", "ap2", h, -50, false))
	}
	if got := findCode(analyzeAdvisor(advInput(hours), advBase), "sticky_clients"); len(got) != 0 {
		t.Fatalf("one-sample hours must not count: %+v", got)
	}
}

func TestAdvisorWeakCoverage(t *testing.T) {
	t.Parallel()
	var hours []advisorHour
	for h := 1; h <= 8; h++ { // Bedroom's AP is the best AP for this client and is always weak
		hours = append(hours, hourRow("c1", "ap2", h, -80, true), hourRow("c1", "ap1", h, -90, false))
	}
	in := advInput(hours)
	in.Rooms = map[string]string{"ap2": "Bedroom"}
	got := findCode(analyzeAdvisor(in, advBase), "weak_coverage")
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	s := got[0]
	if s.Kind != "physical" || s.Setting != "" || !strings.Contains(s.Title, "Bedroom") || s.Evidence.ClientCount != 1 {
		t.Fatalf("coverage: %+v", s)
	}
	if s.Evidence.Figures[0].Value != -80 || s.Evidence.Figures[1].Value != 100 {
		t.Fatalf("figures: %+v", s.Evidence.Figures)
	}

	// Mixed: weak only half the time, or too little history, gives no suggestion.
	var mixed []advisorHour
	for h := 1; h <= 8; h++ {
		dbm := -60
		if h%2 == 0 {
			dbm = -80
		}
		mixed = append(mixed, hourRow("c1", "ap2", h, dbm, true))
	}
	if got := findCode(analyzeAdvisor(advInput(mixed), advBase), "weak_coverage"); len(got) != 0 {
		t.Fatalf("mixed: %+v", got)
	}
	if got := findCode(analyzeAdvisor(advInput(hours[:6]), advBase), "weak_coverage"); len(got) != 0 {
		t.Fatalf("only 3 client-hours: %+v", got)
	}
	// Without a placed room the place is named after the AP.
	if got := findCode(analyzeAdvisor(advInput(hours), advBase), "weak_coverage"); len(got) != 1 || !strings.Contains(got[0].Title, "near Bedroom") {
		t.Fatalf("no room: %+v", got)
	}
}

func TestAdvisorApOverlap(t *testing.T) {
	t.Parallel()
	var hours []advisorHour
	for h := 1; h <= 12; h++ { // both strong, 3 dB apart
		hours = append(hours, hourRow("c1", "ap1", h, -55, true), hourRow("c1", "ap2", h, -58, false))
	}
	for h := 1; h <= 12; h++ { // a different pair: strong and weak, not overlap
		hours = append(hours, hourRow("c2", "ap1", h, -50, true), hourRow("c2", "ap3", h, -85, false))
	}
	got := findCode(analyzeAdvisor(advInput(hours), advBase), "ap_overlap")
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	s := got[0]
	if s.Kind != "setting" || s.Severity != "note" || strings.Join(s.Devices, ",") != "Bedroom,Hall" || s.Evidence.ClientCount != 1 {
		t.Fatalf("overlap: %+v", s)
	}
	if s.Evidence.Figures[2].Value != 100 {
		t.Fatalf("share: %+v", s.Evidence.Figures)
	}
	if got := findCode(analyzeAdvisor(advInput(hours[:8]), advBase), "ap_overlap"); len(got) != 0 {
		t.Fatalf("under the minimum shared hours: %+v", got)
	}
}

func roam(client, from, to string, min int) advisorRoam {
	return advisorRoam{ClientID: client, From: from, To: to, At: advBase.Add(time.Duration(min) * time.Minute)}
}

func TestAdvisorPingPong(t *testing.T) {
	t.Parallel()
	in := advInput(nil)
	// c1 bounces Hall -> Bedroom -> Hall -> Bedroom -> Hall: 3 bounces in 4 roams within 15 min each.
	in.Roams = []advisorRoam{roam("c1", "ap1", "ap2", 0), roam("c1", "ap2", "ap1", 5), roam("c1", "ap1", "ap2", 10), roam("c1", "ap2", "ap1", 15),
		// c2 roams out and back an hour later: not a bounce. c3 moves on to a third AP.
		roam("c2", "ap1", "ap2", 100), roam("c2", "ap2", "ap1", 200),
		roam("c3", "ap1", "ap2", 0), roam("c3", "ap2", "ap3", 5),
		{ClientID: "c4", From: "", To: "ap1", At: advBase}}
	got := findCode(analyzeAdvisor(in, advBase), "ping_pong")
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	s := got[0]
	if s.Evidence.ClientCount != 1 || s.ClientIDs[0] != "c1" || s.Kind != "setting" {
		t.Fatalf("ping-pong: %+v", s)
	}
	f := s.Evidence.Figures
	if f[0].Value != 7 || f[1].Value != 3 || f[2].Value != 3 {
		t.Fatalf("figures: %+v", f)
	}
	if !s.Evidence.From.Equal(advBase) || !s.Evidence.To.Equal(advBase.Add(200*time.Minute)) {
		t.Fatalf("range: %v %v", s.Evidence.From, s.Evidence.To)
	}
	// Two bounces are below the threshold.
	in.Roams = in.Roams[:3]
	if got := findCode(analyzeAdvisor(in, advBase), "ping_pong"); len(got) != 0 {
		t.Fatalf("below threshold: %+v", got)
	}
}

func TestAdvisorPingPongIgnoresMobileDevices(t *testing.T) {
	t.Parallel()
	in := advInput(nil)
	in.ClientTypes = map[string]string{
		"phone": clientTypePhone, "laptop": clientTypeLaptop, "tv": clientTypeTV,
	}
	// A phone and a laptop bounce between the same pair: normal for mobile devices.
	in.Roams = []advisorRoam{
		roam("phone", "ap1", "ap2", 0), roam("phone", "ap2", "ap1", 5),
		roam("phone", "ap1", "ap2", 10), roam("phone", "ap2", "ap1", 15),
		roam("laptop", "ap1", "ap2", 0), roam("laptop", "ap2", "ap1", 5),
		roam("laptop", "ap1", "ap2", 10), roam("laptop", "ap2", "ap1", 15),
	}
	if got := findCode(analyzeAdvisor(in, advBase), "ping_pong"); len(got) != 0 {
		t.Fatalf("mobile devices must not trigger ping-pong: %+v", got)
	}
	// A static TV bouncing between the same pair still triggers the warning.
	in.Roams = append(in.Roams,
		roam("tv", "ap1", "ap2", 0), roam("tv", "ap2", "ap1", 5),
		roam("tv", "ap1", "ap2", 10), roam("tv", "ap2", "ap1", 15),
	)
	got := findCode(analyzeAdvisor(in, advBase), "ping_pong")
	if len(got) != 1 || len(got[0].ClientIDs) != 1 || got[0].ClientIDs[0] != "tv" {
		t.Fatalf("static device should trigger ping-pong: %+v", got)
	}
}

func TestAdvisorPingPongUsesTheRoamingChecklist(t *testing.T) {
	t.Parallel()
	in := advInput(nil)
	in.Devices = []roamingDevice{
		{ID: "ap1", Name: "Hall", Cfg: uciConfig{
			"wireless.default_radio0": "wifi-device", "wireless.default_radio0.band": "5g",
			"wireless.main1": "wifi-iface", "wireless.main1.mode": "ap", "wireless.main1.ssid": "Home", "wireless.main1.device": "default_radio0",
			"wireless.main1.encryption": "psk2", "wireless.main1.ieee80211r": "1", "wireless.main1.ieee80211k": "0", "wireless.main1.bss_transition": "0",
		}},
		{ID: "ap2", Name: "Bedroom", Cfg: uciConfig{
			"wireless.default_radio0": "wifi-device", "wireless.default_radio0.band": "5g",
			"wireless.main1": "wifi-iface", "wireless.main1.mode": "ap", "wireless.main1.ssid": "Home", "wireless.main1.device": "default_radio0",
			"wireless.main1.encryption": "psk2", "wireless.main1.ieee80211r": "1", "wireless.main1.ieee80211k": "1", "wireless.main1.bss_transition": "1",
		}},
	}
	in.Roams = []advisorRoam{roam("c1", "ap1", "ap2", 0), roam("c1", "ap2", "ap1", 5), roam("c1", "ap1", "ap2", 10), roam("c1", "ap2", "ap1", 15)}
	got := findCode(analyzeAdvisor(in, advBase), "ping_pong")
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	s := got[0]
	if !strings.Contains(s.Setting, "Hall (Home): 802.11k is off") || !strings.Contains(s.Setting, "Hall (Home): 802.11v is off") {
		t.Fatalf("setting must name the options that are off: %q", s.Setting)
	}
	if strings.Contains(s.Setting, "802.11r is off") {
		t.Fatalf("802.11r is on and must not be named: %q", s.Setting)
	}
	if strings.Contains(s.Setting, "Bedroom") {
		t.Fatalf("Bedroom already has every option on: %q", s.Setting)
	}
	if strings.Contains(s.Setting, "usteer") {
		t.Fatalf("usteer is not configured and must not be mentioned: %q", s.Setting)
	}
	// OpenManage has no control for usteer's signal-difference threshold, so it is never advised.
	in.Devices[0].Cfg["usteer.@usteer[0]"] = "usteer"
	if got := findCode(analyzeAdvisor(in, advBase), "ping_pong"); strings.Contains(got[0].Setting, "usteer") {
		t.Fatalf("advice with no control to act on: %q", got[0].Setting)
	}
}

func TestChannelsOverlap(t *testing.T) {
	t.Parallel()
	cases := []struct {
		band string
		a, b int
		want bool
	}{
		{"2g", 1, 1, true}, {"2g", 1, 4, true}, {"2g", 1, 5, true}, {"2g", 1, 6, false}, {"2g", 6, 11, false}, {"2g", 6, 9, true},
		{"5g", 36, 36, true}, {"5g", 36, 40, false}, {"6g", 5, 5, true},
	}
	for _, c := range cases {
		if advisor.ChannelsOverlap(c.band, c.a, c.b) != c.want {
			t.Errorf("%s %d/%d want %v", c.band, c.a, c.b, c.want)
		}
	}
}

func TestAdvisorChannelClash(t *testing.T) {
	t.Parallel()
	cap := advBase.Add(-24 * time.Hour)
	in := advInput(nil)
	in.Radios = []advisorRadio{
		{DeviceID: "ap1", Band: "2g", Channel: 6, CapturedAt: cap}, {DeviceID: "ap2", Band: "2g", Channel: 6, CapturedAt: cap},
		{DeviceID: "ap3", Band: "2g", Channel: 11, CapturedAt: cap}, {DeviceID: "ap1", Band: "5g", Channel: 36, CapturedAt: cap},
		{DeviceID: "ap2", Band: "5g", Channel: 40, CapturedAt: cap}, {DeviceID: "ap1", Band: "2g", Channel: 6, CapturedAt: cap},
	}
	got := findCode(analyzeAdvisor(in, advBase), "channel_clash")
	if len(got) != 1 || got[0].Severity != "note" || !strings.Contains(got[0].Title, "the same channel") || !strings.Contains(got[0].Title, "2.4 GHz") {
		t.Fatalf("got %+v", got)
	}
	if !got[0].Evidence.From.Equal(cap) || got[0].Evidence.ClientCount != 0 {
		t.Fatalf("evidence: %+v", got[0].Evidence)
	}
	// The same pair also hearing common clients is a warning, with those clients as evidence.
	in.Hours = []advisorHour{hourRow("c1", "ap1", 2, -60, true), hourRow("c1", "ap2", 2, -65, false)}
	got = findCode(analyzeAdvisor(in, advBase), "channel_clash")
	if len(got) != 1 || got[0].Severity != "warning" || got[0].Evidence.ClientCount != 1 {
		t.Fatalf("shared clients: %+v", got)
	}
}

func TestAdvisorRadiosFromSnapshots(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(`package wireless
config wifi-device 'radio0'
	option band '2g'
	option channel '1'
config wifi-iface 'a'
	option device 'radio0'
	option mode 'ap'
	option ssid 'Home'
config wifi-device 'radio1'
	option band '5g'
	option channel 'auto'
config wifi-iface 'b'
	option device 'radio1'
	option mode 'ap'
	option ssid 'Home'
`)
	if err != nil {
		t.Fatal(err)
	}
	got := advisorRadios([]roamingDevice{{ID: "ap1", Name: "Hall", Cfg: cfg, CapturedAt: advBase}, {ID: "ap2", Name: "none"}}, []byte("k"))
	if len(got) != 1 || got[0].Band != "2g" || got[0].Channel != 1 || got[0].DeviceID != "ap1" {
		t.Fatalf("radios: %+v", got)
	}
}

func TestAdvisorOrdersWarningsFirstAndHasNoMAC(t *testing.T) {
	t.Parallel()
	in := advInput(nil)
	in.Radios = []advisorRadio{{DeviceID: "ap1", Band: "5g", Channel: 36}, {DeviceID: "ap2", Band: "5g", Channel: 36}}
	in.Roams = []advisorRoam{roam("c1", "ap1", "ap2", 0), roam("c1", "ap2", "ap1", 5), roam("c1", "ap1", "ap2", 10), roam("c1", "ap2", "ap1", 15)}
	rep := analyzeAdvisor(in, advBase)
	if len(rep.Suggestions) != 2 || rep.Suggestions[0].Code != "ping_pong" || rep.Suggestions[1].Code != "channel_clash" {
		t.Fatalf("order: %+v", rep.Suggestions)
	}
}

func TestAdvisorRadiosSkipDisabledRadio(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(`package wireless
config wifi-device 'radio0'
	option band '2g'
	option channel '6'
	option disabled '1'
config wifi-iface 'a'
	option device 'radio0'
	option mode 'ap'
	option ssid 'Home'
config wifi-device 'radio1'
	option band '5g'
	option channel '36'
config wifi-iface 'b'
	option device 'radio1'
	option mode 'ap'
	option ssid 'Home'
`)
	if err != nil {
		t.Fatal(err)
	}
	got := advisorRadios([]roamingDevice{{ID: "ap1", Name: "Hall", Cfg: cfg, CapturedAt: advBase}}, []byte("k"))
	if len(got) != 1 || got[0].Band != "5g" {
		t.Fatalf("a disabled radio must not count: %+v", got)
	}
}

// A suggestion built without evidence must still serialize arrays, not null: the web page calls
// .length on them, and a null blanked the whole Roaming tab.
func TestAdvisorSuggestionsNeverHaveNullArrays(t *testing.T) {
	t.Parallel()
	cfg := func() uciConfig {
		return uciConfig{"wireless.a": "wifi-iface", "wireless.a.ssid": "Home", "wireless.a.mode": "ap", "wireless.a.ieee80211k": "1"}
	}
	in := advisorInput{
		Devices:     []roamingDevice{{ID: "d1", Name: "A", Cfg: cfg()}, {ID: "d2", Name: "B", Cfg: cfg()}},
		DeviceNames: map[string]string{"d1": "A", "d2": "B"},
		NeighSync:   map[string]bool{"d1": false, "d2": false},
	}
	rep := analyzeAdvisor(in, advBase)
	found := false
	for _, s := range rep.Suggestions {
		if s.Code == "neighbor_sync_missing" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected a neighbor_sync_missing suggestion")
	}
	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "null") {
		t.Fatalf("report JSON contains null: %s", raw)
	}
}

func TestAdvisorDFSRadarHits(t *testing.T) {
	t.Parallel()
	in := advInput(nil)
	in.Radios = []advisorRadio{
		{DeviceID: "ap1", Radio: "radio1", Band: "5g", Channel: 52, CapturedAt: advBase},
		{DeviceID: "ap2", Radio: "radio1", Band: "5g", Channel: 36, CapturedAt: advBase},
	}
	in.Radar = []advisorRadarEvent{
		{DeviceID: "ap1", Channel: 52, Count: 3, LastSeen: advBase.Format(time.RFC3339)},
		{DeviceID: "ap2", Channel: 60, Count: 2, LastSeen: advBase.Format(time.RFC3339)}, // below threshold
		{DeviceID: "ap2", Channel: 36, Count: 5, LastSeen: advBase.Format(time.RFC3339)}, // non-DFS channel
	}
	rep := analyzeAdvisor(in, advBase)
	hits := findCode(rep, "dfs_radar")
	if len(hits) != 1 {
		t.Fatalf("dfs_radar suggestions = %d, want 1: %+v", len(hits), hits)
	}
	s := hits[0]
	if s.Kind != "setting" || s.Severity != "warning" || s.RadarRadio == nil || s.RadarRadio.Radio != "radio1" {
		t.Fatalf("unexpected dfs_radar suggestion: %+v", s)
	}
	if len(s.Devices) != 1 || s.Devices[0] != "Hall" {
		t.Fatalf("devices = %+v, want [Hall]", s.Devices)
	}
	if len(s.Evidence.Figures) != 2 || s.Evidence.Figures[0].Value != 3 || s.Evidence.Figures[1].Value != 52 {
		t.Fatalf("figures = %+v", s.Evidence.Figures)
	}

	// Radio already moved off DFS to a fixed non-DFS channel: stale radar log must not warn.
	inNonDFS := advInput(nil)
	inNonDFS.Devices = []roamingDevice{{
		ID: "ap1", Name: "Hall",
		Cfg: uciConfig{"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g", "wireless.radio1.channel": "36"},
	}}
	inNonDFS.Radios = []advisorRadio{{DeviceID: "ap1", Radio: "radio1", Band: "5g", Channel: 36, CapturedAt: advBase}}
	inNonDFS.Radar = []advisorRadarEvent{{DeviceID: "ap1", Channel: 52, Count: 4, LastSeen: advBase.Format(time.RFC3339)}}
	if got := findCode(analyzeAdvisor(inNonDFS, advBase), "dfs_radar"); len(got) != 0 {
		t.Fatalf("expected stale radar on fixed non-DFS radio to be suppressed, got %+v", got)
	}

	// 5 GHz radio on 'auto': still warn and populate radarRadio so Apply-all can pin a non-DFS channel.
	inAuto := advInput(nil)
	inAuto.Devices = []roamingDevice{{
		ID: "ap1", Name: "Hall",
		Cfg: uciConfig{"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g", "wireless.radio1.channel": "auto"},
	}}
	inAuto.Radar = []advisorRadarEvent{{DeviceID: "ap1", Channel: 52, Count: 3, LastSeen: advBase.Format(time.RFC3339)}}
	autoHits := findCode(analyzeAdvisor(inAuto, advBase), "dfs_radar")
	if len(autoHits) != 1 || autoHits[0].RadarRadio == nil || autoHits[0].RadarRadio.Radio != "radio1" {
		t.Fatalf("auto-channel dfs_radar = %+v", autoHits)
	}
}

func TestSmartHomeTuningAdvice(t *testing.T) {
	t.Parallel()
	in := advisorInput{
		ClientTypes: map[string]string{"c1": clientTypeSmart},
		Devices: []roamingDevice{{
			ID: "ap1", Name: "Living AP",
			Cfg: uciConfig{
				"wireless.radio0":                    "wifi-device",
				"wireless.radio0.band":               "2g",
				"wireless.default_radio0":            "wifi-iface",
				"wireless.default_radio0.device":     "radio0",
				"wireless.default_radio0.ssid":       "SmartDevices",
				"wireless.default_radio0.encryption": "sae",
				"wireless.default_radio0.ieee80211w": "2",
				"wireless.default_radio0.ieee80211r": "1",
			},
		}},
	}
	sugs := advisor.SmartHomeTuningAdvice(in)
	if len(sugs) != 1 || sugs[0].Code != "smart_home_tuning" || sugs[0].Severity != "warning" || sugs[0].Kind != "setting" {
		t.Fatalf("unexpected smartHomeTuningAdvice: %+v", sugs)
	}
	if !strings.Contains(sugs[0].Detail, "WPA3-only") || !strings.Contains(sugs[0].Detail, "PMF") || !strings.Contains(sugs[0].Detail, "802.11r") || !strings.HasPrefix(sugs[0].Detail, "2.4 GHz network") {
		t.Fatalf("expected 2.4 GHz phrasing and all 3 issues in detail, got %q", sugs[0].Detail)
	}

	// A 5 GHz network named "HomeWiFi" must NOT be misclassified as a smart-home network,
	// whereas a 5 GHz smart-named SSID uses "Smart-home network" wording rather than "2.4 GHz network".
	in5Only := advisorInput{
		ClientTypes: map[string]string{"c1": clientTypeSmart},
		Devices: []roamingDevice{{
			ID: "ap1", Name: "Living AP",
			Cfg: uciConfig{
				"wireless.radio1":                    "wifi-device",
				"wireless.radio1.band":               "5g",
				"wireless.default_radio1":            "wifi-iface",
				"wireless.default_radio1.device":     "radio1",
				"wireless.default_radio1.ssid":       "HomeWiFi",
				"wireless.default_radio1.encryption": "sae",
			},
		}},
	}
	if got := advisor.SmartHomeTuningAdvice(in5Only); len(got) != 0 {
		t.Fatalf("5 GHz HomeWiFi should not trigger smartHomeTuningAdvice, got %+v", got)
	}
	in5Only.Devices[0].Cfg["wireless.default_radio1.ssid"] = "IoT-5G"
	gotSmart5 := advisor.SmartHomeTuningAdvice(in5Only)
	if len(gotSmart5) != 1 || !strings.HasPrefix(gotSmart5[0].Detail, "Smart-home network") {
		t.Fatalf("expected non-2.4 GHz smart-home prefix, got %+v", gotSmart5)
	}
}

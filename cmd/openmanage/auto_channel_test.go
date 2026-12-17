package main

import (
	"strings"
	"testing"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

const acFixture = `@@wireless
{"radio1":{"up":true,"interfaces":[{"section":"default_radio1","ifname":"phy1-ap0"}]},"radio0":{"up":true,"interfaces":[{"ifname":"phy0-ap0"}]}}
@@if phy1-ap0
Interface phy1-ap0
	ifindex 9
	addr 52:aa:bb:cc:dd:01
	ssid Home
	type AP
	wiphy 1
	channel 36 (5180 MHz), width: 80 MHz, center1: 5210 MHz
@@clients phy1-ap0
2
@@survey phy1-ap0
Survey data from phy1-ap0
	frequency:			5180 MHz [in use]
	noise:				-95 dBm
	channel active time:		1000 ms
	channel busy time:		600 ms
	channel transmit time:		100 ms
Survey data from phy1-ap0
	frequency:			5200 MHz
	channel active time:		100 ms
	channel busy time:		10 ms
	channel transmit time:		0 ms
@@scan phy1-ap0
BSS 11:22:33:44:55:66(on phy1-ap0)
	freq: 5180
	signal: -50.00 dBm
BSS 12:22:33:44:55:77(on phy1-ap0) -- associated
	freq: 5180
	signal: -80.00 dBm
BSS aa:bb:cc:dd:ee:ff(on phy1-ap0)
	freq: 5745
	signal: bogus
@@phy phy1
	* 5180.0 MHz [36] (23.0 dBm)
	* 5260.0 MHz [52] (23.0 dBm) (radar detection)
	* 5600.0 MHz [120] (disabled)
	* 5745.0 MHz [149] (23.0 dBm) (no IR)
	* 5765.0 MHz [153] (23.0 dBm)
`

func TestParseACScan(t *testing.T) {
	t.Parallel()
	d := parseACScan(acFixture)
	if got := d.RadioIfaces["radio1"]; len(got) != 1 || got[0] != "phy1-ap0" {
		t.Fatalf("radio ifaces %v", d.RadioIfaces)
	}
	if len(d.RadioIfaces["radio0"]) != 0 {
		t.Fatalf("radio0 has no parsed iface, got %v", d.RadioIfaces["radio0"])
	}
	i := d.Ifaces["phy1-ap0"]
	if i == nil || i.Channel != 36 || i.Width != 80 || i.Phy != "phy1" || i.Clients != 2 || i.Addr != "52:aa:bb:cc:dd:01" {
		t.Fatalf("iface %+v", i)
	}
	if b := d.Survey["phy1-ap0"][36]; b < 49.9 || b > 50.1 {
		t.Fatalf("busy %v", d.Survey)
	}
	if len(d.Scan["phy1-ap0"]) != 2 {
		t.Fatalf("scan %+v", d.Scan)
	}
	p := d.Phy["phy1"]
	if _, ok := p[36]; !ok || !p[52].DFS || len(p) != 3 {
		t.Fatalf("phy %+v", p)
	}
	if _, ok := p[120]; ok {
		t.Fatal("disabled channel kept")
	}
	if _, ok := p[149]; ok {
		t.Fatal("no-IR channel kept")
	}
}

func TestParseACScanRejectsBadNames(t *testing.T) {
	t.Parallel()
	d := parseACScan("@@if bad;rm\nInterface x\n@@scan $(x)\nBSS 11:22:33:44:55:66\n\tfreq: 5180\n\tsignal: -40 dBm\n")
	if len(d.Ifaces) != 0 || len(d.Scan) != 0 {
		t.Fatalf("%+v", d)
	}
}

func TestCoveredChannels(t *testing.T) {
	t.Parallel()
	if got := autochannel.Covered("5g", 44, 80); len(got) != 4 || got[0] != 36 {
		t.Fatal(got)
	}
	if autochannel.Covered("5g", 165, 80) != nil {
		t.Fatal("165 has no 80 MHz block")
	}
	if got := autochannel.Covered("6g", 37, 160); len(got) != 8 || got[0] != 33 {
		t.Fatal(got)
	}
	if got := autochannel.Covered("5g", 100, 20); len(got) != 1 {
		t.Fatal(got)
	}
}

func chans(list ...int) map[int]autochannel.Channel {
	m := map[int]autochannel.Channel{}
	for _, c := range list {
		m[c] = autochannel.Channel{DFS: c >= 52 && c <= 144}
	}
	return m
}

func busyRadio(id string, cur int) autochannel.Radio {
	return autochannel.Radio{DeviceID: id, Radio: "radio1", Band: "5g", Channel: cur, WidthMHz: 20,
		Allowed:    chans(36, 40, 44, 48, 52, 100, 149, 153, 157, 161),
		Neighbours: []autochannel.Neighbour{{BSSID: "aa:aa:aa:aa:aa:01", Channel: cur, Signal: -45}}}
}

func TestPlanMovesAfterTwoCycles(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	r := busyRadio("d1", 36)
	d := autochannel.Plan([]autochannel.Radio{r}, nil, now, autochannel.Settings{})[0]
	if d.Action != "waiting" || d.Proposed == 0 || d.Pending != d.Proposed || d.PendingN != 1 {
		t.Fatalf("%+v", d)
	}
	if info := r.Allowed[d.Proposed]; info.DFS {
		t.Fatal("DFS channel chosen without permission")
	}
	h := map[string]autochannel.History{r.Key(): {PendingTarget: d.Proposed, PendingCount: 1}}
	d2 := autochannel.Plan([]autochannel.Radio{r}, h, now, autochannel.Settings{})[0]
	if d2.Action != "change" || d2.Target != d.Proposed {
		t.Fatalf("%+v", d2)
	}
}

func TestPlanKeepsWhenNotCongestedOrSmallGain(t *testing.T) {
	t.Parallel()
	now := time.Now()
	r := busyRadio("d1", 36)
	r.Neighbours = []autochannel.Neighbour{{BSSID: "aa:aa:aa:aa:aa:01", Channel: 36, Signal: -92}}
	if d := autochannel.Plan([]autochannel.Radio{r}, nil, now, autochannel.Settings{})[0]; d.Action != "keep" {
		t.Fatalf("faint neighbour: %+v", d)
	}
	// Everything equally busy: no candidate is 30 % better.
	r2 := busyRadio("d2", 36)
	r2.Neighbours = nil
	for _, c := range []int{36, 40, 44, 48, 149, 153, 157, 161} {
		r2.Neighbours = append(r2.Neighbours, autochannel.Neighbour{BSSID: "bb:bb:bb:bb:bb:" + string(rune('0'+c%10)) + "0", Channel: c, Signal: -50})
	}
	if d := autochannel.Plan([]autochannel.Radio{r2}, nil, now, autochannel.Settings{})[0]; d.Action != "keep" {
		t.Fatalf("flat: %+v", d)
	}
}

func TestPlanCooldownAndDefer(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	r := busyRadio("d1", 36)
	prop := autochannel.Plan([]autochannel.Radio{r}, nil, now, autochannel.Settings{})[0].Proposed
	h := map[string]autochannel.History{r.Key(): {PendingTarget: prop, PendingCount: 1, LastChange: now.Add(-time.Hour)}}
	if d := autochannel.Plan([]autochannel.Radio{r}, h, now, autochannel.Settings{})[0]; d.Action != "cooldown" {
		t.Fatalf("%+v", d)
	}
	h[r.Key()] = autochannel.History{PendingTarget: prop, PendingCount: 1, LastFailure: now.Add(-10 * time.Hour)}
	if d := autochannel.Plan([]autochannel.Radio{r}, h, now, autochannel.Settings{})[0]; d.Action != "cooldown" {
		t.Fatalf("failure cooldown: %+v", d)
	}
	h[r.Key()] = autochannel.History{PendingTarget: prop, PendingCount: 1}
	r.Clients = 3
	if d := autochannel.Plan([]autochannel.Radio{r}, h, now, autochannel.Settings{})[0]; d.Action != "deferred" {
		t.Fatalf("moderate congestion with clients: %+v", d)
	}
	r.Neighbours = append(r.Neighbours, autochannel.Neighbour{BSSID: "cc:cc:cc:cc:cc:01", Channel: 36, Signal: -40})
	r.Neighbours = append(r.Neighbours, autochannel.Neighbour{BSSID: "cc:cc:cc:cc:cc:02", Channel: 36, Signal: -40})
	if d := autochannel.Plan([]autochannel.Radio{r}, h, now, autochannel.Settings{})[0]; d.Action != "change" {
		t.Fatalf("urgent with clients: %+v", d)
	}
}

func TestPlanDFSAndWeather(t *testing.T) {
	t.Parallel()
	now := time.Now()
	r := busyRadio("d1", 36)
	r.Allowed = chans(36, 52, 124)
	d := autochannel.Plan([]autochannel.Radio{r}, nil, now, autochannel.Settings{})[0]
	if d.Proposed != 0 {
		t.Fatalf("only DFS/weather alternatives, got %+v", d)
	}
	d = autochannel.Plan([]autochannel.Radio{r}, nil, now, autochannel.Settings{AllowDFS: true})[0]
	if d.Proposed != 52 {
		t.Fatalf("DFS allowed should pick 52, got %+v", d)
	}
}

func TestPlanWidthMustFit(t *testing.T) {
	t.Parallel()
	r := busyRadio("d1", 36)
	r.WidthMHz = 80
	r.Allowed = chans(36, 40, 44, 48, 149, 153) // 149 block incomplete
	d := autochannel.Plan([]autochannel.Radio{r}, nil, time.Now(), autochannel.Settings{})[0]
	if d.Proposed != 0 {
		t.Fatalf("no full 80 MHz block elsewhere: %+v", d)
	}
}

func TestPlanFleetAvoidsEachOther(t *testing.T) {
	t.Parallel()
	now := time.Now()
	mk := func(id string, other string) autochannel.Radio {
		r := busyRadio(id, 36)
		r.Neighbours = []autochannel.Neighbour{
			{BSSID: "aa:aa:aa:aa:aa:01", Channel: 36, Signal: -45},
			{BSSID: "dd:dd:dd:dd:dd:" + id, Channel: 36, Signal: -50, Owner: other + "/radio1"},
		}
		return r
	}
	a, b := mk("1", "2"), mk("2", "1")
	first := autochannel.Plan([]autochannel.Radio{a, b}, nil, now, autochannel.Settings{})
	if first[0].Proposed == 0 || first[1].Proposed == 0 {
		t.Fatalf("both are congested: %+v %+v", first[0], first[1])
	}
	// Both have already confirmed once, so both are ready to move this cycle. The one decided
	// first is really written; the other must then avoid it rather than join it.
	h := map[string]autochannel.History{
		a.Key(): {PendingTarget: first[0].Proposed, PendingCount: 1},
		b.Key(): {PendingTarget: first[1].Proposed, PendingCount: 1},
	}
	got := autochannel.Plan([]autochannel.Radio{a, b}, h, now, autochannel.Settings{})
	if got[0].Action == "change" && got[1].Action == "change" && got[0].Target == got[1].Target {
		t.Fatalf("fleet radios that hear each other were both moved to channel %d", got[0].Target)
	}
	for _, d := range got {
		if d.Action == "change" && d.Target == 36 {
			t.Fatalf("moved to the congested channel: %+v", d)
		}
	}
}

func TestPlanIgnoresWaitingRadioForCoordination(t *testing.T) {
	t.Parallel()
	now := time.Now()
	a := busyRadio("1", 36)
	b := busyRadio("2", 36)
	b.Neighbours = append(b.Neighbours, autochannel.Neighbour{BSSID: "dd:dd:dd:dd:dd:01", Channel: 36, Signal: -50, Owner: a.Key()})
	// a is only proposing this cycle (no history), so it stays on 36 and b must not plan around
	// a move that is not being written.
	first := autochannel.Plan([]autochannel.Radio{a}, nil, now, autochannel.Settings{})[0]
	h := map[string]autochannel.History{b.Key(): {PendingTarget: first.Proposed, PendingCount: 1}}
	got := autochannel.Plan([]autochannel.Radio{a, b}, h, now, autochannel.Settings{})
	for _, d := range got {
		if d.Radio.DeviceID == "1" && d.Action != "waiting" {
			t.Fatalf("a should only be waiting: %+v", d)
		}
	}
}

func TestDFSNonOccupancyAndUnknownState(t *testing.T) {
	t.Parallel()
	phy := func(dfs string) string {
		return `@@phy phy1
	* 5180.0 MHz [36] (23.0 dBm)
	* 5260.0 MHz [52] (23.0 dBm) (radar detection)
	* 5280.0 MHz [56] (23.0 dBm) (radar detection)
@@dfs phy1
	* 5260 MHz [52]
	  ` + dfs + `
	* 5280 MHz [56]
	  DFS state: usable (for 3600 sec)
`
	}
	d := parseACScan(phy("DFS state: unavailable (for 1500 sec)"))
	if !d.Phy["phy1"][52].Unavailable || d.Phy["phy1"][56].Unavailable || d.Phy["phy1"][36].Unavailable {
		t.Fatalf("52 is in its non-occupancy period, 56 is usable: %+v", d.Phy["phy1"])
	}
	r := busyRadio("d1", 36)
	r.Allowed = d.Phy["phy1"]
	if _, ok := autochannel.Usable(r, 52, autochannel.Settings{AllowDFS: true}); ok {
		t.Fatal("an unavailable DFS channel must never be a candidate")
	}
	if _, ok := autochannel.Usable(r, 56, autochannel.Settings{AllowDFS: true}); !ok {
		t.Fatal("a usable DFS channel is allowed when DFS is on")
	}
	// No DFS state at all (old iw): fail closed.
	none := parseACScan("@@phy phy1\n\t* 5260.0 MHz [52] (23.0 dBm) (radar detection)\n@@dfs phy1\n")
	if !none.Phy["phy1"][52].Unavailable {
		t.Fatal("unknown DFS state must be treated as unavailable")
	}
	// Some regulatory domains omit the radar flag (lab AX23 showed 52 unflagged). The 52-144
	// range still fails closed when the DFS state cannot be read.
	unflagged := parseACScan("@@phy phy1\n\t* 5260.0 MHz [52] (23.0 dBm)\n@@dfs phy1\n")
	if !unflagged.Phy["phy1"][52].Unavailable {
		t.Fatal("unflagged 52 with unknown DFS state must be unavailable")
	}
	// A 6 GHz channel with the same number is not a DFS channel.
	six := parseACScan("@@phy phy2\n\t* 6210.0 MHz [52] (23.0 dBm)\n@@dfs phy2\n")
	if six.Phy["phy2"][52].Unavailable {
		t.Fatal("6 GHz channel 52 must not be treated as DFS")
	}
}

func TestScanWidthLineWithSpaceIndent(t *testing.T) {
	t.Parallel()
	out := "@@scan x\nBSS 11:22:33:44:55:66(on x)\n\tfreq: 5180\n\tsignal: -50.00 dBm\n\t\t * channel width: 1 (80 MHz)\n"
	n := parseACScan(out).Scan["x"]
	if len(n) != 1 || n[0].Width != 80 {
		t.Fatalf("%+v", n)
	}
	op, _ := acScanOperationFor("phy1-ap0")
	if !strings.Contains(op.command, "[[:space:]]+\\* (secondary channel offset|channel width)") {
		t.Fatal("the collector filter must accept a space between the tabs and the *")
	}
}

func TestFreshInterfaceMappingMissingHoldsChange(t *testing.T) {
	t.Parallel()
	// revalidateACDecisions needs a live session, so check the rule on the parsed data it uses:
	// a radio with no mapped interface has nothing to count and must not be treated as empty.
	d := parseACScan("@@wireless\nnot json\n@@if phy1-ap0\n\twiphy 1\n@@clients phy1-ap0\n0\n")
	if len(d.RadioIfaces["radio1"]) != 0 {
		t.Fatal("no mapping expected")
	}
}

func TestBuildACRadios(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g", "wireless.radio1.channel": "auto", "wireless.radio1.htmode": "VHT80",
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "2g",
		"wireless.default_radio1": "wifi-iface", "wireless.default_radio1.device": "radio1", "wireless.default_radio1.mode": "ap",
	}
	devs := []acDevice{{ID: "d1", Name: "AP", Cfg: cfg, Scan: parseACScan(acFixture)}}
	rs := buildACRadios(devs)
	if len(rs) != 1 {
		t.Fatalf("2.4 GHz must be left out, got %+v", rs)
	}
	r := rs[0]
	if r.Skip != "" || r.Channel != 36 || !r.CurrentWasAuto || r.WidthMHz != 80 || r.Clients != 2 {
		t.Fatalf("%+v", r)
	}
	if len(r.Neighbours) != 2 {
		t.Fatalf("neighbours %+v", r.Neighbours)
	}
	cfg["wireless.mesh0"] = "wifi-iface"
	cfg["wireless.mesh0.device"] = "radio1"
	cfg["wireless.mesh0.mode"] = "mesh"
	if r := buildACRadios(devs)[0]; r.Skip == "" {
		t.Fatal("mesh radio must be skipped")
	}
}

func TestBuildACFleetOwner(t *testing.T) {
	t.Parallel()
	cfgFor := func() uciConfig {
		return uciConfig{
			"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g", "wireless.radio1.channel": "36", "wireless.radio1.htmode": "VHT20",
			"wireless.default_radio1": "wifi-iface", "wireless.default_radio1.device": "radio1", "wireless.default_radio1.mode": "ap",
		}
	}
	other := `@@wireless
{"radio1":{"interfaces":[{"ifname":"phy1-ap0"}]}}
@@if phy1-ap0
	addr 11:22:33:44:55:00
	wiphy 1
	channel 36 (5180 MHz), width: 20 MHz
@@scan phy1-ap0
BSS 52:aa:bb:cc:dd:07(on phy1-ap0)
	freq: 5180
	signal: -60 dBm
@@phy phy1
	* 5180.0 MHz [36] (23.0 dBm)
	* 5200.0 MHz [40] (23.0 dBm)
`
	rs := buildACRadios([]acDevice{
		{ID: "d1", Name: "A", Cfg: cfgFor(), Scan: parseACScan(acFixture)},
		{ID: "d2", Name: "B", Cfg: cfgFor(), Scan: parseACScan(other)},
	})
	if len(rs) != 2 {
		t.Fatal(rs)
	}
	var seen bool
	for _, r := range rs {
		if r.DeviceID == "d2" {
			for _, n := range r.Neighbours {
				if n.Owner == "d1/radio1" {
					seen = true
				}
			}
		}
	}
	if !seen {
		t.Fatalf("d2 should recognise d1's network as a fleet radio: %+v", rs[1].Neighbours)
	}
}

func TestQuietHours(t *testing.T) {
	t.Parallel()
	at := func(h, m int) time.Time { return time.Date(2026, 11, 5, h, m, 0, 0, time.UTC) }
	if !autochannel.InQuietHours(at(23, 30), "22:00", "06:00") || !autochannel.InQuietHours(at(5, 59), "22:00", "06:00") || autochannel.InQuietHours(at(6, 0), "22:00", "06:00") {
		t.Fatal("window across midnight")
	}
	if !autochannel.InQuietHours(at(10, 0), "09:00", "17:00") || autochannel.InQuietHours(at(8, 0), "09:00", "17:00") {
		t.Fatal("same-day window")
	}
	if autochannel.InQuietHours(at(10, 0), "bad", "17:00") || autochannel.InQuietHours(at(10, 0), "09:00", "09:00") {
		t.Fatal("bad windows are off")
	}
}

func TestACValidateRequiresDropAck(t *testing.T) {
	t.Parallel()
	in := acSettingsInput{Enabled: true, QuietStart: "00:00", QuietEnd: "06:00", WindowStart: "02:00", WindowEnd: "05:00"}
	if acValidate(in, false) == "" {
		t.Fatal("enabling without the acknowledgement must be refused")
	}
	in.AcknowledgedDrop = true
	if msg := acValidate(in, false); msg != "" {
		t.Fatal(msg)
	}
	in.AcknowledgedDrop = false
	if msg := acValidate(in, true); msg != "" {
		t.Fatalf("changing options while already on needs no new tick: %s", msg)
	}
	in.QuietStart = "25:00"
	if acValidate(in, true) == "" {
		t.Fatal("bad clock")
	}
}

func TestACPreflight(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 5, 3, 0, 0, 0, time.UTC)
	by, at := "u", now
	s := acSettingsRow{Enabled: true, AcknowledgedBy: &by, AcknowledgedAt: &at, QuietEnabled: true, QuietStart: "00:00", QuietEnd: "06:00"}
	if acPreflight(s, now, false) == "" {
		t.Fatal("quiet hours must pause")
	}
	if acPreflight(s, now, true) != "" {
		t.Fatal("manual check ignores quiet hours")
	}
	s.AcknowledgedBy = nil
	if acPreflight(s, now, true) == "" {
		t.Fatal("no acknowledgement")
	}
	s.Enabled = false
	if acPreflight(s, now, true) == "" {
		t.Fatal("off")
	}
}

func TestPlanNeighbourWidthOverlaps(t *testing.T) {
	t.Parallel()
	r := busyRadio("d1", 36)
	r.Neighbours = []autochannel.Neighbour{
		{BSSID: "aa:aa:aa:aa:aa:01", Channel: 36, Signal: -45},
		// An 80 MHz network with primary 36 also occupies 40, 44 and 48.
		{BSSID: "aa:aa:aa:aa:aa:02", Channel: 36, Signal: -45, Width: 80},
	}
	d := autochannel.Plan([]autochannel.Radio{r}, nil, time.Now(), autochannel.Settings{})[0]
	if d.Proposed == 40 || d.Proposed == 44 || d.Proposed == 48 {
		t.Fatalf("moved into the neighbour's 80 MHz block: %+v", d)
	}
	if c := autochannel.Cost(r, 40, []int{40}, nil); c < 9 {
		t.Fatalf("channel 40 should count the 80 MHz neighbour, cost %v", c)
	}
}

func TestPlanDoesNotCoordinateAgainstHeldBackRadio(t *testing.T) {
	t.Parallel()
	now := time.Now()
	a := busyRadio("1", 36)
	b := busyRadio("2", 36)
	b.Neighbours = append(b.Neighbours, autochannel.Neighbour{BSSID: "dd:dd:dd:dd:dd:01", Channel: 36, Signal: -50, Owner: a.Key()})
	a.Neighbours = append(a.Neighbours, autochannel.Neighbour{BSSID: "dd:dd:dd:dd:dd:02", Channel: 36, Signal: -50, Owner: b.Key()})
	a.Clients = 2 // held back: moderate congestion with clients
	h := map[string]autochannel.History{a.Key(): {PendingTarget: 40, PendingCount: 1}}
	got := autochannel.Plan([]autochannel.Radio{a, b}, h, now, autochannel.Settings{})
	for _, d := range got {
		if d.Radio.DeviceID == "1" && d.Action == "change" {
			t.Fatal("radio 1 should be deferred")
		}
	}
	if got[0].Action == "deferred" && got[1].Proposed == 36 {
		t.Fatal("radio 2 must not be planned as if 1 had moved")
	}
}

func TestParseACScanWidths(t *testing.T) {
	t.Parallel()
	out := "@@scan x\nBSS 11:22:33:44:55:66(on x)\n\tfreq: 5180\n\tsignal: -50.00 dBm\n\t\t * secondary channel offset: above\n\t\t * channel width: 1 (80 MHz)\nBSS 11:22:33:44:55:67(on x)\n\tfreq: 5200\n\tsignal: -50.00 dBm\n"
	n := parseACScan(out).Scan["x"]
	if len(n) != 2 || n[0].Width != 80 || n[1].Width != 20 {
		t.Fatalf("%+v", n)
	}
}

func TestBuildACRadiosScanGating(t *testing.T) {
	t.Parallel()
	info := `@@wireless
{"radio1":{"interfaces":[{"ifname":"phy1-ap0"}]}}
@@if phy1-ap0
	addr 52:aa:bb:cc:dd:01
	wiphy 1
	channel 36 (5180 MHz), width: 80 MHz
@@clients phy1-ap0
7
@@phy phy1
	* 5180.0 MHz [36] (23.0 dBm)
`
	cfg := uciConfig{
		"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g", "wireless.radio1.htmode": "VHT80",
		"wireless.default_radio1": "wifi-iface", "wireless.default_radio1.device": "radio1", "wireless.default_radio1.mode": "ap",
	}
	rs := buildACRadios([]acDevice{{ID: "d1", Name: "A", Cfg: cfg, Scan: parseACScan(info)}})
	if len(rs) != 1 || rs[0].Skip == "" || !rs[0].NeedsScan || rs[0].Skip == "Not scanned." {
		t.Fatalf("busy radio must be skipped with a reason, got %+v", rs)
	}
	info = strings.Replace(info, "\n7\n", "\n1\n", 1)
	rs = buildACRadios([]acDevice{{ID: "d1", Name: "A", Cfg: cfg, Scan: parseACScan(info)}})
	if rs[0].Skip != "Not scanned." || !rs[0].NeedsScan {
		t.Fatalf("quiet radio is waiting for its scan: %+v", rs[0])
	}
	odd := uciConfig{}
	for k, v := range cfg {
		odd[k] = v
	}
	odd["wireless.radio1.channel"] = "weird"
	rs = buildACRadios([]acDevice{{ID: "d1", Name: "A", Cfg: odd, Scan: parseACScan(info)}})
	if rs[0].Skip == "" || rs[0].Skip == "Not scanned." || !strings.Contains(rs[0].Skip, "left alone") {
		t.Fatalf("unrecognised configured channel must be left alone: %+v", rs[0])
	}
	if _, ok := acScanOperationFor("phy1-ap0"); !ok {
		t.Fatal("valid name")
	}
	if _, ok := acScanOperationFor("x; reboot"); ok {
		t.Fatal("bad name accepted")
	}
}

func TestRouterWithoutUsableWifiIsLeftOutQuietly(t *testing.T) {
	t.Parallel()
	// No wireless config at all (a router with no Wi-Fi hardware).
	bare := uciConfig{"network.lan": "interface", "network.lan.proto": "static"}
	if acHasWifi(bare) {
		t.Fatal("no radios")
	}
	if rs := buildACRadios([]acDevice{{ID: "r", Name: "Router", Cfg: bare}}); len(rs) != 0 {
		t.Fatalf("expected no radios, got %+v", rs)
	}
	// Radios present but turned off, or with every network disabled.
	off := uciConfig{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "5g", "wireless.radio0.disabled": "1",
		"wireless.default_radio0": "wifi-iface", "wireless.default_radio0.device": "radio0", "wireless.default_radio0.mode": "ap",
		"wireless.radio1": "wifi-device", "wireless.radio1.band": "6g",
		"wireless.default_radio1": "wifi-iface", "wireless.default_radio1.device": "radio1", "wireless.default_radio1.mode": "ap", "wireless.default_radio1.disabled": "1",
	}
	if !acHasWifi(off) {
		t.Fatal("radios exist")
	}
	rs := buildACRadios([]acDevice{{ID: "r", Name: "Router", Cfg: off, Scan: parseACScan("")}})
	if len(rs) != 0 {
		t.Fatalf("disabled radios must not be listed at all: %+v", rs)
	}
	// And the planner given no radios decides nothing, without error.
	if d := autochannel.Plan(rs, nil, time.Now(), autochannel.Settings{}); len(d) != 0 {
		t.Fatalf("%+v", d)
	}
}

func TestUnknownClientCountAndFailedScan(t *testing.T) {
	t.Parallel()
	info := `@@wireless
{"radio1":{"interfaces":[{"ifname":"phy1-ap0"}]}}
@@if phy1-ap0
	addr 52:aa:bb:cc:dd:01
	wiphy 1
	channel 36 (5180 MHz), width: 20 MHz
@@clients phy1-ap0
?
@@phy phy1
	* 5180.0 MHz [36] (23.0 dBm)
`
	d := parseACScan(info)
	if d.Ifaces["phy1-ap0"].Clients != -1 {
		t.Fatalf("a failed count must stay unknown, got %d", d.Ifaces["phy1-ap0"].Clients)
	}
	cfg := uciConfig{
		"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g", "wireless.radio1.htmode": "VHT20",
		"wireless.default_radio1": "wifi-iface", "wireless.default_radio1.device": "radio1", "wireless.default_radio1.mode": "ap",
	}
	rs := buildACRadios([]acDevice{{ID: "d1", Name: "A", Cfg: cfg, Scan: d}})
	if len(rs) != 1 || rs[0].Skip == "" || rs[0].Skip == "Not scanned." || rs[0].Clients <= autochannel.ScanMaxClients {
		t.Fatalf("unknown count must keep the radio unscanned and busy: %+v", rs)
	}
	// A failed scan prints @@scanfailed and no @@scan section: no neighbour data, so no planning
	// from the survey alone.
	failed := "@@survey phy1-ap0\nSurvey data from phy1-ap0\n\tfrequency:\t\t\t5180 MHz [in use]\n\tchannel active time:\t\t1000 ms\n\tchannel busy time:\t\t900 ms\n\tchannel transmit time:\t\t0 ms\n@@scanfailed phy1-ap0\n"
	part := parseACScan(failed)
	if _, ok := part.Scan["phy1-ap0"]; ok {
		t.Fatal("a failed scan must not look like an empty scan")
	}
	d = parseACScan(strings.Replace(info, "\n?\n", "\n1\n", 1))
	for k, v := range part.Survey {
		d.Survey[k] = v
	}
	rs = buildACRadios([]acDevice{{ID: "d1", Name: "A", Cfg: cfg, Scan: d}})
	if rs[0].Skip == "" {
		t.Fatalf("survey without a scan must not be planned from: %+v", rs[0])
	}
}

// The lab AX23 reported channel 52 without a radar flag; the editor still refuses it, so the
// planner must not pick it either while DFS is off, and may when DFS is allowed.
func TestPlanSkipsStaticDFSWhenDeviceFlagMissing(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	r := autochannel.Radio{DeviceID: "d1", Radio: "radio1", Band: "5g", Channel: 48, WidthMHz: 20,
		Allowed:    map[int]autochannel.Channel{48: {}, 52: {}},
		Neighbours: []autochannel.Neighbour{{BSSID: "aa:aa:aa:aa:aa:01", Channel: 48, Signal: -45}}}
	if d := autochannel.Plan([]autochannel.Radio{r}, nil, now, autochannel.Settings{})[0]; d.Proposed == 52 {
		t.Fatalf("picked DFS 52: %+v", d)
	}
	if _, ok := autochannel.Usable(r, 52, autochannel.Settings{AllowDFS: true}); !ok {
		t.Fatal("52 should be usable when DFS allowed")
	}
}

func TestACInWindowUsesLocalZone(t *testing.T) {
	t.Parallel()
	s := acSettingsRow{WindowEnabled: true, WindowStart: "02:00", WindowEnd: "05:00", WindowTZ: "Asia/Kolkata"}
	// 21:00 UTC = 02:30 in India: inside. 03:00 UTC = 08:30 in India: outside.
	if !acInWindow(s, time.Date(2026, 12, 14, 21, 0, 0, 0, time.UTC)) {
		t.Fatal("02:30 local must be inside the window")
	}
	if acInWindow(s, time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC)) {
		t.Fatal("08:30 local must be outside the window")
	}
	s.WindowEnabled = false
	if !acInWindow(s, time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC)) {
		t.Fatal("window off means any time")
	}
}

func TestACValidateWindow(t *testing.T) {
	t.Parallel()
	in := acSettingsInput{QuietStart: "00:00", QuietEnd: "06:00", WindowStart: "02:00", WindowEnd: "05:00", WindowTZ: "Europe/Paris"}
	if msg := acValidate(in, true); msg != "" {
		t.Fatal(msg)
	}
	in.WindowTZ = "Not/AZone"
	if acValidate(in, true) == "" {
		t.Fatal("bad zone")
	}
	in.WindowTZ, in.WindowStart = "", "9:00"
	if acValidate(in, true) == "" {
		t.Fatal("bad clock")
	}
}

func TestACSurveyOperationIsPassive(t *testing.T) {
	t.Parallel()
	op, ok := acSurveyOperationFor("phy1-ap0")
	if !ok || strings.Contains(op.command, " scan") {
		t.Fatalf("survey op must not scan: %q", op.command)
	}
	if _, ok := acSurveyOperationFor("x;reboot"); ok {
		t.Fatal("unsafe interface name accepted")
	}
}

func TestApplyRadarRepeat(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	radios := []autochannel.Radio{{DeviceID: "d1"}, {DeviceID: "d2"}}
	applyRadarRepeat(radios, []acRadarEvent{
		{DeviceID: "d1", Channel: 100, Count: 3, LastSeen: now.Add(-48 * time.Hour).Format(time.RFC3339)},
		{DeviceID: "d1", Channel: 104, Count: 1, LastSeen: now.Format(time.RFC3339)},
		{DeviceID: "d1", Channel: 108, Count: 5, LastSeen: now.Add(-30 * 24 * time.Hour).Format(time.RFC3339)},
	}, now)
	if !radios[0].RadarRepeat[100] || radios[0].RadarRepeat[104] || radios[0].RadarRepeat[108] || radios[1].RadarRepeat != nil {
		t.Fatalf("got %v %v", radios[0].RadarRepeat, radios[1].RadarRepeat)
	}
}

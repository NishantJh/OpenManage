package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A realistic `ubus call usteer get_clients` answer from AP "ap1": one client heard by its own
// two radios and by two nodes learned from another AP (named "<address>#<node name>"), one
// client only probing, one with usteer's 255 "no signal" marker.
const sampleUsteer = `##usteer
{
	"AA:BB:CC:11:22:33": {
		"hostapd.phy0-ap0": {
			"connected": false,
			"signal": -71
		},
		"hostapd.phy1-ap0": {
			"connected": true,
			"signal": -52
		},
		"192.168.1.3#hostapd.phy1-ap0": {
			"connected": false,
			"signal": -66
		}
	},
	"de:ad:be:ef:00:01": {
		"hostapd.phy1-ap0": {
			"connected": false,
			"signal": 4294967236
		}
	},
	"de:ad:be:ef:00:02": {
		"hostapd.phy1-ap0": {
			"connected": false,
			"signal": 255
		}
	}
}
`

func TestParseUsteerClients(t *testing.T) {
	t.Parallel()
	obs, present, _ := parseUsteerClients("##leases\na b\n" + sampleUsteer + "##neigh\n")
	if !present || len(obs) != 2 {
		t.Fatalf("present=%v obs=%+v", present, obs)
	}
	by := map[string]usteerObs{}
	for _, o := range obs {
		by[o.MAC] = o
	}
	if a := by["aa:bb:cc:11:22:33"]; a.Signal != -52 || !a.Connected {
		t.Fatalf("own nodes only, strongest wins, connected if any node is: %+v", a)
	}
	if b := by["de:ad:be:ef:00:01"]; b.Signal != -60 || b.Connected {
		t.Fatalf("wrapped u32 -60 should decode: %+v", b)
	}
	if _, ok := by["de:ad:be:ef:00:02"]; ok {
		t.Fatal("usteer's 255 no-signal marker is not a reading")
	}
}

func TestParseUsteerAbsentOrEmpty(t *testing.T) {
	t.Parallel()
	if _, present, _ := parseUsteerClients("##leases\n##usteer\n##neigh\n"); present {
		t.Fatal("empty output means usteer is not running")
	}
	if _, present, _ := parseUsteerClients("##usteer\nnot json\n"); present {
		t.Fatal("garbage is not usteer")
	}
	if obs, present, _ := parseUsteerClients("##usteer\n{}\n"); !present || len(obs) != 0 {
		t.Fatalf("an empty object is usteer with nothing heard: %v %v", obs, present)
	}
	if _, present, _ := parseUsteerClients("##usteer\nnull\n"); present {
		t.Fatal("null is not a client table")
	}
}

func TestParseUsteerHostileInput(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("##usteer\n{")
	for i := 0; i < usteerMaxClients+50; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `"02:00:00:00:%02x:%02x":{"hostapd.a":{"connected":true,"signal":-500}}`, i/256, i%256)
	}
	b.WriteString(`,"not-a-mac":{"hostapd.a":{"signal":-40}}`)
	b.WriteString(`,"06:00:00:00:00:01":"string"`)
	b.WriteString(`,"06:00:00:00:00:02":{"hostapd.a":"x","hostapd.b":{"signal":"-40"},"bad name":{"signal":-30}}`)
	b.WriteString(`,"06:00:00:00:00:03":{"hostapd.a":{"signal":1e300}}`)
	b.WriteString("}\n")
	obs, present, _ := parseUsteerClients(b.String())
	if !present || len(obs) != usteerMaxClients {
		t.Fatalf("clients must be capped at %d, got %d", usteerMaxClients, len(obs))
	}
	for _, o := range obs {
		if o.Signal != signalFloorDBM {
			t.Fatalf("-500 must clamp to %d: %+v", signalFloorDBM, o)
		}
	}
	// Node counts are capped per client: only the first 16 names (sorted) are considered.
	var nodes strings.Builder
	nodes.WriteString(`##usteer` + "\n" + `{"02:00:00:00:00:01":{`)
	for i := 0; i < 40; i++ {
		if i > 0 {
			nodes.WriteString(",")
		}
		sig := -90
		if i >= usteerMaxNodes {
			sig = -10 // beyond the cap; must not be seen
		}
		fmt.Fprintf(&nodes, `"hostapd.n%02d":{"signal":%d}`, i, sig)
	}
	nodes.WriteString("}}\n")
	got, _, _ := parseUsteerClients(nodes.String())
	if len(got) != 1 || got[0].Signal != -90 {
		t.Fatalf("nodes beyond %d must be ignored: %+v", usteerMaxNodes, got)
	}
}

// The command text is fixed: no interpolation, and usteer is read with a byte cap.
func TestWifiClientsOperationUsteerIsCappedAndFixed(t *testing.T) {
	t.Parallel()
	want := `echo "##usteer"; ubus call usteer get_clients 2>/dev/null | head -c ` + strconv.Itoa(usteerOutputCap) + `;`
	if !strings.Contains(wifiClientsOperation.command, want) {
		t.Fatal("usteer side table must be a fixed, capped read")
	}
	if wifiClientsOperation.Class != operationRead {
		t.Fatal("must stay a read operation")
	}
}

func TestParseSideTablesIgnoresUsteerJSON(t *testing.T) {
	t.Parallel()
	tb := parseSideTables("##neigh\naa:bb:cc:00:00:02 192.168.1.5\n" + sampleUsteer)
	if len(tb.Neigh) != 1 || len(tb.LeaseNames) != 0 || len(tb.LeaseIPs) != 0 {
		t.Fatalf("usteer JSON must not leak into the other tables: %+v", tb)
	}
	// And the usteer section ends at the next header.
	if got := usteerSection("##usteer\n{}\n##neigh\naa:bb:cc:00:00:02 192.168.1.5\n"); strings.Contains(got, "192.168") {
		t.Fatalf("section leaked: %q", got)
	}
}

func intp(v int) *int { return &v }

func TestMergeSignalObsPrefersHostapd(t *testing.T) {
	t.Parallel()
	assoc := []polledClient{{MAC: "aa:bb:cc:00:00:01", Signal: intp(-55)}, {MAC: "aa:bb:cc:00:00:02"}, {MAC: "aa:bb:cc:00:00:03", Signal: intp(-127)}}
	heard := []usteerObs{{MAC: "aa:bb:cc:00:00:01", Signal: -40, Connected: true}, {MAC: "aa:bb:cc:00:00:02", Signal: -61, Connected: true}, {MAC: "aa:bb:cc:00:00:09", Signal: -80}}
	got := map[string]signalObs{}
	for _, o := range mergeSignalObs(assoc, heard) {
		got[o.MAC] = o
	}
	if len(got) != 4 {
		t.Fatalf("unexpected: %+v", got)
	}
	if o := got["aa:bb:cc:00:00:01"]; o.Source != "hostapd" || o.Signal != -55 || !o.Connected {
		t.Fatalf("hostapd wins for an associated client: %+v", o)
	}
	if o := got["aa:bb:cc:00:00:02"]; o.Source != "usteer" || o.Signal != -61 {
		t.Fatalf("associated client without a hostapd reading uses usteer's: %+v", o)
	}
	if o := got["aa:bb:cc:00:00:03"]; o.Signal != signalFloorDBM {
		t.Fatalf("clamped: %+v", o)
	}
	if o := got["aa:bb:cc:00:00:09"]; o.Source != "usteer" || o.Connected {
		t.Fatalf("heard-only client: %+v", o)
	}
}

func TestSmoothSignal(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	if got := smoothSignal(nil, time.Time{}, now, -60); got != -60 {
		t.Fatalf("first reading starts the average: %v", got)
	}
	prev := -60.0
	if got := smoothSignal(&prev, now.Add(-time.Minute), now, -80); got != 0.3*-80+0.7*-60 {
		t.Fatalf("EMA alpha 0.3: %v", got)
	}
	if got := smoothSignal(&prev, now.Add(-signalResetAfter), now, -80); got == -80 {
		t.Fatal("a gap of exactly 10 minutes is still within the window")
	}
	if got := smoothSignal(&prev, now.Add(-signalResetAfter-time.Second), now, -80); got != -80 {
		t.Fatalf("a gap over 10 minutes resets: %v", got)
	}
}

// poll feeds one round of readings through the estimator, like updatePlacements does.
type roundReading struct {
	dev    string
	dbm    float64
	source string
}

func runRounds(t *testing.T, assoc string, rounds [][]roundReading) []placement {
	t.Helper()
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	var prev placement
	var out []placement
	for _, round := range rounds {
		var rs []apReading
		for _, r := range round {
			rs = append(rs, apReading{DeviceID: r.dev, Smoothed: r.dbm, Source: r.source, ObservedAt: now})
		}
		prev = estimatePlacement(prev, assoc, true, rs, now, 5*time.Minute)
		out = append(out, prev)
		now = now.Add(5 * time.Minute)
	}
	return out
}

func two(a, b float64) []roundReading {
	return []roundReading{{"A", a, "hostapd"}, {"B", b, "usteer"}}
}

func TestEstimatePlacementHysteresis(t *testing.T) {
	t.Parallel()
	t.Run("sustained 8 dB lead flips after two polls", func(t *testing.T) {
		got := runRounds(t, "A", [][]roundReading{two(-50, -70), two(-60, -52), two(-60, -52), two(-60, -52)})
		want := []string{"A", "A", "B", "B"}
		for i, w := range want {
			if got[i].Device != w {
				t.Fatalf("round %d: want %s got %+v", i, w, got[i])
			}
		}
		if got[1].CandidateCount != 1 || got[1].Candidate != "B" {
			t.Fatalf("holding state: %+v", got[1])
		}
		if got[2].CandidateCount != 0 || got[2].Candidate != "" {
			t.Fatalf("hold cleared after the flip: %+v", got[2])
		}
	})
	t.Run("flapping does not flip", func(t *testing.T) {
		var rounds [][]roundReading
		rounds = append(rounds, two(-50, -70))
		for i := 0; i < 10; i++ {
			if i%2 == 0 {
				rounds = append(rounds, two(-62, -52)) // B leads by 10
			} else {
				rounds = append(rounds, two(-50, -52)) // A leads
			}
		}
		for i, p := range runRounds(t, "A", rounds) {
			if p.Device != "A" {
				t.Fatalf("round %d flipped: %+v", i, p)
			}
		}
	})
	t.Run("lead below 6 dB never flips", func(t *testing.T) {
		var rounds [][]roundReading
		rounds = append(rounds, two(-50, -70))
		for i := 0; i < 6; i++ {
			rounds = append(rounds, two(-57, -52)) // B by 5
		}
		for i, p := range runRounds(t, "A", rounds) {
			if p.Device != "A" {
				t.Fatalf("round %d flipped: %+v", i, p)
			}
		}
	})
	t.Run("a different challenger restarts the count", func(t *testing.T) {
		r := func(a, b, c float64) []roundReading {
			return []roundReading{{"A", a, "hostapd"}, {"B", b, "usteer"}, {"C", c, "usteer"}}
		}
		got := runRounds(t, "A", [][]roundReading{r(-50, -80, -80), r(-70, -60, -80), r(-70, -80, -60), r(-70, -80, -60)})
		if got[1].Device != "A" || got[2].Device != "A" || got[2].Candidate != "C" || got[2].CandidateCount != 1 {
			t.Fatalf("B then C must not add up: %+v", got)
		}
		if got[3].Device != "C" {
			t.Fatalf("C held two rounds: %+v", got[3])
		}
	})
	t.Run("estimate whose AP went quiet moves at once", func(t *testing.T) {
		got := runRounds(t, "A", [][]roundReading{two(-50, -70), {{"B", -70, "usteer"}, {"C", -75, "usteer"}}})
		if got[1].Device != "B" {
			t.Fatalf("%+v", got[1])
		}
	})
}

func TestEstimatePlacementConfidence(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		a, b     float64
		wantConf string
	}{
		{"high at 10 dB", -50, -60, "high"},
		{"medium at 9.9 dB", -50, -59.9, "medium"},
		{"medium at 5 dB", -50, -55, "medium"},
		{"low below 5 dB", -50, -54.9, "low"},
		{"low when the estimate is not the strongest", -60, -50, "low"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := runRounds(t, "A", [][]roundReading{two(c.a, c.b)})[0]
			// The first round has no previous estimate, so it follows the strongest AP.
			if c.a < c.b {
				if p.Device != "B" {
					t.Fatalf("first estimate follows the strongest: %+v", p)
				}
				return
			}
			if p.Confidence != c.wantConf {
				t.Fatalf("want %s got %+v", c.wantConf, p)
			}
		})
	}
	// Held at A while B leads by 8: low, because the estimate trails the strongest AP.
	got := runRounds(t, "A", [][]roundReading{two(-50, -70), two(-60, -52)})
	if got[1].Device != "A" || got[1].Confidence != "low" {
		t.Fatalf("%+v", got[1])
	}
	// One AP only: low.
	one := runRounds(t, "A", [][]roundReading{{{"A", -50, "hostapd"}, {"B", -60, "usteer"}}, {{"B", -60, "usteer"}}})
	if one[1].Confidence != "low" {
		t.Fatalf("a single reading is low: %+v", one[1])
	}
}

func TestEstimatePlacementFallbacks(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	hostapdOnly := []apReading{{DeviceID: "A", Smoothed: -50, Source: "hostapd", ObservedAt: now}}
	p := estimatePlacement(placement{}, "A", true, hostapdOnly, now, 5*time.Minute)
	if p.Device != "A" || p.Confidence != confidenceAssociated {
		t.Fatalf("no usteer data: room of the associated AP: %+v", p)
	}
	// Stale usteer readings are ignored.
	stale := append(hostapdOnly, apReading{DeviceID: "B", Smoothed: -40, Source: "usteer", ObservedAt: now.Add(-10 * time.Minute)})
	if p := estimatePlacement(placement{}, "A", true, stale, now, 5*time.Minute); p.Device != "A" || p.Confidence != confidenceAssociated {
		t.Fatalf("stale readings must not count: %+v", p)
	}
	// A disconnected client stays at the AP it was last on.
	fresh := append(hostapdOnly, apReading{DeviceID: "B", Smoothed: -40, Source: "usteer", ObservedAt: now})
	if p := estimatePlacement(placement{Device: "B"}, "A", false, fresh, now, 5*time.Minute); p.Device != "A" || p.Confidence != confidenceAssociated {
		t.Fatalf("not connected: %+v", p)
	}
	if got := placementWindow(60 * time.Second); got != 5*time.Minute {
		t.Fatalf("window floor: %v", got)
	}
	if got := placementWindow(600 * time.Second); got != 30*time.Minute {
		t.Fatalf("3 polls: %v", got)
	}
}

func TestWifiSignalViewHasNoMAC(t *testing.T) {
	t.Parallel()
	raw, _ := json.Marshal(wifiClientView{Signals: []wifiSignalView{{DeviceName: "Hall AP", SmoothedDBM: -61.5, Connected: true}}})
	for _, key := range []string{`"estimated_device_id"`, `"placement_confidence"`, `"signals":[{"device_name":"Hall AP","smoothed_dbm":-61.5,"connected":true}]`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("missing %s in %s", key, raw)
		}
	}
}

// A table cut off by the device-side cap is reported as truncated (usteer is present), not as
// "usteer not installed", and nothing from it is used.
func TestParseUsteerClientsTruncated(t *testing.T) {
	t.Parallel()
	big := `{"aa:bb:cc:00:00:01":{"hostapd.phy0-ap0":{"connected":true,"signal":-60}},` +
		strings.Repeat(`"aa:bb:cc:00:00:02":{"hostapd.phy0-ap0":{"connected":false,"signal":-70}},`, usteerOutputCap/70)
	cut := big[:usteerOutputCap]
	obs, present, truncated := parseUsteerClients("##usteer\n" + cut + "\n##neigh\n")
	if !present || !truncated || len(obs) != 0 {
		t.Fatalf("present=%v truncated=%v obs=%d; want present, truncated, none used", present, truncated, len(obs))
	}
	if _, present, truncated := parseUsteerClients("##usteer\nnot json\n"); present || truncated {
		t.Fatal("short garbage must read as absent, not truncated")
	}
}

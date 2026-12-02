package main

import (
	"math"
	"strings"
	"testing"
	"time"
)

const apFixture = `@@if phy0-ap0
addr 02:11:22:33:44:50
type AP
wiphy 0
channel 6 (2437 MHz), width: 20 MHz
@@if phy0-ap1
addr 02:11:22:33:44:51
type AP
wiphy 0
channel 6 (2437 MHz), width: 20 MHz
@@if phy1-ap0
addr 00:11:22:33:55:50
type AP
wiphy 1
channel 36 (5180 MHz), width: 80 MHz
@@dump phy0-ap0
BSS 02:aa:bb:cc:dd:10(on phy0-ap0)
	freq: 2437
	signal: -61.00 dBm
	last seen: 4000 ms ago
BSS 02:aa:bb:cc:dd:11(on phy0-ap0)
	freq: 2437
	signal: -90.00 dBm
	last seen: 1000 ms ago
BSS 10:20:30:40:50:60(on phy0-ap0)
	freq: 2437
	signal: bad
@@dump phy1-ap0
BSS 00:aa:bb:cc:ee:10(on phy1-ap0)
	freq: 5180
	signal: -72.00 dBm
	last seen: 500 ms ago
@@if ap;rm
addr 02:00:00:00:00:01
`

func TestParseAPReadings(t *testing.T) {
	t.Parallel()
	p := parseAPReadings(apFixture)
	if len(p.Own) != 3 || p.Own[0].Band != "2g" || p.Own[2].Band != "5g" || p.Own[2].Addr != "00:11:22:33:55:50" {
		t.Fatalf("own %+v", p.Own)
	}
	if len(p.Neighbours) != 3 {
		t.Fatalf("neighbours %+v", p.Neighbours)
	}
	if n := p.Neighbours[0]; n.Band != "2g" || n.Signal != -61 || n.AgeSeconds != 4 || n.Iface != "phy0-ap0" {
		t.Fatalf("first %+v", n)
	}
	if p.Neighbours[2].Band != "5g" {
		t.Fatalf("third %+v", p.Neighbours[2])
	}
	recs := apReadingRecords(p)
	for _, r := range recs {
		for _, v := range r.Fields {
			if strings.Contains(v, "ssid") {
				t.Fatal("ssid stored")
			}
		}
	}
}

func TestAPReadingOperationFixed(t *testing.T) {
	t.Parallel()
	passive, active := apReadingOperation(false), apReadingOperation(true)
	if strings.Contains(passive.command, "scan >") || strings.Contains(passive.command, " scan trigger") {
		t.Fatal("passive read must not scan")
	}
	if !strings.Contains(passive.command, "scan dump") {
		t.Fatal("no dump")
	}
	if !strings.Contains(active.command, `station dump`) || !strings.Contains(active.command, "-c '^Station ')\" = 0") {
		t.Fatalf("active scan must be guarded by an empty station list: %s", active.command)
	}
	if passive.Class != operationRead || active.Class != operationRead {
		t.Fatal("class")
	}
}

func rec(dev, ent string, f map[string]string, at time.Time) apStoredRecord {
	return apStoredRecord{DeviceID: dev, Entity: ent, Fields: f, ReadAt: at}
}

func TestMatchAPLinks(t *testing.T) {
	t.Parallel()
	now := time.Now()
	recs := []apStoredRecord{
		rec("B", entityOwnBSSID, map[string]string{"bssid": "02:aa:bb:cc:dd:10", "band": "2g"}, now),
		rec("A", entityOwnBSSID, map[string]string{"bssid": "02:11:22:33:44:50", "band": "2g"}, now),
		// A hears B's second network (family matches B).
		rec("A", entityAPReading, map[string]string{"bssid": "02:aa:bb:cc:dd:11", "band": "2g", "signal_dbm": "-61", "age_s": "3"}, now),
		// A hears itself: dropped.
		rec("A", entityAPReading, map[string]string{"bssid": "06:11:22:33:44:51", "band": "2g", "signal_dbm": "-30"}, now),
		// Stranger: dropped.
		rec("A", entityAPReading, map[string]string{"bssid": "10:20:30:40:50:60", "band": "2g", "signal_dbm": "-50"}, now),
		// Wrong band for the owner map: dropped.
		rec("A", entityAPReading, map[string]string{"bssid": "02:aa:bb:cc:dd:11", "band": "5g", "signal_dbm": "-50"}, now),
		// Too old: dropped.
		rec("B", entityAPReading, map[string]string{"bssid": "02:11:22:33:44:51", "band": "2g", "signal_dbm": "-60"}, now.Add(-30*24*time.Hour)),
		// Bad value: dropped.
		rec("B", entityAPReading, map[string]string{"bssid": "02:11:22:33:44:51", "band": "2g", "signal_dbm": "12"}, now),
		// From a device not on the plan: dropped.
		rec("Z", entityAPReading, map[string]string{"bssid": "02:11:22:33:44:51", "band": "2g", "signal_dbm": "-60"}, now),
	}
	got := matchAPLinks(recs, map[string]bool{"A": true, "B": true}, now, apReadingMaxAge)
	if len(got) != 1 || got[0].From != "A" || got[0].To != "B" || got[0].DBM != -61 || got[0].Band != "2g" {
		t.Fatalf("links %+v", got)
	}
}

// Links between APs change the fit and the fit recovers the building's exponent.
func TestLinksFeedFit(t *testing.T) {
	t.Parallel()
	l := fitLayout()
	walls := reachRoomWalls(l)
	lt := lossTable{band: 5}
	truth := reachModel{P0: reachP0Five + 2, N: 2.9, K: 1.2}
	var aps []reachAPInput
	for i, x := range []float64{1.5, 4.5, 7.5, 10.5, 13.5, 16.5} {
		aps = append(aps, reachAPInput{ID: string(rune('A' + i)), X: x, Y: 1.5})
	}
	var links []apLink
	for i := range aps {
		for j := range aps {
			if i == j {
				continue
			}
			d := math.Hypot(aps[i].X-aps[j].X, aps[i].Y-aps[j].Y)
			w := pathLossT(aps[i].X, aps[i].Y, aps[j].X, aps[j].Y, walls, lt)
			links = append(links, apLink{From: aps[i].ID, To: aps[j].ID, Band: "5g", DBM: truth.P0 - 10*truth.N*math.Log10(d) - truth.K*w})
		}
	}
	base := reachModel{P0: reachP0Five, N: reachPathLossN, K: 1}
	_, none := fitReachLinks(l, walls, aps, lt, base, nil, nil)
	m, info := fitReachLinks(l, walls, aps, lt, base, nil, links)
	if none.Level != fitTypical {
		t.Fatalf("without links %s", none.Level)
	}
	if info.Points != 15 || info.Level != fitFull {
		t.Fatalf("points %d level %s", info.Points, info.Level)
	}
	if math.Abs(m.N-truth.N)/truth.N > 0.1 || math.Abs(m.K-truth.K)/truth.K > 0.1 {
		t.Fatalf("n=%.2f k=%.2f", m.N, m.K)
	}
}

func TestMatchAPLinksAmbiguousAndStale(t *testing.T) {
	t.Parallel()
	now := time.Now()
	recs := []apStoredRecord{
		rec("B", entityOwnBSSID, map[string]string{"bssid": "02:aa:bb:cc:dd:10", "band": "2g"}, now),
		rec("C", entityOwnBSSID, map[string]string{"bssid": "02:aa:bb:cc:dd:20", "band": "2g"}, now), // same family as B
		rec("A", entityAPReading, map[string]string{"bssid": "02:aa:bb:cc:dd:11", "band": "2g", "signal_dbm": "-61", "age_s": "3"}, now),
	}
	if got := matchAPLinks(recs, map[string]bool{"A": true, "B": true, "C": true}, now, apReadingMaxAge); len(got) != 0 {
		t.Fatalf("ambiguous family matched: %+v", got)
	}
	recs = recs[:1]
	recs = append(recs, rec("A", entityAPReading, map[string]string{"bssid": "02:aa:bb:cc:dd:11", "band": "2g", "signal_dbm": "-61", "age_s": "900"}, now))
	if got := matchAPLinks(recs, map[string]bool{"A": true, "B": true}, now, apReadingMaxAge); len(got) != 0 {
		t.Fatalf("stale cached reading matched: %+v", got)
	}
}

func TestAPScanChecksEveryInterfaceAndReportsFailure(t *testing.T) {
	t.Parallel()
	c := apReadingOperation(true).command
	if !strings.Contains(c, `= "$w" ] || continue`) || !strings.Contains(c, "@@failed") {
		t.Fatalf("scan guard: %s", c)
	}
	if p := parseAPReadings("@@failed phy0-ap0\n"); len(p.Failed) != 1 {
		t.Fatal("failed marker not parsed")
	}
}

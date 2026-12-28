package main

import (
	"strings"
	"testing"
	"time"
)

// An access point's beaconing radio refuses a scan without ap-force (mac80211 ieee80211_scan).
func TestAPReadingScanForcesAPScan(t *testing.T) {
	if !strings.Contains(apReadingOperation(true).command, `scan ap-force`) {
		t.Fatal("scan on an AP radio needs ap-force")
	}
	if strings.Contains(apReadingOperation(false).command, "ap-force") {
		t.Fatal("the passive read must not scan")
	}
}

func heardTimes(p heardPair, start time.Time, n int, step time.Duration, r listenResult) (heardPair, time.Time) {
	now := start
	for range n {
		p = updateHeard(p, r, now)
		now = now.Add(step)
	}
	return p, now
}

func TestJudgeHeard(t *testing.T) {
	start := time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)
	good := listenResult{Heard: true, DBM: -55, Channel: 36}
	gone := listenResult{}
	learned, now := heardTimes(heardPair{Listener: "b"}, start, 3, 12*time.Hour, good)

	missed := func(p heardPair, n int, r listenResult) (heardPair, time.Time) {
		return heardTimes(p, now, n, time.Hour, r)
	}
	check := func(name, want string, at time.Time, pairs ...heardPair) {
		t.Helper()
		if got := judgeHeard(pairs, at).State; got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}

	check("no neighbour at all", heardNone, now)
	never, at := heardTimes(heardPair{Listener: "b"}, start, 5, 12*time.Hour, gone)
	check("never in range is not a fault", heardNone, at, never)
	young, at := heardTimes(heardPair{Listener: "b"}, start, 3, time.Minute, good)
	check("three reads in three minutes are not a normal picture", heardLearning, at, young)
	check("normal", heardOK, now, learned)

	one, at := missed(learned, 1, gone)
	check("one miss is not a fault", heardOK, at, one)
	two, at := missed(learned, 2, gone)
	check("two misses", heardMissing, at, two)
	back, at := heardTimes(two, at, 1, time.Hour, good)
	check("heard again", heardOK, at, back)
	check("old check says nothing", heardUnknown, now.Add(5*24*time.Hour), two)

	other, at := heardTimes(heardPair{Listener: "c"}, start, 4, 12*time.Hour, good)
	check("one neighbour still hears it", heardOK, at, two, other)

	weak, at := missed(learned, 2, listenResult{Heard: true, DBM: -74, Channel: 36})
	check("much weaker", heardWeaker, at, weak)
	bit, at := missed(learned, 2, listenResult{Heard: true, DBM: -62, Channel: 36})
	check("a little weaker", heardOK, at, bit)

	// A moved or removed access point: the old normal picture is forgotten after a week.
	forgot, at := heardTimes(learned, now, 9, 24*time.Hour, gone)
	check("forgotten", heardNone, at, forgot)
}

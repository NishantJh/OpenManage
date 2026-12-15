package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeNightOps struct {
	enabled          bool
	down, up         int
	failSetAt        int // 1-based SetQueue call that fails, 0 never
	failMeasure      bool
	pathErr          error
	calls            int
	lineMbps, upMbps float64
	bloatFor         func(downKbps int) int
	badReadBack      bool
	measures         int
}

func (f *fakeNightOps) SetQueue(_ context.Context, enabled bool, down, up int) error {
	f.calls++
	if f.failSetAt == f.calls {
		return errors.New("device refused")
	}
	f.enabled, f.down, f.up = enabled, down, up
	return nil
}

func (f *fakeNightOps) Measure(_ context.Context, unshaped bool) (speedTestResult, error) {
	f.measures++
	if f.pathErr != nil {
		return speedTestResult{}, f.pathErr
	}
	if f.failMeasure {
		return speedTestResult{}, errors.New("no host answered")
	}
	if unshaped {
		if f.enabled {
			return speedTestResult{}, errors.New("test ran with SQM on")
		}
		return speedTestResult{DownMbps: f.lineMbps, UpMbps: f.upMbps, IdleMs: 10, LoadedMs: 150}, nil
	}
	if !f.enabled {
		return speedTestResult{}, errors.New("candidate measured with SQM off")
	}
	bloat := f.bloatFor(f.down)
	return speedTestResult{DownMbps: float64(f.down) / 1000, IdleMs: 10, LoadedMs: 10 + bloat}, nil
}

func (f *fakeNightOps) ReadBack(context.Context) (bool, int, int, error) {
	if f.badReadBack {
		return true, 1, 1, nil
	}
	return f.enabled, f.down, f.up, nil
}

func newFake() *fakeNightOps {
	return &fakeNightOps{enabled: true, down: 50000, up: 10000, lineMbps: 200, upMbps: 40,
		bloatFor: func(d int) int {
			if d >= 190000 {
				return 60
			}
			return 5
		}}
}

func init() { sqmNightSettle, sqmNightIdleWait = 0, 0 }

func TestSQMNightKeepsBestAndMeasuresPaused(t *testing.T) {
	f := newFake()
	o := runSQMNight(context.Background(), f, 50000, 10000, true)
	if o.Status != sqmNightKept {
		t.Fatalf("status %s note %s", o.Status, o.Note)
	}
	// 95% of 200 Mbit/s lags (bloat 60 ms); 90% is the fastest good rate.
	if o.ChosenDown != 180000 || f.down != 180000 || !f.enabled {
		t.Fatalf("chosen %d device %d enabled %v", o.ChosenDown, f.down, f.enabled)
	}
	if o.BaseDownMbps != 200 || len(o.Candidates) != 3 {
		t.Fatalf("outcome %+v", o)
	}
}

func TestSQMNightManualRestoresAndSuggests(t *testing.T) {
	f := newFake()
	o := runSQMNight(context.Background(), f, 50000, 10000, false)
	if o.Status != sqmNightSuggested || o.ChosenDown != 180000 {
		t.Fatalf("outcome %+v", o)
	}
	if f.down != 50000 || f.up != 10000 || !f.enabled {
		t.Fatalf("old values not restored: %d/%d %v", f.down, f.up, f.enabled)
	}
}

func TestSQMNightRestoresOnFailures(t *testing.T) {
	cases := map[string]func(f *fakeNightOps){
		"measure":   func(f *fakeNightOps) { f.failMeasure = true },
		"candidate": func(f *fakeNightOps) { f.failSetAt = 3 },
		"readback":  func(f *fakeNightOps) { f.badReadBack = true },
	}
	for name, mod := range cases {
		f := newFake()
		mod(f)
		o := runSQMNight(context.Background(), f, 50000, 10000, true)
		if o.Status != sqmNightFailed {
			t.Fatalf("%s: status %s note %s", name, o.Status, o.Note)
		}
		if f.down != 50000 || f.up != 10000 || !f.enabled {
			t.Fatalf("%s: old values not restored: %d/%d %v", name, f.down, f.up, f.enabled)
		}
	}
}

func TestSQMNightPathFailureRestoresAndSaysWhy(t *testing.T) {
	f := newFake()
	f.pathErr = errSQMNightPath
	o := runSQMNight(context.Background(), f, 50000, 10000, true)
	if o.Status != sqmNightFailed || !strings.Contains(o.Note, "behind the device") || f.down != 50000 || !f.enabled {
		t.Fatalf("outcome %+v device %+v", o, f)
	}
}

func TestParseIfaceBytes(t *testing.T) {
	out := "lo 100\neth1 123456\npppoe-wan 987654321\n"
	if n, ok := parseIfaceBytes(out, "pppoe-wan"); !ok || n != 987654321 {
		t.Fatalf("got %d %v", n, ok)
	}
	if _, ok := parseIfaceBytes(out, "wan"); ok {
		t.Fatal("must match whole name")
	}
}

func TestSQMNightPauseFailureNeverLeavesPaused(t *testing.T) {
	f := newFake()
	f.failSetAt = 1
	o := runSQMNight(context.Background(), f, 50000, 10000, true)
	if o.Status != sqmNightFailed || !f.enabled || f.down != 50000 {
		t.Fatalf("outcome %+v device %+v", o, f)
	}
}

func TestSQMNightRestoreFailureReported(t *testing.T) {
	f := newFake()
	f.failMeasure = true
	f.failSetAt = 2 // the restore after the failed measurement
	o := runSQMNight(context.Background(), f, 50000, 10000, true)
	if o.Status != sqmNightRestoreFail {
		t.Fatalf("status %s", o.Status)
	}
}

func TestSQMNightCancelRestores(t *testing.T) {
	f := newFake()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f.lineMbps = 0 // paused baseline fails: nothing measurable
	o := runSQMNight(ctx, f, 50000, 10000, true)
	if o.Status == sqmNightKept || !f.enabled || f.down != 50000 {
		t.Fatalf("outcome %+v device %+v", o, f)
	}
}

func TestSQMNightUnchangedWhenAlreadyBest(t *testing.T) {
	f := newFake()
	f.down, f.up = 180000, 36000
	o := runSQMNight(context.Background(), f, 180000, 36000, true)
	if o.Status != sqmNightUnchanged {
		t.Fatalf("status %s", o.Status)
	}
}

func TestPickNightCandidate(t *testing.T) {
	good := func(d, b int) sqmNightCandidate {
		return sqmNightCandidate{DownKbps: d, IdleMs: 10, LoadedMs: 10 + b, BloatMs: b}
	}
	if i, _ := pickNightCandidate([]sqmNightCandidate{good(190, 5), good(180, 4), good(170, 3)}); i != 0 {
		t.Fatalf("fastest good: %d", i)
	}
	if i, _ := pickNightCandidate([]sqmNightCandidate{good(190, 80), good(180, 40), good(170, 50)}); i != 1 {
		t.Fatalf("least laggy: %d", i)
	}
	if i, _ := pickNightCandidate([]sqmNightCandidate{{DownKbps: 190, Error: "x"}, {DownKbps: 180}}); i != -1 {
		t.Fatalf("unscorable: %d", i)
	}
}

func TestSQMNightWindow(t *testing.T) {
	// 22:00 UTC is 03:30 in Kolkata.
	now := time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)
	if !sqmNightWindowOpen(now, 3, "Asia/Kolkata") {
		t.Fatal("window should be open at 03:30 local")
	}
	if sqmNightWindowOpen(now, 3, "UTC") {
		t.Fatal("window should be closed at 22:00 UTC")
	}
	if !sqmNightWindowOpen(time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC), 23, "UTC") {
		t.Fatal("window must wrap midnight")
	}
	if !validNightZone("Asia/Kolkata") || validNightZone("Nope/Zone") || validNightZone("") {
		t.Fatal("zone validation")
	}
}

func TestBestMeasuredIgnoresShaped(t *testing.T) {
	h := []speedTestResult{{DownMbps: 48, Shaped: true}, {DownMbps: 180}}
	if got := bestMeasuredKbps(h, &speedTestResult{DownMbps: 49, Shaped: true}); got != 180000 {
		t.Fatalf("best %d", got)
	}
	if got := bestMeasuredKbps([]speedTestResult{{DownMbps: 48, Shaped: true}}, nil); got != 0 {
		t.Fatalf("best %d", got)
	}
}

func TestSQMNightUnverifiedPathFailsClosed(t *testing.T) {
	f := newFake()
	f.pathErr = errSQMNightUnverified
	o := runSQMNight(context.Background(), f, 50000, 10000, true)
	if o.Status != sqmNightFailed || !strings.Contains(o.Note, "Could not confirm") || f.down != 50000 || !f.enabled {
		t.Fatalf("outcome %+v device %+v", o, f)
	}
}

type knownNightOps struct {
	*fakeNightOps
	known int
}

func (k knownNightOps) KnownLineKbps(context.Context) int { return k.known }

// A paused baseline far below the known line (a bad sample, 60 of 200 Mbit/s) must not
// lower the rate on its own, even with two agreeing baseline samples.
func TestSQMNightBadBaselineNeverLowers(t *testing.T) {
	f := newFake()
	f.lineMbps, f.upMbps = 60, 20
	o := runSQMNight(context.Background(), knownNightOps{f, 200000}, 100000, 20000, true)
	if o.Status != sqmNightSuggested {
		t.Fatalf("status %s note %s", o.Status, o.Note)
	}
	if f.down != 100000 || f.up != 20000 || !f.enabled {
		t.Fatalf("old values not restored: %d/%d %v", f.down, f.up, f.enabled)
	}
}

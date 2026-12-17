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
	cpu              sqmCPUState
	cpuErr           error
	cpuAfterBusy     bool      // load jumps once a shaped rate is set
	baseSeq          []float64 // unshaped probe results in order, then lineMbps
	baseIdx          int
	slowAfter        int // shaped measures after this many report half speed (0 never)
	shapedMeasures   int
	baseIdle         int // idle ms the unshaped baseline reports (0: 10)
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
		if f.baseIdx < len(f.baseSeq) {
			v := f.baseSeq[f.baseIdx]
			f.baseIdx++
			return speedTestResult{DownMbps: v, UpMbps: f.upMbps, IdleMs: 10, LoadedMs: 150}, nil
		}
		idle := 10
		if f.baseIdle > 0 {
			idle = f.baseIdle
		}
		return speedTestResult{DownMbps: f.lineMbps, UpMbps: f.upMbps, IdleMs: idle, LoadedMs: idle + 140}, nil
	}
	if !f.enabled {
		return speedTestResult{}, errors.New("candidate measured with SQM off")
	}
	bloat := f.bloatFor(f.down)
	f.shapedMeasures++
	if f.slowAfter > 0 && f.shapedMeasures > f.slowAfter {
		return speedTestResult{DownMbps: float64(f.down) / 2000, IdleMs: 10, LoadedMs: 10 + bloat}, nil
	}
	return speedTestResult{DownMbps: float64(f.down) / 1000, IdleMs: 10, LoadedMs: 10 + bloat}, nil
}

func (f *fakeNightOps) ReadBack(context.Context) (bool, int, int, error) {
	if f.badReadBack {
		return true, 1, 1, nil
	}
	return f.enabled, f.down, f.up, nil
}

func (f *fakeNightOps) CPU(context.Context) (sqmCPUState, error) {
	if f.cpuErr != nil {
		return sqmCPUState{}, f.cpuErr
	}
	c := f.cpu
	if f.cpuAfterBusy && f.enabled && f.down != 50000 {
		c.LoadPerCore = 0.95
	}
	return c, nil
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
	o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{})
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
	o := runSQMNight(context.Background(), f, 50000, 10000, false, sqmNightOpts{})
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
		o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{})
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
	o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{})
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
	o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{})
	if o.Status != sqmNightFailed || !f.enabled || f.down != 50000 {
		t.Fatalf("outcome %+v device %+v", o, f)
	}
}

func TestSQMNightRestoreFailureReported(t *testing.T) {
	f := newFake()
	f.failMeasure = true
	f.failSetAt = 2 // the restore after the failed measurement
	o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{})
	if o.Status != sqmNightRestoreFail {
		t.Fatalf("status %s", o.Status)
	}
}

func TestSQMNightCancelRestores(t *testing.T) {
	f := newFake()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f.lineMbps = 0 // paused baseline fails: nothing measurable
	o := runSQMNight(ctx, f, 50000, 10000, true, sqmNightOpts{})
	if o.Status == sqmNightKept || !f.enabled || f.down != 50000 {
		t.Fatalf("outcome %+v device %+v", o, f)
	}
}

func TestSQMNightUnchangedWhenAlreadyBest(t *testing.T) {
	f := newFake()
	f.down, f.up = 180000, 36000
	o := runSQMNight(context.Background(), f, 180000, 36000, true, sqmNightOpts{})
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
	o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{})
	if o.Status != sqmNightFailed || !strings.Contains(o.Note, "Could not confirm") || f.down != 50000 || !f.enabled {
		t.Fatalf("outcome %+v device %+v", o, f)
	}
}

func TestMedianProbe(t *testing.T) {
	mk := func(v ...float64) []speedTestResult {
		var o []speedTestResult
		for _, x := range v {
			o = append(o, speedTestResult{DownMbps: x})
		}
		return o
	}
	if got := medianProbe(mk(200, 60, 190)).DownMbps; got != 190 {
		t.Fatalf("median %v", got)
	}
	if got := medianProbe(mk(200, 100)).DownMbps; got != 100 {
		t.Fatalf("even count must take the lower: %v", got)
	}
	if medianProbe(nil).DownMbps != 0 {
		t.Fatal("empty")
	}
}

func TestSQMNightBaselineIsMedianNotMax(t *testing.T) {
	f := newFake()
	f.baseSeq = []float64{200, 60, 190} // 60 is a slow probe, 200 a lucky one
	o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{})
	if o.BaseDownMbps != 190 {
		t.Fatalf("base %v", o.BaseDownMbps)
	}
}

func TestSQMNightBusyCPUChangesNothing(t *testing.T) {
	f := newFake()
	f.cpu = sqmCPUState{LoadPerCore: 0.85}
	o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{})
	if o.Status != sqmNightSkipped || f.calls != 0 || f.measures != 0 || !strings.Contains(o.Note, "CPU is busy") {
		t.Fatalf("outcome %+v calls %d measures %d", o, f.calls, f.measures)
	}
}

func TestSQMNightSkipsRatesAboveCPUCeiling(t *testing.T) {
	f := newFake()
	f.cpu = sqmCPUState{CeilingKbps: 175000}
	o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{})
	// 95% (190000) and 90% (180000) exceed the ceiling; 85% (170000) is the only candidate.
	if o.Status != sqmNightKept || o.ChosenDown != 170000 || o.Candidates[0].Error == "" {
		t.Fatalf("outcome %+v", o)
	}
}

func TestSQMNightUnreadableCPUDoesNotVeto(t *testing.T) {
	f := newFake()
	f.cpuErr = errors.New("ssh down")
	if o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{}); o.Status != sqmNightKept {
		t.Fatalf("outcome %+v", o)
	}
}

func TestSQMNightRecheckRevertsSlowLine(t *testing.T) {
	f := newFake()
	f.slowAfter = 3 // the three candidate tests are fine, the recheck reads half speed
	o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{})
	if o.Status != sqmNightFailed || !strings.Contains(o.Note, "slower than in the test") || f.down != 50000 || !f.enabled {
		t.Fatalf("outcome %+v device %+v", o, f)
	}
}

func TestSQMNightRecheckRevertsOverloadedCPU(t *testing.T) {
	f := newFake()
	f.cpuAfterBusy = true
	o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{})
	if o.Status != sqmNightFailed || !strings.Contains(o.Note, "CPU is overloaded") || f.down != 50000 {
		t.Fatalf("outcome %+v device %+v", o, f)
	}
}

func TestParseSQMProbeLoad(t *testing.T) {
	p := parseSQMProbe("@@cpu\n4\nARMv8\n@@load\n1.20\n@@tc\n")
	if p.Load1 != 1.2 || p.CPU.Cores != 4 {
		t.Fatalf("%+v", p)
	}
	if parseSQMProbe("@@cpu\n4\n").Load1 != -1 {
		t.Fatal("missing load must be -1")
	}
}

func TestSQMNightFarHostNeverAutoLowers(t *testing.T) {
	f := newFake()
	f.baseIdle = 180
	o := runSQMNight(context.Background(), f, 250000, 50000, true, sqmNightOpts{})
	if o.Status != sqmNightSuggested || !strings.Contains(o.Note, "far away") || f.down != 250000 || !f.enabled {
		t.Fatalf("outcome %+v device %+v", o, f)
	}
}

func TestSQMNightFarHostStillRaises(t *testing.T) {
	f := newFake() // prior 50 Mbit/s, line 200: raising is safe even from a far host
	f.baseIdle = 180
	o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{})
	if o.Status != sqmNightKept {
		t.Fatalf("outcome %+v", o)
	}
}

func TestSQMNightPlanSpeedSanity(t *testing.T) {
	// A test far below the plan must not lower the rate.
	f := newFake()
	f.lineMbps = 100
	o := runSQMNight(context.Background(), f, 180000, 36000, true, sqmNightOpts{PlanDownKbps: 200000})
	if o.Status != sqmNightSuggested || !strings.Contains(o.Note, "ISP plan") || f.down != 180000 {
		t.Fatalf("outcome %+v device %+v", o, f)
	}
	// A reading above the plan is capped at the plan (plus slack).
	f = newFake()
	f.lineMbps = 400
	o = runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{PlanDownKbps: 200000})
	if o.BaseDownMbps > 210.0001 {
		t.Fatalf("base not capped: %v", o.BaseDownMbps)
	}
	if !validPlanKbps(0) || !validPlanKbps(200000) || validPlanKbps(500) || validPlanKbps(200_000_000) {
		t.Fatal("plan validation")
	}
}

// An upload reading above the plan is capped at the plan (plus slack), like the download one.
func TestSQMNightPlanUpCap(t *testing.T) {
	f := newFake()
	f.lineMbps = 200
	f.upMbps = 120
	o := runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{PlanDownKbps: 200000, PlanUpKbps: 40000})
	if o.BaseUpMbps > 42.0001 || o.BaseUpMbps < 41.9999 {
		t.Fatalf("up base not capped at plan x1.05: %v", o.BaseUpMbps)
	}
	// Without a plan the reading stands.
	f = newFake()
	f.upMbps = 120
	o = runSQMNight(context.Background(), f, 50000, 10000, true, sqmNightOpts{})
	if o.BaseUpMbps != 120 {
		t.Fatalf("up base without plan: %v", o.BaseUpMbps)
	}
}

func TestParseLiveWAN(t *testing.T) {
	out := "livewan pppoe-wan\neth0 100\npppoe-wan 5\nwan 7\n"
	if got := parseLiveWAN(out); got != "pppoe-wan" {
		t.Fatalf("got %q", got)
	}
	if got := parseLiveWAN("eth0 100\n"); got != "" {
		t.Fatalf("got %q", got)
	}
	if _, ok := parseIfaceBytes(out, "wan"); ok != true {
		t.Fatal("wan counter line must still parse")
	}
}

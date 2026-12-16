package main

import (
	"context"
	"errors"
	"testing"
)

func TestSQMTunerIgnoresOldLaggingHistoryAndSingleSample(t *testing.T) {
	t.Parallel()
	// Two ancient lagging samples followed by three healthy ones must NOT trigger a cut.
	history := []speedTestResult{
		{DownMbps: 200, IdleMs: 10, LoadedMs: 80},
		{DownMbps: 200, IdleMs: 10, LoadedMs: 75},
		{DownMbps: 200, IdleMs: 10, LoadedMs: 15},
		{DownMbps: 200, IdleMs: 10, LoadedMs: 14},
		{DownMbps: 200, IdleMs: 10, LoadedMs: 16},
	}
	s := buildSQMTunerSuggestion(history, tcStats{}, 180000, 200000)
	if s.Action == "lower" {
		t.Fatalf("ancient lagging history must not lower rate: %+v", s)
	}
	// A single lagging sample in the last three must NOT trigger a cut.
	singleLag := []speedTestResult{
		{DownMbps: 200, IdleMs: 10, LoadedMs: 14},
		{DownMbps: 200, IdleMs: 10, LoadedMs: 15},
		{DownMbps: 200, IdleMs: 10, LoadedMs: 65},
	}
	s = buildSQMTunerSuggestion(singleLag, tcStats{}, 180000, 200000)
	if s.Action == "lower" {
		t.Fatalf("single lagging sample must not lower rate: %+v", s)
	}
	// Two lagging samples in the last three DO suggest a bounded 5% cut.
	twoLag := []speedTestResult{
		{DownMbps: 200, IdleMs: 10, LoadedMs: 15},
		{DownMbps: 200, IdleMs: 10, LoadedMs: 55},
		{DownMbps: 200, IdleMs: 10, LoadedMs: 60},
	}
	s = buildSQMTunerSuggestion(twoLag, tcStats{}, 180000, 200000)
	if s.Action != "lower" || s.RecommendedKbps != 171000 {
		t.Fatalf("two recent lagging samples should lower 5%%: %+v", s)
	}
}

func TestSQMLowRateFloorCheck(t *testing.T) {
	t.Parallel()
	if !sqmRateBelowHalfUnshaped(80000, 200000) {
		t.Fatal("80 Mbps vs 200 Mbps unshaped must be flagged as below 50%")
	}
	if sqmRateBelowHalfUnshaped(100000, 200000) {
		t.Fatal("exact 50% must not be flagged as below 50%")
	}
	if sqmRateBelowHalfUnshaped(80000, 0) {
		t.Fatal("no unshaped history must not flag")
	}
}

type fakeNightAuditOps struct {
	measures    []speedTestResult
	measureErrs []error
	mIdx        int
	lastDown    int
	lastUp      int
}

func (f *fakeNightAuditOps) SetQueue(_ context.Context, enabled bool, downKbps, upKbps int) error {
	if enabled {
		f.lastDown, f.lastUp = downKbps, upKbps
	}
	return nil
}

func (f *fakeNightAuditOps) Measure(_ context.Context, _ bool) (speedTestResult, error) {
	i := f.mIdx
	f.mIdx++
	if i < len(f.measureErrs) && f.measureErrs[i] != nil {
		return speedTestResult{}, f.measureErrs[i]
	}
	if i < len(f.measures) {
		return f.measures[i], nil
	}
	return speedTestResult{DownMbps: 100, UpMbps: 50, IdleMs: 10, LoadedMs: 15}, nil
}

func (f *fakeNightAuditOps) CPU(context.Context) (sqmCPUState, error) {
	return sqmCPUState{}, nil
}

func (f *fakeNightAuditOps) ReadBack(_ context.Context) (bool, int, int, error) {
	return true, f.lastDown, f.lastUp, nil
}

func TestSQMNightNeverAutoLowersOnSingleBaselineSample(t *testing.T) {
	origSettle := sqmNightSettle
	sqmNightSettle = 0
	defer func() { sqmNightSettle = origSettle }()

	ops := &fakeNightAuditOps{
		measureErrs: []error{errors.New("timeout"), nil, errors.New("timeout")},
		measures: []speedTestResult{
			{},
			{DownMbps: 120, UpMbps: 40, IdleMs: 10, LoadedMs: 14}, // single surviving baseline
			{},
			{DownMbps: 114, UpMbps: 38, IdleMs: 10, LoadedMs: 14},
			{DownMbps: 108, UpMbps: 36, IdleMs: 10, LoadedMs: 14},
			{DownMbps: 102, UpMbps: 34, IdleMs: 10, LoadedMs: 14},
		},
	}
	out := runSQMNight(context.Background(), ops, 180000, 180000, true, sqmNightOpts{})
	if out.Status != sqmNightSuggested {
		t.Fatalf("single surviving baseline sample must suggest, not auto-lower: got %s (%s)", out.Status, out.Note)
	}
	if ops.lastDown != 180000 {
		t.Fatalf("prior rate was not restored: lastDown=%d", ops.lastDown)
	}
}

func TestSQMNightNeverAutoLowersBelowHalfPriorRate(t *testing.T) {
	origSettle := sqmNightSettle
	sqmNightSettle = 0
	defer func() { sqmNightSettle = origSettle }()

	ops := &fakeNightAuditOps{
		measures: []speedTestResult{
			{DownMbps: 60, UpMbps: 30, IdleMs: 10, LoadedMs: 14},
			{DownMbps: 60, UpMbps: 30, IdleMs: 10, LoadedMs: 14},
			{DownMbps: 60, UpMbps: 30, IdleMs: 10, LoadedMs: 14},
			{DownMbps: 57, UpMbps: 28, IdleMs: 10, LoadedMs: 14},
			{DownMbps: 54, UpMbps: 27, IdleMs: 10, LoadedMs: 14},
			{DownMbps: 51, UpMbps: 25, IdleMs: 10, LoadedMs: 14},
		},
	}
	out := runSQMNight(context.Background(), ops, 180000, 180000, true, sqmNightOpts{})
	if out.Status != sqmNightSuggested {
		t.Fatalf("auto-lower below 50%% of prior rate must suggest instead of keep: got %s (%s)", out.Status, out.Note)
	}
	if ops.lastDown != 180000 {
		t.Fatalf("prior rate was not restored: lastDown=%d", ops.lastDown)
	}
}

func TestSQMWANInterfaceResolvesAliasAndPhysicalDevice(t *testing.T) {
	t.Parallel()
	cfgAlias := uciConfig{
		"network.wan":             "interface",
		"network.wan.device":      "@wan_phys",
		"network.wan_phys":        "interface",
		"network.wan_phys.device": "eth1",
	}
	if got := sqmWANInterface(cfgAlias); got != "eth1" {
		t.Fatalf("alias resolution = %q, want eth1", got)
	}
	cfgExisting := uciConfig{
		"network.wan":        "interface",
		"sqm.eth1":           "queue",
		"sqm.eth1.interface": "eth1",
	}
	if got := sqmWANInterface(cfgExisting); got != "eth1" {
		t.Fatalf("existing queue device = %q, want eth1", got)
	}
}

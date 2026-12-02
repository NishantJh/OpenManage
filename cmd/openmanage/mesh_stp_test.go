package main

import (
	"strings"
	"testing"
	"time"
)

// LM1: STP is its own staged step before the mesh apply. The bridge rebuild is about 30 s on
// the lab AX23, so the fresh connection is held off and retried until a port is forwarding.

func TestParseMeshBridgeHealth(t *testing.T) {
	cases := []struct {
		name  string
		out   string
		known bool
		up    bool
	}{
		{"bridge forwarding", "@@bridge\n2: lan1: <UP> mtu 1500 master br-lan state forwarding\n", true, true},
		{"bridge down", "@@bridge\n2: lan1: <DOWN> mtu 1500 master br-lan state disabled\n", true, false},
		{"brctl with port", "@@brctl\nbridge name\tbridge id\t\tSTP enabled\tinterfaces\nbr-lan\t\t7fff.0000\t\tyes\t\tlan1\n", true, true},
		{"brctl no port", "@@brctl\nbridge name\tbridge id\t\tSTP enabled\tinterfaces\nbr-lan\t\t7fff.0000\t\tyes\n", true, false},
		{"sysfs forwarding", "@@bridge\n@@brctl\n@@sys\npresent\n3\n", true, true},
		{"sysfs learning", "@@sys\npresent\n2\n", true, false},
		{"sysfs no ports", "@@sys\npresent\n", true, false},
		{"no bridge at all", "@@bridge\n@@brctl\n@@sys\n", false, false},
		{"unreadable", "", false, false},
	}
	for _, c := range cases {
		known, up := parseMeshBridgeHealth(c.out)
		if known != c.known || up != c.up {
			t.Errorf("%s: known=%v up=%v, want %v %v", c.name, known, up, c.known, c.up)
		}
	}
}

func TestMeshApplyStepsSTPFirst(t *testing.T) {
	if got := meshApplySteps(false); len(got) != 2 || got[0] != "stp" || got[1] != "mesh" {
		t.Fatalf("STP off steps = %v, want stp then mesh", got)
	}
	if got := meshApplySteps(true); len(got) != 1 || got[0] != "mesh" {
		t.Fatalf("STP on steps = %v, want mesh only", got)
	}
}

func TestSettleSTPHoldOffAndRetry(t *testing.T) {
	f := &settleFake{t: time.Unix(1000, 0), openErr: map[int]bool{1: true, 2: true, 3: true}}
	s := f.steps(false)
	s.deadline = s.appliedAt.Add(75 * time.Second)
	s.holdOff = meshSTPHoldOff
	s.openRetryUntil = s.appliedAt.Add(meshSTPOpenRetry)
	s.openRetryEvery = openRetryEvery
	sess, reason := s.run()
	if reason != "" || sess == nil {
		t.Fatalf("a 30 s bridge rebuild rolled back: %q", reason)
	}
	if f.opens != 4 {
		t.Fatalf("opens = %d, want 4 (one failed hold-off plus three retries)", f.opens)
	}
	if got := f.t.Sub(s.appliedAt); got != meshSTPHoldOff+3*openRetryEvery {
		t.Fatalf("clock = %v, want %v", got, meshSTPHoldOff+3*openRetryEvery)
	}
}

func TestSettleSTPGivesUpAfterRetry(t *testing.T) {
	f := &settleFake{t: time.Unix(1000, 0), openErr: map[int]bool{1: true, 2: true, 3: true, 4: true, 5: true, 6: true, 7: true, 8: true, 9: true, 10: true, 11: true, 12: true}}
	s := f.steps(false)
	s.deadline = s.appliedAt.Add(75 * time.Second)
	s.holdOff = meshSTPHoldOff
	s.openRetryUntil = s.appliedAt.Add(meshSTPOpenRetry)
	s.openRetryEvery = openRetryEvery
	sess, reason := s.run()
	if sess != nil || !strings.Contains(reason, "reconnect failed") {
		t.Fatalf("a device that never came back was not refused: %v %q", sess, reason)
	}
	// Retrying stops 20 s before the confirm deadline (75 s), so a late try cannot overrun it.
	capAt := s.deadline.Add(-openRetryDeadlineMargin)
	if f.t.Before(capAt) || f.t.After(capAt.Add(openRetryEvery)) {
		t.Fatalf("gave up at %v, want about %v", f.t.Sub(s.appliedAt), capAt.Sub(s.appliedAt))
	}
}

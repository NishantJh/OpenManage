package main

import (
	"errors"
	"testing"
	"time"
)

type settleFake struct {
	t        time.Time
	opens    int
	verifies int
	closes   int
	openErr  map[int]bool // open call number (1-based) that fails
	verifyAt map[int]string
	health   []string
	slept    time.Duration
}

func (f *settleFake) steps(second bool) settleSteps {
	start := f.t
	s := settleSteps{
		appliedAt: start, deadline: start.Add(45 * time.Second), second: second, openFailMsg: "reconnect failed",
		open: func() (*deviceSession, error) {
			f.opens++
			if f.openErr[f.opens] {
				return nil, errors.New("down")
			}
			return &deviceSession{}, nil
		},
		verify: func(*deviceSession, time.Time) string {
			f.verifies++
			return f.verifyAt[f.verifies]
		},
		closeSession: func(*deviceSession) { f.closes++ },
		now:          func() time.Time { return f.t },
		sleep:        func(d time.Duration) { f.t = f.t.Add(d); f.slept += d },
	}
	if f.health != nil {
		i := 0
		s.health = func(*deviceSession) string {
			r := ""
			if i < len(f.health) {
				r = f.health[i]
			}
			i++
			return r
		}
	}
	return s
}

// fastApplyTiming drops the real settle waits for tests that run the apply workflow against
// a fake router. The shipped defaults stay unchanged; the test restores them when it ends.
func fastApplyTiming(t *testing.T) {
	t.Helper()
	holdOff, secondVerify, healthPoll := applyHoldOff, applySecondVerifyAfter, applyHealthPoll
	applyHoldOff, applySecondVerifyAfter, applyHealthPoll = 0, 0, 0
	t.Cleanup(func() {
		applyHoldOff, applySecondVerifyAfter, applyHealthPoll = holdOff, secondVerify, healthPoll
	})
}

func TestSettleWaitsHoldOffAndVerifiesTwice(t *testing.T) {
	t.Parallel()
	f := &settleFake{t: time.Unix(1000, 0)}
	sess, reason := f.steps(true).run()
	if reason != "" || sess == nil {
		t.Fatalf("want ok, got %q", reason)
	}
	if f.verifies != 2 || f.opens != 2 {
		t.Fatalf("verifies=%d opens=%d", f.verifies, f.opens)
	}
	if f.t.Sub(time.Unix(1000, 0)) != applySecondVerifyAfter {
		t.Fatalf("clock at %v", f.t.Sub(time.Unix(1000, 0)))
	}
}

func TestSettleSkipsSecondVerifyForNonNetwork(t *testing.T) {
	t.Parallel()
	f := &settleFake{t: time.Unix(1000, 0)}
	if _, reason := f.steps(false).run(); reason != "" {
		t.Fatal(reason)
	}
	if f.verifies != 1 || f.t.Sub(time.Unix(1000, 0)) != applyHoldOff {
		t.Fatalf("verifies=%d clock=%v", f.verifies, f.t.Sub(time.Unix(1000, 0)))
	}
}

func TestSettleFailures(t *testing.T) {
	t.Parallel()
	cases := map[string]*settleFake{
		"reconnect failed": {openErr: map[int]bool{1: true}},
		"first":            {verifyAt: map[int]string{1: "first"}},
		"second":           {verifyAt: map[int]string{2: "second"}},
	}
	for want, f := range cases {
		f.t = time.Unix(1000, 0)
		sess, reason := f.steps(true).run()
		if sess != nil || reason == "" {
			t.Fatalf("%s: got session %v reason %q", want, sess, reason)
		}
		if want != "reconnect failed" && reason != want {
			t.Fatalf("want %q got %q", want, reason)
		}
	}
	// A device lost only at the second connection is the late-management-loss case.
	f := &settleFake{t: time.Unix(1000, 0), openErr: map[int]bool{2: true}}
	if sess, reason := f.steps(true).run(); sess != nil || reason == "" {
		t.Fatalf("late loss not detected: %q", reason)
	}
}

func TestSettleHealthPollsThenPasses(t *testing.T) {
	t.Parallel()
	f := &settleFake{t: time.Unix(1000, 0), health: []string{"dnsmasq down", "dnsmasq down", ""}}
	if _, reason := f.steps(true).run(); reason != "" {
		t.Fatal(reason)
	}
}

func TestSettleHealthGivesUpAtDeadline(t *testing.T) {
	t.Parallel()
	f := &settleFake{t: time.Unix(1000, 0), health: make([]string, 0)}
	s := f.steps(true)
	s.health = func(*deviceSession) string { return "radio down" }
	sess, reason := s.run()
	if sess != nil || reason != "radio down" {
		t.Fatalf("got %v %q", sess, reason)
	}
	if f.t.After(s.deadline) {
		t.Fatalf("polled past the deadline: %v", f.t.Sub(s.appliedAt))
	}
}

func TestSettleNoConfirmPastDeadline(t *testing.T) {
	t.Parallel()
	f := &settleFake{t: time.Unix(1000, 0)}
	s := f.steps(false)
	s.verify = func(*deviceSession, time.Time) string { f.t = f.t.Add(50 * time.Second); return "" }
	if sess, reason := s.run(); sess != nil || reason == "" {
		t.Fatalf("confirmed past the deadline: %q", reason)
	}
}

func TestTouchesNetwork(t *testing.T) {
	t.Parallel()
	for touched, want := range map[string]bool{"": true, "system": false, "dhcp": false, "firewall": true, "wireless": true} {
		var in []string
		if touched != "" {
			in = []string{touched}
		}
		if touchesNetwork(in) != want {
			t.Fatalf("%q", touched)
		}
	}
}

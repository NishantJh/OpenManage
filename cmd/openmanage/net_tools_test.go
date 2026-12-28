package main

import (
	"context"
	"errors"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestParsePathRound(t *testing.T) {
	t.Parallel()
	got := parsePathRound(`traceroute to 1.1.1.1 (1.1.1.1), 20 hops max, 46 byte packets
 1  192.168.1.1  0.412 ms  0.398 ms
 2  *  *
 3  10.0.0.1  *  8.100 ms
 4  *  *
 5  *  *
@@ping
PING 1.1.1.1 (1.1.1.1): 56 data bytes
64 bytes from 1.1.1.1: seq=0 ttl=56 time=9.800 ms
`)
	if len(got.Hops) != 3 {
		t.Fatalf("trailing silent hops must be dropped: %+v", got.Hops)
	}
	if h := got.Hops[1]; h.Sent != 2 || len(h.RTTs) != 0 || h.Addr != "" {
		t.Errorf("silent hop = %+v", h)
	}
	if h := got.Hops[2]; h.Sent != 2 || len(h.RTTs) != 1 || h.Addr != "10.0.0.1" {
		t.Errorf("lossy hop = %+v", h)
	}
	if d := got.Destination; d.Sent != 2 || len(d.RTTs) != 1 || d.RTTs[0] != 9.8 {
		t.Errorf("destination = %+v", d)
	}
}

// fakePath answers like a device: lineMTU is what really gets through, devMTU what the
// outgoing interface allows, and told says whether a router names the smaller size.
func fakePath(lineMTU, devMTU int, told bool) func(int) (mtuProbe, error) {
	return func(size int) (mtuProbe, error) {
		p := mtuProbe{Resolved: true, DevMTU: devMTU}
		// Above the interface size the device fragments, so the ping is answered.
		p.Replied = size > devMTU || size <= lineMTU
		if told && size > lineMTU && size <= devMTU {
			p.RouteMTU = lineMTU
		}
		return p, nil
	}
}

func TestParseMTUProbe(t *testing.T) {
	t.Parallel()
	got := parseMTUProbe("devmtu=1500\n64  10.0.0.1  0.004 ms !F-1400\nPING 10.99.0.2 (10.99.0.2): 1472 data bytes\n")
	if got != (mtuProbe{Resolved: true, DevMTU: 1500, RouteMTU: 1400}) {
		t.Fatalf("refused = %+v", got)
	}
	got = parseMTUProbe("PING 10.99.0.2 (10.99.0.2): 1352 data bytes\n1360 bytes from 10.99.0.2: seq=0 ttl=63\n")
	if !got.Replied || got.RouteMTU != 0 {
		t.Fatalf("answered = %+v", got)
	}
}

func TestFindPathMTU(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		line, dev int
		told      bool
		mtu       int
		silent    bool
	}{
		{"full size", 1500, 1500, false, 1500, false},
		{"PPPoE on this device", 1492, 1492, false, 1492, false},
		{"router reports a smaller size", 1420, 1500, true, 1420, false},
		{"silent drop", 1400, 1500, false, 1400, true},
		{"silent drop below PPPoE", 1452, 1492, false, 1452, true},
	}
	for _, c := range cases {
		got, err := findPathMTU(fakePath(c.line, c.dev, c.told), nil)
		if err != nil || got.Status != "ok" || got.MTU != c.mtu || got.Silent != c.silent {
			t.Errorf("%s: %+v %v, want %d silent=%v", c.name, got, err, c.mtu, c.silent)
		}
	}
}

func TestFindPathMTUWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	for status, p := range map[string]mtuProbe{"no_address": {}, "no_answer": {Resolved: true}} {
		got, err := findPathMTU(func(int) (mtuProbe, error) { return p, nil }, nil)
		if err != nil || got.Status != status {
			t.Errorf("%s: %+v %v", status, got, err)
		}
	}
	if _, err := findPathMTU(func(int) (mtuProbe, error) { return mtuProbe{}, errors.New("command timed out") }, nil); err == nil {
		t.Error("a failed command must not become a result")
	}
}

func TestPortState(t *testing.T) {
	t.Parallel()
	cases := []struct {
		err      error
		timedOut bool
		want     string
		known    bool
	}{
		{nil, false, "open", true},
		{context.DeadlineExceeded, true, "no_answer", true},
		{&ssh.OpenChannelError{Reason: ssh.ConnectionFailed}, false, "closed", true},
		{&ssh.OpenChannelError{Reason: ssh.Prohibited}, false, "blocked", true},
		{errors.New("EOF"), false, "", false},
	}
	for _, c := range cases {
		if got, known := portState(c.err, c.timedOut); got != c.want || known != c.known {
			t.Errorf("%v: %q %v, want %q %v", c.err, got, known, c.want, c.known)
		}
	}
}

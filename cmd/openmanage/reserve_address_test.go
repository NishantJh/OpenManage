package main

import (
	"net"
	"testing"
)

func TestReserveHostName(t *testing.T) {
	for in, want := range map[string]string{
		"OM-AP-41e039":   "om-ap-41e039",
		"Living Room AP": "living-room-ap",
		"  ":             "",
		"###":            "",
	} {
		if got := reserveHostName(in); got != want {
			t.Errorf("reserveHostName(%q)=%q want %q", in, got, want)
		}
	}
}

func TestPickDHCPServer(t *testing.T) {
	_, n1, _ := net.ParseCIDR("192.168.1.0/24")
	_, n2, _ := net.ParseCIDR("192.168.2.0/24")
	ip := net.ParseIP("192.168.2.30")
	a := reserveCandidate{ID: "a", Role: "router", subnets: []ipamSubnet{{network: n1}}}
	b := reserveCandidate{ID: "b", Role: "access_point", subnets: []ipamSubnet{{network: n2}}}
	if got := pickDHCPServer(ip, []reserveCandidate{a, b}); got != "b" {
		t.Errorf("subnet match: got %q", got)
	}
	if got := pickDHCPServer(ip, []reserveCandidate{a}); got != "a" {
		t.Errorf("single candidate: got %q", got)
	}
	c := reserveCandidate{ID: "c", Role: "access_point"}
	if got := pickDHCPServer(ip, []reserveCandidate{a, c}); got != "a" {
		t.Errorf("single router: got %q", got)
	}
	d := reserveCandidate{ID: "d", Role: "access_point"}
	if got := pickDHCPServer(ip, []reserveCandidate{c, d}); got != "" {
		t.Errorf("ambiguous: got %q", got)
	}
}

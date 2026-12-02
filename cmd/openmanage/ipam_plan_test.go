package main

import (
	"strings"
	"testing"
)

func planTestView(t *testing.T) ipamView {
	t.Helper()
	return conflictView(t, conflictCfg, ipamObservation{})
}

func TestValidatePlanRole(t *testing.T) {
	t.Parallel()
	v := planTestView(t)
	subnets := routerSubnets(v, "r1")
	cases := []struct {
		name, start, end, want string
	}{
		{"servers", "192.168.1.21", "192.168.1.50", ""},
		{"Servers", "192.168.1.21", "192.168.1.50", "role name"},
		{"", "192.168.1.21", "192.168.1.50", "role name"},
		{"x", "192.168.1.50", "192.168.1.21", "must not be after"},
		{"x", "192.168.1.21", "bogus", "IPv4"},
		{"x", "192.168.1.90", "192.168.1.110", "DHCP pool"},
		{"x", "192.168.1.0", "192.168.1.5", "host addresses"},
		{"x", "192.168.1.250", "192.168.1.255", "host addresses"},
		{"x", "192.168.1.1", "192.168.1.5", "router address"},
		{"x", "10.0.0.2", "10.0.0.9", "not in a subnet"},
		{"x", "192.168.1.21", "192.168.2.50", "same subnet"},
	}
	for _, c := range cases {
		_, _, msg := validatePlanRole(c.name, c.start, c.end, subnets)
		if c.want == "" && msg != "" || c.want != "" && !strings.Contains(msg, c.want) {
			t.Errorf("%s %s-%s: got %q, want %q", c.name, c.start, c.end, msg, c.want)
		}
	}
}

func TestPlanRangesOverlap(t *testing.T) {
	t.Parallel()
	roles := []planRole{{Name: "a", lo: 10, hi: 20}, {Name: "b", lo: 30, hi: 40}}
	if planRangesOverlap(roles, "", 21, 29) != "" {
		t.Error("gap reported as overlap")
	}
	if planRangesOverlap(roles, "", 20, 25) != "a" {
		t.Error("edge overlap missed")
	}
	if planRangesOverlap(roles, "a", 12, 15) != "" {
		t.Error("a role must not overlap itself on edit")
	}
}

func TestPlanProposals(t *testing.T) {
	t.Parallel()
	v := planTestView(t)
	lo, hi, msg := validatePlanRole("servers", "192.168.1.21", "192.168.1.23", routerSubnets(v, "r1"))
	if msg != "" {
		t.Fatal(msg)
	}
	roles := []planRole{{Name: "servers", Start: "192.168.1.21", End: "192.168.1.23", lo: lo, hi: hi}}
	clients := []planClient{
		{MAC: "aa:bb:cc:00:00:31", IP: "192.168.1.120", Role: "servers"}, // pool client, moves
		{MAC: "aa:bb:cc:00:00:32", IP: "192.168.1.22", Role: "servers"},  // already in range, no move
		{MAC: "aa:bb:cc:00:00:33", IP: "192.168.1.130", Role: "servers"}, // moves, next free
		{MAC: "aa:bb:cc:00:00:34", IP: "192.168.1.131", Role: "servers"}, // range full
		{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.140", Role: "servers"}, // already reserved: skipped
		{MAC: "aa:bb:cc:00:00:35", IP: "192.168.1.141", Role: "gone"},    // unknown role: skipped
		{MAC: "aa:bb:cc:00:00:36", IP: "192.168.1.10", Role: "servers"},  // mover below range must not take .23
		{MAC: "aa:bb:cc:00:00:37", IP: "192.168.1.23", Role: "servers"},  // in range
	}
	got := planProposals(v, "r1", roles, clients, map[string]bool{"aa:bb:cc:00:00:01": true})
	want := []struct {
		cur, ip string
		moves   bool
	}{{"192.168.1.22", "192.168.1.22", false}, {"192.168.1.23", "192.168.1.23", false}, {"192.168.1.10", "192.168.1.21", true},
		{"192.168.1.120", "", false}, {"192.168.1.130", "", false}, {"192.168.1.131", "", false}}
	if len(got) != len(want) {
		t.Fatalf("got %d proposals: %+v", len(got), got)
	}
	for i, w := range want {
		g := got[i]
		if g.CurrentIP != w.cur || g.IP != w.ip || g.Moves != w.moves {
			t.Errorf("proposal %d = %+v, want %+v", i, g, w)
		}
		if w.ip == "" && g.Reason == "" {
			t.Errorf("proposal %d: no address needs a reason", i)
		}
	}
	for _, g := range got {
		if strings.Count(g.MACHint, ":") != 5 || strings.Contains(g.MACHint, "00:31") {
			t.Errorf("MAC hint not masked: %q", g.MACHint)
		}
	}
}

func TestPlanLiveClientsSubnetFirst(t *testing.T) {
	t.Parallel()
	v := planTestView(t)
	key := []byte("0123456789abcdef0123456789abcdef")
	tags := map[string]string{planTagDigest(key, "r1", "aa:bb:cc:00:00:41"): "servers", planTagDigest(key, "r1", "aa:bb:cc:00:00:42"): "servers"}
	router := &ipamObservation{
		Leases: []ipamLease{{MAC: "aa:bb:cc:00:00:41", IP: "10.9.9.9"}}, // outside every subnet
		Neigh:  []ipamNeighbour{{MAC: "aa:bb:cc:00:00:41", IP: "192.168.1.130"}},
	}
	ap := &ipamObservation{Neigh: []ipamNeighbour{{MAC: "aa:bb:cc:00:00:42", IP: "192.168.1.131"}}} // seen only by an AP
	got := planLiveClients([]*ipamObservation{router, ap}, routerSubnets(v, "r1"), tags, key, "r1")
	if len(got) != 2 || got[0].IP != "192.168.1.130" || got[1].IP != "192.168.1.131" {
		t.Fatalf("clients = %+v", got)
	}
}

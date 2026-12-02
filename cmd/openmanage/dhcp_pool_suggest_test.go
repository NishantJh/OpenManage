package main

import (
	"net"
	"strings"
	"testing"
)

func poolTestSubnet(t *testing.T, start, limit string) ipamSubnet {
	t.Helper()
	cfg, _ := autoPoolConfig(t, start, limit, false)
	subs := ipamSubnets(cfg)
	if len(subs) != 1 || !subs[0].hasPool {
		t.Fatalf("subnet: %+v", subs)
	}
	subs[0].DeviceID, subs[0].DeviceName = "r1", "Main"
	return subs[0]
}

func leaseRow(ip string) ipamAddress {
	return ipamAddress{IP: ip, Sources: []string{ipamSourceLease}, Subnet: "192.168.1.0/24"}
}

func TestSuggestPoolKeepsFixedBlockLow(t *testing.T) {
	t.Parallel()
	sub := poolTestSubnet(t, "20", "30") // .20-.49, with a reservation inside it and one at .120
	addrs := []ipamAddress{{IP: "192.168.1.120", Sources: []string{ipamSourceReservation}}, {IP: "192.168.1.25", Sources: []string{ipamSourceReservation}}, leaseRow("192.168.1.30")}
	s := suggestPool(sub, addrs, nil)
	if s.Status != "suggest" || s.Suggested.Start != "192.168.1.100" {
		t.Fatalf("unexpected: %+v", s)
	}
	// .120 is occupied, so a 20-address block starting at .100 ends at .119.
	if s.Suggested.End != "192.168.1.119" || s.StartOff != 100 || s.Limit != 20 {
		t.Fatalf("block: %+v", s)
	}
	if len(s.Impact) != 1 || s.Impact[0] != "192.168.1.30" {
		t.Fatalf("lease outside the new pool must be listed: %v", s.Impact)
	}
}

func TestSuggestPoolCurrentFine(t *testing.T) {
	t.Parallel()
	sub := poolTestSubnet(t, "100", "150")
	s := suggestPool(sub, []ipamAddress{leaseRow("192.168.1.101"), {IP: "192.168.1.10", Sources: []string{ipamSourceReservation}}}, nil)
	if s.Status != "ok" || s.Suggested != nil {
		t.Fatalf("expected ok: %+v", s)
	}
}

func TestSuggestPoolFixedInsideAndRoleRange(t *testing.T) {
	t.Parallel()
	sub := poolTestSubnet(t, "100", "150")
	roles := []planRole{{Name: "servers", lo: ipv4(t, "192.168.1.130"), hi: ipv4(t, "192.168.1.140")}}
	s := suggestPool(sub, []ipamAddress{{IP: "192.168.1.110", Sources: []string{ipamSourceReservation}, Hostname: "nas"}}, roles)
	if s.Status != "suggest" || len(s.Conflicts) != 2 || !strings.Contains(s.Conflicts[0], "192.168.1.110") || strings.Contains(s.Conflicts[0], "nas") || !strings.Contains(s.Conflicts[1], "servers") {
		t.Fatalf("conflicts: %+v", s)
	}
	// first free 20-block at a multiple of 10 from .100: .141 is not aligned, .150 is.
	if s.Suggested.Start != "192.168.1.150" {
		t.Fatalf("start: %+v", s.Suggested)
	}
}

func TestSuggestPoolNoRoom(t *testing.T) {
	t.Parallel()
	sub := poolTestSubnet(t, "100", "150")
	roles := []planRole{{Name: "all", lo: ipv4(t, "192.168.1.2"), hi: ipv4(t, "192.168.1.254")}}
	s := suggestPool(sub, nil, roles)
	if s.Status != "none" || s.Reason == "" {
		t.Fatalf("expected none: %+v", s)
	}
}

func ipv4(t *testing.T, s string) uint32 {
	t.Helper()
	v, ok := ip4Uint(net.ParseIP(s))
	if !ok {
		t.Fatal(s)
	}
	return v
}

func TestPlanPoolSet(t *testing.T) {
	t.Parallel()
	cfg, pools := autoPoolConfig(t, "100", "150", false)
	obs := &ipamObservation{Leases: []ipamLease{{MAC: "aa:bb:cc:dd:ee:01", IP: "192.168.1.30"}, {MAC: "aa:bb:cc:dd:ee:02", IP: "192.168.1.120"}}}
	plan, msg := planPoolSet(cfg, pools, "lan", 110, 40, obs)
	if msg != "" || plan.Pool == nil || plan.Pool.New != (dhcpPoolValues{Start: 110, Limit: 40}) || plan.Pool.Old != (dhcpPoolValues{Start: 100, Limit: 150}) {
		t.Fatalf("plan: %+v %q", plan, msg)
	}
	if len(plan.ClientImpact) != 1 || !strings.Contains(plan.ClientImpact[0], "192.168.1.30") {
		t.Fatalf("impact: %v", plan.ClientImpact)
	}
	if _, m := planPoolSet(cfg, pools, "lan", 110, 40, nil); m != "" {
		t.Fatalf("no live data still plans: %q", m)
	} else if p, _ := planPoolSet(cfg, pools, "lan", 110, 40, nil); len(p.ClientImpact) != 1 {
		t.Fatalf("no live data must need the tickbox: %v", p.ClientImpact)
	}
	for name, c := range map[string][2]int{"too small": {110, 15}, "off the end": {240, 40}, "router": {1, 20}, "same": {100, 150}} {
		if _, m := planPoolSet(cfg, pools, "lan", c[0], c[1], obs); m == "" {
			t.Errorf("%s must be refused", name)
		}
	}
	if _, m := planPoolSet(cfg, pools, "wan", 110, 40, obs); m == "" {
		t.Error("unknown interface must be refused")
	}
	ign, ipools := autoPoolConfig(t, "100", "150", true)
	if _, m := planPoolSet(ign, ipools, "lan", 110, 40, obs); m == "" {
		t.Error("ignored pool must be refused")
	}
}

func TestValidatePoolRequest(t *testing.T) {
	t.Parallel()
	ok := dhcpReservationRequest{Op: "pool", Interface: "lan", PoolStart: 100, PoolLimit: 20}
	if _, m := validateReservationRequest(ok); m != "" {
		t.Fatal(m)
	}
	for _, bad := range []dhcpReservationRequest{{Op: "pool", Interface: "", PoolStart: 100, PoolLimit: 20}, {Op: "pool", Interface: "lan", PoolStart: 0, PoolLimit: 20}, {Op: "pool", Interface: "lan", PoolStart: 100, PoolLimit: 5}} {
		if _, m := validateReservationRequest(bad); m == "" {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestSuggestPoolTinyNetwork(t *testing.T) {
	t.Parallel()
	cfg, _ := autoPoolConfig(t, "1", "4", false)
	cfg["network.lan.netmask"] = "255.255.255.248" // /29: six usable addresses
	subs := ipamSubnets(cfg)
	if len(subs) != 1 || !subs[0].hasPool {
		t.Fatalf("subnet: %+v", subs)
	}
	s := suggestPool(subs[0], nil, nil)
	if s.Status != "none" || !strings.Contains(s.Reason, "too few") {
		t.Fatalf("expected a too-small reason: %+v", s)
	}
}

func TestSuggestPoolFullNetworkNearBroadcast(t *testing.T) {
	t.Parallel()
	// A saturated /16 at the top of the address space must end in "none", not wrap past the
	// broadcast address and scan forever.
	cfg := uciConfig{"network.lan": "interface", "network.lan.proto": "static",
		"network.lan.ipaddr": "255.255.0.1", "network.lan.netmask": "255.255.0.0"}
	pools := []dhcpPoolSection{{Section: "lan", Interface: "lan", dhcpPoolValues: dhcpPoolValues{Start: 100, Limit: 150}}}
	addDHCPPoolsToConfig(cfg, pools)
	subs := ipamSubnets(cfg)
	if len(subs) != 1 || !subs[0].hasPool {
		t.Fatalf("subnet: %+v", subs)
	}
	first, _ := ip4Uint(net.ParseIP("255.255.0.1"))
	last, _ := ip4Uint(net.ParseIP("255.255.255.254"))
	role := planRole{Name: "all", lo: first, hi: last}
	s := suggestPool(subs[0], nil, []planRole{role})
	if s.Status != "none" || s.Suggested != nil {
		t.Fatalf("expected none: %+v", s)
	}
}

func TestSuggestPoolRouterConflictWording(t *testing.T) {
	t.Parallel()
	cfg, _ := autoPoolConfig(t, "1", "20", false) // the pool covers the router at .1
	subs := ipamSubnets(cfg)
	if len(subs) != 1 || !subs[0].hasPool {
		t.Fatalf("subnet: %+v", subs)
	}
	s := suggestPool(subs[0], nil, nil)
	if len(s.Conflicts) == 0 || !strings.Contains(s.Conflicts[0], "router's own address") {
		t.Fatalf("conflicts: %v", s.Conflicts)
	}
	if s.Fixed != 0 {
		t.Fatalf("the router is not a fixed address: fixed=%d", s.Fixed)
	}
}

func TestPoolRouterInRange(t *testing.T) {
	t.Parallel()
	cfg, pools := autoPoolConfig(t, "100", "150", false)
	p := dhcpPoolChange{Section: "lan", Interface: "lan", CIDR: "192.168.1.0/24", New: dhcpPoolValues{Start: 1, Limit: 20}}
	if !poolRouterInRange(cfg, pools, p) {
		t.Fatal("a range covering .1 must include the router")
	}
	p.New = dhcpPoolValues{Start: 100, Limit: 20}
	if poolRouterInRange(cfg, pools, p) {
		t.Fatal("a range above .1 must not include the router")
	}
	p.CIDR = "192.168.2.0/24"
	p.New = dhcpPoolValues{Start: 1, Limit: 20}
	if poolRouterInRange(cfg, pools, p) {
		t.Fatal("a different subnet must not match")
	}
}

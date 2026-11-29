package main

import (
	"net"
	"strings"
	"testing"
	"time"
)

const autoTestExport = `package network

config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'

package dhcp

config dhcp 'lan'
	option interface 'lan'
	option start '100'
	option limit '50'

config host
	option name 'printer'
	option mac 'aa:bb:cc:00:00:01'
	option ip '192.168.1.20'
`

const (
	autoFixedMAC = "de:ad:be:ef:00:07"
	autoFixedIP  = "192.168.1.120"
)

func autoTestRouter(t *testing.T, obs *ipamObservation) ipamRouterInput {
	t.Helper()
	cfg, err := parseUCIExport(autoTestExport)
	if err != nil {
		t.Fatal(err)
	}
	return ipamRouterInput{DeviceID: "r1", Name: "router", Cfg: cfg, Obs: obs}
}

func autoObs(now time.Time, leases []ipamLease, neigh ...ipamNeighbour) *ipamObservation {
	return &ipamObservation{ObservedAt: now, Leases: leases, Neigh: neigh}
}

func TestFindAutoCandidates(t *testing.T) {
	t.Parallel()
	now := time.Now()
	lease := func(mac, ip string) ipamLease { return ipamLease{MAC: mac, IP: ip} }
	cases := []struct {
		name      string
		obs       *ipamObservation
		managed   []ipamManagedInput
		wantIP    string
		leaseHeld bool
		ambiguous bool
		fresh     bool
	}{
		{name: "fixed device in the pool", obs: autoObs(now, nil, ipamNeighbour{MAC: autoFixedMAC, IP: autoFixedIP}), wantIP: autoFixedIP, fresh: true},
		{name: "outside the pool", obs: autoObs(now, nil, ipamNeighbour{MAC: autoFixedMAC, IP: "192.168.1.60"}), fresh: true},
		{name: "device holds a lease", obs: autoObs(now, []ipamLease{lease(autoFixedMAC, autoFixedIP)}, ipamNeighbour{MAC: autoFixedMAC, IP: autoFixedIP}), fresh: true},
		{name: "device leased elsewhere", obs: autoObs(now, []ipamLease{lease(autoFixedMAC, "192.168.1.130")}, ipamNeighbour{MAC: autoFixedMAC, IP: autoFixedIP}), fresh: true},
		{name: "reserved address", obs: autoObs(now, nil, ipamNeighbour{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.20"}), fresh: true},
		{name: "reserved MAC elsewhere", obs: autoObs(now, nil, ipamNeighbour{MAC: "aa:bb:cc:00:00:01", IP: autoFixedIP}), fresh: true},
		{name: "router address", obs: autoObs(now, nil, ipamNeighbour{MAC: autoFixedMAC, IP: "192.168.1.1"}), fresh: true},
		{name: "managed device address", obs: autoObs(now, nil, ipamNeighbour{MAC: autoFixedMAC, IP: autoFixedIP}),
			managed: []ipamManagedInput{{DeviceID: "ap", Name: "ap", Address: autoFixedIP}}, fresh: true},
		{name: "another device leased the same address", obs: autoObs(now, []ipamLease{lease("11:22:33:44:55:66", autoFixedIP)}, ipamNeighbour{MAC: autoFixedMAC, IP: autoFixedIP}),
			wantIP: autoFixedIP, leaseHeld: true, fresh: true},
		{name: "two devices claim it", obs: autoObs(now, nil, ipamNeighbour{MAC: autoFixedMAC, IP: autoFixedIP}, ipamNeighbour{MAC: "de:ad:be:ef:00:08", IP: autoFixedIP}),
			wantIP: autoFixedIP, ambiguous: true, fresh: true},
		{name: "stale poll", obs: autoObs(now.Add(-time.Hour), nil, ipamNeighbour{MAC: autoFixedMAC, IP: autoFixedIP})},
		{name: "no poll"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt := autoTestRouter(t, tc.obs)
			var observations []ipamObsInput
			if tc.obs != nil {
				observations = []ipamObsInput{{DeviceID: "r1", Name: "router", Obs: *tc.obs}}
			}
			got, fresh := findAutoCandidates(rt, observations, tc.managed, now)
			if fresh != tc.fresh {
				t.Fatalf("fresh = %v", fresh)
			}
			if tc.wantIP == "" {
				if len(got) != 0 {
					t.Fatalf("candidates = %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].IP != tc.wantIP || got[0].LeaseHeld != tc.leaseHeld || got[0].Ambiguous != tc.ambiguous {
				t.Fatalf("candidates = %+v", got)
			}
		})
	}
	// A neighbour seen only by an access point still counts, and the AP's own poll must be recent.
	rt := autoTestRouter(t, autoObs(now, nil))
	ap := ipamObsInput{DeviceID: "ap", Name: "ap", Obs: *autoObs(now, nil, ipamNeighbour{MAC: autoFixedMAC, IP: autoFixedIP})}
	if got, _ := findAutoCandidates(rt, []ipamObsInput{{DeviceID: "r1", Obs: *rt.Obs}, ap}, nil, now); len(got) != 1 {
		t.Fatalf("AP-seen candidate: %+v", got)
	}
	ap.Obs.ObservedAt = now.Add(-time.Hour)
	if got, _ := findAutoCandidates(rt, []ipamObsInput{{DeviceID: "r1", Obs: *rt.Obs}, ap}, nil, now); len(got) != 0 {
		t.Fatalf("stale AP data used: %+v", got)
	}
}

func autoPoolConfig(t *testing.T, start, limit string, ignore bool) (uciConfig, []dhcpPoolSection) {
	t.Helper()
	cfg := uciConfig{"network.lan": "interface", "network.lan.proto": "static", "network.lan.ipaddr": "192.168.1.1", "network.lan.netmask": "255.255.255.0"}
	p := dhcpPoolSection{Section: "lan", Interface: "lan", Ignore: ignore}
	s, _ := parseUCIInt(start, defaultPoolStart)
	l, _ := parseUCIInt(limit, defaultPoolLimit)
	p.Start, p.Limit = s, l
	pools := []dhcpPoolSection{p}
	addDHCPPoolsToConfig(cfg, pools)
	return cfg, pools
}

func TestPlanPoolExclusion(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		start, limit string
		ip           string
		wantStart    int
		wantLimit    int
		refuse       string
	}{
		{name: "low edge", start: "100", limit: "50", ip: "192.168.1.100", wantStart: 101, wantLimit: 49},
		{name: "high edge", start: "100", limit: "50", ip: "192.168.1.149", wantStart: 100, wantLimit: 49},
		{name: "defaults, low edge", ip: "192.168.1.100", wantStart: 101, wantLimit: 149},
		{name: "clamped pool, high edge", start: "200", limit: "100", ip: "192.168.1.254", wantStart: 200, wantLimit: 54},
		{name: "middle splits the pool", start: "100", limit: "50", ip: "192.168.1.120", refuse: "middle"},
		{name: "outside the pool", start: "100", limit: "50", ip: "192.168.1.60", refuse: "not inside"},
		{name: "pool would be too small", start: "100", limit: "16", ip: "192.168.1.100", refuse: "too small"},
		{name: "single address pool", start: "100", limit: "1", ip: "192.168.1.100", refuse: "single"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, pools := autoPoolConfig(t, tc.start, tc.limit, false)
			plan, reason := planPoolExclusion(cfg, pools, net.ParseIP(tc.ip))
			if tc.refuse != "" {
				if !strings.Contains(reason, tc.refuse) || plan.Pool != nil {
					t.Fatalf("reason %q plan %+v", reason, plan.Pool)
				}
				return
			}
			if reason != "" || plan.Pool == nil || plan.Op != reservationOpPool {
				t.Fatalf("reason %q plan %+v", reason, plan)
			}
			if plan.Pool.New.Start != tc.wantStart || plan.Pool.New.Limit != tc.wantLimit || plan.Pool.Section != "lan" || plan.Pool.CIDR != "192.168.1.0/24" {
				t.Fatalf("pool change = %+v", *plan.Pool)
			}
			// The new pool must be exactly the old one minus the address.
			ncfg, npools := autoPoolConfig(t, "", "", false)
			npools[0].dhcpPoolValues = plan.Pool.New
			addDHCPPoolsToConfig(ncfg, npools)
			s := ipamSubnets(ncfg)[0]
			ip, _ := ip4Uint(net.ParseIP(tc.ip))
			if ip >= s.poolLo && ip <= s.poolHi {
				t.Fatalf("address is still in the pool %s-%s", s.PoolStart, s.PoolEnd)
			}
		})
	}
	cfg, pools := autoPoolConfig(t, "100", "50", true)
	if _, reason := planPoolExclusion(cfg, pools, net.ParseIP("192.168.1.100")); reason == "" {
		t.Fatal("an ignored pool was edited")
	}
}

func TestUndoPlanFor(t *testing.T) {
	t.Parallel()
	st := reservationStored{Op: reservationOpAdd, Section: "om_0011223344"}
	sec := reservationSecret{New: &dhcpHostValues{IP: autoFixedIP, MACs: []string{autoFixedMAC}}}
	plan, ok := undoPlanFor(st, sec)
	if !ok || plan.Op != reservationOpRemove || plan.Section != "om_0011223344" || plan.Old == nil || plan.Old.IP != autoFixedIP {
		t.Fatalf("add undo = %+v %v", plan, ok)
	}
	pool := &dhcpPoolChange{Section: "lan", Interface: "lan", CIDR: "192.168.1.0/24", IP: "192.168.1.100",
		Old: dhcpPoolValues{Start: 100, Limit: 50}, New: dhcpPoolValues{Start: 101, Limit: 49}}
	plan, ok = undoPlanFor(reservationStored{Op: reservationOpPool, Pool: pool}, reservationSecret{})
	if !ok || plan.Pool.Old != pool.New || plan.Pool.New != pool.Old || *pool != (dhcpPoolChange{Section: "lan", Interface: "lan", CIDR: "192.168.1.0/24", IP: "192.168.1.100",
		Old: dhcpPoolValues{Start: 100, Limit: 50}, New: dhcpPoolValues{Start: 101, Limit: 49}}) {
		t.Fatalf("pool undo = %+v", plan.Pool)
	}
	if _, ok := undoPlanFor(reservationStored{Op: reservationOpEdit}, reservationSecret{}); ok {
		t.Fatal("an edit has no automatic undo")
	}
}

func newPoolFakeRouter() *fakeRouter {
	f := newFakeRouter()
	f.pools = map[string]map[string]any{"lan": {".type": "dhcp", "interface": "lan", "start": "100", "limit": "50"}}
	return f
}

func TestPoolChangeOverSSH(t *testing.T) {
	t.Parallel()
	fastApplyTiming(t)
	deps := func(f *fakeRouter) reservationDeps {
		return reservationDeps{open: startFakeRouterSSH(t, f), snapshot: func(bool) string { return "" }}
	}
	plan := func() reservationPlan {
		cfg, pools := autoPoolConfig(t, "100", "50", false)
		p, reason := planPoolExclusion(cfg, pools, net.ParseIP("192.168.1.100"))
		if reason != "" {
			t.Fatal(reason)
		}
		return p
	}

	f := newPoolFakeRouter()
	if outcome, detail := runReservationOnDevice(deps(f), reservationRunKey, plan(), ""); outcome != "applied" || !f.confirmed {
		t.Fatalf("%s %s", outcome, detail)
	}
	if got := f.params["uci set"]; got != `{"config":"dhcp","section":"lan","ubus_rpc_session":"sess1","values":{"limit":"49","start":"101"}}` {
		t.Fatalf("uci set params = %s", got)
	}
	if got := f.params["session grant"]; strings.Contains(got, "network") {
		t.Fatalf("grant = %s", got)
	}
	if f.pools["lan"]["start"] != "101" || f.pools["lan"]["limit"] != "49" {
		t.Fatalf("pool = %+v", f.pools["lan"])
	}
	// The undo restores the exact effective values.
	p := plan()
	p.Pool.Old, p.Pool.New = p.Pool.New, p.Pool.Old
	f.confirmed = false
	if outcome, detail := runReservationOnDevice(deps(f), reservationRunKey, p, ""); outcome != "applied" || f.pools["lan"]["start"] != "100" || f.pools["lan"]["limit"] != "50" {
		t.Fatalf("restore: %s %s %+v", outcome, detail, f.pools["lan"])
	}

	// A read-back that does not match rolls back.
	f = newPoolFakeRouter()
	f.lieAfterApply = true
	outcome, detail := runReservationOnDevice(deps(f), reservationRunKey, plan(), "")
	if outcome != "rolled_back" || f.confirmed || !f.rolledBack || !strings.Contains(detail, "did not read back") {
		t.Fatalf("%s %s", outcome, detail)
	}

	// A pool edited by hand since the preview is stale: nothing is staged.
	f = newPoolFakeRouter()
	f.pools["lan"]["limit"] = "60"
	outcome, detail = runReservationOnDevice(deps(f), reservationRunKey, plan(), "")
	if outcome != "failed" || !strings.Contains(detail, "changed since the preview") {
		t.Fatalf("%s %s", outcome, detail)
	}
	for _, c := range f.calls {
		if c != "uci get" {
			t.Fatalf("staged despite staleness: %v", f.calls)
		}
	}

	// A second dhcp section that now serves the same interface makes the pool ambiguous.
	f = newPoolFakeRouter()
	f.pools["other"] = map[string]any{".type": "dhcp", "interface": "lan", "start": "10", "limit": "20"}
	if outcome, detail = runReservationOnDevice(deps(f), reservationRunKey, plan(), ""); outcome != "failed" || !strings.Contains(detail, "changed since the preview") {
		t.Fatalf("%s %s", outcome, detail)
	}
	for _, c := range f.calls {
		if c != "uci get" {
			t.Fatalf("staged despite an ambiguous pool: %v", f.calls)
		}
	}

	// A re-addressed LAN stops it too.
	f = newPoolFakeRouter()
	f.ifaces["lan"]["ipaddr"] = "10.0.0.1"
	if outcome, detail = runReservationOnDevice(deps(f), reservationRunKey, plan(), ""); outcome != "failed" || detail != reservationLANChangedDetail {
		t.Fatalf("%s %s", outcome, detail)
	}
}

// A pool OpenManage cannot compute exactly is never edited: a netmask option moves the
// dnsmasq range off the interface subnet, an unreadable start or limit has no known effect,
// and two dhcp sections for one interface leave it unclear which one dnsmasq uses.
func TestPlanPoolExclusionRefusesUnusualPools(t *testing.T) {
	t.Parallel()
	out := `{"values":{"lan":{".type":"dhcp","interface":"lan","start":"100","limit":"50","netmask":"255.255.255.128"},` +
		`"guest":{".type":"dhcp","interface":"guest","start":"x1","limit":"50"},"iot":{".type":"dhcp","interface":"iot","start":"100","limit":"50"}}}`
	pools, err := parseDHCPPools(out)
	if err != nil {
		t.Fatal(err)
	}
	odd := map[string]bool{}
	for _, p := range pools {
		odd[p.Section] = p.Odd
	}
	if !odd["lan"] || !odd["guest"] || odd["iot"] {
		t.Fatalf("odd = %v", odd)
	}
	cfg, base := autoPoolConfig(t, "100", "50", false)
	withMask := []dhcpPoolSection{base[0]}
	withMask[0].Odd = true
	if _, reason := planPoolExclusion(cfg, withMask, net.ParseIP("192.168.1.100")); !strings.Contains(reason, "usual form") {
		t.Fatalf("netmask pool: %q", reason)
	}
	dup := []dhcpPoolSection{base[0], {Section: "lan2", Interface: "lan", dhcpPoolValues: dhcpPoolValues{Start: 100, Limit: 50}}}
	if _, reason := planPoolExclusion(cfg, dup, net.ParseIP("192.168.1.100")); !strings.Contains(reason, "usual form") {
		t.Fatalf("duplicate sections: %q", reason)
	}
}

func TestOtherDHCPHostsFresh(t *testing.T) {
	t.Parallel()
	now := time.Now()
	self := ipamRouterInput{DeviceID: "r1"} // its own freshness is checked by findAutoCandidates
	other := ipamRouterInput{DeviceID: "r2", Obs: autoObs(now, nil)}
	if !otherDHCPHostsFresh([]ipamRouterInput{self, other}, "r1", now) {
		t.Fatal("fresh second host refused")
	}
	other.Obs = autoObs(now.Add(-time.Hour), nil)
	if otherDHCPHostsFresh([]ipamRouterInput{self, other}, "r1", now) {
		t.Fatal("stale second host accepted")
	}
	other.Obs = nil
	if otherDHCPHostsFresh([]ipamRouterInput{self, other}, "r1", now) {
		t.Fatal("unpolled second host accepted")
	}
}

func TestAutomaticIPAMRequiresCompleteClientObservations(t *testing.T) {
	t.Parallel()
	short := []ipamObsInput{{Obs: ipamObservation{
		Leases: make([]ipamLease, ipamObsMax-1),
		Neigh:  make([]ipamNeighbour, ipamObsMax-1),
	}}}
	if !autoObservationsComplete(short) {
		t.Fatal("complete cached observations should be accepted")
	}
	truncatedNeighbor := []ipamObsInput{{Obs: ipamObservation{
		Neigh: make([]ipamNeighbour, ipamObsMax),
	}}}
	if autoObservationsComplete(truncatedNeighbor) {
		t.Fatal("a neighbour list at the cap must block automatic IPAM changes")
	}
	truncatedLease := []ipamObsInput{{Obs: ipamObservation{
		Leases: make([]ipamLease, ipamObsMax),
	}}}
	if autoObservationsComplete(truncatedLease) {
		t.Fatal("a lease list at the cap must block automatic IPAM changes")
	}

	shortPoll := "##leases\naa host\n##leaseips\naa 192.168.1.10\n##neigh\naa 192.168.1.11\n"
	if !autoPollComplete(shortPoll) {
		t.Fatal("a complete fresh poll should be accepted")
	}
	truncatedPoll := "##leaseips\naa 192.168.1.10\n##neigh\n" +
		strings.Repeat("aa:bb:cc:00:00:01 192.168.1.11\n", ipamObsMax)
	if autoPollComplete(truncatedPoll) {
		t.Fatal("a neighbour list at the cap must block automatic IPAM changes")
	}
}

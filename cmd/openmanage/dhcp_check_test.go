package main

import (
	"strings"
	"testing"
	"time"
)

const checkCfg = `package network
config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'
package dhcp
config dhcp 'lan'
	option interface 'lan'
	option start '100'
	option limit '50'
config host 'h_ok'
	option name 'printer'
	option mac 'aa:bb:cc:00:00:01'
	option ip '192.168.1.20'
config host 'h_noname'
	option mac 'aa:bb:cc:00:00:02'
	option ip '192.168.1.21'
config host 'h_noname2'
	option mac 'aa:bb:cc:00:00:03'
	option ip '192.168.1.22'
config host 'h_dup1'
	option name 'Cam'
	option mac 'aa:bb:cc:00:00:04'
	option ip '192.168.1.23'
config host 'h_dup2'
	option name 'cam'
	option mac 'aa:bb:cc:00:00:05'
	option ip '192.168.1.24'
config host 'h_ipa'
	option name 'a'
	option mac 'aa:bb:cc:00:00:06'
	option ip '192.168.1.30'
config host 'h_ipb'
	option name 'b'
	option mac 'aa:bb:cc:00:00:07'
	option ip '192.168.1.30'
config host 'h_out'
	option name 'far'
	option mac 'aa:bb:cc:00:00:08'
	option ip '10.9.9.9'
config host 'h_pool'
	option name 'nas'
	option mac 'aa:bb:cc:00:00:09'
	option ip '192.168.1.120'
config host 'h_srv'
	option name 'srv'
	option mac 'aa:bb:cc:00:00:0a'
	option ip '192.168.1.60'
config host 'h_old'
	option name 'oldphone'
	option mac 'aa:bb:cc:00:00:0b'
	option ip '192.168.1.70'
config host 'h_young'
	option name 'newphone'
	option mac 'aa:bb:cc:00:00:0c'
	option ip '192.168.1.71'
`

// seenAll marks every test device as seen yesterday except the one that is long gone.
func seenAll(key []byte, now time.Time) map[string]time.Time {
	m := map[string]time.Time{}
	for _, d := range []string{"01", "02", "03", "04", "05", "06", "07", "08", "09", "0a", "0c"} {
		m[macSeenKey(key, "aa:bb:cc:00:00:"+d)] = now.Add(-24 * time.Hour)
	}
	m[macSeenKey(key, "aa:bb:cc:00:00:0b")] = now.Add(-100 * 24 * time.Hour)
	return m
}

func checkInput(t *testing.T) dhcpCheckInput {
	t.Helper()
	now := time.Now()
	key := []byte("0123456789abcdef0123456789abcdef")
	cfg := mustCfg(t, checkCfg)
	obs := ipamObservation{ObservedAt: now, Leases: []ipamLease{
		{MAC: "aa:bb:cc:00:00:02", IP: "192.168.1.21", Hostname: "tv"},
		{MAC: "aa:bb:cc:00:00:03", IP: "192.168.1.22", Hostname: "printer"}, // name taken
	}}
	rt := ipamRouterInput{DeviceID: "r1", Name: "main", Cfg: cfg, Obs: &obs}
	v := buildIPAMView(ipamInputs{Routers: []ipamRouterInput{rt}, Observations: []ipamObsInput{{DeviceID: "r1", Name: "main", Obs: obs}},
		Managed: []ipamManagedInput{{DeviceID: "r1", Name: "main", Address: "192.168.1.1"}}})
	lo, hi, msg := validatePlanRole("servers", "192.168.1.50", "192.168.1.55", routerSubnets(v, "r1"))
	if msg != "" {
		t.Fatal(msg)
	}
	tracked := now.Add(-90 * 24 * time.Hour)
	return dhcpCheckInput{Router: rt, View: v, Key: key, Now: now, StaleDays: 60, TrackedAt: &tracked,
		Roles:     []planRole{{Name: "servers", Start: "192.168.1.50", End: "192.168.1.55", lo: lo, hi: hi}},
		Tags:      map[string]string{planTagDigest(key, "r1", "aa:bb:cc:00:00:0a"): "servers"},
		Seen:      seenAll(key, now),
		Live:      map[string]bool{"aa:bb:cc:00:00:01": true},
		Hostnames: map[string]string{"aa:bb:cc:00:00:02": "tv", "aa:bb:cc:00:00:03": "printer"}}
}

func cardsByIP(cards []dhcpCheckCard) map[string][]dhcpCheckCard {
	m := map[string][]dhcpCheckCard{}
	for _, c := range cards {
		m[c.IP] = append(m[c.IP], c)
	}
	return m
}

func TestDHCPCheckCards(t *testing.T) {
	t.Parallel()
	in := checkInput(t)
	cards := buildDHCPCheck(in)
	by := cardsByIP(cards)
	one := func(ip, kind string) dhcpCheckCard {
		t.Helper()
		if len(by[ip]) != 1 || by[ip][0].Kind != kind {
			t.Fatalf("%s: want one %s card, got %+v", ip, kind, by[ip])
		}
		return by[ip][0]
	}
	if len(by["192.168.1.20"]) != 0 {
		t.Errorf("healthy reservation flagged: %+v", by["192.168.1.20"])
	}
	c := one("192.168.1.21", checkNoName)
	if c.Key != "h_noname" {
		t.Errorf("card key = %q, want the UCI section id", c.Key)
	}
	if f := c.Fixes[0]; f.Name != "tv" || f.NeedsName || f.Op != "edit" || f.Section != "h_noname" || f.IP != "192.168.1.21" {
		t.Errorf("no_name fix: %+v", f)
	}
	if f := one("192.168.1.22", checkNoName).Fixes[0]; !f.NeedsName || f.Name != "" {
		t.Errorf("a taken hostname must not be suggested: %+v", f)
	}
	if f := one("192.168.1.24", checkDuplicateName).Fixes[0]; f.Name != "cam-24" || f.Section != "h_dup2" {
		t.Errorf("duplicate_name fix: %+v", f)
	}
	dup := one("192.168.1.30", checkDuplicateIP)
	if len(dup.Fixes) != 2 || dup.Fixes[0].Op != "remove" {
		t.Errorf("duplicate_ip fixes: %+v", dup.Fixes)
	}
	if dup.Key != "h_ipa,h_ipb" {
		t.Errorf("duplicate_ip key = %q, want the whole sorted fix set", dup.Key)
	}
	if f := one("10.9.9.9", checkOutsideLAN).Fixes[0]; f.Op != "remove" || f.Section != "h_out" {
		t.Errorf("outside_lan fix: %+v", f)
	}
	pool := one("192.168.1.120", checkInPool)
	if f := pool.Fixes[0]; f.Op != "edit" || f.Section != "h_pool" || f.Name != "nas" || ipSortKey(f.IP) >= ipSortKey("192.168.1.100") && ipSortKey(f.IP) <= ipSortKey("192.168.1.149") {
		t.Errorf("in_pool fix must leave the pool: %+v", f)
	}
	rm := one("192.168.1.60", checkRoleMismatch)
	if f := rm.Fixes[0]; f.IP != "192.168.1.50" || f.Section != "h_srv" {
		t.Errorf("role_mismatch fix: %+v", f)
	}
	one("192.168.1.70", checkStale)
	if len(by["192.168.1.71"]) != 0 {
		t.Errorf("recently seen device flagged stale")
	}
	for _, c := range cards {
		for _, f := range c.Fixes {
			if strings.Contains(f.Label, "aa:bb") {
				t.Errorf("card leaks a MAC: %+v", c)
			}
		}
	}
}

// Cards with overlapping fix sets ({A,B}, {A}, {B}) must get distinct keys, so each is its own
// queue item and Skip choice. Three separate checks produce exactly those fix sets.
func TestBuildDHCPCheckCardKeysUseWholeFixSet(t *testing.T) {
	t.Parallel()
	build := func(hosts string) []dhcpCheckCard {
		t.Helper()
		cfg := mustCfg(t, `package dhcp
`+hosts)
		return buildDHCPCheck(dhcpCheckInput{Router: ipamRouterInput{DeviceID: "r1", Cfg: cfg}, Now: time.Now()})
	}
	two := build(`config host 'A'
	option ip '192.168.1.30'
config host 'B'
	option ip '192.168.1.30'
`)
	if len(two) != 1 || two[0].Kind != checkDuplicateIP {
		t.Fatalf("duplicate address cards = %+v", two)
	}
	a := build(`config host 'A'
	option ip '192.168.1.31'
`)
	b := build(`config host 'B'
	option ip '192.168.1.32'
`)
	if len(a) != 1 || len(b) != 1 {
		t.Fatalf("single cards = %+v / %+v", a, b)
	}
	keys := []string{two[0].Key, a[0].Key, b[0].Key}
	want := []string{"A,B", "A", "B"}
	seen := map[string]bool{}
	for i, k := range keys {
		if k != want[i] {
			t.Errorf("card key %d = %q, want %q", i, k, want[i])
		}
		if seen[k] {
			t.Errorf("overlapping fix sets shared key %q", k)
		}
		seen[k] = true
	}
}

func TestDHCPCheckStaleNeedsHistory(t *testing.T) {
	t.Parallel()
	in := checkInput(t)
	young := in.Now.Add(-3 * 24 * time.Hour)
	in.TrackedAt = &young // tracking began 3 days ago: absence proves nothing
	in.Seen = map[string]time.Time{}
	for _, c := range buildDHCPCheck(in) {
		if c.Kind == checkStale {
			t.Fatalf("stale card with only 3 days of history: %+v", c)
		}
	}
	in = checkInput(t)
	in.StaleDays = 0
	for _, c := range buildDHCPCheck(in) {
		if c.Kind == checkStale {
			t.Fatalf("stale card although the check is off: %+v", c)
		}
	}
	in = checkInput(t)
	in.Live = map[string]bool{"aa:bb:cc:00:00:0b": true}
	for _, c := range buildDHCPCheck(in) {
		if c.Kind == checkStale && c.IP == "192.168.1.70" {
			t.Fatalf("a device live right now is not stale: %+v", c)
		}
	}
}

func TestDHCPCheckProposalsDoNotCollide(t *testing.T) {
	t.Parallel()
	in := checkInput(t)
	seen := map[string]bool{}
	for _, c := range buildDHCPCheck(in) {
		for _, f := range c.Fixes {
			if f.Op == "edit" && f.IP != "" && (c.Kind == checkInPool || c.Kind == checkRoleMismatch) {
				if seen[f.IP] {
					t.Fatalf("two fixes propose %s", f.IP)
				}
				seen[f.IP] = true
			}
		}
	}
}

func TestDHCPCheckDuplicateMACThreeWay(t *testing.T) {
	t.Parallel()
	cfg := "package network\nconfig interface 'lan'\n\toption proto 'static'\n\toption ipaddr '192.168.1.1'\n\toption netmask '255.255.255.0'\npackage dhcp\n" +
		"config host 'a'\n\toption name 'a'\n\toption mac 'aa:bb:cc:00:00:01'\n\toption ip '192.168.1.30'\n" +
		"config host 'b'\n\toption name 'b'\n\toption mac 'aa:bb:cc:00:00:01'\n\toption ip '192.168.1.30'\n" +
		"config host 'c'\n\toption name 'c'\n\toption mac 'aa:bb:cc:00:00:01'\n\toption ip '192.168.1.31'\n"
	rt := ipamRouterInput{DeviceID: "r1", Name: "main", Cfg: mustCfg(t, cfg)}
	v := buildIPAMView(ipamInputs{Routers: []ipamRouterInput{rt}})
	cards := buildDHCPCheck(dhcpCheckInput{Router: rt, View: v, Now: time.Now()})
	kinds := map[string]int{}
	for _, c := range cards {
		kinds[c.Kind]++
	}
	if kinds[checkDuplicateIP] != 1 || kinds[checkDuplicateMAC] != 1 {
		t.Fatalf("want one duplicate_ip and one duplicate_mac card, got %v", kinds)
	}
}

func TestAnonymousFixesAreNamedByValues(t *testing.T) {
	t.Parallel()
	res := []ipamReservation{
		{Section: "@host[0]", Name: "pcA", MACs: []string{"aa:bb:cc:00:00:01"}, IP: "192.168.2.50"},
		{Section: "om_1", Name: "pcB", MACs: []string{"aa:bb:cc:00:00:02"}, IP: "192.168.2.51"},
	}
	cards := []dhcpCheckCard{{Fixes: []dhcpCheckFix{
		{Op: reservationOpRemove, Section: "@host[0]"},
		{Op: reservationOpRemove, Section: "om_1"},
	}}}
	targetAnonymousFixes(cards, res)
	a, b := cards[0].Fixes[0], cards[0].Fixes[1]
	if a.Section != "" || a.TargetIP != "192.168.2.50" || a.TargetMAC != "aa:bb:cc:00:00:01" || a.TargetName != "pcA" {
		t.Fatalf("anonymous fix = %+v", a)
	}
	if b.Section != "om_1" || b.TargetIP != "" {
		t.Fatalf("named fix changed: %+v", b)
	}
}

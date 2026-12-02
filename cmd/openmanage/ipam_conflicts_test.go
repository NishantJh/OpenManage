package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const conflictCfg = `package network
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
config host
	option name 'twin1'
	option mac 'aa:bb:cc:00:00:0c'
	option ip '192.168.1.30'
config host
	option name 'twin2'
	option mac 'aa:bb:cc:00:00:0c'
	option ip '192.168.1.31'
config host
	option name 'inpool'
	option mac 'aa:bb:cc:00:00:0d'
	option ip '192.168.1.120'
config host
	option name 'dual'
	list mac 'aa:bb:cc:00:00:21'
	list mac 'aa:bb:cc:00:00:22'
	option ip '192.168.1.40'
`

func conflictView(t *testing.T, cfgText string, obs ipamObservation, extra ...ipamObsInput) ipamView {
	t.Helper()
	cfg := mustCfg(t, cfgText)
	return buildIPAMView(ipamInputs{
		Routers:      []ipamRouterInput{{DeviceID: "r1", Name: "main", Cfg: cfg, Obs: &obs}},
		Observations: append([]ipamObsInput{{DeviceID: "r1", Name: "main", Obs: obs}}, extra...),
		Managed: []ipamManagedInput{{DeviceID: "r1", Name: "main", Address: "192.168.1.1"},
			{DeviceID: "a1", Name: "ap-1", Address: "192.168.1.200"}},
	})
}

func conflictsByKind(v ipamView) map[string][]ipamConflict {
	m := map[string][]ipamConflict{}
	for _, c := range v.Conflicts {
		m[c.Kind] = append(m[c.Kind], c)
	}
	return m
}

func TestIPAMCorrectReservationHasNoConflict(t *testing.T) {
	t.Parallel()
	v := conflictView(t, conflictCfg, ipamObservation{ObservedAt: time.Now(),
		Leases: []ipamLease{{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.20", Hostname: "printer"},
			{MAC: "aa:bb:cc:00:00:22", IP: "192.168.1.40", Hostname: "dual"}},
		Neigh: []ipamNeighbour{{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.20"}, {MAC: "aa:bb:cc:00:00:22", IP: "192.168.1.40"}}})
	for _, c := range v.Conflicts {
		if c.IP == "192.168.1.20" || c.IP == "192.168.1.40" {
			t.Fatalf("false positive for a correct reservation: %+v", c)
		}
	}
	for _, a := range v.Addresses {
		if a.FixedIP {
			t.Fatalf("unexpected fixed_ip: %+v", a)
		}
	}
}

func TestIPAMConflictKinds(t *testing.T) {
	t.Parallel()
	now := time.Now()
	obs := ipamObservation{ObservedAt: now,
		Leases: []ipamLease{
			{MAC: "aa:bb:cc:00:00:0a", IP: "192.168.1.110", Hostname: "Dup"},
			{MAC: "aa:bb:cc:00:00:0e", IP: "192.168.1.111", Hostname: "moved"},
			{MAC: "aa:bb:cc:00:00:0f", IP: "192.168.1.112", Hostname: "dup"},
			{MAC: "aa:bb:cc:00:00:0d", IP: "192.168.1.120", Hostname: "inpool"},
		},
		Neigh: []ipamNeighbour{
			{MAC: "aa:bb:cc:00:00:0b", IP: "192.168.1.110"}, // second MAC on a leased address
			{MAC: "aa:bb:cc:00:00:0e", IP: "192.168.1.60"},  // has a lease elsewhere: unrecorded
			{MAC: "aa:bb:cc:00:00:30", IP: "192.168.1.130"}, // fixed, inside the pool
			{MAC: "aa:bb:cc:00:00:31", IP: "192.168.1.70"},  // fixed, outside the pool
			{MAC: "aa:bb:cc:00:00:99", IP: "192.168.1.200"}, // managed AP: ignored
			{MAC: "aa:bb:cc:00:00:98", IP: "192.168.1.1"},   // router itself: ignored
		}}
	ap := ipamObsInput{DeviceID: "a1", Name: "ap-1", Obs: ipamObservation{ObservedAt: now,
		Neigh: []ipamNeighbour{{MAC: "aa:bb:cc:00:00:40", IP: "10.5.5.5"}}}}
	v := conflictView(t, conflictCfg, obs, ap)
	by := conflictsByKind(v)

	one := func(kind, ip, sev string) ipamConflict {
		t.Helper()
		for _, c := range by[kind] {
			if c.IP == ip {
				if c.Severity != sev {
					t.Errorf("%s %s severity = %s, want %s", kind, ip, c.Severity, sev)
				}
				return c
			}
		}
		t.Errorf("missing %s for %s in %+v", kind, ip, v.Conflicts)
		return ipamConflict{}
	}
	if c := one(conflictIPMultipleMACs, "192.168.1.110", "problem"); len(c.MACHints) != 2 {
		t.Errorf("ip_multiple_macs hints: %+v", c)
	}
	if c := one(conflictMACMultipleRes, "192.168.1.30", "problem"); len(c.MACHints) != 1 || !strings.Contains(c.Message, "192.168.1.31") {
		t.Errorf("mac_multiple_reservations: %+v", c)
	}
	if len(by["reservation_in_pool"]) != 0 {
		t.Errorf("in-pool reservations must not be flagged: %+v", by["reservation_in_pool"])
	}
	one(conflictUnrecordedClient, "192.168.1.60", "note")
	one(conflictFixedIPInPool, "192.168.1.130", "note")
	one(conflictOutsideSubnets, "10.5.5.5", "note")
	if c := one(conflictDuplicateHostname, "192.168.1.110", "warning"); !strings.Contains(c.Message, "192.168.1.112") || len(c.IPs) != 2 {
		t.Errorf("duplicate_hostname: %+v", c)
	}
	// Fixed outside the pool: flagged on the row, no conflict and no unrecorded note.
	for _, c := range v.Conflicts {
		if c.IP == "192.168.1.70" || c.IP == "192.168.1.200" || c.IP == "192.168.1.1" {
			t.Errorf("unexpected conflict: %+v", c)
		}
		if c.IP == "192.168.1.130" && c.Kind == conflictUnrecordedClient {
			t.Errorf("double-reported fixed address: %+v", c)
		}
	}
	fixed := map[string]bool{}
	for _, a := range v.Addresses {
		fixed[a.IP] = a.FixedIP
	}
	if !fixed["192.168.1.70"] || !fixed["192.168.1.130"] || fixed["192.168.1.60"] || fixed["192.168.1.200"] || fixed["192.168.1.1"] {
		t.Errorf("fixed_ip flags: %v", fixed)
	}
	rank := map[string]int{"problem": 0, "warning": 1, "note": 2}
	for i := 1; i < len(v.Conflicts); i++ {
		if rank[v.Conflicts[i-1].Severity] > rank[v.Conflicts[i].Severity] {
			t.Fatalf("conflicts not ordered by severity: %+v", v.Conflicts)
		}
	}
}

func TestIPAMFixedIPNeedsPolledDHCPHost(t *testing.T) {
	t.Parallel()
	cfg := mustCfg(t, conflictCfg)
	v := buildIPAMView(ipamInputs{
		Routers: []ipamRouterInput{{DeviceID: "r1", Name: "main", Cfg: cfg}}, // never polled
		Observations: []ipamObsInput{{DeviceID: "a1", Name: "ap-1", Obs: ipamObservation{ObservedAt: time.Now(),
			Neigh: []ipamNeighbour{{MAC: "aa:bb:cc:00:00:30", IP: "192.168.1.130"}}}}},
	})
	for _, a := range v.Addresses {
		if a.FixedIP {
			t.Fatalf("fixed_ip without lease data from the DHCP host: %+v", a)
		}
	}
	for _, c := range v.Conflicts {
		if c.Kind == conflictFixedIPInPool || c.Kind == conflictUnrecordedClient {
			t.Fatalf("unexpected %+v", c)
		}
	}
}

func TestIPAMConflictsLeakNothingToReadonly(t *testing.T) {
	t.Parallel()
	obs := ipamObservation{ObservedAt: time.Now(),
		Leases: []ipamLease{{MAC: "aa:bb:cc:dd:ee:01", IP: "192.168.1.110", Hostname: "SecretHost"}, {MAC: "aa:bb:cc:dd:ee:02", IP: "192.168.1.111", Hostname: "secrethost"}},
		Neigh:  []ipamNeighbour{{MAC: "aa:bb:cc:dd:ee:03", IP: "192.168.1.110"}}}
	v := conflictView(t, conflictCfg, obs)
	if len(conflictsByKind(v)[conflictDuplicateHostname]) != 1 {
		t.Fatalf("expected duplicate hostname conflict: %+v", v.Conflicts)
	}
	for _, role := range []string{"admin", "readonly"} {
		b, err := json.Marshal(ipamForRole(v, role))
		if err != nil {
			t.Fatal(err)
		}
		s := strings.ToLower(string(b))
		// Full MACs go to administrators only (the reservation form shows them).
		if full := strings.Contains(s, "ee:01") || strings.Contains(s, "ee:02") || strings.Contains(s, "ee:03"); full != (role == "admin") {
			t.Errorf("%s: full MAC in JSON = %v", role, full)
		}
		if role == "readonly" {
			// Every client-supplied or reserved name that can be displayed on a row.
			for _, h := range []string{"secrethost", "printer", "twin1", "twin2", "inpool", "dual"} {
				if strings.Contains(s, h) {
					t.Errorf("readonly JSON contains hostname %q: %s", h, b)
				}
			}
		}
	}
}

func freeView(t *testing.T) ipamView {
	t.Helper()
	// /24 with pool .10-.19, router .1, managed .2, reservation .3, neighbour .20.
	cfg := mustCfg(t, `package network
config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.1/24'
package dhcp
config dhcp 'lan'
	option interface 'lan'
	option start '10'
	option limit '10'
config host
	option name 'a'
	option mac 'aa:bb:cc:00:00:01'
	option ip '192.168.1.3'
`)
	obs := ipamObservation{ObservedAt: time.Now(), Neigh: []ipamNeighbour{{MAC: "aa:bb:cc:00:00:02", IP: "192.168.1.20"}}}
	return buildIPAMView(ipamInputs{
		Routers:      []ipamRouterInput{{DeviceID: "r1", Name: "main", Cfg: cfg, Obs: &obs}},
		Observations: []ipamObsInput{{DeviceID: "r1", Name: "main", Obs: obs}},
		Managed:      []ipamManagedInput{{DeviceID: "a1", Name: "ap", Address: "192.168.1.2"}},
	})
}

func TestIPAMFreeAddress(t *testing.T) {
	t.Parallel()
	v := freeView(t)
	cases := []struct{ from, to, want, reason string }{
		{"", "", "192.168.1.4", ""},                              // skips network, router, managed, reservation
		{"192.168.1.10", "", "192.168.1.21", ""},                 // starts in the pool, jumps past it and the used .20
		{"192.168.1.5", "192.168.1.9", "192.168.1.5", ""},        // respects from
		{"192.168.1.1", "192.168.1.3", "", ipamFreeReasonFull},   // respects to
		{"192.168.1.10", "192.168.1.19", "", ipamFreeReasonFull}, // only the pool
		{"192.168.1.250", "192.168.1.254", "192.168.1.250", ""},
	}
	for _, c := range cases {
		ip, reason, errMsg := ipamFreeAddress(v, "192.168.1.0/24", c.from, c.to)
		if errMsg != "" || ip != c.want || reason != c.reason {
			t.Errorf("%q..%q: got %q %q %q, want %q %q", c.from, c.to, ip, reason, errMsg, c.want, c.reason)
		}
	}
	// The broadcast address is never offered.
	if ip, _, _ := ipamFreeAddress(v, "192.168.1.0/24", "192.168.1.255", ""); ip != "" {
		t.Errorf("broadcast offered: %q", ip)
	}
	bad := []struct{ cidr, from, to string }{
		{"10.0.0.0/24", "", ""},
		{"192.168.1.0/24", "192.168.1.9", "192.168.1.5"},
		{"192.168.1.0/24", "192.168.2.5", ""},
		{"192.168.1.0/24", "", "10.1.1.1"},
		{"192.168.1.0/24", "nonsense", ""},
		{"192.168.1.0/24", "::1", ""},
	}
	for _, c := range bad {
		if ip, _, errMsg := ipamFreeAddress(v, c.cidr, c.from, c.to); errMsg == "" || ip != "" {
			t.Errorf("%+v should be rejected, got %q", c, ip)
		}
	}
}

func TestIPAMFreeAddressFullAndLarge(t *testing.T) {
	t.Parallel()
	// A /30 with the router on .1 and a managed device on .2 is full.
	cfg := mustCfg(t, "package network\nconfig interface 'lan'\n\toption proto 'static'\n\toption ipaddr '192.168.9.1/30'\n")
	v := buildIPAMView(ipamInputs{Routers: []ipamRouterInput{{DeviceID: "r1", Name: "main", Cfg: cfg}},
		Managed: []ipamManagedInput{{DeviceID: "a1", Name: "ap", Address: "192.168.9.2"}}})
	if ip, reason, errMsg := ipamFreeAddress(v, "192.168.9.0/30", "", ""); ip != "" || reason != ipamFreeReasonFull || errMsg != "" {
		t.Errorf("full /30: %q %q %q", ip, reason, errMsg)
	}
	// A /8 whose first 65536 usable addresses are all taken hits the scan bound.
	cfg = mustCfg(t, "package network\nconfig interface 'lan'\n\toption proto 'static'\n\toption ipaddr '10.0.0.1/8'\npackage dhcp\nconfig dhcp 'lan'\n\toption interface 'lan'\n\toption ignore '1'\n")
	v = buildIPAMView(ipamInputs{Routers: []ipamRouterInput{{DeviceID: "r1", Name: "main", Cfg: cfg}}})
	for i := 1; i <= ipamFreeScanLimit; i++ {
		v.Addresses = append(v.Addresses, ipamAddress{IP: uintIP(0x0a000000 + uint32(i)).String()})
	}
	if ip, reason, _ := ipamFreeAddress(v, "10.0.0.0/8", "", ""); ip != "" || reason != ipamFreeReasonScanLimit {
		t.Errorf("scan limit: %q %q", ip, reason)
	}
}

func TestIpamObsStale(t *testing.T) {
	t.Parallel()
	now := time.Now()
	if ipamObsStale(ipamObservation{ObservedAt: now.Add(-10 * time.Minute)}, now) {
		t.Fatal("recent poll must be kept")
	}
	if !ipamObsStale(ipamObservation{ObservedAt: now.Add(-time.Hour)}, now) {
		t.Fatal("old poll must be dropped")
	}
}

func TestDuplicateHostnameIgnoresManagedOnlyName(t *testing.T) {
	t.Parallel()
	rows := []*ipamRow{
		{ipamAddress: ipamAddress{IP: "192.168.1.75", Hostname: "ap2"}, leaseName: "ap2", num: ipSortKey("192.168.1.75")},
		{ipamAddress: ipamAddress{IP: "192.168.1.223", Hostname: "ap2"}, managedName: "ap2", num: ipSortKey("192.168.1.223")},
	}
	for _, c := range detectIPAMConflicts(rows, nil, nil, nil, nil, nil) {
		if c.Kind == conflictDuplicateHostname {
			t.Fatalf("managed-only name raised a duplicate: %+v", c)
		}
	}
}

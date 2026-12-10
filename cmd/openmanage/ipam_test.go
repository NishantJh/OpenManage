package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func mustCfg(t *testing.T, text string) uciConfig {
	t.Helper()
	cfg, err := parseUCIExport(text)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

const ipamNetCfg = `package network

config interface 'loopback'
	option device 'lo'
	option proto 'static'
	option ipaddr '127.0.0.1'
	option netmask '255.0.0.0'

config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'

config interface 'iot'
	option proto 'static'
	option ipaddr '10.20.0.1/24'

config interface 'multi'
	option proto 'static'
	list ipaddr '172.16.0.1/28'
	list ipaddr '172.16.1.1/24'

config interface 'wan'
	option proto 'dhcp'

config interface 'bad1'
	option proto 'static'
	option ipaddr '300.1.1.1'
	option netmask '255.255.255.0'

config interface 'bad2'
	option proto 'static'
	option ipaddr '10.9.9.1'
	option netmask '255.0.255.0'

package dhcp

config dhcp 'lan'
	option interface 'lan'
	option start '50'
	option limit '20'

config dhcp 'iot'
	option interface 'iot'

config dhcp 'multi'
	option interface 'multi'
	option start '5'
	option limit '500'

config dhcp 'wan'
	option interface 'wan'
	option ignore '1'
`

func TestIPAMSubnets(t *testing.T) {
	t.Parallel()
	got := ipamSubnets(mustCfg(t, ipamNetCfg))
	by := map[string][]ipamSubnet{}
	for _, s := range got {
		by[s.Interface] = append(by[s.Interface], s)
	}
	if len(by["loopback"])+len(by["wan"])+len(by["bad1"])+len(by["bad2"]) != 0 {
		t.Fatalf("loopback, dhcp proto and invalid values must be skipped: %+v", got)
	}
	lan := by["lan"][0]
	if lan.CIDR != "192.168.1.0/24" || lan.Router != "192.168.1.1" || lan.PoolStart != "192.168.1.50" || lan.PoolEnd != "192.168.1.69" {
		t.Fatalf("lan: %+v", lan)
	}
	iot := by["iot"][0] // CIDR form with default start/limit
	if iot.CIDR != "10.20.0.0/24" || iot.Router != "10.20.0.1" || iot.PoolStart != "10.20.0.100" || iot.PoolEnd != "10.20.0.249" {
		t.Fatalf("iot: %+v", iot)
	}
	multi := by["multi"]
	if len(multi) != 2 || multi[0].CIDR != "172.16.0.0/28" || multi[1].CIDR != "172.16.1.0/24" {
		t.Fatalf("multi: %+v", multi)
	}
	// /28: start 5 + limit 500 clamps to the last usable host (.14); the pool belongs to the first address only.
	if multi[0].PoolStart != "172.16.0.5" || multi[0].PoolEnd != "172.16.0.14" || multi[1].PoolStart != "" {
		t.Fatalf("multi pool: %+v", multi)
	}
}

func TestIPAMPoolEdgeCases(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"start past the network": "option start '300'\n\toption limit '10'",
		"non-numeric limit":      "option limit 'lots'",
		"negative start":         "option start '-1'",
		"zero limit":             "option limit '0'",
		"ignored":                "option ignore '1'",
	}
	for name, opts := range cases {
		cfg := mustCfg(t, "package network\nconfig interface 'lan'\n\toption proto 'static'\n\toption ipaddr '192.168.1.1/24'\npackage dhcp\nconfig dhcp 'lan'\n\toption interface 'lan'\n\t"+opts+"\n")
		s := ipamSubnets(cfg)
		if len(s) != 1 || s[0].PoolStart != "" || s[0].PoolEnd != "" {
			t.Errorf("%s: want subnet without pool, got %+v", name, s)
		}
	}
}

func TestIPAMSubnetFromFixtureDoesNotPanic(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/openwrt-24.10-uci-export.txt")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := parseUCIExport(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range ipamSubnets(cfg) {
		if s.CIDR == "" || s.Router == "" {
			t.Fatalf("incomplete subnet: %+v", s)
		}
	}
}

func TestIPAMReservations(t *testing.T) {
	t.Parallel()
	cfg := mustCfg(t, `package dhcp

config host 'printer'
	option name 'printer'
	option mac 'AA:BB:CC:00:00:01'
	option ip '192.168.1.20'

config host
	option name 'nas'
	list mac 'aa:bb:cc:00:00:02'
	list mac 'aa:bb:cc:00:00:03'
	option ip '192.168.1.21'

config host 'spaced'
	option name 'tv'
	option mac 'aa:bb:cc:00:00:04 not-a-mac aa:bb:cc:00:00:05'
	option ip 'ignore'

config host 'weird'
	option name 'bad name!'
	option mac 'zz'
	option ip 'fe80::1'

config dnsmasq 'x'
	option name 'notahost'
`)
	got := ipamReservations(cfg)
	if len(got) != 4 {
		t.Fatalf("want 4 reservations, got %+v", got)
	}
	by := map[string]ipamReservation{}
	for _, r := range got {
		by[r.Section] = r
	}
	if p := by["printer"]; p.Name != "printer" || p.IP != "192.168.1.20" || len(p.MACs) != 1 || p.MACs[0] != "aa:bb:cc:00:00:01" {
		t.Errorf("printer: %+v", p)
	}
	if n := by["@host[1]"]; n.Name != "nas" || len(n.MACs) != 2 {
		t.Errorf("nas: %+v", n)
	}
	if s := by["spaced"]; s.IP != "" || len(s.MACs) != 2 {
		t.Errorf("spaced: %+v", s)
	}
	if w := by["weird"]; w.Name != "" || w.IP != "" || len(w.MACs) != 0 {
		t.Errorf("weird: %+v", w)
	}
}

func TestParseSideTablesKeepsSourcesSeparate(t *testing.T) {
	t.Parallel()
	pre := "##leases\naa:bb:cc:00:00:01 laptop\nbad line here\n##leaseips\naa:bb:cc:00:00:01 192.168.1.30\n##hosts\n##neigh\naa:bb:cc:00:00:01 192.168.1.31\naa:bb:cc:00:00:09 192.168.1.40\naa:bb:cc:00:00:0a ::1\n"
	tb := parseSideTables(pre)
	if tb.LeaseNames["aa:bb:cc:00:00:01"] != "laptop" || tb.LeaseIPs["aa:bb:cc:00:00:01"] != "192.168.1.30" {
		t.Fatalf("lease tables: %+v", tb)
	}
	if tb.Neigh["aa:bb:cc:00:00:01"] != "192.168.1.31" || len(tb.Neigh) != 2 || len(tb.LeaseIPs) != 1 {
		t.Fatalf("neigh table: %+v", tb)
	}
	// parsePreamble keeps its old behaviour: neighbours beat lease IPs, one merged map.
	leases, merged := parsePreamble(pre)
	if leases["aa:bb:cc:00:00:01"] != "laptop" || merged["aa:bb:cc:00:00:01"] != "192.168.1.31" || merged["aa:bb:cc:00:00:09"] != "192.168.1.40" || len(merged) != 2 {
		t.Fatalf("parsePreamble regression: %+v %+v", leases, merged)
	}
}

func TestBuildObservationOnlyKeepsLeasesForDHCPHost(t *testing.T) {
	t.Parallel()
	tb := parseSideTables("##leases\naa:bb:cc:00:00:01 laptop\n##leaseips\naa:bb:cc:00:00:01 192.168.1.30\n##neigh\naa:bb:cc:00:00:02 192.168.1.5\n")
	now := time.Now()
	if o := buildObservation(tb, false, now); len(o.Leases) != 0 || len(o.Neigh) != 1 {
		t.Fatalf("non-DHCP host: %+v", o)
	}
	if o := buildObservation(tb, true, now); len(o.Leases) != 1 || o.Leases[0].Hostname != "laptop" {
		t.Fatalf("DHCP host: %+v", o)
	}
}

const ipamResCfg = `package network
config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'
package dhcp
config dhcp 'lan'
	option interface 'lan'
	option start '10'
	option limit '90'
config host
	option name 'printer'
	option mac 'aa:bb:cc:00:00:01'
	option ip '192.168.1.9'
config host
	option name 'reserved-name'
	option mac 'aa:bb:cc:00:00:02'
	option ip '192.168.1.50'
`

func TestBuildIPAMView(t *testing.T) {
	t.Parallel()
	cfg := mustCfg(t, ipamResCfg)
	cap := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	t1 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	routerObs := ipamObservation{ObservedAt: t1,
		Leases: []ipamLease{
			{MAC: "aa:bb:cc:00:00:02", IP: "192.168.1.50", Hostname: "lease-name"},
			{MAC: "aa:bb:cc:00:00:07", IP: "192.168.1.60", Hostname: "phone"},
			{MAC: "aa:bb:cc:00:00:08", IP: "192.168.1.60", Hostname: "phone2"},
			{MAC: "aa:bb:cc:00:00:0b", IP: "192.168.1.100", Hostname: "late"},
		},
		Neigh: []ipamNeighbour{{MAC: "aa:bb:cc:00:00:07", IP: "192.168.1.60"}}}
	apObs := ipamObservation{ObservedAt: t2, Neigh: []ipamNeighbour{{MAC: "aa:bb:cc:00:00:99", IP: "192.168.1.200"}}}
	v := buildIPAMView(ipamInputs{
		Routers: []ipamRouterInput{{DeviceID: "r1", Name: "main", CapturedAt: &cap, Cfg: cfg, Obs: &routerObs}},
		Observations: []ipamObsInput{
			{DeviceID: "r1", Name: "main", Obs: routerObs},
			{DeviceID: "a1", Name: "ap-1", Obs: apObs},
		},
		Managed: []ipamManagedInput{
			{DeviceID: "r1", Name: "main", Address: "192.168.1.1"},
			{DeviceID: "a1", Name: "ap-1", Address: "192.168.1.200"},
			{DeviceID: "a2", Name: "by-name", Address: "ap.example.lan"},
		},
	})
	if len(v.Subnets) != 1 || v.Subnets[0].DeviceName != "main" || v.Subnets[0].PoolStart != "192.168.1.10" || v.Subnets[0].PoolEnd != "192.168.1.99" {
		t.Fatalf("subnets: %+v", v.Subnets)
	}
	var ips []string
	by := map[string]ipamAddress{}
	for _, a := range v.Addresses {
		ips = append(ips, a.IP)
		by[a.IP] = a
	}
	want := "192.168.1.1,192.168.1.9,192.168.1.50,192.168.1.60,192.168.1.100,192.168.1.200"
	if strings.Join(ips, ",") != want {
		t.Fatalf("order (numeric, .9 before .50): %v", ips)
	}
	// the AP offers the one-click reservation; the DHCP host's own address does not.
	if by["192.168.1.200"].ManagedDeviceID != "a1" || by["192.168.1.1"].ManagedDeviceID != "" {
		t.Errorf("managed_device_id: ap=%q router=%q", by["192.168.1.200"].ManagedDeviceID, by["192.168.1.1"].ManagedDeviceID)
	}
	// reservation-only row
	// .9 is below the pool start (.10)
	if r := by["192.168.1.9"]; r.Hostname != "printer" || r.LastSeen != nil || strings.Join(r.Sources, ",") != "reservation" || r.InPool || !strings.HasPrefix(r.MACHint, "aa:bb:cc") {
		t.Errorf("reservation-only row: %+v", r)
	}
	// lease + reservation merge; reservation name wins
	m := by["192.168.1.50"]
	if strings.Join(m.Sources, ",") != "lease,reservation" || m.Hostname != "reserved-name" || !m.InPool || m.Subnet != "192.168.1.0/24" || m.LastSeen == nil || !m.LastSeen.Equal(t1) {
		t.Errorf("merged row: %+v", m)
	}
	if strings.Join(m.SeenOn, ",") != "main" || len(m.MACHints) != 0 {
		t.Errorf("merged row hints: %+v", m)
	}
	// two MACs, lease + neighbour
	p := by["192.168.1.60"]
	if len(p.MACHints) != 2 || strings.Join(p.Sources, ",") != "lease,neighbour" {
		t.Errorf("two MACs: %+v", p)
	}
	// beyond the pool end, still in the subnet
	if l := by["192.168.1.100"]; l.InPool || l.Subnet != "192.168.1.0/24" {
		t.Errorf("past pool: %+v", l)
	}
	// neighbour-only from an AP, plus managed device; last seen is the AP's poll
	ap := by["192.168.1.200"]
	if strings.Join(ap.Sources, ",") != "neighbour,managed_device" || ap.Hostname != "ap-1" || ap.LastSeen == nil || !ap.LastSeen.Equal(t2) || strings.Join(ap.SeenOn, ",") != "ap-1" {
		t.Errorf("neighbour+managed: %+v", ap)
	}
	// managed-only row has no last_seen
	if r := by["192.168.1.1"]; strings.Join(r.Sources, ",") != "managed_device" || r.LastSeen != nil || r.MACHint != "" {
		t.Errorf("managed-only: %+v", r)
	}
	if len(v.Routers) != 1 || !v.Routers[0].HasLeases || v.Routers[0].PolledAt == nil || v.Routers[0].SnapshotCapturedAt == nil {
		t.Errorf("routers: %+v", v.Routers)
	}
	if len(v.Notes) != 0 {
		t.Errorf("unexpected notes: %v", v.Notes)
	}
}

func TestBuildIPAMViewNotes(t *testing.T) {
	t.Parallel()
	v := buildIPAMView(ipamInputs{})
	if len(v.Notes) != 2 || v.Subnets == nil || v.Addresses == nil || v.Routers == nil {
		t.Fatalf("empty view: %+v", v)
	}
	v = buildIPAMView(ipamInputs{Routers: []ipamRouterInput{{DeviceID: "r1", Name: "main"}}})
	joined := strings.Join(v.Notes, "|")
	if !strings.Contains(joined, "configuration snapshot") || !strings.Contains(joined, "No live lease data") || strings.Contains(joined, "marked as the DHCP host") {
		t.Fatalf("notes: %v", v.Notes)
	}
}

func TestIPAMRoleFilterAndFullMACAdminOnly(t *testing.T) {
	t.Parallel()
	const full = "aa:bb:cc:dd:ee:ff"
	obs := ipamObservation{ObservedAt: time.Now(), Leases: []ipamLease{{MAC: full, IP: "192.168.1.30", Hostname: "secret-laptop"}}, Neigh: []ipamNeighbour{{MAC: full, IP: "192.168.1.30"}}}
	cfg := mustCfg(t, "package dhcp\nconfig host\n\toption name 'res'\n\toption mac '"+strings.ToUpper(full)+"'\n\toption ip '192.168.1.30'\n")
	v := buildIPAMView(ipamInputs{
		Routers:      []ipamRouterInput{{DeviceID: "r1", Name: "main", Cfg: cfg, Obs: &obs}},
		Observations: []ipamObsInput{{DeviceID: "r1", Name: "main", Obs: obs}},
	})
	for _, role := range []string{"admin", "operator", "readonly", "bogus"} {
		out := ipamForRole(v, role)
		b, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		s := strings.ToLower(string(b))
		// Full MACs go to administrators only (the reservation form shows them).
		if strings.Contains(s, "dd:ee:ff") != (role == "admin") {
			t.Errorf("%s: full MAC visibility wrong: %s", role, b)
		}
		hidden := !strings.Contains(s, "secret-laptop") && !strings.Contains(s, `"res"`)
		if (role == "admin" || role == "operator") == hidden {
			t.Errorf("%s: hostname visibility wrong: %s", role, b)
		}
	}
	// filtering must not alter the original view
	if v.Addresses[0].Hostname != "res" {
		t.Errorf("ipamForRole mutated its input")
	}
}

func TestIPAMLiveStaleAfterRestart(t *testing.T) {
	t.Parallel()
	polled := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	in := ipamInputs{Observations: []ipamObsInput{{DeviceID: "r1", Name: "main", Obs: ipamObservation{ObservedAt: polled}}}}
	in.Now = polled.Add(5 * time.Minute)
	if v := buildIPAMView(in); v.LiveStale || v.LiveAsOf == nil || !v.LiveAsOf.Equal(polled) {
		t.Fatalf("fresh poll: %+v", v)
	}
	in.Now = polled.Add(2 * time.Hour)
	if v := buildIPAMView(in); !v.LiveStale || v.LiveAsOf == nil {
		t.Fatalf("old poll must be marked stale: %+v", v)
	}
	in.Observations = nil
	if v := buildIPAMView(in); v.LiveStale || v.LiveAsOf != nil {
		t.Fatalf("no poll: %+v", v)
	}
}

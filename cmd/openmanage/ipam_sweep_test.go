package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSweepSubnetBase(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"192.168.1.0/24", "10.0.0.0/24", "172.16.5.0/24"} {
		if sweepSubnetBase(ok) == "" {
			t.Errorf("%s was refused", ok)
		}
	}
	for _, bad := range []string{"8.8.8.0/24", "192.168.0.0/16", "192.168.1.0/25", "192.168.1.1", "not-a-subnet"} {
		if sweepSubnetBase(bad) != "" {
			t.Errorf("%s was accepted", bad)
		}
	}
}

func TestIPAMSweepOperationIsReadOnly(t *testing.T) {
	t.Parallel()
	op := ipamSweepOperation
	if op.Class != operationRead || op.Timeout <= 0 || op.OutputLimit < 64<<10 {
		t.Fatalf("bad operation: %#v", op)
	}
	for _, bad := range []string{"uci ", "rm ", "reboot", "restart", "opkg", "apk", "wget", "curl", "> /"} {
		if strings.Contains(op.command, bad) {
			t.Errorf("command must stay read-only, found %q", bad)
		}
	}
	if !strings.Contains(op.command, "ping") || !strings.Contains(op.command, "/proc/net/arp") {
		t.Fatalf("command does not sweep and read neighbours: %s", op.command)
	}
}

func TestAPLANSubnet(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{"network.lan.ipaddr": "192.168.1.2", "network.lan.netmask": "255.255.255.0"}
	s, ok := apLANSubnet(cfg, "d", "AP1")
	if !ok || s.CIDR != "192.168.1.0/24" || s.Router != "" || s.DeviceName != "AP1" {
		t.Fatalf("subnet = %+v ok=%v", s, ok)
	}
	cfg["network.lan.gateway"] = "192.168.1.1"
	if s, _ := apLANSubnet(cfg, "d", "AP1"); s.Router != "192.168.1.1" {
		t.Fatalf("router = %q, want the gateway", s.Router)
	}
	cidr := uciConfig{"network.lan.ipaddr": "192.168.1.2/24"}
	if s, ok := apLANSubnet(cidr, "d", "AP1"); !ok || s.CIDR != "192.168.1.0/24" {
		t.Fatalf("CIDR form = %+v ok=%v", s, ok)
	}
	if _, ok := apLANSubnet(uciConfig{}, "d", "AP1"); ok {
		t.Fatal("an empty config must not produce a subnet")
	}
}

func TestFilterSweepNeighbours(t *testing.T) {
	t.Parallel()
	neigh := map[string]string{
		"192.168.1.5":  "aa:bb:cc:00:00:01",
		"192.168.1.99": "aa:bb:cc:00:00:02",
		"10.0.0.5":     "aa:bb:cc:00:00:03",
		"not-an-ip":    "aa:bb:cc:00:00:04",
	}
	got := filterSweepNeighbours(neigh, "192.168.1.0/24", map[string]string{"192.168.1.5": "Printer"})
	if len(got) != 2 {
		t.Fatalf("addresses = %+v", got)
	}
	if got[0].IP != "192.168.1.5" || got[0].MAC != "aa:bb:cc:00:00:01" || got[0].Name != "Printer" || got[1].IP != "192.168.1.99" {
		t.Fatalf("want full MAC, known name, sorted by IP: %+v", got)
	}
	for _, a := range got {
		if !strings.HasPrefix(a.IP, "192.168.1.") {
			t.Fatalf("leaked another subnet: %+v", a)
		}
	}
}

func TestBuildIPAMViewAPOnly(t *testing.T) {
	t.Parallel()
	subnet, _ := apLANSubnet(uciConfig{"network.lan.ipaddr": "192.168.1.2", "network.lan.netmask": "255.255.255.0"}, "d", "AP1")
	in := ipamInputs{
		NetworkMode: "ap_only",
		APSubnets:   []ipamSubnet{subnet},
		Observations: []ipamObsInput{{DeviceID: "d", Name: "AP1", Obs: ipamObservation{
			ObservedAt: time.Now(),
			Neigh:      []ipamNeighbour{{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.50"}},
		}}},
	}
	v := buildIPAMView(in)
	if v.NetworkMode != "ap_only" {
		t.Fatalf("mode = %q", v.NetworkMode)
	}
	if len(v.Subnets) != 1 || v.Subnets[0].CIDR != "192.168.1.0/24" {
		t.Fatalf("subnets = %+v", v.Subnets)
	}
	found := false
	for _, n := range v.Notes {
		if strings.Contains(n, "not leased") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no AP-only note: %v", v.Notes)
	}
	for _, n := range v.Notes {
		if strings.Contains(n, "No device is marked as the DHCP host") {
			t.Fatalf("AP-only mode must not show the router note: %v", v.Notes)
		}
	}
	if len(v.Addresses) != 1 {
		t.Fatalf("addresses = %+v", v.Addresses)
	}
	row := v.Addresses[0]
	if row.FixedIP {
		t.Fatal("AP-only mode must not set fixed_ip")
	}
	for _, s := range row.Sources {
		if s == ipamSourceLease {
			t.Fatal("AP-only mode must not invent a lease")
		}
	}
}

func TestRunIPAMSweepRefusesPublicSubnet(t *testing.T) {
	t.Parallel()
	a := &app{}
	rec := httptest.NewRecorder()
	a.runIPAMSweep(rec, attentionTestRequest("POST", "/api/ipam/sweep", "", "admin",
		`{"device_id":"11111111-1111-1111-1111-111111111111","subnet":"8.8.8.0/24"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestIPAMSweepRoutesAreDarkWhileLocked(t *testing.T) {
	t.Parallel()
	if apOnlyUnlocked {
		t.Skip("gate is unlocked; the route is expected")
	}
	var paths []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		paths = append(paths, pattern)
	})
	for _, p := range paths {
		if strings.Contains(p, "/api/ipam/sweep") || strings.Contains(p, "/api/router/check") {
			t.Fatalf("locked gate registered %s", p)
		}
	}
}

func TestAPLANSubnetList(t *testing.T) {
	cfg := uciConfig{"network.lan": "interface", "network.lan.ipaddr": "192.168.2.3/24\n10.0.0.1/8"}
	if s, ok := apLANSubnet(cfg, "d", "AP1"); !ok || s.CIDR != "192.168.2.0/24" {
		t.Errorf("got %+v %v", s, ok)
	}
}

func TestAPDHCPSubnet(t *testing.T) {
	dhcp := uciConfig{"network.lan.proto": "dhcp"}
	if got := apDHCPSubnet(dhcp, "192.168.2.130"); got != "192.168.2.0/24" {
		t.Fatalf("got %q", got)
	}
	for _, c := range []struct {
		cfg  uciConfig
		addr string
	}{
		{uciConfig{"network.lan.proto": "static"}, "192.168.2.130"},
		{dhcp, "8.8.8.8"},
		{dhcp, "fe80::1"},
		{dhcp, "ap.local"},
	} {
		if got := apDHCPSubnet(c.cfg, c.addr); got != "" {
			t.Fatalf("%v %q: got %q", c.cfg, c.addr, got)
		}
	}
}

func TestSweepCommandNoFractionalSleep(t *testing.T) {
	if strings.Contains(sweepCommand("192.168.1"), "sleep 0.") {
		t.Fatal("BusyBox sleep rejects fractions")
	}
}

func TestIPAMConflictFullMACsAdminOnly(t *testing.T) {
	t.Parallel()
	v := ipamView{Conflicts: []ipamConflict{{Kind: "x", MACHints: []string{"aa:bb:cc:••:••:••"}, MACs: []string{"aa:bb:cc:00:00:01"}}}}
	if got := ipamForRole(v, roleAdmin).Conflicts[0].MACs; len(got) != 1 || got[0] != "aa:bb:cc:00:00:01" {
		t.Fatalf("admin must see the full MAC, got %v", got)
	}
	if got := ipamForRole(v, "viewer").Conflicts[0].MACs; got != nil {
		t.Fatalf("viewer must not see a full MAC, got %v", got)
	}
}

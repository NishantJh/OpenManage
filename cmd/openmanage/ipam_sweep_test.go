package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSweepSubnetBase(t *testing.T) {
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
	cfg := uciConfig{"network.lan.ipaddr": "192.168.1.2", "network.lan.netmask": "255.255.255.0"}
	s, ok := apLANSubnet(cfg, "d", "AP1")
	if !ok || s.CIDR != "192.168.1.0/24" || s.Router != "192.168.1.2" || s.DeviceName != "AP1" {
		t.Fatalf("subnet = %+v ok=%v", s, ok)
	}
	if _, ok := apLANSubnet(uciConfig{}, "d", "AP1"); ok {
		t.Fatal("an empty config must not produce a subnet")
	}
}

func TestBuildIPAMViewAPOnly(t *testing.T) {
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
	a := &app{}
	rec := httptest.NewRecorder()
	a.runIPAMSweep(rec, attentionTestRequest("POST", "/api/ipam/sweep", "", "admin",
		`{"device_id":"11111111-1111-1111-1111-111111111111","subnet":"8.8.8.0/24"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestIPAMSweepRoutesAreDarkWhileLocked(t *testing.T) {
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

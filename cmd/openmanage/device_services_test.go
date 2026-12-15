package main

import "testing"

func TestParseStatusServices(t *testing.T) {
	t.Parallel()
	got := parseStatusServices("dnsmasq 1 1\nnetwork 1 0\nbad;name 1 1\ndnsmasq 0 0\nshort 1\nfirewall 0 1\n")
	if len(got) != 3 {
		t.Fatalf("services = %+v", got)
	}
	if got[0].Name != "dnsmasq" || !got[0].Enabled || !got[0].Running || got[0].Locked {
		t.Fatalf("dnsmasq = %+v", got[0])
	}
	if got[1].Name != "firewall" || got[1].Enabled || !got[1].Running {
		t.Fatalf("firewall = %+v", got[1])
	}
	if got[2].Name != "network" || !got[2].Locked {
		t.Fatalf("network must read as locked: %+v", got[2])
	}
	if empty := parseStatusServices(""); empty == nil || len(empty) != 0 {
		t.Fatalf("empty read must be an empty list, got %#v", empty)
	}
}

func TestServiceActionRefusal(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, action string
		refused      bool
	}{
		{"dnsmasq", "restart", false},
		{"dnsmasq", "stop", false},
		{"network", "restart", true},
		{"network", "start", false},
		{"dropbear", "disable", true},
		{"dropbear", "enable", false},
		{"firewall", "restart", false},
		{"firewall", "stop", true},
		{"firewall", "disable", true},
		{"", "start", true},
		{"a b", "start", true},
		{"x;reboot", "start", true},
		{"../etc", "start", true},
		{".hidden", "start", true},
		{"dnsmasq", "reboot", true},
		{"dnsmasq", "", true},
	}
	for _, c := range cases {
		if got := serviceActionRefusal(c.name, c.action) != ""; got != c.refused {
			t.Fatalf("%s %s: refused = %v, want %v", c.action, c.name, got, c.refused)
		}
	}
}

func TestParseStatusServicesInstanceless(t *testing.T) {
	t.Parallel()
	got := parseStatusServices("firewall 1 0 1\nsqm 1 0 0\n")
	if len(got) != 2 || got[0].Name != "firewall" || got[0].Running || !got[0].Active {
		t.Fatalf("instance-less firewall must be active: %+v", got)
	}
	if got[1].Active {
		t.Fatalf("unregistered service must not be active: %+v", got[1])
	}
}

func TestServiceRecordsAreFacts(t *testing.T) {
	t.Parallel()
	recs := serviceRecords([]statusService{{Name: "dnsmasq", Enabled: true}})
	if len(recs) != 1 || recs[0].Entity != entityStatusService || recs[0].Fields["enabled"] != "true" || recs[0].Fields["running"] != "false" {
		t.Fatalf("records = %+v", recs)
	}
	if recordDomain(recs[0].Category, recs[0].Entity) != "facts" || !volatileRecord(recs[0].Category, recs[0].Entity) {
		t.Fatal("service state must be a volatile fact")
	}
}

func TestParseStatusServicesStopOnly(t *testing.T) {
	t.Parallel()
	got := parseStatusServices("umount 0 0 0 1\ndnsmasq 1 1 1 0\n")
	if len(got) != 2 || got[0].Name != "dnsmasq" || got[0].StopOnly || got[1].Name != "umount" || !got[1].StopOnly {
		t.Fatalf("stop-only = %+v", got)
	}
}

func TestServiceContextRefusal(t *testing.T) {
	t.Parallel()
	meshCfg := uciConfig{"wireless.m": "wifi-iface", "wireless.m.mode": "mesh"}
	apCfg := uciConfig{"wireless.a": "wifi-iface", "wireless.a.mode": "ap"}
	cases := []struct {
		name, action, role string
		dhcp               bool
		cfg                uciConfig
		refused            bool
	}{
		{"wpad", "stop", "ap", false, meshCfg, true},
		{"wpad", "disable", "ap", false, meshCfg, true},
		{"wpad", "restart", "ap", false, meshCfg, false},
		{"wpad", "stop", "ap", false, apCfg, false},
		{"dnsmasq", "stop", "router", true, nil, true},
		{"dnsmasq", "disable", "ap", true, nil, true},
		{"odhcpd", "stop", "router", false, nil, true},
		{"dnsmasq", "stop", "ap", false, nil, false},
		{"dnsmasq", "restart", "router", true, nil, false},
		{"sqm", "stop", "router", true, meshCfg, false},
	}
	for _, c := range cases {
		if got := serviceContextRefusal(c.name, c.action, c.role, c.dhcp, c.cfg) != ""; got != c.refused {
			t.Errorf("%s %s role=%s dhcp=%v: refused=%v want %v", c.name, c.action, c.role, c.dhcp, got, c.refused)
		}
	}
}

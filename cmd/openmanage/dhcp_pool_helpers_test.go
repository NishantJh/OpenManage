package main

import (
	"testing"
)

func poolHelperConfig() (uciConfig, []dhcpPoolSection) {
	cfg := uciConfig{
		"network.lan":         "interface",
		"network.lan.proto":   "static",
		"network.lan.ipaddr":  "192.168.1.1",
		"network.lan.netmask": "255.255.255.0",
	}
	pools := []dhcpPoolSection{{Section: "lan", Interface: "lan", dhcpPoolValues: dhcpPoolValues{Start: 100, Limit: 50}}}
	return cfg, pools
}

func TestPoolSectionFor(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		pools   []dhcpPoolSection
		iface   string
		wantNil bool
		wantSec string
	}{
		{
			name:    "no pools",
			pools:   nil,
			iface:   "lan",
			wantNil: true,
		},
		{
			name:    "unknown interface",
			pools:   []dhcpPoolSection{{Section: "lan", Interface: "lan"}},
			iface:   "wan",
			wantNil: true,
		},
		{
			name:    "the section for the interface",
			pools:   []dhcpPoolSection{{Section: "wan", Interface: "wan"}, {Section: "lan", Interface: "lan"}},
			iface:   "lan",
			wantSec: "lan",
		},
		{
			name:    "the first section when two share the interface",
			pools:   []dhcpPoolSection{{Section: "first", Interface: "lan"}, {Section: "second", Interface: "lan"}},
			iface:   "lan",
			wantSec: "first",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := poolSectionFor(c.pools, c.iface)
			if c.wantNil {
				if got != nil {
					t.Fatalf("poolSectionFor = %+v, want nil", *got)
				}
				return
			}
			if got == nil || got.Section != c.wantSec {
				t.Fatalf("poolSectionFor = %+v, want section %q", got, c.wantSec)
			}
		})
	}
}

func TestPoolServes(t *testing.T) {
	t.Parallel()
	clean := dhcpPoolSection{Section: "lan", Interface: "lan"}
	odd := dhcpPoolSection{Section: "lan", Interface: "lan", Odd: true}
	ignored := dhcpPoolSection{Section: "lan", Interface: "lan", Ignore: true}
	cases := []struct {
		name    string
		pools   []dhcpPoolSection
		iface   string
		section string
		want    bool
	}{
		{"one clean section", []dhcpPoolSection{clean}, "lan", "lan", true},
		{"two sections share the interface", []dhcpPoolSection{clean, {Section: "other", Interface: "lan"}}, "lan", "lan", false},
		{"ignored section", []dhcpPoolSection{ignored}, "lan", "lan", false},
		{"odd section", []dhcpPoolSection{odd}, "lan", "lan", false},
		{"section name differs", []dhcpPoolSection{clean}, "lan", "other", false},
		{"unknown interface", []dhcpPoolSection{clean}, "wan", "lan", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := poolServes(c.pools, c.iface, c.section); got != c.want {
				t.Fatalf("poolServes = %v, want %v", got, c.want)
			}
		})
	}
}

func TestPoolCurrent(t *testing.T) {
	t.Parallel()
	pools := []dhcpPoolSection{
		{Section: "lan", Interface: "lan", dhcpPoolValues: dhcpPoolValues{Start: 100, Limit: 50}},
		{Section: "guest", Interface: "guest", dhcpPoolValues: dhcpPoolValues{Start: 200, Limit: 20}},
	}
	cases := []struct {
		name    string
		section string
		want    dhcpPoolValues
		wantOK  bool
	}{
		{"first section", "lan", dhcpPoolValues{Start: 100, Limit: 50}, true},
		{"last section", "guest", dhcpPoolValues{Start: 200, Limit: 20}, true},
		{"missing section", "nope", dhcpPoolValues{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := poolCurrent(pools, c.section)
			if ok != c.wantOK || got != c.want {
				t.Fatalf("poolCurrent = %+v, %v; want %+v, %v", got, ok, c.want, c.wantOK)
			}
		})
	}
}

func TestPoolStale(t *testing.T) {
	t.Parallel()
	live := dhcpPoolSection{Section: "lan", Interface: "lan", dhcpPoolValues: dhcpPoolValues{Start: 100, Limit: 50}}
	cases := []struct {
		name  string
		pools []dhcpPoolSection
		want  bool
	}{
		{"live values equal the plan and the section serves", []dhcpPoolSection{live}, false},
		{"live values differ from the plan", []dhcpPoolSection{{Section: "lan", Interface: "lan", dhcpPoolValues: dhcpPoolValues{Start: 101, Limit: 49}}}, true},
		{"section is missing", nil, true},
		{"interface is shared by two sections", []dhcpPoolSection{live, {Section: "other", Interface: "lan"}}, true},
	}
	p := dhcpPoolChange{Section: "lan", Interface: "lan", Old: dhcpPoolValues{Start: 100, Limit: 50}, New: dhcpPoolValues{Start: 101, Limit: 49}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := poolStale(c.pools, p); got != c.want {
				t.Fatalf("poolStale = %v, want %v", got, c.want)
			}
		})
	}
}

func TestPoolVerified(t *testing.T) {
	t.Parallel()
	liveOld := dhcpPoolSection{Section: "lan", Interface: "lan", dhcpPoolValues: dhcpPoolValues{Start: 100, Limit: 50}}
	liveNew := dhcpPoolSection{Section: "lan", Interface: "lan", dhcpPoolValues: dhcpPoolValues{Start: 101, Limit: 49}}
	p := dhcpPoolChange{Section: "lan", Interface: "lan", Old: dhcpPoolValues{Start: 100, Limit: 50}, New: dhcpPoolValues{Start: 101, Limit: 49}}
	cases := []struct {
		name  string
		pools []dhcpPoolSection
		want  bool
	}{
		{"live values equal the plan's new values", []dhcpPoolSection{liveNew}, true},
		{"live values are still the old ones", []dhcpPoolSection{liveOld}, false},
		{"section is missing", nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := poolVerified(c.pools, p); got != c.want {
				t.Fatalf("poolVerified = %v, want %v", got, c.want)
			}
		})
	}
}

func TestPoolSubnetUnchanged(t *testing.T) {
	t.Parallel()
	p := dhcpPoolChange{Section: "lan", Interface: "lan", CIDR: "192.168.1.0/24"}
	_, pools := poolHelperConfig()
	cases := []struct {
		name  string
		pools []dhcpPoolSection
		plan  dhcpPoolChange
		want  bool
	}{
		{"matching CIDR and interface with a pool", pools, p, true},
		{"different CIDR", pools, dhcpPoolChange{Section: "lan", Interface: "lan", CIDR: "192.168.2.0/24"}, false},
		{"different interface", pools, dhcpPoolChange{Section: "lan", Interface: "wan", CIDR: "192.168.1.0/24"}, false},
		{"no pool section", nil, p, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, _ := poolHelperConfig()
			if got := poolSubnetUnchanged(cfg, c.pools, c.plan); got != c.want {
				t.Fatalf("poolSubnetUnchanged = %v, want %v", got, c.want)
			}
		})
	}
}

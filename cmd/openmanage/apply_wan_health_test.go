package main

import "testing"

func TestParseApplyWANProbe(t *testing.T) {
	p := parseApplyWANProbe("gw=192.168.1.1\ngwok=1\nnetok=1\ndnsok=1\n")
	if !p.Known || !p.GatewayOK || !p.PublicOK || !p.DNSOK || p.Gateway != "192.168.1.1" {
		t.Fatalf("parse: %+v", p)
	}
	if parseApplyWANProbe("gw=\n").Known {
		t.Fatal("partial output must not count as known")
	}
	if p := parseApplyWANProbe("gw=\ngwok=0\nnetok=0\ndnsok=0\n"); !p.Known || p.GatewayOK || p.PublicOK {
		t.Fatalf("no route: %+v", p)
	}
}

func TestCompareWAN(t *testing.T) {
	good := applyWANProbe{Known: true, Gateway: "10.0.0.1", GatewayOK: true, PublicOK: true, DNSOK: true}
	cases := []struct {
		name          string
		before, after applyWANProbe
		blame         bool
	}{
		{"same", good, good, false},
		{"internet lost", good, applyWANProbe{Known: true, Gateway: "10.0.0.1", GatewayOK: true}, true},
		{"gateway lost", good, applyWANProbe{Known: true}, true},
		{"dns lost", good, applyWANProbe{Known: true, GatewayOK: true, PublicOK: true}, true},
		{"already down", applyWANProbe{Known: true}, applyWANProbe{Known: true}, false},
		{"isp down before, back after", applyWANProbe{Known: true, GatewayOK: true}, good, false},
		{"unreadable after", good, applyWANProbe{}, false},
		{"unreadable before", applyWANProbe{}, applyWANProbe{Known: true}, false},
	}
	for _, c := range cases {
		if got := c.before.compareWAN(c.after) != ""; got != c.blame {
			t.Errorf("%s: blame=%v want %v", c.name, got, c.blame)
		}
	}
}

func TestWatchesWAN(t *testing.T) {
	for touched, want := range map[string]bool{"network": true, "firewall": true, "sqm": true, "wireless": false, "dhcp": false} {
		if watchesWAN([]string{touched}) != want {
			t.Errorf("%s want %v", touched, want)
		}
	}
	if !watchesWAN(nil) {
		t.Error("unknown must watch")
	}
}

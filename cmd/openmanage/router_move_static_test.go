package main

import (
	"net"
	"testing"
)

func TestStaticUpstreamDevices(t *testing.T) {
	_, oldNet, _ := net.ParseCIDR("192.168.1.0/24")
	_, newNet, _ := net.ParseCIDR("192.168.5.0/24")
	cfgs := map[string]uciConfig{
		"a": {"network.lan.proto": "static", "network.lan.ipaddr": "192.168.1.20/24", "network.lan.gateway": "192.168.1.1", "network.lan.dns": "192.168.1.1 9.9.9.9"},
		"b": {"network.lan.proto": "dhcp"},
		"c": {"network.lan.proto": "static", "network.lan.ipaddr": "10.0.0.5/24", "network.lan.gateway": "10.0.0.1"},
		"d": {"network.lan.proto": "static", "network.lan.ipaddr": "192.168.1.30/24"},
	}
	names := map[string]string{"a": "Hall AP", "d": "Attic AP"}
	got := staticUpstreamDevices(cfgs, names, "192.168.1.1", oldNet, newNet)
	if len(got) != 2 || got[0] != "Attic AP" || got[1] != "Hall AP" {
		t.Fatalf("subnet change: %v", got)
	}
	// Same subnet: only the one that points at the old router address counts.
	got = staticUpstreamDevices(cfgs, names, "192.168.1.1", oldNet, nil)
	if len(got) != 1 || got[0] != "Hall AP" {
		t.Fatalf("gateway only: %v", got)
	}
}

func TestRouterMoveSubnets(t *testing.T) {
	o, n := routerMoveSubnets("192.168.1.1/24", "", "192.168.5.1", "255.255.255.0")
	if o == nil || n == nil || o.String() != "192.168.1.0/24" || n.String() != "192.168.5.0/24" {
		t.Fatalf("%v %v", o, n)
	}
	if o, _ := routerMoveSubnets("bad", "", "", ""); o != nil {
		t.Fatal("unknown prefix must be nil")
	}
}

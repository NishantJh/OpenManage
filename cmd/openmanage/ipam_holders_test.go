package main

import (
	"testing"
	"time"
)

func TestHoldersWifiWiredAndRoles(t *testing.T) {
	now := time.Now()
	addrs := []ipamAddress{
		{IP: "192.168.1.72", Hostname: "pixel", DeviceGuess: "Phone", MACs: []string{"46:1e:88:3f:39:a5"}, LastSeen: &now},
		{IP: "192.168.1.73", Hostname: "nas", MACs: []string{"5a:b8:e3:01:60:65"}},
	}
	places := map[string]ipamPlace{"46:1e:88:3f:39:a5": {Kind: "wifi", Where: "On Wi-Fi at Kitchen AP", Connected: true, ClientID: "abc"}}
	attach := map[string]string{"5a:b8:e3:01:60:65": "Plugged into Switch, port 3"}
	cs := []ipamConflict{{Kind: conflictIPMultipleMACs, IP: "192.168.1.72", IPs: []string{"192.168.1.73"}}}
	attachIPAMHolders(cs, addrs, places, attach)
	h := cs[0].Holders
	if len(h) != 2 || h[0].Kind != "wifi" || h[0].ClientID != "abc" || h[0].Name != "pixel" || h[1].Kind != "wired" {
		t.Fatalf("holders: %+v", h)
	}
	if h[0].MACHint == "46:1e:88:3f:39:a5" {
		t.Fatal("MAC must be masked")
	}
	v := ipamView{Conflicts: cs}
	if got := ipamForRole(v, "viewer").Conflicts[0].Holders; len(got) != 0 {
		t.Fatalf("read-only role must not see holders: %+v", got)
	}
	if len(cs[0].Holders) != 2 {
		t.Fatal("role filter must not change the shared view")
	}
}

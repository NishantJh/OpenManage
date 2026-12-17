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
	// A row with two MACs names a device only where a lease or reservation names that MAC.
	two := []ipamAddress{{IP: "10.0.0.5", Hostname: "ghost", MACs: []string{"aa:aa:aa:00:00:01", "bb:bb:bb:00:00:02"}, MACNames: []string{"ghost", ""}}}
	tc := []ipamConflict{{Kind: conflictIPMultipleMACs, IP: "10.0.0.5"}}
	attachIPAMHolders(tc, two, nil, nil)
	if len(tc[0].Holders) != 2 {
		t.Fatalf("two MACs, two holders: %+v", tc[0].Holders)
	}
	named := 0
	for _, x := range tc[0].Holders {
		if x.Name != "" {
			named++
		}
	}
	if named != 1 {
		t.Fatalf("name only on the matching MAC: %+v", tc[0].Holders)
	}
	v := ipamView{Conflicts: cs}
	if got := ipamForRole(v, "viewer").Conflicts[0].Holders; len(got) != 0 {
		t.Fatalf("read-only role must not see holders: %+v", got)
	}
	if len(cs[0].Holders) != 2 {
		t.Fatal("role filter must not change the shared view")
	}
}

func TestRowMACNamesOnlyForSharedAddress(t *testing.T) {
	in := ipamInputs{Now: time.Now()}
	_ = in
	r := &ipamRow{}
	r.setMACName("aa:aa:aa:00:00:01", "ghost")
	r.setMACName("aa:aa:aa:00:00:01", "other")
	r.setMACName("bb:bb:bb:00:00:02", "*")
	if r.macNames["aa:aa:aa:00:00:01"] != "ghost" || len(r.macNames) != 1 {
		t.Fatalf("names: %+v", r.macNames)
	}
}

package main

import (
	"strings"
	"testing"
)

func TestWoLGateClosedByDefault(t *testing.T) {
	t.Parallel()
	if wolUnlocked {
		t.Fatal("wolUnlocked must stay closed until the lab UI pass")
	}
}

func TestWoLLookupTarget(t *testing.T) {
	t.Parallel()
	v := ipamView{
		Routers: []ipamRouterStatus{
			{DeviceID: "r1", Name: "Main router"},
			{DeviceID: "r2", Name: "Backup router"},
		},
		Addresses: []ipamAddress{
			{
				IP: "192.168.1.50", Sources: []string{"reservation"},
				MACs: []string{"AA:BB:CC:DD:EE:FF"}, ReservationDeviceID: "r2",
			},
			{
				IP: "192.168.1.51", Sources: []string{"lease"},
				MACs: []string{"11:22:33:44:55:66"},
			},
			{
				IP: "192.168.1.52", Sources: []string{"arp"},
				MACs: []string{"22:33:44:55:66:77"},
			},
			{
				IP: "192.168.1.53", Sources: []string{"lease"},
				MACs: []string{"not-a-mac"},
			},
		},
	}
	mac, rid, rname, ok := wolLookupTarget(v, "192.168.1.50")
	if !ok || mac != "aa:bb:cc:dd:ee:ff" || rid != "r2" || rname != "Backup router" {
		t.Fatalf("reservation lookup = %q %q %q %v", mac, rid, rname, ok)
	}
	mac, rid, rname, ok = wolLookupTarget(v, "192.168.1.51")
	if !ok || mac != "11:22:33:44:55:66" || rid != "r1" || rname != "Main router" {
		t.Fatalf("lease lookup = %q %q %q %v", mac, rid, rname, ok)
	}
	if _, _, _, ok := wolLookupTarget(v, "192.168.1.52"); ok {
		t.Fatal("ARP-only address without lease/reservation must not be wakeable")
	}
	if _, _, _, ok := wolLookupTarget(v, "192.168.1.53"); ok {
		t.Fatal("invalid MAC must be rejected")
	}
	if _, _, _, ok := wolLookupTarget(v, "192.168.1.99"); ok {
		t.Fatal("unknown IP must be rejected")
	}
}

func TestWoLOperationChecksPackageFirst(t *testing.T) {
	t.Parallel()
	cmd := wolWakeOperation.command
	if !strings.Contains(cmd, "command -v etherwake") {
		t.Fatalf("wolWakeOperation must check etherwake first: %s", cmd)
	}
	if !strings.Contains(cmd, "etherwake -i") {
		t.Fatalf("wolWakeOperation must invoke etherwake: %s", cmd)
	}
}

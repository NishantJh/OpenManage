package main

import (
	"context"
	"testing"
	"time"
)

func TestShouldSwapUsageDirection(t *testing.T) {
	if shouldSwapUsageDirection("wan", true, "", "") {
		t.Fatal("WAN must not swap")
	}
	if shouldSwapUsageDirection("eth0", false, "eth0", "") {
		t.Fatal("manual uplink port must not swap")
	}
	if shouldSwapUsageDirection("lan1", false, "", "lan1") {
		t.Fatal("auto-detected uplink port must not swap (m1)")
	}
	if shouldSwapUsageDirection("br-lan", false, "", "lan1") {
		t.Fatal("br-lan with uplink must not swap (m2)")
	}
	if !shouldSwapUsageDirection("lan2", false, "", "lan1") {
		t.Fatal("non-uplink LAN port must swap")
	}
	if !shouldSwapUsageDirection("br-lan", false, "", "") {
		t.Fatal("br-lan without uplink on router must swap")
	}
}

func TestBuildUsageFlowsGroupsAndNames(t *testing.T) {
	a := &app{}
	now := time.Date(2026, 12, 13, 4, 0, 0, 0, time.UTC)
	rows := []usageFlowRow{
		{Src: "192.168.1.50", Dst: "142.250.1.1", DPort: 443, Proto: "tcp", Up: 100, Down: 500},
		{Src: "192.168.1.50", Dst: "142.250.1.1", DPort: 443, Proto: "tcp", Up: 50, Down: 250, Offloaded: true},
		{Src: "192.168.1.50", Dst: "1.1.1.1", DPort: 53, Proto: "udp", Up: 10, Down: 20},
	}
	dns := map[string]string{"192.168.1.50": "living-room-tv.lan"}
	view := a.buildUsageFlows(context.Background(), rows, len(rows), true, now, dns, dnsNames{})
	if len(view.Devices) != 1 {
		t.Fatalf("expected 1 device, got %d", len(view.Devices))
	}
	dev := view.Devices[0]
	if dev.Name != "living-room-tv.lan" {
		t.Fatalf("expected PTR/DNS name fallback (m7), got %q", dev.Name)
	}
	if len(dev.Top) != 2 {
		t.Fatalf("expected 2 grouped top rows (m6), got %d", len(dev.Top))
	}
	if dev.Top[0].Count != 2 || dev.Top[0].Down != 750 || dev.Top[0].Up != 150 || !dev.Top[0].Offloaded {
		t.Fatalf("unexpected grouped top row: %+v", dev.Top[0])
	}
}

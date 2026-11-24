package main

import "testing"

// Usage reads each device's uplink port from the connections store, never a forwarding table.
func TestDeviceLinkPortReadsStore(t *testing.T) {
	links := []networkLink{
		{ChildKind: linkDevice, ChildID: "router", ParentKind: linkInternet, Medium: mediumCable, State: linkInferred},
		{ChildKind: linkDevice, ChildID: "ap", ChildPort: "lan1", ParentKind: linkDevice, ParentID: "router", ParentPort: "lan2", Medium: mediumCable, State: linkInferred},
		{ChildKind: linkClient, ChildID: "c1", ParentKind: linkDevice, ParentID: "ap", ParentPort: "lan3", Medium: mediumCable, State: linkInferred},
	}
	if got := deviceLinkPort(links, "ap"); got != "lan1" {
		t.Fatalf("ap uplink = %q, want lan1", got)
	}
	if got := deviceLinkPort(links, "missing"); got != "" {
		t.Fatalf("unknown device uplink = %q, want empty", got)
	}
	// A client row must never answer for a device.
	if got := deviceLinkPort(links, "c1"); got != "" {
		t.Fatalf("client answered as device: %q", got)
	}
}

package main

import (
	"testing"
	"time"
)

// M4: a multi-port AP without the router's MAC in its FDB (and no confirmed child_port) has an
// unknown uplink, so it must not record reversed wired evidence for upstream devices.
func TestDeviceLinkEvidenceSkipsMultiPortAPWithUnknownUplink(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	devices := []linkDeviceRow{
		{ID: "dev-r", Name: "Router", Role: "router"},
		{ID: "dev-ap1", Name: "AP1", Role: "access_point"},
		{ID: "dev-ap2", Name: "AP2", Role: "access_point"},
	}
	macs := map[string]string{
		"dev-r":   "aa:00:00:00:00:01",
		"dev-ap1": "aa:00:00:00:00:11",
		"dev-ap2": "aa:00:00:00:00:12",
	}
	obsBy := map[string]vlanObservation{
		"dev-r": {
			Kinds: map[string]string{"lan1": "ethernet", "lan2": "ethernet"},
			FDB:   map[string]string{"aa:00:00:00:00:11": "lan1", "aa:00:00:00:00:12": "lan2"},
		},
		// Multi-port AP1 has no router MAC in its FDB: uplink is unknown, so wired FDB entries
		// (like seeing AP2 on lan1) must not emit reversed evidence.
		"dev-ap1": {
			Kinds: map[string]string{"lan1": "ethernet", "lan2": "ethernet"},
			FDB:   map[string]string{"aa:00:00:00:00:12": "lan1"},
		},
		// AP2 knows the router on lan1, so lan2 is a valid downstream port.
		"dev-ap2": {
			Kinds: map[string]string{"lan1": "ethernet", "lan2": "ethernet"},
			FDB:   map[string]string{"aa:00:00:00:00:01": "lan1", "aa:00:00:00:00:11": "lan2"},
		},
	}
	atBy := map[string]time.Time{"dev-r": now, "dev-ap1": now, "dev-ap2": now}

	ev := deviceLinkEvidence(devices, obsBy, atBy, macs, nil, now)
	for _, e := range ev {
		if e.ParentID == "dev-ap1" {
			t.Fatalf("multi-port AP with unknown uplink wrote reversed evidence: %+v", e)
		}
	}
	// Router saw both APs, and AP2 (known uplink lan1) saw AP1 on lan2.
	if len(ev) != 3 {
		t.Fatalf("evidence count = %d, want 3 (%+v)", len(ev), ev)
	}
}

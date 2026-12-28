package main

import (
	"strings"
	"testing"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

// Regression (v0.12.6): a manual check only read counters on a radio with a device on it, so
// every access point in use answered "Not scanned".
func TestManualCheckScansARadioInUse(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for name, s := range map[string]acSettingsRow{"window off": {}, "window on": {WindowEnabled: true, WindowStart: "02:00", WindowEnd: "05:00"}} {
		for _, clients := range []int{0, 1, autochannel.ScanMaxClients} {
			op, ok := acReadOperation("phy1-ap0", clients, acScanLimit(s, now, true))
			if !ok || !strings.Contains(op.command, "scan ap-force") {
				t.Errorf("%s, %d devices: a manual check must scan, got %s", name, clients, op.Name)
			}
		}
	}
}

func TestScanFailureSaysWhy(t *testing.T) {
	t.Parallel()
	d := parseACScan("@@scanfailed phy1-ap0\ncommand failed: Device or resource busy (-16)\n@@survey phy1-ap0\n")
	if !d.ScanFailed["phy1-ap0"] || d.ScanError["phy1-ap0"] != 16 {
		t.Fatalf("%+v %+v", d.ScanFailed, d.ScanError)
	}
	for _, c := range []struct {
		errno int
		dfs   bool
		want  string
	}{{16, true, "radar"}, {16, false, "busy"}, {95, false, "driver"}, {0, false, "did not finish"}} {
		if got := acScanFailedReason(c.errno, c.dfs); !strings.Contains(got, c.want) {
			t.Errorf("%d %v: %s", c.errno, c.dfs, got)
		}
	}
}

package vlanplan

import (
	"strings"
	"testing"
)

// The planner names the switch and both ports on a stored path for the manual tagging step.
func TestSwitchPortStepsUseStoredPath(t *testing.T) {
	path := []PathLink{
		{ParentKind: "device", ParentID: "router", ParentPort: "lan3", ChildKind: "switch", ChildID: "sw",
			ChildName: "Hall switch", ChildPort: "port 1", Medium: MediumCable, State: StateConfirmed},
		{ParentKind: "switch", ParentID: "sw", ParentName: "Hall switch", ParentPort: "port 4",
			ChildKind: "device", ChildID: "ap", ChildPort: "lan1", Medium: MediumCable, State: StateInferred},
	}
	steps := switchPortSteps(path, 20)
	if len(steps) != 1 {
		t.Fatalf("steps = %#v", steps)
	}
	for _, want := range []string{"Hall switch", "port 1", "port 4", "VLAN 20"} {
		if !strings.Contains(steps[0], want) {
			t.Errorf("step %q lacks %q", steps[0], want)
		}
	}
	if got := switchPortSteps(nil, 20); len(got) != 0 {
		t.Fatalf("no switch must add no step: %#v", got)
	}
}

// A path with an unknown or conflicting hop gives no ports; the plan blocks instead of guessing.
func TestPathPortsRejectsUntrustedHops(t *testing.T) {
	cable := PathLink{ParentKind: "device", ParentID: "router", ParentPort: "lan2",
		ChildKind: "device", ChildID: "ap", ChildPort: "lan1", Medium: MediumCable, State: StateInferred}
	if rp, up, ok := pathPorts([]PathLink{cable}, "router"); !ok || rp != "lan2" || up != "lan1" {
		t.Fatalf("cable path = %q %q ok=%v", rp, up, ok)
	}
	for _, state := range []string{StateUnknown, StateConflict, ""} {
		h := cable
		h.State = state
		if _, _, ok := pathPorts([]PathLink{h}, "router"); ok {
			t.Errorf("state %q was trusted", state)
		}
	}
	wifi := cable
	wifi.Medium = MediumWifiBackhaul
	if !pathWireless([]PathLink{wifi}) {
		t.Fatal("a Wi-Fi hop must be reported")
	}
}

package main

import "github.com/NishantJh/OpenManage/cmd/openmanage/optimize"

// The optimize planner lives in cmd/openmanage/optimize. These converters turn the roaming
// runs and the advisor radio plan into the package shapes; the stored views and radio items
// are aliases, so their JSON is unchanged.
func optimizeRoamingEntries(entries []roamingEntry) []optimize.RoamingEntry {
	out := make([]optimize.RoamingEntry, 0, len(entries))
	for _, e := range entries {
		pe := optimize.RoamingEntry{DeviceName: e.DeviceName, Status: e.Status, Reason: e.Reason, Detail: e.Detail}
		for _, s := range e.Sections {
			ps := optimize.RoamingSection{Section: s.Section, Band: s.Band}
			for _, c := range s.Changes {
				ps.Changes = append(ps.Changes, optimize.RoamingChange{Option: c.Option, Before: c.Before, After: c.After})
			}
			pe.Sections = append(pe.Sections, ps)
		}
		out = append(out, pe)
	}
	return out
}

func optimizeRoamingOutcome(prepared roamingRun) (*optimize.PlannedItem, []optimize.Skip, string) {
	return optimize.RoamingOutcome(optimize.RoamingRun{
		ID: prepared.ID, SSID: prepared.SSID, Status: prepared.Status, Entries: optimizeRoamingEntries(prepared.Entries),
	})
}

func planOptimizeItems(roaming []optimizePlannedItem, radio advisorRadioPlan) []optimizePlannedItem {
	batches := make([]optimize.Batch, 0, len(radio.Batches))
	for _, b := range radio.Batches {
		batches = append(batches, optimize.Batch{DeviceID: b.DeviceID, DeviceName: b.DeviceName, Role: b.Role, Items: b.Items})
	}
	return optimize.PlanItems(roaming, batches)
}

func optimizeNonEmpty(in []string) []string { return optimize.NonEmpty(in) }

func optimizeItemTitle(kind, deviceName, ssid string) string {
	return optimize.ItemTitle(kind, deviceName, ssid)
}

package main

import (
	"context"
	"testing"
	"time"
)

// A finding that was just fixed must not stay for a week on history from before the change.
func TestAdvisorDropsHistoryBeforeAnAppliedChange(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	at := time.Now().Add(-time.Hour)
	if _, err := a.db.Exec(ctx, `INSERT INTO config_changes (device_id, setting, old_value, new_value, status, applied_at)
		VALUES ($1, 'wireless.radio0.txpower', '20', '17', 'applied', $2)`, ids["AP1"], at); err != nil {
		t.Fatal(err)
	}
	in := advisorInput{DeviceNames: map[string]string{ids["AP1"]: "AP1"},
		Hours: []advisorHour{{DeviceID: ids["AP1"], Hour: at.Add(-time.Hour)}, {DeviceID: ids["AP1"], Hour: at.Add(30 * time.Minute)}, {DeviceID: ids["AP2"], Hour: at.Add(-time.Hour)}},
		Roams: []advisorRoam{{From: ids["AP1"], To: ids["AP2"], At: at.Add(-time.Minute)}, {From: ids["AP2"], To: ids["AP1"], At: at.Add(time.Minute)}}}
	names, err := a.dropHistoryBeforeChanges(ctx, &in)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != "AP1" || len(in.Hours) != 2 || len(in.Roams) != 1 {
		t.Fatalf("names %v, hours %+v, roams %+v", names, in.Hours, in.Roams)
	}
}

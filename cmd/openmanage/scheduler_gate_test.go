package main

import (
	"context"
	"testing"
	"time"
)

// Scheduled snapshots, backups and polls skip a device that has a change running (B5).
func TestScheduledWorkSkipsBusyDevice(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	dev := ids["AP1"]
	if a.scheduledJobBusy(ctx, dev) {
		t.Fatal("idle device reported busy")
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO config_changes(device_id,setting,old_value,new_value,status) VALUES($1,'s','a','b','applying')`, dev); err != nil {
		t.Fatal(err)
	}
	if !a.scheduledJobBusy(ctx, dev) {
		t.Fatal("device with an applying change reported idle")
	}
	// A skipped poll must not use up the device's poll slot, so it runs on the next tick.
	a.pollWifiClients(ctx, dev)
	if !a.clientPolls.due(dev, time.Now(), time.Minute) {
		t.Fatal("skipped client poll was marked as done")
	}
	a.pollUsage(ctx, dev)
	if !a.usagePolls.due(dev, time.Now(), time.Minute) {
		t.Fatal("skipped usage poll was marked as done")
	}
	// Skipped backups and snapshots must not record a failure (retry delay).
	a.runScheduledBackup(ctx, dev)
	a.runScheduledSnapshot(ctx, dev)
	if w := a.backupRetry.waiting(time.Now(), snapshotRetryDelay); len(w) != 0 {
		t.Fatalf("skipped backup recorded a failure: %v", w)
	}
	if w := a.snapshotRetry.waiting(time.Now(), snapshotRetryDelay); len(w) != 0 {
		t.Fatalf("skipped snapshot recorded a failure: %v", w)
	}
}

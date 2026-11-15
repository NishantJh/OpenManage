package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestConfigStampDigest(t *testing.T) {
	if configStampDigest("  \n") != "" {
		t.Fatal("empty output must give an empty stamp")
	}
	a := configStampDigest("/etc/config/wireless 100 20\n")
	if a == "" || a == configStampDigest("/etc/config/wireless 101 20\n") {
		t.Fatalf("stamp must change with mtime: %q", a)
	}
	if a != configStampDigest("/etc/config/wireless 100 20") {
		t.Fatal("surrounding whitespace must not matter")
	}
}

func TestOutsideChangeDetail(t *testing.T) {
	got := outsideChangeDetail([]string{"a", "b", "c", "d", "e", "f", "g"})
	if got != "Changed: a; b; c; d; e; and 2 more." {
		t.Fatalf("detail = %q", got)
	}
}

// A changed export read by the poll is stored with source outside_change, lists the change on
// the attention card, ignores our own changes, and the stamp is kept only after storing.
func TestOutsideChangeIngestAndCard(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}

	// No export: nothing happens.
	a.ingestOutsideChange(ctx, deviceID, configCheck{Stamp: "s0"})
	var n int
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM config_snapshots WHERE device_id=$1`, deviceID).Scan(&n)
	if n != 0 {
		t.Fatalf("snapshots = %d", n)
	}
	// First read is a baseline: no drift, source poll, stamp saved.
	a.ingestOutsideChange(ctx, deviceID, configCheck{Stamp: "s1", Export: ingestWifiBase})
	var drift bool
	var source, stamp string
	_ = db.QueryRow(ctx, `SELECT drift, source FROM config_snapshots WHERE device_id=$1 ORDER BY id DESC LIMIT 1`, deviceID).Scan(&drift, &source)
	_ = db.QueryRow(ctx, `SELECT config_stamp FROM devices WHERE id=$1`, deviceID).Scan(&stamp)
	if drift || source != ingestSourcePoll || stamp != "s1" {
		t.Fatalf("baseline: drift=%v source=%s stamp=%s", drift, source, stamp)
	}
	// Same config, new stamp (our own change already captured): no drift, stamp moves.
	a.ingestOutsideChange(ctx, deviceID, configCheck{Stamp: "s2", Export: ingestWifiBase})
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM config_snapshots WHERE device_id=$1 AND drift`, deviceID).Scan(&n)
	if n != 0 {
		t.Fatalf("unchanged export made drift")
	}
	// A real outside change: drift, source outside_change, card lists it.
	a.ingestOutsideChange(ctx, deviceID, configCheck{Stamp: "s3", Export: ingestWifiNew})
	_ = db.QueryRow(ctx, `SELECT drift, source FROM config_snapshots WHERE device_id=$1 ORDER BY id DESC LIMIT 1`, deviceID).Scan(&drift, &source)
	if !drift || source != ingestSourceOutsideChange {
		t.Fatalf("outside: drift=%v source=%s", drift, source)
	}
	items, err := a.attentionDriftItems(ctx, time.Now())
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%v err=%v", items, err)
	}
	if !strings.Contains(items[0].Title, "outside OpenManage") || !strings.Contains(items[0].Detail, "NewIoT") {
		t.Fatalf("card = %+v", items[0])
	}
}

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only the store reads stored configuration (docs/device-data.md S5). Files that query
// config_snapshots: the store, config history, and three that read metadata only (drift flag,
// drift card, snapshot schedule). Feature code must go through stateConfigs.
func TestStoredConfigReadOnlyThroughStore(t *testing.T) {
	allow := map[string]bool{
		"config_snapshots.go": true, "attention_sources.go": true,
		"main.go": true, "scheduled_snapshots.go": true,
		// Key rotation re-seals the ciphertext as bytes; it never parses the stored config.
		"rotate_key.go": true,
	}
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || strings.HasPrefix(f, "devicestate") || allow[f] {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "FROM config_snapshots") {
			t.Errorf("%s queries config_snapshots; read through a.stateConfigs", f)
		}
	}
}

func TestStateConfigsCacheAndIsolation(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}

	if _, found, err := a.stateConfigOf(ctx, deviceID); err != nil || found {
		t.Fatalf("no snapshot: found=%v err=%v", found, err)
	}
	if f := a.ingestOutsideChangeForTest(ctx, deviceID, ingestWifiBase); f != nil {
		t.Fatal(f)
	}
	sc, found, err := a.stateConfigOf(ctx, deviceID)
	if err != nil || !found || len(sc.Cfg) == 0 || sc.Source == "" || sc.ReadAt.IsZero() {
		t.Fatalf("read: %+v found=%v err=%v", sc, found, err)
	}
	// A caller editing its copy must not change the next reader's view.
	for k := range sc.Cfg {
		delete(sc.Cfg, k)
	}
	again, _, _ := a.stateConfigOf(ctx, deviceID)
	if len(again.Cfg) == 0 {
		t.Fatal("reader changed the cached config")
	}
	// Second read is served from the cache: break the stored text, the cache still answers.
	if _, err := db.Exec(ctx, `UPDATE config_snapshots SET ciphertext='\x00' WHERE device_id=$1`, deviceID); err != nil {
		t.Fatal(err)
	}
	if _, found, err := a.stateConfigOf(ctx, deviceID); err != nil || !found {
		t.Fatalf("cache miss on unchanged snapshot: %v", err)
	}
	// A new snapshot is picked up.
	if _, err := db.Exec(ctx, `DELETE FROM config_snapshots WHERE device_id=$1`, deviceID); err != nil {
		t.Fatal(err)
	}
	if f := a.ingestOutsideChangeForTest(ctx, deviceID, ingestWifiNew); f != nil {
		t.Fatal(f)
	}
	next, _, err := a.stateConfigOf(ctx, deviceID)
	if err != nil || next.SnapshotID == sc.SnapshotID {
		t.Fatalf("new snapshot not read: %+v err=%v", next, err)
	}
	// Batch read lists only devices that have a snapshot.
	m, err := a.stateConfigs(ctx, []string{deviceID, "00000000-0000-0000-0000-000000000000"})
	if err != nil || len(m) != 1 {
		t.Fatalf("batch: %v err=%v", m, err)
	}
}

func (a *app) ingestOutsideChangeForTest(ctx context.Context, deviceID, export string) *captureFailure {
	_, f := a.ingestConfigExportAs(ctx, ingestSourceRefresh, deviceID, "", false, export)
	return f
}

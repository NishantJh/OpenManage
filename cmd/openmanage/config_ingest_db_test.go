package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// uciCoreFixture is the part every real export has; ingest refuses text without it (R28).
const uciCoreFixture = "package network\n\nconfig interface 'lan'\n\toption proto 'static'\n\npackage system\n\nconfig system\n\toption hostname 'test'\n\n"

const ingestWifiBase = uciCoreFixture + "package wireless\n\nconfig wifi-iface 'main'\n\toption device 'radio0'\n\toption mode 'ap'\n\toption ssid 'Home'\n"
const ingestWifiNew = ingestWifiBase + "\nconfig wifi-iface 'iot'\n\toption device 'radio0'\n\toption mode 'ap'\n\toption ssid 'NewIoT'\n"

func ingestSSIDs(t *testing.T, a *app, deviceID string) map[string]bool {
	t.Helper()
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	devices, status, msg := a.loadRoamingDevices(context.Background(), key)
	if status != 0 {
		t.Fatalf("loadRoamingDevices: %d %s", status, msg)
	}
	out := map[string]bool{}
	for _, d := range devices {
		if d.ID != deviceID {
			continue
		}
		for path, v := range d.Cfg {
			if strings.HasPrefix(path, "wireless.") && strings.HasSuffix(path, ".ssid") {
				out[v] = true
			}
		}
	}
	return out
}

// A configuration read by a backup, a Wi-Fi refresh or a roaming read must reach the
// snapshot the Wi-Fi page reads (docs/device-data.md S0, M1 and M2).
func TestIngestConfigExportShowsNewSSIDOnWifiPage(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `INSERT INTO device_credentials(device_id,username,private_key_ciphertext,host_key_fingerprint) VALUES($1,'root','x','SHA256:x')`, deviceID); err != nil {
		t.Fatal(err)
	}
	a := &app{db: db}
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceBackup, deviceID, "", false, ingestWifiBase); fail != nil {
		t.Fatalf("first ingest: %+v", fail)
	}
	if got := ingestSSIDs(t, a, deviceID); !got["Home"] || got["NewIoT"] {
		t.Fatalf("before: %v", got)
	}
	// The CI host clock (WSL2) can step back between the two reads; keep the first one older.
	if _, err := db.Exec(ctx, `UPDATE config_snapshots SET captured_at=captured_at-INTERVAL '1 hour' WHERE device_id=$1`, deviceID); err != nil {
		t.Fatal(err)
	}
	res, fail := a.ingestConfigExportAs(ctx, ingestSourceBackup, deviceID, "", false, ingestWifiNew)
	if fail != nil {
		t.Fatalf("second ingest: %+v", fail)
	}
	if !res.Changed || res.ChangeCount == 0 {
		t.Fatalf("change not seen: %+v", res)
	}
	if got := ingestSSIDs(t, a, deviceID); !got["NewIoT"] {
		t.Fatalf("new SSID missing after ingest: %v", got)
	}
	// Same text again stores no extra row.
	again, fail := a.ingestConfigExportAs(ctx, ingestSourceBackup, deviceID, "", false, ingestWifiNew)
	if fail != nil || again.Changed {
		t.Fatalf("repeat: %+v %+v", again, fail)
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM config_snapshots WHERE device_id=$1`, deviceID).Scan(&n); err != nil || n != 2 {
		t.Fatalf("snapshots=%d err=%v", n, err)
	}
}

func TestIngestConfigExportRejectsNonUCI(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, _ := seedDeviceAndUser(t, db)
	a := &app{db: db}
	if _, fail := a.ingestConfigExportAs(context.Background(), ingestSourceBackup, deviceID, "", false, "not uci \x00"); fail == nil {
		t.Fatal("garbage was stored")
	}
}

// Snapshot retention trims config_snapshots only; backups keep their own limit.
func TestSnapshotRetentionIsSeparateFromBackups(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	if _, err := db.Exec(ctx, `UPDATE monitoring_settings SET snapshot_retention=5, backup_retention=3`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := db.Exec(ctx, `INSERT INTO device_backups(id,device_id,digest,size_bytes,file_count,ciphertext)
			VALUES(gen_random_uuid(),$1,$2,1,1,'\x00')`, deviceID, "d"+string(rune('a'+i))); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 8; i++ {
		text := uciCoreFixture + "package wireless\n\nconfig wifi-iface 'main'\n\toption ssid 'S" + string(rune('a'+i)) + "'\n"
		if _, fail := a.ingestConfigExportAs(ctx, ingestSourceRefresh, deviceID, "", false, text); fail != nil {
			t.Fatalf("ingest %d: %+v", i, fail)
		}
	}
	var snaps, backups int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM config_snapshots WHERE device_id=$1`, deviceID).Scan(&snaps); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM device_backups WHERE device_id=$1`, deviceID).Scan(&backups); err != nil {
		t.Fatal(err)
	}
	if snaps != 5 || backups != 3 {
		t.Fatalf("snapshots=%d backups=%d, want 5 and 3", snaps, backups)
	}
}

// Each backup source keeps its own count; pinned backups are never pruned.
func TestBackupRetentionIsPerSource(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `UPDATE monitoring_settings SET backup_retention=2, backup_retention_manual=3, backup_retention_change=1`); err != nil {
		t.Fatal(err)
	}
	// The same prune statement captureBackupHeld runs, for each source.
	for _, src := range []string{"scheduled", "manual", "change"} {
		var keep int
		if err := db.QueryRow(ctx, `SELECT CASE $1::text WHEN 'scheduled' THEN backup_retention WHEN 'manual' THEN backup_retention_manual ELSE backup_retention_change END FROM monitoring_settings WHERE id=TRUE`, src).Scan(&keep); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 6; i++ {
			if _, err := db.Exec(ctx, `INSERT INTO device_backups(id,device_id,digest,size_bytes,file_count,ciphertext,source,pinned,captured_at)
				VALUES(gen_random_uuid(),$1,$2,1,1,'\x00',$3,$4,NOW()+$5::interval)`, deviceID, src+string(rune('a'+i)), src, src == "change" && i == 0, fmt.Sprintf("%d seconds", i)); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(ctx, `DELETE FROM device_backups WHERE device_id=$1 AND source=$3 AND NOT pinned AND id NOT IN (
				SELECT id FROM device_backups WHERE device_id=$1 AND source=$3 AND NOT pinned ORDER BY captured_at DESC, id DESC LIMIT $2)`, deviceID, keep, src); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := map[string]int{"scheduled": 2, "manual": 3, "change": 2} // change: 1 kept + 1 pinned
	for src, n := range want {
		var got int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM device_backups WHERE device_id=$1 AND source=$2`, deviceID, src).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != n {
			t.Errorf("%s: %d backups, want %d", src, got, n)
		}
	}
}

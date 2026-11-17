package main

import (
	"context"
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
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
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
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	a := &app{db: db}
	if _, fail := a.ingestConfigExportAs(context.Background(), ingestSourceBackup, deviceID, "", false, "not uci \x00"); fail == nil {
		t.Fatal("garbage was stored")
	}
}

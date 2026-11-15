package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var testDigestKey = []byte("0123456789abcdef0123456789abcdef")

func hasChangeSummary(cs []deviceChange, summary string) bool {
	for _, c := range cs {
		if c.Summary == summary {
			return true
		}
	}
	return false
}

func recordsOf(t *testing.T, text string) []deviceRecord {
	t.Helper()
	cfg, err := parseUCIExport(text)
	if err != nil {
		t.Fatal(err)
	}
	return buildDeviceRecords(cfg, testDigestKey)
}

const fixtureHall = `package wireless

config wifi-device 'radio1'
	option band '5g'
	option channel '36'

config wifi-iface 'main'
	option device 'radio1'
	option mode 'ap'
	option ssid 'Home'
	option encryption 'psk2'
	option key 'hunter2hunter2'

package network

config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.3'

package dhcp

config host
	option name 'printer'
	option mac 'AA:BB:CC:00:11:22'
	option ip '192.168.1.50'

package firewall

config zone
	option name 'lan'

package system

config system
	option hostname 'hall'

package uhttpd

config uhttpd 'main'
	option listen_http '0.0.0.0:80'
`

func TestBuildDeviceRecordsPlacesEveryFact(t *testing.T) {
	recs := recordsOf(t, fixtureHall)
	got := map[string]deviceRecord{}
	for _, r := range recs {
		got[recordAddress(r)] = r
	}
	for _, addr := range []string{
		"wifi / radio / radio1", "wifi / network on AP / Home@radio1", "network / interface / lan",
		"addresses / reservation / aa:bb:cc:00:11:22", "firewall / zone / lan",
		"system / settings / system", "other / uci section / uhttpd.uhttpd.main",
	} {
		if _, ok := got[addr]; !ok {
			t.Errorf("missing record %q in %v", addr, got)
		}
	}
	if len(recs) != 7 {
		t.Errorf("records=%d, want 7", len(recs))
	}
	n := got["wifi / network on AP / Home@radio1"]
	if n.Fields["band"] != "5g" || n.Fields["encryption"] != "psk2" {
		t.Errorf("fields: %v", n.Fields)
	}
	for f, v := range n.Fields {
		if strings.Contains(v, "hunter2") {
			t.Errorf("secret leaked in field %s", f)
		}
	}
	if n.Fields["key_digest"] == "" {
		t.Error("no key digest")
	}
}

func TestDiffDeviceRecordsSummaries(t *testing.T) {
	before := recordsOf(t, fixtureHall)
	added := recordsOf(t, strings.Replace(fixtureHall, "config wifi-iface 'main'", "config wifi-iface 'garden'\n\toption device 'radio1'\n\toption ssid 'Garden'\n\nconfig wifi-iface 'main'", 1))
	if cs := diffDeviceRecords("Hall AP", before, added); !hasChangeSummary(cs, "New Wi-Fi network Garden on Hall AP") || len(cs) != 1 {
		t.Errorf("added: %+v", cs)
	}
	removed := recordsOf(t, strings.Replace(fixtureHall, "\toption ssid 'Home'\n", "\toption ssid 'Other'\n", 1))
	cs := diffDeviceRecords("Hall AP", before, removed)
	if !hasChangeSummary(cs, "New Wi-Fi network Other on Hall AP") || !hasChangeSummary(cs, "Removed Wi-Fi network Home from Hall AP") {
		t.Errorf("renamed: %+v", cs)
	}
	chan44 := recordsOf(t, strings.Replace(fixtureHall, "'36'", "'44'", 1))
	if cs := diffDeviceRecords("Hall AP", before, chan44); !hasChangeSummary(cs, "Channel 36 → 44 on Hall AP 5 GHz radio") {
		t.Errorf("channel: %+v", cs)
	}
	pw := recordsOf(t, strings.Replace(fixtureHall, "hunter2hunter2", "correcthorse99", 1))
	cs = diffDeviceRecords("Hall AP", before, pw)
	if len(cs) != 1 || cs[0].Summary != "Password changed for Wi-Fi network Home on Hall AP (value not shown)" {
		t.Errorf("password: %+v", cs)
	}
	if cs[0].Old != "" || cs[0].New != "" {
		t.Error("password change carries a value")
	}
	if cs := diffDeviceRecords("Hall AP", before, before); len(cs) != 0 {
		t.Errorf("identical reads differ: %+v", cs)
	}
}

// Every config_snapshots write lives in the ingest path (docs/device-data.md S1).
func TestOnlyIngestInsertsConfigSnapshots(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "devicestate_ingest.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "INSERT INTO config_snapshots") {
			t.Errorf("%s inserts into config_snapshots outside devicestate_ingest.go", f)
		}
	}
}

func TestIngestStoresRecordsChangesAndVersion(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	version := func() int64 {
		var v int64
		if err := db.QueryRow(ctx, `SELECT state_version FROM device_state_meta WHERE id=1`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceBackup, deviceID, "", false, ingestWifiBase); fail != nil {
		t.Fatalf("%+v", fail)
	}
	v1 := version()
	var n int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_changes WHERE device_id=$1`, deviceID).Scan(&n)
	if v1 < 1 || n != 0 {
		t.Fatalf("first read: version=%d changes=%d", v1, n)
	}
	// Same read again: nothing changes, version stays.
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceOutsideChange, deviceID, "", false, ingestWifiBase); fail != nil {
		t.Fatal(fail)
	}
	if version() != v1 {
		t.Error("version moved on an unchanged read")
	}
	var src string
	_ = db.QueryRow(ctx, `SELECT source FROM config_snapshots WHERE device_id=$1`, deviceID).Scan(&src)
	if src != ingestSourceOutsideChange {
		t.Errorf("source=%q", src)
	}
	// An SSID added by hand becomes a record and a plain change.
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceOutsideChange, deviceID, "", false, ingestWifiNew); fail != nil {
		t.Fatal(fail)
	}
	if version() <= v1 {
		t.Error("version did not move")
	}
	var summary string
	var own bool
	if err := db.QueryRow(ctx, `SELECT summary, own_change FROM device_changes WHERE device_id=$1`, deviceID).Scan(&summary, &own); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(summary, "New Wi-Fi network NewIoT on ") || own {
		t.Errorf("summary=%q own=%v", summary, own)
	}
	var recs int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_records WHERE device_id=$1 AND category='wifi' AND entity='network on AP'`, deviceID).Scan(&recs)
	if recs != 2 {
		t.Errorf("wifi records=%d", recs)
	}
	// Removing the SSID deletes its record.
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceBackup, deviceID, "", false, ingestWifiBase); fail != nil {
		t.Fatal(fail)
	}
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_records WHERE device_id=$1 AND category='wifi' AND entity='network on AP'`, deviceID).Scan(&recs)
	if recs != 1 {
		t.Errorf("wifi records after removal=%d", recs)
	}
}

func recordAddress(r deviceRecord) string { return r.Category + " / " + r.Entity + " / " + r.Key }

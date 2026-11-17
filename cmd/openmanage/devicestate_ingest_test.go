package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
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

// Store review R2: records follow the newest snapshot and the parser version, whatever other
// rows the device already has.
func TestRecordsRebuiltForOldSnapshotAndNewParser(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	wifi := func() (n int) {
		t.Helper()
		if err := db.QueryRow(ctx, `SELECT count(*) FROM device_records WHERE device_id=$1 AND category='wifi'`, deviceID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// A device as an older release left it: snapshot stored, a fact stored, no config records.
	beforeDeploy := func() {
		t.Helper()
		if _, err := db.Exec(ctx, `DELETE FROM device_records WHERE device_id=$1 AND category<>'device'`, deviceID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `UPDATE devices SET records_snapshot_id=NULL, records_version=0 WHERE id=$1`, deviceID); err != nil {
			t.Fatal(err)
		}
	}
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceBackup, deviceID, "", false, ingestWifiBase); fail != nil {
		t.Fatalf("%+v", fail)
	}
	if err := a.ingestRecords(ctx, ingestSourcePoll, deviceID, recordWrite{Merge: true,
		Records: []deviceRecord{{Category: "device", Entity: entityDevice, Key: "device", Fields: map[string]string{"model": "Test AP"}}}}); err != nil {
		t.Fatal(err)
	}
	beforeDeploy()
	if wifi() != 0 {
		t.Fatal("setup: config records still there")
	}
	// An unchanged re-read rebuilds them, with no change rows.
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceOutsideChange, deviceID, "", false, ingestWifiBase); fail != nil {
		t.Fatalf("%+v", fail)
	}
	var changes int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_changes WHERE device_id=$1`, deviceID).Scan(&changes)
	if wifi() != 1 || changes != 0 {
		t.Fatalf("after unchanged re-read: wifi records=%d changes=%d", wifi(), changes)
	}
	// A parser version bump rebuilds on the next read.
	if _, err := db.Exec(ctx, `DELETE FROM device_records WHERE device_id=$1 AND category='wifi'`, deviceID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE devices SET records_version=$2 WHERE id=$1`, deviceID, recordsVersion-1); err != nil {
		t.Fatal(err)
	}
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceOutsideChange, deviceID, "", false, ingestWifiBase); fail != nil {
		t.Fatalf("%+v", fail)
	}
	if wifi() != 1 {
		t.Fatal("records not rebuilt after a parser version change")
	}
	// Up to date: an unchanged read leaves the version alone.
	var v1, v2 int64
	_ = db.QueryRow(ctx, `SELECT state_version FROM device_state_meta WHERE id=1`).Scan(&v1)
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceOutsideChange, deviceID, "", false, ingestWifiBase); fail != nil {
		t.Fatalf("%+v", fail)
	}
	_ = db.QueryRow(ctx, `SELECT state_version FROM device_state_meta WHERE id=1`).Scan(&v2)
	if v1 != v2 {
		t.Error("version moved on an unchanged, up-to-date read")
	}

	// The startup pass does the same from the stored snapshot, with no device read; tidy-up
	// asks nothing about Wi-Fi networks while a device's records lag.
	if _, err := db.Exec(ctx, `INSERT INTO wifi_roaming_excluded(ssid) VALUES('Home') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	var otherID string
	if err := db.QueryRow(ctx, `INSERT INTO devices(name,address) VALUES('other-ap','192.168.1.9') RETURNING id`).Scan(&otherID); err != nil {
		t.Fatal(err)
	}
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceBackup, otherID, "", false, strings.Replace(ingestWifiBase, "'Home'", "'Garden'", 1)); fail != nil {
		t.Fatalf("%+v", fail)
	}
	beforeDeploy()
	items, err := a.openTidyItems(ctx)
	if err != nil || strings.Contains(tidyKinds(items), tidyRoamingSkip) {
		t.Fatalf("tidy-up asked about an SSID while records lag: %s %v", tidyKinds(items), err)
	}
	a.rebuildStaleRecords(ctx)
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_changes WHERE device_id=$1`, deviceID).Scan(&changes)
	var builtFrom, newest int64
	_ = db.QueryRow(ctx, `SELECT COALESCE(records_snapshot_id,0) FROM devices WHERE id=$1`, deviceID).Scan(&builtFrom)
	_ = db.QueryRow(ctx, `SELECT id FROM config_snapshots WHERE device_id=$1 ORDER BY captured_at DESC, id DESC LIMIT 1`, deviceID).Scan(&newest)
	if wifi() != 1 || changes != 0 || builtFrom == 0 || builtFrom != newest {
		t.Fatalf("startup rebuild: wifi records=%d changes=%d built from %d, newest %d", wifi(), changes, builtFrom, newest)
	}
	if items, err = a.openTidyItems(ctx); err != nil || strings.Contains(tidyKinds(items), tidyRoamingSkip) {
		t.Fatalf("tidy-up called a real SSID gone: %s %v", tidyKinds(items), err)
	}
}

// Store review R28: a partial export is refused and changes nothing.
func TestIngestRefusesPartialExport(t *testing.T) {
	for text, want := range map[string]bool{
		uciCoreFixture: true,
		"package wireless\n\nconfig wifi-iface 'main'\n\toption ssid 'Home'\n":                                    false,
		"package network\n\nconfig interface 'lan'\n\toption proto 'static'\n":                                    false,
		"package system\n\nconfig system\n\toption hostname 'x'\n":                                                false,
		"package systemx\n\nconfig a 'b'\n\toption c 'd'\n\npackage networking\n\nconfig a 'b'\n\toption c 'd'\n": false,
	} {
		cfg, err := parseUCIExport(text)
		if err != nil {
			t.Fatal(err)
		}
		if got := fullUCIExport(cfg); got != want {
			t.Errorf("fullUCIExport(%q)=%v, want %v", text, got, want)
		}
	}
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceBackup, deviceID, "", false, ingestWifiNew); fail != nil {
		t.Fatalf("%+v", fail)
	}
	_, fail := a.ingestConfigExportAs(ctx, ingestSourceRefresh, deviceID, "", false, "package wireless\n\nconfig wifi-iface 'main'\n\toption device 'radio0'\n\toption ssid 'Home'\n")
	if fail == nil || fail.reason != "partial_export" {
		t.Fatalf("partial export accepted: %+v", fail)
	}
	var snaps, recs, changes int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM config_snapshots WHERE device_id=$1`, deviceID).Scan(&snaps)
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_records WHERE device_id=$1 AND category='wifi'`, deviceID).Scan(&recs)
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_changes WHERE device_id=$1`, deviceID).Scan(&changes)
	if snaps != 1 || recs != 2 || changes != 0 {
		t.Errorf("partial export changed the store: snapshots=%d wifi records=%d changes=%d", snaps, recs, changes)
	}
}

// Store review R7: a value PostgreSQL would refuse never fails the read.
func TestClipValueCutsBetweenCharacters(t *testing.T) {
	for _, v := range []string{
		strings.Repeat("a", 56) + "éééééé",                                 // 2-byte rune across byte 57
		strings.Repeat("a", 55) + "日本語日本語",                                 // 3-byte
		strings.Repeat("a", 54) + "😀😀😀😀",                                   // 4-byte
		strings.Repeat("हिंदी ", 12),                                       // combining marks
		strings.Repeat("a", 50) + "\xff\xfe\x00" + strings.Repeat("b", 20), // not UTF-8, NUL
	} {
		got := clipValue(v)
		if !utf8.ValidString(got) || strings.ContainsRune(got, 0) || len(got) > 60 || !strings.HasSuffix(got, "...") {
			t.Errorf("clipValue(%q)=%q (valid=%v len=%d)", v, got, utf8.ValidString(got), len(got))
		}
	}
	if got := clipValue("short é"); got != "short é" {
		t.Errorf("short value changed: %q", got)
	}
	if got := cleanText("ok\xffbad\x00"); !utf8.ValidString(got) || strings.ContainsRune(got, 0) || !strings.HasPrefix(got, "ok") {
		t.Errorf("cleanText=%q", got)
	}
}

func TestIngestSurvivesNonASCIIAndInvalidText(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	base := ingestWifiBase + "\tlist note 'plain'\n"
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceBackup, deviceID, "", false, base); fail != nil {
		t.Fatalf("%+v", fail)
	}
	// A 100-byte emoji value, an SSID that is not UTF-8, and a NUL byte, all changed at once.
	odd := strings.Replace(base, "'plain'", "'"+strings.Repeat("😀", 25)+"'", 1)
	odd = strings.Replace(odd, "option ssid 'Home'", "option ssid 'Caf\xe9\xff'\n\toption hidden 'a\x00b'", 1)
	res, fail := a.ingestConfigExportAs(ctx, ingestSourceOutsideChange, deviceID, "", false, odd)
	if fail != nil || !res.Changed {
		t.Fatalf("ingest failed on odd text: %+v changed=%v", fail, res.Changed)
	}
	var snaps, changes, recs int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM config_snapshots WHERE device_id=$1`, deviceID).Scan(&snaps)
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_changes WHERE device_id=$1`, deviceID).Scan(&changes)
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_records WHERE device_id=$1 AND category='wifi' AND key LIKE 'Caf%'`, deviceID).Scan(&recs)
	if snaps != 2 || changes < 2 || recs != 1 {
		t.Errorf("snapshots=%d changes=%d odd-SSID records=%d", snaps, changes, recs)
	}
	// The same read again is unchanged: the device is not stuck failing.
	if res, fail = a.ingestConfigExportAs(ctx, ingestSourceOutsideChange, deviceID, "", false, odd); fail != nil || res.Changed {
		t.Fatalf("second read: %+v changed=%v", fail, res.Changed)
	}
	// A change row the database refuses is skipped; the rows around it and the transaction live.
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	rows := []deviceChange{
		{Category: "wifi", Entity: "radio", Key: "r0", Field: "channel", Kind: "changed", Summary: "one"},
		{Category: "wifi", Entity: "radio", Key: "r0", Field: "channel", Kind: "no-such-kind", Summary: "refused"},
		{Category: "wifi", Entity: "radio", Key: "r0", Field: "channel", Kind: "changed", Summary: "three"},
	}
	if err := writeDeviceChanges(ctx, tx, deviceID, 0, ingestSourcePoll, false, rows); err != nil {
		t.Fatalf("a refused row failed the write: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var kept int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_changes WHERE device_id=$1 AND summary IN ('one','refused','three')`, deviceID).Scan(&kept)
	if kept != 2 {
		t.Errorf("rows kept=%d, want 2", kept)
	}
}

// Store review R6: two reads of one device stored at once give one snapshot and one set of
// change rows, and an older read never replaces a newer one.
func TestConcurrentAndStaleIngest(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	count := func(q string) (n int) {
		t.Helper()
		if err := db.QueryRow(ctx, q, deviceID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	both := func(text string) {
		t.Helper()
		var wg sync.WaitGroup
		fails := make([]*captureFailure, 8)
		for i := range fails {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, fails[i] = a.ingestConfigExportAs(ctx, ingestSourceRefresh, deviceID, "", false, text)
			}()
		}
		wg.Wait()
		for _, f := range fails {
			if f != nil {
				t.Fatalf("%+v", f)
			}
		}
	}
	// First-ever read, eight at once: there is no row to lock, the device lock must do it.
	both(ingestWifiBase)
	if n := count(`SELECT count(*) FROM config_snapshots WHERE device_id=$1`); n != 1 {
		t.Fatalf("first read stored %d snapshots", n)
	}
	// The same new config, eight at once.
	both(ingestWifiNew)
	if snaps, changes := count(`SELECT count(*) FROM config_snapshots WHERE device_id=$1`), count(`SELECT count(*) FROM device_changes WHERE device_id=$1`); snaps != 2 || changes != 1 {
		t.Fatalf("snapshots=%d changes=%d, want 2 and 1", snaps, changes)
	}
	// Facts merged by many writers at once keep every writer's field.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = a.ingestRecords(ctx, ingestSourcePoll, deviceID, recordWrite{Merge: true,
				Records: []deviceRecord{{Category: "device", Entity: entityDevice, Key: "device", Fields: map[string]string{"f" + strconv.Itoa(i): "v"}}}})
		}()
	}
	wg.Wait()
	if n := count(`SELECT count(*) FROM device_records r, jsonb_object_keys(r.fields) k WHERE r.device_id=$1 AND r.entity='device' AND k LIKE 'f%'`); n != 8 {
		t.Errorf("merged fields=%d, want 8", n)
	}

	// A read that began before the newest stored read is not stored.
	before := time.Now().Add(-time.Minute)
	res, fail := a.ingestConfigRead(ctx, configRead{Source: ingestSourceOutsideChange, DeviceID: deviceID, Text: ingestWifiBase, StartedAt: before})
	if fail != nil || !res.Stale || res.Changed {
		t.Fatalf("old read: %+v stale=%v changed=%v", fail, res.Stale, res.Changed)
	}
	if snaps, recs := count(`SELECT count(*) FROM config_snapshots WHERE device_id=$1`), count(`SELECT count(*) FROM device_records WHERE device_id=$1 AND category='wifi'`); snaps != 2 || recs != 2 {
		t.Errorf("old read changed the store: snapshots=%d wifi records=%d", snaps, recs)
	}
	// A read that began after it is stored, with its own start time as read_at.
	started := time.Now()
	if res, fail = a.ingestConfigRead(ctx, configRead{Source: ingestSourceRefresh, DeviceID: deviceID, Text: ingestWifiBase, StartedAt: started}); fail != nil || res.Stale || !res.Changed {
		t.Fatalf("new read: %+v stale=%v changed=%v", fail, res.Stale, res.Changed)
	}
	var readAt time.Time
	_ = db.QueryRow(ctx, `SELECT read_at FROM config_snapshots WHERE id=$1`, res.Snapshot.ID).Scan(&readAt)
	if d := readAt.Sub(started); d < -time.Millisecond || d > time.Millisecond {
		t.Errorf("read_at is %v from the read start", d)
	}
	// The poll path leaves the stamp alone for a stale export, so the next poll reads again.
	if !a.ingestOutsideChange(ctx, deviceID, configCheck{Ran: true, Stamp: "new-stamp", Export: ingestWifiNew, ExportAt: before}) {
		t.Fatal("a stale poll export was reported as a failed store")
	}
	var stamp string
	_ = db.QueryRow(ctx, `SELECT config_stamp FROM devices WHERE id=$1`, deviceID).Scan(&stamp)
	if stamp == "new-stamp" {
		t.Error("the stamp of a stale export was saved")
	}
}

// Store review R5: a read that is not our own change, taken while a change holds the device,
// is not stored; the same read after the job is.
func TestReadDuringApplyIsNotStored(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourcePoll, deviceID, "", false, ingestWifiBase); fail != nil {
		t.Fatalf("%+v", fail)
	}
	var changeID int64
	if err := db.QueryRow(ctx, `INSERT INTO config_changes (device_id,setting,old_value,new_value,status,created_by,batch_changes,base_versions,applied_at)
		VALUES($1,'batch','','','applying',$2,'[]','{}',NOW()) RETURNING id`, deviceID, userID).Scan(&changeID); err != nil {
		t.Fatal(err)
	}
	res, fail := a.ingestConfigExportAs(ctx, ingestSourceRefresh, deviceID, "", false, ingestWifiNew)
	if fail != nil || !res.Stale || res.Changed {
		t.Fatalf("read during apply: %+v stale=%v changed=%v", fail, res.Stale, res.Changed)
	}
	var snaps, changes int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM config_snapshots WHERE device_id=$1`, deviceID).Scan(&snaps)
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_changes WHERE device_id=$1`, deviceID).Scan(&changes)
	if snaps != 1 || changes != 0 {
		t.Errorf("snapshots=%d changes=%d, want 1 and 0", snaps, changes)
	}
	// The apply's own read is stored.
	if res, fail = a.ingestConfigExportAs(ctx, ingestSourceRefresh, deviceID, userID, true, ingestWifiNew); fail != nil || res.Stale || !res.Changed {
		t.Fatalf("own read: %+v stale=%v changed=%v", fail, res.Stale, res.Changed)
	}
}

// Store review R20: a read that cannot be stored shows as a failed config check; a later good
// store clears it, and other failure reasons are left alone.
func TestNoteReadStored(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	state := func() (s, r string) {
		_ = db.QueryRow(ctx, `SELECT COALESCE(fields->>'state',''), COALESCE(fields->>'reason','') FROM device_records
			WHERE device_id=$1 AND category='device' AND entity=$2 AND key='check'`, deviceID, entityConfigCheck).Scan(&s, &r)
		return
	}
	a.noteReadStored(ctx, deviceID, &captureFailure{status: http.StatusBadGateway})
	if s, _ := state(); s != "" {
		t.Fatalf("a device error wrote state %q", s)
	}
	a.noteReadStored(ctx, deviceID, &captureFailure{status: http.StatusInternalServerError})
	if s, r := state(); s != "failed" || r != configCheckStoreFailed {
		t.Fatalf("state=%q reason=%q", s, r)
	}
	a.noteReadStored(ctx, deviceID, nil)
	if s, _ := state(); s != "ok" {
		t.Fatalf("good store left state %q", s)
	}
	a.storeConfigCheckState(ctx, deviceID, configCheck{Ran: true, Problem: "ssh_failed"}, true)
	a.noteReadStored(ctx, deviceID, nil)
	if s, r := state(); s != "failed" || r != "ssh_failed" {
		t.Fatalf("other failure cleared: %q %q", s, r)
	}
}

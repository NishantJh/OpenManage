package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func countRecords(t *testing.T, a *app, deviceID, where string) int {
	t.Helper()
	var n int
	if err := a.db.QueryRow(context.Background(), `SELECT count(*) FROM device_records WHERE device_id=$1 AND `+where, deviceID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRecordDomains(t *testing.T) {
	for _, c := range []struct{ cat, ent, want string }{
		{"device", "device", "facts"}, {"device", "package", "facts"}, {"system", "offload", "facts"}, {"wifi", "radio state", "facts"},
		{"probe", "speedtest", "facts"},
		{"addresses", "lease", "observations"}, {"addresses", "neighbour", "observations"}, {"network", "port", "observations"}, {"network", "forwarding", "observations"}, {"network", "interface", "config"},
		{"wifi", "radio", "config"}, {"addresses", "reservation", "config"}, {"other", "uci section", "config"},
	} {
		if got := recordDomain(c.cat, c.ent); got != c.want {
			t.Errorf("%s/%s = %s, want %s", c.cat, c.ent, got, c.want)
		}
	}
}

func TestFactsFromManifestPlacesEverything(t *testing.T) {
	recs := factsFromManifest(firmwareManifest{
		Release: "24.10.0", Model: "Archer AX23", BoardName: "tplink,ax23", PackageManager: "opkg", MemTotalKB: 100,
		Packages: []firmwarePackage{{Name: "wpad", Version: "1"}, {Name: "wpad", Version: "dup"}, {Name: "luci", Version: "2", UserInstalled: true}},
		Wireless: []firmwareRadio{{Name: "radio0", Up: true, SSIDs: []string{"Home"}}},
	})
	got := map[string]deviceRecord{}
	for _, r := range recs {
		got[recordAddress(r)] = r
	}
	for _, addr := range []string{"device / device / device", "device / resources / resources", "device / package / wpad", "device / package / luci", "wifi / radio state / radio0"} {
		if _, ok := got[addr]; !ok {
			t.Errorf("missing %q", addr)
		}
	}
	if len(recs) != 5 || got["device / package / wpad"].Fields["version"] != "1" {
		t.Errorf("records=%d wpad=%v", len(recs), got["device / package / wpad"])
	}
}

// A Refresh fills the device/package bucket.
func TestRefreshStoresPackages(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	deviceID := ids["AP1"]
	read := func(context.Context, string) (refreshRead, error) {
		return refreshRead{
			ConfigText: freshRouter,
			Packages: []firmwarePackage{
				{Name: "sqm-scripts", Version: "1.0", UserInstalled: true},
				{Name: "kmod-sched-cake", Version: "2.0"},
			},
		}, nil
	}
	res := a.refreshDeviceWith(ctx, deviceID, read)
	if !res.OK {
		t.Fatalf("refresh = %+v", res)
	}
	if n := countRecords(t, a, deviceID, `category='device' AND entity='package'`); n != 2 {
		t.Fatalf("package records = %d, want 2", n)
	}
}

func TestObservationRecordsRoundTrip(t *testing.T) {
	recs := observationRecords(ipamObservation{
		Leases: []ipamLease{{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.50", Hostname: "tv"}},
		Neigh:  []ipamNeighbour{{MAC: "aa:bb:cc:00:00:02", IP: "192.168.1.51"}},
	})
	if len(recs) != 2 || recs[0].Fields["hostname"] != "tv" || recs[1].Fields["ip"] != "192.168.1.51" {
		t.Errorf("%+v", recs)
	}
}

func TestFactsIngestKeepsConfigAndSyncsDevice(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	version := func() int64 {
		var v int64
		_ = db.QueryRow(ctx, `SELECT state_version FROM device_state_meta WHERE id=1`).Scan(&v)
		return v
	}
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceBackup, deviceID, "", false, ingestWifiBase); fail != nil {
		t.Fatal(fail)
	}
	cfgRecs := countRecords(t, a, deviceID, `category NOT IN ('device') AND entity NOT IN ('lease','neighbour','radio state')`)
	// Poll: model and release. devices.model/firmware follow the stored facts.
	a.ingestFactsAs(ctx, ingestSourcePoll, deviceID, deviceInventory{Model: "Archer AX23", Firmware: "OpenWrt 24.10.0 r1", Board: "ax23", Version: "24.10.0", Distribution: "OpenWrt"})
	var model, fw string
	_ = db.QueryRow(ctx, `SELECT model, firmware FROM devices WHERE id=$1`, deviceID).Scan(&model, &fw)
	if model != "Archer AX23" || fw != "OpenWrt 24.10.0 r1" {
		t.Errorf("devices row: %q %q", model, fw)
	}
	v1 := version()
	a.ingestFactsAs(ctx, ingestSourcePoll, deviceID, deviceInventory{Model: "Archer AX23", Firmware: "OpenWrt 24.10.0 r1", Board: "ax23", Version: "24.10.0", Distribution: "OpenWrt"})
	if version() != v1 {
		t.Error("an unchanged poll moved the state version")
	}
	// Firmware inventory: same facts, plus packages. Merge keeps the poll's description.
	m := firmwareManifest{Release: "24.10.0", Model: "Archer AX23", Packages: []firmwarePackage{{Name: "wpad-basic", Version: "1"}, {Name: "luci", Version: "2"}},
		OverlayFreeKB: 500, Wireless: []firmwareRadio{{Name: "radio1", Up: true}}}
	a.ingestInventoryFacts(ctx, ingestSourceManual, deviceID, m)
	var desc string
	_ = db.QueryRow(ctx, `SELECT fields->>'release_description' FROM device_records WHERE device_id=$1 AND category='device' AND entity='device'`, deviceID).Scan(&desc)
	if desc != "OpenWrt 24.10.0 r1" {
		t.Errorf("merge lost the poll's description: %q", desc)
	}
	if n := countRecords(t, a, deviceID, `entity='package'`); n != 2 {
		t.Errorf("packages=%d", n)
	}
	var changes int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_changes WHERE device_id=$1`, deviceID).Scan(&changes)
	if changes != 0 {
		t.Errorf("first inventory made %d change rows", changes)
	}
	// Package updated and one removed: plain changes. Free space moving is not a change.
	v2 := version()
	m.Packages = []firmwarePackage{{Name: "wpad-basic", Version: "2"}}
	m.OverlayFreeKB = 400
	a.ingestInventoryFacts(ctx, ingestSourceManual, deviceID, m)
	rows, _ := db.Query(ctx, `SELECT summary FROM device_changes WHERE device_id=$1 ORDER BY summary`, deviceID)
	var got []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		got = append(got, s)
	}
	rows.Close()
	if len(got) != 2 || !strings.HasPrefix(got[0], "Package wpad-basic 1 → 2 on ") || !strings.HasPrefix(got[1], "Removed package luci from ") {
		t.Errorf("changes: %v", got)
	}
	if version() <= v2 {
		t.Error("version did not move on a package change")
	}
	// A truncated inventory never deletes packages.
	m.Truncated, m.Packages = true, nil
	a.ingestInventoryFacts(ctx, ingestSourceManual, deviceID, m)
	if n := countRecords(t, a, deviceID, `entity='package'`); n != 1 {
		t.Errorf("truncated inventory deleted packages: %d", n)
	}
	// Facts never touch config records, and a config read never touches facts.
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceBackup, deviceID, "", false, ingestWifiNew); fail != nil {
		t.Fatal(fail)
	}
	if n := countRecords(t, a, deviceID, `category='device'`); n != 3 {
		t.Errorf("config read changed facts: %d", n)
	}
	if n := countRecords(t, a, deviceID, `category NOT IN ('device') AND entity NOT IN ('lease','neighbour','radio state')`); n <= cfgRecs-1 {
		t.Errorf("config records lost: %d vs %d", n, cfgRecs)
	}
}

// Leases and neighbours survive a restart: stored by the poll, loaded into a fresh app (M5).
func TestObservationsSurviveRestart(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	obs := ipamObservation{
		Leases: []ipamLease{{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.50", Hostname: "tv"}, {MAC: "aa:bb:cc:00:00:03", IP: "192.168.1.52"}},
		Neigh:  []ipamNeighbour{{MAC: "aa:bb:cc:00:00:02", IP: "192.168.1.51"}},
	}
	a.ingestObservationsAs(ctx, ingestSourcePoll, deviceID, obs)
	// Next poll: one lease gone, a new neighbour. Replaces, not appends.
	obs.Leases = obs.Leases[:1]
	obs.Neigh = append(obs.Neigh, ipamNeighbour{MAC: "aa:bb:cc:00:00:04", IP: "192.168.1.53"})
	a.ingestObservationsAs(ctx, ingestSourcePoll, deviceID, obs)
	var changes int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_changes WHERE device_id=$1`, deviceID).Scan(&changes)
	if changes != 0 {
		t.Errorf("observations wrote %d change rows", changes)
	}
	fresh := &app{db: db}
	fresh.loadObservationsAtStartup(ctx)
	got, ok := fresh.ipamObs.get(deviceID)
	if !ok || len(got.Leases) != 1 || got.Leases[0].Hostname != "tv" || len(got.Neigh) != 2 || got.ObservedAt.IsZero() {
		t.Fatalf("after restart: ok=%v %+v", ok, got)
	}
}

// device_records is written only by the devicestate ingest files (docs/device-data.md S2).
func TestOnlyIngestWritesDeviceRecords(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || strings.HasPrefix(f, "devicestate_") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "INTO device_records") {
			t.Errorf("%s writes device_records outside the devicestate ingest files", f)
		}
	}
}

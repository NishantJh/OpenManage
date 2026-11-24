package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// The status poll's bridge address read lands in device_facts, never in a request-time lookup.
func TestInventoryReadsOwnBridgeMAC(t *testing.T) {
	inv := inventoryFromResults([]operationResult{
		{Name: "system_board", Status: "ok", Output: `{"model":"Archer AX23","board_name":"ax23","release":{"distribution":"OpenWrt","version":"24.10.0"}}`},
		{Name: "bridge_mac", Status: "ok", Output: "AA:BB:CC:00:00:01\n"},
	})
	if inv.MAC != "aa:bb:cc:00:00:01" || inv.Model != "Archer AX23" {
		t.Fatalf("inventory = %#v", inv)
	}
	// A malformed read is not stored.
	if got := parseBridgeMAC("not a mac\n"); got != "" {
		t.Fatalf("bad bridge MAC accepted: %q", got)
	}
}

// A missing br-lan is an operation error, not a health failure: the inventory keeps the board
// facts and only the MAC stays empty. The read is not part of healthOperations either.
func TestBridgeMACFailureIsBestEffort(t *testing.T) {
	for _, op := range healthOperations {
		if op.Name == "bridge_mac" {
			t.Fatal("bridge_mac must not be a health operation: a missing br-lan would degrade health")
		}
	}
	inv := inventoryFromResults([]operationResult{
		{Name: "system_board", Status: "ok", Output: `{"model":"Archer AX23","release":{"distribution":"OpenWrt","version":"24.10.0"}}`},
		{Name: "bridge_mac", Status: "error", Error: "cat: /sys/class/net/br-lan/address: No such file or directory"},
	})
	if inv.MAC != "" || inv.Model != "Archer AX23" {
		t.Fatalf("failed MAC read changed the inventory: %#v", inv)
	}
}

// A topology built with only stored MACs (no ARP rows) still places the access point.
func TestTopologyUsesStoredDeviceMAC(t *testing.T) {
	router := topoDev("router", "192.168.1.1", "router", []string{"lan1", "lan2"}, nil,
		map[string]string{macA1: "lan2"})
	ap := topoDev("ap", "192.168.1.11", "access_point", []string{"lan1"}, nil,
		map[string]string{macR: "lan1"})
	// The MACs come from the stored fact on each input, not from a neighbour row.
	router.MAC, ap.MAC = macR, macA1
	router.Obs.Neighbours, ap.Obs.Neighbours = nil, nil
	top := buildVLANTopology([]vlanDeviceInput{router, ap}, time.Now())
	if got := behindOf(top, "ap"); got != "router" {
		t.Fatalf("ap behind %q, want router", got)
	}
	for _, l := range top.Links {
		if l.DeviceID == "ap" && (l.Port != "lan2" || l.MACHint == "") {
			t.Fatalf("link = %#v", l)
		}
	}
}

// The path test and AP apply read the stored MAC, not an ARP table.
func TestVLANAddressMACsUsesStoredFacts(t *testing.T) {
	devices := []vlanPlanInput{
		{Address: "192.168.1.1", MAC: macR, Obs: vlanObservation{Neighbours: map[string]string{}}},
		{Address: "192.168.1.11", Obs: vlanObservation{Neighbours: map[string]string{"192.168.1.99": "aa:bb:cc:00:00:99"}}},
	}
	got := vlanAddressMACs(devices)
	if got["192.168.1.1"] != macR {
		t.Fatalf("stored MAC not used: %#v", got)
	}
	if _, ok := got["192.168.1.11"]; ok {
		t.Fatalf("an ARP row was used instead of the fact: %#v", got)
	}
}

// The row and its MAC survive a new app instance (a restart) and drive the topology reader.
func TestDeviceFactsSurviveRestart(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	ctx := context.Background()
	a := &app{db: db}
	var id string
	if err := db.QueryRow(ctx, `INSERT INTO devices(name,address,role) VALUES('Router','192.168.1.1','router') RETURNING id::text`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO device_credentials(device_id,username,private_key_ciphertext,host_key_fingerprint)
		VALUES($1,'root','\x00','SHA256:test')`, id); err != nil {
		t.Fatal(err)
	}
	if err := a.storeDeviceFacts(ctx, ingestSourcePoll, id, "AA:BB:CC:00:00:01"); err != nil {
		t.Fatal(err)
	}

	restarted := &app{db: db}
	devices, status, msg := restarted.loadVLANTopologyDevices(ctx)
	if status != 0 || msg != "" || len(devices) != 1 || devices[0].MAC != "aa:bb:cc:00:00:01" {
		t.Fatalf("devices = %#v status=%d msg=%q", devices, status, msg)
	}
	// C3's resolver reads the same stored MAC instead of walking ARP tables.
	in, _, err := restarted.linkNetworkInput(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range in.Devices {
		if d.ID == id && d.MAC != "aa:bb:cc:00:00:01" {
			t.Fatalf("resolver device MAC = %q", d.MAC)
		}
	}
	var mac, source string
	if err := db.QueryRow(ctx, `SELECT mac, source FROM device_facts WHERE device_id=$1`, id).Scan(&mac, &source); err != nil {
		t.Fatal(err)
	}
	if mac != "aa:bb:cc:00:00:01" || source != ingestSourcePoll {
		t.Fatalf("stored facts = %q %q", mac, source)
	}
}

// The migration is additive and safe to run twice; it backfills a MAC from stored ARP rows and
// does not add the model/release/port columns device_records already owns.
func TestDeviceFactsMigrationBackfillsMAC(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	var id string
	if err := db.QueryRow(ctx, `INSERT INTO devices(name,address,role) VALUES('AP','192.168.1.10','access_point') RETURNING id::text`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO device_records(device_id,category,entity,key,fields,source,read_at)
		VALUES($1,'network','arp','192.168.1.10','{"mac":"AA:BB:CC:00:00:10"}','refresh',NOW())`, id); err != nil {
		t.Fatal(err)
	}
	// Clear the row the migration made on the empty database, so the backfill runs over the seed.
	if _, err := db.Exec(ctx, `DELETE FROM device_facts`); err != nil {
		t.Fatal(err)
	}
	mig, err := os.ReadFile("migrations/100_device_facts.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := db.Exec(ctx, string(mig)); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}
	var mac string
	if err := db.QueryRow(ctx, `SELECT mac FROM device_facts WHERE device_id=$1`, id).Scan(&mac); err != nil {
		t.Fatal(err)
	}
	if mac != "aa:bb:cc:00:00:10" {
		t.Fatalf("backfilled mac = %q", mac)
	}
	var cols int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'device_facts'
			AND column_name IN ('model','release','port_count','radio_count')`).Scan(&cols); err != nil {
		t.Fatal(err)
	}
	if cols != 0 {
		t.Fatalf("device_facts copied %d fact column(s) that device_records owns", cols)
	}
	if !strings.Contains(strings.ToLower(string(mig)), "create table if not exists") {
		t.Fatal("migration must stay additive")
	}
}

package main

import (
	"context"
	"encoding/hex"
	"testing"
)

// Usage reads each device's uplink port from the connections store, never a forwarding table.
func TestDeviceLinkPortReadsStore(t *testing.T) {
	links := []networkLink{
		{ChildKind: linkDevice, ChildID: "router", ParentKind: linkInternet, Medium: mediumCable, State: linkInferred},
		{ChildKind: linkDevice, ChildID: "ap", ChildPort: "lan1", ParentKind: linkDevice, ParentID: "router", ParentPort: "lan2", Medium: mediumCable, State: linkInferred},
		{ChildKind: linkClient, ChildID: "c1", ParentKind: linkDevice, ParentID: "ap", ParentPort: "lan3", Medium: mediumCable, State: linkInferred},
	}
	if got := deviceLinkPort(links, "ap"); got != "lan1" {
		t.Fatalf("ap uplink = %q, want lan1", got)
	}
	if got := deviceLinkPort(links, "missing"); got != "" {
		t.Fatalf("unknown device uplink = %q, want empty", got)
	}
	// A client row must never answer for a device.
	if got := deviceLinkPort(links, "c1"); got != "" {
		t.Fatalf("client answered as device: %q", got)
	}
}

// The VLAN plan, path test and AP apply read the router-to-device path from the store (C7b):
// ports at both ends of every hop, the switch on the path, and the medium.
func TestNetworkPathReadsStore(t *testing.T) {
	links := []networkLink{
		{ChildKind: linkDevice, ChildID: "router", ParentKind: linkInternet, Medium: mediumCable, State: linkInferred},
		{ChildKind: linkDevice, ChildID: "ap", ChildPort: "lan1", ParentKind: linkDevice, ParentID: "router", ParentPort: "lan2", Medium: mediumCable, State: linkInferred},
		{ChildKind: linkSwitch, ChildID: "sw", ChildPort: "port 1", ParentKind: linkDevice, ParentID: "router", ParentPort: "lan3", Medium: mediumCable, State: linkConfirmed},
		{ChildKind: linkDevice, ChildID: "ap2", ChildPort: "lan1", ParentKind: linkSwitch, ParentID: "sw", ParentPort: "port 4", Medium: mediumCable, State: linkInferred},
		{ChildKind: linkDevice, ChildID: "ap3", ChildPort: "lan1", ParentKind: linkDevice, ParentID: "ap2", ParentPort: "lan2", Medium: mediumCable, State: linkInferred},
		{ChildKind: linkDevice, ChildID: "wireless", ChildPort: "wlan0", ParentKind: linkDevice, ParentID: "router", ParentPort: "lan4", Medium: mediumWifiBackhaul, State: linkInferred},
	}
	names := map[string]string{
		linkDevice + "\x00router": "Router", linkDevice + "\x00ap": "Attic AP",
		linkSwitch + "\x00sw": "Hall switch", linkDevice + "\x00ap2": "Office AP",
		linkDevice + "\x00ap3": "Garage AP",
	}
	path, ok := networkPath(links, "router", "ap", names)
	if !ok || len(path) != 1 {
		t.Fatalf("direct path = %#v ok=%v", path, ok)
	}
	if rp, up, ok := pathPortsFromRouter(path, "router"); !ok || rp != "lan2" || up != "lan1" {
		t.Fatalf("direct ports = %q %q ok=%v", rp, up, ok)
	}
	path, ok = networkPath(links, "router", "ap2", names)
	if !ok || len(path) != 2 {
		t.Fatalf("switch path = %#v ok=%v", path, ok)
	}
	if path[0].ChildKind != linkSwitch || path[0].ChildName != "Hall switch" || path[0].ChildPort != "port 1" {
		t.Fatalf("switch hop = %#v", path[0])
	}
	if path[1].ParentKind != linkSwitch || path[1].ParentName != "Hall switch" || path[1].ParentPort != "port 4" {
		t.Fatalf("switch side hop = %#v", path[1])
	}
	if rp, up, ok := pathPortsFromRouter(path, "router"); !ok || rp != "lan3" || up != "lan1" {
		t.Fatalf("switch ports = %q %q ok=%v", rp, up, ok)
	}
	path, ok = networkPath(links, "router", "ap3", names)
	if !ok || len(path) != 3 || path[2].ParentID != "ap2" || path[2].ParentPort != "lan2" {
		t.Fatalf("daisy path = %#v ok=%v", path, ok)
	}
	if _, ok := networkPath(links, "router", "missing", names); ok {
		t.Fatal("a device with no stored link must not get a path")
	}
	// A Wi-Fi backhaul path is complete but not usable for tagged VLANs.
	path, ok = networkPath(links, "router", "wireless", names)
	if !ok || !pathHasWifiBackhaul(path) {
		t.Fatalf("wireless path = %#v ok=%v", path, ok)
	}
	if _, _, ok := pathPortsFromRouter(path, "router"); ok {
		t.Fatal("a wireless path must not give usable ports")
	}
	// A "not sure" hop blocks the plan instead of guessing.
	links[1].State = linkUnknown
	path, ok = networkPath(links, "router", "ap", names)
	if !ok {
		t.Fatal("the path itself is still walkable")
	}
	if _, _, ok := pathPortsFromRouter(path, "router"); ok {
		t.Fatal("an unknown hop must not give usable ports")
	}
}

// The wiring claim check's evidence is resolved by the connections module with no confirmed
// links applied, so the user's own row cannot hide what the devices see (C7c).
func TestObservedDeviceUplinksIgnoreConfirmedRow(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	a := &app{db: db}
	const routerMAC, apMAC = "aa:bb:cc:00:00:01", "aa:bb:cc:00:00:10"
	var routerID, apID string
	if err := db.QueryRow(ctx, `INSERT INTO devices(name,address,role) VALUES('Router','10.0.0.1','router') RETURNING id::text`).Scan(&routerID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO devices(name,address,role) VALUES('Attic AP','10.0.0.10','access_point') RETURNING id::text`).Scan(&apID); err != nil {
		t.Fatal(err)
	}
	arrp := map[string]string{"10.0.0.1": routerMAC, "10.0.0.10": apMAC}
	a.ingestPortObservation(ctx, ingestSourcePoll, routerID, vlanObservation{
		Kinds:      map[string]string{"br-lan": "bridge", "lan2": "ethernet"},
		Neighbours: arrp, FDB: map[string]string{apMAC: "lan2"},
	})
	a.ingestPortObservation(ctx, ingestSourcePoll, apID, vlanObservation{
		Kinds:      map[string]string{"br-lan": "bridge", "lan1": "ethernet"},
		Neighbours: arrp, FDB: map[string]string{routerMAC: "lan1"},
	})
	// A user-set link names a different port; the devices-only answer must still say lan1.
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := setLink(ctx, tx, networkLink{ChildKind: linkDevice, ChildID: apID, ChildPort: "lan3",
		ParentKind: linkDevice, ParentID: routerID, ParentPort: "lan4", Source: linkSourceWiring}, ""); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := a.observedDeviceUplinks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ap, ok := got[apID]
	if !ok || !ap.Known || ap.Port != "lan1" || ap.Medium != mediumCable {
		t.Fatalf("observed AP uplink = %#v", ap)
	}
	if _, ok := got[routerID]; ok {
		t.Fatal("the router must have no uplink")
	}
}

// The usage poll reads the AP's uplink from the connections store, not the older wiring
// column: a stale device_uplinks.local_port must not decide which ports hold clients.
func TestUsagePollUsesStoreUplinkNotDeviceWiring(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	ctx := context.Background()
	a := &app{db: db}
	var id string
	if err := db.QueryRow(ctx, `INSERT INTO devices(name,address,role)
		VALUES('Attic AP','10.0.0.10','access_point') RETURNING id::text`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO device_uplinks(device_id,kind,local_port)
		VALUES($1,'router','lan2')`, id); err != nil {
		t.Fatal(err)
	}
	// The module says lan1 is the uplink, the opposite of the stale wiring value.
	if _, err := db.Exec(ctx, `INSERT INTO network_links
		(child_kind,child_id,child_port,parent_kind,parent_id,parent_port,medium,state,confidence,source)
		VALUES('device',$1,'lan1','device','router','lan4','cable','inferred',50,'fdb')`, id); err != nil {
		t.Fatal(err)
	}
	output := "brport br-lan lan1 1\nbrport br-lan lan2 2\n" +
		"fdb br-lan aa:bb:cc:00:00:51 01 00\n" + // on the uplink: not a client of this AP
		"fdb br-lan aa:bb:cc:00:00:52 02 00\n" // on a spare port: local
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.storePolledWiredClients(ctx, tx, id, output); err != nil {
		tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	uplinkID := hex.EncodeToString(clientKey(key, "aa:bb:cc:00:00:51"))
	localID := hex.EncodeToString(clientKey(key, "aa:bb:cc:00:00:52"))
	if n := linkCount(t, db, `child_kind='client' AND child_id=$1`, uplinkID); n != 0 {
		t.Fatal("a client on the stored uplink port was claimed")
	}
	if n := linkCount(t, db, `child_kind='client' AND child_id=$1`, localID); n != 1 {
		t.Fatal("a client on a local port was not claimed")
	}
}

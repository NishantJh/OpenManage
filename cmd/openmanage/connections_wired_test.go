package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The plain-words place is shared by Usage, IPAM and the Map, so it has one shape.
func TestClientAttachmentText(t *testing.T) {
	cases := map[string]string{
		pluggedText("Router", "lan1"):   "Plugged into Router, port lan1",
		pluggedText("Hall AP", ""):      "Plugged into Hall AP, port unknown",
		pluggedText("", "lan1"):         "",
		behindSwitchText("Hall switch"): "Behind Hall switch, port unknown",
		behindSwitchText("a switch"):    "Behind a switch, port unknown",
		behindSwitchText(""):            "Behind a switch, port unknown",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("text = %q, want %q", got, want)
		}
	}
}

func wiredTestDevices(t *testing.T, a *app, names ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for i, name := range names {
		var id string
		if err := a.db.QueryRow(context.Background(),
			`INSERT INTO devices(name,address,role) VALUES($1,$2,$3) RETURNING id::text`,
			name, fmt.Sprintf("10.0.0.%d", i+1), "access_point").Scan(&id); err != nil {
			t.Fatal(err)
		}
		out[name] = id
	}
	return out
}

func saveWiredLinks(t *testing.T, a *app, deviceID, role, uplink string, ports portMACs) {
	t.Helper()
	ctx := context.Background()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := storeWiredClientLinks(ctx, tx, deviceID, role, uplink, ports); err != nil {
		tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// The place is a stored row, so a new app instance (a restart) reads it back with no memory.
func TestWiredClientLinksSurviveRestart(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	devices := wiredTestDevices(t, a, "Hall AP")
	hall := devices["Hall AP"]
	const mac = "aa:bb:cc:00:00:11"
	saveWiredLinks(t, a, hall, "access_point", "lan1", portMACs{"lan2": []string{mac}})

	restarted := &app{db: db}
	atts, err := restarted.loadClientAttachments(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	at := atts[encodeKey(key, mac)]
	if !strings.Contains(strings.ToLower(at.Text), "plugged into hall ap") || at.DeviceID != hall || at.Port != "lan2" {
		t.Fatalf("stored place = %#v", at)
	}
	list := []usageInterface{{DeviceID: hall, DeviceName: "Hall AP", Name: "lan2", Kind: "port"}}
	restarted.fillPortClients(context.Background(), list)
	if len(list[0].Clients) != 1 || !strings.Contains(strings.ToLower(list[0].Clients[0].Attachment), "plugged into hall ap") {
		t.Fatalf("usage row = %#v", list[0].Clients)
	}
}

// A switch on the device's port means the client's own switch port is unknown.
func TestWiredClientBehindSwitchSaysPortUnknown(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	devices := wiredTestDevices(t, a, "Router")
	router := devices["Router"]
	var sw string
	if err := db.QueryRow(context.Background(), `INSERT INTO network_switches(name) VALUES('Hall switch') RETURNING id::text`).Scan(&sw); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tx, _ := db.Begin(ctx)
	if err := setLink(ctx, tx, networkLink{ChildKind: linkSwitch, ChildID: sw, ParentKind: linkDevice, ParentID: router, ParentPort: "lan2"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	const mac = "aa:bb:cc:00:00:22"
	saveWiredLinks(t, a, router, "router", "", portMACs{"lan2": []string{mac}})
	key, _ := encryptionKey()
	atts, err := a.loadClientAttachments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	at := atts[encodeKey(key, mac)]
	if at.Text != "Behind Hall switch, port unknown" || at.BehindSwitch != "Hall switch" {
		t.Fatalf("behind switch = %#v", at)
	}
}

// An AP's own local port beats the router's uplink claim while the AP keeps seeing the client.
func TestWiredClientAPOwnsTheRouterUplink(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	d := wiredTestDevices(t, a, "Router", "Hall AP")
	const mac = "aa:bb:cc:00:00:33"
	saveWiredLinks(t, a, d["Router"], "router", "", portMACs{"lan2": []string{mac}})
	saveWiredLinks(t, a, d["Hall AP"], "access_point", "lan1", portMACs{"lan3": []string{mac}})
	// The router polls again: the fresh AP claim stays.
	saveWiredLinks(t, a, d["Router"], "router", "", portMACs{"lan2": []string{mac}})
	key, _ := encryptionKey()
	atts, err := a.loadClientAttachments(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	at := atts[encodeKey(key, mac)]
	if at.DeviceID != d["Hall AP"] || at.Port != "lan3" {
		t.Fatalf("owner = %#v, want the AP's local port", at)
	}
}

// Once the AP stops seeing the client, a router poll may take the place back after the stale
// window.
func TestWiredClientAPClaimGoesStale(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	d := wiredTestDevices(t, a, "Router", "Hall AP")
	const mac = "aa:bb:cc:00:00:36"
	key, _ := encryptionKey()
	id := encodeKey(key, mac)
	saveWiredLinks(t, a, d["Router"], "router", "", portMACs{"lan2": []string{mac}})
	saveWiredLinks(t, a, d["Hall AP"], "access_point", "lan1", portMACs{"lan3": []string{mac}})
	if _, err := db.Exec(context.Background(), `UPDATE network_links SET last_seen=NOW() - INTERVAL '20 minutes'
		WHERE child_kind='client' AND child_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	saveWiredLinks(t, a, d["Router"], "router", "", portMACs{"lan2": []string{mac}})
	var parent string
	if err := db.QueryRow(context.Background(), `SELECT parent_id FROM network_links WHERE child_kind='client' AND child_id=$1`, id).Scan(&parent); err != nil {
		t.Fatal(err)
	}
	if parent != d["Router"] {
		t.Fatalf("parent = %q, want the router after the AP claim went stale", parent)
	}
}

// A user's confirmed client row is never overwritten by a poll, and its freshness is refreshed.
func TestWiredClientConfirmedRowSurvivesPoll(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	d := wiredTestDevices(t, a, "Router", "Hall AP")
	const mac = "aa:bb:cc:00:00:35"
	key, _ := encryptionKey()
	id := encodeKey(key, mac)
	ctx := context.Background()
	tx, _ := db.Begin(ctx)
	if err := setLink(ctx, tx, networkLink{ChildKind: linkClient, ChildID: id, ParentKind: linkDevice,
		ParentID: d["Hall AP"], ParentPort: "lan4", Source: linkSourceWiring}, ""); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE network_links SET last_seen=NOW() - INTERVAL '2 hours'
		WHERE child_kind='client' AND child_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	saveWiredLinks(t, a, d["Router"], "router", "", portMACs{"lan2": []string{mac}})
	var state, parent, port string
	var lastSeen time.Time
	if err := db.QueryRow(ctx, `SELECT state,parent_id,parent_port,last_seen FROM network_links
		WHERE child_kind='client' AND child_id=$1`, id).Scan(&state, &parent, &port, &lastSeen); err != nil {
		t.Fatal(err)
	}
	if state != linkConfirmed || parent != d["Hall AP"] || port != "lan4" {
		t.Fatalf("confirmed row changed: %s %s %s", state, parent, port)
	}
	if time.Since(lastSeen) > time.Minute {
		t.Fatalf("confirmed row was not refreshed: %v", lastSeen)
	}
	// A confirmed row does not expire out of the reader either.
	if _, err := db.Exec(ctx, `UPDATE network_links SET last_seen=NOW() - INTERVAL '3 hours'
		WHERE child_kind='client' AND child_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	atts, err := a.loadClientAttachments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if at := atts[id]; at.DeviceID != d["Hall AP"] {
		t.Fatalf("confirmed row expired: %#v", at)
	}
}

// Every poll observation is evidence, even when a confirmed or better row wins (S5).
func TestWiredClientObservationsAreEvidence(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	d := wiredTestDevices(t, a, "Router")
	const mac = "aa:bb:cc:00:00:37"
	key, _ := encryptionKey()
	saveWiredLinks(t, a, d["Router"], "router", "", portMACs{"lan2": []string{mac}})
	var n int
	if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM network_link_evidence
		WHERE child_kind='client' AND child_id=$1 AND parent_id=$2 AND source=$3`,
		encodeKey(key, mac), d["Router"], linkSourceFDB).Scan(&n); err != nil || n != 1 {
		t.Fatalf("evidence rows = %d, err %v", n, err)
	}
}

// Housekeeping removes only old inferred client rows, never a confirmed one.
func TestPruneClientLinksKeepsConfirmed(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	d := wiredTestDevices(t, a, "Router")
	ctx := context.Background()
	oldID, recentID := strings.Repeat("a", 64), strings.Repeat("b", 64)
	confirmedID := strings.Repeat("c", 64)
	for _, q := range []string{
		`INSERT INTO network_links(child_kind,child_id,parent_kind,parent_id,parent_port,state,confidence,source,last_seen)
		 VALUES('client','` + oldID + `','device','` + d["Router"] + `','lan1','inferred',60,'fdb',NOW() - INTERVAL '31 days')`,
		`INSERT INTO network_links(child_kind,child_id,parent_kind,parent_id,parent_port,state,confidence,source,last_seen)
		 VALUES('client','` + recentID + `','device','` + d["Router"] + `','lan1','inferred',60,'fdb',NOW() - INTERVAL '2 days')`,
		`INSERT INTO network_links(child_kind,child_id,parent_kind,parent_id,parent_port,state,confidence,source,last_seen)
		 VALUES('client','` + confirmedID + `','device','` + d["Router"] + `','lan1','confirmed',100,'wiring',NOW() - INTERVAL '90 days')`,
	} {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if n := a.pruneClientLinks(ctx); n != 1 {
		t.Fatalf("pruned %d client row(s), want 1", n)
	}
	if linkCount(t, db, `child_id=$1`, oldID) != 0 {
		t.Fatal("old inferred row survived")
	}
	if linkCount(t, db, `child_id=ANY($1)`, []string{recentID, confirmedID}) != 2 {
		t.Fatal("recent or confirmed row was pruned")
	}
}

// A failed role/uplink read skips client links and leaves the counters transaction usable.
func TestUsagePollToleratesRoleReadFailure(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	ctx := context.Background()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := a.storePolledWiredClients(ctx, tx, "00000000-0000-0000-0000-000000000000", "brport br-lan lan1 1\nfdb br-lan aa:bb:cc:00:00:51 01 00\n"); err != nil {
		t.Fatalf("a missing device must not fail the poll: %v", err)
	}
	if linkCount(t, db, `child_kind='client'`) != 0 {
		t.Fatal("links were stored without a role")
	}
}

// A broken attachment read must not blank the address list (nit: no 500 on Addresses).
func TestIPAMToleratesAttachmentReadFailure(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `ALTER TABLE network_links RENAME TO network_links_hidden`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = db.Exec(ctx, `ALTER TABLE network_links_hidden RENAME TO network_links`) }()
	in, status, msg := a.loadIPAMInputs(ctx)
	if status != 0 || msg != "" {
		t.Fatalf("attachment failure became an API error: %d %q", status, msg)
	}
	if in.Attachments == nil || len(in.Attachments) != 0 {
		t.Fatalf("attachments = %#v", in.Attachments)
	}
}

// A wired-only client has no wifi_clients row; its lease name and masked MAC still show (B1).
func TestWiredClientFallbackNameAndMACHint(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	d := wiredTestDevices(t, a, "Router")
	ctx := context.Background()
	const named, unnamed = "aa:bb:cc:00:00:41", "aa:bb:cc:00:00:42"
	saveWiredLinks(t, a, d["Router"], "router", "", portMACs{"lan1": []string{named, unnamed}})
	if _, err := db.Exec(ctx, `INSERT INTO device_records(device_id,category,entity,key,fields,source,read_at)
		VALUES($1,'addresses','lease',$2,jsonb_build_object('ip','192.168.1.41','hostname','hall-printer'),'poll',NOW())`,
		d["Router"], named); err != nil {
		t.Fatal(err)
	}
	// The unnamed one still has a neighbour row, so its masked MAC is known even without a lease.
	if _, err := db.Exec(ctx, `INSERT INTO device_records(device_id,category,entity,key,fields,source,read_at)
		VALUES($1,'addresses','neighbour',$2,jsonb_build_object('ip','192.168.1.42'),'poll',NOW())`,
		d["Router"], unnamed); err != nil {
		t.Fatal(err)
	}
	list := []usageInterface{{DeviceID: d["Router"], DeviceName: "Router", Name: "lan1", Kind: "port"}}
	a.fillPortClients(ctx, list)
	if len(list[0].Clients) != 2 {
		t.Fatalf("clients = %#v", list[0].Clients)
	}
	// Both masked hints are equal (only the first three bytes show), so tell them apart by name.
	var namedSeen, unnamedSeen bool
	for _, c := range list[0].Clients {
		if c.MACHint != maskMAC(named) {
			t.Fatalf("client hint = %#v", c)
		}
		switch c.Name {
		case "hall-printer":
			namedSeen = true
		case "":
			unnamedSeen = true
		default:
			t.Fatalf("unexpected name in %#v", c)
		}
	}
	if !namedSeen || !unnamedSeen {
		t.Fatalf("named=%v unnamed=%v in %#v", namedSeen, unnamedSeen, list[0].Clients)
	}
}

// An AP's uplink port carries the whole LAN, so it claims nothing on that port.
func TestWiredClientAPUplinkIgnored(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	d := wiredTestDevices(t, a, "Garage AP")
	saveWiredLinks(t, a, d["Garage AP"], "access_point", "lan1", portMACs{"lan1": []string{"aa:bb:cc:00:00:44"}})
	if n := linkCount(t, db, `child_kind='client'`); n != 0 {
		t.Fatalf("uplink port stored %d client link(s)", n)
	}
}

// IPAM shows the same phrase for an address whose MAC has a stored place.
func TestIPAMShowsWiredAttachment(t *testing.T) {
	now := time.Now()
	const mac = "aa:bb:cc:00:00:55"
	in := ipamInputs{
		Observations: []ipamObsInput{{Name: "Router", Obs: ipamObservation{ObservedAt: now, Neigh: []ipamNeighbour{{MAC: mac, IP: "192.168.1.55"}}}}},
		Attachments:  map[string]string{mac: "Plugged into Hall AP, port lan3"},
		Now:          now,
	}
	v := buildIPAMView(in)
	if len(v.Addresses) != 1 || v.Addresses[0].Attachment != "Plugged into Hall AP, port lan3" {
		t.Fatalf("ipam rows = %#v", v.Addresses)
	}
}

// encodeKey is the short test spelling of the stored client id.
func encodeKey(key []byte, mac string) string {
	return hex.EncodeToString(clientKey(key, mac))
}

// A conflict row is still the user's link with contradicting evidence: a poll must refresh
// last_seen and never overwrite state back to inferred.
func TestWiredClientConflictRowSurvivesPoll(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	d := wiredTestDevices(t, a, "Router", "Hall AP")
	const mac = "aa:bb:cc:00:00:61"
	key, _ := encryptionKey()
	id := encodeKey(key, mac)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `INSERT INTO network_links
		(child_kind,child_id,child_port,parent_kind,parent_id,parent_port,medium,state,confidence,source,last_seen)
		VALUES('client',$1,'','device',$2,'lan4','cable','conflict',20,'wiring',NOW() - INTERVAL '2 hours')`,
		id, d["Hall AP"]); err != nil {
		t.Fatal(err)
	}
	saveWiredLinks(t, a, d["Router"], "router", "", portMACs{"lan2": []string{mac}})
	var state, parent, port string
	var lastSeen time.Time
	if err := db.QueryRow(ctx, `SELECT state,parent_id,parent_port,last_seen FROM network_links
		WHERE child_kind='client' AND child_id=$1`, id).Scan(&state, &parent, &port, &lastSeen); err != nil {
		t.Fatal(err)
	}
	if state != linkConflict || parent != d["Hall AP"] || port != "lan4" {
		t.Fatalf("conflict row changed: %s %s %s", state, parent, port)
	}
	if time.Since(lastSeen) > time.Minute {
		t.Fatalf("conflict row last_seen was not refreshed: %v", lastSeen)
	}
}

// In a three-hop chain (Router -> AP1 -> AP2 -> client), polling in any order keeps AP2 as the
// owner instead of flipping between AP1 and AP2.
func TestWiredClientDaisyChainAPStable(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	d := wiredTestDevices(t, a, "Router", "AP1", "AP2")
	ctx := context.Background()
	if _, err := db.Exec(ctx, `UPDATE devices SET role='router' WHERE id=$1`, d["Router"]); err != nil {
		t.Fatal(err)
	}
	tx, _ := db.Begin(ctx)
	if err := setLink(ctx, tx, networkLink{ChildKind: linkDevice, ChildID: d["AP1"], ChildPort: "lan1",
		ParentKind: linkDevice, ParentID: d["Router"], ParentPort: "lan2", Source: linkSourceWiring}, ""); err != nil {
		t.Fatal(err)
	}
	if err := setLink(ctx, tx, networkLink{ChildKind: linkDevice, ChildID: d["AP2"], ChildPort: "lan1",
		ParentKind: linkDevice, ParentID: d["AP1"], ParentPort: "lan3", Source: linkSourceWiring}, ""); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	const mac = "aa:bb:cc:00:00:62"
	key, _ := encryptionKey()
	id := encodeKey(key, mac)
	for poll := 0; poll < 3; poll++ {
		saveWiredLinks(t, a, d["Router"], "router", "", portMACs{"lan2": []string{mac}})
		saveWiredLinks(t, a, d["AP1"], "access_point", "lan1", portMACs{"lan3": []string{mac}})
		saveWiredLinks(t, a, d["AP2"], "access_point", "lan1", portMACs{"lan4": []string{mac}})
		saveWiredLinks(t, a, d["AP1"], "access_point", "lan1", portMACs{"lan3": []string{mac}})
		saveWiredLinks(t, a, d["Router"], "router", "", portMACs{"lan2": []string{mac}})
		var parent, port string
		if err := db.QueryRow(ctx, `SELECT parent_id,parent_port FROM network_links WHERE child_kind='client' AND child_id=$1`, id).Scan(&parent, &port); err != nil {
			t.Fatal(err)
		}
		if parent != d["AP2"] || port != "lan4" {
			t.Fatalf("poll %d: owner = %s %s, want AP2 lan4", poll, parent, port)
		}
	}
}

// An AP without device_uplinks.local_port falls back to network_links.child_port; an AP with
// neither still reports no clients.
func TestStorePolledWiredClientsUsesNetworkLinkChildPortFallback(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	d := wiredTestDevices(t, a, "Router", "Linked AP", "Unlinked AP")
	ctx := context.Background()
	if _, err := db.Exec(ctx, `UPDATE devices SET role='router' WHERE id=$1`, d["Router"]); err != nil {
		t.Fatal(err)
	}
	// Linked AP has only a network_links.child_port (no device_uplinks row).
	if _, err := db.Exec(ctx, `INSERT INTO network_links
		(child_kind,child_id,child_port,parent_kind,parent_id,parent_port,medium,state,confidence,source)
		VALUES('device',$1,'lan1','device',$2,'lan2','cable','inferred',85,'fdb')`,
		d["Linked AP"], d["Router"]); err != nil {
		t.Fatal(err)
	}
	// brport lan1=1 (uplink), lan2=2 (local); MACs on both ports.
	output := "brport br-lan lan1 1\nbrport br-lan lan2 2\n" +
		"fdb br-lan aa:bb:cc:00:00:71 01 00\n" +
		"fdb br-lan aa:bb:cc:00:00:72 02 00\n"
	for _, devID := range []string{d["Linked AP"], d["Unlinked AP"]} {
		tx, err := db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.storePolledWiredClients(ctx, tx, devID, output); err != nil {
			tx.Rollback(ctx)
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	key, _ := encryptionKey()
	if n := linkCount(t, db, `child_kind='client' AND parent_id=$1`, d["Unlinked AP"]); n != 0 {
		t.Fatalf("unlinked AP stored %d client(s), want 0", n)
	}
	if n := linkCount(t, db, `child_kind='client' AND child_id=$1`, encodeKey(key, "aa:bb:cc:00:00:71")); n != 0 {
		t.Fatalf("uplink port MAC was stored on Linked AP")
	}
	var parent, port string
	if err := db.QueryRow(ctx, `SELECT parent_id,parent_port FROM network_links WHERE child_kind='client' AND child_id=$1`,
		encodeKey(key, "aa:bb:cc:00:00:72")).Scan(&parent, &port); err != nil {
		t.Fatal(err)
	}
	if parent != d["Linked AP"] || port != "lan2" {
		t.Fatalf("linked AP client = %s %s, want Linked AP lan2", parent, port)
	}
}

// Chained switches (SwitchB -> SwitchA -> device) resolve the root device and port.
func TestResolveSwitchRootChained(t *testing.T) {
	t.Parallel()
	sw := map[string]switchParentRow{
		"sw-a": {name: "Switch A", parentKind: linkDevice, parentID: "dev-router", port: "lan2"},
		"sw-b": {name: "Switch B", parentKind: linkSwitch, parentID: "sw-a", port: "port4"},
		"sw-c": {name: "Switch C", parentKind: linkSwitch, parentID: "sw-b", port: "port2"},
		"loop": {name: "Loop", parentKind: linkSwitch, parentID: "loop", port: "port1"},
	}
	if dev, port := resolveSwitchRoot("sw-c", sw); dev != "dev-router" || port != "lan2" {
		t.Fatalf("sw-c root = (%q, %q), want (dev-router, lan2)", dev, port)
	}
	if dev, port := resolveSwitchRoot("loop", sw); dev != "" || port != "" {
		t.Fatalf("loop root = (%q, %q), want empty", dev, port)
	}
}

func TestWiredClientBehindChainedSwitchResolvesRootDevice(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	a := &app{db: db}
	d := wiredTestDevices(t, a, "Router")
	ctx := context.Background()
	var swA, swB string
	if err := db.QueryRow(ctx, `INSERT INTO network_switches(name) VALUES('Switch A') RETURNING id::text`).Scan(&swA); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO network_switches(name) VALUES('Switch B') RETURNING id::text`).Scan(&swB); err != nil {
		t.Fatal(err)
	}
	const mac = "aa:bb:cc:00:00:81"
	key, _ := encryptionKey()
	id := encodeKey(key, mac)
	tx, _ := db.Begin(ctx)
	if err := setLink(ctx, tx, networkLink{ChildKind: linkSwitch, ChildID: swA, ParentKind: linkDevice, ParentID: d["Router"], ParentPort: "lan3"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := setLink(ctx, tx, networkLink{ChildKind: linkSwitch, ChildID: swB, ParentKind: linkSwitch, ParentID: swA, ParentPort: "port4"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := setLink(ctx, tx, networkLink{ChildKind: linkClient, ChildID: id, ParentKind: linkSwitch, ParentID: swB}, ""); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	atts, err := a.loadClientAttachments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	at := atts[id]
	if at.BehindSwitch != "Switch B" || at.DeviceID != d["Router"] || at.Port != "lan3" {
		t.Fatalf("chained switch attachment = %#v, want Switch B via Router lan3", at)
	}
}

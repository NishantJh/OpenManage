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

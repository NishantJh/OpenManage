package main

import (
	"context"
	"reflect"
	"testing"
	"time"
)

const topoTestObs = `release 25.12.6
kind lan1 ethernet
link lan1 up 1000
kind eth0 conduit
link eth0 up 1000
brport br-lan lan1 1
neigh 192.168.1.20 aa:bb:cc:00:00:20
route 192.168.1.0/24
fdb br-lan AA:BB:CC:00:00:01 01 00
`

const topoTestCfg = `package network

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'

config interface 'lan'
	option device 'br-lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'

package system

config system
	option hostname 'router'
`

func TestPortObservationRoundTrip(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	obs := parseVLANObservation(topoTestObs)
	a.ingestPortObservation(ctx, ingestSourceRefresh, deviceID, obs)
	got, at, err := a.loadPortObservations(ctx, []string{deviceID})
	if err != nil || at[deviceID].IsZero() {
		t.Fatalf("load: %v at=%v", err, at)
	}
	if !reflect.DeepEqual(got[deviceID], obs) {
		t.Errorf("stored %+v, want %+v", got[deviceID], obs)
	}
	var v1 int64
	_ = db.QueryRow(ctx, `SELECT state_version FROM device_state_meta WHERE id=1`).Scan(&v1)
	// The client poll replaces only its own records; a port read replaces only port records.
	a.ingestObservationsAs(ctx, ingestSourcePoll, deviceID, ipamObservation{Leases: []ipamLease{{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.50"}}})
	if n := countRecords(t, a, deviceID, `category='network'`); n < 5 {
		t.Errorf("client poll deleted port records: %d", n)
	}
	obs.FDB = map[string]string{}
	obs.Routes = nil
	a.ingestPortObservation(ctx, ingestSourceRefresh, deviceID, obs)
	if n := countRecords(t, a, deviceID, `category='addresses' AND entity='lease'`); n != 1 {
		t.Errorf("port read deleted leases: %d", n)
	}
	got, _, _ = a.loadPortObservations(ctx, []string{deviceID})
	if len(got[deviceID].FDB) != 0 || len(got[deviceID].Routes) != 0 {
		t.Errorf("a gone forwarding row or route stayed: %+v", got[deviceID])
	}
	if countRecords(t, a, deviceID, `entity='forwarding'`) != 0 {
		t.Error("forwarding row not replaced")
	}
	var changes int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_changes WHERE device_id=$1`, deviceID).Scan(&changes)
	if changes != 0 {
		t.Errorf("port reads wrote %d change rows", changes)
	}
	_ = v1
}

func TestTopologyFromStoreNeedsNoSSH(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	in := []vlanDeviceInput{{ID: deviceID, Name: "Router", Address: "192.168.1.1", Role: "router", UplinkKind: "auto"}}
	// Nothing stored yet: plain "not read yet", not a broken device.
	out, err := a.fillVLANInputsFromStore(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	top := buildVLANTopology(out, time.Now())
	if d := top.Devices[0]; d.Status != "unreadable" || d.Reason != vlanReasonNotRead {
		t.Fatalf("unread device: %+v", d)
	}
	// Stored config and ports: the page model builds with no device contact.
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceRefresh, deviceID, "", false, topoTestCfg); fail != nil {
		t.Fatal(fail)
	}
	a.ingestPortObservation(ctx, ingestSourceRefresh, deviceID, parseVLANObservation(topoTestObs))
	in[0].Offline = true // marked offline: still drawn, with the time it was read
	out, err = a.fillVLANInputsFromStore(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	d := buildVLANTopology(out, time.Now()).Devices[0]
	if d.Status != "ready" || d.Release != "25.12.6" || d.Bridge != "br-lan" || !d.Offline || d.ReadAt == nil {
		t.Fatalf("stored device: %+v", d)
	}
	if len(d.Ports) != 1 || d.Ports[0].Name != "lan1" || !d.Ports[0].Up || d.Ports[0].SpeedMbps != 1000 {
		t.Errorf("ports: %+v", d.Ports)
	}
	if len(d.Warnings) == 0 {
		t.Error("offline device has no 'last reported' warning")
	}
}

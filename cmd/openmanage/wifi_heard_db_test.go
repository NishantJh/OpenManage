package main

import (
	"context"
	"testing"
	"time"
)

// The whole chain on stored data, with the states a real network gets into.
func TestNeighbourCheckStoredStates(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	target, listener := ids["AP1"], ids["AP2"]
	if _, err := a.db.Exec(ctx, `UPDATE devices SET status='online'`); err != nil {
		t.Fatal(err)
	}
	export := "package wireless\nconfig wifi-device 'radio0'\n\toption band '5g'\n\toption channel '36'\nconfig wifi-iface 'default_radio0'\n\toption device 'radio0'\n\toption mode 'ap'\n\toption ssid 'Home'\n"
	key, _ := encryptionKey()
	ct, err := sealSecret(key, []byte(export), configSnapshotAAD(target))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext) VALUES($1,'d',$2,1,$3)`, target, len(export), ct); err != nil {
		t.Fatal(err)
	}
	claimsUp := func() {
		t.Helper()
		if err := a.storeOnAir(ctx, target, "@@ hostapd.phy0-ap0\n{}\n@@ wifi\n"+
			`{"radio0":{"up":true,"interfaces":[{"section":"default_radio0","ifname":"phy0-ap0"}]}}`); err != nil {
			t.Fatal(err)
		}
	}
	claimsUp()
	if err := a.ingestAPReadings(ctx, ingestSourcePoll, target, apReadParse{Own: []apOwnAddr{{Iface: "phy0-ap0", Addr: "02:11:22:33:44:50", Band: "5g"}}}); err != nil {
		t.Fatal(err)
	}
	read := func(heard bool, scanned bool) map[string]apReadParse {
		p := apReadParse{Own: []apOwnAddr{{Iface: "phy1-ap0", Addr: "02:aa:bb:cc:dd:00", Band: "5g"}},
			Neighbours: []apNeighbour{{Iface: "phy1-ap0", BSSID: "02:99:99:99:99:00", Band: "5g", Signal: -70, Channel: 44}}}
		if scanned {
			p.Scanned = []string{"phy1-ap0"}
		}
		if heard {
			p.Neighbours = append(p.Neighbours, apNeighbour{Iface: "phy1-ap0", BSSID: "02:11:22:33:44:50", Band: "5g", Signal: -55, Channel: 36})
		}
		return map[string]apReadParse{listener: p}
	}
	warnings := func(now time.Time) []attentionItem {
		t.Helper()
		items, err := a.attentionNotHeardItems(ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	start := time.Now().Add(-48 * time.Hour)
	for i := range 4 {
		a.recordHeard(ctx, read(true, true), []string{target}, start.Add(time.Duration(i)*12*time.Hour))
	}
	// A radio with devices on it did not scan: its old entries must not count as a miss.
	for range 3 {
		a.recordHeard(ctx, read(false, false), []string{target}, time.Now())
	}
	if got := warnings(time.Now()); len(got) != 0 {
		t.Fatalf("no scan is not a miss: %+v", got)
	}
	a.recordHeard(ctx, read(false, true), []string{target}, time.Now())
	if got := warnings(time.Now()); len(got) != 0 {
		t.Fatalf("one miss: %+v", got)
	}
	a.recordHeard(ctx, read(false, true), []string{target}, time.Now())
	got := warnings(time.Now())
	if len(got) != 1 || got[0].Severity != "warning" || got[0].Action.Kind != "navigate" {
		t.Fatalf("two misses: %+v", got)
	}
	// Offline, or its own claim is old: nothing to say.
	if got := warnings(time.Now().Add(time.Hour)); len(got) != 0 {
		t.Fatalf("stale claim: %+v", got)
	}
	if _, err := a.db.Exec(ctx, `UPDATE devices SET status='offline' WHERE id=$1`, target); err != nil {
		t.Fatal(err)
	}
	if got := warnings(time.Now()); len(got) != 0 {
		t.Fatalf("offline: %+v", got)
	}
	if _, err := a.db.Exec(ctx, `UPDATE devices SET status='online' WHERE id=$1`, target); err != nil {
		t.Fatal(err)
	}
	a.recordHeard(ctx, read(true, true), []string{target}, time.Now())
	if got := warnings(time.Now()); len(got) != 0 {
		t.Fatalf("heard again: %+v", got)
	}
}

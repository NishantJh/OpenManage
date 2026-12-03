package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// The lab L15 state (2026-12-03): a busy router with a 40-address pool (.190-.229), 65
// reservations and 11 devices with a fixed address inside the pool. The rule must add a
// reservation after two checks, and say what it is waiting for before that.
func TestAutoRuleBusyRouterWithManyFixedDevices(t *testing.T) {
	e := newAutoEnv(t)
	ctx := context.Background()

	var export strings.Builder
	export.WriteString("package network\n\nconfig interface 'lan'\n\toption proto 'static'\n\toption ipaddr '192.168.1.1'\n\toption netmask '255.255.255.0'\n\n")
	export.WriteString("package dhcp\n\nconfig dhcp 'lan'\n\toption interface 'lan'\n\toption start '190'\n\toption limit '40'\n\n")
	cached := map[string]string{}
	var neigh []autoNeigh
	for i := 0; i < 65; i++ {
		mac, ip := fmt.Sprintf("aa:bb:cc:01:00:%02x", i), fmt.Sprintf("192.168.1.%d", 2+i)
		fmt.Fprintf(&export, "config host\n\toption name 'res%d'\n\toption mac '%s'\n\toption ip '%s'\n\n", i, mac, ip)
		neigh = append(neigh, autoNeigh{mac, ip})
	}
	for i := 0; i < 20; i++ { // leased clients in the pool
		mac, ip := fmt.Sprintf("aa:bb:cc:02:00:%02x", i), fmt.Sprintf("192.168.1.%d", 190+i)
		cached[mac] = ip
		neigh = append(neigh, autoNeigh{mac, ip})
	}
	var fixedMACs []string
	for i := 0; i < 11; i++ {
		mac, ip := fmt.Sprintf("de:ad:be:ef:01:%02x", i), fmt.Sprintf("192.168.1.%d", 215+i)
		fixedMACs = append(fixedMACs, mac)
		neigh = append(neigh, autoNeigh{mac, ip})
	}
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	ct, err := sealSecret(key, []byte(export.String()), configSnapshotAAD(e.routerID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.db.Exec(ctx, `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext,read_at) VALUES($1,'d2',$2,1,$3,NOW()+INTERVAL '1 minute')`,
		e.routerID, export.Len(), ct); err != nil {
		t.Fatal(err)
	}
	e.f.mu.Lock()
	e.f.pools = map[string]map[string]any{"lan": {".type": "dhcp", "interface": "lan", "start": "190", "limit": "40"}}
	e.f.mu.Unlock()
	e.setRule(true, autoRuleReservation, "")

	e.poll(cached, cached, neigh...)
	e.eval()
	note, ok := e.a.autoNotes.get(e.routerID)
	if !ok || !strings.Contains(note.Text, "Found 11 devices") || !strings.Contains(note.Text, "2 separate checks") {
		t.Fatalf("first pass note = %q", note.Text)
	}
	if e.callCount() != 0 || len(e.items()) != 11 {
		t.Fatalf("after one poll: %d items, calls %v", len(e.items()), e.f.calls)
	}
	e.poll(cached, cached, neigh...)
	e.eval()
	applied := 0
	for _, it := range e.items() {
		if it.Status == autoStatusApplied {
			applied++
		}
	}
	if applied != 1 || e.hostFor(fixedMACs[0]) == nil {
		t.Fatalf("applied %d, items %+v", applied, e.items())
	}
}

func TestAutoNoteSaysWhyNothingHappens(t *testing.T) {
	e := newAutoEnv(t)
	e.setRule(true, autoRuleReservation, "")
	e.eval() // never polled
	if n, _ := e.a.autoNotes.get(e.routerID); n.Text != autoNoteNoPoll {
		t.Fatalf("no poll: %q", n.Text)
	}
	e.poll(nil, nil)
	e.eval()
	if n, _ := e.a.autoNotes.get(e.routerID); n.Text != autoNoteNone {
		t.Fatalf("no candidates: %q", n.Text)
	}
}

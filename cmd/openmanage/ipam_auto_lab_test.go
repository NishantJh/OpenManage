package main

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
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

// Lab L15 rerun: the page listed .223 as fixed, the rule found nothing. The device's MAC had a
// reservation for another address, so the rule skips it (a second reservation would double-book
// the MAC). Both now say so.
func TestAutoRuleSkipsMACReservedElsewhereAndSaysWhy(t *testing.T) {
	e := newAutoEnv(t)
	e.setRule(true, autoRuleReservation, "")
	// aa:bb:cc:00:00:01 is the printer reserved at .20 in the snapshot; here it sits at .120.
	e.poll(nil, nil, autoNeigh{"aa:bb:cc:00:00:01", autoFixedIP})
	e.eval()
	e.poll(nil, nil, autoNeigh{"aa:bb:cc:00:00:01", autoFixedIP})
	e.eval()
	n, _ := e.a.autoNotes.get(e.routerID)
	if !strings.Contains(n.Text, "already have a reservation for another address") || len(e.items()) != 0 || e.callCount() != 0 {
		t.Fatalf("note %q items %+v", n.Text, e.items())
	}
}

func TestFindAutoCandidatesOlderPollIsCounted(t *testing.T) {
	now := time.Now()
	rt := autoTestRouter(t, autoObs(now, nil))
	old := ipamObsInput{DeviceID: "ap", Name: "ap", Obs: *autoObs(now.Add(-20*time.Minute), nil, ipamNeighbour{MAC: autoFixedMAC, IP: autoFixedIP})}
	cands, skips, fresh := findAutoCandidatesWhy(rt, []ipamObsInput{old}, nil, now)
	if !fresh || len(cands) != 0 || skips.OnlyInOlderPoll != 1 {
		t.Fatalf("cands %v skips %+v fresh %v", cands, skips, fresh)
	}
}

func TestFixedIPMessageWhenMACHasAnotherReservation(t *testing.T) {
	cfg, err := parseUCIExport(autoTestExport)
	if err != nil {
		t.Fatal(err)
	}
	subs := ipamSubnets(cfg)
	if len(subs) == 0 {
		t.Fatal("no subnets")
	}
	subs[0].DeviceID = "r1"
	n, _ := ip4Uint(net.ParseIP(autoFixedIP))
	row := &ipamRow{num: n, sources: map[string]bool{ipamSourceNeighbour: true}, macs: map[string]bool{"aa:bb:cc:00:00:01": true},
		liveMACs: map[string]bool{"aa:bb:cc:00:00:01": true}, leaseMACs: map[string]bool{}, seenOn: map[string]bool{}}
	row.IP, row.InPool, row.Subnet = autoFixedIP, true, subs[0].CIDR
	res := ipamReservations(cfg)
	out := detectIPAMConflicts([]*ipamRow{row}, map[uint32]*ipamSubnet{n: &subs[0]}, res, map[string]bool{}, map[string]bool{"r1": true}, subs)
	found := false
	for _, c := range out {
		if c.Kind == conflictFixedIPInPool && strings.Contains(c.Message, "reservation for another address") {
			found = true
		}
	}
	if !found {
		t.Fatalf("conflicts %+v", out)
	}
}

// Skipped-device counts stay visible when another device is a real candidate.
func TestAutoNoteKeepsSkipCountsWithCandidates(t *testing.T) {
	e := newAutoEnv(t)
	e.setRule(true, autoRuleReservation, "")
	both := []autoNeigh{{"aa:bb:cc:00:00:01", "192.168.1.121"}, fixedNeigh()}
	e.poll(nil, nil, both...)
	e.eval()
	n, _ := e.a.autoNotes.get(e.routerID)
	if !strings.Contains(n.Text, "Found 1 device") || !strings.Contains(n.Text, "already have a reservation for another address") {
		t.Fatalf("note %q", n.Text)
	}
}

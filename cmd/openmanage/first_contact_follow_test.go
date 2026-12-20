package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestFirstContactSubnetOf(t *testing.T) {
	if got := firstContactSubnetOf("192.168.1.37"); got != "192.168.1.0/24" {
		t.Fatalf("subnet = %q", got)
	}
	for _, bad := range []string{"8.8.8.8", "", "not-an-ip", "::1"} {
		if got := firstContactSubnetOf(bad); got != "" {
			t.Errorf("%q = %q, want empty", bad, got)
		}
	}
}

func TestFollowDeviceAddressCountsMisses(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	// A static device is never re-found.
	if _, ok := a.followDeviceAddress(ctx, ids["AP1"]); ok {
		t.Fatal("a static device must not be re-found")
	}
	privatePEM, _, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := sealSecret(key, privatePEM, sshKeyAADFor(ids["AP1"]))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE devices SET address_mode='follow',address='10.255.255.37' WHERE id=$1`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE device_credentials SET private_key_ciphertext=$2 WHERE device_id=$1`, ids["AP1"], sealed); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO device_facts(device_id,mac,source) VALUES($1,'aa:bb:cc:00:00:01','test')`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	// Keep the test fast: no real pacing and a short probe.
	oldPace, oldProbe := firstContactScanPace, firstContactProbeTimeout
	firstContactScanPace, firstContactProbeTimeout = 0, 100*time.Millisecond
	defer func() { firstContactScanPace, firstContactProbeTimeout = oldPace, oldProbe }()

	misses := func() int {
		t.Helper()
		var n int
		if err := a.db.QueryRow(ctx, `SELECT follow_misses FROM devices WHERE id=$1`, ids["AP1"]).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if _, ok := a.followDeviceAddress(ctx, ids["AP1"]); ok || misses() != 1 {
		t.Fatalf("first miss = %d ok=%v", misses(), ok)
	}
	if _, ok := a.followDeviceAddress(ctx, ids["AP1"]); ok || misses() != 2 {
		t.Fatalf("second miss = %d ok=%v", misses(), ok)
	}
	// The third miss scans, finds nothing, and resets the counter; the address is unchanged.
	if _, ok := a.followDeviceAddress(ctx, ids["AP1"]); ok || misses() != 0 {
		t.Fatalf("third miss = %d ok=%v", misses(), ok)
	}
	var address string
	if err := a.db.QueryRow(ctx, `SELECT address FROM devices WHERE id=$1`, ids["AP1"]).Scan(&address); err != nil {
		t.Fatal(err)
	}
	if address != "10.255.255.37" {
		t.Fatalf("address changed without a match: %s", address)
	}
}

func TestFollowDeviceAddressMovedFakeSSH(t *testing.T) {
	privPEM, pubLine, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	movedHost := newFakeFCHost(t, "##mac\nAA:BB:CC:00:00:01\n##lease\n{\"ipv4-address\":[{\"address\":\"192.168.1.52\"}]}\n", pubLine)
	zeroPace := time.Duration(0)
	misses := 0
	var movedTo string
	a := &app{
		firstContactDeps: &firstContactDeps{
			scanPace: &zeroPace,
			targetAddr: func(ip string) (string, bool) {
				if ip == "192.168.1.52" {
					return movedHost.addr, true
				}
				return "", false
			},
			loadFollow: func(context.Context, string) (followDevice, bool, error) {
				return followDevice{
					ID: "ap1", Name: "Office AP", Address: "192.168.1.37", Status: "offline",
					AddressMode: "follow", Misses: misses, MAC: "aa:bb:cc:00:00:01",
					PrivatePEM: append([]byte(nil), privPEM...), Fingerprint: movedHost.fingerprint,
				}, true, nil
			},
			incFollowMiss:   func(context.Context, string) error { misses++; return nil },
			resetFollowMiss: func(context.Context, string) error { misses = 0; return nil },
			applyFollowMove: func(_ context.Context, _ followDevice, newAddr string) bool { movedTo = newAddr; return true },
		},
	}

	if _, ok := a.followDeviceAddress(context.Background(), "ap1"); ok || misses != 1 {
		t.Fatalf("miss 1: ok=%v misses=%d", ok, misses)
	}
	if _, ok := a.followDeviceAddress(context.Background(), "ap1"); ok || misses != 2 {
		t.Fatalf("miss 2: ok=%v misses=%d", ok, misses)
	}
	got, ok := a.followDeviceAddress(context.Background(), "ap1")
	if !ok || got != "192.168.1.52" || movedTo != "192.168.1.52" || misses != 0 {
		t.Fatalf("miss 3 move: got=%q ok=%v movedTo=%q misses=%d", got, ok, movedTo, misses)
	}
	for _, cmd := range movedHost.recordedCommands() {
		if cmd != firstContactFactsCommand {
			t.Fatalf("re-find wrote unexpected command %q", cmd)
		}
	}
}

func TestFollowDeviceSameMACNewHostKeyRefusedAndWarns(t *testing.T) {
	privPEM, pubLine, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	// Fake host presents a brand new SSH host key, while carrying the same MAC and management key.
	rekeyedHost := newFakeFCHost(t, "##mac\nAA:BB:CC:00:00:01\n##lease\n{\"ipv4-address\":[{\"address\":\"192.168.1.52\"}]}\n", pubLine)
	zeroPace := time.Duration(0)
	var warned bool
	var moved bool
	const pinnedFP = "SHA256:OriginalPinnedFingerprintForOfficeAP00000"
	a := &app{
		firstContactDeps: &firstContactDeps{
			scanPace: &zeroPace,
			targetAddr: func(ip string) (string, bool) {
				if ip == "192.168.1.52" {
					return rekeyedHost.addr, true
				}
				return "", false
			},
			loadFollow: func(context.Context, string) (followDevice, bool, error) {
				return followDevice{
					ID: "ap-m6", Name: "Office AP", Address: "192.168.1.37", Status: "online",
					AddressMode: "follow", Misses: 2, MAC: "aa:bb:cc:00:00:01",
					PrivatePEM: append([]byte(nil), privPEM...), Fingerprint: pinnedFP,
				}, true, nil
			},
			resetFollowMiss: func(context.Context, string) error { return nil },
			applyFollowMove: func(context.Context, followDevice, string) bool { moved = true; return true },
			recordHostKeyWarn: func(_ context.Context, d followDevice, cand firstContactFound) {
				warned = true
				if cand.HostKeyFingerprint != rekeyedHost.fingerprint || d.Fingerprint != pinnedFP {
					t.Fatalf("unexpected warning fingerprints: got %q pinned %q", cand.HostKeyFingerprint, d.Fingerprint)
				}
				a2 := &app{}
				a2.recordFollowHostKeyWarning(context.Background(), d, cand)
			},
		},
	}

	if got, ok := a.followDeviceAddress(context.Background(), "ap-m6"); ok || got != "" {
		t.Fatalf("new host key must be refused, got %q ok=%v", got, ok)
	}
	if moved {
		t.Fatal("address must never update when host key changed")
	}
	if !warned {
		t.Fatal("expected host-key warning when MAC matched with new host key")
	}
	entries := deviceActivity.since("ap-m6", 0)
	if len(entries) == 0 || entries[len(entries)-1].Status != "error" {
		t.Fatalf("expected deviceActivity error entry, got %+v", entries)
	}
	for _, cmd := range rekeyedHost.recordedCommands() {
		if cmd != firstContactFactsCommand {
			t.Fatalf("re-find wrote unexpected command %q", cmd)
		}
	}
}

func TestFollowDeviceTwoDeviceSwapSkipped(t *testing.T) {
	privA, pubA, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	_, pubB, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	// Device B (aa:..:02) is now at .10; Device A (aa:..:01) is now at .20.
	hostBAt10 := newFakeFCHost(t, "##mac\naa:bb:cc:00:00:02\n##lease\n{\"ipv4-address\":[{\"address\":\"192.168.1.10\"}]}\n", pubB)
	hostAAt20 := newFakeFCHost(t, "##mac\naa:bb:cc:00:00:01\n##lease\n{\"ipv4-address\":[{\"address\":\"192.168.1.20\"}]}\n", pubA)

	zeroPace := time.Duration(0)
	var warned bool
	var attemptedMove string
	a := &app{
		firstContactDeps: &firstContactDeps{
			scanPace: &zeroPace,
			targetAddr: func(ip string) (string, bool) {
				switch ip {
				case "192.168.1.10":
					return hostBAt10.addr, true
				case "192.168.1.20":
					return hostAAt20.addr, true
				default:
					return "", false
				}
			},
			loadFollow: func(context.Context, string) (followDevice, bool, error) {
				return followDevice{
					ID: "ap-a", Name: "AP A", Address: "192.168.1.10", Status: "offline",
					AddressMode: "follow", Misses: 2, MAC: "aa:bb:cc:00:00:01",
					PrivatePEM: append([]byte(nil), privA...), Fingerprint: hostAAt20.fingerprint,
				}, true, nil
			},
			resetFollowMiss:   func(context.Context, string) error { return nil },
			recordHostKeyWarn: func(context.Context, followDevice, firstContactFound) { warned = true },
			applyFollowMove: func(_ context.Context, _ followDevice, newAddr string) bool {
				attemptedMove = newAddr
				return false // simulate claimDeviceAddress conflict because B still holds .20
			},
		},
	}

	if got, ok := a.followDeviceAddress(context.Background(), "ap-a"); ok || got != "" {
		t.Fatalf("swap conflict must skip move cleanly, got %q ok=%v", got, ok)
	}
	if warned {
		t.Fatal("different device B at old IP must not raise a false host-key warning for A")
	}
	if attemptedMove != "192.168.1.20" {
		t.Fatalf("expected move attempt to .20, got %q", attemptedMove)
	}
}

func TestFollowDeviceOfflineStaysOffline(t *testing.T) {
	privPEM, _, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	zeroPace := time.Duration(0)
	moved := false
	a := &app{
		firstContactDeps: &firstContactDeps{
			scanPace:   &zeroPace,
			targetAddr: func(string) (string, bool) { return "", false },
			loadFollow: func(context.Context, string) (followDevice, bool, error) {
				return followDevice{
					ID: "ap-off", Name: "Offline AP", Address: "192.168.1.37", Status: "offline",
					AddressMode: "follow", Misses: 2, MAC: "aa:bb:cc:00:00:99",
					PrivatePEM: append([]byte(nil), privPEM...), Fingerprint: "SHA256:x",
				}, true, nil
			},
			resetFollowMiss: func(context.Context, string) error { return nil },
			applyFollowMove: func(context.Context, followDevice, string) bool { moved = true; return true },
		},
	}
	if got, ok := a.followDeviceAddress(context.Background(), "ap-off"); ok || got != "" || moved {
		t.Fatalf("offline device must stay offline and unchanged: got=%q ok=%v moved=%v", got, ok, moved)
	}
}

func TestRefreshDeviceWithFollowBackground90sAndSingleflight(t *testing.T) {
	gate := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-gate:
		default:
			close(gate)
		}
	})
	var loads atomic.Int32
	var seenWindow atomic.Int64
	var resetCalls atomic.Int32
	a := &app{
		firstContactDeps: &firstContactDeps{
			loadFollow: func(ctx context.Context, _ string) (followDevice, bool, error) {
				if dl, ok := ctx.Deadline(); ok {
					seenWindow.Store(int64(time.Until(dl)))
				}
				if loads.Add(1) == 1 {
					<-gate
				}
				return followDevice{}, false, nil
			},
			resetFollowMiss: func(context.Context, string) error {
				resetCalls.Add(1)
				return nil
			},
		},
	}

	start := time.Now()
	res1 := a.refreshDeviceWith(context.Background(), "dev-1", func(context.Context, string) (refreshRead, error) {
		return refreshRead{}, errors.New("unreachable")
	})
	res2 := a.refreshDeviceWith(context.Background(), "dev-1", func(context.Context, string) (refreshRead, error) {
		return refreshRead{}, errors.New("unreachable")
	})
	if time.Since(start) > 250*time.Millisecond {
		t.Fatalf("refreshDeviceWith blocked for %v instead of returning immediately", time.Since(start))
	}
	if res1.OK || res2.OK {
		t.Fatal("failed refresh must report OK=false")
	}
	close(gate)
	a.followWG.Wait()
	if loads.Load() != 1 {
		t.Fatalf("expected singleflight per device ID (1 load), got %d", loads.Load())
	}
	if d := time.Duration(seenWindow.Load()); d < 80*time.Second || d > 95*time.Second {
		t.Fatalf("expected full ~90s window, got %v", d)
	}
	a.clearFollowMisses(context.Background(), "dev-1")
	if resetCalls.Load() != 1 {
		t.Fatalf("expected clearFollowMisses to invoke resetFollowMiss, got %d", resetCalls.Load())
	}
}

func TestFollowDeviceAddressDBMoveSwapHostKeyWarningAndRefreshReset(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	oldPace, oldProbe := firstContactScanPace, firstContactProbeTimeout
	firstContactScanPace, firstContactProbeTimeout = 0, 100*time.Millisecond
	defer func() { firstContactScanPace, firstContactProbeTimeout = oldPace, oldProbe }()

	privA, pubA, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	sealedA, err := sealSecret(key, privA, sshKeyAADFor(ids["AP1"]))
	if err != nil {
		t.Fatal(err)
	}
	hostA := newFakeFCHost(t, "##mac\naa:bb:cc:00:00:01\n##lease\n{\"ipv4-address\":[{\"address\":\"10.255.255.20\"}]}\n", pubA)
	if _, err := a.db.Exec(ctx, `UPDATE devices SET address_mode='follow',address='10.255.255.10',follow_misses=2,status='offline' WHERE id=$1`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE device_credentials SET private_key_ciphertext=$2,host_key_fingerprint=$3 WHERE device_id=$1`, ids["AP1"], sealedA, hostA.fingerprint); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO device_facts(device_id,mac,source) VALUES($1,'aa:bb:cc:00:00:01','test')`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	// Make AP2 occupy 10.255.255.20 to test real DB swap conflict with claimDeviceAddress.
	if _, err := a.db.Exec(ctx, `UPDATE devices SET address='10.255.255.20' WHERE id=$1`, ids["AP2"]); err != nil {
		t.Fatal(err)
	}
	a.firstContactDeps = &firstContactDeps{
		targetAddr: func(ip string) (string, bool) {
			if ip == "10.255.255.20" {
				return hostA.addr, true
			}
			return "", false
		},
	}

	// Swap conflict: claimDeviceAddress refuses .20 while AP2 holds it.
	if got, ok := a.followDeviceAddress(ctx, ids["AP1"]); ok || got != "" {
		t.Fatalf("swap conflict must skip move, got %q ok=%v", got, ok)
	}
	var addr1 string
	_ = a.db.QueryRow(ctx, `SELECT address FROM devices WHERE id=$1`, ids["AP1"]).Scan(&addr1)
	if addr1 != "10.255.255.10" {
		t.Fatalf("AP1 address should remain .10 on swap conflict, got %s", addr1)
	}

	// Free .20 and verify AP1 moves cleanly in DB tx.
	if _, err := a.db.Exec(ctx, `UPDATE devices SET address='10.255.255.30', follow_misses=2 WHERE id=$1`, ids["AP2"]); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE devices SET follow_misses=2 WHERE id=$1`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	got, ok := a.followDeviceAddress(ctx, ids["AP1"])
	if !ok || got != "10.255.255.20" {
		t.Fatalf("expected move to .20, got %q ok=%v", got, ok)
	}

	// M6: same MAC with different host key in real DB sets degraded, inserts monitoring_checks & audit_events, keeps address/fingerprint.
	if _, err := a.db.Exec(ctx, `UPDATE devices SET follow_misses=2 WHERE id=$1`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE device_credentials SET host_key_fingerprint='SHA256:DifferentOldPinnedFP' WHERE device_id=$1`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	if got, ok := a.followDeviceAddress(ctx, ids["AP1"]); ok || got != "" {
		t.Fatalf("mismatched host key must be refused, got %q ok=%v", got, ok)
	}
	var st, fp string
	_ = a.db.QueryRow(ctx, `SELECT status FROM devices WHERE id=$1`, ids["AP1"]).Scan(&st)
	_ = a.db.QueryRow(ctx, `SELECT host_key_fingerprint FROM device_credentials WHERE device_id=$1`, ids["AP1"]).Scan(&fp)
	if st != "degraded" || fp != "SHA256:DifferentOldPinnedFP" {
		t.Fatalf("status=%q fp=%q", st, fp)
	}
	var monCount, auditCount int
	_ = a.db.QueryRow(ctx, `SELECT count(*) FROM monitoring_checks WHERE device_id=$1 AND status='error'`, ids["AP1"]).Scan(&monCount)
	_ = a.db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE resource_id=$1 AND action='device.host_key_mismatch'`, ids["AP1"]).Scan(&auditCount)
	if monCount == 0 || auditCount == 0 {
		t.Fatalf("expected monitoring_checks (%d) and audit_events (%d) host-key warning", monCount, auditCount)
	}
	items, err := a.attentionDeviceItems(ctx, time.Now())
	if err != nil || !attentionHasKey(items, "device_degraded:"+ids["AP1"]) {
		t.Fatalf("expected degraded attention warning, err=%v items=%+v", err, items)
	}

	// M2: successful refreshDeviceWith resets follow_misses=0.
	if _, err := a.db.Exec(ctx, `UPDATE devices SET follow_misses=2 WHERE id=$1`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	res := a.refreshDeviceWith(ctx, ids["AP1"], func(context.Context, string) (refreshRead, error) {
		return refreshRead{ConfigText: ingestWifiBase, Inventory: deviceInventory{Model: "AP1"}}, nil
	})
	if !res.OK {
		t.Fatalf("refresh failed: %+v", res)
	}
	var misses int
	_ = a.db.QueryRow(ctx, `SELECT follow_misses FROM devices WHERE id=$1`, ids["AP1"]).Scan(&misses)
	if misses != 0 {
		t.Fatalf("good refresh must reset follow_misses=0, got %d", misses)
	}
}

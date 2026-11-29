package main

import (
	"context"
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
	// Keep the test fast: no real pacing and a 1 ms probe.
	oldPace, oldProbe := firstContactScanPace, firstContactProbeTimeout
	firstContactScanPace, firstContactProbeTimeout = 0, time.Millisecond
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

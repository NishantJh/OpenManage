package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"testing"
)

// A post-flash settings check must compare with the snapshot taken during preparation,
// not with whichever snapshot happens to be newest.
func TestConfigDeltaFromSnapshot(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, _ := seedDeviceAndUser(t, db)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	insert := func(text string) int64 {
		t.Helper()
		sealed, err := sealSecret(key, []byte(text), configSnapshotAAD(deviceID))
		if err != nil {
			t.Fatal(err)
		}
		var id int64
		if err := db.QueryRow(ctx, `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext)
			VALUES($1,$2,$3,$4,$5) RETURNING id`, deviceID, configDigest(key, text), len(text), 2, sealed).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	base := "package network\n\nconfig interface 'lan'\n\toption proto 'static'\n\toption ipaddr '192.168.1.1'\n"
	baselineID := insert(base)
	if n, err := (&app{db: db}).configDeltaFromSnapshot(ctx, deviceID, baselineID); err != nil || n != 0 {
		t.Fatalf("same snapshot: %d %v", n, err)
	}
	insert(base + "\toption netmask '255.255.255.0'\n")
	if n, err := (&app{db: db}).configDeltaFromSnapshot(ctx, deviceID, baselineID); err != nil || n != 1 {
		t.Fatalf("changed snapshot: %d %v", n, err)
	}
}

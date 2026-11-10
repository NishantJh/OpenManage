package main

import (
	"context"
	"testing"
)

// TestAddressMoveRows covers the crash-safe inventory update: a confirmed move changes
// devices.address, and a pending move without a verifiable target keeps the old address.
func TestAddressMoveRows(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ctx := context.Background()

	if err := a.recordAddressMove(ctx, deviceID, "192.168.1.1", "192.168.1.2"); err != nil {
		t.Fatal(err)
	}
	if err := a.finishAddressMove(ctx, userID, deviceID, "192.168.1.1", "192.168.1.2", "confirmed"); err != nil {
		t.Fatal(err)
	}
	var address, state string
	if err := db.QueryRow(ctx, `SELECT address FROM devices WHERE id=$1`, deviceID).Scan(&address); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT state FROM device_address_moves WHERE device_id=$1`, deviceID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if address != "192.168.1.2" || state != "confirmed" {
		t.Fatalf("address=%s state=%s", address, state)
	}

	if err := a.recordAddressMove(ctx, deviceID, "192.168.1.2", "192.168.1.3"); err != nil {
		t.Fatal(err)
	}
	a.reconcileAddressMovesAtStartup(ctx)
	if err := db.QueryRow(ctx, `SELECT address FROM devices WHERE id=$1`, deviceID).Scan(&address); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT state FROM device_address_moves WHERE device_id=$1 AND to_address='192.168.1.3'`, deviceID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if address != "192.168.1.2" || state != "pending" {
		t.Fatalf("an unverifiable move must keep the old address and stay pending inside the window: address=%s state=%s", address, state)
	}
	// Outside the reconciliation window the row is given up and audited.
	if _, err := db.Exec(ctx, `UPDATE device_address_moves SET created_at=NOW() - INTERVAL '2 hours' WHERE device_id=$1 AND to_address='192.168.1.3'`, deviceID); err != nil {
		t.Fatal(err)
	}
	a.reconcileAddressMovesAtStartup(ctx)
	if err := db.QueryRow(ctx, `SELECT state FROM device_address_moves WHERE device_id=$1 AND to_address='192.168.1.3'`, deviceID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT address FROM devices WHERE id=$1`, deviceID).Scan(&address); err != nil {
		t.Fatal(err)
	}
	if address != "192.168.1.2" || state != "failed" {
		t.Fatalf("a stale move must keep the old address and fail: address=%s state=%s", address, state)
	}
}

package main

import (
	"context"
	"testing"
)

// After a package change, the stored inventory row (what GET /firmware-inventory serves) must
// match the device's own answer, so a removed package is not listed. Skips without
// OPENMANAGE_TEST_DATABASE_URL.
func TestStoreFirmwareInventoryFollowsPackageRemoval(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, _ := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ctx := context.Background()
	with := firmwareManifest{Release: "25.12.7", Packages: []firmwarePackage{{Name: "base-files", Version: "1"}, {Name: "htop", Version: "3"}}, UserInstalled: []string{"htop"}}
	without := firmwareManifest{Release: "25.12.7", Packages: []firmwarePackage{{Name: "base-files", Version: "1"}}}
	if _, fail := a.storeFirmwareInventory(ctx, deviceID, "", with); fail != nil {
		t.Fatalf("store: %v", fail.msg)
	}
	out, fail := a.storeFirmwareInventory(ctx, deviceID, "", without)
	if fail != nil {
		t.Fatalf("store: %v", fail.msg)
	}
	if !out.Changed || len(out.Inventory.Manifest.Packages) != 1 {
		t.Fatalf("newest inventory still lists the removed package: %+v", out.Inventory.Manifest.Packages)
	}
}

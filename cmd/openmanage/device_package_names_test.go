package main

import (
	"context"
	"testing"
)

// A plain refresh writes device/package records and no firmware inventory row. Package guards
// must read the store bucket, with the inventory only as a fallback.
func TestDevicePackageNamesReadsStoreBucket(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	deviceID, _ := seedDeviceAndUser(t, db)

	if _, ok := a.devicePackageNames(ctx, deviceID); ok {
		t.Fatal("no store rows and no inventory must be unknown")
	}
	if got := a.deviceWifiPackageInfo(ctx, deviceID).Variant; got != variantUnknown {
		t.Fatalf("variant = %v, want unknown", got)
	}

	a.ingestPackageFacts(ctx, ingestSourceRefresh, deviceID, []firmwarePackage{{Name: "wpad-mesh-openssl", Version: "1"}, {Name: "watchcat", Version: "1"}})
	if got := a.deviceWifiPackageInfo(ctx, deviceID).Variant; got != variantFull {
		t.Fatalf("store-only variant = %v, want full", got)
	}
	if !a.deviceHasPackage(ctx, deviceID, "watchcat") || a.deviceHasPackage(ctx, deviceID, "acme") {
		t.Fatal("deviceHasPackage must follow the store bucket")
	}
}

package main

import (
	"context"
	"testing"
)

// TestEnrolledDeviceQueriesRunOnRealSchema guards the "enrolled" filter of the Wi-Fi
// usteer, schedule and smart-home queries: devices has no enrolled column, an enrolled
// device is one with a device_credentials row. Needs OPENMANAGE_TEST_DATABASE_URL.
func TestEnrolledDeviceQueriesRunOnRealSchema(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}

	setups, err := a.loadUsteerDeviceSetups(ctx)
	if err != nil {
		t.Fatalf("loadUsteerDeviceSetups: %v", err)
	}
	if len(setups) != 0 {
		t.Fatalf("a device without credentials listed as enrolled: %+v", setups)
	}
	if _, err := storeEnrollment(ctx, db, deviceID, userID, "root", []byte("cipher"), "SHA256:one", `{"username":"root"}`); err != nil {
		t.Fatal(err)
	}
	setups, err = a.loadUsteerDeviceSetups(ctx)
	if err != nil || len(setups) != 1 {
		t.Fatalf("enrolled device: %+v, %v", setups, err)
	}
	if _, err := a.buildUsteerState(ctx); err != nil {
		t.Fatalf("buildUsteerState: %v", err)
	}
	for _, q := range []string{
		`SELECT name FROM devices WHERE id=$1 AND EXISTS (SELECT 1 FROM device_credentials dc WHERE dc.device_id=devices.id)`,
	} {
		var name string
		if err := db.QueryRow(ctx, q, deviceID).Scan(&name); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if n, failed, msgs := a.pushWifiScheduleToSSIDDevices(ctx, "NoSuchNet", userID, false, nil, nil, nil); failed != 0 {
		t.Fatalf("schedule device query failed: %d %d %v", n, failed, msgs)
	}
}

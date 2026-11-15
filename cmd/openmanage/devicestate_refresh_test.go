package main

import (
	"context"
	"errors"
	"testing"
)

func TestRefreshStoresConfigAndFacts(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	before := a.stateVersion(ctx)

	read := func(context.Context, string) (refreshRead, error) {
		return refreshRead{ConfigText: ingestWifiBase, Inventory: deviceInventory{Model: "Test AP", Version: "24.10.0"}}, nil
	}
	res := a.refreshDeviceWith(ctx, deviceID, read)
	if !res.OK || res.ReadAt == nil || res.Error != "" {
		t.Fatalf("result: %+v", res)
	}
	sc, found, err := a.stateConfigOf(ctx, deviceID)
	if err != nil || !found || sc.Source != ingestSourceRefresh || len(sc.Cfg) == 0 {
		t.Fatalf("stored: %+v found=%v err=%v", sc, found, err)
	}
	if n := countRecords(t, a, deviceID, `category='device' AND entity='device'`); n != 1 {
		t.Errorf("device fact records = %d, want 1", n)
	}
	if a.stateVersion(ctx) <= before {
		t.Error("state version did not move")
	}
}

func TestRefreshFailureKeepsStoredState(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	if f := a.ingestOutsideChangeForTest(ctx, deviceID, ingestWifiBase); f != nil {
		t.Fatal(f)
	}
	before := a.stateVersion(ctx)
	res := a.refreshDeviceWith(ctx, deviceID, func(context.Context, string) (refreshRead, error) {
		return refreshRead{}, errors.New("could not open a verified SSH session")
	})
	if res.OK || res.Error == "" || res.ReadAt != nil {
		t.Fatalf("result: %+v", res)
	}
	if _, found, _ := a.stateConfigOf(ctx, deviceID); !found {
		t.Error("last stored snapshot was lost")
	}
	if a.stateVersion(ctx) != before {
		t.Error("a failed read moved the state version")
	}
}

func TestRefreshFleetIsolatesFailures(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ids := []string{deviceID, "00000000-0000-0000-0000-000000000000"}
	res := a.refreshFleetWith(context.Background(), ids, func(_ context.Context, id string) (refreshRead, error) {
		if id == deviceID {
			return refreshRead{ConfigText: ingestWifiBase}, nil
		}
		return refreshRead{}, errors.New("could not read the configuration")
	})
	if len(res) != 2 || res[0].DeviceID != deviceID || !res[0].OK || res[1].OK || res[1].Error == "" {
		t.Fatalf("results: %+v", res)
	}
}

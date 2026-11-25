package main

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"time"
)

// TestAutoChannelStatusCarriesRadar checks the handler field added for R12: the stored
// wifi / radar event records of a device come back as one entry per channel. Needs
// OPENMANAGE_TEST_DATABASE_URL; skips otherwise.
func TestAutoChannelStatusCarriesRadar(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	admin := authUser{ID: userID, Role: "admin"}

	// Before any radar was stored the field is an empty list, not missing.
	w := acRequest(a, "GET", "/api/wifi/auto-channel", "", admin, a.autoChannelStatus)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var empty struct {
		Radar       []acRadarEvent `json:"radar"`
		DfsUnlocked bool           `json:"dfs_unlocked"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.Radar == nil || len(empty.Radar) != 0 {
		t.Fatalf("radar before any read = %#v, want an empty list", empty.Radar)
	}
	if empty.DfsUnlocked != dfsUnlocked {
		t.Fatalf("dfs_unlocked = %v, want %v", empty.DfsUnlocked, dfsUnlocked)
	}

	// Store two detections on channel 52 and one on channel 104.
	now := time.Now().UTC().Truncate(time.Second)
	twoOn52 := "daemon.notice hostapd: wlan1: DFS-RADAR-DETECTED freq=5260\n" +
		"daemon.notice hostapd: wlan1: DFS-RADAR-DETECTED freq=5260\n" +
		"daemon.notice hostapd: wlan1: DFS-RADAR-DETECTED freq=5520"
	a.ingestRadarAt(ctx, ingestSourcePoll, deviceID, twoOn52, nil, now)

	w = acRequest(a, "GET", "/api/wifi/auto-channel", "", admin, a.autoChannelStatus)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var got struct {
		Radar []acRadarEvent `json:"radar"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := []acRadarEvent{
		{DeviceID: deviceID, DeviceName: "test-router", Channel: 52, Count: 2, LastSeen: now.Format(time.RFC3339)},
		{DeviceID: deviceID, DeviceName: "test-router", Channel: 104, Count: 1, LastSeen: now.Format(time.RFC3339)},
	}
	if !reflect.DeepEqual(got.Radar, want) {
		t.Fatalf("radar = %+v, want %+v", got.Radar, want)
	}
}

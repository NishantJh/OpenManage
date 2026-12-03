package main

import (
	"context"
	"testing"
)

// A Refresh must not delete the stored speed test: probes are facts, not configuration.
func TestRefreshKeepsStoredSpeedTest(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	deviceID := ids["AP1"]
	a.ingestFactRecord(ctx, ingestSourceManual, deviceID, deviceRecord{
		Category: "probe", Entity: sqmEntitySpeed, Key: "latest",
		Fields: map[string]string{"down_mbps": "100", "up_mbps": "20"},
	}, false)
	read := func(context.Context, string) (refreshRead, error) {
		return refreshRead{ConfigText: freshRouter}, nil
	}
	res := a.refreshDeviceWith(ctx, deviceID, read)
	if !res.OK {
		t.Fatalf("refresh = %+v", res)
	}
	var down string
	if err := a.db.QueryRow(ctx, `SELECT fields->>'down_mbps' FROM device_records
		WHERE device_id=$1 AND category='probe' AND entity=$2 AND key='latest'`, deviceID, sqmEntitySpeed).Scan(&down); err != nil || down != "100" {
		t.Fatalf("stored speed test = %q, %v", down, err)
	}
}

// Writing "before" (apply) or "latest" (new test) must not delete the other speedtest keys.
func TestSpeedTestKeysKeepEachOther(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	id := ids["AP1"]
	rec := func(key, down string) deviceRecord {
		return deviceRecord{Category: "probe", Entity: sqmEntitySpeed, Key: key, Fields: map[string]string{"down_mbps": down}}
	}
	a.ingestFactKey(ctx, ingestSourceRefresh, id, rec("latest", "100"))
	a.ingestFactKey(ctx, ingestSourceApply, id, rec("before", "90"))
	a.ingestFactKey(ctx, ingestSourceRefresh, id, rec("latest", "110"))
	for key, want := range map[string]string{"latest": "110", "before": "90"} {
		var down string
		if err := a.db.QueryRow(ctx, `SELECT fields->>'down_mbps' FROM device_records
			WHERE device_id=$1 AND category='probe' AND entity=$2 AND key=$3`, id, sqmEntitySpeed, key).Scan(&down); err != nil || down != want {
			t.Fatalf("%s = %q, %v; want %s", key, down, err, want)
		}
	}
}

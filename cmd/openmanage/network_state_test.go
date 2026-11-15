package main

import (
	"context"
	"testing"
	"time"
)

// The snapshot is served from memory for a short TTL; every boundary has to be explicit or a
// cache miss turns into stale data (or a rebuild on every request).
func TestNetworkStateFresh(t *testing.T) {
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		at   time.Time
		ttl  time.Duration
		want bool
	}{
		{"never built", time.Time{}, 10 * time.Second, false},
		{"fresh", now.Add(-5 * time.Second), 10 * time.Second, true},
		{"just under the ttl", now.Add(-9999 * time.Millisecond), 10 * time.Second, true},
		{"exactly at the ttl", now.Add(-10 * time.Second), 10 * time.Second, false},
		{"expired", now.Add(-11 * time.Second), 10 * time.Second, false},
		{"clock moved backwards", now.Add(5 * time.Second), 10 * time.Second, false},
	}
	for _, c := range cases {
		if got := networkStateFresh(c.at, now, c.ttl); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestNetworkStateCarriesNewestRead(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	st, err := a.loadNetworkState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.ReadAt != nil || st.ReadSource != "" {
		t.Fatalf("fresh install should have no read: %+v", st)
	}
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourceRefresh, deviceID, "", false, ingestWifiBase); fail != nil {
		t.Fatalf("%+v", fail)
	}
	st, err = a.loadNetworkState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.ReadAt == nil || st.ReadSource != ingestSourceRefresh || st.StateVersion < 1 {
		t.Fatalf("want a refresh read and a version: %+v", st)
	}
}

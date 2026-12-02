package main

import (
	"testing"
	"time"
)

func TestAnalyzePracticeListsOfflineDevices(t *testing.T) {
	t.Parallel()
	seen := time.Date(2026, 11, 5, 14, 2, 0, 0, time.UTC)
	r := analyzePractice([]practiceDevice{
		{ID: "1", Name: "ap1", Role: "access_point", Status: "offline", LastSeen: &seen},
		{ID: "2", Name: "gw", Role: "router", Status: "online", LastSeen: &seen},
	})
	if len(r.Offline) != 1 || r.Offline[0].DeviceName != "ap1" || r.Offline[0].Since == nil || !r.Offline[0].Since.Equal(seen) {
		t.Fatalf("offline = %+v", r.Offline)
	}
}

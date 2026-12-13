package main

import (
	"testing"
	"time"
)

func TestBuildClientUsageDailyAgreesToTheByte(t *testing.T) {
	now := time.Date(2026, 12, 12, 15, 30, 0, 0, time.UTC)
	hours := []rawUsageHour{
		{Hour: time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC), DownBytes: 1200, UpBytes: 300},
		{Hour: time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC), DownBytes: 5000, UpBytes: 1000},
		{Hour: time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC), DownBytes: 800, UpBytes: 200},
		{Hour: time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC), DownBytes: 200, UpBytes: 50},
	}
	res := buildClientUsageDaily("c1", hours, 7, now)

	var expectedDown, expectedUp int64
	for _, h := range hours {
		expectedDown += h.DownBytes
		expectedUp += h.UpBytes
	}
	var sumDailyDown, sumDailyUp int64
	for _, d := range res.Daily {
		sumDailyDown += d.DownBytes
		sumDailyUp += d.UpBytes
	}
	if res.TotalDown != expectedDown || res.TotalUp != expectedUp || sumDailyDown != expectedDown || sumDailyUp != expectedUp {
		t.Fatalf("byte mismatch: got total (%d,%d) daily (%d,%d), want (%d,%d)",
			res.TotalDown, res.TotalUp, sumDailyDown, sumDailyUp, expectedDown, expectedUp)
	}
	if res.TodayDown != 1000 || res.TodayUp != 250 {
		t.Fatalf("unexpected today totals: down=%d up=%d", res.TodayDown, res.TodayUp)
	}
	if res.PeakHour == nil || !res.PeakHour.Equal(time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)) || res.PeakBytes != 6000 {
		t.Fatalf("unexpected peak hour: %v (%d)", res.PeakHour, res.PeakBytes)
	}
}

func TestBuildClientUsageDailyCap30(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	rows := make([]rawUsageHour, 0, 45)
	for i := 0; i < 45; i++ {
		rows = append(rows, rawUsageHour{
			Hour: now.AddDate(0, 0, -i), DownBytes: 100, UpBytes: 50,
		})
	}
	res := buildClientUsageDaily("c1", rows, 30, now)
	if len(res.Daily) != 30 {
		t.Fatalf("expected cap at 30 days, got %d", len(res.Daily))
	}
	if res.TotalDown != 3000 || res.TotalUp != 1500 {
		t.Fatalf("30-day totals must match included 30 rows: down=%d up=%d", res.TotalDown, res.TotalUp)
	}
}

func TestBuildClientUsageDailyWindow7HasAtMost7Rows(t *testing.T) {
	now := time.Date(2026, 12, 12, 15, 30, 0, 0, time.UTC)
	rows := make([]rawUsageHour, 0, 10)
	for i := 0; i < 10; i++ {
		rows = append(rows, rawUsageHour{
			Hour: now.AddDate(0, 0, -i), DownBytes: 100, UpBytes: 25,
		})
	}
	res := buildClientUsageDaily("c1", rows, 7, now)
	if len(res.Daily) != 7 {
		t.Fatalf("7-day window must return 7 daily rows (today + 6 past), got %d", len(res.Daily))
	}
	if res.Daily[0].Day != "2026-12-06" || res.Daily[6].Day != "2026-12-12" {
		t.Fatalf("unexpected 7-day range: %s .. %s", res.Daily[0].Day, res.Daily[6].Day)
	}
	if res.TotalDown != 700 || res.TotalUp != 175 {
		t.Fatalf("7-day totals must agree with 7 daily rows: down=%d up=%d", res.TotalDown, res.TotalUp)
	}
}

package main

import (
	"testing"
	"time"
)

// synthHourly builds `days` days of hourly rows; busy(hourLocal) gives bytes for that local hour.
func synthHourly(days int, loc *time.Location, busy func(h int) int64) []hourBytes {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	var rows []hourBytes
	for i := 0; i < days*24; i++ {
		t := start.Add(time.Duration(i) * time.Hour)
		rows = append(rows, hourBytes{Hour: t.UTC(), Bytes: busy(t.Hour())})
	}
	return rows
}

func TestQuietWindowStartFindsLowestStretch(t *testing.T) {
	loc := time.FixedZone("x", 5*3600+1800) // India-like, half-hour offset
	// Busy all day except 14:00-17:00 (a shift worker's quiet afternoon).
	rows := synthHourly(5, loc, func(h int) int64 {
		if h >= 14 && h < 17 {
			return 10
		}
		return 5_000_000
	})
	h, days, ok := quietWindowStart(rows, loc)
	if !ok || h != 14 || days < 5 {
		t.Fatalf("got hour %d days %d ok %v, want 14, >=5, true", h, days, ok)
	}
}

func TestQuietWindowStartWrapsMidnight(t *testing.T) {
	rows := synthHourly(4, time.UTC, func(h int) int64 {
		if h >= 23 || h < 2 {
			return 1
		}
		return 1000
	})
	if h, _, ok := quietWindowStart(rows, time.UTC); !ok || h != 23 {
		t.Fatalf("got %d ok %v, want 23", h, ok)
	}
}

func TestQuietWindowStartNeedsHistory(t *testing.T) {
	rows := synthHourly(2, time.UTC, func(int) int64 { return 5 })
	if _, _, ok := quietWindowStart(rows, time.UTC); ok {
		t.Fatal("2 days must not be enough")
	}
	if _, _, ok := quietWindowStart(nil, time.UTC); ok {
		t.Fatal("no history must not be enough")
	}
}

func TestQuietWindowStartIgnoresOwnSpeedTest(t *testing.T) {
	// Quiet at 03:00 every night, but a heavy test ran once at 03:00: median ignores it.
	rows := synthHourly(7, time.UTC, func(h int) int64 {
		if h >= 3 && h < 6 {
			return 10
		}
		return 1000
	})
	rows[3].Bytes = 900_000_000 // day 1, 03:00
	if h, _, ok := quietWindowStart(rows, time.UTC); !ok || h != 3 {
		t.Fatalf("got %d ok %v, want 3", h, ok)
	}
}

func TestQuietWindowStartTieNearThreeAm(t *testing.T) {
	rows := synthHourly(4, time.UTC, func(int) int64 { return 7 })
	if h, _, ok := quietWindowStart(rows, time.UTC); !ok || h != 3 {
		t.Fatalf("flat history: got %d, want 3", h)
	}
}

func TestEffectiveNightHour(t *testing.T) {
	if got := effectiveNightHour(3, true, quietLearn{OK: true, Hour: 14}); got != 14 {
		t.Fatalf("auto learned: %d", got)
	}
	if got := effectiveNightHour(3, true, quietLearn{}); got != 3 {
		t.Fatalf("auto not learned falls back: %d", got)
	}
	if got := effectiveNightHour(5, false, quietLearn{OK: true, Hour: 14}); got != 5 {
		t.Fatalf("fixed: %d", got)
	}
}

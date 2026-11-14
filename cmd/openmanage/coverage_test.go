package main

import (
	"testing"
	"time"
)

func coverageSample(room string, at time.Time, signals map[string]float64) roomSample {
	return roomSample{RoomID: room, CreatedAt: at, Signals: signals}
}

func TestBuildCoverageThresholds(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	layout := floorLayout{Rooms: []floorRoom{
		{ID: "good", Name: "Living room"}, {ID: "fair", Name: "Kitchen"},
		{ID: "weak", Name: "Bedroom"}, {ID: "none", Name: "Garage"}, {ID: "empty", Name: "Hall"},
	}}
	samples := []roomSample{
		coverageSample("good", now, map[string]float64{"ap1": -55}),
		coverageSample("fair", now, map[string]float64{"ap1": -63}),
		coverageSample("weak", now, map[string]float64{"ap1": -70}),
		coverageSample("none", now, map[string]float64{"ap1": -80}),
	}
	view := buildCoverage(layout, samples, map[string]string{"ap1": "Living room AP", "ap2": "Upstairs AP"}, now)
	if len(view.Rooms) != 5 {
		t.Fatalf("rooms = %d", len(view.Rooms))
	}
	want := map[string]string{"good": "good", "fair": "fair", "weak": "weak", "none": "none", "empty": "uncalibrated"}
	for _, room := range view.Rooms {
		if room.Verdict != want[room.ID] {
			t.Fatalf("%s verdict = %q, want %q", room.ID, room.Verdict, want[room.ID])
		}
	}
	// An AP that never heard the room is unknown, not weak.
	good := view.Rooms[0]
	if len(good.APs) != 2 || good.APs[1].MedianDBM != nil {
		t.Fatalf("unknown AP = %+v", good.APs)
	}
	// The empty room gets a calibration hint; no room invents an "add an AP" hint.
	for _, hint := range view.Hints {
		if hint.Code == "move_closer" {
			t.Fatalf("unexpected move hint from sparse data: %+v", hint)
		}
	}
	if len(view.Hints) != 1 || view.Hints[0].Code != "calibrate" || view.Hints[0].RoomID != "empty" {
		t.Fatalf("hints = %+v", view.Hints)
	}
}

func TestBuildCoverageStaleAndMoveHint(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	layout := floorLayout{Rooms: []floorRoom{
		{ID: "a", Name: "A"}, {ID: "b", Name: "B"}, {ID: "c", Name: "C"}, {ID: "d", Name: "D"}, {ID: "e", Name: "E"},
	}}
	samples := []roomSample{
		coverageSample("a", now.Add(-10*24*time.Hour), map[string]float64{"ap1": -55, "ap2": -80}),
		coverageSample("b", now.Add(-10*24*time.Hour), map[string]float64{"ap1": -55, "ap2": -80}),
		coverageSample("c", now.Add(-40*24*time.Hour), map[string]float64{"ap1": -80, "ap2": -50}),
		coverageSample("d", now.Add(-40*24*time.Hour), map[string]float64{"ap1": -80, "ap2": -50}),
		coverageSample("e", now.Add(-40*24*time.Hour), map[string]float64{"ap1": -80, "ap2": -50}),
	}
	view := buildCoverage(layout, samples, map[string]string{"ap1": "Hall AP", "ap2": "Bedroom AP"}, now)
	if !view.Rooms[2].Stale {
		t.Fatal("room C should be stale")
	}
	found := false
	for _, hint := range view.Hints {
		if hint.Code == "move_closer" && hint.DeviceID == "ap1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing move_closer hint: %+v", view.Hints)
	}
}

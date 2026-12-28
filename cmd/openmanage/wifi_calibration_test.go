package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func samples(room string, vecs ...map[string]float64) []roomSample {
	var out []roomSample
	for _, v := range vecs {
		out = append(out, roomSample{RoomID: room, Signals: v})
	}
	return out
}

func liveReadings(now time.Time, a, b float64) []apReading {
	return []apReading{{DeviceID: "A", Smoothed: a, ObservedAt: now}, {DeviceID: "B", Smoothed: b, ObservedAt: now}}
}

func TestMatchCalibratedRoom(t *testing.T) {
	now := time.Now()
	hall := samples("hall", map[string]float64{"A": -45, "B": -70}, map[string]float64{"A": -48, "B": -72}, map[string]float64{"A": -44, "B": -69})
	bed := samples("bed", map[string]float64{"A": -62, "B": -52}, map[string]float64{"A": -60, "B": -50}, map[string]float64{"A": -64, "B": -54})
	all := append(append([]roomSample{}, hall...), bed...)
	win := 5 * time.Minute

	if r, ok := matchCalibratedRoom(all, liveReadings(now, -61, -51), now, win); !ok || r != "bed" {
		t.Fatalf("near the bedroom fingerprints: %q %v", r, ok)
	}
	if r, ok := matchCalibratedRoom(all, liveReadings(now, -46, -70), now, win); !ok || r != "hall" {
		t.Fatalf("near the hall fingerprints: %q %v", r, ok)
	}
	// Midway between both rooms: ambiguous, so the access point decides.
	if _, ok := matchCalibratedRoom(all, liveReadings(now, -53, -61), now, win); ok {
		t.Fatal("an in-between reading must not match")
	}
	// Far from every fingerprint.
	if _, ok := matchCalibratedRoom(all, liveReadings(now, -90, -90), now, win); ok {
		t.Fatal("a distant reading must not match")
	}
	// One access point only, or stale readings, cannot be matched.
	if _, ok := matchCalibratedRoom(all, liveReadings(now, -61, -51)[:1], now, win); ok {
		t.Fatal("one access point is not enough")
	}
	if _, ok := matchCalibratedRoom(all, liveReadings(now.Add(-time.Hour), -61, -51), now, win); ok {
		t.Fatal("stale readings must not match")
	}
	// A single trained room has no runner-up: it must not claim every nearby device.
	if _, ok := matchCalibratedRoom(hall, liveReadings(now, -46, -70), now, win); ok {
		t.Fatal("one trained room must not match")
	}
	// A room with fewer than calMinSamples fingerprints never matches.
	if _, ok := matchCalibratedRoom(bed[:2], liveReadings(now, -61, -51), now, win); ok {
		t.Fatal("an untrained room must not match")
	}
}

var calUserID = "11111111-1111-4111-8111-111111111111"

func calReq(method, target string, body any, role string) *http.Request {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, target, &buf)
	return req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: calUserID, Role: role}))
}

// Calibrate two rooms with a phone, then a phone connected to the hall AP whose signals match
// the bedroom is placed in the bedroom; a pinned room is a manual override and always wins.
func TestCalibrationEndToEnd(t *testing.T) {
	a, ids := newWifiTestApp(t)
	putTestLayout(t, a, ids)
	ctx := context.Background()
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role) VALUES('admin','not-a-real-hash','admin') RETURNING id::text`).Scan(&calUserID); err != nil {
		t.Fatal(err)
	}
	p := phone(9)
	now := time.Now()
	// What each access point answers when asked: AP1 has the phone, AP2 only hears it.
	heard1, heard2 := -45, -70
	a.calRead = func(_ context.Context, id string) (string, error) {
		if id == ids["AP1"] {
			return calOutput(p.MAC, heard1, 0), nil
		}
		return calOutput(p.MAC, 0, heard2), nil
	}
	poll := func(ap1, ap2 int) {
		t.Helper()
		heard1, heard2 = ap1, ap2
		if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{{MAC: p.MAC, Interface: "phy0-ap0", Signal: intp(ap1)}}); err != nil {
			t.Fatal(err)
		}
		if err := a.applySignalPoll(ctx, ids["AP1"], mergeSignalObs([]polledClient{{MAC: p.MAC, Signal: intp(ap1)}}, nil), now); err != nil {
			t.Fatal(err)
		}
		if err := a.applySignalPoll(ctx, ids["AP2"], mergeSignalObs(nil, []usteerObs{{MAC: p.MAC, Signal: ap2}}), now); err != nil {
			t.Fatal(err)
		}
	}
	_, got := rawClientList(t, a)
	_ = got
	poll(-45, -70)
	_, got = rawClientList(t, a)
	id := got[0].ID
	// Not enough access points hearing the device: refused.
	rec := httptest.NewRecorder()
	a.addCalibration(rec, calReq("POST", "/api/wifi/calibration", map[string]string{"client": id, "room_id": "nope"}, "admin"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown room: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	a.addCalibration(rec, calReq("POST", "/api/wifi/calibration", map[string]string{"client": id, "room_id": "hall"}, "readonly"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("readonly must be refused: %d", rec.Code)
	}
	train := func(room string, ap1, ap2 int) {
		t.Helper()
		for i := 0; i < 3; i++ {
			poll(ap1, ap2)
			rec := httptest.NewRecorder()
			a.addCalibration(rec, calReq("POST", "/api/wifi/calibration", map[string]string{"client": id, "room_id": room}, "operator"))
			if rec.Code != http.StatusOK {
				t.Fatalf("calibrate %s: %d %s", room, rec.Code, rec.Body)
			}
		}
	}
	train("hall", -45, -70)
	train("bed", -61, -51)
	rec = httptest.NewRecorder()
	a.listCalibration(rec, calReq("GET", "/api/wifi/calibration", nil, "readonly"))
	var cal []calibrationRoom
	if json.Unmarshal(rec.Body.Bytes(), &cal) != nil || len(cal) != 2 || !cal[0].Ready || cal[0].Samples != 3 {
		t.Fatalf("calibration list: %s", rec.Body)
	}
	// The phone is still connected to AP1 (hall) but now looks like the bedroom.
	poll(-60, -50)
	if err := a.estimateAll(ctx, 15*time.Minute, now); err != nil {
		t.Fatal(err)
	}
	_, got = rawClientList(t, a)
	if got[0].RoomID != "bed" || got[0].RoomSource != "calibrated" {
		t.Fatalf("expected the calibrated bedroom: %+v", got[0])
	}
	l, _ := a.loadFloorLayout(ctx)
	if r, _ := roomForClient(l, id, "", ids["AP1"], ids["AP1"], "bed", "", ""); r.ID != "bed" {
		t.Fatalf("stays must follow the calibrated room: %+v", r)
	}
	// Pin: a manual room, applied while connected too.
	rec = httptest.NewRecorder()
	req := calReq("PATCH", "/api/wifi-clients/"+id, map[string]string{"pinned_room_id": "hall"}, "operator")
	req.SetPathValue("id", id)
	a.updateWifiClient(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("pin: %d %s", rec.Code, rec.Body)
	}
	_, got = rawClientList(t, a)
	if got[0].PinnedRoomID != "hall" || got[0].RoomID != "hall" || got[0].RoomSource != "pin" {
		t.Fatalf("pin must override a connected device: %+v", got[0])
	}
	rec = httptest.NewRecorder()
	req = calReq("PATCH", "/api/wifi-clients/"+id, map[string]string{"pinned_room_id": "ghost"}, "operator")
	req.SetPathValue("id", id)
	a.updateWifiClient(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown pinned room: %d", rec.Code)
	}
	// Disconnected: the pin shows.
	if err := a.applyClientPoll(ctx, ids["AP1"], nil); err != nil {
		t.Fatal(err)
	}
	_, got = rawClientList(t, a)
	if got[0].Connected || got[0].RoomID != "hall" || got[0].RoomSource != "pin" {
		t.Fatalf("expected the pinned hall for a disconnected device: %+v", got[0])
	}
	// Reset removes a room's fingerprints.
	rec = httptest.NewRecorder()
	a.resetCalibration(rec, calReq("DELETE", "/api/wifi/calibration?room_id=bed", nil, "operator"))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d", rec.Code)
	}
	var n int
	_ = a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_room_samples WHERE room_id='bed'`).Scan(&n)
	if n != 0 {
		t.Fatalf("samples left: %d", n)
	}
}

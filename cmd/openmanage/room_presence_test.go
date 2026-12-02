package main

import (
	"testing"
	"time"
)

func testLayout() floorLayout {
	return floorLayout{
		Rooms: []floorRoom{
			{ID: "hall", Name: "Hall", X: 0, Y: 0, W: 5, H: 5},
			{ID: "bed", Name: "Bedroom", X: 6, Y: 0, W: 5, H: 5},
		},
		Placements: []floorPlacement{
			{DeviceID: "ap-hall", X: 2, Y: 2},
			{DeviceID: "ap-hall2", X: 3, Y: 3},
			{DeviceID: "ap-bed", X: 8, Y: 2},
			{DeviceID: "ap-wall", X: 5.5, Y: 2}, // between the rooms, not inside either
		},
	}
}

func TestFNVHashMatchesFloorPlanUI(t *testing.T) {
	t.Parallel()
	// Values computed with the UI's hash() in FloorPlan.tsx.
	if got := fnvHash("abc"); got != 440920331 {
		t.Fatalf("hash(abc)=%d", got)
	}
	if got := fnvHash("0123456789abcdef"); got != 2277258045 {
		t.Fatalf("hash=%d", got)
	}
}

func TestRoomForAP(t *testing.T) {
	t.Parallel()
	l := testLayout()
	if r, ok := roomForAP(l, "ap-hall", "c1"); !ok || r.ID != "hall" {
		t.Fatalf("%+v %v", r, ok)
	}
	if r, ok := roomForAP(l, "ap-wall", "c1"); !ok || (r.ID != "hall" && r.ID != "bed") {
		t.Fatalf("an AP outside every room uses the nearest: %+v %v", r, ok)
	}
	if _, ok := roomForAP(l, "not-placed", "c1"); ok {
		t.Fatal("an AP that is not on the plan has no room")
	}
	// An AP on a wall shared by two rooms serves both, picked by the client ID like the map.
	shared := floorLayout{
		Rooms:      []floorRoom{{ID: "a", Name: "A", X: 0, Y: 0, W: 5, H: 5}, {ID: "b", Name: "B", X: 5, Y: 0, W: 5, H: 5}},
		Placements: []floorPlacement{{DeviceID: "ap", X: 5, Y: 2}},
	}
	seen := map[string]bool{}
	for _, id := range []string{"abc", "0123456789abcdef", "x", "y", "z", "q"} {
		r, ok := roomForAP(shared, "ap", id)
		if !ok {
			t.Fatal("no room")
		}
		again, _ := roomForAP(shared, "ap", id)
		if r != again {
			t.Fatal("room choice must be stable per client")
		}
		seen[r.ID] = true
	}
	if !seen["a"] || !seen["b"] {
		t.Fatalf("shared wall should spread clients: %v", seen)
	}
	// The estimate wins; an estimate that is not placed falls back to the associated AP.
	if r, ok := roomForClient(l, "c", "", "ap-bed", "ap-hall", "", "", ""); !ok || r.ID != "bed" {
		t.Fatalf("%+v", r)
	}
	if r, ok := roomForClient(l, "c", "", "gone", "ap-hall", "", "", ""); !ok || r.ID != "hall" {
		t.Fatalf("%+v", r)
	}
}

func TestRoomForClientUsesPinAndName(t *testing.T) {
	t.Parallel()
	l := floorLayout{
		Rooms: []floorRoom{
			{ID: "hall", Name: "Hall", X: 0, Y: 0, W: 5, H: 5},
			{ID: "b1", Name: "Bedroom 1", X: 6, Y: 0, W: 5, H: 5},
			{ID: "b2", Name: "BR2", X: 12, Y: 0, W: 5, H: 5},
		},
		Placements: []floorPlacement{{DeviceID: "ap", X: 2, Y: 2}},
	}
	// A pin corrects the automatic room.
	if r, ok := roomForClient(l, "c", "", "ap", "ap", "", "b1", ""); !ok || r.ID != "b1" {
		t.Fatalf("pinned room: %+v %v", r, ok)
	}
	// A name that starts or ends with br1/br2 suggests the matching bedroom.
	if r, ok := roomForClient(l, "c", "", "ap", "ap", "", "", "br2-speaker"); !ok || r.ID != "b2" {
		t.Fatalf("name guess: %+v %v", r, ok)
	}
	// A pin is a manual choice and wins over calibration and a name.
	if r, ok := roomForClient(l, "c", "", "ap", "ap", "b1", "b2", "br2-speaker"); !ok || r.ID != "b2" {
		t.Fatalf("pin must win: %+v %v", r, ok)
	}
	// A Home Assistant area mapped to a room is the administrator's manual choice: it wins over
	// calibration and a pin.
	if r, ok := roomForClient(l, "c", "b2", "ap", "ap", "b1", "b1", "br1-speaker"); !ok || r.ID != "b2" {
		t.Fatalf("Home Assistant room must win: %+v %v", r, ok)
	}
	// A mapping to a room that no longer exists on the plan is ignored.
	if r, ok := roomForClient(l, "c", "gone", "ap", "ap", "b1", "", ""); !ok || r.ID != "b1" {
		t.Fatalf("unknown Home Assistant room must fall back: %+v %v", r, ok)
	}
	// Without a pin or matching name, the access point decides.
	if r, ok := roomForClient(l, "c", "", "ap", "ap", "", "", "kitchen-radio"); !ok || r.ID != "hall" {
		t.Fatalf("AP fallback: %+v %v", r, ok)
	}
}

func TestStayUnseenTimeout(t *testing.T) {
	t.Parallel()
	if got := stayUnseenTimeout(time.Minute); got != roomStayUnseenTimeout {
		t.Fatalf("%v", got)
	}
	if got := stayUnseenTimeout(10 * time.Minute); got != 30*time.Minute {
		t.Fatalf("a slow poll needs three intervals: %v", got)
	}
}

func TestAdvanceStay(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	timeout := roomStayUnseenTimeout
	hall, bed := roomRef{"hall", "Hall"}, roomRef{"bed", "Bedroom"}
	open := &openStay{ID: 1, Room: hall, Started: t0, LastSeen: t0.Add(5 * time.Minute)}

	// A first sighting opens a stay now.
	s := advanceStay(nil, &stayObs{Room: hall, HaveRoom: true, LastSeen: t0}, t0, timeout)
	if s.Open == nil || s.Open.ID != "hall" || !s.OpenAt.Equal(t0) || s.Close {
		t.Fatalf("open: %+v", s)
	}
	// The same room again only refreshes the stay.
	now := t0.Add(10 * time.Minute)
	s = advanceStay(open, &stayObs{Room: hall, HaveRoom: true, LastSeen: now}, now, timeout)
	if s.Close || s.Open != nil || !s.Touch || !s.TouchAt.Equal(now) {
		t.Fatalf("touch: %+v", s)
	}
	// A different room closes the stay now and opens the next at the same instant.
	s = advanceStay(open, &stayObs{Room: bed, HaveRoom: true, LastSeen: now}, now, timeout)
	if !s.Close || !s.CloseAt.Equal(now) || s.Open == nil || s.Open.ID != "bed" || !s.OpenAt.Equal(now) {
		t.Fatalf("room change: %+v", s)
	}
	// Disconnected for less than the timeout: the stay stays open.
	s = advanceStay(open, &stayObs{Room: hall, HaveRoom: true, LastSeen: t0.Add(5 * time.Minute)}, t0.Add(15*time.Minute), timeout)
	if s.Close || s.Open != nil {
		t.Fatalf("a short gap keeps the stay: %+v", s)
	}
	// Unseen for longer than the timeout: closed at the last time it was seen, not at "now".
	later := t0.Add(5*time.Minute + timeout + time.Second)
	s = advanceStay(open, &stayObs{Room: hall, HaveRoom: true, LastSeen: t0.Add(5 * time.Minute)}, later, timeout)
	if !s.Close || !s.CloseAt.Equal(t0.Add(5*time.Minute)) || s.Open != nil {
		t.Fatalf("gap: %+v", s)
	}
	// No observation at all (cleared, hidden, pruned) behaves the same.
	s = advanceStay(open, nil, later, timeout)
	if !s.Close || !s.CloseAt.Equal(t0.Add(5*time.Minute)) || s.Open != nil {
		t.Fatalf("untracked: %+v", s)
	}
	// Nothing open and nothing seen is a no-op.
	if s = advanceStay(nil, nil, later, timeout); s.Close || s.Open != nil || s.Touch {
		t.Fatalf("%+v", s)
	}
	// An AP that is not on the plan has no room: the stay ends now and nothing opens.
	s = advanceStay(open, &stayObs{HaveRoom: false, LastSeen: now}, now, timeout)
	if !s.Close || !s.CloseAt.Equal(now) || s.Open != nil {
		t.Fatalf("unplaced: %+v", s)
	}
	// The app was stopped for longer than the timeout: the old stay ends where it was last
	// refreshed and the current room starts a new one, so the gap is not counted.
	back := t0.Add(3 * time.Hour)
	s = advanceStay(open, &stayObs{Room: hall, HaveRoom: true, LastSeen: back}, back, timeout)
	if !s.Close || !s.CloseAt.Equal(t0.Add(5*time.Minute)) || s.Open == nil || !s.OpenAt.Equal(back) {
		t.Fatalf("restart gap: %+v", s)
	}
	// A close never ends before the stay started.
	early := &openStay{ID: 2, Room: hall, Started: t0, LastSeen: t0.Add(-time.Hour)}
	s = advanceStay(early, nil, later, timeout)
	if !s.Close || s.CloseAt.Before(t0) {
		t.Fatalf("%+v", s)
	}
}

// Placement hysteresis decides when a stay changes: noise inside the 6 dB margin never opens or
// closes one, a sustained lead moves it after the hold, and a second AP in the same room is not
// a new stay.
func TestStaysFollowPlacementHysteresis(t *testing.T) {
	t.Parallel()
	l := testLayout()
	const clientID = "c1"
	t0 := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	window := 15 * time.Minute
	var (
		prev   placement
		stay   *openStay
		opened []string
		closed int
		nextID int64
	)
	round := func(i int, hall, hall2, bed float64) {
		t.Helper()
		now := t0.Add(time.Duration(i) * time.Minute)
		readings := []apReading{
			{DeviceID: "ap-hall", Smoothed: hall, Connected: true, Source: "usteer", ObservedAt: now},
			{DeviceID: "ap-bed", Smoothed: bed, Source: "usteer", ObservedAt: now},
		}
		if hall2 != 0 {
			readings = append(readings, apReading{DeviceID: "ap-hall2", Smoothed: hall2, Source: "usteer", ObservedAt: now})
		}
		prev = estimatePlacement(prev, "ap-hall", true, readings, now, window)
		room, ok := roomForClient(l, clientID, "", prev.Device, "ap-hall", "", "", "")
		step := advanceStay(stay, &stayObs{Room: room, HaveRoom: ok, LastSeen: now}, now, roomStayUnseenTimeout)
		if step.Close {
			closed++
			stay = nil
		}
		if step.Open != nil {
			nextID++
			opened = append(opened, step.Open.ID)
			stay = &openStay{ID: nextID, Room: *step.Open, Started: step.OpenAt, LastSeen: now}
		} else if step.Touch && stay != nil {
			stay.LastSeen = step.TouchAt
		}
	}
	round(0, -50, 0, -70) // hall clearly stronger
	for i := 1; i <= 5; i++ {
		round(i, -60, 0, -56) // bedroom leads by only 4 dB: under the 6 dB margin
	}
	if len(opened) != 1 || opened[0] != "hall" || closed != 0 {
		t.Fatalf("noise must not move the stay: opened=%v closed=%d", opened, closed)
	}
	round(6, -70, 0, -55) // bedroom leads by 15 dB, first poll: held
	if len(opened) != 1 {
		t.Fatalf("one poll is not enough: %v", opened)
	}
	round(7, -70, 0, -55) // second poll: the estimate and the stay move
	if len(opened) != 2 || opened[1] != "bed" || closed != 1 {
		t.Fatalf("hold reached: opened=%v closed=%d", opened, closed)
	}
	// Roaming between two APs of the same room is not a new stay, and the app-level estimate
	// moving between them does not change the room.
	opened, closed = nil, 0
	prev, stay = placement{}, nil
	round(10, -50, 0, -80)
	round(11, -80, -45, -85) // ap-hall2 (same Hall room) takes over: the estimate moves, the room does not
	round(12, -80, -45, -85)
	if len(opened) != 1 || opened[0] != "hall" || closed != 0 {
		t.Fatalf("a second AP in the same room is one stay: opened=%v closed=%d", opened, closed)
	}
}

func TestRoomForClientTreatsGroupedRoomAsOneRoom(t *testing.T) {
	t.Parallel()
	l := floorLayout{
		Rooms: []floorRoom{
			{ID: "r1", Name: "Living room", X: 0, Y: 0, W: 6, H: 4, Group: "living"},
			{ID: "r1b", Name: "Living room", X: 0, Y: 4, W: 3.5, H: 3, Group: "living"},
			{ID: "r2", Name: "Kitchen", X: 6, Y: 0, W: 4, H: 4},
		},
		Placements: []floorPlacement{
			{DeviceID: "ap-join", X: 2, Y: 4}, // sits right on the open join between r1 and r1b
			{DeviceID: "ap-wing", X: 1, Y: 5}, // sits inside the smaller wing r1b
		},
	}
	// Both APs and pins/calibrations on r1b resolve to the single canonical room r1.
	for _, cid := range []string{"c1", "c2", "c3", "c4"} {
		if r, ok := roomForAP(l, "ap-join", cid); !ok || r.ID != "r1" || r.Name != "Living room" {
			t.Fatalf("ap-join %s = %+v %v", cid, r, ok)
		}
		if r, ok := roomForAP(l, "ap-wing", cid); !ok || r.ID != "r1" {
			t.Fatalf("ap-wing %s = %+v %v", cid, r, ok)
		}
	}
	if r, ok := roomForClient(l, "c1", "", "ap-wing", "ap-wing", "", "r1b", ""); !ok || r.ID != "r1" {
		t.Fatalf("pinned wing room = %+v %v", r, ok)
	}
}

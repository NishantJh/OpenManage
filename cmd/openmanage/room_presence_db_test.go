package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// putTestLayout stores two rooms with AP1 in the hall and AP2 in the bedroom.
func putTestLayout(t *testing.T, a *app, ids map[string]string) {
	t.Helper()
	layout := floorLayout{
		Rooms: []floorRoom{
			{ID: "hall", Name: "Hall", X: 0, Y: 0, W: 5, H: 5},
			{ID: "bed", Name: "Bedroom", X: 6, Y: 0, W: 5, H: 5},
		},
		Placements: []floorPlacement{{DeviceID: ids["AP1"], X: 2, Y: 2}, {DeviceID: ids["AP2"], X: 8, Y: 2}},
	}
	raw, _ := json.Marshal(layout)
	if _, err := a.db.Exec(context.Background(), `UPDATE floor_plan SET layout=$1 WHERE id=TRUE`, raw); err != nil {
		t.Fatal(err)
	}
}

// tick simulates one monitoring tick at now: the listed client is still connected (its last
// seen time is now), then stays are updated. Omit the poll to simulate a client that vanished.
func tickStays(t *testing.T, a *app, poll bool, apID string, p polledClient, now time.Time) {
	t.Helper()
	ctx := context.Background()
	if poll {
		if err := a.applyClientPoll(ctx, apID, []polledClient{p}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.db.Exec(ctx, `UPDATE wifi_client_state SET last_seen=$1`, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.updateRoomStays(ctx, 5*time.Minute, now); err != nil {
		t.Fatal(err)
	}
}

type stayRow struct {
	Room    string
	Started time.Time
	Ended   *time.Time
}

func storedStays(t *testing.T, a *app) []stayRow {
	t.Helper()
	rows, err := a.db.Query(context.Background(), `SELECT room_id, started_at, ended_at FROM wifi_room_stays ORDER BY started_at, id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []stayRow
	for rows.Next() {
		var s stayRow
		if err := rows.Scan(&s.Room, &s.Started, &s.Ended); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func TestRoomStaysLifecycleInDB(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	putTestLayout(t, a, ids)
	p := phone(1)
	t0 := time.Now().Truncate(time.Second)

	tickStays(t, a, true, ids["AP1"], p, t0)
	tickStays(t, a, true, ids["AP1"], p, t0.Add(2*time.Minute))
	// The phone moves to the bedroom AP.
	tickStays(t, a, true, ids["AP2"], p, t0.Add(4*time.Minute))
	tickStays(t, a, true, ids["AP2"], p, t0.Add(9*time.Minute))
	// Then it disappears. Within the timeout the stay is still open...
	tickStays(t, a, false, "", p, t0.Add(20*time.Minute))
	st := storedStays(t, a)
	if len(st) != 2 || st[0].Room != "hall" || st[0].Ended == nil || !st[0].Ended.Equal(t0.Add(4*time.Minute)) || st[1].Room != "bed" || st[1].Ended != nil {
		t.Fatalf("after the move: %+v", st)
	}
	// ...and past the timeout it is closed at the last time the phone was seen, not at "now".
	tickStays(t, a, false, "", p, t0.Add(9*time.Minute+roomStayUnseenTimeout+time.Minute))
	st = storedStays(t, a)
	if len(st) != 2 || st[1].Ended == nil || !st[1].Ended.Equal(t0.Add(9*time.Minute)) {
		t.Fatalf("after the gap: %+v", st)
	}
	// Coming back opens a new stay: the gap is not counted as time in a room.
	back := t0.Add(2 * time.Hour)
	tickStays(t, a, true, ids["AP1"], p, back)
	st = storedStays(t, a)
	if len(st) != 3 || st[2].Room != "hall" || st[2].Ended != nil || !st[2].Started.Equal(back) {
		t.Fatalf("after returning: %+v", st)
	}

	// The API clips time to the range and counts entries that started inside it.
	resp, err := a.roomStays(context.Background(), t0.Add(-time.Hour), back.Add(time.Hour), back.Add(10*time.Minute), "")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]roomStayRoom{}
	for _, r := range resp.Rooms {
		by[r.RoomID] = r
	}
	// hall: 4 min first stay + 10 min open stay (back .. back+10m) = 840 s; bed: 5 min (4m..9m) = 300 s.
	if by["hall"].Seconds != 840 || by["hall"].Entries != 2 || by["hall"].Clients != 1 || by["bed"].Seconds != 300 || by["bed"].Entries != 1 {
		t.Fatalf("%+v", resp.Rooms)
	}
	if len(resp.Clients) != 1 || resp.Clients[0].Entries != 3 || resp.Clients[0].Seconds != 1140 || len(resp.Clients[0].Rooms) != 2 {
		t.Fatalf("%+v", resp.Clients)
	}
	if len(resp.Timeline) != 0 {
		t.Fatal("the timeline is only returned for one client")
	}
	// A range that starts inside the first stay counts only the overlap and no entry.
	clip, err := a.roomStays(context.Background(), t0.Add(time.Minute), t0.Add(3*time.Minute), back, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(clip.Rooms) != 1 || clip.Rooms[0].RoomID != "hall" || clip.Rooms[0].Seconds != 120 || clip.Rooms[0].Entries != 0 {
		t.Fatalf("%+v", clip.Rooms)
	}
	// One client's timeline, newest first.
	id := resp.Clients[0].ID
	one, err := a.roomStays(context.Background(), t0.Add(-time.Hour), back.Add(time.Hour), back.Add(10*time.Minute), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(one.Timeline) != 3 || one.Timeline[0].RoomID != "hall" || one.Timeline[0].EndedAt != nil || one.Timeline[2].Seconds != 240 {
		t.Fatalf("%+v", one.Timeline)
	}
}

// The API names clients by hashed ID, label and masked hint only, and any signed-in role reads it.
func TestRoomStaysAPIHasNoMACAndAllowsEveryRole(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	putTestLayout(t, a, ids)
	p := phone(2)
	t0 := time.Now()
	tickStays(t, a, true, ids["AP1"], p, t0.Add(-10*time.Minute))
	tickStays(t, a, true, ids["AP1"], p, t0.Add(-5*time.Minute))
	if _, err := a.db.Exec(context.Background(), `UPDATE wifi_clients SET label='Alice phone'`); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"admin", "operator", "readonly"} {
		req := httptest.NewRequest(http.MethodGet, "/api/wifi/room-stays?from="+t0.Add(-time.Hour).UTC().Format(time.RFC3339), nil)
		rec := httptest.NewRecorder()
		a.wifiRoomStays(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", role, rec.Code, rec.Body)
		}
		body := strings.ToLower(rec.Body.String())
		if strings.Contains(body, strings.ToLower(p.MAC)) || strings.Contains(body, p.MAC[9:]) || !strings.Contains(body, p.MAC[:8]) {
			t.Fatalf("%s: response must carry only the masked hint: %s", role, rec.Body)
		}
		if !strings.Contains(body, "alice phone") || !strings.Contains(body, "••") {
			t.Fatalf("label and masked hint expected: %s", rec.Body)
		}
	}
	for _, q := range []string{"from=bad", "to=bad", "client=zz", "from=2026-01-01T00:00:00Z&to=2026-06-01T00:00:00Z", "from=2026-06-01T00:00:00Z&to=2026-01-01T00:00:00Z"} {
		rec := httptest.NewRecorder()
		a.wifiRoomStays(rec, httptest.NewRequest(http.MethodGet, "/api/wifi/room-stays?"+q, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
}

func TestRoomStaysSkipHiddenClients(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	putTestLayout(t, a, ids)
	p := phone(3)
	t0 := time.Now().Truncate(time.Second)
	tickStays(t, a, true, ids["AP1"], p, t0)
	if len(storedStays(t, a)) != 1 {
		t.Fatal("stay should open")
	}
	if _, err := a.db.Exec(context.Background(), `UPDATE wifi_clients SET hidden=TRUE`); err != nil {
		t.Fatal(err)
	}
	tickStays(t, a, false, "", p, t0.Add(time.Minute))
	st := storedStays(t, a)
	if len(st) != 1 || st[0].Ended == nil {
		t.Fatalf("hiding a client closes its stay: %+v", st)
	}
	resp, err := a.roomStays(context.Background(), t0.Add(-time.Hour), t0.Add(time.Hour), t0.Add(2*time.Minute), "")
	if err != nil || len(resp.Rooms) != 0 || len(resp.Clients) != 0 {
		t.Fatalf("hidden clients are left out: %+v %v", resp, err)
	}
	tickStays(t, a, true, ids["AP1"], p, t0.Add(2*time.Minute))
	if len(storedStays(t, a)) != 1 {
		t.Fatal("a hidden client gets no new stay")
	}
}

// A pin is the map's manual room and applies while the device is connected too, so the stay
// follows the pin rather than the access point.
func TestRoomStaysFollowPinWhileConnected(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	putTestLayout(t, a, ids)
	ctx := context.Background()
	p := phone(7)
	t0 := time.Now().Truncate(time.Second)
	tickStays(t, a, true, ids["AP1"], p, t0)
	if _, err := a.db.Exec(ctx, `UPDATE wifi_clients SET pinned_room_id='bed'`); err != nil {
		t.Fatal(err)
	}
	tickStays(t, a, true, ids["AP1"], p, t0.Add(time.Minute))
	st := storedStays(t, a)
	if len(st) != 2 || st[1].Room != "bed" || st[1].Ended != nil {
		t.Fatalf("a connected device follows its pin: %+v", st)
	}
	// The pin keeps applying once the device is not connected.
	if _, err := a.db.Exec(ctx, `UPDATE wifi_client_state SET connected=FALSE`); err != nil {
		t.Fatal(err)
	}
	if err := a.updateRoomStays(ctx, 5*time.Minute, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	st = storedStays(t, a)
	if len(st) != 2 || st[1].Room != "bed" || st[1].Ended != nil {
		t.Fatalf("a disconnected device stays in its pinned room: %+v", st)
	}
}

// Without floor plan rooms nothing is recorded, and a plan edit that removes the room closes it.
func TestRoomStaysNeedRoomsOnThePlan(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	p := phone(4)
	t0 := time.Now().Truncate(time.Second)
	tickStays(t, a, true, ids["AP1"], p, t0)
	if len(storedStays(t, a)) != 0 {
		t.Fatal("no rooms, no stays")
	}
	putTestLayout(t, a, ids)
	tickStays(t, a, true, ids["AP1"], p, t0.Add(time.Minute))
	if len(storedStays(t, a)) != 1 {
		t.Fatal("stay opens once the plan has rooms")
	}
	if _, err := a.db.Exec(context.Background(), `UPDATE floor_plan SET layout='{"rooms":[],"placements":[]}'`); err != nil {
		t.Fatal(err)
	}
	tickStays(t, a, true, ids["AP1"], p, t0.Add(2*time.Minute))
	st := storedStays(t, a)
	if len(st) != 1 || st[0].Ended == nil {
		t.Fatalf("%+v", st)
	}
}

func TestRoomStaysRetentionAndCascade(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	putTestLayout(t, a, ids)
	ctx := context.Background()
	p := phone(5)
	tickStays(t, a, true, ids["AP1"], p, time.Now())
	if _, err := a.db.Exec(ctx, `UPDATE wifi_room_stays SET ended_at=NOW() WHERE ended_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	// An old stay (ended 31 days ago), one inside the window (29 days ago), and the fresh one.
	for _, days := range []int{31, 29} {
		if _, err := a.db.Exec(ctx, `INSERT INTO wifi_room_stays(client_key,room_id,room_name,started_at,last_seen_at,ended_at)
			SELECT client_key,'hall','Hall',NOW()-make_interval(days => $1)-INTERVAL '1 hour',NOW()-make_interval(days => $1),NOW()-make_interval(days => $1) FROM wifi_clients`, days); err != nil {
			t.Fatal(err)
		}
	}
	a.pruneWifiClients(ctx)
	var n int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_room_stays`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("the 31 day old stay is pruned, the rest kept: n=%d err=%v", n, err)
	}
	// Clearing client data removes the stays with the client.
	if _, err := a.db.Exec(ctx, `DELETE FROM wifi_clients`); err != nil {
		t.Fatal(err)
	}
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_room_stays`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("stays must cascade with the client: n=%d err=%v", n, err)
	}
}

// The R3 hysteresis reaches the stays through the stored estimate: a weak lead moves nothing,
// a sustained lead moves the stay after the hold.
func TestRoomStaysFollowStoredEstimate(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	putTestLayout(t, a, ids)
	ctx := context.Background()
	p := phone(6)
	t0 := time.Now().Truncate(time.Second)
	round := func(i int, ap1, ap2 int) {
		t.Helper()
		now := t0.Add(time.Duration(i) * time.Minute)
		if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{{MAC: p.MAC, Interface: "phy0-ap0", Signal: intp(ap1)}}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.db.Exec(ctx, `UPDATE wifi_client_state SET last_seen=$1`, now); err != nil {
			t.Fatal(err)
		}
		if err := a.applySignalPoll(ctx, ids["AP1"], mergeSignalObs([]polledClient{{MAC: p.MAC, Signal: intp(ap1)}}, nil), now); err != nil {
			t.Fatal(err)
		}
		if err := a.applySignalPoll(ctx, ids["AP2"], mergeSignalObs(nil, []usteerObs{{MAC: p.MAC, Signal: ap2}}), now); err != nil {
			t.Fatal(err)
		}
		if err := a.estimateAll(ctx, 15*time.Minute, now); err != nil {
			t.Fatal(err)
		}
		if err := a.updateRoomStays(ctx, 5*time.Minute, now); err != nil {
			t.Fatal(err)
		}
	}
	round(0, -50, -70)
	for i := 1; i <= 4; i++ {
		round(i, -60, -57) // 3 dB apart: inside the margin
	}
	if st := storedStays(t, a); len(st) != 1 || st[0].Room != "hall" || st[0].Ended != nil {
		t.Fatalf("jitter must not split the stay: %+v", st)
	}
	for i := 5; i <= 12; i++ {
		round(i, -80, -45)
	}
	st := storedStays(t, a)
	if len(st) != 2 || st[0].Room != "hall" || st[0].Ended == nil || st[1].Room != "bed" || st[1].Ended != nil {
		t.Fatalf("a sustained lead moves the stay: %+v", st)
	}
	if !st[0].Ended.Equal(st[1].Started) {
		t.Fatalf("the stays are contiguous: %+v", st)
	}
}

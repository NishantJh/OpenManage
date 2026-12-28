package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// Per-room calibration (plan.md Section 12, R6, docs/wifi.md). The owner stands
// in a room with a tracked device and presses "Calibrate"; the smoothed signal each access
// point hears from it is stored as one fingerprint of that room. Later, a device whose live
// signals match a trained room's fingerprints is placed in that room, which separates rooms
// that share one nearest access point. Read-only toward devices: nothing here contacts or
// changes a device. Samples hold no client identity.

const (
	calMinSamples       = 3   // a room needs this many fingerprints before it can match
	calMaxPerRoom       = 30  // older ones are dropped
	calNeighbours       = 3   // nearest fingerprints averaged per room
	calMinShared        = 2   // access points a live reading and a fingerprint must share
	calMaxDistanceDB    = 9.0 // mean absolute dB difference above which nothing matches
	calMinGapDB         = 2.0 // the best room must beat the runner-up by this much
	calMaxSignalsPerRow = 16
)

// roomSample is one stored fingerprint.
type roomSample struct {
	RoomID    string
	Signals   map[string]float64 // device ID -> smoothed dBm
	CreatedAt time.Time
}

// sampleDistance is the mean absolute dB difference over the access points both vectors hold,
// and false when fewer than calMinShared are shared.
func sampleDistance(a, b map[string]float64) (float64, bool) {
	sum, n := 0.0, 0
	for id, av := range a {
		if bv, ok := b[id]; ok {
			sum += math.Abs(av - bv)
			n++
		}
	}
	if n < calMinShared {
		return 0, false
	}
	return sum / float64(n), true
}

// matchCalibratedRoom returns the trained room whose fingerprints are nearest to the fresh
// readings, or false when the data is too thin or ambiguous. Pure.
//
//   - Only fresh readings (within window) form the live vector; at least calMinShared access
//     points are needed, otherwise the access point already decides the room.
//   - A room needs calMinSamples fingerprints. Its score is the mean distance of its
//     calNeighbours nearest ones.
//   - At least two rooms must be trained, so there is a runner-up to be told apart from.
//   - The best score must be within calMaxDistanceDB and beat the runner-up by calMinGapDB.
func matchCalibratedRoom(samples []roomSample, readings []apReading, now time.Time, window time.Duration) (string, bool) {
	live := map[string]float64{}
	for _, r := range readings {
		if now.Sub(r.ObservedAt) <= window {
			live[r.DeviceID] = r.Smoothed
		}
	}
	if len(live) < calMinShared {
		return "", false
	}
	byRoom := map[string][]float64{}
	count := map[string]int{}
	for _, s := range samples {
		count[s.RoomID]++
		if d, ok := sampleDistance(live, s.Signals); ok {
			byRoom[s.RoomID] = append(byRoom[s.RoomID], d)
		}
	}
	type scored struct {
		room  string
		score float64
	}
	var all []scored
	for room, ds := range byRoom {
		if count[room] < calMinSamples || len(ds) < calMinSamples {
			continue
		}
		sort.Float64s(ds)
		k := calNeighbours
		if len(ds) < k {
			k = len(ds)
		}
		sum := 0.0
		for _, d := range ds[:k] {
			sum += d
		}
		all = append(all, scored{room, sum / float64(k)})
	}
	// One trained room has nothing to be told apart from: every device within the distance cap
	// would land in it, wherever it really is. Matching starts once two rooms are trained.
	if len(all) < 2 {
		return "", false
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].score != all[j].score {
			return all[i].score < all[j].score
		}
		return all[i].room < all[j].room
	})
	if all[0].score > calMaxDistanceDB {
		return "", false
	}
	if all[1].score-all[0].score < calMinGapDB {
		return "", false
	}
	return all[0].room, true
}

// loadRoomSamples reads the stored fingerprints of rooms that are still on the floor plan,
// collapsing joined room parts to their group canonical ID.
func (a *app) loadRoomSamples(ctx context.Context) ([]roomSample, error) {
	layout, err := a.loadFloorLayout(ctx)
	if err != nil {
		return nil, err
	}
	canonOf := make(map[string]string, len(layout.Rooms))
	for _, lr := range layout.logicalRooms() {
		for _, m := range lr.Members {
			canonOf[m.ID] = lr.Canonical.ID
		}
	}
	rows, err := a.db.Query(ctx, `SELECT room_id, signals, created_at FROM wifi_room_samples ORDER BY room_id, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []roomSample
	for rows.Next() {
		var s roomSample
		var raw []byte
		if err := rows.Scan(&s.RoomID, &raw, &s.CreatedAt); err != nil {
			return nil, err
		}
		cid, ok := canonOf[s.RoomID]
		if !ok || json.Unmarshal(raw, &s.Signals) != nil || len(s.Signals) == 0 {
			continue
		}
		s.RoomID = cid
		out = append(out, s)
	}
	return out, rows.Err()
}

type calibrationRoom struct {
	RoomID   string     `json:"room_id"`
	RoomName string     `json:"room_name"`
	Samples  int        `json:"samples"` // fingerprints from two or more access points
	Weak     int        `json:"weak"`    // from one access point: coverage map only
	LastAt   *time.Time `json:"last_at"`
	Ready    bool       `json:"ready"` // enough fingerprints to match
}

// listCalibration serves GET /api/wifi/calibration: one entry per floor plan room.
func (a *app) listCalibration(w http.ResponseWriter, r *http.Request) {
	layout, err := a.loadFloorLayout(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load calibration")
		return
	}
	counts := map[string]calibrationRoom{}
	rows, err := a.db.Query(r.Context(), `SELECT room_id, count(*) FILTER (WHERE aps >= $1)::int, count(*) FILTER (WHERE aps < $1)::int, max(created_at)
		FROM (SELECT room_id, created_at, (SELECT count(*) FROM jsonb_object_keys(signals)) AS aps FROM wifi_room_samples) s
		GROUP BY room_id`, calMinShared)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load calibration")
		return
	}
	defer rows.Close()
	for rows.Next() {
		var c calibrationRoom
		if err := rows.Scan(&c.RoomID, &c.Samples, &c.Weak, &c.LastAt); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load calibration")
			return
		}
		counts[c.RoomID] = c
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not load calibration")
		return
	}
	logical := layout.logicalRooms()
	out := make([]calibrationRoom, 0, len(logical))
	for _, lr := range logical {
		room := lr.Canonical
		var c calibrationRoom
		c.RoomID, c.RoomName = room.ID, room.Name
		for _, m := range lr.Members {
			if mc, ok := counts[m.ID]; ok {
				c.Samples += mc.Samples
				c.Weak += mc.Weak
				if mc.LastAt != nil && (c.LastAt == nil || mc.LastAt.After(*c.LastAt)) {
					t := *mc.LastAt
					c.LastAt = &t
				}
			}
		}
		c.Ready = c.Samples >= calMinSamples
		out = append(out, c)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// addCalibration serves POST /api/wifi/calibration {client, room_id}: asks the access points what
// they hear from that device now and stores it as one fingerprint of the room. One access point is
// enough to store (the coverage model uses it); telling rooms apart needs two. The answer lists
// what each access point said, so the page can say why.
func (a *app) addCalibration(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "add_calibration") {
		return
	}
	var in struct {
		Client string `json:"client"`
		RoomID string `json:"room_id"`
	}
	if err := decodeJSONBody(w, r, clientBodyLimit, &in); err != nil || !clientIDPattern.MatchString(in.Client) || !roomIDPattern.MatchString(in.RoomID) {
		writeError(w, http.StatusBadRequest, "request must name a device and a room")
		return
	}
	layout, err := a.loadFloorLayout(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not calibrate the room")
		return
	}
	canon, ok := layout.canonicalRoom(in.RoomID)
	if !ok {
		writeError(w, http.StatusNotFound, "room not found")
		return
	}
	roomID, roomName := canon.ID, canon.Name
	key, err := hex.DecodeString(in.Client)
	if err != nil {
		writeError(w, http.StatusBadRequest, "request must name a device and a room")
		return
	}
	aps, err := a.readHearing(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not calibrate the room")
		return
	}
	signals := map[string]float64{}
	for _, h := range aps {
		if h.DBM != nil && len(signals) < calMaxSignalsPerRow {
			signals[h.id] = *h.DBM
		}
	}
	answer := map[string]any{"saved": len(signals) > 0, "access_points": aps}
	if len(signals) == 0 {
		writeJSON(w, http.StatusOK, answer)
		return
	}
	raw, _ := json.Marshal(signals)
	actor := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not calibrate the room")
		return
	}
	defer tx.Rollback(r.Context())
	_, err = tx.Exec(r.Context(), `INSERT INTO wifi_room_samples(room_id,room_name,signals) VALUES($1,$2,$3)`, roomID, roomName, raw)
	if err == nil {
		_, err = tx.Exec(r.Context(), `DELETE FROM wifi_room_samples WHERE room_id=$1 AND anchor_key IS NULL AND id NOT IN
			(SELECT id FROM wifi_room_samples WHERE room_id=$1 AND anchor_key IS NULL
			ORDER BY (SELECT count(*) FROM jsonb_object_keys(signals)) >= $3 DESC, id DESC LIMIT $2)`, roomID, calMaxPerRoom, calMinShared)
	}
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, actor.ID, "wifi_calibration.add", "wifi_room", roomID, map[string]any{"access_points": len(signals)})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not calibrate the room")
		return
	}
	a.refreshPlacements(r.Context())
	writeJSON(w, http.StatusOK, answer)
}

// refreshPlacements re-estimates every client right after a fingerprint changed, so the map
// reflects it now and not at the next poll (up to ten minutes later).
func (a *app) refreshPlacements(ctx context.Context) {
	var secs int
	if err := a.db.QueryRow(ctx, `SELECT client_poll_interval_seconds FROM monitoring_settings WHERE id=TRUE`).Scan(&secs); err != nil {
		return
	}
	a.updatePlacements(ctx, time.Duration(secs)*time.Second, time.Now())
}

// freshClientSignals returns the smoothed dBm each access point currently hears from a client
// (device ID -> dBm), strongest first, at most calMaxSignalsPerRow of them.
func (a *app) freshClientSignals(ctx context.Context, clientKey []byte) (map[string]float64, error) {
	rows, err := a.db.Query(ctx, `SELECT s.device_id::text, s.smoothed_dbm
		FROM wifi_client_signals s CROSS JOIN monitoring_settings m
		WHERE s.client_key=$1
		  AND s.observed_at > NOW() - GREATEST(3 * m.client_poll_interval_seconds, $2::int) * INTERVAL '1 second'
		ORDER BY s.smoothed_dbm DESC LIMIT $3`, clientKey, int(placeMinFreshness.Seconds()), calMaxSignalsPerRow)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	signals := map[string]float64{}
	for rows.Next() {
		var id string
		var sm float32
		if err := rows.Scan(&id, &sm); err != nil {
			return nil, err
		}
		signals[id] = math.Round(float64(sm)*10) / 10
	}
	return signals, rows.Err()
}

// resetCalibration serves DELETE /api/wifi/calibration?room_id=: removes a room's hand-made
// fingerprints. Anchor fingerprints (R7) are managed from the Home Assistant settings.
func (a *app) resetCalibration(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "reset_calibration") {
		return
	}
	room := r.URL.Query().Get("room_id")
	if !roomIDPattern.MatchString(room) {
		writeError(w, http.StatusBadRequest, "invalid room")
		return
	}
	targetIDs := []string{room}
	auditRoom := room
	if layout, err := a.loadFloorLayout(r.Context()); err == nil {
		for _, lr := range layout.logicalRooms() {
			for _, m := range lr.Members {
				if m.ID == room {
					auditRoom = lr.Canonical.ID
					targetIDs = make([]string, 0, len(lr.Members))
					for _, mm := range lr.Members {
						targetIDs = append(targetIDs, mm.ID)
					}
					break
				}
			}
		}
	}
	actor := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not reset calibration")
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), `DELETE FROM wifi_room_samples WHERE room_id = ANY($1) AND anchor_key IS NULL`, targetIDs)
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, actor.ID, "wifi_calibration.reset", "wifi_room", auditRoom, map[string]any{"samples": tag.RowsAffected()})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not reset calibration")
		return
	}
	a.refreshPlacements(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

func layoutRoomName(l floorLayout, id string) (string, bool) {
	for _, r := range l.Rooms {
		if r.ID == id {
			return r.Name, true
		}
	}
	return "", false
}

var errRoomUnknown = errors.New("room not on the floor plan")

// pinRoom stores or clears a client's pinned room. An empty room clears it.
func (a *app) pinRoom(ctx context.Context, tx pgx.Tx, clientID, room string) error {
	if room == "" {
		_, err := tx.Exec(ctx, `UPDATE wifi_clients SET pinned_room_id=NULL WHERE client_key=decode($1,'hex')`, clientID)
		return err
	}
	layout, err := a.loadFloorLayout(ctx)
	if err != nil {
		return err
	}
	if _, ok := layoutRoomName(layout, room); !ok {
		return errRoomUnknown
	}
	_, err = tx.Exec(ctx, `UPDATE wifi_clients SET pinned_room_id=$2 WHERE client_key=decode($1,'hex')`, clientID, room)
	return err
}

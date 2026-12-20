package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Room stays (plan.md Section 12, R4, docs/wifi.md). A stay is one period a
// tracked client was placed in one floor plan room. Stays are derived from the placement the
// poll round already stores (wifi_client_state.est_device_id, which has the R3 hysteresis
// applied), so a signal flicker that does not move the estimate never opens or closes a stay.
// They are keyed by the hashed client ID like the rest of the client data, hold no MAC, and
// are kept for the same 30 days as the roaming history (pruneWifiClients). Nothing here
// contacts a device.

const (
	// roomStayUnseenTimeout is how long a client may go unseen (no poll lists it as connected)
	// before its stay is closed. The end of the stay is the last time it was seen, not the time
	// the gap was noticed. A longer poll interval raises it (see stayUnseenTimeout).
	roomStayUnseenTimeout = 15 * time.Minute
	// roomStayMaxRange bounds one API query.
	roomStayMaxRange   = 30 * 24 * time.Hour
	roomStayDefault    = 24 * time.Hour
	roomStayTimeline   = 500
	roomStayMaxClients = 200
)

// stayUnseenTimeout is roomStayUnseenTimeout, but never less than three poll intervals, so one
// missed poll cannot end a stay.
func stayUnseenTimeout(pollInterval time.Duration) time.Duration {
	if t := 3 * pollInterval; t > roomStayUnseenTimeout {
		return t
	}
	return roomStayUnseenTimeout
}

// roomRef names a floor plan room.
type roomRef struct {
	ID   string
	Name string
}

// fnvHash mirrors the floor plan UI's hash() (FNV-1a over the characters of the ID), so a
// client on an access point that sits on a wall shared by two rooms lands in the same room
// here as the dot does on the map.
func fnvHash(s string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}

// roomForAP is the room of an access point placed on the plan, chosen as the map's placeDots
// does: the rooms whose area (with a 1 cm tolerance) holds the AP, one of them picked by the
// client's ID when the AP is on a shared wall, else the room with the nearest centre.
func roomForAP(l floorLayout, deviceID, clientID string) (roomRef, bool) {
	var p *floorPlacement
	for i := range l.Placements {
		if l.Placements[i].DeviceID == deviceID {
			p = &l.Placements[i]
			break
		}
	}
	if p == nil || len(l.Rooms) == 0 {
		return roomRef{}, false
	}
	const eps = 0.01
	var touching []floorRoom
	seenGroup := map[string]bool{}
	for _, r := range l.Rooms {
		if p.X >= r.X-eps && p.X <= r.X+r.W+eps && p.Y >= r.Y-eps && p.Y <= r.Y+r.H+eps {
			canon, ok := l.canonicalRoom(r.ID)
			if !ok {
				canon = r
			}
			if seenGroup[canon.ID] {
				continue
			}
			seenGroup[canon.ID] = true
			touching = append(touching, canon)
		}
	}
	var room floorRoom
	if len(touching) > 0 {
		room = touching[int(fnvHash(clientID)%uint32(len(touching)))]
	} else {
		best := math.Inf(1)
		for _, r := range l.Rooms {
			if d := math.Hypot(r.X+r.W/2-p.X, r.Y+r.H/2-p.Y); d < best {
				best, room = d, r
			}
		}
		if canon, ok := l.canonicalRoom(room.ID); ok {
			room = canon
		}
	}
	return roomRef{ID: room.ID, Name: room.Name}, true
}

// roomForClient is the room a client is placed in. A Home Assistant area mapped to a floor plan
// room is the administrator's manual choice, so it wins. Then the room the administrator pinned
// ("Usually in"), which is also manual and applies while the device is connected, then its
// calibrated room (R6) when one matched and still exists on the plan, else the room its name
// suggests ("br1" -> Bedroom 1, as the map does), else that of its estimated AP, or of the AP it
// is associated with when the estimated one is not on the plan.
func roomForClient(l floorLayout, clientID, haRoom, estimatedDevice, associatedDevice, calibratedRoom, pinnedRoom, clientName string) (roomRef, bool) {
	if r, ok := l.canonicalRoom(haRoom); ok && haRoom != "" {
		return roomRef{ID: r.ID, Name: r.Name}, true
	}
	if r, ok := l.canonicalRoom(pinnedRoom); ok && pinnedRoom != "" {
		return roomRef{ID: r.ID, Name: r.Name}, true
	}
	if r, ok := l.canonicalRoom(calibratedRoom); ok && calibratedRoom != "" {
		return roomRef{ID: r.ID, Name: r.Name}, true
	}
	if r, ok := roomByName(l, clientName); ok {
		return r, true
	}
	if r, ok := roomForAP(l, estimatedDevice, clientID); ok {
		return r, true
	}
	return roomForAP(l, associatedDevice, clientID)
}

var bedroomName = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])br([0-9]+)(?:$|[^0-9a-z])`)

// roomByName guesses Bedroom 1/2 from a device name that starts or ends with "br1"/"br2", matching
// either "Bedroom 1" or "BR1" room names. It mirrors the floor plan UI's guess.
func roomByName(l floorLayout, name string) (roomRef, bool) {
	m := bedroomName.FindStringSubmatch(name)
	if m == nil {
		return roomRef{}, false
	}
	want := map[string]bool{"bedroom" + m[1]: true, "br" + m[1]: true}
	for _, lr := range l.logicalRooms() {
		if want[roomKey(lr.Canonical.Name)] {
			return roomRef{ID: lr.Canonical.ID, Name: lr.Canonical.Name}, true
		}
	}
	return roomRef{}, false
}

func roomKey(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// openStay is a stay row that has not been closed.
type openStay struct {
	ID       int64
	Room     roomRef
	Started  time.Time
	LastSeen time.Time
}

// stayObs is what the latest poll data says about one client. A nil *stayObs means the client
// is not tracked any more (hidden, cleared or seen too long ago).
type stayObs struct {
	Room     roomRef
	HaveRoom bool // false when the client's AP is not on the floor plan
	LastSeen time.Time
}

// stayStep is what to do to the stored stay of one client.
type stayStep struct {
	Close   bool
	CloseAt time.Time
	Open    *roomRef
	OpenAt  time.Time
	Touch   bool // only record that the client was still there at TouchAt
	TouchAt time.Time
}

// advanceStay decides how a client's stay changes. Pure.
//
//   - A client that is not tracked, or was last seen more than timeout ago, ends its stay at the
//     last time it was seen.
//   - A stay that was not refreshed for longer than timeout (the app was stopped) ends there
//     too, and the client's current room starts a new stay.
//   - A client whose AP is not on the plan has no room: the stay ends now.
//   - A different room ends the stay now and starts the next one. The room comes from the
//     stored estimate, so the R3 hysteresis already applied.
//   - A client that disconnected less than timeout ago keeps its stay (it is probably asleep),
//     and the same room again just refreshes it.
func advanceStay(open *openStay, obs *stayObs, now time.Time, timeout time.Duration) stayStep {
	var s stayStep
	closeAt := func(end time.Time) {
		if end.After(now) {
			end = now
		}
		if end.Before(open.Started) {
			end = open.Started
		}
		s.Close, s.CloseAt = true, end
	}
	if obs == nil || now.Sub(obs.LastSeen) > timeout {
		if open != nil {
			end := open.LastSeen
			if obs != nil && obs.LastSeen.After(end) {
				end = obs.LastSeen
			}
			closeAt(end)
		}
		return s
	}
	if open != nil && obs.LastSeen.Sub(open.LastSeen) > timeout {
		closeAt(open.LastSeen)
		open = nil
	}
	switch {
	case !obs.HaveRoom:
		if open != nil {
			closeAt(now)
		}
	case open == nil:
		room := obs.Room
		s.Open, s.OpenAt = &room, now
	case open.Room.ID != obs.Room.ID:
		closeAt(now)
		room := obs.Room
		s.Open, s.OpenAt = &room, now
	case obs.LastSeen.After(open.LastSeen):
		s.Touch, s.TouchAt = true, minTime(obs.LastSeen, now)
	}
	return s
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// presenceClient is one tracked client as the latest poll data places it.
type presenceClient struct {
	Key       []byte
	ID        string
	Room      roomRef
	HaveRoom  bool
	Connected bool // connected and polled recently enough to trust (the map's green dot)
	LastSeen  time.Time
}

// loadFloorLayout reads the stored floor plan rooms and AP placements.
func (a *app) loadFloorLayout(ctx context.Context) (floorLayout, error) {
	var raw []byte
	var l floorLayout
	if err := a.db.QueryRow(ctx, `SELECT layout FROM floor_plan WHERE id=TRUE`).Scan(&raw); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return l, nil
		}
		return l, err
	}
	err := json.Unmarshal(raw, &l)
	return l, err
}

// loadPresence returns every client that is not hidden and was seen within seenWithin, placed
// in a room of layout. A client hidden from the map is left out, so hiding a guest's phone
// also keeps it out of the stays and the Home Assistant counts.
func (a *app) loadPresence(ctx context.Context, layout floorLayout, pollInterval, seenWithin time.Duration, now time.Time) ([]presenceClient, error) {
	rows, err := a.db.Query(ctx, `SELECT s.client_key, s.device_id::text, COALESCE(s.est_device_id, s.device_id)::text, COALESCE(s.est_room_id,''),
			COALESCE(c.pinned_room_id,''), COALESCE(NULLIF(c.label,''), c.dhcp_name, ''), s.connected, s.last_seen,
			COALESCE(ha.room_id,'')
		FROM wifi_client_state s JOIN wifi_clients c ON c.client_key=s.client_key
		LEFT JOIN LATERAL (
			SELECT ar.room_id FROM ha_anchors n JOIN ha_areas ar USING (area_id)
			JOIN ha_api_settings st ON st.id=TRUE AND st.enabled
			WHERE n.mac_key=s.client_key AND NOT n.excluded AND ar.room_id IS NOT NULL
		) ha ON TRUE
		WHERE NOT c.hidden AND s.last_seen > $1 ORDER BY s.client_key`, now.Add(-seenWithin))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []presenceClient
	for rows.Next() {
		var p presenceClient
		var assoc, est, calRoom, pinnedRoom, haRoom, name string
		var connected bool
		if err := rows.Scan(&p.Key, &assoc, &est, &calRoom, &pinnedRoom, &name, &connected, &p.LastSeen, &haRoom); err != nil {
			return nil, err
		}
		p.ID = hexString(p.Key)
		p.Connected = connected && now.Sub(p.LastSeen) <= 2*pollInterval
		p.Room, p.HaveRoom = roomForClient(layout, p.ID, haRoom, est, assoc, calRoom, pinnedRoom, name)
		out = append(out, p)
	}
	return out, rows.Err()
}

const hexDigits = "0123456789abcdef"

func hexString(b []byte) string {
	out := make([]byte, 0, 2*len(b))
	for _, c := range b {
		out = append(out, hexDigits[c>>4], hexDigits[c&15])
	}
	return string(out)
}

// updateRoomStays closes and opens stays from the latest placements. Once per monitoring tick,
// after the placements were updated. Writes happen in one transaction.
func (a *app) updateRoomStays(ctx context.Context, pollInterval time.Duration, now time.Time) error {
	layout, err := a.loadFloorLayout(ctx)
	if err != nil {
		return err
	}
	timeout := stayUnseenTimeout(pollInterval)
	clients, err := a.loadPresence(ctx, layout, pollInterval, timeout, now)
	if err != nil {
		return err
	}
	obs := map[string]*stayObs{}
	for _, c := range clients {
		obs[string(c.Key)] = &stayObs{Room: c.Room, HaveRoom: c.HaveRoom, LastSeen: c.LastSeen}
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id, client_key, room_id, room_name, started_at, last_seen_at FROM wifi_room_stays WHERE ended_at IS NULL`)
	if err != nil {
		return err
	}
	open := map[string]*openStay{}
	for rows.Next() {
		var key []byte
		o := &openStay{}
		if err := rows.Scan(&o.ID, &key, &o.Room.ID, &o.Room.Name, &o.Started, &o.LastSeen); err != nil {
			rows.Close()
			return err
		}
		open[string(key)] = o
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	keys := map[string]bool{}
	for k := range obs {
		keys[k] = true
	}
	for k := range open {
		keys[k] = true
	}
	for k := range keys {
		step := advanceStay(open[k], obs[k], now, timeout)
		if step.Close {
			if _, err := tx.Exec(ctx, `UPDATE wifi_room_stays SET ended_at=$2::timestamptz, last_seen_at=GREATEST(last_seen_at,LEAST($2::timestamptz,$3::timestamptz)) WHERE id=$1`,
				open[k].ID, step.CloseAt, now); err != nil {
				return err
			}
		}
		if step.Touch {
			if _, err := tx.Exec(ctx, `UPDATE wifi_room_stays SET last_seen_at=$2 WHERE id=$1`, open[k].ID, step.TouchAt); err != nil {
				return err
			}
		}
		if step.Open != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO wifi_room_stays(client_key,room_id,room_name,started_at,last_seen_at) VALUES($1,$2,$3,$4,$4)`,
				[]byte(k), step.Open.ID, step.Open.Name, step.OpenAt); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

// closeOpenStays ends every open stay at the last time its client was refreshed. It runs while
// client tracking is off: the batch that normally closes stays does not run then, and the
// time with tracking off must not count as time in a room.
func (a *app) closeOpenStays(ctx context.Context) {
	if _, err := a.db.Exec(ctx, `UPDATE wifi_room_stays SET ended_at=GREATEST(started_at, LEAST(last_seen_at, NOW())) WHERE ended_at IS NULL`); err != nil {
		log.Printf("client tracking could not close room stays")
	}
}

// recordRoomStays is the monitoring-loop entry point. Failures are logged without detail.
func (a *app) recordRoomStays(ctx context.Context, pollInterval time.Duration, now time.Time) {
	if err := a.updateRoomStays(ctx, pollInterval, now); err != nil {
		log.Printf("client tracking could not update room stays")
	}
}

// pruneRoomStaysSQL deletes stays that ended (or were last seen) more than 30 days ago. Used by
// pruneWifiClients with the rest of the roaming history.
func pruneRoomStaysSQL() string {
	return `DELETE FROM wifi_room_stays WHERE COALESCE(ended_at, last_seen_at) < NOW() - INTERVAL '30 days'`
}

// ---- API ----

type roomStayRoom struct {
	RoomID   string  `json:"room_id"`
	RoomName string  `json:"room_name"`
	Entries  int     `json:"entries"`
	Clients  int     `json:"clients"`
	Seconds  float64 `json:"seconds"`
}

type roomStayClientRoom struct {
	RoomID   string  `json:"room_id"`
	RoomName string  `json:"room_name"`
	Entries  int     `json:"entries"`
	Seconds  float64 `json:"seconds"`
}

type roomStayClient struct {
	ID      string               `json:"id"`
	Label   string               `json:"label"`
	MACHint string               `json:"mac_hint"`
	Vendor  string               `json:"vendor,omitempty"`
	MAC     string               `json:"mac,omitempty"` // administrators only
	Entries int                  `json:"entries"`
	Seconds float64              `json:"seconds"`
	Rooms   []roomStayClientRoom `json:"rooms"`
}

type roomStayView struct {
	RoomID    string     `json:"room_id"`
	RoomName  string     `json:"room_name"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"` // null while the client is still there
	Seconds   float64    `json:"seconds"`  // inside the requested range
}

type roomStaysResponse struct {
	From     time.Time        `json:"from"`
	To       time.Time        `json:"to"`
	Rooms    []roomStayRoom   `json:"rooms"`
	Clients  []roomStayClient `json:"clients"`
	Timeline []roomStayView   `json:"timeline"` // only with ?client=, newest first
}

// wifiRoomStays serves GET /api/wifi/room-stays?from=&to=&client=. Any signed-in role may read
// it, like the floor plan and the client list it belongs to. Time in a room is clipped to the
// range; an entry counts when the stay started inside it. Clients are named by their hashed
// ID, label and masked MAC hint only. Hidden clients are left out.
func (a *app) wifiRoomStays(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	to, from := now, now.Add(-roomStayDefault)
	q := r.URL.Query()
	var err error
	if v := q.Get("to"); v != "" {
		if to, err = time.Parse(time.RFC3339, v); err != nil {
			writeError(w, http.StatusBadRequest, "to must be an RFC 3339 time")
			return
		}
		from = to.Add(-roomStayDefault)
	}
	if v := q.Get("from"); v != "" {
		if from, err = time.Parse(time.RFC3339, v); err != nil {
			writeError(w, http.StatusBadRequest, "from must be an RFC 3339 time")
			return
		}
	}
	if !from.Before(to) || to.Sub(from) > roomStayMaxRange {
		writeError(w, http.StatusBadRequest, "the range must be positive and at most 30 days")
		return
	}
	client := q.Get("client")
	if client != "" && !clientIDPattern.MatchString(client) {
		writeError(w, http.StatusBadRequest, "invalid client ID")
		return
	}
	resp, err := a.roomStays(r.Context(), from, to, now, client)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load room stays")
		return
	}
	if user, ok := r.Context().Value(userContextKey).(authUser); ok && canDo(user.Role, "see_client_macs") {
		macs := a.clientMACsByID(r.Context())
		for i := range resp.Clients {
			resp.Clients[i].MAC = macs[resp.Clients[i].ID]
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}

// stayOverlap is the SQL for the seconds a stay spends inside [$1, $2]; an open stay counts
// until $3 (now).
const stayOverlap = `GREATEST(0, EXTRACT(EPOCH FROM LEAST(` + stayEnd + `,$2) - GREATEST(st.started_at,$1)))`

// stayEnd is where a stay ends for the API. An open stay counts up to now, but never more than
// the unseen timeout past the last time it was refreshed, so a stopped app or batch cannot
// inflate the time (the timeout matches stayUnseenTimeout: 15 min or three poll intervals).
const stayEnd = `COALESCE(st.ended_at, LEAST($3::timestamptz, st.last_seen_at + (SELECT GREATEST(900, 3*client_poll_interval_seconds) FROM monitoring_settings LIMIT 1) * INTERVAL '1 second'))`

const stayFilter = `st.started_at < $2 AND ` + stayEnd + ` > $1 AND NOT c.hidden`

func (a *app) roomStays(ctx context.Context, from, to, now time.Time, client string) (roomStaysResponse, error) {
	resp := roomStaysResponse{From: from.UTC(), To: to.UTC(), Rooms: []roomStayRoom{}, Clients: []roomStayClient{}, Timeline: []roomStayView{}}
	rows, err := a.db.Query(ctx, `SELECT st.room_id, (array_agg(st.room_name ORDER BY st.started_at DESC))[1],
			(count(*) FILTER (WHERE st.started_at >= $1))::int, count(DISTINCT st.client_key)::int, COALESCE(sum(`+stayOverlap+`),0)::float8
		FROM wifi_room_stays st JOIN wifi_clients c ON c.client_key=st.client_key
		WHERE `+stayFilter+` GROUP BY st.room_id ORDER BY 5 DESC, 1`, from, to, now)
	if err != nil {
		return resp, err
	}
	for rows.Next() {
		var v roomStayRoom
		if err := rows.Scan(&v.RoomID, &v.RoomName, &v.Entries, &v.Clients, &v.Seconds); err != nil {
			rows.Close()
			return resp, err
		}
		v.Seconds = math.Round(v.Seconds)
		resp.Rooms = append(resp.Rooms, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return resp, err
	}
	crow, err := a.db.Query(ctx, `SELECT encode(st.client_key,'hex'), COALESCE(NULLIF(c.label,''),c.dhcp_name), c.mac_hint,
			st.room_id, (array_agg(st.room_name ORDER BY st.started_at DESC))[1],
			(count(*) FILTER (WHERE st.started_at >= $1))::int, COALESCE(sum(`+stayOverlap+`),0)::float8, (array_agg(c.mac_ciphertext))[1]
		FROM wifi_room_stays st JOIN wifi_clients c ON c.client_key=st.client_key
		WHERE `+stayFilter+` AND ($4 = '' OR st.client_key = decode($4,'hex'))
		GROUP BY st.client_key, c.label, c.dhcp_name, c.mac_hint, st.room_id`, from, to, now, client)
	if err != nil {
		return resp, err
	}
	key, _ := encryptionKey()
	byClient := map[string]*roomStayClient{}
	for crow.Next() {
		var id, label, hint string
		var cr roomStayClientRoom
		var macCiphertext []byte
		if err := crow.Scan(&id, &label, &hint, &cr.RoomID, &cr.RoomName, &cr.Entries, &cr.Seconds, &macCiphertext); err != nil {
			crow.Close()
			return resp, err
		}
		cr.Seconds = math.Round(cr.Seconds)
		c := byClient[id]
		if c == nil {
			c = &roomStayClient{ID: id, Label: label, MACHint: hint, Vendor: vendorForClientRow(key, id, label, hint, macCiphertext), Rooms: []roomStayClientRoom{}}
			byClient[id] = c
		}
		c.Entries += cr.Entries
		c.Seconds += cr.Seconds
		c.Rooms = append(c.Rooms, cr)
	}
	crow.Close()
	if err := crow.Err(); err != nil {
		return resp, err
	}
	for _, c := range byClient {
		sort.Slice(c.Rooms, func(i, j int) bool {
			if c.Rooms[i].Seconds != c.Rooms[j].Seconds {
				return c.Rooms[i].Seconds > c.Rooms[j].Seconds
			}
			return c.Rooms[i].RoomID < c.Rooms[j].RoomID
		})
		resp.Clients = append(resp.Clients, *c)
	}
	sort.Slice(resp.Clients, func(i, j int) bool {
		if resp.Clients[i].Seconds != resp.Clients[j].Seconds {
			return resp.Clients[i].Seconds > resp.Clients[j].Seconds
		}
		return resp.Clients[i].ID < resp.Clients[j].ID
	})
	if len(resp.Clients) > roomStayMaxClients {
		resp.Clients = resp.Clients[:roomStayMaxClients]
	}
	if client == "" {
		return resp, nil
	}
	trows, err := a.db.Query(ctx, `SELECT st.room_id, st.room_name, st.started_at, st.ended_at, `+stayOverlap+`::float8
		FROM wifi_room_stays st JOIN wifi_clients c ON c.client_key=st.client_key
		WHERE `+stayFilter+` AND st.client_key = decode($4,'hex')
		ORDER BY st.started_at DESC, st.id DESC LIMIT $5`, from, to, now, client, roomStayTimeline)
	if err != nil {
		return resp, err
	}
	defer trows.Close()
	for trows.Next() {
		var v roomStayView
		if err := trows.Scan(&v.RoomID, &v.RoomName, &v.StartedAt, &v.EndedAt, &v.Seconds); err != nil {
			return resp, err
		}
		v.Seconds = math.Round(v.Seconds)
		resp.Timeline = append(resp.Timeline, v)
	}
	return resp, trows.Err()
}

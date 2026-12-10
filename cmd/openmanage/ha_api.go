package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Home Assistant placement hints (plan.md Section 12, R7, docs/wifi.md). Opt-in and
// read-only. The app opens one WebSocket to the Home Assistant URL the administrator entered,
// authenticates with a long-lived access token, reads the area and device registries and
// closes. Nothing is ever written to Home Assistant. A Home Assistant device that has an area
// and a hardware address matching a Wi-Fi client becomes a fixed anchor: while it is connected,
// the signals the access points hear from it are stored as a fingerprint of its room (the R6
// samples table), so calibration needs no walking around. The token is one sealed blob (AAD
// bound to this setting) that the API never returns. Hardware addresses are not stored, only
// the keyed hash the Wi-Fi client list already uses.

const (
	haAPITokenAAD       = "openmanage:home-assistant-api:v1"
	haAPIBodyLimit      = 32 << 10
	haAPITimeout        = 25 * time.Second
	haAPIReadLimit      = 8 << 20 // the device registry of a big home is a few hundred KB
	haAPISyncEvery      = time.Hour
	haAPIMaxDevices     = 5000
	haAnchorRefresh     = 10 * time.Minute // an anchor's fingerprint is rewritten at most this often
	haAPITokenMaxLen    = 2048
	haAPINameMaxLen     = 100
	haAPIStatusMaxLen   = 300
	haAPIMaxZigbeeHints = 500
)

var errHAToken = errors.New("the stored Home Assistant token could not be read (check OPENMANAGE_ENCRYPTION_KEY)")

// ---- Registry fetch ----

type haArea struct {
	ID   string `json:"area_id"`
	Name string `json:"name"`
}

type haDeviceEntry struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	NameByUser  string     `json:"name_by_user"`
	AreaID      string     `json:"area_id"`
	DisabledBy  *string    `json:"disabled_by"`
	Connections [][]string `json:"connections"`
	Identifiers [][]string `json:"identifiers"`
}

type haEntityEntry struct {
	EntityID            string  `json:"entity_id"`
	DeviceID            string  `json:"device_id"`
	AreaID              string  `json:"area_id"`
	DisabledBy          *string `json:"disabled_by"`
	Platform            string  `json:"platform"`
	DeviceClass         string  `json:"device_class"`
	OriginalDeviceClass string  `json:"original_device_class"`
}

type haStateEntry struct {
	EntityID    string `json:"entity_id"`
	State       string `json:"state"`
	LastChanged string `json:"last_changed"`
	Attributes  struct {
		DeviceClass  string `json:"device_class"`
		FriendlyName string `json:"friendly_name"`
	} `json:"attributes"`
}

type haRegistry struct {
	Areas           []haArea
	Devices         []haDeviceEntry
	Entities        []haEntityEntry
	States          []haStateEntry
	HintsIncomplete bool
}

// haRegistryFetcher reads the registries; the WebSocket client is the real one, tests use a fake.
type haRegistryFetcher interface {
	Fetch(ctx context.Context, rawURL, caPEM, token string) (haRegistry, error)
}

type haWSFetcher struct{}

// haWSURL turns the administrator's http(s) URL into the WebSocket endpoint. Only a scheme, a
// host and an optional port are accepted: no credentials, query or path.
func haWSURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || !validBrokerHost(u.Hostname()) {
		return "", false
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	default:
		return "", false
	}
	if p := u.Port(); p != "" && (len(p) > 5 || p == "0") {
		return "", false
	}
	u.Path = "/api/websocket"
	return u.String(), true
}

type haFrame struct {
	ID      int             `json:"id"`
	Type    string          `json:"type"`
	Success bool            `json:"success"`
	Result  json.RawMessage `json:"result"`
}

func (haWSFetcher) Fetch(ctx context.Context, rawURL, caPEM, token string) (haRegistry, error) {
	var reg haRegistry
	ws, ok := haWSURL(rawURL)
	if !ok {
		return reg, errors.New("the Home Assistant address must look like http://homeassistant.local:8123")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if caPEM != "" {
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM([]byte(caPEM))
		cfg.RootCAs = pool
	}
	ctx, cancel := context.WithTimeout(ctx, haAPITimeout)
	defer cancel()
	dialer := websocket.Dialer{
		TLSClientConfig:  cfg,
		HandshakeTimeout: 10 * time.Second,
		NetDialContext:   (&net.Dialer{Timeout: 10 * time.Second, Control: refuseLinkLocalDial}).DialContext,
	}
	conn, _, err := dialer.DialContext(ctx, ws, nil)
	if err != nil {
		return reg, errors.New("could not connect to Home Assistant (address, port, certificate)")
	}
	defer conn.Close()
	// DialContext no longer watches ctx once connected: close the socket so a cancelled read stops.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	conn.SetReadLimit(haAPIReadLimit)
	_ = conn.SetReadDeadline(time.Now().Add(haAPITimeout))
	_ = conn.SetWriteDeadline(time.Now().Add(haAPITimeout))
	read := func() (haFrame, error) {
		var f haFrame
		return f, conn.ReadJSON(&f)
	}
	if f, err := read(); err != nil || f.Type != "auth_required" {
		return reg, errors.New("that address did not answer like Home Assistant")
	}
	if err := conn.WriteJSON(map[string]any{"type": "auth", "access_token": token}); err != nil {
		return reg, errors.New("could not talk to Home Assistant")
	}
	if f, err := read(); err != nil || f.Type != "auth_ok" {
		return reg, errors.New("the Home Assistant server refused the token (it must be a long-lived access token of an administrator)")
	}
	cmds := []struct {
		id  int
		typ string
	}{
		{1, "config/area_registry/list"},
		{2, "config/device_registry/list"},
		{3, "config/entity_registry/list"},
		{4, "get_states"},
	}
	for _, c := range cmds {
		if err := conn.WriteJSON(map[string]any{"id": c.id, "type": c.typ}); err != nil {
			return reg, errors.New("could not talk to Home Assistant")
		}
	}
	seen := map[int]bool{}
	for len(seen) < len(cmds) {
		f, err := read()
		if err != nil {
			if seen[1] && seen[2] {
				reg.HintsIncomplete = true
				break
			}
			return haRegistry{}, errors.New("the Home Assistant server did not answer in time")
		}
		if f.Type != "result" || f.ID < 1 || f.ID > len(cmds) || seen[f.ID] {
			continue
		}
		seen[f.ID] = true
		if !f.Success {
			if f.ID <= 2 {
				return haRegistry{}, errors.New("the Home Assistant server would not list areas and devices (the token must belong to an administrator)")
			}
			reg.HintsIncomplete = true
			continue
		}
		r := bytes.TrimSpace(f.Result)
		if len(r) == 0 || r[0] != '[' {
			if f.ID <= 2 {
				return haRegistry{}, errors.New("the Home Assistant server sent an unexpected answer")
			}
			reg.HintsIncomplete = true
			continue
		}
		switch f.ID {
		case 1:
			err = json.Unmarshal(f.Result, &reg.Areas)
		case 2:
			err = json.Unmarshal(f.Result, &reg.Devices)
		case 3:
			if err = json.Unmarshal(f.Result, &reg.Entities); err != nil {
				reg.Entities = nil
				reg.HintsIncomplete = true
			}
		case 4:
			if err = json.Unmarshal(f.Result, &reg.States); err != nil {
				reg.States = nil
				reg.HintsIncomplete = true
			}
		}
		if err != nil && f.ID <= 2 {
			return haRegistry{}, errors.New("the Home Assistant server sent an unexpected answer")
		}
	}
	if !seen[1] || !seen[2] {
		return haRegistry{}, errors.New("the Home Assistant server did not answer in time")
	}
	return reg, nil
}

// ---- Anchors from a registry ----

type haAnchorEntry struct {
	MACKey []byte
	AreaID string
	Name   string
}

// haAnchorsFromRegistry returns the areas, and one anchor per distinct hardware address of an
// enabled device that sits in a known area. Pure.
func haAnchorsFromRegistry(reg haRegistry, key []byte) ([]haArea, []haAnchorEntry) {
	areas := make([]haArea, 0, len(reg.Areas))
	known := map[string]bool{}
	for _, ar := range reg.Areas {
		if ar.ID == "" || len(ar.ID) > 100 || known[ar.ID] {
			continue
		}
		known[ar.ID] = true
		areas = append(areas, haArea{ID: ar.ID, Name: clip(ar.Name, haAPINameMaxLen)})
	}
	var anchors []haAnchorEntry
	seen := map[string]bool{}
	for _, d := range reg.Devices {
		if d.DisabledBy != nil || !known[d.AreaID] {
			continue
		}
		name := clip(d.NameByUser, haAPINameMaxLen)
		if name == "" {
			name = clip(d.Name, haAPINameMaxLen)
		}
		for _, c := range d.Connections {
			if len(c) != 2 || c[0] != "mac" {
				continue
			}
			mac, ok := normalizeMAC(c[1])
			if !ok {
				continue
			}
			k := clientKey(key, mac)
			if seen[string(k)] {
				continue
			}
			seen[string(k)] = true
			anchors = append(anchors, haAnchorEntry{MACKey: k, AreaID: d.AreaID, Name: name})
		}
	}
	return areas, anchors
}

// ---- Zigbee presence hints (read-only hints only; never calibration anchors) ----

type haZigbeeHint struct {
	EntityID    string
	AreaID      string
	DeviceName  string
	SensorKind  string
	Occupied    bool
	LastChanged *time.Time
}

func haDeviceHasMAC(d haDeviceEntry) bool {
	for _, c := range d.Connections {
		if len(c) == 2 && c[0] == "mac" {
			if _, ok := normalizeMAC(c[1]); ok {
				return true
			}
		}
	}
	return false
}

func haDeviceIsZigbee(d haDeviceEntry, platform string) bool {
	for _, c := range d.Connections {
		if len(c) >= 1 && strings.EqualFold(c[0], "zigbee") {
			return true
		}
	}
	for _, id := range d.Identifiers {
		if len(id) == 0 {
			continue
		}
		dom := strings.ToLower(id[0])
		if dom == "zha" || dom == "zigbee2mqtt" || dom == "deconz" {
			return true
		}
		if dom == "mqtt" && len(id) > 1 && strings.Contains(strings.ToLower(id[1]), "zigbee2mqtt") {
			return true
		}
	}
	switch strings.ToLower(platform) {
	case "zha", "zigbee2mqtt", "deconz":
		return true
	}
	return false
}

// haZigbeeHintsFromRegistry extracts room occupancy/motion/presence hints from enabled Zigbee
// binary sensors in known areas. Pure. Never produces Wi-Fi calibration anchors.
func haZigbeeHintsFromRegistry(reg haRegistry) []haZigbeeHint {
	knownAreas := map[string]bool{}
	for _, ar := range reg.Areas {
		if ar.ID != "" && len(ar.ID) <= 100 {
			knownAreas[ar.ID] = true
		}
	}
	devices := map[string]haDeviceEntry{}
	for _, d := range reg.Devices {
		if d.ID == "" || d.DisabledBy != nil || haDeviceHasMAC(d) {
			continue
		}
		devices[d.ID] = d
	}
	states := map[string]haStateEntry{}
	for _, st := range reg.States {
		if st.EntityID != "" {
			states[st.EntityID] = st
		}
	}
	hints := []haZigbeeHint{}
	seen := map[string]bool{}
	for _, e := range reg.Entities {
		if e.DisabledBy != nil || !strings.HasPrefix(e.EntityID, "binary_sensor.") || len(e.EntityID) > 160 || seen[e.EntityID] {
			continue
		}
		dev, hasDev := devices[e.DeviceID]
		if !hasDev || !haDeviceIsZigbee(dev, e.Platform) {
			continue
		}
		areaID := dev.AreaID
		if e.AreaID != "" {
			areaID = e.AreaID
		}
		if !knownAreas[areaID] {
			continue
		}
		st := states[e.EntityID]
		kind := strings.ToLower(strings.TrimSpace(e.DeviceClass))
		if kind == "" {
			kind = strings.ToLower(strings.TrimSpace(e.OriginalDeviceClass))
		}
		if kind == "" {
			kind = strings.ToLower(strings.TrimSpace(st.Attributes.DeviceClass))
		}
		switch kind {
		case "occupancy", "motion", "presence":
		default:
			continue
		}
		name := clip(dev.NameByUser, haAPINameMaxLen)
		if name == "" {
			name = clip(dev.Name, haAPINameMaxLen)
		}
		if name == "" {
			name = clip(st.Attributes.FriendlyName, haAPINameMaxLen)
		}
		if name == "" {
			name = clip(e.EntityID, haAPINameMaxLen)
		}
		var changed *time.Time
		if st.LastChanged != "" {
			if t, err := time.Parse(time.RFC3339Nano, st.LastChanged); err == nil {
				u := t.UTC()
				changed = &u
			}
		}
		seen[e.EntityID] = true
		hints = append(hints, haZigbeeHint{
			EntityID:    e.EntityID,
			AreaID:      areaID,
			DeviceName:  name,
			SensorKind:  kind,
			Occupied:    strings.EqualFold(strings.TrimSpace(st.State), "on"),
			LastChanged: changed,
		})
	}
	sort.Slice(hints, func(i, j int) bool { return hints[i].EntityID < hints[j].EntityID })
	if len(hints) > haAPIMaxZigbeeHints {
		hints = hints[:haAPIMaxZigbeeHints]
	}
	return hints
}

// ---- Settings ----

type haAPISettings struct {
	Enabled     bool
	URL         string
	CAPEM       string
	Token       []byte
	LastStatus  string
	LastMessage string
	LastSyncAt  *time.Time
}

func (a *app) loadHAAPISettings(ctx context.Context) (haAPISettings, error) {
	var s haAPISettings
	err := a.db.QueryRow(ctx, `SELECT enabled, url, ca_pem, token_ciphertext, last_status, last_message, last_sync_at
		FROM ha_api_settings WHERE id=TRUE`).Scan(&s.Enabled, &s.URL, &s.CAPEM, &s.Token, &s.LastStatus, &s.LastMessage, &s.LastSyncAt)
	return s, err
}

func sealHAToken(token string) ([]byte, error) {
	key, err := encryptionKey()
	if err != nil {
		return nil, err
	}
	return sealSecret(key, []byte(token), haAPITokenAAD)
}

func openHAToken(ct []byte) (string, error) {
	key, err := encryptionKey()
	if err != nil {
		return "", err
	}
	b, err := openSecret(key, ct, haAPITokenAAD)
	return string(b), err
}

func (a *app) registryFetcher() haRegistryFetcher {
	if a.haAPI != nil {
		return a.haAPI
	}
	return haWSFetcher{}
}

// haAPIState remembers when the last sync ran. In memory only.
type haAPIState struct {
	mu   sync.Mutex
	last time.Time
}

func (h *haAPIState) due(now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return now.Sub(h.last) >= haAPISyncEvery
}

func (h *haAPIState) mark(now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.last = now
}

// syncHA reads the registries and replaces the stored areas and anchors. The area-to-room
// mapping and the excluded flags of things that still exist are kept. Fingerprints of anchors
// that are gone are removed.
func (a *app) syncHA(ctx context.Context) error {
	s, err := a.loadHAAPISettings(ctx)
	if err != nil {
		return errors.New("could not load the settings")
	}
	if s.URL == "" || len(s.Token) == 0 {
		return errors.New("save the Home Assistant address and token first")
	}
	token, err := openHAToken(s.Token)
	if err != nil {
		a.recordHAAPIStatus(ctx, false, errHAToken.Error(), false)
		return errHAToken
	}
	reg, ferr := a.registryFetcher().Fetch(ctx, s.URL, s.CAPEM, token)
	if ferr != nil {
		a.recordHAAPIStatus(ctx, false, ferr.Error(), false)
		return ferr
	}
	if len(reg.Devices) > haAPIMaxDevices {
		// A partial list would make the sync delete every anchor past the cutoff.
		msg := "Home Assistant lists more than " + strconv.Itoa(haAPIMaxDevices) + " devices; nothing was changed"
		a.recordHAAPIStatus(ctx, false, msg, false)
		return errors.New(msg)
	}
	key, err := encryptionKey()
	if err != nil {
		a.recordHAAPIStatus(ctx, false, errHAToken.Error(), false)
		return errHAToken
	}
	areas, anchors := haAnchorsFromRegistry(reg, key)
	var hints []haZigbeeHint
	updateHints := !reg.HintsIncomplete
	if updateHints {
		hints = haZigbeeHintsFromRegistry(reg)
	}
	if err := a.storeHARegistry(ctx, areas, anchors, hints, updateHints); err != nil {
		log.Printf("home assistant registry could not be stored")
		a.recordHAAPIStatus(ctx, false, "could not store the areas and devices", false)
		return errors.New("could not store the areas and devices")
	}
	msg := "Read " + strconv.Itoa(len(areas)) + " areas and " + strconv.Itoa(len(anchors)) + " devices with a hardware address"
	if updateHints && len(hints) > 0 {
		msg += " plus " + strconv.Itoa(len(hints)) + " Zigbee presence hints"
	}
	a.recordHAAPIStatus(ctx, true, msg+".", true)
	return nil
}

func (a *app) storeHARegistry(ctx context.Context, areas []haArea, anchors []haAnchorEntry, hints []haZigbeeHint, updateHints bool) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	ids := make([]string, 0, len(areas))
	for _, ar := range areas {
		ids = append(ids, ar.ID)
		if _, err := tx.Exec(ctx, `INSERT INTO ha_areas(area_id,name) VALUES($1,$2)
			ON CONFLICT (area_id) DO UPDATE SET name=EXCLUDED.name`, ar.ID, ar.Name); err != nil {
			return err
		}
	}
	// Fingerprints of anchors in vanished areas go first: deleting the area cascades the anchor row.
	if _, err := tx.Exec(ctx, `DELETE FROM wifi_room_samples WHERE anchor_key IN
		(SELECT mac_key FROM ha_anchors WHERE NOT (area_id = ANY($1::text[])))`, ids); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM ha_areas WHERE NOT (area_id = ANY($1::text[]))`, ids); err != nil {
		return err
	}
	keys := make([][]byte, 0, len(anchors))
	for _, an := range anchors {
		keys = append(keys, an.MACKey)
		// An anchor that moved to another area loses its old fingerprint; the next round writes a new one.
		if _, err := tx.Exec(ctx, `DELETE FROM wifi_room_samples w USING ha_anchors n
			WHERE w.anchor_key=n.mac_key AND n.mac_key=$1 AND n.area_id <> $2`, an.MACKey, an.AreaID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ha_anchors(mac_key,area_id,name) VALUES($1,$2,$3)
			ON CONFLICT (mac_key) DO UPDATE SET area_id=EXCLUDED.area_id, name=EXCLUDED.name`, an.MACKey, an.AreaID, an.Name); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM ha_anchors WHERE NOT (mac_key = ANY($1::bytea[]))`, keys); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM wifi_room_samples WHERE anchor_key IS NOT NULL AND NOT (anchor_key = ANY($1::bytea[]))`, keys); err != nil {
		return err
	}
	if updateHints {
		entityIDs := make([]string, 0, len(hints))
		for _, h := range hints {
			entityIDs = append(entityIDs, h.EntityID)
			if _, err := tx.Exec(ctx, `INSERT INTO ha_zigbee_hints(entity_id,area_id,device_name,sensor_kind,occupied,last_changed,updated_at)
				VALUES($1,$2,$3,$4,$5,$6,NOW())
				ON CONFLICT (entity_id) DO UPDATE SET
					area_id=EXCLUDED.area_id, device_name=EXCLUDED.device_name, sensor_kind=EXCLUDED.sensor_kind,
					occupied=EXCLUDED.occupied, last_changed=EXCLUDED.last_changed, updated_at=NOW()`,
				h.EntityID, h.AreaID, h.DeviceName, h.SensorKind, h.Occupied, h.LastChanged); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM ha_zigbee_hints WHERE NOT (entity_id = ANY($1::text[]))`, entityIDs); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (a *app) recordHAAPIStatus(ctx context.Context, ok bool, message string, synced bool) {
	status := "error"
	if ok {
		status = "ok"
	}
	if _, err := a.db.Exec(ctx, `UPDATE ha_api_settings SET last_status=$1, last_message=$2,
		last_sync_at=CASE WHEN $3 THEN NOW() ELSE last_sync_at END WHERE id=TRUE`, status, clip(message, haAPIStatusMaxLen), synced); err != nil {
		log.Printf("home assistant sync status could not be stored")
	}
}

// ---- Background work (called from the client tracking loop) ----

// haAPITick syncs the registries about hourly and refreshes anchor fingerprints. Cheap when the
// feature is off: one row read.
func (a *app) haAPITick(ctx context.Context, now time.Time) {
	s, err := a.loadHAAPISettings(ctx)
	if err != nil || !s.Enabled {
		return
	}
	if a.haState.due(now) {
		a.haState.mark(now) // a failure waits a full period too
		if err := a.syncHA(ctx); err != nil {
			log.Printf("home assistant sync failed")
		}
	}
	a.refreshAnchorSamples(ctx)
}

// refreshAnchorSamples stores a fingerprint for each non-excluded anchor whose area is mapped to
// a floor plan room and which at least two access points hear right now.
func (a *app) refreshAnchorSamples(ctx context.Context) {
	layout, err := a.loadFloorLayout(ctx)
	if err != nil {
		return
	}
	// Only anchors whose fingerprint is missing, stale or for another room: the monitor tick is short.
	rows, err := a.db.Query(ctx, `SELECT n.mac_key, ar.room_id FROM ha_anchors n JOIN ha_areas ar USING (area_id)
		LEFT JOIN wifi_room_samples w ON w.anchor_key=n.mac_key
		WHERE NOT n.excluded AND ar.room_id IS NOT NULL
		  AND EXISTS (SELECT 1 FROM wifi_clients c WHERE c.client_key=n.mac_key)
		  AND (w.id IS NULL OR w.room_id <> ar.room_id OR w.created_at < NOW() - $1::int * INTERVAL '1 second')`, int(haAnchorRefresh.Seconds()))
	if err != nil {
		return
	}
	type target struct {
		key  []byte
		room string
	}
	var targets []target
	for rows.Next() {
		var t target
		if rows.Scan(&t.key, &t.room) == nil {
			targets = append(targets, t)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("home assistant areas: %v", err)
	}
	rows.Close()
	for _, t := range targets {
		canon, ok := layout.canonicalRoom(t.room)
		if !ok {
			continue
		}
		signals, err := a.freshClientSignals(ctx, t.key)
		if err != nil || len(signals) < calMinShared {
			continue
		}
		raw, _ := json.Marshal(signals)
		// The state is checked again in the same statement: an administrator may have excluded the
		// anchor, unmapped its area or turned the feature off since the targets were read.
		if _, err := a.db.Exec(ctx, `INSERT INTO wifi_room_samples(room_id,room_name,signals,anchor_key)
			SELECT $1,$2,$3,n.mac_key FROM ha_anchors n JOIN ha_areas ar USING (area_id) CROSS JOIN ha_api_settings st
			WHERE n.mac_key=$4 AND NOT n.excluded AND ar.room_id=$6 AND st.enabled
			ON CONFLICT (anchor_key) WHERE anchor_key IS NOT NULL DO UPDATE
			SET room_id=EXCLUDED.room_id, room_name=EXCLUDED.room_name, signals=EXCLUDED.signals, created_at=NOW()
			WHERE wifi_room_samples.created_at < NOW() - $5::int * INTERVAL '1 second' OR wifi_room_samples.room_id <> EXCLUDED.room_id`,
			canon.ID, canon.Name, raw, t.key, int(haAnchorRefresh.Seconds()), t.room); err != nil {
			log.Printf("home assistant anchor fingerprint could not be stored")
		}
	}
}

// ---- API (administrator only) ----

type haAPIAreaView struct {
	ID      string  `json:"area_id"`
	Name    string  `json:"name"`
	RoomID  *string `json:"room_id"`
	Devices int     `json:"devices"`
}

type haAPIAnchorView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	AreaID   string `json:"area_id"`
	Excluded bool   `json:"excluded"`
	Matched  bool   `json:"matched"` // a Wi-Fi client with this address has been seen
}

type haRoomView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type haAPIZigbeeHintView struct {
	EntityID    string     `json:"entity_id"`
	DeviceName  string     `json:"device_name"`
	AreaID      string     `json:"area_id"`
	RoomID      *string    `json:"room_id"`
	SensorKind  string     `json:"sensor_kind"`
	Occupied    bool       `json:"occupied"`
	LastChanged *time.Time `json:"last_changed,omitempty"`
}

type roomPresenceHint struct {
	RoomID        string     `json:"room_id"`
	Occupied      bool       `json:"occupied"`
	SensorCount   int        `json:"sensor_count"`
	ActiveSensors []string   `json:"active_sensors,omitempty"`
	LastChanged   *time.Time `json:"last_changed,omitempty"`
}

type haAPIView struct {
	Enabled     bool                  `json:"enabled"`
	URL         string                `json:"url"`
	CAPEM       string                `json:"ca_pem"`
	TokenSet    bool                  `json:"token_set"`
	Status      string                `json:"status"`
	Message     string                `json:"message"`
	LastSyncAt  *time.Time            `json:"last_sync_at"`
	Areas       []haAPIAreaView       `json:"areas"`
	Anchors     []haAPIAnchorView     `json:"anchors"`
	ZigbeeHints []haAPIZigbeeHintView `json:"zigbee_hints"`
	Rooms       []haRoomView          `json:"rooms"`
}

func (a *app) haAPIView(ctx context.Context) (haAPIView, error) {
	s, err := a.loadHAAPISettings(ctx)
	if err != nil {
		return haAPIView{}, err
	}
	v := haAPIView{Enabled: s.Enabled, URL: s.URL, CAPEM: s.CAPEM, TokenSet: len(s.Token) > 0, Status: s.LastStatus,
		Message: s.LastMessage, LastSyncAt: s.LastSyncAt, Areas: []haAPIAreaView{}, Anchors: []haAPIAnchorView{},
		ZigbeeHints: []haAPIZigbeeHintView{}, Rooms: []haRoomView{}}
	layout, err := a.loadFloorLayout(ctx)
	if err != nil {
		return v, err
	}
	canonOf := map[string]string{}
	for _, lr := range layout.logicalRooms() {
		v.Rooms = append(v.Rooms, haRoomView{ID: lr.Canonical.ID, Name: lr.Canonical.Name})
		for _, m := range lr.Members {
			canonOf[m.ID] = lr.Canonical.ID
		}
	}
	rows, err := a.db.Query(ctx, `SELECT ar.area_id, ar.name, ar.room_id, count(n.mac_key)::int
		FROM ha_areas ar LEFT JOIN ha_anchors n USING (area_id) GROUP BY ar.area_id ORDER BY lower(ar.name), ar.area_id`)
	if err != nil {
		return v, err
	}
	for rows.Next() {
		var ar haAPIAreaView
		if err := rows.Scan(&ar.ID, &ar.Name, &ar.RoomID, &ar.Devices); err != nil {
			rows.Close()
			return v, err
		}
		if ar.RoomID != nil {
			if cid, ok := canonOf[*ar.RoomID]; ok {
				ar.RoomID = &cid
			} else {
				ar.RoomID = nil // the room left the floor plan
			}
		}
		v.Areas = append(v.Areas, ar)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return v, err
	}
	rows.Close()
	arows, err := a.db.Query(ctx, `SELECT encode(n.mac_key,'hex'), n.name, n.area_id, n.excluded,
		EXISTS (SELECT 1 FROM wifi_clients c WHERE c.client_key=n.mac_key) FROM ha_anchors n ORDER BY lower(n.name), n.mac_key`)
	if err != nil {
		return v, err
	}
	for arows.Next() {
		var an haAPIAnchorView
		if err := arows.Scan(&an.ID, &an.Name, &an.AreaID, &an.Excluded, &an.Matched); err != nil {
			arows.Close()
			return v, err
		}
		v.Anchors = append(v.Anchors, an)
	}
	if err := arows.Err(); err != nil {
		arows.Close()
		return v, err
	}
	arows.Close()

	zrows, err := a.db.Query(ctx, `SELECT h.entity_id, h.device_name, h.area_id, ar.room_id, h.sensor_kind, h.occupied, h.last_changed
		FROM ha_zigbee_hints h JOIN ha_areas ar USING (area_id)
		ORDER BY lower(h.device_name), h.entity_id`)
	if err != nil {
		return v, err
	}
	defer zrows.Close()
	for zrows.Next() {
		var zh haAPIZigbeeHintView
		if err := zrows.Scan(&zh.EntityID, &zh.DeviceName, &zh.AreaID, &zh.RoomID, &zh.SensorKind, &zh.Occupied, &zh.LastChanged); err != nil {
			return v, err
		}
		if zh.RoomID != nil {
			if cid, ok := canonOf[*zh.RoomID]; ok {
				zh.RoomID = &cid
			} else {
				zh.RoomID = nil
			}
		}
		v.ZigbeeHints = append(v.ZigbeeHints, zh)
	}
	return v, zrows.Err()
}

// loadRoomPresenceHints summarizes read-only Zigbee occupancy/motion hints per floor-plan room
// when the Home Assistant API placement integration is enabled.
func (a *app) loadRoomPresenceHints(ctx context.Context, layout floorLayout) ([]roomPresenceHint, error) {
	s, err := a.loadHAAPISettings(ctx)
	if err != nil || !s.Enabled || len(layout.Rooms) == 0 {
		return nil, nil
	}
	canonOf := map[string]string{}
	for _, lr := range layout.logicalRooms() {
		for _, m := range lr.Members {
			canonOf[m.ID] = lr.Canonical.ID
		}
	}
	rows, err := a.db.Query(ctx, `SELECT ar.room_id, h.device_name, h.occupied, h.last_changed
		FROM ha_zigbee_hints h
		JOIN ha_areas ar USING (area_id)
		WHERE ar.room_id IS NOT NULL
		ORDER BY ar.room_id, lower(h.device_name), h.entity_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byRoom := map[string]*roomPresenceHint{}
	seenActive := map[string]map[string]bool{}
	var order []string
	for rows.Next() {
		var rawRoomID, devName string
		var occ bool
		var changed *time.Time
		if err := rows.Scan(&rawRoomID, &devName, &occ, &changed); err != nil {
			return nil, err
		}
		roomID, ok := canonOf[rawRoomID]
		if !ok {
			continue
		}
		rp := byRoom[roomID]
		if rp == nil {
			rp = &roomPresenceHint{RoomID: roomID}
			byRoom[roomID] = rp
			seenActive[roomID] = map[string]bool{}
			order = append(order, roomID)
		}
		rp.SensorCount++
		if occ {
			rp.Occupied = true
			if !seenActive[roomID][devName] {
				seenActive[roomID][devName] = true
				rp.ActiveSensors = append(rp.ActiveSensors, devName)
			}
		}
		if changed != nil && (rp.LastChanged == nil || changed.After(*rp.LastChanged)) {
			t := *changed
			rp.LastChanged = &t
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]roomPresenceHint, 0, len(order))
	for _, id := range order {
		out = append(out, *byRoom[id])
	}
	return out, nil
}

func (a *app) writeHAAPIView(w http.ResponseWriter, r *http.Request, code int) {
	v, err := a.haAPIView(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the Home Assistant placement settings")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, code, v)
}

func (a *app) getHAAPI(w http.ResponseWriter, r *http.Request) {
	if require(w, r, "get_h_a_a_p_i") {
		a.writeHAAPIView(w, r, http.StatusOK)
	}
}

type haAPIInput struct {
	Enabled    *bool   `json:"enabled"`
	URL        *string `json:"url"`
	CAPEM      *string `json:"ca_pem"`
	Token      *string `json:"token"`
	ClearToken bool    `json:"clear_token"`
}

func (a *app) putHAAPI(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_h_a_a_p_i") {
		return
	}
	var in haAPIInput
	if err := decodeJSONBody(w, r, haAPIBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	actor := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Home Assistant placement settings")
		return
	}
	defer tx.Rollback(r.Context())
	var s haAPISettings
	if err := tx.QueryRow(r.Context(), `SELECT enabled, url, ca_pem, token_ciphertext FROM ha_api_settings WHERE id=TRUE FOR UPDATE`).
		Scan(&s.Enabled, &s.URL, &s.CAPEM, &s.Token); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Home Assistant placement settings")
		return
	}
	if in.Enabled != nil {
		s.Enabled = *in.Enabled
	}
	if in.URL != nil {
		s.URL = strings.TrimRight(strings.TrimSpace(*in.URL), "/")
	}
	if in.CAPEM != nil {
		s.CAPEM = strings.TrimSpace(*in.CAPEM)
	}
	tokenAudit := "unchanged"
	switch {
	case in.ClearToken:
		s.Token, tokenAudit = nil, "cleared"
	case in.Token != nil && *in.Token != "":
		if !validHACredentialText(*in.Token, haAPITokenMaxLen) || strings.TrimSpace(*in.Token) != *in.Token {
			writeError(w, http.StatusBadRequest, "the token must be plain text without spaces (2048 characters at most)")
			return
		}
		ct, err := sealHAToken(*in.Token)
		if err != nil {
			writeHAKeyError(w, err)
			return
		}
		s.Token, tokenAudit = ct, "set"
	}
	switch {
	case s.URL != "" && !validHAURL(s.URL):
		writeError(w, http.StatusBadRequest, "the address must look like http://homeassistant.local:8123 (no path or login)")
		return
	case !validCAPEM(s.CAPEM):
		writeError(w, http.StatusBadRequest, "the CA certificate must be PEM text holding at least one certificate (at most 16 KB)")
		return
	case s.Enabled && (s.URL == "" || len(s.Token) == 0):
		writeError(w, http.StatusBadRequest, "set the address and token before turning this on")
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE ha_api_settings SET enabled=$1, url=$2, ca_pem=$3, token_ciphertext=$4, updated_at=NOW() WHERE id=TRUE`,
		s.Enabled, s.URL, s.CAPEM, s.Token); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Home Assistant placement settings")
		return
	}
	if !s.Enabled {
		if _, err := tx.Exec(r.Context(), `DELETE FROM wifi_room_samples WHERE anchor_key IS NOT NULL`); err != nil {
			writeError(w, http.StatusInternalServerError, "could not save the Home Assistant placement settings")
			return
		}
	}
	if err := insertAuditEvent(r.Context(), tx, actor.ID, "home_assistant_api.update", "home_assistant", "",
		map[string]any{"enabled": s.Enabled, "url": s.URL, "ca_set": s.CAPEM != "", "token": tokenAudit}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Home Assistant placement settings")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Home Assistant placement settings")
		return
	}
	a.haState.mark(time.Time{}) // the next tick syncs
	a.writeHAAPIView(w, r, http.StatusOK)
}

func validHAURL(raw string) bool {
	_, ok := haWSURL(raw)
	return ok
}

// syncHAAPI serves POST /api/home-assistant/api/sync: reads the registries now, using the saved
// settings (enabled or not), so the address and token can be checked before turning it on.
func (a *app) syncHAAPI(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "sync_h_a_a_p_i") {
		return
	}
	actor := r.Context().Value(userContextKey).(authUser)
	ctx := context.WithoutCancel(r.Context())
	err := a.syncHA(ctx)
	if err != nil {
		log.Printf("home assistant manual sync failed")
	}
	if aerr := a.auditHAAPI(ctx, actor.ID, "home_assistant_api.sync", "", map[string]any{"ok": err == nil}); aerr != nil {
		log.Printf("home assistant sync could not be audited")
	}
	a.writeHAAPIView(w, r, http.StatusOK)
}

func (a *app) auditHAAPI(ctx context.Context, userID, action, resource string, details any) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := insertAuditEvent(ctx, tx, userID, action, "home_assistant", resource, details); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// putHAAPIArea serves PUT /api/home-assistant/api/areas/{id} {room_id}: maps an area to a floor
// plan room, or clears the mapping with an empty room_id.
func (a *app) putHAAPIArea(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_h_a_a_p_i_area") {
		return
	}
	var in struct {
		RoomID string `json:"room_id"`
	}
	if err := decodeJSONBody(w, r, haAPIBodyLimit, &in); err != nil || (in.RoomID != "" && !roomIDPattern.MatchString(in.RoomID)) {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	area := r.PathValue("id")
	roomID := ""
	if in.RoomID != "" {
		layout, err := a.loadFloorLayout(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not save the mapping")
			return
		}
		canon, ok := layout.canonicalRoom(in.RoomID)
		if !ok {
			writeError(w, http.StatusNotFound, "room not found")
			return
		}
		roomID = canon.ID
	}
	actor := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the mapping")
		return
	}
	defer tx.Rollback(r.Context())
	var room any
	if roomID != "" {
		room = roomID
	}
	tag, err := tx.Exec(r.Context(), `UPDATE ha_areas SET room_id=$2 WHERE area_id=$1`, area, room)
	if err == nil && tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "area not found")
		return
	}
	if err == nil {
		// Fingerprints made for the old room go; the next round writes new ones.
		_, err = tx.Exec(r.Context(), `DELETE FROM wifi_room_samples WHERE anchor_key IN (SELECT mac_key FROM ha_anchors WHERE area_id=$1)`, area)
	}
	if err == nil {
		err = setUserFact(r.Context(), tx, ufHomeAssist, "area:"+area, actor.ID, false)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, actor.ID, "home_assistant_api.map_area", "home_assistant", area, map[string]any{"room_id": roomID})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the mapping")
		return
	}
	a.writeHAAPIView(w, r, http.StatusOK)
}

// putHAAPIAnchor serves PUT /api/home-assistant/api/anchors/{id} {excluded}: keeps a device out
// of calibration, for example a phone that someone carries around.
func (a *app) putHAAPIAnchor(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_h_a_a_p_i_anchor") {
		return
	}
	var in struct {
		Excluded *bool `json:"excluded"`
	}
	key, kerr := hex.DecodeString(r.PathValue("id"))
	if err := decodeJSONBody(w, r, haAPIBodyLimit, &in); err != nil || in.Excluded == nil || kerr != nil || len(key) != 32 {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	actor := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the change")
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), `UPDATE ha_anchors SET excluded=$2 WHERE mac_key=$1`, key, *in.Excluded)
	if err == nil && tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err == nil && *in.Excluded {
		_, err = tx.Exec(r.Context(), `DELETE FROM wifi_room_samples WHERE anchor_key=$1`, key)
	}
	if err == nil {
		err = setUserFact(r.Context(), tx, ufHomeAssist, "anchor:"+hex.EncodeToString(key), actor.ID, false)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, actor.ID, "home_assistant_api.anchor", "home_assistant", "", map[string]any{"excluded": *in.Excluded})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the change")
		return
	}
	a.writeHAAPIView(w, r, http.StatusOK)
}

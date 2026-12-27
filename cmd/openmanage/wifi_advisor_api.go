package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"
)

// GET /api/wifi/advisor. Open to every signed-in role: it returns masked client hints and AP
// names only, never a MAC, a passphrase or a snapshot. It reads the database and decrypts
// stored snapshots in memory for channel numbers; it contacts no device.

// Row caps bound memory and time per request. They are variables so a test can lower them. The
// newest rows are kept; a truncated read is reported in the report notes.
var (
	advisorMaxHourRows = 200000
	advisorMaxRoams    = 50000
)

func (a *app) wifiAdvisor(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	in, err := a.loadAdvisorInput(r.Context(), now)
	if err != nil {
		log.Printf("roaming advisor could not load its data")
		writeError(w, http.StatusInternalServerError, "could not build roaming suggestions")
		return
	}
	changed, err := a.dropHistoryBeforeChanges(r.Context(), &in)
	if err != nil {
		log.Printf("roaming advisor could not read the applied changes")
		writeError(w, http.StatusInternalServerError, "could not build roaming suggestions")
		return
	}
	rep := analyzeAdvisor(in, now)
	if len(changed) > 0 {
		rep.Notes = append(rep.Notes, "Wi-Fi settings on "+strings.Join(changed, ", ")+" changed recently. Only history since the change is used for them.")
	}
	roles, err := a.loadDeviceRoles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read device roles")
		return
	}
	// Fills each finding's Fix, so a card offers exactly what its review will change.
	buildAdvisorRadioPlan(rep, in.Devices, roles, now, in.RoamingExcluded)
	if err := a.attachAdvisorClients(r.Context(), &rep); err != nil {
		log.Printf("roaming advisor could not load client names")
		writeError(w, http.StatusInternalServerError, "could not build roaming suggestions")
		return
	}
	if user, ok := r.Context().Value(userContextKey).(authUser); ok && canDo(user.Role, "see_client_macs") {
		macs := a.clientMACsByID(r.Context())
		for i := range rep.Suggestions {
			cl := rep.Suggestions[i].Evidence.Clients
			for j := range cl {
				cl[j].MAC = macs[cl[j].ID]
			}
		}
	}
	writeJSON(w, http.StatusOK, rep)
}

// dropHistoryBeforeChanges removes signal and roaming history from before the newest applied
// radio or roaming change on each access point, so a fixed finding does not stay for a week.
// It returns the names of the access points concerned.
func (a *app) dropHistoryBeforeChanges(ctx context.Context, in *advisorInput) ([]string, error) {
	rows, err := a.db.Query(ctx, `SELECT device_id::text, MAX(COALESCE(applied_at, finished_at, created_at)) FROM config_changes
		WHERE status='applied' AND COALESCE(applied_at, finished_at, created_at) >= $1
		AND (setting || ' ' || COALESCE(batch_changes::text,'')) ~ 'wireless\.[A-Za-z0-9_@\[\]-]+\.(txpower|channel|ieee80211r|ieee80211k|bss_transition)'
		GROUP BY device_id`, time.Now().Add(-advisorWindow))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	since := map[string]time.Time{}
	names := []string{}
	for rows.Next() {
		var id string
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		since[id] = at
		names = append(names, in.DeviceNames[id])
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(since) == 0 {
		return nil, nil
	}
	hours := in.Hours[:0]
	for _, h := range in.Hours {
		if h.Hour.After(since[h.DeviceID]) {
			hours = append(hours, h)
		}
	}
	roams := in.Roams[:0]
	for _, r := range in.Roams {
		if r.At.After(since[r.From]) && r.At.After(since[r.To]) {
			roams = append(roams, r)
		}
	}
	in.Hours, in.Roams = hours, roams
	sort.Strings(names)
	return names, nil
}

func (a *app) loadAdvisorInput(ctx context.Context, now time.Time) (advisorInput, error) {
	return a.loadAdvisorInputSince(ctx, now.Add(-advisorWindow))
}

// loadAdvisorInputSince reads signal summaries and roams from since on. The learned-roaming
// report (R8) reads further back than the advisor so it can compare before and after.
func (a *app) loadAdvisorInputSince(ctx context.Context, since time.Time) (advisorInput, error) {
	in := advisorInput{DeviceNames: map[string]string{}, Rooms: map[string]string{}, ClientTypes: map[string]string{}}

	rows, err := a.db.Query(ctx, `SELECT id::text, name FROM devices`)
	if err != nil {
		return in, err
	}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return in, err
		}
		in.DeviceNames[id] = name
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return in, err
	}

	// Device types are guessed from the device's name each time, never stored.
	crows, err := a.db.Query(ctx, `SELECT encode(client_key,'hex'), COALESCE(NULLIF(label,''),dhcp_name) FROM wifi_clients`)
	if err != nil {
		return in, err
	}
	for crows.Next() {
		var id, name string
		if err := crows.Scan(&id, &name); err != nil {
			crows.Close()
			return in, err
		}
		in.ClientTypes[id] = classifyClientType(name)
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return in, err
	}

	skip, err := a.loadRoamSkip(ctx, since)
	if err != nil {
		return in, err
	}

	hoursCut, roamsCut := false, false
	hrows, err := a.db.Query(ctx, `SELECT encode(client_key,'hex'), device_id::text, hour, samples, connected_samples, min_dbm, max_dbm, histogram
		FROM wifi_signal_hourly WHERE hour >= $1 ORDER BY hour DESC LIMIT $2`, since, advisorMaxHourRows+1)
	if err != nil {
		return in, err
	}
	for hrows.Next() {
		if len(in.Hours) >= advisorMaxHourRows {
			hoursCut = true
			break
		}
		var h advisorHour
		var st signalStats
		var hist []int32
		if err := hrows.Scan(&h.ClientID, &h.DeviceID, &h.Hour, &st.Samples, &st.Connected, &st.Min, &st.Max, &hist); err != nil {
			hrows.Close()
			return in, err
		}
		for i := 0; i < len(hist) && i < signalBins; i++ {
			st.Hist[i] = int(hist[i])
		}
		h.Stats = st.summary() // the histogram is dropped here
		h.NoRoam = skip.hour(h.ClientID, h.Hour)
		in.Hours = append(in.Hours, h)
	}
	hrows.Close()
	if err := hrows.Err(); err != nil {
		return in, err
	}

	rrows, err := a.db.Query(ctx, `SELECT encode(client_key,'hex'), from_device_id::text, to_device_id::text, at
		FROM wifi_client_events WHERE kind='roam' AND at >= $1 AND from_device_id IS NOT NULL AND to_device_id IS NOT NULL
		ORDER BY at DESC LIMIT $2`, since, advisorMaxRoams+1)
	if err != nil {
		return in, err
	}
	for rrows.Next() {
		if len(in.Roams) >= advisorMaxRoams {
			roamsCut = true
			break
		}
		var e advisorRoam
		if err := rrows.Scan(&e.ClientID, &e.From, &e.To, &e.At); err != nil {
			rrows.Close()
			return in, err
		}
		e.NoRoam = skip.event(e.ClientID, e.At)
		in.Roams = append(in.Roams, e)
	}
	rrows.Close()
	if err := rrows.Err(); err != nil {
		return in, err
	}

	if hoursCut {
		in.Notes = append(in.Notes, "There is more signal history than can be analysed at once, so only the newest part was used.")
	}
	if roamsCut {
		in.Notes = append(in.Notes, "There is more roaming history than can be analysed at once, so only the newest roams were used.")
	}

	// Floor plan rooms: an AP is in the room that contains its placement. Optional.
	var raw []byte
	if a.db.QueryRow(ctx, `SELECT layout FROM floor_plan WHERE id=TRUE`).Scan(&raw) == nil {
		var layout floorLayout
		if json.Unmarshal(raw, &layout) == nil {
			for _, p := range layout.Placements {
				for _, room := range layout.Rooms {
					if p.X >= room.X && p.X <= room.X+room.W && p.Y >= room.Y && p.Y <= room.Y+room.H {
						in.Rooms[p.DeviceID] = room.Name
						break
					}
				}
			}
		}
	}

	// Channels come from the stored snapshots. Without the encryption key, or with an
	// undecryptable snapshot, that one rule is skipped rather than failing the advisor.
	if key, err := encryptionKey(); err == nil {
		if devices, status, _ := a.loadRoamingDevices(ctx, key); status == 0 {
			in.Devices = devices
			in.Radios = advisorRadios(devices, key)
		}
	}
	for _, ev := range a.loadACRadar(ctx) {
		in.Radar = append(in.Radar, advisorRadarEvent{
			DeviceID: ev.DeviceID, Channel: ev.Channel, Count: ev.Count, LastSeen: ev.LastSeen,
		})
	}
	excl, err := a.loadRoamingExcluded(ctx)
	if err != nil {
		return in, err
	}
	in.RoamingExcluded = excl
	if in.NeighSync, err = a.loadNeighSync(ctx); err != nil {
		return in, err
	}
	return in, nil
}

// loadNeighSync reads the stored neighbour report sync fact per access point.
func (a *app) loadNeighSync(ctx context.Context) (map[string]bool, error) {
	rows, err := a.db.Query(ctx, `SELECT device_id::text, fields->>'running' FROM device_records
		WHERE category='wifi' AND entity=$1 AND fields ? 'running'`, entityNeighSync)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id, running string
		if err := rows.Scan(&id, &running); err != nil {
			return nil, err
		}
		out[id] = running == "true"
	}
	return out, rows.Err()
}

// attachAdvisorClients fills each suggestion's client list with the keyed ID and masked MAC
// hint of up to advisorMaxClientRefs affected clients.
func (a *app) attachAdvisorClients(ctx context.Context, rep *advisorReport) error {
	want := map[string]bool{}
	for i := range rep.Suggestions {
		ids := rep.Suggestions[i].ClientIDs
		if len(ids) > advisorMaxClientRefs {
			ids = ids[:advisorMaxClientRefs]
		}
		for _, id := range ids {
			want[id] = true
		}
	}
	refs := map[string]advisorClientRef{}
	if len(want) > 0 {
		list := advisorKeys(want)
		rows, err := a.db.Query(ctx, `SELECT encode(client_key,'hex'), COALESCE(NULLIF(label,''),dhcp_name), mac_hint, mac_ciphertext
			FROM wifi_clients WHERE encode(client_key,'hex') = ANY($1::text[])`, list)
		if err != nil {
			return err
		}
		defer rows.Close()
		key, _ := encryptionKey()
		for rows.Next() {
			var c advisorClientRef
			var macCiphertext []byte
			if err := rows.Scan(&c.ID, &c.Label, &c.MACHint, &macCiphertext); err != nil {
				return err
			}
			c.Vendor = vendorForClientRow(key, c.ID, c.Label, c.MACHint, macCiphertext)
			refs[c.ID] = c
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	for i := range rep.Suggestions {
		s := &rep.Suggestions[i]
		ids := s.ClientIDs
		if len(ids) > advisorMaxClientRefs {
			ids = ids[:advisorMaxClientRefs]
		}
		for _, id := range ids {
			if c, ok := refs[id]; ok {
				s.Evidence.Clients = append(s.Evidence.Clients, c)
			}
		}
	}
	return nil
}

package main

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"sort"
	"strings"
	"time"
)

// Multi-AP signal collection and placement (plan.md Section 12, R2 and R3,
// docs/wifi.md). hostapd only lists clients associated to one AP, so the other
// APs' view of a client comes from usteer, which shares what every AP hears (probe requests
// and associations) between APs. Read-only: nothing here changes a device.

const (
	usteerMaxClients     = 512
	usteerOutputCap      = 512 * 1024 // must match `head -c` in wifiClientsOperation
	usteerMaxNodes       = 16
	signalFloorDBM       = -120
	emaAlpha             = 0.3
	signalResetAfter     = 10 * time.Minute
	placeSwitchMarginDB  = 6.0 // another AP must lead the current one by at least this much...
	placeHoldPolls       = 2   // ...on this many consecutive polls before the estimate moves
	placeHighMarginDB    = 10.0
	placeMediumMarginDB  = 5.0
	placeMinFreshness    = 5 * time.Minute
	placeFreshnessPolls  = 3
	confidenceAssociated = "associated-only"
)

// placementPageSize is how many clients one estimation query reads; a variable so a test can use a tiny page.
var placementPageSize = 500

// usteerObs is one client as the polled AP's own usteer nodes hear it.
type usteerObs struct {
	MAC       string
	Signal    int
	Connected bool
}

// usteerSection returns the "##usteer" side table: everything after its header up to the next
// "##" header (or the end of the preamble).
func usteerSection(preamble string) string {
	var b strings.Builder
	in := false
	for _, line := range strings.Split(preamble, "\n") {
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "##") {
			in = t == "##usteer"
			continue
		}
		if in {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// parseUsteerClients reads `ubus call usteer get_clients`:
//
//	{ "<client mac>": { "<node name>": { "connected": true, "signal": -61 }, ... }, ... }
//
// Node names are the key of usteer's node tree. A node of this AP is named after its hostapd
// ubus object ("hostapd.phy0-ap0"); a node learned from another AP is "<that AP's address>#<its
// node name>". Only this AP's own nodes are used: they are this AP's measurements, so they need
// no guess about which enrolled device owns a remote node name, and every other AP reports its
// own. The device is untrusted, so counts are bounded, signals are clamped and anything odd is
// dropped. present says whether usteer answered at all (an empty object counts). truncated
// says the table reached the device-side cap (usteerOutputCap) and was cut mid-JSON: usteer is
// there, but this poll's table is unusable and is skipped rather than half-read.
func parseUsteerClients(preamble string) (obs []usteerObs, present, truncated bool) {
	blob := strings.TrimSpace(usteerSection(preamble))
	if blob == "" {
		return nil, false, false
	}
	var clients map[string]json.RawMessage
	if json.Unmarshal([]byte(blob), &clients) != nil || clients == nil {
		if len(blob) >= usteerOutputCap-16 {
			return nil, true, true
		}
		return nil, false, false
	}
	macs := make([]string, 0, len(clients))
	for m := range clients {
		macs = append(macs, m)
	}
	sort.Strings(macs)
	seen := map[string]bool{}
	for _, rawMAC := range macs {
		if len(obs) >= usteerMaxClients {
			break
		}
		mac, ok := normalizeMAC(rawMAC)
		if !ok || seen[mac] {
			continue
		}
		var nodes map[string]json.RawMessage
		if json.Unmarshal(clients[rawMAC], &nodes) != nil {
			continue
		}
		// Only this AP's own nodes count, and the cap applies to them: a client heard by many
		// remote nodes must not push this AP's own readings out.
		names := make([]string, 0, len(nodes))
		for n := range nodes {
			if hostapdObjectPattern.MatchString(n) {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		if len(names) > usteerMaxNodes {
			names = names[:usteerMaxNodes]
		}
		best, have, connected := signalFloorDBM, false, false
		for _, n := range names {
			var node struct {
				Connected json.RawMessage `json:"connected"`
				Signal    *float64        `json:"signal"`
			}
			if json.Unmarshal(nodes[n], &node) != nil {
				continue
			}
			if c := strings.TrimSpace(string(node.Connected)); c == "true" || c == "1" {
				connected = true
			}
			sig, ok := usteerSignal(node.Signal)
			if !ok {
				continue
			}
			if !have || sig > best {
				best, have = sig, true
			}
		}
		if have {
			seen[mac] = true
			obs = append(obs, usteerObs{MAC: mac, Signal: best, Connected: connected})
		}
	}
	return obs, true, false
}

// usteerSignal turns usteer's number into dBm. A u32 holding a negative value can arrive
// wrapped (4294967236 for -60), and usteer uses 255 for "no signal"; positive values are not
// readings and are dropped, very weak ones are clamped.
func usteerSignal(v *float64) (int, bool) {
	if v == nil || math.IsNaN(*v) || *v < -(1<<40) || *v > 1<<40 {
		return 0, false
	}
	n := int64(*v)
	if n >= 1<<31 {
		n -= 1 << 32
	}
	if n > 0 {
		return 0, false
	}
	if n < signalFloorDBM {
		n = signalFloorDBM
	}
	return int(n), true
}

// signalObs is one stored reading: a client as heard by the polled AP.
type signalObs struct {
	MAC       string
	SSID      string // only for a client associated here
	Signal    int
	Connected bool
	Source    string
	// QS2: carried from the associated client's `iw station dump` block; nil for usteer-only
	// observations and for devices without `iw`.
	LinkRateMbps *int
	TxPackets    *int64
	TxRetries    *int64
	TxFailed     *int64
}

// mergeSignalObs combines the hostapd association list with usteer's view of the same AP. For
// a client associated here hostapd is authoritative, so usteer's number for it is ignored.
func mergeSignalObs(assoc []polledClient, heard []usteerObs) []signalObs {
	var out []signalObs
	have := map[string]bool{}
	for _, c := range assoc {
		if c.Signal == nil {
			continue
		}
		sig := *c.Signal
		if sig < signalFloorDBM {
			sig = signalFloorDBM
		}
		have[c.MAC] = true
		out = append(out, signalObs{MAC: c.MAC, Signal: sig, Connected: true, Source: "hostapd",
			SSID: c.SSID, LinkRateMbps: c.LinkRateMbps, TxPackets: c.TxPackets, TxRetries: c.TxRetries, TxFailed: c.TxFailed})
	}
	for _, h := range heard {
		if !have[h.MAC] {
			out = append(out, signalObs{MAC: h.MAC, Signal: h.Signal, Connected: h.Connected, Source: "usteer"})
		}
	}
	return out
}

// smoothSignal is an exponential moving average per (client, AP). A first reading, or one
// after a gap longer than signalResetAfter, starts the average over.
func smoothSignal(prev *float64, prevAt, now time.Time, sample int) float64 {
	if prev == nil || now.Sub(prevAt) > signalResetAfter {
		return float64(sample)
	}
	return emaAlpha*float64(sample) + (1-emaAlpha)**prev
}

// apReading is the smoothed signal one AP has for one client.
type apReading struct {
	DeviceID   string
	Smoothed   float64
	Connected  bool
	Source     string
	ObservedAt time.Time
}

// placement is the stored estimate for one client.
type placement struct {
	Device         string // AP whose room the client is placed in
	Confidence     string // high, medium, low or associated-only
	Since          time.Time
	Candidate      string // AP that has been clearly stronger, awaiting the hold
	CandidateCount int
	// CountedAt is the newest reading time that has been counted toward CandidateCount. A round
	// only advances the count when the challenger's or the current AP's reading is newer, so one
	// measurement seen by two rounds is not two polls.
	CountedAt time.Time
}

func (p placement) same(o placement) bool {
	return p.Device == o.Device && p.Confidence == o.Confidence && p.Since.Equal(o.Since) &&
		p.Candidate == o.Candidate && p.CandidateCount == o.CandidateCount && p.CountedAt.Equal(o.CountedAt)
}

func placementWindow(pollInterval time.Duration) time.Duration {
	w := placeFreshnessPolls * pollInterval
	if w < placeMinFreshness {
		w = placeMinFreshness
	}
	return w
}

// estimatePlacement picks the AP a client is placed by. Pure; called once per poll round.
//
//   - Readings older than window are ignored.
//   - Without a fresh usteer reading there is no second opinion: the client is placed at the AP
//     it is associated with ("associated-only"), as before multi-AP collection existed. The
//     same applies to a client that is not connected.
//   - Otherwise the best AP is the one with the highest smoothed signal. The current estimate
//     is kept unless another AP leads it by placeSwitchMarginDB on placeHoldPolls consecutive
//     polls (a different or weaker lead restarts the count), so noise cannot flip rooms. An
//     estimate whose AP no longer has a fresh reading moves at once.
//   - Confidence is the current estimate's lead over the strongest other AP: high at 10 dB or
//     more, medium from 5 dB, low below that or when only one AP has a reading.
func estimatePlacement(prev placement, assoc string, connected bool, readings []apReading, now time.Time, window time.Duration) placement {
	var fresh []apReading
	usteerSeen := false
	for _, r := range readings {
		if now.Sub(r.ObservedAt) <= window {
			fresh = append(fresh, r)
			usteerSeen = usteerSeen || r.Source == "usteer"
		}
	}
	if !connected || !usteerSeen {
		since := prev.Since
		if prev.Device != assoc || since.IsZero() {
			since = now
		}
		return placement{Device: assoc, Confidence: confidenceAssociated, Since: since}
	}
	sort.Slice(fresh, func(i, j int) bool { return fresh[i].DeviceID < fresh[j].DeviceID })
	byDev := map[string]apReading{}
	best := fresh[0]
	for _, r := range fresh {
		byDev[r.DeviceID] = r
		if r.Smoothed > best.Smoothed || (r.Smoothed == best.Smoothed && r.DeviceID == prev.Device) {
			best = r
		}
	}
	out := placement{Device: prev.Device, Since: prev.Since}
	cur, haveCur := byDev[prev.Device]
	switch {
	case !haveCur:
		out.Device, out.Since = best.DeviceID, now
	case best.DeviceID != cur.DeviceID && best.Smoothed-cur.Smoothed >= placeSwitchMarginDB:
		newest := cur.ObservedAt
		if best.ObservedAt.After(newest) {
			newest = best.ObservedAt
		}
		out.Candidate, out.CandidateCount, out.CountedAt = best.DeviceID, 1, newest
		if prev.Candidate == best.DeviceID {
			out.CandidateCount = prev.CandidateCount
			if newest.After(prev.CountedAt) {
				out.CandidateCount++
			} else {
				out.CountedAt = prev.CountedAt // no new measurement since the last round
			}
		}
		if out.CandidateCount >= placeHoldPolls {
			out.Device, out.Since = best.DeviceID, now
			out.Candidate, out.CandidateCount, out.CountedAt = "", 0, time.Time{}
		}
	}
	if out.Since.IsZero() {
		out.Since = now
	}
	est := byDev[out.Device]
	lead, others := math.Inf(1), 0
	for _, r := range fresh {
		if r.DeviceID != out.Device {
			others++
			lead = math.Min(lead, est.Smoothed-r.Smoothed) // smallest gap = lead over the strongest other
		}
	}
	switch {
	case others == 0:
		out.Confidence = "low"
	case lead >= placeHighMarginDB:
		out.Confidence = "high"
	case lead >= placeMediumMarginDB:
		out.Confidence = "medium"
	default:
		out.Confidence = "low"
	}
	return out
}

// applySignalPoll stores what one AP heard in its latest poll, smoothing each reading against
// the AP's previous one. Clients that are not already tracked get no row (a device that only
// probes near an AP is not recorded). Readings for clients this AP no longer reports are kept
// for the freshness window, but no longer marked connected.
func (a *app) applySignalPoll(ctx context.Context, deviceID string, obs []signalObs, now time.Time) error {
	key, err := encryptionKey()
	if err != nil {
		return err
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	type prevRow struct {
		smoothed float64
		at       time.Time
	}
	prev := map[string]prevRow{}
	rows, err := tx.Query(ctx, `SELECT client_key, smoothed_dbm, observed_at FROM wifi_client_signals WHERE device_id=$1`, deviceID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k []byte
		var p prevRow
		var sm float32
		if err := rows.Scan(&k, &sm, &p.at); err != nil {
			rows.Close()
			return err
		}
		p.smoothed = float64(sm)
		prev[string(k)] = p
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	listed := make([][]byte, 0, len(obs))
	for _, o := range obs {
		k := clientKey(key, o.MAC)
		listed = append(listed, k)
		var pv *float64
		var at time.Time
		if p, ok := prev[string(k)]; ok {
			pv, at = &p.smoothed, p.at
		}
		sm := smoothSignal(pv, at, now, o.Signal)
		if _, err := tx.Exec(ctx, `INSERT INTO wifi_client_signals(client_key,device_id,signal_dbm,smoothed_dbm,connected,source,observed_at)
			SELECT $1,$2,$3,$4,$5,$6,$7 WHERE EXISTS (SELECT 1 FROM wifi_clients WHERE client_key=$1)
			ON CONFLICT (client_key, device_id) DO UPDATE SET signal_dbm=$3, smoothed_dbm=$4, connected=$5, source=$6, observed_at=$7`,
			k, deviceID, o.Signal, float32(sm), o.Connected, o.Source, now); err != nil {
			return err
		}
		if err := recordSignalHour(ctx, tx, k, deviceID, o.SSID, o.Signal, o.Connected, now,
			o.LinkRateMbps, o.TxPackets, o.TxRetries, o.TxFailed); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE wifi_client_signals SET connected=FALSE
		WHERE device_id=$1 AND connected AND NOT (client_key = ANY($2::bytea[]))`, deviceID, listed); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// updatePlacements re-estimates every client seen in the last 24 hours from the stored
// signals. It runs once per poll round, after the APs were polled, so "consecutive polls" in
// the hysteresis means consecutive rounds.
func (a *app) updatePlacements(ctx context.Context, pollInterval time.Duration, now time.Time) {
	if err := a.estimateAll(ctx, placementWindow(pollInterval), now); err != nil {
		log.Printf("client tracking could not update placements")
	}
}

func (a *app) estimateAll(ctx context.Context, window time.Duration, now time.Time) error {
	readings := map[string][]apReading{}
	rows, err := a.db.Query(ctx, `SELECT client_key, device_id::text, smoothed_dbm, connected, source, observed_at
		FROM wifi_client_signals WHERE observed_at > $1`, now.Add(-window))
	if err != nil {
		return err
	}
	for rows.Next() {
		var k []byte
		var r apReading
		var sm float32
		if err := rows.Scan(&k, &r.DeviceID, &sm, &r.Connected, &r.Source, &r.ObservedAt); err != nil {
			rows.Close()
			return err
		}
		r.Smoothed = float64(sm)
		readings[string(k)] = append(readings[string(k)], r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	samples, err := a.loadRoomSamples(ctx)
	if err != nil {
		return err
	}
	type stateRow struct {
		key       []byte
		assoc     string
		connected bool
		prev      placement
		prevRoom  string
	}
	// Every recent client is re-estimated, in key order and bounded pages.
	after := []byte{}
	for {
		var states []stateRow
		srows, err := a.db.Query(ctx, `SELECT client_key, device_id::text, connected, est_device_id::text, COALESCE(est_confidence,''), est_since,
				est_candidate_device_id::text, est_candidate_count, est_counted_at, COALESCE(est_room_id,'')
			FROM wifi_client_state WHERE last_seen > $1 AND client_key > $2 ORDER BY client_key LIMIT $3`,
			now.Add(-clientVisibleFor), after, placementPageSize)
		if err != nil {
			return err
		}
		for srows.Next() {
			var s stateRow
			var est, cand *string
			var since, counted *time.Time
			if err := srows.Scan(&s.key, &s.assoc, &s.connected, &est, &s.prev.Confidence, &since, &cand, &s.prev.CandidateCount, &counted, &s.prevRoom); err != nil {
				srows.Close()
				return err
			}
			if est != nil {
				s.prev.Device = *est
			}
			if cand != nil {
				s.prev.Candidate = *cand
			}
			if since != nil {
				s.prev.Since = *since
			}
			if counted != nil {
				s.prev.CountedAt = *counted
			}
			states = append(states, s)
		}
		srows.Close()
		if err := srows.Err(); err != nil {
			return err
		}
		for _, s := range states {
			next := estimatePlacement(s.prev, s.assoc, s.connected, readings[string(s.key)], now, window)
			room := ""
			if s.connected {
				room, _ = matchCalibratedRoom(samples, readings[string(s.key)], now, window)
			}
			if next.same(s.prev) && room == s.prevRoom {
				continue
			}
			var cand *string
			var counted *time.Time
			if next.Candidate != "" {
				cand = &next.Candidate
			}
			if !next.CountedAt.IsZero() {
				counted = &next.CountedAt
			}
			if _, err := a.db.Exec(ctx, `UPDATE wifi_client_state SET est_device_id=$2, est_confidence=$3, est_since=$4,
					est_candidate_device_id=$5, est_candidate_count=$6, est_counted_at=$7, est_room_id=NULLIF($8,'') WHERE client_key=$1`,
				s.key, next.Device, next.Confidence, next.Since, cand, next.CandidateCount, counted, room); err != nil {
				return err
			}
		}
		if len(states) < placementPageSize {
			return nil
		}
		after = states[len(states)-1].key
	}
}

// wifiSignalView is one AP's smoothed signal for a client. It names the AP and carries no MAC.
type wifiSignalView struct {
	DeviceName  string  `json:"device_name"`
	SmoothedDBM float64 `json:"smoothed_dbm"`
	Connected   bool    `json:"connected"`
}

// loadClientSignals returns the fresh per-AP signals for each client (hex client ID),
// strongest first.
func (a *app) loadClientSignals(ctx context.Context) (map[string][]wifiSignalView, error) {
	rows, err := a.db.Query(ctx, `SELECT encode(s.client_key,'hex'), d.name, s.smoothed_dbm, s.connected
		FROM wifi_client_signals s
		JOIN devices d ON d.id=s.device_id
		CROSS JOIN monitoring_settings m
		WHERE s.observed_at > NOW() - GREATEST(3 * m.client_poll_interval_seconds, $1::int) * INTERVAL '1 second'
		ORDER BY s.smoothed_dbm DESC, d.name`, int(placeMinFreshness.Seconds()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]wifiSignalView{}
	for rows.Next() {
		var id string
		var v wifiSignalView
		var sm float32
		if err := rows.Scan(&id, &v.DeviceName, &sm, &v.Connected); err != nil {
			return nil, err
		}
		v.SmoothedDBM = math.Round(float64(sm)*10) / 10
		out[id] = append(out[id], v)
	}
	return out, rows.Err()
}

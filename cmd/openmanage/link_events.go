package main

import (
	"context"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Link-change log: when a stored port read differs from the one before it, one row says what
// changed. Only wired ports are tracked (a Wi-Fi interface comes and goes with its radio). The
// first read of a device is a baseline and writes nothing. Best effort: never fails a read.

const (
	linkEventKeepDays     = 30
	linkEventKeepPerDev   = 200
	linkEventListMax      = 50
	linkEventFilterMax    = 8
	wifiBackhaulEventPort = "wifi_backhaul"
	wifiBackhaulDeltaPct  = 25
)

// wifiBackhaulRateChanged returns true only when both rates are positive and |delta| >= 25%.
// Unchanged or unknown reads return false so no row is written.
func wifiBackhaulRateChanged(prevMbps, nextMbps int) bool {
	if prevMbps <= 0 || nextMbps <= 0 || prevMbps == nextMbps {
		return false
	}
	diff := nextMbps - prevMbps
	if diff < 0 {
		diff = -diff
	}
	return diff*100 >= prevMbps*wifiBackhaulDeltaPct
}

// diffWifiBackhaulRates compares previous and next Wi-Fi backhaul rates per device and returns
// linkEvent rows only for devices whose rate changed by at least 25%.
func diffWifiBackhaulRates(prev, next map[string]int) []linkEvent {
	var out []linkEvent
	for devID, n := range next {
		p, ok := prev[devID]
		if !ok || !wifiBackhaulRateChanged(p, n) {
			continue
		}
		out = append(out, linkEvent{
			DeviceID:  devID,
			Port:      wifiBackhaulEventPort,
			Up:        true,
			SpeedMbps: n,
			PrevUp:    true,
			PrevSpeed: p,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DeviceID < out[j].DeviceID })
	return out
}

// recordWifiBackhaulRateEvents persists wifi_backhaul rate changes (|delta| >= 25%) into
// port_link_events, applying the existing 200 rows/device and 30-day retention cap.
func (a *app) recordWifiBackhaulRateEvents(ctx context.Context, prev, next map[string]int) int {
	events := diffWifiBackhaulRates(prev, next)
	written := 0
	for _, e := range events {
		if _, err := a.db.Exec(ctx, `INSERT INTO port_link_events (device_id, port, up, speed_mbps, prev_up, prev_speed_mbps)
			VALUES ($1::uuid, $2, $3, $4, $5, $6)`, e.DeviceID, e.Port, e.Up, e.SpeedMbps, e.PrevUp, e.PrevSpeed); err != nil {
			log.Printf("wifi backhaul speed change could not be stored for device %s", e.DeviceID)
			continue
		}
		written++
		_, _ = a.db.Exec(ctx, `DELETE FROM port_link_events WHERE device_id = $1::uuid AND (at < now() - make_interval(days => $2)
			OR id NOT IN (SELECT id FROM port_link_events WHERE device_id = $1::uuid ORDER BY at DESC, id DESC LIMIT $3))`,
			e.DeviceID, linkEventKeepDays, linkEventKeepPerDev)
	}
	return written
}

// nullableIDs returns nil for an empty list so the query's $2::text[] IS NULL branch matches
// every device, and the list otherwise.
func nullableIDs(ids []string) any {
	if len(ids) == 0 {
		return nil
	}
	return ids
}

type linkEvent struct {
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	Port       string    `json:"port"`
	Up         bool      `json:"up"`
	SpeedMbps  int       `json:"speed_mbps,omitempty"`
	PrevUp     bool      `json:"prev_up"`
	PrevSpeed  int       `json:"prev_speed_mbps,omitempty"`
	At         time.Time `json:"at"`
}

// diffLinkStates compares two reads of one device. A port missing from either read is not a change.
func diffLinkStates(prev, next vlanObservation) []linkEvent {
	var out []linkEvent
	for name, n := range next.Links {
		if next.Kinds[name] != "ethernet" {
			continue
		}
		p, ok := prev.Links[name]
		if !ok {
			continue
		}
		if p.Up != n.Up || (p.Up && n.Up && p.SpeedMbps != n.SpeedMbps) {
			out = append(out, linkEvent{Port: name, Up: n.Up, SpeedMbps: n.SpeedMbps, PrevUp: p.Up, PrevSpeed: p.SpeedMbps})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}

// recordLinkEvents stores the changes between the stored read and the one about to replace it.
func (a *app) recordLinkEvents(ctx context.Context, deviceID string, next vlanObservation) {
	prevBy, _, err := a.loadPortObservations(ctx, []string{deviceID})
	if err != nil {
		return
	}
	prev, ok := prevBy[deviceID]
	if !ok {
		return
	}
	events := diffLinkStates(prev, next)
	for _, e := range events {
		if _, err := a.db.Exec(ctx, `INSERT INTO port_link_events (device_id, port, up, speed_mbps, prev_up, prev_speed_mbps)
			VALUES ($1::uuid, $2, $3, $4, $5, $6)`, deviceID, e.Port, e.Up, e.SpeedMbps, e.PrevUp, e.PrevSpeed); err != nil {
			log.Printf("link change could not be stored for device %s", deviceID)
			return
		}
	}
	wrote := len(events) > 0
	if a.checkDeviceWifiBackhaulRate(ctx, deviceID) > 0 {
		wrote = true
	}
	if !wrote {
		return
	}
	_, _ = a.db.Exec(ctx, `DELETE FROM port_link_events WHERE device_id = $1::uuid AND (at < now() - make_interval(days => $2)
		OR id NOT IN (SELECT id FROM port_link_events WHERE device_id = $1::uuid ORDER BY at DESC, id DESC LIMIT $3))`,
		deviceID, linkEventKeepDays, linkEventKeepPerDev)
}

// checkDeviceWifiBackhaulRate looks up the device's own LAN MAC in wifi_signal_hourly (via its
// client_key, matching loadWifiBackhaulRates) and records a wifi_backhaul speed-change event
// when |delta| >= 25% against the prior event or the immediately preceding hour.
func (a *app) checkDeviceWifiBackhaulRate(ctx context.Context, deviceID string) int {
	key, err := encryptionKey()
	if err != nil {
		return 0
	}
	var mac string
	if err := a.db.QueryRow(ctx, `SELECT mac FROM device_facts WHERE device_id = $1::uuid AND mac <> ''`, deviceID).Scan(&mac); err != nil || mac == "" {
		return 0
	}
	ck := clientKey(key, mac)
	rows, err := a.db.Query(ctx, `SELECT link_rate_mbps FROM wifi_signal_hourly
		WHERE client_key = $1::bytea AND link_rate_mbps IS NOT NULL AND link_rate_mbps > 0
		ORDER BY hour DESC LIMIT 2`, ck)
	if err != nil {
		return 0
	}
	var rates []int
	for rows.Next() {
		var r int
		if rows.Scan(&r) == nil && r > 0 {
			rates = append(rates, r)
		}
	}
	rows.Close()
	if len(rates) == 0 {
		return 0
	}
	nextMbps := rates[0]
	var prevMbps int
	if err := a.db.QueryRow(ctx, `SELECT speed_mbps FROM port_link_events
		WHERE device_id = $1::uuid AND port = $2 ORDER BY at DESC, id DESC LIMIT 1`,
		deviceID, wifiBackhaulEventPort).Scan(&prevMbps); err != nil {
		if len(rates) < 2 {
			return 0
		}
		prevMbps = rates[1]
	}
	return a.recordWifiBackhaulRateEvents(ctx, map[string]int{deviceID: prevMbps}, map[string]int{deviceID: nextMbps})
}

// listLinkEvents serves GET /api/network/link-events: the newest changes across devices.
// `device_id` may repeat or be comma-separated, so a link drawer can ask for the two devices
// on one connection and still get their history when the global list is full.
func (a *app) listLinkEvents(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation}) {
		return
	}
	var ids []string
	for _, raw := range r.URL.Query()["device_id"] {
		for _, id := range strings.Split(raw, ",") {
			id = strings.ToLower(strings.TrimSpace(id))
			if id == "" {
				continue
			}
			if !validUUID(id) {
				writeError(w, http.StatusBadRequest, "invalid device ID")
				return
			}
			ids = append(ids, id)
		}
	}
	if len(ids) > linkEventFilterMax {
		writeError(w, http.StatusBadRequest, "too many device IDs")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT e.device_id::text, d.name, e.port, e.up, e.speed_mbps, e.prev_up, e.prev_speed_mbps, e.at
		FROM port_link_events e JOIN devices d ON d.id = e.device_id
		WHERE $2::text[] IS NULL OR e.device_id::text = ANY($2::text[])
		ORDER BY e.at DESC, e.id DESC LIMIT $1`, linkEventListMax, nullableIDs(ids))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the link changes")
		return
	}
	defer rows.Close()
	out := []linkEvent{}
	for rows.Next() {
		var e linkEvent
		if err := rows.Scan(&e.DeviceID, &e.DeviceName, &e.Port, &e.Up, &e.SpeedMbps, &e.PrevUp, &e.PrevSpeed, &e.At); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read the link changes")
			return
		}
		out = append(out, e)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read link events")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": out})
}

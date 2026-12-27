package main

import (
	"context"
	"time"
)

// roamSkip says which stored client history belongs to a network marked "Never add roaming".
// Roaming findings leave that history out; coverage, channel and history views keep it. A row
// stored without a network name counts as the network the client is on now.
type roamSkip struct {
	hours  map[string]bool // client|hour
	events map[string]bool // client|time
	now    map[string]bool // clients on such a network now
}

func skipKey(client string, at time.Time) string {
	return client + "|" + at.UTC().Format(time.RFC3339Nano)
}

func (s roamSkip) hour(client string, hour time.Time) bool { return s.hours[skipKey(client, hour)] }
func (s roamSkip) event(client string, at time.Time) bool  { return s.events[skipKey(client, at)] }
func (s roamSkip) client(client string) bool               { return s.now[client] }

// loadRoamSkip reads the marked history since from. All maps are empty when nothing is marked.
func (a *app) loadRoamSkip(ctx context.Context, from time.Time) (roamSkip, error) {
	s := roamSkip{hours: map[string]bool{}, events: map[string]bool{}, now: map[string]bool{}}
	var marked bool
	if err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM wifi_roaming_excluded)`).Scan(&marked); err != nil || !marked {
		return s, err
	}
	read := func(into map[string]bool, query string, args ...any) error {
		rows, err := a.db.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var client string
			var at *time.Time
			if err := rows.Scan(&client, &at); err != nil {
				return err
			}
			if at == nil {
				into[client] = true
			} else {
				into[skipKey(client, *at)] = true
			}
		}
		return rows.Err()
	}
	if err := read(s.now, `SELECT encode(client_key,'hex'), NULL::timestamptz FROM wifi_client_state
		WHERE ssid IN (SELECT ssid FROM wifi_roaming_excluded)`); err != nil {
		return s, err
	}
	if err := read(s.hours, `SELECT encode(h.client_key,'hex'), h.hour FROM wifi_signal_hourly h
		LEFT JOIN wifi_client_state s ON s.client_key=h.client_key
		WHERE h.hour >= $1
		GROUP BY h.client_key, h.hour, s.ssid
		HAVING bool_or(h.ssid IN (SELECT ssid FROM wifi_roaming_excluded))
			OR (count(h.ssid)=0 AND s.ssid IN (SELECT ssid FROM wifi_roaming_excluded))`, from); err != nil {
		return s, err
	}
	err := read(s.events, `SELECT encode(e.client_key,'hex'), e.at FROM wifi_client_events e
		LEFT JOIN wifi_client_state s ON s.client_key=e.client_key
		WHERE e.at >= $1 AND COALESCE(e.ssid, s.ssid) IN (SELECT ssid FROM wifi_roaming_excluded)`, from)
	return s, err
}

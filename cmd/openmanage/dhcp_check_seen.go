package main

import (
	"context"
	"time"
)

// Persistent "last seen" per device MAC for the DHCP cleanup check (table ipam_mac_seen).
// Keys are keyed hashes; no MAC is stored.

const (
	macSeenRetention   = 800 * 24 * time.Hour
	macSeenWriteBudget = 3 * ipamObsMax
)

func macSeenKey(key []byte, mac string) string {
	return keyedDigest(key, "openmanage:ipam-mac-seen:v1", mac)
}

// recordMACsSeen upserts every MAC in an observation. Best effort: a failure only makes the
// stale-device suggestion more cautious.
func (a *app) recordMACsSeen(ctx context.Context, obs ipamObservation) {
	key, err := encryptionKey()
	if err != nil {
		return
	}
	seen := map[string]bool{}
	for _, l := range obs.Leases {
		seen[l.MAC] = true
	}
	for _, n := range obs.Neigh {
		seen[n.MAC] = true
	}
	keys := make([]string, 0, len(seen))
	for mac := range seen {
		if len(keys) >= macSeenWriteBudget {
			break
		}
		keys = append(keys, macSeenKey(key, mac))
	}
	if len(keys) > 0 {
		_, _ = a.db.Exec(ctx, `INSERT INTO ipam_mac_seen (mac_key, first_seen, last_seen)
			SELECT k, $2, $2 FROM unnest($1::text[]) AS k
			ON CONFLICT (mac_key) DO UPDATE SET last_seen=GREATEST(ipam_mac_seen.last_seen, EXCLUDED.last_seen)`, keys, obs.ObservedAt)
	}
	_, _ = a.db.Exec(ctx, `DELETE FROM ipam_mac_seen WHERE last_seen < $1`, obs.ObservedAt.Add(-macSeenRetention))
}

// loadMACsSeen returns last-seen times by MAC key and when tracking began (nil when nothing
// has been recorded yet).
func (a *app) loadMACsSeen(ctx context.Context) (map[string]time.Time, *time.Time, error) {
	rows, err := a.db.Query(ctx, `SELECT mac_key, last_seen FROM ipam_mac_seen`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var k string
		var t time.Time
		if err := rows.Scan(&k, &t); err != nil {
			return nil, nil, err
		}
		out[k] = t
	}
	if rows.Err() != nil {
		return nil, nil, rows.Err()
	}
	var start *time.Time
	if err := a.db.QueryRow(ctx, `SELECT MIN(first_seen) FROM ipam_mac_seen`).Scan(&start); err != nil {
		return nil, nil, err
	}
	return out, start, nil
}

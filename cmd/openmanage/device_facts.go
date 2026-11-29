package main

import (
	"context"
	"log"
)

// Device facts (C9, docs/connections.md section 4): one row per device with the one fact other
// features used to derive per request, the device's own LAN MAC. Model, release, radios and port
// counts stay in device_records/device_port_counts, their existing owners. The status poll and
// Refresh are the only writers; every reader loads the stored MAC, so no page scans an ARP table
// for it.

// storeDeviceFacts is the one writer of device_facts. An unreadable or malformed MAC is left
// alone; it is never guessed.
func (a *app) storeDeviceFacts(ctx context.Context, source, deviceID, rawMAC string) error {
	mac := ""
	if rawMAC != "" {
		normalized, ok := normalizeMAC(rawMAC)
		if ok {
			mac = normalized
		}
	}
	_, err := a.db.Exec(ctx, `INSERT INTO device_facts (device_id, mac, source, read_at, updated_at)
		VALUES ($1,$2,$3,NOW(),NOW())
		ON CONFLICT (device_id) DO UPDATE SET
			mac=COALESCE(NULLIF(EXCLUDED.mac,''), device_facts.mac),
			source=CASE WHEN EXCLUDED.source <> '' THEN EXCLUDED.source ELSE device_facts.source END,
			read_at=NOW(), updated_at=NOW()`,
		deviceID, mac, source)
	return err
}

// deviceFactMACs reads the stored MAC for each of ids. A device without a row is simply absent.
func (a *app) deviceFactMACs(ctx context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := a.db.Query(ctx, `SELECT device_id::text, mac FROM device_facts
		WHERE device_id = ANY($1::uuid[]) AND mac <> ''`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, mac string
		if err := rows.Scan(&id, &mac); err != nil {
			return nil, err
		}
		out[id] = mac
	}
	return out, rows.Err()
}

// ingestDeviceMAC stores the LAN address a status poll or Refresh read, best effort.
func (a *app) ingestDeviceMAC(ctx context.Context, source, deviceID, mac string) {
	if err := a.storeDeviceFacts(ctx, source, deviceID, mac); err != nil {
		log.Printf("device facts row could not be stored for device %s: %s", deviceID, storeErrClass(err))
	}
}

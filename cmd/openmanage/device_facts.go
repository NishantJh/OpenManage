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

// ingestDeviceMAC stores the LAN address a status poll or Refresh read, best effort.
func (a *app) ingestDeviceMAC(ctx context.Context, source, deviceID, mac string) {
	if err := a.storeDeviceFacts(ctx, source, deviceID, mac); err != nil {
		log.Printf("device facts row could not be stored for device %s: %s", deviceID, storeErrClass(err))
	}
}

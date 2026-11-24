package main

import (
	"context"
	"log"
)

// Device facts (C9, docs/connections.md section 4): one row per device with the facts other
// features used to derive per request, most importantly the device's own LAN MAC. The status poll
// and the firmware inventory are the only writers; every reader loads the stored MAC, so no page
// scans an ARP table for it.

// deviceFactsPatch carries only the fields a writer knows. Empty strings and nil counts leave the
// stored value alone, so the status poll and the inventory can update different columns.
type deviceFactsPatch struct {
	MAC, Model, Board, Release, Distribution, Revision, Target, Arch, PackageManager string
	PortCount, RadioCount                                                            *int
}

// storeDeviceFacts is the one writer of device_facts. Empty fields leave the stored value alone.
func (a *app) storeDeviceFacts(ctx context.Context, source, deviceID string, p deviceFactsPatch) error {
	if p.MAC != "" {
		mac, ok := normalizeMAC(p.MAC)
		if !ok {
			p.MAC = ""
		} else {
			p.MAC = mac
		}
	}
	_, err := a.db.Exec(ctx, `INSERT INTO device_facts
		(device_id, mac, model, board, release, distribution, revision, target, arch, package_manager,
		 port_count, radio_count, source, read_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,COALESCE($11,0),COALESCE($12,0),$13,NOW(),NOW())
		ON CONFLICT (device_id) DO UPDATE SET
			mac=COALESCE(NULLIF(EXCLUDED.mac,''), device_facts.mac),
			model=COALESCE(NULLIF(EXCLUDED.model,''), device_facts.model),
			board=COALESCE(NULLIF(EXCLUDED.board,''), device_facts.board),
			release=COALESCE(NULLIF(EXCLUDED.release,''), device_facts.release),
			distribution=COALESCE(NULLIF(EXCLUDED.distribution,''), device_facts.distribution),
			revision=COALESCE(NULLIF(EXCLUDED.revision,''), device_facts.revision),
			target=COALESCE(NULLIF(EXCLUDED.target,''), device_facts.target),
			arch=COALESCE(NULLIF(EXCLUDED.arch,''), device_facts.arch),
			package_manager=COALESCE(NULLIF(EXCLUDED.package_manager,''), device_facts.package_manager),
			port_count=COALESCE($11, device_facts.port_count),
			radio_count=COALESCE($12, device_facts.radio_count),
			source=CASE WHEN EXCLUDED.source <> '' THEN EXCLUDED.source ELSE device_facts.source END,
			read_at=NOW(), updated_at=NOW()`,
		deviceID, p.MAC, p.Model, p.Board, p.Release, p.Distribution, p.Revision, p.Target, p.Arch,
		p.PackageManager, p.PortCount, p.RadioCount, source)
	return err
}

// deviceFactsFromInventory turns one status or health read into the columns it knows.
func deviceFactsFromInventory(inv deviceInventory) deviceFactsPatch {
	return deviceFactsPatch{MAC: inv.MAC, Model: inv.Model, Board: inv.Board, Release: inv.Version, Distribution: inv.Distribution}
}

// storeInventoryDeviceFacts updates the inventory columns after a firmware inventory read, with
// the radios it reported and the port count the user set on the Wiring card.
func (a *app) storeInventoryDeviceFacts(ctx context.Context, source, deviceID string, m firmwareManifest) {
	radios := len(m.Wireless)
	var ports int
	if err := a.db.QueryRow(ctx, `SELECT COALESCE((SELECT port_count FROM device_port_counts WHERE device_id=$1),0)`, deviceID).Scan(&ports); err != nil {
		log.Printf("device facts: port count could not be read for device %s", deviceID)
		return
	}
	p := deviceFactsPatch{
		Model: m.Model, Board: m.BoardName, Release: m.Release, Revision: m.Revision,
		Target: m.Target, Arch: m.Arch, PackageManager: m.PackageManager,
		PortCount: &ports, RadioCount: &radios,
	}
	if err := a.storeDeviceFacts(ctx, source, deviceID, p); err != nil {
		log.Printf("device facts could not be stored for device %s", deviceID)
	}
}

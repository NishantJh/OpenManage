package main

import (
	"context"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Wired clients (C8, docs/connections.md section 5): the usage poll reads each bridge's
// forwarding table and stores the answer as one inferred network_links row per client, keyed by
// the same client hash the Map uses. Nothing is kept in memory, so a restart keeps the place.
// Usage, IPAM and the Map read the row and say "Plugged into <device>, port <p>" or, when a
// switch sits on that port, "Behind <switch>, port unknown". A confirmed (user-set) row always
// wins and is never overwritten here.

const (
	// wiredLinkFreshMinutes is how long a stored place is shown. The usage poll runs every 5
	// minutes; an older row belongs to a client that stopped answering.
	wiredLinkFreshMinutes = 30
	// wiredOwnerStaleMinutes lets a non-AP device take over a stale place from an AP. While the
	// AP keeps seeing the client, its local port is the better answer than the router's uplink.
	wiredOwnerStaleMinutes = 15
)

// clientAttachment is one client's stored place, ready for the page.
type clientAttachment struct {
	ClientID     string
	Text         string
	DeviceID     string
	DeviceName   string
	Port         string
	BehindSwitch string
}

// pluggedText says where a client sits in plain words. An unknown port stays unknown rather
// than inventing one.
func pluggedText(deviceName, port string) string {
	if deviceName == "" {
		return ""
	}
	if port == "" {
		return "Plugged into " + deviceName + ", port unknown"
	}
	return "Plugged into " + deviceName + ", port " + port
}

// behindSwitchText names the switch when one is known.
func behindSwitchText(switchName string) string {
	if switchName == "" || switchName == "a switch" {
		return "Behind a switch, port unknown"
	}
	return "Behind " + switchName + ", port unknown"
}

// storeWiredClientLinks saves one device's forwarding-table read. Only local ports count (an AP's
// uplink carries the whole LAN), and every client is keyed before it reaches the database. The
// caller passes its transaction, so the rows land with the rest of the poll.
func storeWiredClientLinks(ctx context.Context, tx pgx.Tx, deviceID, role, uplinkPort string, ports portMACs) error {
	key, err := encryptionKey()
	if err != nil {
		return nil // no key: clients cannot be keyed, so nothing is stored
	}
	for port, macs := range ports {
		if !portClientsAreLocal(role, port, uplinkPort) {
			continue
		}
		for _, mac := range macs {
			if err := claimWiredClient(ctx, tx, deviceID, role, port, hex.EncodeToString(clientKey(key, mac))); err != nil {
				return err
			}
		}
	}
	return nil
}

// claimWiredClient writes one inferred client link unless a better or newer claim exists. The
// rules mirror the old in-memory owner logic, now kept in the store: confirmed wins, an AP's own
// port beats a router uplink while it is fresh, and a moved client is re-claimed after the AP has
// not seen it for wiredOwnerStaleMinutes.
func claimWiredClient(ctx context.Context, tx pgx.Tx, deviceID, role, port, clientID string) error {
	var state, parentKind, parentID, parentRole string
	var lastSeen time.Time
	err := tx.QueryRow(ctx, `SELECT l.state, l.parent_kind, l.parent_id, COALESCE(d.role,''), l.last_seen
		FROM network_links l LEFT JOIN devices d ON d.id::text = l.parent_id
		WHERE l.child_kind = 'client' AND l.child_id = $1`, clientID).
		Scan(&state, &parentKind, &parentID, &parentRole, &lastSeen)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return err
	case state == linkConfirmed:
		return nil
	case parentKind == linkDevice && parentID != deviceID && parentRole == "access_point" &&
		role != "access_point" && time.Since(lastSeen) < wiredOwnerStaleMinutes*time.Minute:
		return nil
	}
	_, err = tx.Exec(ctx, `INSERT INTO network_links
		(child_kind, child_id, child_port, parent_kind, parent_id, parent_port, medium, state, confidence, source)
		VALUES ('client', $1, '', 'device', $2, $3, 'cable', 'inferred', 60, 'fdb')
		ON CONFLICT (child_kind, child_id) DO UPDATE SET parent_kind = EXCLUDED.parent_kind,
			parent_id = EXCLUDED.parent_id, parent_port = EXCLUDED.parent_port,
			medium = EXCLUDED.medium, state = EXCLUDED.state, confidence = EXCLUDED.confidence,
			source = EXCLUDED.source, last_seen = NOW(), updated_at = NOW()`,
		clientID, deviceID, port)
	return err
}

// loadClientAttachments reads the stored client places. A client connected over Wi-Fi right now
// is not a wired client even if a router's forwarding table still lists it, so that row is left
// out. Stale rows are left out too; the next poll rewrites the ones that are still true.
func (a *app) loadClientAttachments(ctx context.Context) (map[string]clientAttachment, error) {
	out := map[string]clientAttachment{}
	rows, err := a.db.Query(ctx, `SELECT l.child_id, l.parent_kind, l.parent_id, l.parent_port,
			COALESCE(d.name,''), COALESCE(s.name,'')
		FROM network_links l
		LEFT JOIN devices d ON l.parent_kind = 'device' AND d.id::text = l.parent_id
		LEFT JOIN network_switches s ON l.parent_kind = 'switch' AND s.id::text = l.parent_id
		WHERE l.child_kind = 'client' AND l.state <> 'unknown'
			AND l.last_seen > NOW() - make_interval(mins => $1)
			AND NOT EXISTS (SELECT 1 FROM wifi_client_state w
				WHERE w.connected AND encode(w.client_key,'hex') = l.child_id)`,
		wiredLinkFreshMinutes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type row struct {
		id, parentKind, parentID, port, deviceName, switchName string
	}
	var links []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.parentKind, &r.parentID, &r.port, &r.deviceName, &r.switchName); err != nil {
			return nil, err
		}
		links = append(links, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(links) == 0 {
		return out, nil
	}
	// A switch child on a device port means the clients on that port sit behind the switch, so
	// their own switch port is unknown. Several switches on one port stay unnamed.
	switchesOnPort := map[string][]string{}
	// A known switch's own uplink says which device port its clients reach through.
	switchUplink := map[string]row{}
	swRows, err := a.db.Query(ctx, `SELECT COALESCE(s.name,''), l.child_id, l.parent_id, l.parent_port
		FROM network_links l LEFT JOIN network_switches s ON s.id::text = l.child_id
		WHERE l.child_kind = 'switch' AND l.parent_kind = 'device'`)
	if err != nil {
		return nil, err
	}
	for swRows.Next() {
		var name, switchID, parentID, port string
		if err := swRows.Scan(&name, &switchID, &parentID, &port); err != nil {
			swRows.Close()
			return nil, err
		}
		switchesOnPort[parentID+"|"+port] = append(switchesOnPort[parentID+"|"+port], name)
		switchUplink[switchID] = row{parentKind: linkDevice, parentID: parentID, port: port, deviceName: ""}
	}
	swRows.Close()
	if swRows.Err() != nil {
		return nil, swRows.Err()
	}
	for _, r := range links {
		at := clientAttachment{ClientID: r.id}
		switch r.parentKind {
		case linkDevice:
			at.DeviceID, at.DeviceName = r.parentID, r.deviceName
			if names := switchesOnPort[r.parentID+"|"+r.port]; len(names) > 0 {
				at.BehindSwitch = "a switch"
				if len(names) == 1 {
					at.BehindSwitch = names[0]
				}
				at.Text = behindSwitchText(at.BehindSwitch)
			} else {
				at.Port = r.port
				at.Text = pluggedText(r.deviceName, r.port)
			}
		case linkSwitch:
			at.BehindSwitch, at.Text = r.switchName, behindSwitchText(r.switchName)
			if up, ok := switchUplink[r.parentID]; ok {
				at.DeviceID, at.Port = up.parentID, up.port
			}
		}
		out[r.id] = at
	}
	return out, nil
}

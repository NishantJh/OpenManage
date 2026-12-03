package main

import (
	"context"
	"encoding/hex"
	"errors"
	"log"
	"sort"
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
	type claim struct{ id, port string }
	var claims []claim
	for port, macs := range ports {
		if !portClientsAreLocal(role, port, uplinkPort) {
			continue
		}
		for _, mac := range macs {
			claims = append(claims, claim{hex.EncodeToString(clientKey(key, mac)), port})
		}
	}
	// A stable order means two concurrent polls take the per-client advisory locks in the same
	// order, so they cannot deadlock on a shared set of clients.
	sort.Slice(claims, func(i, j int) bool { return claims[i].id < claims[j].id })
	for _, c := range claims {
		if err := claimWiredClient(ctx, tx, deviceID, role, c.port, c.id); err != nil {
			return err
		}
	}
	return nil
}

// claimWiredClient writes one inferred client link unless a better or newer claim exists. The
// rules mirror the old in-memory owner logic, now kept in the store: confirmed wins, an AP's own
// port beats a router uplink while it is fresh, and a moved client is re-claimed after the AP has
// not seen it for wiredOwnerStaleMinutes. A per-client advisory lock makes the read and the write
// one step, so two polls cannot flip the owner.
func claimWiredClient(ctx context.Context, tx pgx.Tx, deviceID, role, port, clientID string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "connections:client:"+clientID); err != nil {
		return err
	}
	// Every observation is evidence, even when a confirmed or better row wins. The resolver will
	// read it later; it is pruned with the rest after 7 days.
	if err := addLinkEvidence(ctx, tx, linkEvidence{ChildKind: linkClient, ChildID: clientID,
		ParentKind: linkDevice, ParentID: deviceID, ParentPort: port, Source: linkSourceFDB}); err != nil {
		return err
	}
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
	case state == linkConfirmed || state == linkConflict:
		// The user's answer (or a conflict on it) stays. It is still fresh, so it does not expire.
		_, err = tx.Exec(ctx, `UPDATE network_links SET last_seen=NOW(), updated_at=NOW()
			WHERE child_kind='client' AND child_id=$1`, clientID)
		return err
	case parentKind == linkDevice && parentID != deviceID && time.Since(lastSeen) < wiredOwnerStaleMinutes*time.Minute:
		if parentRole == "access_point" && role != "access_point" {
			return nil
		}
		below, err := linkIsBelow(ctx, tx, linkDevice, parentID, linkDevice, deviceID)
		if err != nil {
			return err
		}
		if below {
			return nil
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO network_links
		(child_kind, child_id, child_port, parent_kind, parent_id, parent_port, medium, state, confidence, source)
		VALUES ('client', $1, '', 'device', $2, $3, 'cable', 'inferred', 60, $4)
		ON CONFLICT (child_kind, child_id) DO UPDATE SET parent_kind = EXCLUDED.parent_kind,
			parent_id = EXCLUDED.parent_id, parent_port = EXCLUDED.parent_port,
			medium = EXCLUDED.medium, state = EXCLUDED.state, confidence = EXCLUDED.confidence,
			source = EXCLUDED.source, last_seen = NOW(), updated_at = NOW()`,
		clientID, deviceID, port, linkSourceFDB)
	return err
}

// inferredClientLinkDays is how long an unseen inferred client place is kept. A confirmed row is
// the user's answer and is never pruned here.
const inferredClientLinkDays = 30

// pruneClientLinks drops inferred wired-client rows whose last observation is older than
// inferredClientLinkDays. Called by the daily history prune with the rest.
func (a *app) pruneClientLinks(parent context.Context) int64 {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	tag, err := a.db.Exec(ctx, `DELETE FROM network_links
		WHERE child_kind = 'client' AND state = 'inferred'
			AND last_seen < NOW() - make_interval(days => $1)`, inferredClientLinkDays)
	if err != nil {
		return 0
	}
	return tag.RowsAffected()
}

// storePolledWiredClients reads the device's role and uplink port and stores the client places
// from one usage read. When device_uplinks.local_port is unset, it falls back to the device's
// stored network_links.child_port. A failed role/uplink read skips only the client links, never
// the counters.
func (a *app) storePolledWiredClients(ctx context.Context, tx pgx.Tx, deviceID, output string) error {
	var role, uplinkPort string
	if err := tx.QueryRow(ctx, `SELECT d.role, COALESCE(NULLIF(ul.local_port,''), NULLIF(nl.child_port,''), '')
		FROM devices d
		LEFT JOIN device_uplinks ul ON ul.device_id=d.id
		LEFT JOIN network_links nl ON nl.child_kind='device' AND nl.child_id=d.id::text
		WHERE d.id=$1`, deviceID).Scan(&role, &uplinkPort); err != nil {
		log.Printf("wired client links skipped: role could not be read for device %s", deviceID)
		return nil
	}
	return storeWiredClientLinks(ctx, tx, deviceID, role, uplinkPort, parsePortClients(output))
}

type switchParentRow struct {
	name, parentKind, parentID, port string
}

// resolveSwitchRoot walks chained switch links upward (capped at 8 hops) to find the root
// enrolled device and port a switch reaches through.
func resolveSwitchRoot(switchID string, switches map[string]switchParentRow) (deviceID, port string) {
	id := switchID
	for i := 0; i < 8; i++ {
		sw, ok := switches[id]
		if !ok {
			return "", ""
		}
		if sw.parentKind == linkDevice {
			return sw.parentID, sw.port
		}
		if sw.parentKind != linkSwitch || sw.parentID == "" || sw.parentID == id {
			return "", ""
		}
		id = sw.parentID
	}
	return "", ""
}

// loadClientAttachments reads the stored client places. A client connected over Wi-Fi right now
// is not a wired client even if a router's forwarding table still lists it, so that row is left
// out. Inferred rows older than the freshness window are left out; a confirmed row is the user's
// answer and stays until they change it.
func (a *app) loadClientAttachments(ctx context.Context) (map[string]clientAttachment, error) {
	out := map[string]clientAttachment{}
	rows, err := a.db.Query(ctx, `SELECT l.child_id, l.parent_kind, l.parent_id, l.parent_port,
			COALESCE(d.name,''), COALESCE(s.name,'')
		FROM network_links l
		LEFT JOIN devices d ON l.parent_kind = 'device' AND d.id::text = l.parent_id
		LEFT JOIN network_switches s ON l.parent_kind = 'switch' AND s.id::text = l.parent_id
		WHERE l.child_kind = 'client' AND l.state <> 'unknown'
			AND (l.state IN ('confirmed','conflict') OR l.last_seen > NOW() - make_interval(mins => $1))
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
	// Every switch's own uplink (direct or chained through another switch) lets us walk up to
	// the root device port its clients reach through.
	switchParents := map[string]switchParentRow{}
	swRows, err := a.db.Query(ctx, `SELECT COALESCE(s.name,''), l.child_id, l.parent_kind, l.parent_id, l.parent_port
		FROM network_links l LEFT JOIN network_switches s ON s.id::text = l.child_id
		WHERE l.child_kind = 'switch' AND l.parent_kind IN ('device','switch')`)
	if err != nil {
		return nil, err
	}
	for swRows.Next() {
		var name, switchID, parentKind, parentID, port string
		if err := swRows.Scan(&name, &switchID, &parentKind, &parentID, &port); err != nil {
			swRows.Close()
			return nil, err
		}
		if parentKind == linkDevice {
			switchesOnPort[parentID+"|"+port] = append(switchesOnPort[parentID+"|"+port], name)
		}
		switchParents[switchID] = switchParentRow{name: name, parentKind: parentKind, parentID: parentID, port: port}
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
			at.DeviceID, at.Port = resolveSwitchRoot(r.parentID, switchParents)
		}
		out[r.id] = at
	}
	return out, nil
}

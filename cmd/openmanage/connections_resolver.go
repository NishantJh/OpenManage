package main

import (
	"context"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/connections"
	"github.com/jackc/pgx/v5"
)

// Connections feed (C3, docs/connections.md section 2): the topology poll already stores each
// device's ports, forwarding table and neighbour table. After the poll this file turns those
// stored observations into evidence rows (the poll's record of what it saw) and then runs the
// pure resolver, which writes inferred, unknown and conflict rows. No extra SSH read and no
// device is changed.
//
// The forwarding table is what tells the resolver that one device is behind another. A
// neighbour table names each device's management MAC, router first. Both were read by the
// existing topology operation (`vlanObservationOperation`, vlan_discovery.go), so this slice
// adds no device contact.

const (
	// linkEvidenceRepeat keeps one evidence row per child/parent/port/source per hour, so a
	// page refresh does not fill the 7-day history with duplicates.
	linkEvidenceRepeat = time.Hour
	// linkResolveTimeout bounds the database work after a poll. It stays well below the
	// server write timeout together with the 20 second device read budget.
	linkResolveTimeout = 5 * time.Second
)

// linkDeviceRow is the part of a device the resolver needs.
type linkDeviceRow struct {
	ID      string
	Name    string
	Address string
	Role    string
}

// linkNetworkInput loads what the resolver needs from the store: devices, their newest port
// observations, the declared switches and every user-set link. It also returns the evidence
// rows this poll implies, so the caller can record them before resolving.
func (a *app) linkNetworkInput(ctx context.Context) (connections.Input, []linkEvidence, error) {
	rows, err := a.db.Query(ctx, `SELECT id::text,name,address,role FROM devices ORDER BY name,id`)
	if err != nil {
		return connections.Input{}, nil, err
	}
	var devices []linkDeviceRow
	for rows.Next() {
		var d linkDeviceRow
		if err := rows.Scan(&d.ID, &d.Name, &d.Address, &d.Role); err != nil {
			rows.Close()
			return connections.Input{}, nil, err
		}
		devices = append(devices, d)
	}
	rows.Close()
	if rows.Err() != nil {
		return connections.Input{}, nil, rows.Err()
	}
	ids := make([]string, len(devices))
	for i, d := range devices {
		ids[i] = d.ID
	}
	obsBy, atBy, err := a.loadPortObservations(ctx, ids)
	if err != nil {
		return connections.Input{}, nil, err
	}

	confirmed, err := loadLinks(ctx, a.db)
	if err != nil {
		return connections.Input{}, nil, err
	}
	macByDevice := linkDeviceMACs(devices, obsBy)
	// C9 (device_facts) owns the device MAC. The ARP walk above stays as the fallback for a
	// device that has not reported facts yet.
	if factMACs, ferr := a.deviceFactMACs(ctx, ids); ferr == nil {
		for id, mac := range factMACs {
			macByDevice[id] = mac
		}
	}

	in := connections.Input{
		Devices:   make([]connections.Device, 0, len(devices)),
		Confirmed: make([]connections.Link, 0, len(confirmed)),
		Now:       time.Now().UTC(),
	}
	for _, d := range devices {
		obs := obsBy[d.ID]
		in.Devices = append(in.Devices, connections.Device{
			ID: d.ID, Name: d.Name, Role: d.Role, MAC: macByDevice[d.ID],
			Ports: obs.Kinds, FDB: obs.FDB, ReadAt: atBy[d.ID],
		})
	}
	confirmedPort := map[string]string{}
	for _, l := range confirmed {
		// Only user-set rows are "confirmed" input. Resolver-owned rows (inferred/unknown)
		// must be recomputed, not copied back as if the user had set them.
		if l.State != linkConfirmed && l.State != linkConflict {
			continue
		}
		if l.ChildKind == linkDevice && l.ChildPort != "" {
			confirmedPort[l.ChildID] = l.ChildPort
		}
		in.Confirmed = append(in.Confirmed, connections.Link{
			ChildKind: l.ChildKind, ChildID: l.ChildID, ChildPort: l.ChildPort,
			ParentKind: l.ParentKind, ParentID: l.ParentID, ParentPort: l.ParentPort,
			Medium: l.Medium, State: l.State, Confidence: l.Confidence, Source: l.Source,
		})
	}
	return in, deviceLinkEvidence(devices, obsBy, atBy, macByDevice, confirmedPort, in.Now), nil
}

// linkDeviceMACs resolves each device's management MAC from stored neighbour tables, router
// first so its ARP table wins over a stale entry elsewhere (rule 1). The caller overlays
// device_facts.mac (C9) when present; this walk remains the fallback for a device that has not
// reported facts yet.
func linkDeviceMACs(devices []linkDeviceRow, obsBy map[string]vlanObservation) map[string]string {
	order := append([]linkDeviceRow(nil), devices...)
	sort.SliceStable(order, func(i, j int) bool {
		return order[i].Role == "router" && order[j].Role != "router"
	})
	neighbour := map[string]string{}
	for _, d := range order {
		for ip, mac := range obsBy[d.ID].Neighbours {
			if _, seen := neighbour[ip]; !seen {
				neighbour[ip] = mac
			}
		}
	}
	out := map[string]string{}
	for _, d := range devices {
		out[d.ID] = neighbour[d.Address]
	}
	return out
}

// evidenceUplinkPort matches connections.uplinkPort: confirmed child_port, then the port where
// the router's MAC was learned, then a lone ethernet/conduit port. Empty means unknown.
func evidenceUplinkPort(obs vlanObservation, confirmed, routerMAC string) string {
	if confirmed != "" {
		return confirmed
	}
	if routerMAC != "" {
		if port, ok := obs.FDB[routerMAC]; ok {
			return port
		}
	}
	cabled := ""
	for name, kind := range obs.Kinds {
		if kind != "ethernet" && kind != "conduit" {
			continue
		}
		if cabled != "" {
			return ""
		}
		cabled = name
	}
	return cabled
}

// deviceLinkEvidence turns forwarding rows into evidence about enrolled devices. Client MACs
// are left for C8, where wired clients become persistent links; Wi-Fi clients stay in
// wifi_client_state. The evidence carries the device observation's read time, never the time
// this loop happens to run; an observation older than the resolver's stale window is skipped.
func deviceLinkEvidence(devices []linkDeviceRow, obsBy map[string]vlanObservation, atBy map[string]time.Time, macByDevice, confirmedPort map[string]string, now time.Time) []linkEvidence {
	macToDevice := map[string]string{}
	routerMAC := ""
	for _, d := range devices {
		if mac := strings.ToLower(macByDevice[d.ID]); mac != "" {
			macToDevice[mac] = d.ID
			if d.Role == "router" && routerMAC == "" {
				routerMAC = mac
			}
		}
	}
	cutoff := now.Add(-connections.DefaultStaleAfter)
	seen := map[string]bool{}
	var out []linkEvidence
	for _, parent := range devices {
		obs := obsBy[parent.ID]
		readAt := atBy[parent.ID]
		if readAt.IsZero() || readAt.Before(cutoff) {
			continue // no read time or stale: not fresh evidence
		}
		// Entries on a device's own uplink port came from above it; they say nothing about a
		// device below (rule 3). A router has no uplink inside this LAN. When a non-router's
		// uplink is unknown, skip non-Wi-Fi observations so we never record reversed evidence.
		uplink := ""
		if parent.Role != "router" {
			uplink = evidenceUplinkPort(obs, confirmedPort[parent.ID], routerMAC)
		}
		for mac, port := range obs.FDB {
			if parent.Role != "router" && obs.Kinds[port] != connections.PortWifi {
				if uplink == "" || port == uplink {
					continue
				}
			}
			child, ok := macToDevice[strings.ToLower(mac)]
			if !ok || child == parent.ID {
				continue
			}
			k := child + "\x00" + parent.ID + "\x00" + port
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, linkEvidence{
				ChildKind: linkDevice, ChildID: child,
				ParentKind: linkDevice, ParentID: parent.ID, ParentPort: port, Source: linkSourceFDB,
				ObservedAt: readAt,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ChildID != out[j].ChildID {
			return out[i].ChildID < out[j].ChildID
		}
		if out[i].ParentID != out[j].ParentID {
			return out[i].ParentID < out[j].ParentID
		}
		return out[i].ParentPort < out[j].ParentPort
	})
	return out
}

// recordLinkEvidence stores this poll's evidence. Duplicates within the last hour of the same
// observation are skipped so a page refresh does not fill the 7-day history.
func (a *app) recordLinkEvidence(ctx context.Context, evidence []linkEvidence) (int, error) {
	if len(evidence) == 0 {
		return 0, nil
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	for _, e := range evidence {
		if err := addLinkEvidenceOnce(ctx, tx, e); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(evidence), nil
}

// addLinkEvidenceOnce inserts evidence unless the same observation (child kind/id/port and
// parent kind/id/port and source) is already younger than linkEvidenceRepeat. The observation's
// own read time is stored, not NOW(). network_link_evidence has no medium column: medium is a
// property of the parent port and the resolver derives it from the stored port kinds; do not
// add a second copy here without a migration. A thread-scoped advisory lock serialises two
// concurrent polls for the same key, so both cannot pass the NOT EXISTS check.
func addLinkEvidenceOnce(ctx context.Context, tx pgx.Tx, e linkEvidence) error {
	l := networkLink{ChildKind: e.ChildKind, ChildID: e.ChildID, ChildPort: e.ChildPort, ParentKind: e.ParentKind,
		ParentID: e.ParentID, ParentPort: e.ParentPort, Medium: mediumCable, State: linkInferred, Source: e.Source}
	if err := l.validate(); err != nil {
		return err
	}
	at := observedOrNil(e.ObservedAt)
	key := e.ChildKind + "|" + e.ChildID + "|" + e.ChildPort + "|" + e.ParentKind + "|" + e.ParentID + "|" + e.ParentPort + "|" + e.Source
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, key); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO network_link_evidence (child_kind,child_id,child_port,parent_kind,parent_id,parent_port,source,observed_at)
		SELECT $1,$2,$3,$4,$5,$6,$7,COALESCE($8::timestamptz,NOW())
		WHERE NOT EXISTS (
			SELECT 1 FROM network_link_evidence
			WHERE child_kind=$1 AND child_id=$2 AND child_port=$3 AND parent_kind=$4 AND parent_id=$5
			  AND parent_port=$6 AND source=$7
			  AND observed_at > COALESCE($8::timestamptz,NOW()) - make_interval(hours => $9))`,
		e.ChildKind, e.ChildID, e.ChildPort, e.ParentKind, e.ParentID, e.ParentPort, e.Source, at, int(linkEvidenceRepeat/time.Hour))
	return err
}

// observedOrNil passes a nullable timestamptz so an older caller without a read time still
// gets NOW() from the column default.
func observedOrNil(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

// refreshNetworkLinks is the poll hook: record what the read saw, then resolve links from the
// store. Best effort; a failure leaves the last stored links alone and is never shown raw.
func (a *app) refreshNetworkLinks(parent context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), linkResolveTimeout)
	defer cancel()
	in, evidence, err := a.linkNetworkInput(ctx)
	if err != nil {
		log.Printf("network links: observations could not be read")
		return
	}
	if _, err := a.recordLinkEvidence(ctx, evidence); err != nil {
		log.Printf("network links: evidence could not be stored")
	}
	out := connections.Resolve(in)
	// Only a poll with at least one fresh observation may remove last-known guessed rows. If
	// every device is stale or nothing was read, the resolver returns only user rows and the
	// old inferred rows would otherwise disappear just because the devices are offline.
	allowDelete := false
	cutoff := in.Now.Add(-connections.DefaultStaleAfter)
	for _, d := range in.Devices {
		if !d.ReadAt.IsZero() && !d.ReadAt.Before(cutoff) {
			allowDelete = true
			break
		}
	}
	changed, err := a.saveResolvedLinks(ctx, out, allowDelete)
	if err != nil {
		log.Printf("network links: links could not be stored")
		return
	}
	if changed > 0 {
		a.invalidateNetworkState()
	}
}

// saveResolvedLinks writes the resolver's rows. A user-set row is only ever updated by state
// and confidence, under the same transaction that re-reads the row's current state, so a
// concurrent clearLink cannot be undone by a resolver INSERT. A resolver-owned row
// (inferred/unknown) may be inserted or replaced. Rows the resolver no longer produces are
// deleted only for enrolled devices and only when allowDelete is true (fresh observations).
// Client rows belong to C8 and are never touched here.
func (a *app) saveResolvedLinks(ctx context.Context, links []connections.Link, allowDelete bool) (int, error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	changed, err := a.saveResolvedLinksTx(ctx, tx, links, allowDelete)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return changed, nil
}

// saveResolvedLinksTx is the body of saveResolvedLinks inside a caller's transaction, so the
// port probe can write its evidence, links and audit line in one commit.
func (a *app) saveResolvedLinksTx(ctx context.Context, tx pgx.Tx, links []connections.Link, allowDelete bool) (int, error) {
	changed := 0
	deviceIDs := []string{}
	for _, l := range links {
		row := networkLink{
			ChildKind: l.ChildKind, ChildID: l.ChildID, ChildPort: l.ChildPort,
			ParentKind: l.ParentKind, ParentID: l.ParentID, ParentPort: l.ParentPort,
			Medium: l.Medium, State: l.State, Confidence: l.Confidence, Source: l.Source,
		}
		if row.Source == "" {
			row.Source = linkSourceFDB
		}
		if err := row.validate(); err != nil {
			return 0, err
		}
		// Client rows belong to C8 (the usage poll), never to the resolver. Even if a future
		// input names a client, the resolver must not delete or overwrite that place.
		if row.ChildKind == linkClient {
			continue
		}
		if row.State == linkConfirmed || row.State == linkConflict {
			// Update only; never insert a user row the resolver did not originate, and never
			// touch the user's parent, ports, medium, source or updated_by.
			tag, err := tx.Exec(ctx, `UPDATE network_links
				SET state=$3, confidence=$4, updated_at=NOW()
				WHERE child_kind=$1 AND child_id=$2 AND state IN ('confirmed','conflict')`,
				row.ChildKind, row.ChildID, row.State, row.Confidence)
			if err != nil {
				return 0, err
			}
			changed += int(tag.RowsAffected())
			continue
		}
		tag, err := tx.Exec(ctx, linkResolveUpsert,
			row.ChildKind, row.ChildID, row.ChildPort, row.ParentKind, row.ParentID, row.ParentPort,
			row.Medium, row.State, row.Confidence, row.Source)
		if err != nil {
			return 0, err
		}
		changed += int(tag.RowsAffected())
		if row.ChildKind == linkDevice {
			deviceIDs = append(deviceIDs, row.ChildID)
		}
	}
	if allowDelete {
		tag, err := tx.Exec(ctx, `DELETE FROM network_links
			WHERE child_kind='device' AND state IN ('inferred','unknown')
			  AND NOT (child_id=ANY($1::text[]))`, deviceIDs)
		if err != nil {
			return 0, err
		}
		changed += int(tag.RowsAffected())
	}
	if changed > 0 {
		if err := bumpStateVersion(ctx, tx); err != nil {
			return 0, err
		}
	}
	return changed, nil
}

// linkResolveUpsert only inserts or updates a resolver-owned row. A confirmed/conflict row
// keeps its user columns; the separate UPDATE above moves only its state and confidence.
const linkResolveUpsert = `INSERT INTO network_links
	(child_kind,child_id,child_port,parent_kind,parent_id,parent_port,medium,state,confidence,source)
	VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
	ON CONFLICT (child_kind,child_id) DO UPDATE SET
		child_port=EXCLUDED.child_port,parent_kind=EXCLUDED.parent_kind,parent_id=EXCLUDED.parent_id,
		parent_port=EXCLUDED.parent_port,medium=EXCLUDED.medium,state=EXCLUDED.state,
		confidence=EXCLUDED.confidence,source=EXCLUDED.source,last_seen=NOW(),updated_at=NOW()
	WHERE network_links.state IN ('inferred','unknown')
	  AND (network_links.child_port,network_links.parent_kind,network_links.parent_id,
	       network_links.parent_port,network_links.medium,network_links.state,
	       network_links.confidence,network_links.source)
	      IS DISTINCT FROM
	      (EXCLUDED.child_port,EXCLUDED.parent_kind,EXCLUDED.parent_id,EXCLUDED.parent_port,
	       EXCLUDED.medium,EXCLUDED.state,EXCLUDED.confidence,EXCLUDED.source)`

// listNetworkLinks serves GET /api/network/links. Read-only, no SSH, available to every signed-in
// role; the rows carry ports and confidence, never secrets.
func (a *app) listNetworkLinks(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_network_state") {
		return
	}
	links, err := loadLinks(r.Context(), a.db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the network links")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, links)
}

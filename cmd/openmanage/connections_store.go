package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Connections store (C1, docs/connections.md section 2): network_links holds one uplink row per
// node, network_link_evidence what each poll saw. Readers use loadLinks; the only writer of a
// user-set ("confirmed") link is setLink, which records the user fact and bumps state_version.
// The resolver (C2/C3) writes device inferred rows and evidence; the usage poll is also the writer
// of child_kind='client' inferred rows and their evidence (C8, connections_wired.go). A poll never
// writes a confirmed row.

const (
	linkDevice   = "device"
	linkSwitch   = "switch"
	linkClient   = "client"
	linkInternet = "internet"

	linkConfirmed = "confirmed"
	linkInferred  = "inferred"
	linkConflict  = "conflict"
	linkUnknown   = "unknown"

	mediumCable        = "cable"
	mediumWifiBackhaul = "wifi_backhaul"
	mediumWifi         = "wifi"

	linkSourceWiring = "wiring"
	// linkSourceTopology marks a link the user set on the topology page; both go through setLink.
	linkSourceTopology = "topology"
	// linkSourceFDB is the evidence read from stored forwarding tables: the C3 resolver feed
	// writes it for device pairs and the usage poll writes it for clients (C8); one source name.
	linkSourceFDB = "fdb"

	// linkEvidenceDays is how long poll evidence is kept.
	linkEvidenceDays = 7
)

// networkLink is one row of network_links.
type networkLink struct {
	ChildKind  string    `json:"child_kind"`
	ChildID    string    `json:"child_id"`
	ChildPort  string    `json:"child_port"`
	ParentKind string    `json:"parent_kind"`
	ParentID   string    `json:"parent_id"`
	ParentPort string    `json:"parent_port"`
	Medium     string    `json:"medium"`
	State      string    `json:"state"`
	Confidence int       `json:"confidence"`
	Source     string    `json:"source"`
	FirstSeen  time.Time `json:"first_seen"`
	LastSeen   time.Time `json:"last_seen"`
	UpdatedBy  string    `json:"updated_by,omitempty"`
}

var errBadLink = errors.New("invalid link")

func validLinkText(parts ...string) bool {
	for _, p := range parts {
		if len(p) > 64 || strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			return false
		}
	}
	return true
}

// validate checks the closed vocabularies and the tree shape (no node under itself).
func (l *networkLink) validate() error {
	okChild := l.ChildKind == linkDevice || l.ChildKind == linkSwitch || l.ChildKind == linkClient
	okParent := l.ParentKind == linkDevice || l.ParentKind == linkSwitch || l.ParentKind == linkInternet
	okMedium := l.Medium == mediumCable || l.Medium == mediumWifiBackhaul || l.Medium == mediumWifi
	okState := l.State == linkConfirmed || l.State == linkInferred || l.State == linkConflict || l.State == linkUnknown
	if !okChild || !okParent || !okMedium || !okState || l.ChildID == "" || l.Confidence < 0 || l.Confidence > 100 {
		return errBadLink
	}
	if (l.ParentKind == linkInternet) != (l.ParentID == "") {
		return errBadLink
	}
	if l.ChildKind == l.ParentKind && l.ChildID == l.ParentID {
		return errBadLink
	}
	if !validLinkText(l.ChildID, l.ChildPort, l.ParentID, l.ParentPort, l.Source) {
		return errBadLink
	}
	return nil
}

// setLink saves a user-set link: state confirmed, confidence 100, written through the user
// fact so every page sees it at once. Confirmed always wins: the caller passes the user's
// answer, never a poll result. A cycle (the new parent is below the child) is refused.
func setLink(ctx context.Context, tx pgx.Tx, l networkLink, userID string) error {
	l.State, l.Confidence = linkConfirmed, 100
	if l.Medium == "" {
		l.Medium = mediumCable
	}
	if err := l.validate(); err != nil {
		return err
	}
	if l.ParentKind != linkInternet {
		below, err := linkIsBelow(ctx, tx, l.ParentKind, l.ParentID, l.ChildKind, l.ChildID)
		if err != nil {
			return err
		}
		if below {
			return errBadLink
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO network_links
		(child_kind,child_id,child_port,parent_kind,parent_id,parent_port,medium,state,confidence,source,updated_by)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,'')::uuid)
		ON CONFLICT (child_kind,child_id) DO UPDATE SET child_port=EXCLUDED.child_port,
			parent_kind=EXCLUDED.parent_kind,parent_id=EXCLUDED.parent_id,parent_port=EXCLUDED.parent_port,
			medium=EXCLUDED.medium,state=EXCLUDED.state,confidence=EXCLUDED.confidence,source=EXCLUDED.source,
			last_seen=NOW(),updated_at=NOW(),updated_by=EXCLUDED.updated_by`,
		l.ChildKind, l.ChildID, l.ChildPort, l.ParentKind, l.ParentID, l.ParentPort, l.Medium, l.State, l.Confidence, l.Source, userID); err != nil {
		return err
	}
	return setUserFact(ctx, tx, ufWiring, "link:"+l.ChildKind+":"+l.ChildID, userID, false)
}

// clearLink removes a user-set link ("Not plugged in like this"). Both confirmed and conflict
// rows are the user's: a conflict row is still the user's answer with fresh evidence against it.
func clearLink(ctx context.Context, tx pgx.Tx, childKind, childID, userID string) error {
	tag, err := tx.Exec(ctx, `DELETE FROM network_links WHERE child_kind=$1 AND child_id=$2 AND state IN ('confirmed','conflict')`, childKind, childID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	return setUserFact(ctx, tx, ufWiring, "link:"+childKind+":"+childID, userID, true)
}

// linkIsBelow reports whether (nodeKind,nodeID) is in the subtree under (rootKind,rootID),
// walking parents upward with a depth bound so a bad row cannot loop.
func linkIsBelow(ctx context.Context, tx pgx.Tx, nodeKind, nodeID, rootKind, rootID string) (bool, error) {
	kind, id := nodeKind, nodeID
	for i := 0; i < 64; i++ {
		if kind == rootKind && id == rootID {
			return true, nil
		}
		var pk, pid string
		err := tx.QueryRow(ctx, `SELECT parent_kind,parent_id FROM network_links WHERE child_kind=$1 AND child_id=$2`, kind, id).Scan(&pk, &pid)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if pk == linkInternet {
			return false, nil
		}
		kind, id = pk, pid
	}
	return true, nil
}

const networkLinkColumns = `child_kind,child_id,child_port,parent_kind,parent_id,parent_port,medium,state,confidence,source,first_seen,last_seen,COALESCE(updated_by::text,'')`

type linkQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// loadLinks reads every link, ordered for stable output. Pages and the resolver read only this.
func loadLinks(ctx context.Context, q linkQuerier) ([]networkLink, error) {
	rows, err := q.Query(ctx, `SELECT `+networkLinkColumns+` FROM network_links ORDER BY child_kind, child_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []networkLink{}
	for rows.Next() {
		var l networkLink
		if err := rows.Scan(&l.ChildKind, &l.ChildID, &l.ChildPort, &l.ParentKind, &l.ParentID, &l.ParentPort,
			&l.Medium, &l.State, &l.Confidence, &l.Source, &l.FirstSeen, &l.LastSeen, &l.UpdatedBy); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// linkEvidence is what one poll saw: this child behind that parent port. ObservedAt is the
// device observation's read time (zero means "now", for older callers).
type linkEvidence struct {
	ChildKind, ChildID, ChildPort    string
	ParentKind, ParentID, ParentPort string
	Source                           string
	ObservedAt                       time.Time
}

// addLinkEvidence stores one observation. Polls write only evidence; the resolver turns it
// into inferred rows and never touches a confirmed one. The evidence keeps the observation's
// own read time when the caller has one.
func addLinkEvidence(ctx context.Context, tx pgx.Tx, e linkEvidence) error {
	l := networkLink{ChildKind: e.ChildKind, ChildID: e.ChildID, ChildPort: e.ChildPort, ParentKind: e.ParentKind,
		ParentID: e.ParentID, ParentPort: e.ParentPort, Medium: mediumCable, State: linkInferred, Source: e.Source}
	if err := l.validate(); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO network_link_evidence (child_kind,child_id,child_port,parent_kind,parent_id,parent_port,source,observed_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,COALESCE($8::timestamptz,NOW()))`, e.ChildKind, e.ChildID, e.ChildPort, e.ParentKind,
		e.ParentID, e.ParentPort, e.Source, observedOrNil(e.ObservedAt))
	return err
}

// pruneLinkEvidence drops evidence older than linkEvidenceDays and returns how many rows went.
func (a *app) pruneLinkEvidence(parent context.Context) int64 {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	tag, err := a.db.Exec(ctx, `DELETE FROM network_link_evidence WHERE observed_at < NOW() - make_interval(days => $1)`, linkEvidenceDays)
	if err != nil {
		return 0
	}
	return tag.RowsAffected()
}

// syncWiringLink mirrors one device's wiring (device_uplinks) into network_links inside the
// wiring PUT transaction. "router" links to the oldest router device, "switch" to the declared
// switch of that name (never created here: a typo has no parent, so it saves no link and the
// old phantom switch cannot come back). Anything else, or a router device, clears the user link.
func syncWiringLink(ctx context.Context, tx pgx.Tx, deviceID, role, kind, name, port, localPort, userID string) error {
	var parentKind, parentID string
	switch {
	case role == "router":
	case kind == "router":
		err := tx.QueryRow(ctx, `SELECT id::text FROM devices WHERE role='router' AND id<>$1 ORDER BY created_at,id LIMIT 1`, deviceID).Scan(&parentID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		parentKind = linkDevice
	case kind == "switch" && name != "":
		err := tx.QueryRow(ctx, `SELECT id::text FROM network_switches WHERE lower(name)=lower($1) ORDER BY created_at,id LIMIT 1`, name).Scan(&parentID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		parentKind = linkSwitch
	}
	if parentID == "" {
		return clearLink(ctx, tx, linkDevice, deviceID, userID)
	}
	return setLink(ctx, tx, networkLink{ChildKind: linkDevice, ChildID: deviceID, ChildPort: localPort,
		ParentKind: parentKind, ParentID: parentID, ParentPort: port, Source: linkSourceWiring}, userID)
}

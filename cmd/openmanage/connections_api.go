package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Connections HTTP read and fix-in-place (C4, docs/connections.md sections 3 and 6). Reads come
// from network_links; writes go through setLink/clearLink, the same store the wiring PUT uses,
// so the topology page owns no second copy. C3 may add the same GET; the shape stays one link
// per child with both ports so the page can draw a chain.

// connectionLinkView is one link with the names a page needs, without a second query per row.
type connectionLinkView struct {
	ChildKind  string    `json:"child_kind"`
	ChildID    string    `json:"child_id"`
	ChildName  string    `json:"child_name,omitempty"`
	ChildPort  string    `json:"child_port"`
	ParentKind string    `json:"parent_kind"`
	ParentID   string    `json:"parent_id"`
	ParentName string    `json:"parent_name,omitempty"`
	ParentPort string    `json:"parent_port"`
	Medium     string    `json:"medium"`
	State      string    `json:"state"`
	Confidence int       `json:"confidence"`
	Source     string    `json:"source"`
	FirstSeen  time.Time `json:"first_seen"`
	LastSeen   time.Time `json:"last_seen"`
}

// connectionLinkViews joins the two node names a link can point at. A missing node keeps an
// empty name; the page then says "unknown" rather than inventing one.
func connectionLinkViews(links []networkLink, deviceNames, switchNames map[string]string) []connectionLinkView {
	out := make([]connectionLinkView, 0, len(links))
	for _, l := range links {
		v := connectionLinkView{
			ChildKind: l.ChildKind, ChildID: l.ChildID, ChildPort: l.ChildPort,
			ParentKind: l.ParentKind, ParentID: l.ParentID, ParentPort: l.ParentPort,
			Medium: l.Medium, State: l.State, Confidence: l.Confidence, Source: l.Source,
			FirstSeen: l.FirstSeen, LastSeen: l.LastSeen,
		}
		if l.ChildKind == linkDevice {
			v.ChildName = deviceNames[l.ChildID]
		} else if l.ChildKind == linkSwitch {
			v.ChildName = switchNames[l.ChildID]
		}
		if l.ParentKind == linkDevice {
			v.ParentName = deviceNames[l.ParentID]
		} else if l.ParentKind == linkSwitch {
			v.ParentName = switchNames[l.ParentID]
		}
		out = append(out, v)
	}
	return out
}

func (a *app) loadLinkNames(ctx context.Context) (map[string]string, map[string]string, error) {
	devices, switches := map[string]string{}, map[string]string{}
	rows, err := a.db.Query(ctx, `SELECT id::text,name FROM devices`)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, nil, err
		}
		devices[id] = name
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = a.db.Query(ctx, `SELECT id::text,name FROM network_switches`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, nil, err
		}
		switches[id] = name
	}
	return devices, switches, rows.Err()
}

func (a *app) getNetworkLinks(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_network_links") {
		return
	}
	links, err := loadLinks(r.Context(), a.db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the connections")
		return
	}
	devices, switches, err := a.loadLinkNames(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the connections")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"links": connectionLinkViews(links, devices, switches)})
}

// connectionLinkInput is what the topology form sends. State and confidence are never accepted
// from a browser: a user edit is always a confirmed "You set this" link.
type connectionLinkInput struct {
	ChildKind  string `json:"child_kind"`
	ChildID    string `json:"child_id"`
	ChildPort  string `json:"child_port"`
	ParentKind string `json:"parent_kind"`
	ParentID   string `json:"parent_id"`
	ParentPort string `json:"parent_port"`
	Medium     string `json:"medium"`
}

// linkFromInput normalizes and validates one edit. It accepts the nodes this page can move
// (devices and switches); clients stay with the Wi-Fi and usage readers.
func linkFromInput(in connectionLinkInput, source string) (networkLink, error) {
	l := networkLink{
		ChildKind:  strings.ToLower(strings.TrimSpace(in.ChildKind)),
		ChildID:    strings.TrimSpace(in.ChildID),
		ChildPort:  strings.TrimSpace(in.ChildPort),
		ParentKind: strings.ToLower(strings.TrimSpace(in.ParentKind)),
		ParentID:   strings.TrimSpace(in.ParentID),
		ParentPort: strings.TrimSpace(in.ParentPort),
		Medium:     strings.ToLower(strings.TrimSpace(in.Medium)),
		State:      linkConfirmed,
		Source:     source,
	}
	if l.ChildKind != linkDevice && l.ChildKind != linkSwitch {
		return l, errBadLink
	}
	if l.ParentKind != linkDevice && l.ParentKind != linkSwitch && l.ParentKind != linkInternet {
		return l, errBadLink
	}
	if l.Medium == "" {
		l.Medium = mediumCable
	}
	if l.ParentKind == linkInternet {
		l.ParentID = ""
	}
	if err := l.validate(); err != nil {
		return l, err
	}
	return l, nil
}

func (a *app) putNetworkLink(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_network_link") {
		return
	}
	var in connectionLinkInput
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid connection")
		return
	}
	l, err := linkFromInput(in, linkSourceTopology)
	if err != nil {
		writeError(w, http.StatusBadRequest, "a link needs a device or switch, a parent and a cable or Wi-Fi medium")
		return
	}
	if !validUUID(l.ChildID) || (l.ParentKind != linkInternet && !validUUID(l.ParentID)) {
		writeError(w, http.StatusBadRequest, "unknown device or switch")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the connection")
		return
	}
	defer tx.Rollback(r.Context())
	childOK, childRole, err := linkNodeRole(r.Context(), tx, l.ChildKind, l.ChildID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the connection")
		return
	}
	if !childOK {
		writeError(w, http.StatusNotFound, "unknown device or switch")
		return
	}
	if childRole == "router" {
		writeError(w, http.StatusBadRequest, "the router is the top of the network; it has no uplink")
		return
	}
	if l.ParentKind != linkInternet {
		ok, _, err := linkNodeRole(r.Context(), tx, l.ParentKind, l.ParentID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not save the connection")
			return
		}
		if !ok {
			writeError(w, http.StatusNotFound, "unknown parent device or switch")
			return
		}
	}
	if err := setLink(r.Context(), tx, l, user.ID); err != nil {
		if errors.Is(err, errBadLink) {
			writeError(w, http.StatusBadRequest, "that would make a loop, or the link is not valid")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not save the connection")
		return
	}
	defer a.invalidateNetworkState()
	if err := insertAuditEvent(r.Context(), tx, user.ID, "network.link.set", "network_link", l.ChildKind+":"+l.ChildID,
		map[string]any{"child_kind": l.ChildKind, "parent_kind": l.ParentKind, "child_port": l.ChildPort,
			"parent_port": l.ParentPort, "medium": l.Medium}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the connection")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the connection")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// linkNodeRole returns whether a node exists and, for a device, its role. Switches have no role.
func linkNodeRole(ctx context.Context, tx pgx.Tx, kind, id string) (bool, string, error) {
	if kind == linkSwitch {
		var ok bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM network_switches WHERE id=$1)`, id).Scan(&ok)
		return ok, "", err
	}
	var role string
	err := tx.QueryRow(ctx, `SELECT role FROM devices WHERE id=$1`, id).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, "", nil
	}
	return err == nil, role, err
}

func (a *app) deleteNetworkLink(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "delete_network_link") {
		return
	}
	kind := strings.ToLower(r.PathValue("kind"))
	id := strings.TrimSpace(r.PathValue("id"))
	if (kind != linkDevice && kind != linkSwitch) || !validUUID(id) {
		writeError(w, http.StatusBadRequest, "unknown device or switch")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear the connection")
		return
	}
	defer tx.Rollback(r.Context())
	var had bool
	if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM network_links WHERE child_kind=$1 AND child_id=$2 AND state='confirmed')`,
		kind, id).Scan(&had); err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear the connection")
		return
	}
	if err := clearLink(r.Context(), tx, kind, id, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear the connection")
		return
	}
	defer a.invalidateNetworkState()
	if had {
		if err := insertAuditEvent(r.Context(), tx, user.ID, "network.link.clear", "network_link", kind+":"+id,
			map[string]any{"child_kind": kind}); err != nil {
			writeError(w, http.StatusInternalServerError, "could not clear the connection")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear the connection")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

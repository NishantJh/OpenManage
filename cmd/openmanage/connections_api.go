package main

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Connections fix-in-place (C4, docs/connections.md sections 3 and 6). The read endpoint is C3's
// listNetworkLinks; writes go through setLink/clearLink, the same store the wiring PUT uses, so
// the topology page owns no second copy and no second reader.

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

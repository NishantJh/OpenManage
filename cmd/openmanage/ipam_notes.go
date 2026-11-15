package main

import (
	"context"
	"net"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Notes and labels per address (plan.md Section 11, phase I4). Free text kept only in
// OpenManage: setting one never contacts or writes to a device. Everyone who can view
// addresses sees them; only administrators change them. Changes are audited with the address
// and which fields are set, never the text.

const (
	ipamLabelMax    = 60
	ipamNoteMax     = 500
	ipamNoteBodyMax = 8 * 1024
)

type ipamNoteRequest struct {
	Label string `json:"label"`
	Note  string `json:"note"`
}

// cleanNoteText trims the text and rejects control characters (newlines allowed in notes only).
func cleanNoteText(s string, max int, multiline bool) (string, bool) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max || !utf8.ValidString(s) {
		return "", false
	}
	for _, r := range s {
		if r == '\n' && multiline {
			continue
		}
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return s, true
}

// loadIPAMNotes returns label and note by canonical address.
func (a *app) loadIPAMNotes(ctx context.Context) (map[string]ipamNoteRequest, error) {
	rows, err := a.db.Query(ctx, `SELECT ip, label, note FROM ipam_notes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]ipamNoteRequest{}
	for rows.Next() {
		var ip string
		var n ipamNoteRequest
		if err := rows.Scan(&ip, &n.Label, &n.Note); err != nil {
			return nil, err
		}
		out[ip] = n
	}
	return out, rows.Err()
}

// putIPAMNote serves PUT /api/ipam/notes/{ip} (administrators). An empty label and note
// removes the entry.
func (a *app) putIPAMNote(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_i_p_a_m_note") {
		return
	}
	n, ok := ip4Uint(net.ParseIP(r.PathValue("ip")))
	if !ok || strings.Contains(r.PathValue("ip"), ":") {
		writeError(w, http.StatusBadRequest, "invalid IPv4 address")
		return
	}
	ip := uintIP(n).String()
	var in ipamNoteRequest
	if err := decodeJSONBody(w, r, ipamNoteBodyMax, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid note")
		return
	}
	label, ok1 := cleanNoteText(in.Label, ipamLabelMax, false)
	note, ok2 := cleanNoteText(in.Note, ipamNoteMax, true)
	if !ok1 || !ok2 {
		writeError(w, http.StatusBadRequest, "label up to 60 and note up to 500 characters, no control characters")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the note")
		return
	}
	defer tx.Rollback(ctx)
	action := "ipam.note.update"
	if label == "" && note == "" {
		action = "ipam.note.delete"
		_, err = tx.Exec(ctx, `DELETE FROM ipam_notes WHERE ip=$1`, ip)
	} else {
		_, err = tx.Exec(ctx, `INSERT INTO ipam_notes(ip,label,note,updated_by,updated_at) VALUES($1,$2,$3,$4::uuid,NOW())
			ON CONFLICT (ip) DO UPDATE SET label=EXCLUDED.label, note=EXCLUDED.note, updated_by=EXCLUDED.updated_by, updated_at=NOW()`,
			ip, label, note, user.ID)
	}
	if err == nil {
		err = setUserFact(ctx, tx, ufIPAMNote, ip, user.ID, label == "" && note == "")
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, action, "ipam_address", ip, map[string]any{"ip": ip, "has_label": label != "", "has_note": note != ""})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the note")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ip": ip, "label": label, "note": note})
}

// noteOnly reports whether a row exists only because of a label or note (phase I4). Such a
// row says nothing about whether the address is in use, so occupancy and conflict checks skip it.
func noteOnly(sources []string) bool {
	return len(sources) == 1 && sources[0] == ipamSourceNote
}

package main

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Manual notes per address and the audited MAC reveal (plan.md Section 11, phase I4).
//
// Notes: a short label and a free-text note for one address on one router (the DHCP host whose
// subnet contains it). They are for addresses with no device (a printer, a VM) and any listed
// address. Writing a note only touches PostgreSQL; no device is contacted. Admin and operator
// may save and delete, every role may read them through GET /api/ipam. The text is plain text,
// the browser renders it escaped, and it may hold personal data, so it is never logged and never
// copied into an audit event: the audit trail records the action, the address and the router.
//
// Reveal: an administrator can ask for the full MAC of one address-list entry. The value comes
// from the same merged view that produces the masked list (the decrypted snapshot of the DHCP
// hosts plus the in-memory lease and neighbour tables), so nothing new is stored and no device
// is contacted. The response is never cached, each reveal is audited with the masked MAC only,
// and each administrator is rate limited. The full MAC is never logged.

const (
	ipamNoteLabelMax    = 40
	ipamNoteTextMax     = 500
	ipamNotesPerRouter  = 1000
	ipamNoteBodyLimit   = 4 * 1024
	ipamRevealBodyLimit = 1024
	macRevealsPerWindow = 30
	macRevealWindow     = 10 * time.Minute
)

// macRevealLimiter allows each administrator a bounded number of reveals (in memory only).
var macRevealLimiter = newSendRateLimiter(macRevealsPerWindow, macRevealWindow)

type ipamNoteRequest struct {
	Label string `json:"label"`
	Note  string `json:"note"`
}

// cleanNoteText trims s and checks it is valid plain text of at most max characters. Control and
// format characters (which could hide or reorder text) are refused; a note may keep newlines.
func cleanNoteText(s string, max int, multiline bool) (string, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return "", false
	}
	for _, r := range s {
		if r == '\n' && multiline {
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return "", false
		}
	}
	return s, true
}

// loadIPAMNotes returns every saved note with its router's name.
func (a *app) loadIPAMNotes(ctx context.Context) ([]ipamNoteInput, error) {
	rows, err := a.db.Query(ctx, `SELECT n.device_id::text, d.name, n.ip, n.label, n.note
		FROM ipam_notes n JOIN devices d ON d.id=n.device_id ORDER BY n.ip, d.name, n.device_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ipamNoteInput
	for rows.Next() {
		var n ipamNoteInput
		if err := rows.Scan(&n.DeviceID, &n.DeviceName, &n.IP, &n.Label, &n.Note); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// canonicalIPv4 accepts only a dotted-quad IPv4 literal in its canonical spelling.
func canonicalIPv4(raw string) (string, bool) {
	ip := net.ParseIP(raw)
	if ip == nil || ip.To4() == nil || ip.To4().String() != raw {
		return "", false
	}
	return raw, true
}

// ipInNoteSubnet reports whether ip is a usable host address of one of the router's subnets.
func ipInNoteSubnet(subnets []ipamSubnet, ip string) bool {
	n, ok := ip4Uint(net.ParseIP(ip))
	if !ok {
		return false
	}
	for _, s := range subnets {
		if !s.network.Contains(uintIP(n)) {
			continue
		}
		ones, bits := s.network.Mask.Size()
		if ones >= bits-1 {
			return true // /31 and /32 have no network or broadcast address to exclude
		}
		base, _ := ip4Uint(s.network.IP)
		if n != base && n != base|^uint32(0)>>uint(ones) {
			return true
		}
	}
	return false
}

// putIPAMNote serves PUT /api/devices/{id}/ipam-notes/{ip} (admin, operator): create or replace
// the note and label of one address. {id} must be a DHCP host and the address must lie inside
// one of its subnets from the latest snapshot.
func (a *app) putIPAMNote(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin", "operator") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	ip, ipOK := canonicalIPv4(r.PathValue("ip"))
	if !validUUID(deviceID) || !ipOK {
		writeError(w, http.StatusBadRequest, "invalid router or address")
		return
	}
	var in ipamNoteRequest
	if err := decodeJSONBody(w, r, ipamNoteBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid note")
		return
	}
	label, ok1 := cleanNoteText(in.Label, ipamNoteLabelMax, false)
	note, ok2 := cleanNoteText(in.Note, ipamNoteTextMax, true)
	if !ok1 || !ok2 {
		writeError(w, http.StatusBadRequest, "the label (up to 40 characters) and note (up to 500) must be plain text without control characters")
		return
	}
	if label == "" && note == "" {
		writeError(w, http.StatusBadRequest, "enter a label or a note, or delete the note")
		return
	}
	ctx := r.Context()
	inputs, status, msg := a.loadIPAMInputs(ctx)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	var rt *ipamRouterInput
	for i := range inputs.Routers {
		if inputs.Routers[i].DeviceID == deviceID {
			rt = &inputs.Routers[i]
		}
	}
	if rt == nil {
		writeError(w, http.StatusUnprocessableEntity, "notes are kept per DHCP host; this device is not marked as the DHCP host")
		return
	}
	if rt.Cfg == nil || !ipInNoteSubnet(ipamSubnets(rt.Cfg), ip) {
		writeError(w, http.StatusUnprocessableEntity, "the address is not inside a known subnet of this router")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the note")
		return
	}
	defer tx.Rollback(ctx)
	var count int
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT COUNT(*), COALESCE(BOOL_OR(ip=$2),FALSE) FROM ipam_notes WHERE device_id=$1`, deviceID, ip).Scan(&count, &exists); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the note")
		return
	}
	if !exists && count >= ipamNotesPerRouter {
		writeError(w, http.StatusConflict, "this router already has the maximum number of notes ("+strconv.Itoa(ipamNotesPerRouter)+")")
		return
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ipam_notes(device_id,ip,label,note,updated_by) VALUES($1,$2,$3,$4,$5::uuid)
		ON CONFLICT (device_id,ip) DO UPDATE SET label=EXCLUDED.label, note=EXCLUDED.note, updated_by=EXCLUDED.updated_by, updated_at=NOW()`,
		deviceID, ip, label, note, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the note")
		return
	}
	// The audit event names the action, the address and the router only, never the text.
	if err := insertAuditEvent(ctx, tx, user.ID, "ipam.note_save", "device", deviceID, map[string]string{"ip": ip, "router": deviceID}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the note")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the note")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"device_id": deviceID, "ip": ip, "label": label, "note": note})
}

// deleteIPAMNote serves DELETE /api/devices/{id}/ipam-notes/{ip} (admin, operator).
func (a *app) deleteIPAMNote(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin", "operator") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	ip, ipOK := canonicalIPv4(r.PathValue("ip"))
	if !validUUID(deviceID) || !ipOK {
		writeError(w, http.StatusBadRequest, "invalid router or address")
		return
	}
	ctx := r.Context()
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete the note")
		return
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `DELETE FROM ipam_notes WHERE device_id=$1 AND ip=$2`, deviceID, ip)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete the note")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "no note for this address")
		return
	}
	if err := insertAuditEvent(ctx, tx, user.ID, "ipam.note_delete", "device", deviceID, map[string]string{"ip": ip, "router": deviceID}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete the note")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete the note")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type ipamRevealRequest struct {
	IP      string `json:"ip"`
	Index   int    `json:"index"`
	MACHint string `json:"mac_hint"`
}

// revealIPAMMAC serves POST /api/ipam/reveal-mac (admin only): the full MAC behind one masked
// hint of one address-list entry. The request names the address, the position of the hint and
// the masked value the caller saw; if the list has changed since, nothing is revealed (409).
// The audit event is written before the value is returned, and a failure to record it withholds
// the value. Every response, errors included, is marked no-store.
func (a *app) revealIPAMMAC(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	if !requireAnyRole(w, r, "admin") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if ok, wait := macRevealLimiter.allow(user.ID, time.Now()); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "too many MAC reveals; try again later")
		return
	}
	var in ipamRevealRequest
	if err := decodeJSONBody(w, r, ipamRevealBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	ip, ok := canonicalIPv4(in.IP)
	if !ok || in.Index < 0 {
		writeError(w, http.StatusBadRequest, "invalid address")
		return
	}
	v, ok := a.loadIPAMView(w, r)
	if !ok {
		return
	}
	var mac, router string
	for _, addr := range v.Addresses {
		if addr.IP == ip && in.Index < len(addr.fullMACs) && maskMAC(addr.fullMACs[in.Index]) == in.MACHint {
			mac, router = addr.fullMACs[in.Index], addr.NoteDeviceID
		}
	}
	if mac == "" {
		writeError(w, http.StatusConflict, "the address list has changed; refresh and try again")
		return
	}
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err == nil {
		defer tx.Rollback(ctx)
		err = insertAuditEvent(ctx, tx, user.ID, "ipam.mac_reveal", "ipam_address", ip,
			map[string]string{"ip": ip, "router": router, "mac_hint": maskMAC(mac)})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the reveal, so the MAC was not shown")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"mac": mac})
}

package main

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Managed switches (V1 extension): external switches are not discoverable, so an
// administrator records them here. The Network page matches an access point's Wiring
// uplink name against this inventory. Nothing is read from or written to a switch.

const networkSwitchBodyLimit = 8 << 10

type networkSwitch struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Address   string    `json:"address"`
	PortCount int       `json:"port_count"`
	Notes     string    `json:"notes"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

const networkSwitchColumns = `id::text, name, address, port_count, notes, created_at, updated_at`

func scanNetworkSwitch(row pgx.Row, s *networkSwitch) error {
	return row.Scan(&s.ID, &s.Name, &s.Address, &s.PortCount, &s.Notes, &s.CreatedAt, &s.UpdatedAt)
}

func validNetworkSwitchName(name string) bool {
	n := utf8.RuneCountInString(name)
	if n < 1 || n > 64 {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f || r == utf8.RuneError })
}

// validNetworkSwitchAddress accepts an optional IPv4 literal or hostname. It is
// deliberately narrow so the field cannot hold free-form text such as a credential.
func validNetworkSwitchAddress(address string) bool {
	if address == "" {
		return true
	}
	if len(address) > 253 {
		return false
	}
	if ip := net.ParseIP(address); ip != nil {
		return ip.To4() != nil
	}
	for _, label := range strings.Split(address, ".") {
		if !hostnamePattern.MatchString(label) {
			return false
		}
	}
	return true
}

func validNetworkSwitchNotes(notes string) bool {
	if utf8.RuneCountInString(notes) > 500 {
		return false
	}
	return !strings.ContainsFunc(notes, func(r rune) bool {
		return (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f || r == utf8.RuneError
	})
}

// networkSwitchValidation returns a readable problem, or "" when the fields are valid.
func networkSwitchValidation(name, address string, portCount int, notes string) string {
	if !validNetworkSwitchName(name) {
		return "the switch name must be 1-64 printable characters"
	}
	if !validNetworkSwitchAddress(address) {
		return "the address must be empty, an IPv4 address or a hostname"
	}
	if portCount < 0 || portCount > 128 {
		return "the port count must be between 0 and 128"
	}
	if !validNetworkSwitchNotes(notes) {
		return "notes must be 500 characters or fewer"
	}
	return ""
}

func (a *app) listNetworkSwitches(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_network_switches") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+networkSwitchColumns+` FROM network_switches ORDER BY lower(name), id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load switches")
		return
	}
	defer rows.Close()
	out := []networkSwitch{}
	for rows.Next() {
		var s networkSwitch
		if err := scanNetworkSwitch(rows, &s); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read switches")
			return
		}
		out = append(out, s)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read switches")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *app) createNetworkSwitch(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "create_network_switch") {
		return
	}
	var in struct {
		Name      string `json:"name"`
		Address   string `json:"address"`
		PortCount int    `json:"port_count"`
		Notes     string `json:"notes"`
	}
	if err := decodeJSONBody(w, r, networkSwitchBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid switch")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Address = strings.TrimSpace(in.Address)
	in.Notes = strings.TrimSpace(in.Notes)
	if msg := networkSwitchValidation(in.Name, in.Address, in.PortCount, in.Notes); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	actor := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create the switch")
		return
	}
	defer tx.Rollback(r.Context())
	var s networkSwitch
	err = scanNetworkSwitch(tx.QueryRow(r.Context(), `INSERT INTO network_switches(name,address,port_count,notes)
		VALUES($1,$2,$3,$4) RETURNING `+networkSwitchColumns, in.Name, in.Address, in.PortCount, in.Notes), &s)
	if err == nil {
		err = setUserFact(r.Context(), tx, ufSwitch, s.ID, actor.ID, false)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, actor.ID, "network.switch.create", "network_switch", s.ID,
			map[string]string{"name": s.Name})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create the switch")
		return
	}
	writeJSON(w, http.StatusCreated, s)
}

func (a *app) updateNetworkSwitch(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "update_network_switch") {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid switch ID")
		return
	}
	var in struct {
		Name      *string `json:"name"`
		Address   *string `json:"address"`
		PortCount *int    `json:"port_count"`
		Notes     *string `json:"notes"`
	}
	if err := decodeJSONBody(w, r, networkSwitchBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid switch")
		return
	}
	if in.Name == nil && in.Address == nil && in.PortCount == nil && in.Notes == nil {
		writeError(w, http.StatusBadRequest, "request must change at least one field")
		return
	}
	actor := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update the switch")
		return
	}
	defer tx.Rollback(r.Context())
	var before networkSwitch
	err = scanNetworkSwitch(tx.QueryRow(r.Context(), `SELECT `+networkSwitchColumns+` FROM network_switches WHERE id=$1 FOR UPDATE`, id), &before)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "switch not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update the switch")
		return
	}
	name, address, portCount, notes := before.Name, before.Address, before.PortCount, before.Notes
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
	}
	if in.Address != nil {
		address = strings.TrimSpace(*in.Address)
	}
	if in.PortCount != nil {
		portCount = *in.PortCount
	}
	if in.Notes != nil {
		notes = strings.TrimSpace(*in.Notes)
	}
	if msg := networkSwitchValidation(name, address, portCount, notes); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	var after networkSwitch
	err = scanNetworkSwitch(tx.QueryRow(r.Context(), `UPDATE network_switches
		SET name=$2, address=$3, port_count=$4, notes=$5, updated_at=NOW() WHERE id=$1 RETURNING `+networkSwitchColumns,
		id, name, address, portCount, notes), &after)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "switch not found")
		return
	}
	if err == nil {
		err = setUserFact(r.Context(), tx, ufSwitch, id, actor.ID, false)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, actor.ID, "network.switch.update", "network_switch", id,
			map[string]string{"name": after.Name})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update the switch")
		return
	}
	writeJSON(w, http.StatusOK, after)
}

func (a *app) deleteNetworkSwitch(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "delete_network_switch") {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid switch ID")
		return
	}
	actor := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the switch")
		return
	}
	defer tx.Rollback(r.Context())
	var name string
	err = tx.QueryRow(r.Context(), `DELETE FROM network_switches WHERE id=$1 RETURNING name`, id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "switch not found")
		return
	}
	if err == nil {
		err = setUserFact(r.Context(), tx, ufSwitch, id, actor.ID, true)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, actor.ID, "network.switch.delete", "network_switch", id,
			map[string]string{"name": name})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the switch")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

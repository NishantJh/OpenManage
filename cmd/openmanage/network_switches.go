package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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
	Managed   bool      `json:"managed"`
	Notes     string    `json:"notes"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// "Plugged into" comes from the switch's confirmed network link (C6). Empty kind means
	// Auto (not recorded); the other fields mirror the wiring card's uplink fields.
	UplinkKind      string `json:"uplink_kind"`
	UplinkName      string `json:"uplink_name"`
	UplinkPort      string `json:"uplink_port"`
	UplinkLocalPort string `json:"uplink_local_port"`
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

var errSwitchParentMissing = errors.New("the chosen parent is not in the list")

// fillSwitchUplink loads the switch's own confirmed link into the response fields. Inferred,
// conflict and unknown rows are the resolver's, not the user's, so they read as auto.
func fillSwitchUplink(ctx context.Context, q rowQuerier, s *networkSwitch) error {
	s.UplinkKind, s.UplinkName, s.UplinkPort, s.UplinkLocalPort = "auto", "", "", ""
	var parentKind, parentName, parentPort, childPort string
	err := q.QueryRow(ctx, `SELECT l.parent_kind, COALESCE(p.name,''), l.parent_port, l.child_port
		FROM network_links l
		LEFT JOIN network_switches p ON l.parent_kind='switch' AND p.id::text=l.parent_id
		WHERE l.child_kind='switch' AND l.child_id=$1 AND l.state='confirmed'`, s.ID).
		Scan(&parentKind, &parentName, &parentPort, &childPort)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if parentKind == linkDevice {
		s.UplinkKind = "router"
	} else if parentKind == linkSwitch {
		s.UplinkKind = "switch"
	} else {
		return nil
	}
	s.UplinkName = parentName
	s.UplinkPort = parentPort
	s.UplinkLocalPort = childPort
	return nil
}

// loadSwitchUplinks fills every switch in one query, so the list does not run a query per row.
// Only confirmed links count: a resolver row is not what the user set.
func loadSwitchUplinks(ctx context.Context, q linkQuerier, out []networkSwitch) error {
	for i := range out {
		out[i].UplinkKind, out[i].UplinkName, out[i].UplinkPort, out[i].UplinkLocalPort = "auto", "", "", ""
	}
	if len(out) == 0 {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT l.child_id, l.parent_kind, COALESCE(p.name,''), l.parent_port, l.child_port
		FROM network_links l
		LEFT JOIN network_switches p ON l.parent_kind='switch' AND p.id::text=l.parent_id
		WHERE l.child_kind='switch' AND l.state='confirmed'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	byID := map[string]networkSwitch{}
	for rows.Next() {
		var id, parentKind, parentName, parentPort, childPort string
		if err := rows.Scan(&id, &parentKind, &parentName, &parentPort, &childPort); err != nil {
			return err
		}
		s := networkSwitch{ID: id, UplinkName: parentName, UplinkPort: parentPort, UplinkLocalPort: childPort}
		if parentKind == linkDevice {
			s.UplinkKind = "router"
		} else if parentKind == linkSwitch {
			s.UplinkKind = "switch"
		} else {
			continue
		}
		byID[id] = s
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range out {
		if s, ok := byID[out[i].ID]; ok {
			out[i].UplinkKind, out[i].UplinkName, out[i].UplinkPort, out[i].UplinkLocalPort =
				s.UplinkKind, s.UplinkName, s.UplinkPort, s.UplinkLocalPort
		}
	}
	return nil
}

// networkSwitchNameTaken reports whether another switch already uses this name (case-insensitive).
// The unique index in migration 101 is the backstop for a race.
func networkSwitchNameTaken(ctx context.Context, q rowQuerier, name, excludeID string) (bool, error) {
	var taken bool
	err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM network_switches WHERE lower(name)=lower($1) AND id::text<>$2)`,
		name, excludeID).Scan(&taken)
	return taken, err
}

// networkSwitchUplinkValidation returns a readable problem, or "" when the fields are valid.
func networkSwitchUplinkValidation(kind, name, port, local string) string {
	if kind == "" {
		kind = "auto"
	}
	if kind != "auto" && kind != "router" && kind != "switch" {
		return "the switch uplink must be auto, router or switch"
	}
	if kind == "switch" && strings.TrimSpace(name) == "" {
		return "pick the switch this one is plugged into"
	}
	if len(name) > 64 || len(port) > 64 || len(local) > 64 ||
		strings.ContainsFunc(name+port+local, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "the switch name and ports must be short printable text"
	}
	return ""
}

// saveSwitchUplink writes the switch's own uplink through setLink. auto clears it. A name that
// is not in the switch list is refused, so a typo cannot create a phantom switch (C6).
func saveSwitchUplink(ctx context.Context, tx pgx.Tx, switchID, kind, name, port, local, userID string) error {
	switch kind {
	case "", "auto":
		return clearLink(ctx, tx, linkSwitch, switchID, userID)
	case "router":
		var parentID string
		err := tx.QueryRow(ctx, `SELECT id::text FROM devices WHERE role='router' ORDER BY created_at,id LIMIT 1`).Scan(&parentID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errSwitchParentMissing
		}
		if err != nil {
			return err
		}
		return setLink(ctx, tx, networkLink{ChildKind: linkSwitch, ChildID: switchID, ChildPort: local,
			ParentKind: linkDevice, ParentID: parentID, ParentPort: port, Source: linkSourceWiring}, userID)
	case "switch":
		name = strings.TrimSpace(name)
		if name == "" {
			return errSwitchParentMissing
		}
		var parentID string
		err := tx.QueryRow(ctx, `SELECT id::text FROM network_switches
			WHERE lower(name)=lower($1) AND id<>$2 ORDER BY created_at,id LIMIT 1`, name, switchID).Scan(&parentID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errSwitchParentMissing
		}
		if err != nil {
			return err
		}
		return setLink(ctx, tx, networkLink{ChildKind: linkSwitch, ChildID: switchID, ChildPort: local,
			ParentKind: linkSwitch, ParentID: parentID, ParentPort: port, Source: linkSourceWiring}, userID)
	default:
		return errBadLink
	}
}

const networkSwitchColumns = `id::text, name, address, port_count, managed, notes, created_at, updated_at`

func scanNetworkSwitch(row pgx.Row, s *networkSwitch) error {
	return row.Scan(&s.ID, &s.Name, &s.Address, &s.PortCount, &s.Managed, &s.Notes, &s.CreatedAt, &s.UpdatedAt)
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
	rows.Close()
	if err := loadSwitchUplinks(r.Context(), a.db, out); err != nil {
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
		Name            string `json:"name"`
		Address         string `json:"address"`
		PortCount       int    `json:"port_count"`
		Managed         bool   `json:"managed"`
		Notes           string `json:"notes"`
		UplinkKind      string `json:"uplink_kind"`
		UplinkName      string `json:"uplink_name"`
		UplinkPort      string `json:"uplink_port"`
		UplinkLocalPort string `json:"uplink_local_port"`
	}
	if err := decodeJSONBody(w, r, networkSwitchBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid switch")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Address = strings.TrimSpace(in.Address)
	in.Notes = strings.TrimSpace(in.Notes)
	in.UplinkKind = strings.TrimSpace(in.UplinkKind)
	in.UplinkName = strings.TrimSpace(in.UplinkName)
	in.UplinkPort = strings.TrimSpace(in.UplinkPort)
	in.UplinkLocalPort = strings.TrimSpace(in.UplinkLocalPort)
	if msg := networkSwitchValidation(in.Name, in.Address, in.PortCount, in.Notes); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := networkSwitchUplinkValidation(in.UplinkKind, in.UplinkName, in.UplinkPort, in.UplinkLocalPort); msg != "" {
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
	if taken, err := networkSwitchNameTaken(r.Context(), tx, in.Name, ""); err != nil {
		writeError(w, http.StatusInternalServerError, "could not create the switch")
		return
	} else if taken {
		writeError(w, http.StatusBadRequest, "a switch with this name already exists")
		return
	}
	var s networkSwitch
	err = scanNetworkSwitch(tx.QueryRow(r.Context(), `INSERT INTO network_switches(name,address,port_count,managed,notes)
		VALUES($1,$2,$3,$4,$5) RETURNING `+networkSwitchColumns, in.Name, in.Address, in.PortCount, in.Managed, in.Notes), &s)
	if err == nil {
		err = setUserFact(r.Context(), tx, ufSwitch, s.ID, actor.ID, false)
	}
	if err == nil {
		err = saveSwitchUplink(r.Context(), tx, s.ID, in.UplinkKind, in.UplinkName, in.UplinkPort, in.UplinkLocalPort, actor.ID)
	}
	if err == nil {
		err = fillSwitchUplink(r.Context(), tx, &s)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, actor.ID, "network.switch.create", "network_switch", s.ID,
			map[string]string{"name": s.Name, "uplink_kind": s.UplinkKind,
				"uplink_name": s.UplinkName, "uplink_port": s.UplinkPort})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusBadRequest, "a switch with this name already exists")
			return
		}
		if errors.Is(err, errSwitchParentMissing) {
			writeError(w, http.StatusBadRequest, "pick a switch from the list, or add the router first")
			return
		}
		if errors.Is(err, errBadLink) {
			writeError(w, http.StatusBadRequest, "that would not make a valid switch link")
			return
		}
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
		Name            *string `json:"name"`
		Address         *string `json:"address"`
		PortCount       *int    `json:"port_count"`
		Managed         *bool   `json:"managed"`
		Notes           *string `json:"notes"`
		UplinkKind      *string `json:"uplink_kind"`
		UplinkName      *string `json:"uplink_name"`
		UplinkPort      *string `json:"uplink_port"`
		UplinkLocalPort *string `json:"uplink_local_port"`
	}
	if err := decodeJSONBody(w, r, networkSwitchBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid switch")
		return
	}
	if in.Name == nil && in.Address == nil && in.PortCount == nil && in.Managed == nil && in.Notes == nil &&
		in.UplinkKind == nil && in.UplinkName == nil && in.UplinkPort == nil && in.UplinkLocalPort == nil {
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
	name, address, portCount, managed, notes := before.Name, before.Address, before.PortCount, before.Managed, before.Notes
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
	}
	if in.Address != nil {
		address = strings.TrimSpace(*in.Address)
	}
	if in.PortCount != nil {
		portCount = *in.PortCount
	}
	if in.Managed != nil {
		managed = *in.Managed
	}
	if in.Notes != nil {
		notes = strings.TrimSpace(*in.Notes)
	}
	if msg := networkSwitchValidation(name, address, portCount, notes); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if taken, err := networkSwitchNameTaken(r.Context(), tx, name, id); err != nil {
		writeError(w, http.StatusInternalServerError, "could not update the switch")
		return
	} else if taken {
		writeError(w, http.StatusBadRequest, "a switch with this name already exists")
		return
	}
	if err = fillSwitchUplink(r.Context(), tx, &before); err != nil {
		writeError(w, http.StatusInternalServerError, "could not update the switch")
		return
	}
	kind, uplinkName, uplinkPort, uplinkLocal := before.UplinkKind, before.UplinkName, before.UplinkPort, before.UplinkLocalPort
	uplinkChanged := in.UplinkKind != nil || in.UplinkName != nil || in.UplinkPort != nil || in.UplinkLocalPort != nil
	if in.UplinkKind != nil {
		kind = strings.TrimSpace(*in.UplinkKind)
	}
	if in.UplinkName != nil {
		uplinkName = strings.TrimSpace(*in.UplinkName)
	}
	if in.UplinkPort != nil {
		uplinkPort = strings.TrimSpace(*in.UplinkPort)
	}
	if in.UplinkLocalPort != nil {
		uplinkLocal = strings.TrimSpace(*in.UplinkLocalPort)
	}
	if msg := networkSwitchUplinkValidation(kind, uplinkName, uplinkPort, uplinkLocal); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	var after networkSwitch
	err = scanNetworkSwitch(tx.QueryRow(r.Context(), `UPDATE network_switches
		SET name=$2, address=$3, port_count=$4, managed=$5, notes=$6, updated_at=NOW() WHERE id=$1 RETURNING `+networkSwitchColumns,
		id, name, address, portCount, managed, notes), &after)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "switch not found")
		return
	}
	if err == nil {
		err = setUserFact(r.Context(), tx, ufSwitch, id, actor.ID, false)
	}
	// A notes/name/address-only edit must not touch the link: a resolver row is not the user's
	// to promote. Only the four uplink fields write it.
	if err == nil && uplinkChanged {
		err = saveSwitchUplink(r.Context(), tx, id, kind, uplinkName, uplinkPort, uplinkLocal, actor.ID)
	}
	if err == nil {
		err = fillSwitchUplink(r.Context(), tx, &after)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, actor.ID, "network.switch.update", "network_switch", id,
			map[string]string{"name": after.Name, "uplink_kind": after.UplinkKind,
				"uplink_name": after.UplinkName, "uplink_port": after.UplinkPort})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusBadRequest, "a switch with this name already exists")
			return
		}
		if errors.Is(err, errSwitchParentMissing) {
			writeError(w, http.StatusBadRequest, "pick a switch from the list, or add the router first")
			return
		}
		if errors.Is(err, errBadLink) {
			writeError(w, http.StatusBadRequest, "that would not make a valid switch link")
			return
		}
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

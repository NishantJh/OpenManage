package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// HTTP surface of the automatic conflict rule (plan.md Section 11, phase I3b). Reading the
// rules and the change list: administrators and operators. Changing a rule, undoing a change
// and re-enabling an address: administrators only. Responses carry masked MAC hints and
// addresses, never a full MAC or a hostname.

const autoBodyLimit = 2 * 1024

type autoRuleJSON struct {
	DeviceID            string  `json:"device_id"`
	Name                string  `json:"name"`
	Enabled             bool    `json:"enabled"`
	Action              string  `json:"action"`
	NotifyDestinationID *string `json:"notify_destination_id"`
	NotifyLabel         string  `json:"notify_label,omitempty"`
	// LastCheck says in plain words what the latest pass decided; empty until one ran.
	LastCheck   string     `json:"last_check,omitempty"`
	LastCheckAt *time.Time `json:"last_check_at,omitempty"`
}

type autoChangeJSON struct {
	ID         int64      `json:"id"`
	DeviceID   string     `json:"device_id"`
	DeviceName string     `json:"device_name"`
	IP         string     `json:"ip"`
	MACHint    string     `json:"mac_hint"`
	Rule       string     `json:"rule"`
	Status     string     `json:"status"`
	Detail     string     `json:"detail"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	AppliedAt  *time.Time `json:"applied_at"`
	UndoneAt   *time.Time `json:"undone_at"`
	CanUndo    bool       `json:"can_undo"`
	CanRearm   bool       `json:"can_rearm"`
}

func autoChangeView(it autoItem, deviceName string) autoChangeJSON {
	return autoChangeJSON{ID: it.ID, DeviceID: it.DeviceID, DeviceName: deviceName, IP: it.IP, MACHint: it.MACHint, Rule: it.Rule,
		Status: it.Status, Detail: it.Detail, CreatedAt: it.CreatedAt, UpdatedAt: it.UpdatedAt, AppliedAt: it.AppliedAt, UndoneAt: it.UndoneAt,
		CanUndo:  it.Status == autoStatusApplied && it.ChangeID != nil,
		CanRearm: it.Status == autoStatusUndone || it.Status == autoStatusFailed || it.Status == autoStatusRolledBack}
}

// listAutoIPAM serves GET /api/ipam/auto: every DHCP host's rule and the latest changes.
func (a *app) listAutoIPAM(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_auto_i_p_a_m") {
		return
	}
	ctx := r.Context()
	rules := []autoRuleJSON{}
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, COALESCE(r.enabled,FALSE), COALESCE(r.action,'reservation'),
		r.notify_destination_id::text, COALESCE(c.label,'')
		FROM devices d LEFT JOIN ipam_auto_rules r ON r.device_id=d.id LEFT JOIN chat_destinations c ON c.id=r.notify_destination_id
		WHERE d.dhcp_host ORDER BY d.name, d.id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the automatic rules")
		return
	}
	for rows.Next() {
		var x autoRuleJSON
		if err := rows.Scan(&x.DeviceID, &x.Name, &x.Enabled, &x.Action, &x.NotifyDestinationID, &x.NotifyLabel); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not read the automatic rules")
			return
		}
		if n, ok := a.autoNotes.get(x.DeviceID); ok && x.Enabled {
			at := n.At
			x.LastCheck, x.LastCheckAt = n.Text, &at
		}
		rules = append(rules, x)
	}
	if rows.Err() != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "could not read automatic rules")
		return
	}
	rows.Close()
	changes := []autoChangeJSON{}
	crow, err := a.db.Query(ctx, `SELECT `+autoItemColumns+`, (SELECT name FROM devices WHERE id=ipam_auto_changes.device_id)
		FROM ipam_auto_changes ORDER BY created_at DESC, id DESC LIMIT $1`, autoItemListSize)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the automatic changes")
		return
	}
	defer crow.Close()
	for crow.Next() {
		var it autoItem
		var name *string
		if err := crow.Scan(&it.ID, &it.DeviceID, &it.IP, &it.MACHint, &it.Rule, &it.Status, &it.Detail, &it.SeenCount, &it.LastSeenAt,
			&it.ChangeID, &it.UndoChangeID, &it.NotifiedFor, &it.CreatedAt, &it.UpdatedAt, &it.AppliedAt, &it.UndoneAt, &name); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read the automatic changes")
			return
		}
		n := ""
		if name != nil {
			n = *name
		}
		changes = append(changes, autoChangeView(it, n))
	}
	if crow.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read automatic changes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules, "changes": changes, "daily_cap": autoDailyCap})
}

type autoRuleRequest struct {
	Enabled             bool    `json:"enabled"`
	Action              string  `json:"action"`
	NotifyDestinationID *string `json:"notify_destination_id"`
}

// putAutoRule serves PUT /api/devices/{id}/ipam-auto-rule (administrators). The rule is off
// until saved enabled, and only on a router marked as the DHCP host.
func (a *app) putAutoRule(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_auto_rule") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in autoRuleRequest
	if err := decodeJSONBody(w, r, autoBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid rule")
		return
	}
	if in.Action == "" {
		in.Action = autoRuleReservation
	}
	if !autoActionValid(in.Action) {
		writeError(w, http.StatusBadRequest, "action must be reservation or pool_exclusion")
		return
	}
	dest := ""
	if in.NotifyDestinationID != nil && *in.NotifyDestinationID != "" {
		dest = strings.ToLower(*in.NotifyDestinationID)
		if !validUUID(dest) {
			writeError(w, http.StatusBadRequest, "invalid notification destination")
			return
		}
	}
	if in.Enabled {
		if _, err := encryptionKey(); err != nil {
			writeError(w, http.StatusServiceUnavailable, "the automatic rule needs the server encryption key to be configured")
			return
		}
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	isHost, err := a.deviceIsDHCPHost(ctx, deviceID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load device")
		return
	}
	if !isHost {
		writeError(w, http.StatusUnprocessableEntity, "the automatic rule can only be set on the router marked as the DHCP host")
		return
	}
	if dest != "" {
		var disabled bool
		err := a.db.QueryRow(ctx, `SELECT disabled FROM chat_destinations WHERE id=$1`, dest).Scan(&disabled)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "chat destination not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load the chat destination")
			return
		}
		if disabled {
			writeError(w, http.StatusConflict, "this chat destination is turned off")
			return
		}
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the rule")
		return
	}
	defer tx.Rollback(ctx)
	var was bool
	err = tx.QueryRow(ctx, `SELECT COALESCE((SELECT enabled FROM ipam_auto_rules WHERE device_id=$1), FALSE)`, deviceID).Scan(&was)
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO ipam_auto_rules(device_id,enabled,action,notify_destination_id,updated_by,updated_at)
			VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5::uuid,NOW())
			ON CONFLICT (device_id) DO UPDATE SET enabled=EXCLUDED.enabled, action=EXCLUDED.action,
				notify_destination_id=EXCLUDED.notify_destination_id, updated_by=EXCLUDED.updated_by, updated_at=NOW()`,
			deviceID, in.Enabled, in.Action, dest, user.ID)
	}
	if err == nil {
		err = setUserFact(ctx, tx, ufIPAMRule, "auto:"+deviceID, user.ID, false)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "ipam.auto_rule.update", "device", deviceID, map[string]any{
			"enabled": in.Enabled, "was_enabled": was, "action": in.Action, "notify_destination_id": nilIfEmpty(dest)})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the rule")
		return
	}
	var dp *string
	if dest != "" {
		dp = &dest
	}
	writeJSON(w, http.StatusOK, autoRuleJSON{DeviceID: deviceID, Enabled: in.Enabled, Action: in.Action, NotifyDestinationID: dp})
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// undoPlanFor derives the plan that reverses an applied automatic change.
func undoPlanFor(st reservationStored, sec reservationSecret) (reservationPlan, bool) {
	switch st.Op {
	case reservationOpAdd:
		if sec.New == nil {
			return reservationPlan{}, false
		}
		old := *sec.New
		return reservationPlan{Op: reservationOpRemove, Section: st.Section, Old: &old}, true
	case reservationOpRemove:
		// The stale-reservation rule removed it: put the reservation back as it was.
		if sec.Old == nil {
			return reservationPlan{}, false
		}
		nu := *sec.Old
		return reservationPlan{Op: reservationOpAdd, Section: st.Section, New: &nu}, true
	case reservationOpPool:
		if st.Pool == nil {
			return reservationPlan{}, false
		}
		p := *st.Pool
		p.Old, p.New = p.New, p.Old
		return reservationPlan{Op: reservationOpPool, Section: p.Section, Pool: &p,
			Warnings: []string{"This restores the DHCP pool to what it was before the automatic change."}}, true
	}
	return reservationPlan{}, false
}

type autoUndoRequest struct {
	AcknowledgeClientImpact bool `json:"acknowledge_client_impact"`
}

func parseAutoID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid change ID")
		return 0, false
	}
	return id, true
}

func (a *app) loadAutoItem(ctx context.Context, id int64) (autoItem, string, error) {
	var it autoItem
	var name string
	err := a.db.QueryRow(ctx, `SELECT `+autoItemColumns+`, (SELECT name FROM devices WHERE id=ipam_auto_changes.device_id)
		FROM ipam_auto_changes WHERE id=$1`, id).Scan(&it.ID, &it.DeviceID, &it.IP, &it.MACHint, &it.Rule, &it.Status, &it.Detail, &it.SeenCount,
		&it.LastSeenAt, &it.ChangeID, &it.UndoChangeID, &it.NotifiedFor, &it.CreatedAt, &it.UpdatedAt, &it.AppliedAt, &it.UndoneAt, &name)
	return it, name, err
}

// undoAutoChange serves POST /api/ipam/auto-changes/{id}/undo (administrators). The undo is a
// normal I3 change that reverses the automatic one: removing the reservation it added, restoring
// the DHCP pool values, or re-adding a reservation the stale rule removed. It is refused when
// the router no longer matches what the automatic change left behind.
func (a *app) undoAutoChange(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "undo_auto_change") {
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	id, ok := parseAutoID(w, r)
	if !ok {
		return
	}
	var in autoUndoRequest
	if r.ContentLength != 0 {
		if err := decodeJSONBody(w, r, autoBodyLimit, &in); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "reservation changes are disabled: server encryption key is not configured")
		return
	}
	ctx := r.Context()
	it, name, err := a.loadAutoItem(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "automatic change not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the automatic change")
		return
	}
	if it.Status != autoStatusApplied || it.ChangeID == nil {
		writeError(w, http.StatusConflict, "only an applied automatic change can be undone")
		return
	}
	var fwd dhcpReservationRecord
	st, sec, err := scanReservationRecord(a.db.QueryRow(ctx, `SELECT `+reservationColumns+` FROM config_changes
		WHERE id=$1 AND status='applied' AND reservation_change IS NOT NULL`, *it.ChangeID), key, &fwd)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusConflict, "the original change record is no longer available, so it cannot be undone automatically")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the original change")
		return
	}
	plan, ok := undoPlanFor(st, sec)
	if !ok {
		writeError(w, http.StatusConflict, "this change cannot be undone automatically")
		return
	}
	if plan.Op == reservationOpRemove || plan.Op == reservationOpAdd {
		var obs *ipamObservation
		if o, have := a.ipamObs.get(it.DeviceID); have {
			obs = &o
		}
		plan.ClientImpact = clientImpactForRole(plan.Op, plan.Old, plan.New, obs, user.Role)
		if len(plan.ClientImpact) > 0 && !in.AcknowledgeClientImpact {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":         "this undo can move a connected device to a new address; acknowledge it to continue",
				"code":          reservationAckCode,
				"client_impact": plan.ClientImpact,
			})
			return
		}
	}
	digest := ""
	if plan.Op == reservationOpAdd {
		// Putting a removed reservation back is an add: it is checked against the live list.
		d, msg := a.liveHostListDigest(ctx, key, it.DeviceID)
		if msg != "" {
			writeError(w, http.StatusBadGateway, msg)
			return
		}
		digest = d
	}
	if _, ok := a.autoUpdate(ctx, id, []string{autoStatusApplied}, autoStatusUndoing, "undoing", "", "", ""); !ok {
		writeError(w, http.StatusConflict, "this change is already being undone")
		return
	}
	extra := map[string]any{"automatic": false, "undo_of_auto_item": id}
	rec, outcome, detail, status, msg := a.execReservationPlan(ctx, key, it.DeviceID, user.ID, plan, digest, in.AcknowledgeClientImpact, extra)
	if outcome == "" {
		// Never started: nothing was staged, so the item stays applied.
		_, _ = a.autoUpdate(ctx, id, []string{autoStatusUndoing}, autoStatusApplied, it.Detail, "", "", "")
		writeError(w, status, msg)
		return
	}
	var out autoItem
	if outcome == "applied" {
		out, ok = a.autoUpdate(ctx, id, []string{autoStatusUndoing}, autoStatusUndone, "undone: "+detail, "ipam.auto.undone", user.ID,
			"undo_change_id=$5, undone_at=NOW(), undone_by=$6::uuid", rec.ID, user.ID)
	} else {
		out, ok = a.autoUpdate(ctx, id, []string{autoStatusUndoing}, autoStatusApplied, "The undo did not complete ("+outcome+"): "+detail, "ipam.auto.undo_failed", user.ID,
			"undo_change_id=$5", rec.ID)
	}
	if !ok {
		writeError(w, http.StatusInternalServerError, "the undo finished as "+outcome+" but could not be recorded")
		return
	}
	if status != 0 {
		writeError(w, status, msg) // the item is settled; only the change record is incomplete
		return
	}
	writeJSON(w, http.StatusOK, autoChangeView(out, name))
}

// rearmAutoChange serves POST /api/ipam/auto-changes/{id}/rearm (administrators): it forgets
// an undone, failed or rolled-back item so the rule may act on that address again.
func (a *app) rearmAutoChange(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "rearm_auto_change") {
		return
	}
	id, ok := parseAutoID(w, r)
	if !ok {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not re-enable the address")
		return
	}
	defer tx.Rollback(ctx)
	var it autoItem
	err = scanAutoItem(tx.QueryRow(ctx, `UPDATE ipam_auto_changes SET status='confirming', seen_count=0, last_seen_at=NULL, notified_for='', updated_at=NOW(),
		detail='re-enabled by an administrator' WHERE id=$1 AND status IN ('undone','failed','rolled_back')
		RETURNING `+autoItemColumns, id), &it)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusConflict, "only an undone, failed or rolled back change can be re-enabled")
		return
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "ipam.auto.rearmed", "device", it.DeviceID, map[string]any{
			"item_id": it.ID, "ip": it.IP, "mac_hint": it.MACHint, "rule": it.Rule, "previous_status": it.Status})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not re-enable the address")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rearmed": true})
}

// liveHostListDigest reads the router's reservations and returns their digest, which an add
// plan is checked against when it runs.
func (a *app) liveHostListDigest(ctx context.Context, key []byte, deviceID string) (string, string) {
	deps, msg := a.reservationDepsFor(ctx, deviceID, "")
	if msg != "" {
		return "", msg
	}
	session, err := deps.open()
	if err != nil {
		return "", "could not open a verified SSH session to the device"
	}
	defer session.Close()
	hosts, err := readDHCPHosts(session)
	if err != nil {
		return "", "could not read the current reservations"
	}
	return dhcpHostListDigest(key, hosts), ""
}

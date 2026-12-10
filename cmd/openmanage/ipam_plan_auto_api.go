package main

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// HTTP surface of address-plan Auto mode (plan.md Section 11, phase I5). Reading the settings
// and the change list: administrators and operators. Changing the setting: administrators
// only, on the router marked as the DHCP host. Responses carry addresses and masked MAC hints,
// never a full MAC or a hostname.

const planAutoListSize = 100

type planAutoRuleJSON struct {
	DeviceID            string  `json:"device_id"`
	Name                string  `json:"name"`
	Enabled             bool    `json:"enabled"`
	NotifyDestinationID *string `json:"notify_destination_id"`
	NotifyLabel         string  `json:"notify_label,omitempty"`
}

type planAutoChangeJSON struct {
	ID         int64     `json:"id"`
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	IP         string    `json:"ip"`
	MACHint    string    `json:"mac_hint"`
	Role       string    `json:"role"`
	Status     string    `json:"status"`
	Detail     string    `json:"detail"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	CanUndo    bool      `json:"can_undo"` // Undo is the normal reservation-history Undo, offered there
}

// listPlanAuto serves GET /api/ipam/plan/auto: every DHCP host's Auto setting and the latest
// automatic changes.
func (a *app) listPlanAuto(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_plan_auto") {
		return
	}
	ctx := r.Context()
	rules := []planAutoRuleJSON{}
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, COALESCE(p.enabled,FALSE),
		p.notify_destination_id::text, COALESCE(c.label,'')
		FROM devices d
		LEFT JOIN ipam_plan_auto p ON p.device_id=d.id
		LEFT JOIN chat_destinations c ON c.id=p.notify_destination_id
		WHERE d.dhcp_host ORDER BY d.name, d.id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the automatic address plan")
		return
	}
	for rows.Next() {
		var x planAutoRuleJSON
		if err := rows.Scan(&x.DeviceID, &x.Name, &x.Enabled, &x.NotifyDestinationID, &x.NotifyLabel); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not read the automatic address plan")
			return
		}
		rules = append(rules, x)
	}
	if rows.Err() != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "could not read automatic rules")
		return
	}
	rows.Close()
	changes := []planAutoChangeJSON{}
	crow, err := a.db.Query(ctx, `SELECT ch.id, ch.device_id::text, d.name, ch.ip, ch.mac_hint, ch.role, ch.status,
		ch.detail, ch.created_at, ch.updated_at
		FROM ipam_plan_auto_changes ch JOIN devices d ON d.id=ch.device_id
		ORDER BY ch.created_at DESC, ch.id DESC LIMIT $1`, planAutoListSize)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the automatic address plan changes")
		return
	}
	defer crow.Close()
	for crow.Next() {
		var x planAutoChangeJSON
		if err := crow.Scan(&x.ID, &x.DeviceID, &x.DeviceName, &x.IP, &x.MACHint, &x.Role, &x.Status,
			&x.Detail, &x.CreatedAt, &x.UpdatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read the automatic address plan changes")
			return
		}
		x.CanUndo = x.Status == "applied"
		changes = append(changes, x)
	}
	if crow.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read automatic changes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules, "changes": changes, "daily_cap": autoDailyCap})
}

type planAutoRequest struct {
	Enabled             bool    `json:"enabled"`
	NotifyDestinationID *string `json:"notify_destination_id"`
}

// putPlanAuto serves PUT /api/devices/{id}/ipam-plan/auto (administrators). Auto mode only
// confirms a tagged client's current address, so it cannot move a connected device.
func (a *app) putPlanAuto(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_plan_auto") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in planAutoRequest
	if err := decodeJSONBody(w, r, planAutoBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid setting")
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
			writeError(w, http.StatusServiceUnavailable, "automatic reservations need the server encryption key to be configured")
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
		writeError(w, http.StatusUnprocessableEntity, "automatic reservations can only be set on the router marked as the DHCP host")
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
		writeError(w, http.StatusInternalServerError, "could not save the setting")
		return
	}
	defer tx.Rollback(ctx)
	var was bool
	err = tx.QueryRow(ctx, `SELECT COALESCE((SELECT enabled FROM ipam_plan_auto WHERE device_id=$1), FALSE)`, deviceID).Scan(&was)
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO ipam_plan_auto(device_id,enabled,notify_destination_id,updated_by,updated_at)
			VALUES($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,NOW())
			ON CONFLICT (device_id) DO UPDATE SET enabled=EXCLUDED.enabled,
				notify_destination_id=EXCLUDED.notify_destination_id, updated_by=EXCLUDED.updated_by, updated_at=NOW()`,
			deviceID, in.Enabled, dest, user.ID)
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "ipam.plan.auto_set", "device", deviceID, map[string]any{
			"enabled": in.Enabled, "was_enabled": was, "notify_destination_id": nilIfEmpty(dest)})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the setting")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// forgetPlanAutoChange serves DELETE /api/ipam/plan/auto-changes/{id} (administrators). A failed
// or rolled-back item is the no-retry memory; deleting it lets the rule try that device again.
// Applied items are not deletable: undo the reservation first, then decide.
func (a *app) forgetPlanAutoChange(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "forget_plan_auto_change") {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid change ID")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not forget the change")
		return
	}
	defer tx.Rollback(ctx)
	var deviceID, ip, role, status string
	err = tx.QueryRow(ctx, `DELETE FROM ipam_plan_auto_changes WHERE id=$1 AND status IN ('failed','rolled_back')
		RETURNING device_id::text, ip, role, status`, id).Scan(&deviceID, &ip, &role, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusConflict, "this change is applied or in flight; undo or wait for it first")
		return
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "ipam.plan.auto_forget", "device", deviceID, map[string]any{
			"item_id": id, "ip": ip, "role": role, "status": status})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not forget the change")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

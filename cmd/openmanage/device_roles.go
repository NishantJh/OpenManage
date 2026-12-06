package main

import (
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

func validDeviceRole(role string) bool { return role == "access_point" || role == "router" }

// setWifiAbsent serves PUT /api/devices/{id}/wifi-absent (administrators). It records that a
// device deliberately has no Wi-Fi radios, so the roaming check and the Wi-Fi poll warnings
// skip it. The acknowledgement can be undone with the same endpoint.
func (a *app) setWifiAbsent(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "set_wifi_absent") {
		return
	}
	id := strings.ToLower(r.PathValue("id"))
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		Absent bool `json:"absent"`
	}
	if err := decodeJSONBody(w, r, 256, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the setting")
		return
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE devices SET wifi_absent=$2 WHERE id=$1`, id, in.Absent)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the setting")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err = setUserFact(ctx, tx, ufDeviceClaim, id, user.ID, false); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the setting")
		return
	}
	defer a.invalidateNetworkState()
	if err = insertAuditEvent(ctx, tx, user.ID, "device.wifi_absent", "device", id, map[string]any{"absent": in.Absent}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the setting")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the setting")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// updateDeviceRole sets what an enrolled device is for. It changes only how OpenManage
// reads names for Wi-Fi clients; nothing is written to the device itself.
func (a *app) updateDeviceRole(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "update_device_role") {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		Role     *string `json:"role"`
		DHCPHost *bool   `json:"dhcp_host"`
		Name     *string `json:"name"`
	}
	if err := decodeJSONBody(w, r, deviceBodyLimit, &in); err != nil || (in.Role == nil && in.DHCPHost == nil && in.Name == nil) {
		writeError(w, http.StatusBadRequest, "request must set role, dhcp_host or name")
		return
	}
	if in.Role != nil && !validDeviceRole(*in.Role) {
		writeError(w, http.StatusBadRequest, "role must be access_point or router")
		return
	}
	// The display name is OpenManage's own record; it never touches the device.
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || utf8.RuneCountInString(n) > 128 || strings.ContainsFunc(n, unicode.IsControl) {
			writeError(w, http.StatusBadRequest, "the name must be 1 to 128 characters with no control characters")
			return
		}
		in.Name = &n
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update device")
		return
	}
	defer tx.Rollback(r.Context())
	var oldName string
	if err = tx.QueryRow(r.Context(), `SELECT name FROM devices WHERE id=$1 FOR UPDATE`, id).Scan(&oldName); err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	var d device
	err = tx.QueryRow(r.Context(), `UPDATE devices SET role=COALESCE($2,role), dhcp_host=COALESCE($3,dhcp_host), name=COALESCE($4,name) WHERE id=$1
		RETURNING `+deviceColumns, id, in.Role, in.DHCPHost, in.Name).
		Scan(&d.ID, &d.Name, &d.Address, &d.Model, &d.Firmware, &d.Status, &d.LastSeenAt, &d.CreatedAt, &d.ConfigDrift, &d.Role, &d.DHCPHost, &d.HasKey, &d.WifiAbsent)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err = setUserFact(r.Context(), tx, ufDeviceClaim, id, user.ID, false); err != nil {
		writeError(w, http.StatusInternalServerError, "could not update device")
		return
	}
	defer a.invalidateNetworkState()
	action, details := "device.update_role", map[string]any{"role": d.Role, "dhcp_host": d.DHCPHost, "name": d.Name}
	if in.Name != nil && in.Role == nil && in.DHCPHost == nil {
		// A rename is its own event so the Activity list can say so in plain words.
		action, details = "device.rename", map[string]any{"name": d.Name, "old_name": oldName}
	}
	if err = insertAuditEvent(r.Context(), tx, user.ID, action, "device", d.ID, details); err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update device and record audit event")
		return
	}
	d.Enrollable = isPrivateDeviceIP(d.Address)
	writeJSON(w, http.StatusOK, d)
}

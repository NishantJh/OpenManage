package main

import (
	"context"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

// vlan2AvahiPackage is the only package this route installs. The name is a constant,
// never from the browser. avahi-nodbus-daemon needs no D-Bus, which the full build
// requires and some releases fail to start.
const vlan2AvahiPackage = "avahi-nodbus-daemon"

var opVLAN2AvahiInstall = packageOperation("vlan2_avahi_install", "Install avahi-nodbus-daemon",
	`(opkg update >/dev/null 2>&1; opkg install `+vlan2AvahiPackage+` 2>&1) || (apk update >/dev/null 2>&1; apk add `+vlan2AvahiPackage+` 2>&1)`,
	packageInstallTTL)

// installVLAN2Avahi serves POST /api/network/vlan2/mdns/install-avahi. The administrator
// types the device name; only the router that carries the applied VLAN run is accepted.
func (a *app) installVLAN2Avahi(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "install_vlan2_avahi") || !requireOperationRoles(w, r, []operation{opVLAN2AvahiInstall}) {
		return
	}
	var in struct {
		RouterRunID int64  `json:"router_run_id"`
		ConfirmName string `json:"confirm_name"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid install request")
		return
	}
	var deviceID string
	err := a.db.QueryRow(r.Context(), `SELECT router_device_id FROM vlan_apply_runs WHERE id=$1 AND status='applied'`, in.RouterRunID).Scan(&deviceID)
	if err == pgx.ErrNoRows {
		writeError(w, http.StatusConflict, "apply the router VLAN first")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the router apply")
		return
	}
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	if strings.TrimSpace(in.ConfirmName) != target.Name {
		writeError(w, http.StatusBadRequest, "type the device name to confirm the install")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check the device")
		return
	}
	why, err := claimDevice(r.Context(), tx, deviceID, nil)
	_ = tx.Rollback(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check the device")
		return
	}
	if why != "" {
		writeError(w, http.StatusConflict, why)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), packageJobTimeout)
	defer cancel()
	session, err := openDeviceSession(ctx, target, packageInstallTTL)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to the device")
		return
	}
	defer session.Close()
	if res := session.runWriteFixed(opVLAN2AvahiInstall); res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "avahi could not be installed: "+res.Error)
		return
	}
	state, err := a.readAvahiState(ctx, deviceID)
	if err != nil || state.Status == avahiStatusMissing {
		writeError(w, http.StatusBadGateway, "the install finished but avahi was not found on the device")
		return
	}
	user := currentUser(r)
	if tx, err := a.db.Begin(ctx); err == nil {
		_ = insertAuditEvent(ctx, tx, user.ID, "device.avahi.install", "device", deviceID, map[string]any{"package": vlan2AvahiPackage})
		_ = tx.Commit(ctx)
	}
	writeJSON(w, http.StatusOK, map[string]any{"installed": true})
}

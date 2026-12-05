package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	hostKeyChangedCode = "host_key_changed"
	hostKeyChangedText = "This device now shows a different SSH identity than the one OpenManage saved. That happens after a reflash, a factory reset or a new install. If you did not do that, do not accept it."
	hostKeyTimeout     = 15 * time.Second
)

type hostKeyStatus struct {
	Pinned   string `json:"pinned"`
	Observed string `json:"observed"`
	Changed  bool   `json:"changed"`
}

// loadHostKeyTarget loads the device's saved credential and fingerprint. It writes the
// error answer itself and reports whether the caller can go on.
func (a *app) loadHostKeyTarget(w http.ResponseWriter, ctx context.Context, id string) (deviceTarget, bool) {
	target, err := a.loadDeviceTarget(ctx, id)
	switch {
	case err == nil:
		return target, true
	case errors.Is(err, errTargetNotFound):
		writeError(w, http.StatusNotFound, "device not found")
	case errors.Is(err, errTargetNotPrivate):
		writeError(w, http.StatusUnprocessableEntity, "only private IP addresses are permitted")
	case errors.Is(err, errTargetNotEnrolled):
		writeError(w, http.StatusConflict, "device must be enrolled first")
	case errors.Is(err, errTargetKeyUnavailable):
		writeError(w, http.StatusServiceUnavailable, "SSH operations are disabled: server encryption key is not configured")
	default:
		writeError(w, http.StatusInternalServerError, "could not load device")
	}
	return target, false
}

// checkDeviceHostKey reads the key the device shows now, without logging in, and
// compares it to the saved one. It changes nothing.
func (a *app) checkDeviceHostKey(w http.ResponseWriter, r *http.Request) {
	if !validUUID(r.PathValue("id")) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !require(w, r, "accept_host_key") {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), hostKeyTimeout)
	defer cancel()
	target, ok := a.loadHostKeyTarget(w, ctx, r.PathValue("id"))
	if !ok {
		return
	}
	observed, _, err := probeHostKey(ctx, net.JoinHostPort(target.Address, "22"))
	if err != nil {
		writeErrorCode(w, http.StatusBadGateway, enrollCodeUnreachable, "Could not read the SSH identity from the device")
		return
	}
	writeJSON(w, http.StatusOK, hostKeyStatus{Pinned: target.Fingerprint, Observed: observed, Changed: observed != target.Fingerprint})
}

type acceptHostKeyRequest struct {
	Fingerprint   string `json:"fingerprint"`
	AdminPassword string `json:"admin_password"`
}

// acceptDeviceHostKey replaces the saved fingerprint with the one the administrator
// was shown, after the administrator's password is re-checked and the saved login key
// is proven on the device with that new fingerprint. A key that moved again since the
// dialog was shown is refused.
func (a *app) acceptDeviceHostKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !require(w, r, "accept_host_key") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var req acceptHostKeyRequest
	if err := decodeJSONBody(w, r, enrollmentBodyLimit, &req); err != nil || len(req.Fingerprint) < 8 || len(req.Fingerprint) > 100 {
		writeErrorCode(w, http.StatusBadRequest, enrollCodeInvalidRequest, "Invalid request")
		return
	}
	if !a.verifyUserPassword(w, r, user.ID, req.AdminPassword, "your password is incorrect") {
		return
	}
	req.AdminPassword = ""

	ctx, cancel := context.WithTimeout(r.Context(), 2*hostKeyTimeout)
	defer cancel()
	target, ok := a.loadHostKeyTarget(w, ctx, id)
	if !ok {
		return
	}
	hostPort := net.JoinHostPort(target.Address, "22")
	observed, _, err := probeHostKey(ctx, hostPort)
	if err != nil {
		writeErrorCode(w, http.StatusBadGateway, enrollCodeUnreachable, "Could not read the SSH identity from the device")
		return
	}
	if observed != req.Fingerprint {
		writeErrorCode(w, http.StatusConflict, "host_key_moved", "The device shows a different identity than the one you were shown. Check it again.")
		return
	}
	if observed == target.Fingerprint {
		writeJSON(w, http.StatusOK, hostKeyStatus{Pinned: observed, Observed: observed})
		return
	}
	if _, err := verifyDeviceSSH(ctx, hostPort, target.Username, target.signer, observed); err != nil {
		if errors.Is(err, errHostKeyMismatch) {
			writeErrorCode(w, http.StatusConflict, "host_key_moved", "The device shows a different identity than the one you were shown. Check it again.")
			return
		}
		status, code, message := classifyEnrollmentSSHError(err)
		if code == enrollCodeAuthFailed || code == enrollCodeKeyNotVerified {
			message = "The device does not accept OpenManage's saved login key any more (a reflash removes it). Connect the device again."
			code = "login_key_rejected"
		}
		writeErrorCode(w, status, code, message)
		return
	}
	details, _ := json.Marshal(map[string]string{"old_fingerprint": target.Fingerprint, "new_fingerprint": observed})
	tx, err := a.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the new key")
		return
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE device_credentials SET host_key_fingerprint=$2, updated_at=NOW() WHERE device_id=$1 AND host_key_fingerprint=$3`, id, observed, target.Fingerprint)
	if err == nil && tag.RowsAffected() == 0 {
		writeErrorCode(w, http.StatusConflict, "host_key_moved", "The saved key changed while you were looking. Check it again.")
		return
	}
	if err == nil {
		_, err = tx.Exec(ctx, "INSERT INTO audit_events(user_id,action,resource_type,resource_id,details) VALUES($1,$2,$3,$4,$5)",
			user.ID, "device.host_key_accepted", "device", id, string(details))
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the new key")
		return
	}
	writeJSON(w, http.StatusOK, hostKeyStatus{Pinned: observed, Observed: observed})
}

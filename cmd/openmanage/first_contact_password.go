package main

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// L8: a factory-fresh device has no root password. After adopt the wizard offers to set one.
// POST /api/first-contact/root-password {device_id, set}: without set it only reports whether
// root has a password; with set it generates one, writes it through the fixed passwd operation,
// reads back that root now has one and returns it once. It never overwrites an existing
// password, and the value is never stored, logged or audited.
func (a *app) firstContactRootPasswordHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "first_contact_root_password") {
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	var in struct {
		DeviceID string `json:"device_id"`
		Set      bool   `json:"set"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil || !validUUID(in.DeviceID) {
		writeError(w, http.StatusBadRequest, "device_id is required")
		return
	}
	ctx := r.Context()
	target, err := a.loadDeviceTarget(ctx, in.DeviceID)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found or not reachable")
		return
	}
	session, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not reach the device")
		return
	}
	defer session.Close()
	res := session.run(opRootPasswordState)
	if res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "could not read the device password state")
		return
	}
	isSet := strings.Contains(res.Output, "root_password_set=yes")
	if !in.Set || isSet {
		writeJSON(w, http.StatusOK, map[string]any{"password_set": isSet, "password_file_damaged": passwordFileDamaged(res.Output)})
		return
	}
	password, err := generateDevicePassword()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not make a password")
		return
	}
	if res := session.runWriteRaw(opSetRootPassword, []byte(password)); res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "the device did not accept the password")
		return
	}
	// The write succeeded, so the password is returned even if the read-back fails: a retry
	// would see a password set and could never show this one again.
	warning := ""
	if res := session.run(opRootPasswordState); res.Status != "ok" || !strings.Contains(res.Output, "root_password_set=yes") {
		warning = "OpenManage could not confirm the password. Save it, then try signing in to the device web page with it."
	}
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	a.fcAudit(actx, user.ID, "first_contact.root_password", "device", in.DeviceID, map[string]any{})
	out := map[string]any{"password_set": true, "password": password}
	if warning != "" {
		out["warning"] = warning
	}
	writeJSON(w, http.StatusOK, out)
}

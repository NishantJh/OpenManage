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

// S6c: showing and sending the QR for one personal guest pass. The key is opened only in
// memory, appears only inside the image and the optional caption, and is never audited,
// logged or listed.

// loadGuestPassAP reads an active pass key and the guest network it belongs to. The returned
// guestAP carries the pass key as its passphrase so the existing QR builder can use it.
func (a *app) loadGuestPassAP(ctx context.Context, deviceID, keyID string) (guestAP, time.Time, int, string) {
	var ssid, section string
	var ciphertext []byte
	var expires time.Time
	var removed *time.Time
	err := a.db.QueryRow(ctx, `SELECT ssid, section, key_ciphertext, expires_at, removed_at
		FROM guest_pass_keys WHERE id=$1 AND device_id=$2`, keyID, deviceID).
		Scan(&ssid, &section, &ciphertext, &expires, &removed)
	if errors.Is(err, pgx.ErrNoRows) {
		return guestAP{}, time.Time{}, http.StatusNotFound, "guest pass not found"
	}
	if err != nil {
		return guestAP{}, time.Time{}, http.StatusInternalServerError, "could not read the guest pass"
	}
	if guestPassKeyStatus(expires, removed, time.Now()) != "active" {
		return guestAP{}, time.Time{}, http.StatusGone, "this guest pass is no longer active"
	}
	key, err := openGuestPassKey(keyID, ciphertext)
	if err != nil {
		return guestAP{}, time.Time{}, http.StatusInternalServerError, "could not open the guest pass"
	}
	aps, _, _, err := a.latestGuestAPs(ctx, deviceID)
	if err != nil {
		return guestAP{}, time.Time{}, http.StatusInternalServerError, "could not load the stored configuration"
	}
	var ap guestAP
	found := false
	for i := range aps {
		if aps[i].Section == section {
			ap, found = aps[i], true
			break
		}
	}
	if !found {
		return guestAP{}, time.Time{}, http.StatusNotFound, "guest network not found in the latest snapshot"
	}
	if !ap.QRSupported {
		return guestAP{}, time.Time{}, http.StatusUnprocessableEntity, ap.Reason
	}
	ap.passphrase = key
	if ap.SSID == "" {
		ap.SSID = ssid
	}
	return ap, expires, 0, ""
}

// guestPassQR serves GET /api/devices/{id}/guest-pass-keys/{key}/qr.svg.
func (a *app) guestPassQR(w http.ResponseWriter, r *http.Request) {
	if !guestPassKeysEnabled() {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if !requireAnyRole(w, r, "admin", "operator") {
		return
	}
	deviceID, keyID := strings.ToLower(r.PathValue("id")), strings.ToLower(r.PathValue("key"))
	if !validUUID(deviceID) || !validUUID(keyID) {
		writeError(w, http.StatusBadRequest, "invalid ID")
		return
	}
	ap, _, status, msg := a.loadGuestPassAP(r.Context(), deviceID, keyID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	payload, err := guestWifiPayload(ap)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "a QR code cannot be made for this network")
		return
	}
	svg, err := guestQRSVG(payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not generate the QR code")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if err := a.auditGuestPassQR(r.Context(), user.ID, deviceID, keyID, &ap, "guest_pass.qr_fetch", nil); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the QR fetch in the audit log")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("Content-Length", strconv.Itoa(len(svg)))
	// Serves a server-generated SVG QR code, no user markup.
	// nosemgrep
	_, _ = w.Write(svg)
}

// sendGuestPassQR serves POST /api/devices/{id}/guest-pass-keys/{key}/send.
func (a *app) sendGuestPassQR(w http.ResponseWriter, r *http.Request) {
	if !guestPassKeysEnabled() {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if !requireAnyRole(w, r, "admin", "operator") {
		return
	}
	deviceID, keyID := strings.ToLower(r.PathValue("id")), strings.ToLower(r.PathValue("key"))
	if !validUUID(deviceID) || !validUUID(keyID) {
		writeError(w, http.StatusBadRequest, "invalid ID")
		return
	}
	var in guestSendRequest
	if err := decodeJSONBody(w, r, chatBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	in.DestinationID = strings.ToLower(in.DestinationID)
	if !validUUID(in.DestinationID) {
		writeError(w, http.StatusBadRequest, "choose a chat destination")
		return
	}
	if in.ConfirmLeaves == nil || !*in.ConfirmLeaves {
		writeError(w, http.StatusBadRequest, "confirm that the Wi-Fi password leaves your network before sending")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if ok, wait := chatSends.allow(user.ID, time.Now()); !ok {
		secs := int((wait + time.Second - 1) / time.Second)
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeError(w, http.StatusTooManyRequests, "too many chat sends; try again later")
		return
	}

	ap, expires, status, msg := a.loadGuestPassAP(r.Context(), deviceID, keyID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	payload, err := guestWifiPayload(ap)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "a QR code cannot be made for this network")
		return
	}
	img, err := guestQRPNG(payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not generate the QR code")
		return
	}
	kind, label, secret, status, msg := a.chatSecretForSend(r.Context(), in.DestinationID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	includeText := in.IncludePassphrase && ap.wifiType == "WPA"
	caption := guestPassChatCaption(ap, expires, includeText)
	ctx, cancel := context.WithTimeout(r.Context(), chatSendTimeout+5*time.Second)
	defer cancel()
	sendErr := sendToChat(ctx, newChatClient(), kind, secret, caption, img)

	result := "sent"
	if sendErr != nil {
		result = "failed"
	}
	if err := a.auditGuestPassQR(r.Context(), user.ID, deviceID, keyID, &ap, "guest_pass.qr_sent",
		map[string]any{"destination_id": in.DestinationID, "kind": kind, "label": label,
			"passphrase_text_included": includeText, "result": result}); err != nil {
		if sendErr == nil {
			writeError(w, http.StatusInternalServerError, "the message was sent, but it could not be recorded in the audit log")
			return
		}
	}
	if sendErr != nil {
		var rej chatRejectedError
		switch {
		case errors.As(sendErr, &rej):
			writeError(w, http.StatusBadGateway, rej.Error())
		case errors.Is(sendErr, errChatSendInvalid):
			writeError(w, http.StatusUnprocessableEntity, sendErr.Error())
		default:
			writeError(w, http.StatusBadGateway, errChatUnreachable)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sent": true, "passphrase_text_included": includeText})
}

// guestPassChatCaption names the expiry without exposing the key unless asked.
func guestPassChatCaption(ap guestAP, expires time.Time, includePassphrase bool) string {
	caption := "Guest Wi-Fi: " + ap.SSID + ". Works until " + expires.UTC().Format("Mon 2 Jan 15:04 MST") + "."
	if includePassphrase && ap.wifiType == "WPA" && ap.passphrase != "" {
		caption += "\nPassword: " + ap.passphrase
	}
	return caption
}

// auditGuestPassQR records the action and fixed details; never the key or the image.
func (a *app) auditGuestPassQR(ctx context.Context, userID, deviceID, keyID string, ap *guestAP, action string, extra map[string]any) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	details := map[string]any{}
	for k, v := range extra {
		details[k] = v
	}
	details["pass_id"] = keyID
	details["section"] = ap.Section
	details["ssid"] = ap.SSID
	details["network"] = ap.Network
	if err := insertAuditEvent(ctx, tx, userID, action, "device", deviceID, details); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

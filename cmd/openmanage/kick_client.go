package main

import (
	"net/http"
	"regexp"
	"strconv"
	"time"
)

// Kick a connected Wi-Fi client (plan.md L18 "Block device" reuses banSeconds). One typed
// operation: hostapd's ubus del_client on the AP the store says the client is on. The
// browser sends no command text; the interface comes from the store and the MAC from the
// sealed client row. Never automatic: one explicit request per client.

const (
	kickMaxBanSeconds = 3600
	kickTimeout       = 15 * time.Second
	kicksPerMinute    = 20
)

var (
	kickIfacePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,32}$`)
	kickMACPattern   = regexp.MustCompile(`^([0-9a-f]{2}:){5}[0-9a-f]{2}$`)
	kickRuns         = newSendRateLimiter(kicksPerMinute, time.Minute)
)

// kickClientOperation sends hostapd a deauthentication (reason 5, AP busy: clients drop
// quietly and may rejoin at once). ban_time is in milliseconds and only sent when banning.
// Without the ubus object (older hostapd builds) it falls back to hostapd_cli, which has no
// ban, so a ban request then fails instead of silently kicking without the ban.
var kickClientOperation = operation{
	Name: "wifi_client_kick", Label: "Disconnect a Wi-Fi client", Class: operationWrite, Roles: rolesOperate,
	Timeout: kickTimeout, OutputLimit: 1024, Audit: auditBestEffort,
	command: `read -r p && i=$(printf '%s' "$p" | jsonfilter -e '@.iface' 2>/dev/null) && ` +
		`m=$(printf '%s' "$p" | jsonfilter -e '@.mac' 2>/dev/null) && ` +
		`b=$(printf '%s' "$p" | jsonfilter -e '@.ban' 2>/dev/null); ` +
		`case "$i" in ""|*[!A-Za-z0-9_.-]*) exit 2 ;; esac; ` +
		`case "$m" in ""|*[!0-9a-f:]*) exit 2 ;; esac; ` +
		`case "$b" in ""|*[!0-9]*) b=0 ;; esac; ` +
		`if ubus list "hostapd.$i" >/dev/null 2>&1; then ` +
		`if [ "$b" -gt 0 ]; then ubus call "hostapd.$i" del_client "{\"addr\":\"$m\",\"reason\":5,\"deauth\":true,\"ban_time\":$((b*1000))}"; ` +
		`else ubus call "hostapd.$i" del_client "{\"addr\":\"$m\",\"reason\":5,\"deauth\":true}"; fi && echo kicked; ` +
		`elif [ "$b" -eq 0 ] && command -v hostapd_cli >/dev/null 2>&1; then hostapd_cli -i "$i" deauthenticate "$m" >/dev/null && echo kicked; ` +
		`else exit 3; fi`,
}

// kickWifiClient serves POST /api/wifi-clients/{id}/kick.
func (a *app) kickWifiClient(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "kick_wifi_client") {
		return
	}
	id := r.PathValue("id")
	if !clientIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid client ID")
		return
	}
	var in struct {
		BanSeconds int `json:"ban_seconds"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil || in.BanSeconds < 0 || in.BanSeconds > kickMaxBanSeconds {
		writeError(w, http.StatusBadRequest, "ban_seconds must be 0 to "+strconv.Itoa(kickMaxBanSeconds))
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if allowed, _ := kickRuns.allow(user.ID, time.Now()); !allowed {
		writeError(w, http.StatusTooManyRequests, "too many disconnects; wait a moment and try again")
		return
	}
	var deviceID, iface, hint string
	var connected bool
	err := a.db.QueryRow(r.Context(), `SELECT s.device_id::text, s.interface, c.mac_hint,
			s.connected AND s.last_seen > NOW() - (2 * m.client_poll_interval_seconds * INTERVAL '1 second')
		FROM wifi_client_state s JOIN wifi_clients c ON c.client_key=s.client_key, monitoring_settings m
		WHERE s.client_key=decode($1,'hex') AND m.id=TRUE`, id).Scan(&deviceID, &iface, &hint, &connected)
	if err != nil {
		writeError(w, http.StatusNotFound, "client not found")
		return
	}
	if !connected {
		writeError(w, http.StatusConflict, "this client is not connected right now; nothing to disconnect")
		return
	}
	mac := a.clientMACsByID(r.Context(), id)[id]
	if !kickIfacePattern.MatchString(iface) || !kickMACPattern.MatchString(mac) {
		writeError(w, http.StatusConflict, "this client has no usable Wi-Fi interface or address yet; wait for the next poll")
		return
	}
	release, busy, err := claimDirectOp(r.Context(), a.db, deviceID, "kick")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check the device")
		return
	}
	if busy != "" {
		writeError(w, http.StatusConflict, "the device is busy ("+busy+"); try again when that finishes")
		return
	}
	defer release()
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	// The audit row carries the masked hint, never the full MAC.
	if !a.recordToolRun(r.Context(), user.ID, deviceID, "wifi_client_kick", hint, "started", "") {
		writeError(w, http.StatusInternalServerError, "could not record the action in the audit log; nothing was run")
		return
	}
	session, err := openDeviceSession(r.Context(), target, kickTimeout)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	res := session.runWrite(kickClientOperation, map[string]any{"iface": iface, "mac": mac, "ban": in.BanSeconds})
	outcome := "success"
	if res.Status != "ok" {
		outcome = "failed"
	}
	_ = a.recordToolRun(r.Context(), user.ID, deviceID, "wifi_client_kick", hint, outcome, "")
	if res.Status != "ok" {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the device could not disconnect this client (its Wi-Fi service may not support it)"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"kicked": true, "device_id": deviceID, "ban_seconds": in.BanSeconds})
}

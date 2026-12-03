package main

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// wifiKeyReveal is the answer of POST /api/devices/{id}/wifi/{section}/reveal: one Wi-Fi network's
// current key, read from the stored config (the same read the guest QR uses). Admin only,
// like LuCI, which shows the key to anyone who can open the wireless page.
type wifiKeyReveal struct {
	SSID       string    `json:"ssid"`
	Security   string    `json:"security"`
	Key        string    `json:"key"`
	CapturedAt time.Time `json:"captured_at"`
}

// wifiNetworkKey returns the key of one wifi-iface section. ok is false when the section is
// missing; reason says why no key is available (open network, or no key stored).
func wifiNetworkKey(cfg uciConfig, section string) (ssid, security, key, reason string, ok bool) {
	path := "wireless." + section
	if cfg[path] != "wifi-iface" {
		return "", "", "", "", false
	}
	get := func(opt string) string { return cfg[path+"."+opt] }
	ssid = firstNonEmpty(get("ssid"), get("mesh_id"))
	security = get("encryption")
	if security == "" {
		security = "none"
	}
	base := security
	if i := strings.IndexByte(base, '+'); i >= 0 {
		base = base[:i]
	}
	switch base {
	case "none", "owe":
		return ssid, security, "", "This network is open. It has no password.", true
	}
	if strings.HasPrefix(base, "sae") && base != "sae-mixed" {
		key = firstNonEmpty(get("sae_password"), get("key"))
	} else {
		key = firstNonEmpty(get("key"), get("sae_password"))
	}
	if key == "" {
		reason = "No password is stored for this network in the snapshot."
	}
	return ssid, security, key, reason, true
}

// revealWifiKey serves POST /api/devices/{id}/wifi/{section}/reveal. The reveal is audited before
// the key is returned (no key in the audit row); if the audit cannot be written, no key is served.
func (a *app) revealWifiKey(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "reveal_wifi_key") {
		return
	}
	deviceID, section := strings.ToLower(r.PathValue("id")), r.PathValue("section")
	if !validUUID(deviceID) || !uciSectionPattern.MatchString(section) {
		writeError(w, http.StatusBadRequest, "invalid device or network")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	cfg, captured, found, err := a.latestSnapshotConfig(r.Context(), deviceID)
	if err != nil {
		writeGuestLookupError(w, err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "no configuration snapshot is stored for this device yet")
		return
	}
	ssid, security, key, reason, ok := wifiNetworkKey(cfg, section)
	if !ok {
		writeError(w, http.StatusNotFound, "Wi-Fi network not found in the latest snapshot")
		return
	}
	if key == "" {
		writeError(w, http.StatusUnprocessableEntity, reason)
		return
	}
	if err := a.auditWifiKeyReveal(r.Context(), user.ID, deviceID, section, ssid); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the reveal in the audit log")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, wifiKeyReveal{SSID: ssid, Security: security, Key: key, CapturedAt: captured})
}

// auditWifiKeyReveal writes the audit row (SSID and section, never the key).
func (a *app) auditWifiKeyReveal(ctx context.Context, userID, deviceID, section, ssid string) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	details := map[string]string{"section": section, "ssid": ssid}
	if err := insertAuditEvent(ctx, tx, userID, "wifi.key_reveal", "device", deviceID, details); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

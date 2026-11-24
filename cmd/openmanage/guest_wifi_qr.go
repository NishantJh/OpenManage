package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"rsc.io/qr"
)

// Guest Wi-Fi QR (read-only). A guest network is identified by its UCI network name
// (guest, guest2, ...), never by a per-device flag, so a code can never be produced for
// lan, wan, or the main network. The SSID and passphrase come from the device's latest
// stored configuration snapshot: nothing contacts the device and nothing is written to it.
// The listing never carries the passphrase; the QR image does, so each fetch is audited
// (without the passphrase) and the response is not cacheable.

var (
	guestNetworkPattern = regexp.MustCompile(`^guest[A-Za-z0-9_]{0,27}$`)
	uciSectionPattern   = regexp.MustCompile(`^@?[A-Za-z0-9_-]{1,48}(\[[0-9]{1,3}\])?$`)
)

type guestAP struct {
	Section     string `json:"section"`
	SSID        string `json:"ssid"`
	Network     string `json:"network"`
	Radio       string `json:"radio"`
	Security    string `json:"security"`
	Hidden      bool   `json:"hidden"`
	Disabled    bool   `json:"disabled"`
	QRSupported bool   `json:"qr_supported"`
	Reason      string `json:"qr_unsupported_reason,omitempty"`
	passphrase  string
	wifiType    string // WPA or nopass; empty when unsupported
}

type guestWifiList struct {
	Networks   []guestAP  `json:"networks"`
	CapturedAt *time.Time `json:"snapshot_captured_at"`
	Note       string     `json:"note,omitempty"`
}

// A guest network can span several devices. The group keeps the passphrase private
// while checking that one QR code really joins every device that carries it.
type guestGroupDevice struct {
	DeviceID    string     `json:"device_id"`
	DeviceName  string     `json:"device_name"`
	Section     string     `json:"section"`
	QRSupported bool       `json:"qr_supported"`
	Reason      string     `json:"qr_unsupported_reason,omitempty"`
	CapturedAt  *time.Time `json:"snapshot_captured_at,omitempty"`
}

type guestGroup struct {
	Key        string             `json:"key"`
	SSID       string             `json:"ssid"`
	Network    string             `json:"network"`
	Security   string             `json:"security"`
	Hidden     bool               `json:"hidden"`
	Disabled   bool               `json:"disabled"`
	Uniform    bool               `json:"uniform"`
	Note       string             `json:"note,omitempty"`
	Devices    []guestGroupDevice `json:"devices"`
	QRDeviceID string             `json:"qr_device_id,omitempty"`
	QRSection  string             `json:"qr_section,omitempty"`
}

type guestWifiGroups struct {
	Groups []guestGroup `json:"groups"`
	Note   string       `json:"note,omitempty"`
}

type guestGroupInput struct {
	DeviceID   string
	DeviceName string
	Captured   time.Time
	APs        []guestAP
}

// buildGuestGroups merges the same guest network from several devices. Uniform is true
// only when every member can make a QR code, is enabled, and uses the same passphrase
// and hidden setting, so one code can join all of them.
func buildGuestGroups(inputs []guestGroupInput) []guestGroup {
	type built struct {
		group       guestGroup
		passphrases map[string]bool
		hidden      map[bool]bool
		supported   bool
		enabled     bool
	}
	groups := map[string]*built{}
	for _, in := range inputs {
		captured := in.Captured
		for _, ap := range in.APs {
			key := ap.SSID + "|" + ap.Network + "|" + ap.Security
			b := groups[key]
			if b == nil {
				b = &built{group: guestGroup{Key: key, SSID: ap.SSID, Network: ap.Network, Security: ap.Security}, passphrases: map[string]bool{}, hidden: map[bool]bool{}, supported: true, enabled: true}
				groups[key] = b
			}
			b.group.Hidden = b.group.Hidden || ap.Hidden
			b.group.Disabled = b.group.Disabled || ap.Disabled
			b.passphrases[ap.passphrase] = true
			b.hidden[ap.Hidden] = true
			b.supported = b.supported && ap.QRSupported
			b.enabled = b.enabled && !ap.Disabled
			if ap.QRSupported && !ap.Disabled && b.group.QRDeviceID == "" {
				b.group.QRDeviceID, b.group.QRSection = in.DeviceID, ap.Section
			}
			b.group.Devices = append(b.group.Devices, guestGroupDevice{DeviceID: in.DeviceID, DeviceName: in.DeviceName, Section: ap.Section, QRSupported: ap.QRSupported, Reason: ap.Reason, CapturedAt: &captured})
		}
	}
	out := make([]guestGroup, 0, len(groups))
	for _, b := range groups {
		b.group.Uniform = b.supported && b.enabled && len(b.passphrases) <= 1 && len(b.hidden) <= 1
		switch {
		case !b.supported:
			b.group.Note = "At least one device cannot make a QR code for this network."
		case !b.enabled:
			b.group.Note = "This network is turned off on at least one device."
		case len(b.passphrases) > 1:
			b.group.Note = "The guest password differs between devices. Use the same password everywhere first."
		case len(b.hidden) > 1:
			b.group.Note = "The hidden setting differs between devices."
		}
		sort.Slice(b.group.Devices, func(i, j int) bool { return b.group.Devices[i].DeviceName < b.group.Devices[j].DeviceName })
		out = append(out, b.group)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SSID != out[j].SSID {
			return out[i].SSID < out[j].SSID
		}
		return out[i].Network < out[j].Network
	})
	return out
}

// guestNetworkName returns the first guest network name in a wireless "network" option
// (space separated or a list) whose network section exists in the same snapshot. When the
// option points at lan, the section is still a guest network when it carries the shared
// guest label (user fact kind guest_network, key "<device id>|<section>").
func guestNetworkName(cfg uciConfig, value string, deviceID, section string, labelled map[string]bool) string {
	for _, name := range strings.Fields(value) {
		if guestNetworkPattern.MatchString(name) && cfg["network."+name] != "" {
			return name
		}
	}
	if labelled[guestNetworkFactKey(deviceID, section)] {
		return "lan"
	}
	return ""
}

// wifiSecurity maps a UCI encryption value to the QR "T" field.
func wifiSecurity(encryption string) (label, wifiType, reason string) {
	base := strings.TrimSpace(encryption)
	if i := strings.IndexByte(base, '+'); i >= 0 {
		base = base[:i]
	}
	switch base {
	case "psk", "psk2", "psk-mixed", "sae", "sae-mixed":
		return base, "WPA", ""
	case "", "none":
		return "none", "nopass", ""
	case "owe":
		return "owe", "nopass", ""
	}
	return encryption, "", "This security mode (" + encryption + ") cannot be put in a Wi-Fi QR code. Only WPA/WPA2/WPA3 personal and open networks are supported."
}

func guestAccessPoints(cfg uciConfig, deviceID string, labelled map[string]bool) []guestAP {
	var out []guestAP
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
			continue
		}
		get := func(opt string) string { return cfg[path+"."+opt] }
		if mode := get("mode"); mode != "" && mode != "ap" {
			continue
		}
		network := guestNetworkName(cfg, get("network"), deviceID, parts[1], labelled)
		if network == "" {
			continue
		}
		ap := guestAP{Section: parts[1], SSID: get("ssid"), Network: network, Radio: get("device"),
			Hidden: uciTrue(get("hidden")), Disabled: uciTrue(get("disabled"))}
		var reason string
		ap.Security, ap.wifiType, reason = wifiSecurity(get("encryption"))
		switch {
		case reason != "":
			ap.Reason = reason
		case ap.SSID == "":
			ap.Reason = "This network has no name (SSID) in the stored snapshot."
		case ap.wifiType == "WPA":
			if strings.HasPrefix(ap.Security, "sae") && ap.Security != "sae-mixed" {
				ap.passphrase = firstNonEmpty(get("sae_password"), get("key"))
			} else {
				ap.passphrase = firstNonEmpty(get("key"), get("sae_password"))
			}
			if ap.passphrase == "" {
				ap.Reason = "No passphrase is stored for this network in the snapshot."
			}
		}
		ap.QRSupported = ap.Reason == ""
		out = append(out, ap)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Section < out[j].Section })
	return out
}

// uciTrue reads a UCI boolean the way OpenWrt does: 1, true, on, yes and enabled are true.
func uciTrue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "on", "yes", "enabled":
		return true
	}
	return false
}

func wifiQREscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, `"`, `\"`, `:`, `\:`).Replace(s)
}

// guestWifiPayload builds the WIFI: URI. The result contains the passphrase.
func guestWifiPayload(ap guestAP) (string, error) {
	if !ap.QRSupported || ap.wifiType == "" {
		return "", errors.New("network is not supported for QR")
	}
	var b strings.Builder
	b.WriteString("WIFI:T:" + ap.wifiType + ";S:" + wifiQREscape(ap.SSID) + ";")
	if ap.wifiType == "WPA" {
		if ap.passphrase == "" {
			return "", errors.New("passphrase is empty")
		}
		b.WriteString("P:" + wifiQREscape(ap.passphrase) + ";")
	}
	b.WriteString("H:" + strconv.FormatBool(ap.Hidden) + ";;")
	return b.String(), nil
}

// guestQRSVG renders the payload as a self-contained SVG: one path of unit squares on a
// white background with a four-module quiet zone. It has no text, styles, or references.
func guestQRSVG(payload string) ([]byte, error) {
	code, err := qr.Encode(payload, qr.M)
	if err != nil {
		return nil, err
	}
	const quiet = 4
	total := code.Size + 2*quiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="Wi-Fi QR code">`, total, total)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, total, total)
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return []byte(b.String()), nil
}

var (
	errGuestNoDevice   = errors.New("device not found")
	errSnapshotDecrypt = errors.New("snapshot could not be decrypted")
	errSnapshotParse   = errors.New("snapshot could not be read")
)

// latestGuestAPs reads the device's newest snapshot. found is false when none exists. The
// labelled map carries the shared guest label facts for this device, so a lan-attached SSID
// the user created through the shared guest network also counts.
func (a *app) latestGuestAPs(ctx context.Context, deviceID string) (aps []guestAP, captured time.Time, found bool, err error) {
	cfg, captured, found, err := a.latestSnapshotConfig(ctx, deviceID)
	if err != nil || !found {
		return nil, captured, found, err
	}
	labelled, _ := a.guestLabels(ctx, deviceID)
	return guestAccessPoints(cfg, deviceID, labelled), captured, true, nil
}

// guestLabels loads this device's shared guest labels (user fact kind guest_network).
func (a *app) guestLabels(ctx context.Context, deviceID string) (map[string]bool, error) {
	rows, err := a.db.Query(ctx, `SELECT key FROM user_facts WHERE kind=$1 AND key LIKE $2`,
		guestNetworkFact, deviceID+"|%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		out[key] = true
	}
	return out, rows.Err()
}

// guestLabelsFor is guestLabels with a nil map on error, for callers that already treat a
// missing label as "not a guest network".
func (a *app) guestLabelsFor(ctx context.Context, deviceID string) map[string]bool {
	out, err := a.guestLabels(ctx, deviceID)
	if err != nil {
		return nil
	}
	return out
}

// latestSnapshotConfig returns the device's current stored configuration through the one
// reader (devicestate.go).
func (a *app) latestSnapshotConfig(ctx context.Context, deviceID string) (cfg uciConfig, captured time.Time, found bool, err error) {
	var exists bool
	if err = a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devices WHERE id=$1)`, deviceID).Scan(&exists); err != nil {
		return nil, time.Time{}, false, err
	}
	if !exists {
		return nil, time.Time{}, false, errGuestNoDevice
	}
	sc, found, err := a.stateConfigOf(ctx, deviceID)
	if err != nil {
		return nil, time.Time{}, found, err
	}
	if !found {
		return nil, time.Time{}, false, nil
	}
	return sc.Cfg, sc.CapturedAt, true, nil
}

func writeGuestLookupError(w http.ResponseWriter, err error) {
	status, message := guestLookupStatus(err)
	writeError(w, status, message)
}

// listGuestWifi serves GET /api/devices/{id}/guest-wifi. It never returns a passphrase.
func (a *app) listGuestWifi(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_guest_wifi") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	aps, captured, found, err := a.latestGuestAPs(r.Context(), deviceID)
	if err != nil {
		writeGuestLookupError(w, err)
		return
	}
	out := guestWifiList{Networks: []guestAP{}}
	if !found {
		out.Note = "No configuration snapshot is stored for this device yet. Capture one first."
	} else {
		out.CapturedAt = &captured
		out.Networks = append(out.Networks, aps...)
		if len(aps) == 0 {
			out.Note = "No guest network was found in the latest snapshot. A guest network uses a network named guest (or guest2, ...)."
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// listGuestWifiGroups serves GET /api/guest-wifi. It merges guest networks from every
// device with a stored snapshot so the UI can show one QR code per guest network.
func (a *app) listGuestWifiGroups(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_guest_wifi_groups") {
		return
	}
	devices, err := a.stateDevicesWithConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list devices")
		return
	}
	var inputs []guestGroupInput
	skipped := 0
	for _, d := range devices {
		cfg, captured, found, err := a.latestSnapshotConfig(r.Context(), d.ID)
		if err != nil || !found {
			skipped++
			continue
		}
		inputs = append(inputs, guestGroupInput{DeviceID: d.ID, DeviceName: d.Name, Captured: captured, APs: guestAccessPoints(cfg, d.ID, a.guestLabelsFor(r.Context(), d.ID))})
	}
	out := guestWifiGroups{Groups: buildGuestGroups(inputs)}
	if skipped > 0 {
		out.Note = "Some devices could not be read. Their guest networks are left out."
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// guestWifiQR serves GET /api/devices/{id}/guest-wifi/{section}/qr.svg. The fetch is
// audited before the image is returned; if the audit cannot be written, no QR is served.
func (a *app) guestWifiQR(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "guest_wifi_q_r") {
		return
	}
	deviceID, section := strings.ToLower(r.PathValue("id")), r.PathValue("section")
	if !validUUID(deviceID) || !uciSectionPattern.MatchString(section) {
		writeError(w, http.StatusBadRequest, "invalid device or network")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	aps, _, found, err := a.latestGuestAPs(r.Context(), deviceID)
	if err != nil {
		writeGuestLookupError(w, err)
		return
	}
	var ap *guestAP
	for i := range aps {
		if aps[i].Section == section {
			ap = &aps[i]
		}
	}
	if !found || ap == nil {
		writeError(w, http.StatusNotFound, "guest network not found in the latest snapshot")
		return
	}
	if !ap.QRSupported {
		writeError(w, http.StatusUnprocessableEntity, ap.Reason)
		return
	}
	payload, err := guestWifiPayload(*ap)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "a QR code cannot be made for this network")
		return
	}
	svg, err := guestQRSVG(payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not generate the QR code")
		return
	}
	if err := a.auditGuestQR(r.Context(), user.ID, deviceID, ap); err != nil {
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

func (a *app) auditGuestQR(ctx context.Context, userID, deviceID string, ap *guestAP) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	details := map[string]string{"section": ap.Section, "ssid": ap.SSID, "network": ap.Network}
	if err := insertAuditEvent(ctx, tx, userID, "guest_wifi.qr_fetch", "device", deviceID, details); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

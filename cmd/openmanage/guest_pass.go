package main

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Guest pass keys, step E3b (docs/guest-wifi.md section 2). Temporary guest keys need
// the guest network on WPA2-PSK with protected management frames off and a wpa_psk_file. This
// file only PREVIEWS that switch from the latest stored snapshot: nothing is written to the
// device and nothing is stored. The apply step arrives with E3c, after the lab test of the
// hostapd reload. SSID and passphrase are never touched, so no passphrase is read here.

type guestPassChange struct {
	Option string `json:"option"`
	Label  string `json:"label"`
	Old    string `json:"old_value"`
	New    string `json:"new_value"`
}

type guestPassNetwork struct {
	Section   string            `json:"section"`
	SSID      string            `json:"ssid"`
	Network   string            `json:"network"`
	Available bool              `json:"available"`
	Reason    string            `json:"unavailable_reason,omitempty"`
	Enabled   bool              `json:"enabled"`
	File      string            `json:"psk_file,omitempty"`
	Changes   []guestPassChange `json:"changes"`
}

type guestPassPreview struct {
	Networks   []guestPassNetwork `json:"networks"`
	CapturedAt *time.Time         `json:"snapshot_captured_at"`
	Note       string             `json:"note,omitempty"`
	// NeedsHostapdUtils is true when the stored package list shows hostapd-utils is missing.
	// Creating keys is blocked until it is installed; HostapdUtilsNote says so in plain words.
	NeedsHostapdUtils bool   `json:"needs_hostapd_utils"`
	HostapdUtilsNote  string `json:"hostapd_utils_note,omitempty"`
}

const guestHostapdUtilsPackage = "hostapd-utils"

const guestNeedsUtilsNote = "Guest passes need the small add-on hostapd-utils installed on each device broadcasting the guest Wi-Fi."

var opGuestHostapdUtilsInstall = packageOperation("guest_hostapd_utils_install", "Install hostapd-utils",
	`(opkg update >/dev/null 2>&1; opkg install `+guestHostapdUtilsPackage+` 2>&1) || (apk update >/dev/null 2>&1; apk add `+guestHostapdUtilsPackage+` 2>&1)`,
	packageInstallTTL)

// guestUtilsNeeded reports whether the device's stored package list is known and lacks hostapd-utils.
func guestUtilsNeeded(c deviceCapabilities) bool { return c.WpadKnown && !c.HostapdUtils }

// guestPassFile is the key file for a guest network. It is named after the UCI network so the
// 2.4 and 5 GHz networks of one guest zone share it. guestNetworkPattern keeps the name safe.
func guestPassFile(network string) string { return "/etc/hostapd/om-" + network + ".psk" }

// guestPassNetworks plans the switch for every guest access point in a configuration. A
// shared guest network on lan carries its label fact, so it is listed here too.
func guestPassNetworks(cfg uciConfig, deviceID string, labelled map[string]bool) []guestPassNetwork {
	out := []guestPassNetwork{}
	for _, ap := range guestAccessPoints(cfg, deviceID, labelled) {
		path := "wireless." + ap.Section
		n := guestPassNetwork{Section: ap.Section, SSID: ap.SSID, Network: ap.Network, Changes: []guestPassChange{}}
		enc, pmf, file := cfg[path+".encryption"], cfg[path+".ieee80211w"], cfg[path+".wpa_psk_file"]
		base := enc
		if i := strings.IndexByte(base, '+'); i >= 0 {
			base = base[:i]
		}
		switch {
		case cfg[path+".key"] == "":
			n.Reason = "No passphrase is stored for this network, so it cannot use pass keys."
		case base != "psk" && base != "psk2" && base != "psk-mixed" && base != "sae-mixed":
			n.Reason = "This security mode (" + displayOrNone(enc) + ") has no WPA2 personal passphrase; pass keys need a WPA2-PSK network."
		case file != "" && !pskPathPattern.MatchString(file):
			n.Reason = "The network already uses a key file outside the allowed folders (/etc/hostapd, /tmp)."
		default:
			n.Available = true
			n.File = file
			if n.File == "" {
				n.File = guestPassFile(ap.Network)
			}
			n.Enabled = file != "" && enc == "psk2" && pmf == "0"
			n.Changes = guestPassChanges(enc, pmf, file, n.File)
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Section < out[j].Section })
	return out
}

func displayOrNone(v string) string {
	if v == "" {
		return "none"
	}
	return v
}

// guestPassChanges lists only the options that differ from what is on the device now.
func guestPassChanges(enc, pmf, file, wantFile string) []guestPassChange {
	changes := []guestPassChange{}
	add := func(opt, label, old, want string) {
		if old != want {
			changes = append(changes, guestPassChange{Option: opt, Label: label, Old: old, New: want})
		}
	}
	add("encryption", "Encryption", enc, "psk2")
	add("ieee80211w", "Protected management frames", pmf, "0")
	add("wpa_psk_file", "Guest key file", file, wantFile)
	return changes
}

// guestPassPreviewHandler serves GET /api/devices/{id}/guest-pass. It never writes.
func (a *app) guestPassPreviewHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "guest_pass_preview_handler") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	cfg, captured, found, err := a.latestSnapshotConfig(r.Context(), deviceID)
	if err != nil {
		writeGuestLookupError(w, err)
		return
	}
	out := guestPassPreview{Networks: []guestPassNetwork{}}
	if !found {
		out.Note = "No configuration snapshot is stored for this device yet. Capture one first."
	} else {
		out.CapturedAt = &captured
		out.Networks = guestPassNetworks(cfg, deviceID, a.guestLabelsFor(r.Context(), deviceID))
		if len(out.Networks) == 0 {
			out.Note = "No guest network was found in the latest snapshot."
		}
	}
	if caps, err := a.loadCapabilities(r.Context(), deviceID); err == nil && guestUtilsNeeded(caps) {
		out.NeedsHostapdUtils, out.HostapdUtilsNote = true, guestNeedsUtilsNote
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// installGuestHostapdUtils serves POST /api/devices/{id}/guest-pass/install-utils.
// Admin-only typed package install of hostapd-utils followed by a package list refresh.
func (a *app) installGuestHostapdUtils(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "install_guest_hostapd_utils") || !requireOperationRoles(w, r, []operation{opGuestHostapdUtilsInstall}) {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	releaseOp, why, err := claimDirectOp(r.Context(), a.db, deviceID, "guest_hostapd_utils_install")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check the device")
		return
	}
	if why != "" {
		writeError(w, http.StatusConflict, why)
		return
	}
	defer releaseOp()
	user := currentUser(r)
	if !a.recordToolRun(r.Context(), user.ID, deviceID, "guest_hostapd_utils_install", guestHostapdUtilsPackage, "started", "") {
		writeError(w, http.StatusInternalServerError, "could not record the action in the audit log; nothing was run")
		return
	}
	session, err := openDeviceSession(r.Context(), target, packageInstallTTL)
	if err != nil {
		_ = a.recordToolRun(r.Context(), user.ID, deviceID, "guest_hostapd_utils_install", guestHostapdUtilsPackage, "failed", "")
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	res := session.runWrite(opGuestHostapdUtilsInstall, nil)
	if res.Status != "ok" {
		_ = a.recordToolRun(r.Context(), user.ID, deviceID, "guest_hostapd_utils_install", guestHostapdUtilsPackage, "failed", "")
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "could not install hostapd-utils on " + target.Name + "; if a base package needs upgrading, update firmware first"})
		return
	}
	if pkgRes := session.run(refreshPackagesOperation); pkgRes.Status == "ok" {
		if pkgs := parseInstalledPackages(pkgRes.Output); pkgs != nil {
			a.ingestPackageFacts(context.WithoutCancel(r.Context()), ingestSourceApply, deviceID, pkgs)
		}
	}
	_ = a.recordToolRun(r.Context(), user.ID, deviceID, "guest_hostapd_utils_install", guestHostapdUtilsPackage, "success", "")
	writeJSON(w, http.StatusOK, map[string]any{"installed": true, "package": guestHostapdUtilsPackage, "device_id": deviceID})
}

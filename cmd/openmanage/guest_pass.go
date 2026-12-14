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
	Band      string            `json:"band,omitempty"`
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
		band := ""
		if b := radioBand(cfg, "wireless."+cfg[path+".device"]); b != "" {
			band = bandLabel(b)
		}
		n := guestPassNetwork{Section: ap.Section, SSID: ap.SSID, Network: ap.Network, Band: band, Changes: []guestPassChange{}}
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

type guestPassEnableRequest struct {
	SSID    string `json:"ssid"`
	Section string `json:"section"`
}

// enableGuestPassHandler serves POST /api/devices/{id}/guest-pass/enable.
// It ensures the empty key file exists (0644 in /etc/hostapd) and applies the previewed
// WPA2-PSK + PMF-off + wpa_psk_file UCI switch through the standard safe change batch
// pipeline (backup, 5-minute Wi-Fi rollback timer, read-back verification, snapshot refresh).
func (a *app) enableGuestPassHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "enable_guest_pass") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in guestPassEnableRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSONBody(w, r, guestPassBodyLimit, &in); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
	}
	in.SSID = strings.TrimSpace(in.SSID)
	in.Section = strings.ToLower(strings.TrimSpace(in.Section))

	target, cfg, err := readDeviceUCIExport(r.Context(), a, deviceID)
	if err != nil {
		status, msg := settingsReadError(err)
		writeError(w, status, msg)
		return
	}
	all := guestPassNetworks(cfg, deviceID, a.guestLabelsFor(r.Context(), deviceID))
	var matched []guestPassNetwork
	for _, n := range all {
		if in.Section != "" && strings.ToLower(n.Section) != in.Section {
			continue
		}
		if in.SSID != "" && n.SSID != in.SSID {
			continue
		}
		matched = append(matched, n)
	}
	if len(matched) == 0 {
		writeError(w, http.StatusNotFound, "no matching guest network was found on this device")
		return
	}
	var todo []guestPassNetwork
	var sections []string
	for _, n := range matched {
		sections = append(sections, n.Section)
		if !n.Available {
			writeError(w, http.StatusConflict, n.Reason)
			return
		}
		if !n.Enabled && len(n.Changes) > 0 {
			todo = append(todo, n)
		}
	}
	if len(todo) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "already_enabled": true, "sections": sections})
		return
	}

	// Verify hostapd-utils is present and ensure the key file exists with 0644 permissions
	// under /etc/hostapd (0755) before hostapd reloads with wpa_psk_file set.
	session, err := openDeviceSession(r.Context(), target, changeStepTimeout)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	if !guestHostapdCLIPresent(session) {
		session.Close()
		writeError(w, http.StatusConflict, guestInstallHostapdUtils)
		return
	}
	seenFiles := map[string]bool{}
	for _, n := range todo {
		if n.File == "" || seenFiles[n.File] {
			continue
		}
		seenFiles[n.File] = true
		if !pskPathPattern.MatchString(n.File) {
			session.Close()
			writeError(w, http.StatusConflict, "guest key file path is not allowed")
			return
		}
		if err := keepPSKFile(session, n.File); err != nil {
			session.Close()
			writeError(w, http.StatusBadGateway, "could not add the guest key file to the sysupgrade keep list")
			return
		}
		existing, err := readPSKFile(session, n.File)
		if err != nil {
			session.Close()
			writeError(w, http.StatusBadGateway, "could not read the guest key file")
			return
		}
		if len(existing) == 0 {
			if res := session.execute(opPSKWrite, []byte(n.File+"\n")); res.Status != "ok" {
				session.Close()
				writeError(w, http.StatusBadGateway, "could not initialize the guest key file")
				return
			}
		}
	}
	session.Close()

	var inputs []configBatchInput
	for _, n := range todo {
		for _, c := range n.Changes {
			inputs = append(inputs, configBatchInput{
				Setting:        "wireless." + n.Section + "." + c.Option,
				Value:          c.New,
				UnlockExisting: c.Option == "encryption" && c.Old != "",
			})
		}
	}
	items, status, msg := buildConfigBatchItems(cfg, inputs)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "server encryption key is not configured")
		return
	}
	versions := map[string]string{}
	for pkg, group := range groupSettings(cfg, key) {
		versions[pkg] = group.Version
	}
	user := currentUser(r)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the guest pass change")
		return
	}
	defer tx.Rollback(r.Context())
	record, err := insertConfigBatchPreview(r.Context(), tx, user.ID, deviceID, items, versions, true)
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the guest pass change")
		return
	}
	batch, execStatus, execMsg := a.executeConfigChangeBatch(r.Context(), deviceID, record.ID, user.ID)
	if execStatus != 0 {
		writeError(w, execStatus, execMsg)
		return
	}
	if batch.Status != "applied" {
		detail := batch.Detail
		if detail == "" {
			detail = "could not enable temporary guest passes (status: " + batch.Status + ")"
		}
		writeError(w, http.StatusBadGateway, detail)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "change_id": batch.ID, "sections": sections})
}

package main

import (
	"context"
	"net/http"
	"strings"
)

// settingsPackageInstall is one extra package a Settings page needs. The list is fixed: the
// request names a page key, never a package or a command.
type settingsPackageInstall struct {
	Page    string
	Label   string
	Package string
	Op      operation
}

// The firewall decides the miniupnpd flavour: fw4 devices (OpenWrt 22.03 and later) use nftables,
// older ones iptables. Both opkg and apk are tried, like the WireGuard install.
const upnpInstallScript = `if [ -x /sbin/fw4 ]; then P=miniupnpd-nftables; else P=miniupnpd-iptables; fi; ` +
	`(opkg update >/dev/null 2>&1; opkg install $P 2>&1) || (apk update >/dev/null 2>&1; apk add $P 2>&1)`

const ddnsInstallScript = `(opkg update >/dev/null 2>&1; opkg install ddns-scripts ddns-scripts-services 2>&1) || ` +
	`(apk update >/dev/null 2>&1; apk add ddns-scripts ddns-scripts-services 2>&1)`

const mwan3InstallScript = `(opkg update >/dev/null 2>&1; opkg install mwan3 2>&1) || ` +
	`(apk update >/dev/null 2>&1; apk add mwan3 2>&1)`

var settingsPackageInstalls = map[string]settingsPackageInstall{
	"upnp": {Page: "upnp", Label: "UPnP service (miniupnpd)", Package: "upnpd",
		Op: packageOperation("settings_install_upnp", "Install UPnP service", upnpInstallScript, packageInstallTTL)},
	"ddns": {Page: "ddns", Label: "Dynamic DNS scripts (ddns-scripts)", Package: "ddns",
		Op: packageOperation("settings_install_ddns", "Install Dynamic DNS scripts", ddnsInstallScript, packageInstallTTL)},
	"mwan3": {Page: "mwan3", Label: "Internet backup (mwan3)", Package: "mwan3",
		Op: packageOperation("settings_install_mwan3", "Install internet backup (mwan3)", mwan3InstallScript, packageInstallTTL)},
}

// installSettingsPackage serves POST /api/devices/{id}/settings-packages/install. It is the
// WireGuard install path made generic: admin only, the administrator types the device name,
// the install is audited, and only the fixed packages above can be installed. It then
// checks that the package's UCI config exists, so the page can say if nothing arrived.
func (a *app) installSettingsPackage(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "install_settings_package") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		Page        string `json:"page"`
		ConfirmName string `json:"confirm_name"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid install request")
		return
	}
	pkg, ok := settingsPackageInstalls[in.Page]
	if !ok {
		writeError(w, http.StatusBadRequest, "this page has nothing to install")
		return
	}
	if !requireOperationRoles(w, r, []operation{pkg.Op}) {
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
	releaseOp, claimed := a.claimOpsOrReply(w, r, "settings_package", deviceID)
	if !claimed {
		return
	}
	defer releaseOp()
	ctx, cancel := context.WithTimeout(r.Context(), packageJobTimeout)
	defer cancel()
	session, err := openDeviceSession(ctx, target, packageInstallTTL)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to the device")
		return
	}
	defer session.Close()
	user := currentUser(r)
	if tx, err := a.db.Begin(ctx); err == nil {
		_ = insertAuditEvent(ctx, tx, user.ID, "device.settings_package.install", "device", deviceID, map[string]any{"page": pkg.Page})
		_ = tx.Commit(ctx)
	}
	if res := session.runWriteFixed(pkg.Op); res.Status != "ok" {
		writeError(w, http.StatusBadGateway, pkg.Label+" could not be installed: "+res.Error)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"installed": true, "page": pkg.Page})
}

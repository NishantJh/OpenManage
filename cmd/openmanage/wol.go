package main

import (
	"context"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// B4 Wake on LAN (docs/dev/design/addresses.md). One typed operation (`etherwake`) run on the
// router that serves the LAN, using the MAC address from a stored lease or reservation. Package
// check runs first: if `etherwake` is not installed, the endpoint returns missing_package so the
// UI can ask the administrator before installing it (never automatic, no single-package upgrades).

const (
	wolTimeout   = 15 * time.Second
	wolsPerMin   = 20
	wolPackage   = "etherwake"
	wolDefBridge = "br-lan"
)

var (
	wolIfacePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,32}$`)
	wolMACPattern   = regexp.MustCompile(`^([0-9a-f]{2}:){5}[0-9a-f]{2}$`)
	wolRuns         = newSendRateLimiter(wolsPerMin, time.Minute)
)

// wolWakeOperation checks `etherwake` is installed first, then sends a Wake on LAN magic packet
// on the LAN bridge interface. Exit 3 means `etherwake` is missing.
var wolWakeOperation = operation{
	Name: "wol_wake", Label: "Wake a device on the LAN", Class: operationWrite, Roles: rolesOperate,
	Timeout: wolTimeout, OutputLimit: 1024, Audit: auditBestEffort,
	command: `read -r p && i=$(printf '%s' "$p" | jsonfilter -e '@.iface' 2>/dev/null) && ` +
		`m=$(printf '%s' "$p" | jsonfilter -e '@.mac' 2>/dev/null); ` +
		`case "$i" in ""|*[!A-Za-z0-9_.-]*) i=br-lan ;; esac; ` +
		`case "$m" in ""|*[!0-9a-f:]*) exit 2 ;; esac; ` +
		`command -v etherwake >/dev/null 2>&1 || { echo missing_package; exit 3; }; ` +
		`etherwake -i "$i" "$m" >/dev/null 2>&1 && echo sent`,
}

const wolInstallScript = `(opkg update >/dev/null 2>&1; opkg install etherwake 2>&1) || ` +
	`(apk update >/dev/null 2>&1; apk add etherwake 2>&1)`

var wolInstallOperation = packageOperation("wol_install_etherwake", "Install Wake on LAN (etherwake)", wolInstallScript, packageInstallTTL)

// wolLookupTarget resolves the MAC address (from a stored lease or reservation) and the LAN
// router device ID for an IP address from the stored IPAM view.
func wolLookupTarget(v ipamView, ip string) (mac, routerID, routerName string, ok bool) {
	var row *ipamAddress
	for i := range v.Addresses {
		if v.Addresses[i].IP == ip {
			row = &v.Addresses[i]
			break
		}
	}
	if row == nil {
		return "", "", "", false
	}
	hasLeaseOrRes := false
	for _, src := range row.Sources {
		if src == "lease" || src == "reservation" {
			hasLeaseOrRes = true
			break
		}
	}
	if !hasLeaseOrRes || len(row.MACs) == 0 {
		return "", "", "", false
	}
	mac = strings.ToLower(strings.TrimSpace(row.MACs[0]))
	if !wolMACPattern.MatchString(mac) {
		return "", "", "", false
	}
	routerID = row.ReservationDeviceID
	if routerID != "" {
		for _, rt := range v.Routers {
			if rt.DeviceID == routerID {
				routerName = rt.Name
				break
			}
		}
	}
	if routerID == "" && len(v.Routers) > 0 {
		routerID = v.Routers[0].DeviceID
		routerName = v.Routers[0].Name
	}
	if routerID == "" {
		return "", "", "", false
	}
	return mac, routerID, routerName, true
}

// deviceHasStoredPackage checks the stored device / package facts (never contacts the device).
// Returns (present, known): known=false means the package list has not been read yet.
func (a *app) deviceHasStoredPackage(ctx context.Context, deviceID, pkg string) (present, known bool) {
	var count int
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM device_records WHERE device_id=$1 AND category='device' AND entity=$2`,
		deviceID, entityPackage).Scan(&count); err != nil || count == 0 {
		return false, false
	}
	var exists bool
	if err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM device_records WHERE device_id=$1 AND category='device' AND entity=$2 AND key=$3)`,
		deviceID, entityPackage, pkg).Scan(&exists); err != nil {
		return false, false
	}
	return exists, true
}

// wakeIPAMDevice serves POST /api/ipam/wake (gated by wolUnlocked).
func (a *app) wakeIPAMDevice(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "wake_ipam_device") {
		return
	}
	var in struct {
		IP string `json:"ip"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil || net.ParseIP(strings.TrimSpace(in.IP)) == nil {
		writeError(w, http.StatusBadRequest, "a valid IP address is required")
		return
	}
	ip := strings.TrimSpace(in.IP)
	user := r.Context().Value(userContextKey).(authUser)
	if allowed, _ := wolRuns.allow(user.ID, time.Now()); !allowed {
		writeError(w, http.StatusTooManyRequests, "too many wake requests; wait a moment and try again")
		return
	}
	v, ok := a.loadIPAMView(w, r)
	if !ok {
		return
	}
	mac, routerID, routerName, found := wolLookupTarget(v, ip)
	if !found {
		writeError(w, http.StatusConflict, "this address has no stored lease or reservation with a MAC address on a managed router")
		return
	}
	// Package check first from stored facts.
	if hasPkg, known := a.deviceHasStoredPackage(r.Context(), routerID, wolPackage); known && !hasPkg {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":           "Wake on LAN needs the etherwake package on " + routerName + ".",
			"missing_package": wolPackage,
			"device_id":       routerID,
			"router_name":     routerName,
		})
		return
	}
	release, busy, err := claimDirectOp(r.Context(), a.db, routerID, "wol")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check the router")
		return
	}
	if busy != "" {
		writeError(w, http.StatusConflict, "the router is busy ("+busy+"); try again when that finishes")
		return
	}
	defer release()
	target, err := a.loadDeviceTarget(r.Context(), routerID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	hint := maskMAC(mac)
	if !a.recordToolRun(r.Context(), user.ID, routerID, "wol_wake", hint, "started", "") {
		writeError(w, http.StatusInternalServerError, "could not record the action in the audit log; nothing was run")
		return
	}
	session, err := openDeviceSession(r.Context(), target, wolTimeout)
	if err != nil {
		_ = a.recordToolRun(r.Context(), user.ID, routerID, "wol_wake", hint, "failed", "")
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	iface := wolDefBridge
	if !wolIfacePattern.MatchString(iface) {
		iface = wolDefBridge
	}
	res := session.runWrite(wolWakeOperation, map[string]any{"iface": iface, "mac": mac})
	if strings.Contains(res.Output, "missing_package") {
		_ = a.recordToolRun(r.Context(), user.ID, routerID, "wol_wake", hint, "missing_package", "")
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":           "Wake on LAN needs the etherwake package on " + target.Name + ".",
			"missing_package": wolPackage,
			"device_id":       routerID,
			"router_name":     target.Name,
		})
		return
	}
	outcome := "success"
	if res.Status != "ok" {
		outcome = "failed"
	}
	_ = a.recordToolRun(r.Context(), user.ID, routerID, "wol_wake", hint, outcome, "")
	if res.Status != "ok" {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the router could not send the Wake on LAN packet"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sent": true, "device_id": routerID, "router_name": target.Name})
}

// installWoLPackage serves POST /api/ipam/wake/install (admin only, gated by wolUnlocked).
// Extra package rule: requires typing the router's exact name, installs from signed index only,
// and refreshes stored package facts afterwards.
func (a *app) installWoLPackage(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "install_wol_package") {
		return
	}
	var in struct {
		DeviceID    string `json:"device_id"`
		ConfirmName string `json:"confirm_name"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil || !validUUID(strings.TrimSpace(in.DeviceID)) {
		writeError(w, http.StatusBadRequest, "a valid router device_id is required")
		return
	}
	deviceID := strings.ToLower(strings.TrimSpace(in.DeviceID))
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	if strings.TrimSpace(in.ConfirmName) != target.Name {
		writeError(w, http.StatusBadRequest, "type the router's exact name ("+target.Name+") to confirm installing etherwake")
		return
	}
	release, busy, err := claimDirectOp(r.Context(), a.db, deviceID, "wol_install")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check the router")
		return
	}
	if busy != "" {
		writeError(w, http.StatusConflict, "the router is busy ("+busy+"); try again when that finishes")
		return
	}
	defer release()
	user := r.Context().Value(userContextKey).(authUser)
	if !a.recordToolRun(r.Context(), user.ID, deviceID, "wol_install_etherwake", wolPackage, "started", "") {
		writeError(w, http.StatusInternalServerError, "could not record the action in the audit log; nothing was run")
		return
	}
	session, err := openDeviceSession(r.Context(), target, packageInstallTTL)
	if err != nil {
		_ = a.recordToolRun(r.Context(), user.ID, deviceID, "wol_install_etherwake", wolPackage, "failed", "")
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	res := session.runWrite(wolInstallOperation, nil)
	if res.Status != "ok" {
		_ = a.recordToolRun(r.Context(), user.ID, deviceID, "wol_install_etherwake", wolPackage, "failed", "")
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "could not install etherwake on " + target.Name + "; if a base package needs upgrading, update firmware first"})
		return
	}
	if pkgRes := session.run(refreshPackagesOperation); pkgRes.Status == "ok" {
		if pkgs := parseInstalledPackages(pkgRes.Output); pkgs != nil {
			a.ingestPackageFacts(context.WithoutCancel(r.Context()), ingestSourceApply, deviceID, pkgs)
		}
	}
	_ = a.recordToolRun(r.Context(), user.ID, deviceID, "wol_install_etherwake", wolPackage, "success", "")
	writeJSON(w, http.StatusOK, map[string]any{"installed": true, "package": wolPackage, "device_id": deviceID})
}

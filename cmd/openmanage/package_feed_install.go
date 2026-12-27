package main

import (
	"context"
	"net/http"
	"regexp"
	"strings"
)

// Installing packages by name from the device's own signed software feed. The names are the
// only request input that reaches the device, and each must match feedPackageName, so none
// can be an option, a path, a URL or shell syntax. The command is the shared guarded install:
// it refuses when another installed package would be upgraded, replaced or removed.

const feedPackageMax = 10

var feedPackageName = regexp.MustCompile(`^[a-z0-9][a-z0-9+._-]{0,63}$`)

// parseFeedPackages splits a space or comma separated list and rejects anything that is not a
// plain feed package name. A ".ipk" or ".apk" ending would make the package manager read a file.
func parseFeedPackages(s string) ([]string, bool) {
	seen := map[string]bool{}
	out := []string{}
	for _, n := range strings.Fields(strings.ReplaceAll(s, ",", " ")) {
		if !feedPackageName.MatchString(n) || strings.HasSuffix(n, ".ipk") || strings.HasSuffix(n, ".apk") {
			return nil, false
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out, len(out) > 0 && len(out) <= feedPackageMax
}

func feedPackageOperation(names []string) operation {
	return packageOperation("feed_package_install", "Install packages from the feed",
		feedInstallScript(strings.Join(names, " ")), packageInstallTTL)
}

// installFeedPackages serves POST /api/devices/{id}/feed-packages/install. Admin only, the
// administrator types the device name, and the install is audited.
func (a *app) installFeedPackages(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "install_feed_package") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		Packages    string `json:"packages"`
		ConfirmName string `json:"confirm_name"`
	}
	if err := decodeJSONBody(w, r, 2048, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid install request")
		return
	}
	names, ok := parseFeedPackages(in.Packages)
	if !ok {
		writeError(w, http.StatusBadRequest, "enter 1 to 10 package names, such as htop or luci-app-statistics")
		return
	}
	op := feedPackageOperation(names)
	if !requireOperationRoles(w, r, []operation{op}) {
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
	w, r, end, tracked := a.trackDevice(w, r, "feed_install", deviceID, target.Name, "Installing packages")
	if !tracked {
		return
	}
	defer end()
	releaseOp, claimed := a.claimOpsOrReply(w, r, "feed_package", deviceID)
	if !claimed {
		return
	}
	defer releaseOp()
	// A closed browser tab must not cut off a package manager half way through.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), packageJobTimeout)
	defer cancel()
	session, err := openDeviceSession(ctx, target, packageInstallTTL)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to the device")
		return
	}
	defer session.Close()
	tx, err := a.db.Begin(ctx)
	if err == nil {
		defer tx.Rollback(ctx)
		err = insertAuditEvent(ctx, tx, currentUser(r).ID, "device.feed_package.install", "device", deviceID, map[string]any{"packages": names})
		if err == nil {
			err = tx.Commit(ctx)
		}
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the install; nothing was installed")
		return
	}
	if res := session.runWriteFixed(op); res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "not installed: "+res.Error)
		return
	}
	// Keep what the device now says, so the Firmware page and Extra packages list the new
	// packages without a manual "Read from device".
	if inv := session.run(firmwareInventoryOperation); inv.Status == "ok" {
		if m, perr := parseFirmwareInventory(inv.Output); perr == nil {
			a.ingestManifestAndInventory(ctx, ingestSourceApply, deviceID, m)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"installed": names})
}

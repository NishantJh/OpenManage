package main

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// nrsyncdInstallOperation runs nrsyncd's remote installer on the device. It downloads
// the current upstream main-branch archive and installs it. The device needs internet access.
var nrsyncdInstallOperation = operation{
	Name: "nrsyncd_install", Label: "Install neighbor report sync",
	Class: operationWrite, Roles: []string{"admin"},
	Timeout: 120 * time.Second, OutputLimit: 64 * 1024,
	Audit:   auditTransactional,
	command: `sh -c 'set -eu; cd /tmp && rm -rf nrsyncd_install && mkdir nrsyncd_install && cd nrsyncd_install && wget -q https://github.com/Fail-Safe/nrsyncd/archive/refs/heads/main.tar.gz -O nrsyncd.tar.gz && tar xzf nrsyncd.tar.gz && cd nrsyncd-main && sh scripts/install.sh --deps-auto-yes --no-start 2>&1 && /etc/init.d/nrsyncd enable && /etc/init.d/nrsyncd start'`,
}

// nrsyncdUninstallOperation removes nrsyncd from the device.
var nrsyncdUninstallOperation = operation{
	Name: "nrsyncd_uninstall", Label: "Remove neighbor report sync",
	Class: operationWrite, Roles: []string{"admin"},
	Timeout: 30 * time.Second, OutputLimit: 8 * 1024,
	Audit:   auditTransactional,
	command: `sh -c '/etc/init.d/nrsyncd stop 2>/dev/null; /etc/init.d/nrsyncd disable 2>/dev/null; rm -f /etc/init.d/nrsyncd /usr/bin/nrsyncd /lib/nrsyncd_common.sh; echo done'`,
}

// nrsyncdVerifyOperation confirms nrsyncd is running.
var nrsyncdVerifyOperation = operation{
	Name: "nrsyncd_verify", Label: "Verify neighbor report sync",
	Class: operationRead, Roles: []string{"admin"},
	Timeout: healthCheckTimeout, OutputLimit: healthOutputLimit,
	Audit: auditBestEffort, command: "sh -c 'ubus call nrsyncd status >/dev/null 2>&1 && echo running || echo not_running'",
}

// nrsyncdNeighborsOperation reads nrsyncd's metrics file.
var nrsyncdNeighborsOperation = operation{
	Name: "nrsyncd_neighbors", Label: "Neighbor report counts",
	Class: operationRead, Roles: []string{"admin"},
	Timeout: healthCheckTimeout, OutputLimit: healthOutputLimit,
	Audit: auditBestEffort, command: "cat /tmp/nrsyncd_metrics 2>/dev/null || true",
}

// installNrsyncd installs nrsyncd on a device over a verified SSH session.
// Returns nil on success, or an error with a sanitized message.
func installNrsyncd(ctx context.Context, session *deviceSession) error {
	res := session.runWriteRaw(nrsyncdInstallOperation, nil)
	if res.Status != "ok" {
		return fmt.Errorf("could not install neighbor report sync: %s", res.Error)
	}
	// A non-zero remote exit status is already reported by runWriteRaw. Verify the
	// service separately; do not infer success from text printed by the installer.
	// Verify it's running.
	res = session.run(nrsyncdVerifyOperation)
	if res.Status != "ok" || strings.TrimSpace(res.Output) != "running" {
		return fmt.Errorf("neighbor report sync was installed but is not running")
	}
	return nil
}

// uninstallNrsyncd removes nrsyncd from a device over a verified SSH session.
func uninstallNrsyncd(ctx context.Context, session *deviceSession) error {
	res := session.runWriteRaw(nrsyncdUninstallOperation, nil)
	if res.Status != "ok" {
		return fmt.Errorf("could not remove neighbor report sync: %s", res.Error)
	}
	return nil
}

// installNrsyncdHandler serves POST /api/devices/{id}/nrsyncd. It installs and starts
// nrsyncd on the device over a verified SSH session.
func (a *app) installNrsyncdHandler(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	ctx := r.Context()
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	session, err := openDeviceSession(ctx, target, 120*time.Second)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to the device")
		return
	}
	defer session.Close()
	if err := installNrsyncd(ctx, session); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "installed"})
}

// uninstallNrsyncdHandler serves DELETE /api/devices/{id}/nrsyncd. It stops and removes
// nrsyncd from the device.
func (a *app) uninstallNrsyncdHandler(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	ctx := r.Context()
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	session, err := openDeviceSession(ctx, target, 30*time.Second)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to the device")
		return
	}
	defer session.Close()
	if err := uninstallNrsyncd(ctx, session); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

// nrsyncdStatusHandler serves GET /api/devices/{id}/nrsyncd. It reports whether nrsyncd
// is installed and running on the device.
func (a *app) nrsyncdStatusHandler(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin", "operator") {
		return
	}
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	ctx := r.Context()
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to the device")
		return
	}
	defer session.Close()
	// Check if nrsyncd is running using the existing session.
	res := session.run(nrsyncdVerifyOperation)
	running := res.Status == "ok" && strings.TrimSpace(res.Output) == "running"
	// Also read neighbor counts if running.
	neighbors := map[string]int{}
	if running {
		if n := a.readNrsyncdNeighbors(ctx, deviceID, session); n != nil {
			neighbors = n
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"installed": running,
		"neighbors": neighbors,
	})
}

// Returns nil if nrsyncd is not installed or the read fails.
func (a *app) readNrsyncdNeighbors(ctx context.Context, deviceID string, session *deviceSession) map[string]int {
	res := session.run(nrsyncdNeighborsOperation)
	if res.Status != "ok" {
		return nil
	}
	// Parse the metrics output: "neighbor_count_<iface>=<count>" lines.
	out := map[string]int{}
	for _, line := range strings.Split(res.Output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "neighbor_count_") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		iface := strings.TrimPrefix(parts[0], "neighbor_count_")
		count, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil {
			continue
		}
		out[iface] = count
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

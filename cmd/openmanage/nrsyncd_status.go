package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"
)

// nrsyncdVerifyOperation confirms nrsyncd is running.
var nrsyncdVerifyOperation = operation{
	Name: "nrsyncd_verify", Label: "Verify neighbor report sync",
	Class: operationRead, Roles: rolesAdmin,
	Timeout: healthCheckTimeout, OutputLimit: healthOutputLimit,
	Audit: auditBestEffort, command: "sh -c 'ubus call nrsyncd status >/dev/null 2>&1 && echo running || echo not_running'",
}

// nrsyncdNeighborsOperation reads nrsyncd's metrics file.
var nrsyncdNeighborsOperation = operation{
	Name: "nrsyncd_neighbors", Label: "Neighbor report counts",
	Class: operationRead, Roles: rolesAdmin,
	Timeout: healthCheckTimeout, OutputLimit: healthOutputLimit,
	Audit: auditBestEffort, command: "cat /tmp/nrsyncd_metrics 2>/dev/null || true",
}

// nrsyncdStatusHandler serves GET /api/devices/{id}/nrsyncd. It reports whether nrsyncd
// is installed and running on the device.
func (a *app) nrsyncdStatusHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "nrsyncd_status_handler") {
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
	session, err := openPooledDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to the device")
		return
	}
	defer session.Close()
	// Check if nrsyncd is running using the existing session.
	res := session.run(nrsyncdVerifyOperation)
	if res.Status != "ok" {
		// No answer is not "not running": keep what is stored.
		writeError(w, http.StatusBadGateway, "could not read 802.11k sync status from the device")
		return
	}
	running := strings.TrimSpace(res.Output) == "running"
	// Also read neighbor counts if running.
	neighbors := map[string]int{}
	if running {
		if n := a.readNrsyncdNeighbors(ctx, deviceID, session); n != nil {
			neighbors = n
		}
	}
	a.ingestNeighSync(ctx, ingestSourceManual, deviceID, running, neighbors)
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

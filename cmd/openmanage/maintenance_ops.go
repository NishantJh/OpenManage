package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"
)

// Named maintenance operations (plan.md section 1): a short, fixed list of one-click
// actions on a device. Callers pick a name; the command text is server-owned and takes
// no parameters, so there is no way to run anything else. Disruptive ones need an
// explicit opt-in, and a reboot also needs the device name typed.

const maintenanceTimeout = 30 * time.Second

type maintenanceOp struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Disruptive  bool   `json:"disruptive"`
	NeedsName   bool   `json:"needs_name"` // reboot: type the device name to confirm
	DropsLink   bool   `json:"-"`          // may close the SSH link itself; a dropped link counts as sent
	Admin       bool   `json:"-"`          // admin only; otherwise admin and operator
	op          operation
}

func maintenanceOperation(name, label, command string) operation {
	return operation{
		Name: name, Label: label, Class: operationWrite, Roles: []string{"admin", "operator"},
		Timeout: maintenanceTimeout, OutputLimit: healthOutputLimit, Audit: auditBestEffort,
		command: command,
	}
}

var maintenanceOps = []maintenanceOp{
	{Name: "restart_dnsmasq", Label: "Restart DHCP and DNS",
		Description: "Restarts dnsmasq. DHCP and DNS pause for a few seconds; Wi-Fi clients stay connected.",
		op:          maintenanceOperation("restart_dnsmasq", "Restart DHCP and DNS", "/etc/init.d/dnsmasq restart")},
	{Name: "reload_firewall", Label: "Reload firewall", Disruptive: true,
		Description: "Re-applies the firewall rules. Open connections may reset briefly, including this one.",
		op:          maintenanceOperation("reload_firewall", "Reload firewall", "/etc/init.d/firewall reload")},
	{Name: "restart_wifi", Label: "Restart Wi-Fi", Disruptive: true, DropsLink: true,
		Description: "Reloads the radios. Every Wi-Fi client on this device disconnects and reconnects.",
		op:          maintenanceOperation("restart_wifi", "Restart Wi-Fi", "wifi reload")},
	{Name: "reboot", Label: "Reboot device", Disruptive: true, NeedsName: true, Admin: true, DropsLink: true,
		Description: "Restarts the device. It is offline for a minute or two and all clients disconnect.",
		op:          maintenanceOperation("reboot", "Reboot device", "(sleep 2; reboot) >/dev/null 2>&1 &")},
}

func findMaintenanceOp(name string) (maintenanceOp, bool) {
	for _, m := range maintenanceOps {
		if m.Name == name {
			return m, true
		}
	}
	return maintenanceOp{}, false
}

type maintenanceRequest struct {
	Op                string `json:"op"`
	ConfirmDisruptive bool   `json:"confirm_disruptive"`
	ConfirmName       string `json:"confirm_name"`
}

// checkMaintenanceRequest says why a request must be refused before touching the device.
func checkMaintenanceRequest(m maintenanceOp, role, deviceName string, in maintenanceRequest) (int, string) {
	if m.Admin && role != "admin" {
		return http.StatusForbidden, "insufficient role for this action"
	}
	if m.Disruptive && !in.ConfirmDisruptive {
		return http.StatusBadRequest, "this action disconnects clients; tick the confirmation box"
	}
	if m.NeedsName && in.ConfirmName != deviceName {
		return http.StatusBadRequest, "type the device name to confirm"
	}
	return 0, ""
}

func (a *app) listMaintenanceOps(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin", "operator") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	out := []maintenanceOp{}
	for _, m := range maintenanceOps {
		if !m.Admin || user.Role == "admin" {
			out = append(out, m)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type maintenanceResponse struct {
	Op     string `json:"op"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

func (a *app) runMaintenanceOp(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !requireAnyRole(w, r, "admin", "operator") {
		return
	}
	var in maintenanceRequest
	if err := decodeJSONBody(w, r, deviceBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	m, ok := findMaintenanceOp(in.Op)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown maintenance action")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx, cancel := context.WithTimeout(r.Context(), 2*maintenanceTimeout)
	defer cancel()
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	if status, msg := checkMaintenanceRequest(m, user.Role, target.Name, in); status != 0 {
		writeError(w, status, msg)
		return
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		var dialErr *sshDialError
		reason := "ssh_or_host_key_failed"
		msg := "SSH connection or pinned host-key verification failed"
		if errors.As(err, &dialErr) {
			reason, msg = "connection_failed", "could not connect to the enrolled device over SSH"
		}
		a.recordMaintenance(ctx, user.ID, deviceID, target.Name, m.Name, "failed", reason)
		writeError(w, http.StatusBadGateway, msg)
		return
	}
	defer session.Close()

	// Record the intent first: no unaudited action runs on a device.
	if !a.recordMaintenance(ctx, user.ID, deviceID, target.Name, m.Name, "started", "") {
		writeError(w, http.StatusInternalServerError, "could not record the action in the audit log; nothing was run")
		return
	}
	result := session.runWrite(m.op, struct{}{})
	// A reboot or Wi-Fi reload can cut the SSH link itself. A dropped link on those is
	// reported as sent; any other failure stays a failure.
	if m.DropsLink && result.Error == errConnectionDropped {
		result = operationResult{Name: result.Name, Label: result.Label, Status: "ok"}
	}
	outcome := "success"
	if result.Status != "ok" {
		outcome = "failed"
	}
	if !a.recordMaintenance(ctx, user.ID, deviceID, target.Name, m.Name, outcome, result.Error) {
		log.Printf("maintenance outcome audit failed: %s", m.Name)
	}
	if result.Status != "ok" {
		writeJSON(w, http.StatusBadGateway, maintenanceResponse{Op: m.Name, Status: "error", Error: result.Error})
		return
	}
	writeJSON(w, http.StatusOK, maintenanceResponse{Op: m.Name, Status: "ok"})
}

// recordMaintenance writes a secret-free audit record and says whether it was stored.
func (a *app) recordMaintenance(ctx context.Context, userID, deviceID, deviceName, op, outcome, reason string) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return false
	}
	defer tx.Rollback(ctx)
	if err = insertAuditEvent(ctx, tx, userID, "device.maintenance."+op, "device", deviceID,
		map[string]string{"device_name": deviceName, "outcome": outcome, "reason": reason}); err != nil {
		return false
	}
	return tx.Commit(ctx) == nil
}

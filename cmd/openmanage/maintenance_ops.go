package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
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
	NeedsName   bool   `json:"needs_name"` // reboot, factory reset: type the device name to confirm
	// Erases means the device loses its settings and password and leaves OpenManage until it is
	// set up again; it needs its own explicit confirmation and a recent encrypted backup offer.
	Erases    bool   `json:"erases"`
	DropsLink bool   `json:"-"` // may close the SSH link itself; a dropped link counts as sent
	Admin     bool   `json:"-"` // admin only; otherwise admin and operator
	Service   string `json:"-"` // empty means always available; otherwise the service must be running
	op        operation
}

func maintenanceOperation(name, label, command string) operation {
	return operation{
		Name: name, Label: label, Class: operationWrite, Roles: rolesOperate,
		Timeout: maintenanceTimeout, OutputLimit: healthOutputLimit, Audit: auditBestEffort,
		command: command,
	}
}

var maintenanceOps = []maintenanceOp{
	{Name: "restart_dnsmasq", Label: "Restart DHCP and DNS", Service: "dnsmasq",
		Description: "Restarts dnsmasq. DHCP and DNS pause for a few seconds; Wi-Fi clients stay connected.",
		op:          maintenanceOperation("restart_dnsmasq", "Restart DHCP and DNS", "/etc/init.d/dnsmasq restart")},
	{Name: "reload_firewall", Label: "Reload firewall", Disruptive: true, Service: "firewall",
		Description: "Re-applies the firewall rules. Open connections may reset briefly, including this one.",
		op:          maintenanceOperation("reload_firewall", "Reload firewall", "/etc/init.d/firewall reload")},
	{Name: "restart_wifi", Label: "Restart Wi-Fi", Disruptive: true, DropsLink: true, Service: "wifi",
		Description: "Reloads the radios. Every Wi-Fi client on this device disconnects and reconnects.",
		op:          maintenanceOperation("restart_wifi", "Restart Wi-Fi", "wifi reload")},
	{Name: "factory_reset", Label: "Reset device to factory settings", NeedsName: true, Erases: true, Admin: true, DropsLink: true,
		Description: "Erases every setting, Wi-Fi network and password on the device, then restarts it. " +
			"The device leaves OpenManage until you set it up again.",
		// firstboot is the stock OpenWrt reset script (it ships in base-files, not BusyBox). It is
		// detached so its exit status reaches us before the link drops.
		op: maintenanceOperation("factory_reset", "Reset device to factory settings",
			"(sleep 2; firstboot -y && reboot) >/dev/null 2>&1 &")},
	{Name: "reboot", Label: "Reboot device", Disruptive: true, NeedsName: true, Admin: true, DropsLink: true,
		Description: "Restarts the device. It is offline for a minute or two and all clients disconnect.",
		op:          maintenanceOperation("reboot", "Reboot device", "(sleep 2; reboot) >/dev/null 2>&1 &")},
}

// maintenanceServiceOperation is one fixed, read-only probe. It reports only services
// that are actually enabled and running, so a device without DHCP/DNS does not offer
// a restart button for a service it does not run. The firewall counts only when its rules
// are loaded (fw4 table or fw3 zone chains): an access point can have the init script
// enabled while the firewall is off, and "reload" then errors.
var maintenanceServiceOperation = withTimeout(healthDetailTimeout, readOperation("maintenance_services", "Running services",
	`for s in dnsmasq; do [ -x /etc/init.d/$s ] && /etc/init.d/$s enabled && /etc/init.d/$s running && echo "svc $s up"; done; `+
		`if [ -x /etc/init.d/firewall ] && /etc/init.d/firewall enabled; then `+
		`if nft list table inet fw4 >/dev/null 2>&1 || iptables -w -S 2>/dev/null | grep -q '^-N zone_'; then echo "svc firewall up"; fi; fi; `+
		`if grep -q '^config wifi-device' /etc/config/wireless 2>/dev/null; then `+
		`if pidof hostapd >/dev/null 2>&1 || pidof wpad >/dev/null 2>&1; then echo "svc wifi up"; fi; fi; true`))

func parseMaintenanceServices(out string) map[string]bool {
	services := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 3 && f[0] == "svc" && f[2] == "up" {
			services[f[1]] = true
		}
	}
	return services
}

func maintenanceOpsFor(role string, services map[string]bool) []maintenanceOp {
	out := []maintenanceOp{}
	for _, m := range maintenanceOps {
		if m.Admin && !canDo(role, "run_admin_maintenance") {
			continue
		}
		if m.Service != "" && !services[m.Service] {
			continue
		}
		out = append(out, m)
	}
	return out
}

func (a *app) listDeviceMaintenanceOps(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !require(w, r, "list_device_maintenance_ops") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not read the device services over SSH")
		return
	}
	defer session.Close()
	res := session.run(maintenanceServiceOperation)
	if res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "could not read the device services")
		return
	}
	services := parseMaintenanceServices(res.Output)
	a.ingestServices(ctx, ingestSourceRefresh, deviceID, services)
	writeJSON(w, http.StatusOK, maintenanceOpsFor(user.Role, services))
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
	ConfirmPhysical   bool   `json:"confirm_physical"` // factory reset only: the user is at the device with its LAN cable unplugged
	ConfirmErase      bool   `json:"confirm_erase"`    // factory reset only: the user accepted that the device is wiped
	AdminPassword     string `json:"admin_password"`   // reboot and factory reset: re-check: re-check of the signed-in user's password
}

// checkMaintenanceRequest says why a request must be refused before touching the device.
func checkMaintenanceRequest(m maintenanceOp, role, deviceName string, in maintenanceRequest) (int, string) {
	if m.Admin && !canDo(role, "run_admin_maintenance") {
		return http.StatusForbidden, "insufficient role for this action"
	}
	if m.Disruptive && !in.ConfirmDisruptive {
		return http.StatusBadRequest, "this action disconnects clients; tick the confirmation box"
	}
	if m.Erases && !in.ConfirmErase {
		return http.StatusBadRequest, "tick the box to confirm that the device is erased and leaves OpenManage"
	}
	if m.Erases && !in.ConfirmPhysical {
		return http.StatusBadRequest, "a reset device starts as 192.168.1.1 with its own DHCP server, which breaks a home LAN; " +
			"reset it only when you are at the device with its LAN cable unplugged, and tick the box to confirm"
	}
	if m.NeedsName && in.ConfirmName != deviceName {
		return http.StatusBadRequest, "type the device name to confirm"
	}
	return 0, ""
}

func (a *app) listMaintenanceOps(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_maintenance_ops") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	out := []maintenanceOp{}
	for _, m := range maintenanceOps {
		if !m.Admin || canDo(user.Role, "run_admin_maintenance") {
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
	if !require(w, r, "run_maintenance_op") {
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
	if m.Name == "reboot" || m.Erases {
		if !canDo(user.Role, "run_admin_maintenance") {
			writeError(w, http.StatusForbidden, "insufficient role for this action")
			return
		}
		if m.Erases && !a.verifyUserPassword(w, r, user.ID, in.AdminPassword, "your password is incorrect") {
			return
		}
	}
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
	releaseOp, claimed := a.claimOpsOrReply(w, r, "maintenance", deviceID)
	if !claimed {
		return
	}
	defer releaseOp()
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

	// A stale page can still ask for an action the device cannot do (for example a firewall
	// reload on an access point whose firewall is off), so check the service again.
	if m.Service != "" {
		probe := session.run(maintenanceServiceOperation)
		if probe.Status == "ok" {
			services := parseMaintenanceServices(probe.Output)
			a.ingestServices(ctx, ingestSourceRefresh, deviceID, services)
			if !services[m.Service] {
				writeError(w, http.StatusConflict, "this device does not run that service, so there is nothing to "+strings.ToLower(m.Label)+"; nothing was changed")
				return
			}
		}
	}

	// Record the intent first: no unaudited action runs on a device.
	startNote := ""
	if m.Erases {
		// The audit log says whether a restorable backup existed when the device was wiped.
		var backups int
		startNote = "no_backup_on_file"
		if err := a.db.QueryRow(ctx, `SELECT count(*) FROM device_backups WHERE device_id=$1 AND last_verified_at > NOW() - INTERVAL '24 hours'`, deviceID).Scan(&backups); err != nil {
			writeError(w, http.StatusInternalServerError, "could not check for a recent backup; nothing was run")
			return
		}
		if backups == 0 {
			writeError(w, http.StatusConflict, "no backup from the last 24 hours; use Back up first, then reset")
			return
		}
		startNote = "backup_on_file"
	}
	if !a.recordMaintenance(ctx, user.ID, deviceID, target.Name, m.Name, "started", startNote) {
		writeError(w, http.StatusInternalServerError, "could not record the action in the audit log; nothing was run")
		return
	}
	result := session.runWriteFixed(m.op)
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

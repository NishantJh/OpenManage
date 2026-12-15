package main

// L19 Services: the init scripts on a device (LuCI System > Startup). The list is read with
// the rest of Status and stored as `device / service` records. Start, stop, restart, enable
// and disable are typed write operations: the service name is checked in Go and again by a
// case pattern on the device, and only scripts that use rc.common are ever run. Services that
// carry the link OpenManage uses are refused, so a click cannot lock the device out.

import (
	"context"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	entityStatusService  = "service"
	serviceReadLimit     = 32 * 1024
	serviceActionTimeout = 30 * time.Second
	maxServiceRows       = 300
)

// statusServicesOperation lists init scripts. It only runs scripts whose first line names
// rc.common, because those answer `running` without side effects; a custom script that does
// not use rc.common could treat any word as "start".
var statusServicesOperation = operation{
	Name: "status_services", Label: "Read services", Class: operationRead, Roles: rolesOperate,
	Timeout: statusReadTimeout, OutputLimit: serviceReadLimit, Audit: auditBestEffort,
	command: `for f in /etc/init.d/*; do [ -f "$f" ] && [ -x "$f" ] || continue; ` +
		`head -n 1 "$f" 2>/dev/null | grep -q rc.common || continue; n=${f##*/}; e=0; r=0; ` +
		`k=0; ls /etc/rc.d/S[0-9][0-9]"$n" >/dev/null 2>&1 && e=1; ` +
		`[ $e = 0 ] && ls /etc/rc.d/K[0-9][0-9]"$n" >/dev/null 2>&1 && k=1; ` +
		`a=0; "$f" running >/dev/null 2>&1 && r=1 && a=1; ` +
		`[ $a = 0 ] && ubus call service list "{\"name\":\"$n\"}" 2>/dev/null | jsonfilter -e "@['$n']" 2>/dev/null | grep -q . && a=1; ` +
		`echo "$n $e $r $a $k"; done`,
}

// serviceActionOperation takes {"name","action"} on stdin. The case patterns repeat the Go
// checks; the script must exist, be executable and use rc.common.
var serviceActionOperation = operation{
	Name: "service_action", Label: "Change a service", Class: operationWrite, Roles: rolesAdmin,
	Timeout: serviceActionTimeout, OutputLimit: 2 * 1024, Audit: auditTransactional,
	command: `read -r p && n=$(printf '%s' "$p" | jsonfilter -e '@.name' 2>/dev/null) && ` +
		`a=$(printf '%s' "$p" | jsonfilter -e '@.action' 2>/dev/null) && ` +
		`case "$n" in ""|*[!A-Za-z0-9._-]*|.*) exit 2 ;; esac; ` +
		`case "$a" in start|stop|restart|reload|enable|disable) ;; *) exit 2 ;; esac; ` +
		`f="/etc/init.d/$n"; [ -f "$f" ] && [ -x "$f" ] || exit 3; ` +
		`head -n 1 "$f" 2>/dev/null | grep -q rc.common || exit 3; ` +
		// Output goes to a file, not the SSH pipe: a service that leaves a helper running
		// (firewall start) would hold the pipe open and make this wait until the timeout.
		`t=$(mktemp /tmp/om-svc.XXXXXX) || exit 4; "$f" "$a" >"$t" 2>&1 </dev/null; c=$?; head -c 1500 "$t"; rm -f "$t"; echo "exit=$c"`,
}

var serviceNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

const (
	serviceSettleReads = 5
	serviceSettleWait  = 1200 * time.Millisecond
)

// serviceSettled reports whether the read-back shows what the action should have done.
// Reload has no visible effect, so it settles at once.
func serviceSettled(action string, s *statusService) bool {
	if s == nil {
		return true
	}
	switch action {
	case "start", "restart":
		return s.Running || s.Active
	case "stop":
		return !s.Running && !s.Active
	case "enable":
		return s.Enabled
	case "disable":
		return !s.Enabled
	}
	return true
}

var serviceActions = map[string]bool{"start": true, "stop": true, "restart": true, "reload": true, "enable": true, "disable": true}

// Services that carry OpenManage's own link or keep the device booting. Nothing here may be
// stopped, restarted or turned off from the browser. Starting or enabling stays allowed.
var serviceLocked = map[string]bool{
	"network": true, "dropbear": true, "boot": true, "done": true, "log": true, "sysfixtime": true,
	"sysctl": true, "system": true, "urandom_seed": true, "umount": true, "procd": true,
}

// Stopping or turning these off removes protection; a restart stays allowed.
var serviceRestartOnly = map[string]bool{"firewall": true}

// serviceActionRefusal says why an action is not allowed, or "" when it is.
func serviceActionRefusal(name, action string) string {
	if !serviceNamePattern.MatchString(name) {
		return "that is not a valid service name"
	}
	if !serviceActions[action] {
		return "choose start, stop, restart, reload, enable or disable"
	}
	destructive := action == "stop" || action == "restart" || action == "disable"
	if serviceLocked[name] && destructive {
		return name + " carries the link OpenManage uses. Change it from Settings, which has a rollback timer."
	}
	if serviceRestartOnly[name] && (action == "stop" || action == "disable") {
		return name + " protects the network. You can restart it, not stop it or turn it off."
	}
	return ""
}

// serviceContextRefusal blocks stopping or disabling a service this particular device cannot do
// without: wpad/hostapd on a device whose own link or backhaul is wireless (mesh or Wi-Fi client
// uplink), and dnsmasq/odhcpd on a device that gives out DHCP and DNS. Nothing would bring it
// back from the browser, and the device or the whole house would drop off. Restart stays allowed.
func serviceContextRefusal(name, action, role string, dhcpHost bool, cfg uciConfig) string {
	if action != "stop" && action != "disable" {
		return ""
	}
	switch name {
	case "wpad", "hostapd", "wpa_supplicant":
		for _, s := range sectionsOfType(cfg, "wireless", "wifi-iface") {
			p := "wireless." + s
			if dis, ok := uciBoolValue(cfg[p+".disabled"]); ok && dis {
				continue
			}
			if m := cfg[p+".mode"]; m == "mesh" || m == "sta" {
				return name + " carries this device's own wireless link (mesh or Wi-Fi uplink). Stopping or turning it off would cut the device off from OpenManage. Change the link from Settings, which has a rollback timer."
			}
		}
	case "dnsmasq", "odhcpd":
		if dhcpHost || role == "router" {
			return name + " gives this network its addresses and DNS. Stopping it leaves every device without internet as leases expire. Change DHCP from Settings, which has a rollback timer."
		}
	}
	return ""
}

// serviceDeviceRefusal loads the device's role and stored configuration and applies
// serviceContextRefusal. Without a stored configuration only the DHCP rule can apply.
func (a *app) serviceDeviceRefusal(ctx context.Context, deviceID, name, action string) string {
	var role string
	var dhcpHost bool
	if err := a.db.QueryRow(ctx, `SELECT role,dhcp_host FROM devices WHERE id=$1`, deviceID).Scan(&role, &dhcpHost); err != nil {
		return ""
	}
	var cfg uciConfig
	if sc, ok, err := a.stateConfigOf(ctx, deviceID); err == nil && ok {
		cfg = sc.Cfg
	} else if (action == "stop" || action == "disable") && (name == "wpad" || name == "hostapd" || name == "wpa_supplicant") {
		// Fail closed: without the stored wireless config we cannot tell a mesh or Wi-Fi uplink.
		return name + " may carry this device's own wireless link, and its settings have not been read yet. Read the device settings first (Settings > Read now), then try again."
	}
	return serviceContextRefusal(name, action, role, dhcpHost, cfg)
}

type statusService struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Running bool   `json:"running"`
	// Active: registered with procd and not stopped, even with no process of its own
	// (firewall, sqm, system). `running` is false for these, so Running alone would show
	// them as Stopped. Running implies Active.
	Active bool `json:"active"`
	// StopOnly: the script has only a stop link (K), such as umount. It never starts at boot
	// and is never "running", so the list says it stops at shutdown instead of "Off".
	StopOnly bool `json:"stop_only,omitempty"`
	Locked   bool `json:"locked"`
}

// parseStatusServices reads "name enabled running" lines. Bad names and lines are dropped.
func parseStatusServices(out string) []statusService {
	services := []statusService{}
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || len(f) > 5 || !serviceNamePattern.MatchString(f[0]) || seen[f[0]] {
			continue
		}
		seen[f[0]] = true
		services = append(services, statusService{Name: f[0], Enabled: f[1] == "1", Running: f[2] == "1", Active: f[2] == "1" || (len(f) >= 4 && f[3] == "1"), StopOnly: len(f) == 5 && f[4] == "1" && f[2] != "1", Locked: serviceLocked[f[0]]})
		if len(services) >= maxServiceRows {
			break
		}
	}
	sort.Slice(services, func(i, j int) bool { return services[i].Name < services[j].Name })
	return services
}

func serviceRecords(list []statusService) []deviceRecord {
	recs := make([]deviceRecord, 0, len(list))
	for _, s := range list {
		recs = append(recs, deviceRecord{Category: "device", Entity: entityStatusService, Key: s.Name,
			Fields: map[string]string{"enabled": strconv.FormatBool(s.Enabled), "running": strconv.FormatBool(s.Running), "active": strconv.FormatBool(s.Active || s.Running), "stop_only": strconv.FormatBool(s.StopOnly)}})
	}
	return recs
}

// changeDeviceService serves POST /api/devices/{id}/services. Admin only. The action is
// audited before it runs, and a failed audit stops it.
func (a *app) changeDeviceService(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "change_device_service") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name   string `json:"name"`
		Action string `json:"action"`
	}
	if err := decodeJSONBody(w, r, 2*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if msg := serviceActionRefusal(in.Name, in.Action); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := a.serviceDeviceRefusal(r.Context(), deviceID, in.Name, in.Action); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if allowed, retryAfter := toolRuns.allow(user.ID, time.Now()); !allowed {
		secs := int(retryAfter.Seconds() + 0.5)
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeError(w, http.StatusTooManyRequests, "too many actions; wait a moment and try again")
		return
	}
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	releaseOp, busy, err := claimDirectOp(r.Context(), a.db, deviceID, "service")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check the device")
		return
	}
	if busy != "" {
		writeError(w, http.StatusConflict, "the device is busy ("+busy+"); try again when that finishes")
		return
	}
	defer releaseOp()
	label := in.Action + " " + in.Name
	if !a.recordToolRun(r.Context(), user.ID, deviceID, "service", label, "started", "") {
		writeError(w, http.StatusInternalServerError, "could not record the action in the audit log; nothing was run")
		return
	}
	session, err := openDeviceSession(r.Context(), target, serviceActionTimeout)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	res := session.runWrite(serviceActionOperation, map[string]string{"name": in.Name, "action": in.Action})
	outcome := "success"
	if res.Status != "ok" {
		outcome = "failed"
	}
	_ = a.recordToolRun(r.Context(), user.ID, deviceID, "service", label, outcome, res.Error)
	if res.Status != "ok" {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the device could not " + in.Action + " " + in.Name})
		return
	}
	// Read the state back so the page shows what the device did, not what was asked. A
	// service takes a moment to settle (firewall start returns before its rules load), so read
	// again until the state matches the action or the short wait runs out.
	var service *statusService
	var latest []statusService
	for try := 0; try < serviceSettleReads; try++ {
		if try > 0 {
			select {
			case <-r.Context().Done():
				try = serviceSettleReads
			case <-time.After(serviceSettleWait):
			}
			if try >= serviceSettleReads {
				break
			}
		}
		read := session.run(statusServicesOperation)
		if read.Status != "ok" {
			continue
		}
		list := parseStatusServices(read.Output)
		service = nil
		for i := range list {
			if list[i].Name == in.Name {
				service = &list[i]
			}
		}
		if len(list) > 0 {
			latest = list
		}
		if serviceSettled(in.Action, service) {
			break
		}
	}
	if len(latest) > 0 {
		_ = a.ingestStatusSnapshot(r.Context(), ingestSourceManual, deviceID, statusSnapshot{ReadAt: time.Now().UTC(), Services: latest}, statusSections{Services: true})
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": in.Name, "action": in.Action, "service": service})
}

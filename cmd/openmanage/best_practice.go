package main

import (
	"context"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// Best-practice checks (plan pillar 7, section 14): read-only findings computed from
// each device's latest stored snapshot. Nothing here talks to a device or changes one.
// Secrets are never copied into a finding; only option names and plain-language text.

type practiceFinding struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Code       string `json:"code"`
	Severity   string `json:"severity"` // problem, warning, note
	Title      string `json:"title"`
	Reason     string `json:"reason"`
	// Fix is set when OpenManage can correct this through the Section 3 workflow.
	Fix *practiceFixInfo `json:"fix,omitempty"`
}

type practiceReport struct {
	Findings   []practiceFinding `json:"findings"`
	Dismissed  []practiceFinding `json:"dismissed"`
	NoSnapshot []string          `json:"devices_without_snapshot"`
	OldestSnap *time.Time        `json:"oldest_snapshot_at"`
	Checked    int               `json:"devices_checked"`
	// Offline lists devices the monitor last found unreachable. Since is the last time one
	// answered (last_seen_at only moves on a successful check), so it is when it dropped off.
	Offline []practiceOffline `json:"offline"`
	// Applied lists fixes from the last 30 days that can still be undone.
	Applied []appliedFix `json:"applied_fixes"`
}

type practiceOffline struct {
	DeviceID   string     `json:"device_id"`
	DeviceName string     `json:"device_name"`
	Role       string     `json:"role"`
	Since      *time.Time `json:"since"`
}

type practiceDevice struct {
	ID         string
	Name       string
	Role       string // access_point or router
	CapturedAt time.Time
	Cfg        uciConfig
	Status     string
	LastSeen   *time.Time
	WifiAbsent bool // the user hides Wi-Fi warnings for this device
}

var severityRank = map[string]int{"problem": 0, "warning": 1, "note": 2}

func analyzePractice(devices []practiceDevice) practiceReport {
	report := practiceReport{Findings: []practiceFinding{}, Dismissed: []practiceFinding{}, NoSnapshot: []string{}, Offline: []practiceOffline{}}
	for _, d := range devices {
		if d.Status == "offline" {
			report.Offline = append(report.Offline, practiceOffline{DeviceID: d.ID, DeviceName: d.Name, Role: d.Role, Since: d.LastSeen})
		}
		if d.Cfg == nil {
			report.NoSnapshot = append(report.NoSnapshot, d.Name)
			continue
		}
		report.Checked++
		if report.OldestSnap == nil || d.CapturedAt.Before(*report.OldestSnap) {
			t := d.CapturedAt
			report.OldestSnap = &t
		}
		for _, f := range practiceChecks(d) {
			if d.WifiAbsent && isWifiPracticeCode(f.Code) {
				continue
			}
			report.Findings = append(report.Findings, f)
		}
	}
	sort.SliceStable(report.Findings, func(i, j int) bool {
		a, b := report.Findings[i], report.Findings[j]
		if severityRank[a.Severity] != severityRank[b.Severity] {
			return severityRank[a.Severity] < severityRank[b.Severity]
		}
		return a.DeviceName < b.DeviceName
	})
	return report
}

// applyDismissals moves findings an administrator dismissed (keyed device ID + code) from
// Findings to Dismissed, so they stay visible and can be restored.
func applyDismissals(report *practiceReport, dismissed map[[2]string]bool) {
	kept := []practiceFinding{}
	for _, f := range report.Findings {
		if dismissed[[2]string{f.DeviceID, f.Code}] {
			report.Dismissed = append(report.Dismissed, f)
		} else {
			kept = append(kept, f)
		}
	}
	report.Findings = kept
}

var practiceCodeRe = regexp.MustCompile(`^[A-Za-z0-9_:.@\[\]-]{1,80}$`)

// sectionsOfType lists section names of one type in a package, sorted.
func sectionsOfType(cfg uciConfig, pkg, typ string) []string {
	var names []string
	for path, v := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) == 2 && parts[0] == pkg && v == typ {
			names = append(names, parts[1])
		}
	}
	sort.Strings(names)
	return names
}

func practiceChecks(d practiceDevice) []practiceFinding {
	var out []practiceFinding
	add := func(code, severity, title, reason string) {
		out = append(out, practiceFinding{DeviceID: d.ID, DeviceName: d.Name, Code: code, Severity: severity, Title: title, Reason: reason})
	}
	cfg := d.Cfg

	// Any device: time sync.
	if cfg["system.ntp"] == "timeserver" {
		if on, ok := uciBoolValue(cfg["system.ntp.enabled"]); ok && !on {
			add("ntp_off", "warning", "Time sync is turned off", "Without the right time, logs are misleading and Wi-Fi security certificates can fail.")
		}
	}

	if d.Role == "access_point" {
		if cfg["dhcp.lan"] == "dhcp" {
			if ignore, ok := uciBoolValue(cfg["dhcp.lan.ignore"]); !ok || !ignore {
				add("ap_dhcp_on", "warning", "This access point hands out addresses (DHCP)",
					"Two DHCP servers on one network give clients conflicting addresses. Turn it off unless this is deliberate.")
			}
		}
	}

	if d.Role == "router" {
		for _, name := range sectionsOfType(cfg, "firewall", "zone") {
			p := "firewall." + name
			if cfg[p+".name"] != "wan" {
				continue
			}
			in := strings.ToUpper(cfg[p+".input"])
			if in != "REJECT" && in != "DROP" {
				add("wan_input_open", "problem", "The internet side accepts incoming connections",
					"The WAN zone should reject incoming traffic by default, so nothing on the internet can reach the device.")
			}
		}
		for _, name := range sectionsOfType(cfg, "dropbear", "dropbear") {
			if cfg["dropbear."+name+".Interface"] == "" {
				add("ssh_all_interfaces", "warning", "SSH listens on every network",
					"Limit SSH to the home network so it is not reachable from the internet side.")
				break
			}
		}
		if on, ok := uciBoolValue(cfg["upnpd.config.enabled"]); ok && on {
			add("upnp_on", "note", "UPnP is on", "UPnP lets any device on the network open ports to the internet. Keep it on only if something needs it.")
		}
	}

	if d.Role == "access_point" {
		for _, name := range meshSections(cfg) {
			add("mesh_on_ap:"+name, "note", "Wireless meshing is on",
				"Meshing uses airtime and adds latency. If this access point has a cable to the router, turn it off. Keep it if this access point uses Wi-Fi as its link.")
		}
	}

	// Wi-Fi networks that clients can join.
	radiosNoCountry := map[string]bool{}
	for _, name := range sectionsOfType(cfg, "wireless", "wifi-iface") {
		p := "wireless." + name
		if m := cfg[p+".mode"]; m != "" && m != "ap" {
			continue
		}
		if dis, ok := uciBoolValue(cfg[p+".disabled"]); ok && dis {
			continue
		}
		ssid := cfg[p+".ssid"]
		enc := strings.ToLower(cfg[p+".encryption"])
		radio := cfg[p+".device"]
		if cfg["wireless."+radio+".country"] == "" {
			radiosNoCountry[radio] = true
		}
		switch {
		case enc == "" || enc == "none":
			add("wifi_open:"+name, "problem", "Wi-Fi network \""+ssid+"\" has no password",
				"Anyone nearby can join and read unprotected traffic. Use WPA2 or WPA3 unless it is a deliberate open network.")
		case strings.HasPrefix(enc, "wep") || enc == "psk" || strings.HasPrefix(enc, "psk+") || strings.HasPrefix(enc, "wpa+") || enc == "wpa":
			add("wifi_weak:"+name, "problem", "Wi-Fi network \""+ssid+"\" uses outdated security",
				"WEP and WPA1 can be broken in minutes. Use WPA2 or WPA3.")
		case strings.HasPrefix(enc, "psk2") || enc == "sae-mixed":
			if pmf, _ := uciBoolValue(cfg[p+".ieee80211w"]); !pmf && cfg[p+".ieee80211w"] != "2" {
				add("wifi_no_pmf:"+name, "note", "Wi-Fi network \""+ssid+"\" has no management-frame protection",
					"802.11w stops forged disconnect messages. Set it to optional so older phones still join.")
			}
		}
	}
	radios := make([]string, 0, len(radiosNoCountry))
	for r := range radiosNoCountry {
		radios = append(radios, r)
	}
	sort.Strings(radios)
	for _, r := range radios {
		add("wifi_country:"+r, "warning", "No country code on "+r,
			"The country code sets legal channels and power. Without it the radio may use a restrictive default.")
	}
	for _, name := range sectionsOfType(cfg, "wireless", "wifi-device") {
		p := "wireless." + name
		if cfg[p+".band"] == "2g" && strings.Contains(strings.ToUpper(cfg[p+".htmode"]), "40") {
			add("wifi_wide_2g:"+name, "note", "Wide channel on the 2.4 GHz radio "+name,
				"40 MHz channels on 2.4 GHz overlap with neighbours and often slow everyone down. 20 MHz is usually better.")
		}
	}
	for i := range out {
		if _, info, ok := practiceFix(cfg, out[i].Code); ok {
			out[i].Fix = &info
		}
	}
	return out
}

// practiceCheck serves GET /api/settings/best-practice. It decrypts stored snapshots, so
// like the other configuration reads it is admin-only.
func (a *app) practiceCheck(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{configExportOperation}) {
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "server encryption key is not configured")
		return
	}
	devices, status, msg := a.loadPracticeDevices(r.Context(), key)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	report := analyzePractice(devices)
	rows, err := a.db.Query(r.Context(), `SELECT device_id::text, code FROM best_practice_dismissals`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load dismissed checks")
		return
	}
	defer rows.Close()
	dismissed := map[[2]string]bool{}
	for rows.Next() {
		var id, code string
		if err := rows.Scan(&id, &code); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load dismissed checks")
			return
		}
		dismissed[[2]string{id, code}] = true
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not load dismissed checks")
		return
	}
	applyDismissals(&report, dismissed)
	if report.Applied, err = a.loadAppliedFixes(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load applied fixes")
		return
	}
	writeJSON(w, http.StatusOK, report)
}

type dismissRequest struct {
	DeviceID string `json:"device_id"`
	Code     string `json:"code"`
}

// practiceDismiss serves POST (dismiss) and DELETE (restore) on
// /api/settings/best-practice/dismissals. Admin-only, audited, changes no device.
func (a *app) practiceDismiss(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "practice_dismiss") {
		return
	}
	var req dismissRequest
	if err := decodeJSONBody(w, r, 4096, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if !validUUID(req.DeviceID) || !practiceCodeRe.MatchString(req.Code) {
		writeError(w, http.StatusBadRequest, "invalid device or check")
		return
	}
	restore := r.Method == http.MethodDelete
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the change")
		return
	}
	defer tx.Rollback(ctx)
	action := "best_practice.dismissed"
	if restore {
		action = "best_practice.restored"
		_, err = tx.Exec(ctx, `DELETE FROM best_practice_dismissals WHERE device_id=$1 AND code=$2`, req.DeviceID, req.Code)
	} else {
		var tag pgconn.CommandTag
		tag, err = tx.Exec(ctx, `INSERT INTO best_practice_dismissals (device_id, code, dismissed_by)
			SELECT id, $2, $3 FROM devices WHERE id=$1 ON CONFLICT DO NOTHING`, req.DeviceID, req.Code, user.ID)
		if err == nil && tag.RowsAffected() == 0 {
			var exists bool
			if qerr := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devices WHERE id=$1)`, req.DeviceID).Scan(&exists); qerr == nil && !exists {
				writeError(w, http.StatusNotFound, "device not found")
				return
			}
		}
	}
	if err == nil {
		err = setUserFact(ctx, tx, ufDismissal, "best_practice:"+req.DeviceID+":"+req.Code, user.ID, restore)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, action, "device", req.DeviceID, map[string]string{"code": req.Code})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the change")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"dismissed": !restore})
}

func (a *app) loadPracticeDevices(ctx context.Context, key []byte) ([]practiceDevice, int, string) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, d.role, d.status, d.last_seen_at, d.wifi_absent
		FROM devices d JOIN device_credentials c ON c.device_id=d.id
		ORDER BY d.name`)
	if err != nil {
		return nil, http.StatusInternalServerError, "could not load devices"
	}
	var devices []practiceDevice
	var ids []string
	for rows.Next() {
		var d practiceDevice
		if err := rows.Scan(&d.ID, &d.Name, &d.Role, &d.Status, &d.LastSeen, &d.WifiAbsent); err != nil {
			rows.Close()
			return nil, http.StatusInternalServerError, "could not read devices"
		}
		devices = append(devices, d)
		ids = append(ids, d.ID)
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, http.StatusInternalServerError, "could not read devices"
	}
	configs, status, msg := a.loadStateConfigs(ctx, ids)
	if status != 0 {
		return nil, status, msg
	}
	for i := range devices {
		if sc, ok := configs[devices[i].ID]; ok {
			devices[i].Cfg, devices[i].CapturedAt = sc.Cfg, sc.CapturedAt
		}
	}
	return devices, 0, ""
}

// isWifiPracticeCode marks the findings that are about Wi-Fi, which the user hides per device.
func isWifiPracticeCode(code string) bool {
	return strings.HasPrefix(code, "wifi_") || strings.HasPrefix(code, "mesh_")
}

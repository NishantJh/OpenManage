package main

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Roaming only works when every access point and radio offers the same network with
// the same security. This check reads each device's latest stored configuration
// snapshot (no SSH, nothing is changed) and reports where the Wi-Fi setup differs.
// Passphrases are compared by keyed digest and are never returned.

type roamingMember struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Section    string `json:"section"`
	Band       string `json:"band"`
	Channel    string `json:"channel"`
	Encryption string `json:"encryption"`
	Disabled   bool   `json:"disabled"`
	FastRoam   bool   `json:"fast_roaming"`     // 802.11r
	Neighbors  bool   `json:"neighbor_reports"` // 802.11k
	Steering   bool   `json:"bss_transition"`   // 802.11v
	Domain     string `json:"mobility_domain"`
	ssid       string
	passDigest string
}

type roamingIssue struct {
	Level string `json:"level"` // problem: roaming will not work as expected; note: worth a look
	Code  string `json:"code"`
	Text  string `json:"text"`
}

type roamingNetwork struct {
	SSID    string          `json:"ssid"`
	Members []roamingMember `json:"members"`
	Issues  []roamingIssue  `json:"issues"`
	Uniform bool            `json:"uniform"`
}

type roamingDevice struct {
	ID         string
	Name       string
	CapturedAt time.Time
	Cfg        uciConfig
}

type roamingReport struct {
	Networks    []roamingNetwork `json:"networks"`
	NoSnapshot  []string         `json:"devices_without_snapshot"`
	OldestSnap  *time.Time       `json:"oldest_snapshot_at"`
	DeviceCount int              `json:"device_count"`
}

func analyzeRoaming(devices []roamingDevice, key []byte) roamingReport {
	report := roamingReport{Networks: []roamingNetwork{}, NoSnapshot: []string{}, DeviceCount: len(devices)}
	bySSID := map[string][]roamingMember{}
	apDevices := map[string]string{} // device id -> name, for devices that offer any network
	for _, d := range devices {
		if d.Cfg == nil {
			report.NoSnapshot = append(report.NoSnapshot, d.Name)
			continue
		}
		if report.OldestSnap == nil || d.CapturedAt.Before(*report.OldestSnap) {
			t := d.CapturedAt
			report.OldestSnap = &t
		}
		for _, m := range roamingMembers(d, key) {
			apDevices[d.ID] = d.Name
			bySSID[m.ssid] = append(bySSID[m.ssid], m)
		}
	}
	ssids := make([]string, 0, len(bySSID))
	for s := range bySSID {
		ssids = append(ssids, s)
	}
	sort.Strings(ssids)
	for _, ssid := range ssids {
		members := bySSID[ssid]
		sort.Slice(members, func(i, j int) bool {
			if members[i].DeviceName != members[j].DeviceName {
				return members[i].DeviceName < members[j].DeviceName
			}
			return members[i].Section < members[j].Section
		})
		n := roamingNetwork{SSID: ssid, Members: members, Issues: roamingIssues(members, apDevices)}
		n.Uniform = len(n.Issues) == 0
		report.Networks = append(report.Networks, n)
	}
	sort.Strings(report.NoSnapshot)
	return report
}

func roamingMembers(d roamingDevice, key []byte) []roamingMember {
	var out []roamingMember
	for path, typ := range d.Cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
			continue
		}
		get := func(opt string) string { return d.Cfg[path+"."+opt] }
		if mode := get("mode"); mode != "" && mode != "ap" {
			continue
		}
		ssid := get("ssid")
		if ssid == "" {
			continue
		}
		radio := "wireless." + get("device")
		m := roamingMember{
			DeviceID: d.ID, DeviceName: d.Name, Section: parts[1],
			Band: radioBand(d.Cfg, radio), Channel: d.Cfg[radio+".channel"],
			Encryption: get("encryption"), Disabled: get("disabled") == "1",
			FastRoam: get("ieee80211r") == "1", Neighbors: get("ieee80211k") == "1",
			Steering: get("ieee80211v") == "1" || get("bss_transition") == "1",
			Domain:   get("mobility_domain"),
		}
		m.ssid = ssid
		if pass := firstNonEmpty(get("key"), get("sae_password")); pass != "" {
			m.passDigest = keyedDigest(key, "openmanage:roaming-passphrase:v1", pass)
		}
		out = append(out, m)
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// radioBand names the band of a radio: the explicit option, else the legacy hwmode.
func radioBand(cfg uciConfig, radio string) string {
	if b := cfg[radio+".band"]; b != "" {
		return b
	}
	switch cfg[radio+".hwmode"] {
	case "11a":
		return "5g"
	case "11g", "11b":
		return "2g"
	}
	return ""
}

func label(m roamingMember) string {
	name := m.DeviceName
	if m.Band != "" {
		name += " (" + bandName(m.Band) + ")"
	}
	return name
}

func bandName(b string) string {
	switch b {
	case "2g":
		return "2.4 GHz"
	case "5g":
		return "5 GHz"
	case "6g":
		return "6 GHz"
	}
	return b
}

func join(names []string) string {
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// roamingIssues compares every radio that offers one network name.
func roamingIssues(members []roamingMember, apDevices map[string]string) []roamingIssue {
	var issues []roamingIssue
	add := func(level, code, text string) { issues = append(issues, roamingIssue{level, code, text}) }

	enc := map[string][]string{}
	pass := map[string][]string{}
	var off []string
	r := map[bool][]string{}
	k := map[bool][]string{}
	v := map[bool][]string{}
	domains := map[string][]string{}
	present := map[string]bool{}
	bands := map[string]bool{}
	for _, m := range members {
		present[m.DeviceID] = true
		if m.Band != "" {
			bands[m.Band] = true
		}
		enc[m.Encryption] = append(enc[m.Encryption], label(m))
		if m.Disabled {
			off = append(off, label(m))
		}
		if m.passDigest != "" {
			pass[m.passDigest] = append(pass[m.passDigest], label(m))
		}
		r[m.FastRoam] = append(r[m.FastRoam], label(m))
		k[m.Neighbors] = append(k[m.Neighbors], label(m))
		v[m.Steering] = append(v[m.Steering], label(m))
		if m.FastRoam {
			domains[m.Domain] = append(domains[m.Domain], label(m))
		}
	}
	if len(enc) > 1 {
		var parts []string
		for e, who := range enc {
			if e == "" {
				e = "none"
			}
			parts = append(parts, e+": "+join(who))
		}
		sort.Strings(parts)
		add("problem", "encryption_differs", "Security mode differs between radios ("+strings.Join(parts, "; ")+"). Phones may refuse to roam.")
	}
	if len(pass) > 1 {
		add("problem", "passphrase_differs", "The passphrase is not the same on every radio. Clients that know one will fail on another.")
	}
	if len(off) > 0 {
		add("note", "disabled", "Turned off on "+join(off)+".")
	}
	if len(r[true]) > 0 && len(r[false]) > 0 {
		add("problem", "fast_roaming_mixed", "Fast roaming (802.11r) is on for "+join(r[true])+" but off for "+join(r[false])+".")
	}
	if len(domains) > 1 {
		add("problem", "mobility_domain_differs", "Fast roaming uses different mobility domains, so it will not work between these radios.")
	}
	if len(k[true]) > 0 && len(k[false]) > 0 {
		add("note", "neighbor_reports_mixed", "Neighbour reports (802.11k) are on for "+join(k[true])+" but off for "+join(k[false])+".")
	}
	if len(v[true]) > 0 && len(v[false]) > 0 {
		add("note", "bss_transition_mixed", "Network steering (802.11v) is on for "+join(v[true])+" but off for "+join(v[false])+".")
	}
	var missing []string
	for id, name := range apDevices {
		if !present[id] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 && len(present) > 0 {
		add("note", "missing_on_device", "Not offered by "+join(missing)+".")
	}
	if len(bands) > 1 {
		perDevice := map[string]map[string]bool{}
		names := map[string]string{}
		for _, m := range members {
			if perDevice[m.DeviceID] == nil {
				perDevice[m.DeviceID] = map[string]bool{}
			}
			perDevice[m.DeviceID][m.Band] = true
			names[m.DeviceID] = m.DeviceName
		}
		var short []string
		for id, have := range perDevice {
			if len(have) < len(bands) {
				short = append(short, names[id])
			}
		}
		if len(short) > 0 {
			add("note", "band_missing", join(short)+" does not offer this network on every band the others do.")
		}
	}
	return issues
}

// loadRoamingDevices reads every enrolled device with its latest stored configuration snapshot
// (decrypted in memory only). A device without a usable snapshot has a nil Cfg. The returned
// message is a sanitized, user-facing error text and status code when it fails.
func (a *app) loadRoamingDevices(ctx context.Context) (devices []roamingDevice, key []byte, status int, msg string) {
	key, err := encryptionKey()
	if err != nil {
		return nil, nil, http.StatusServiceUnavailable, "server encryption key is not configured"
	}
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, s.captured_at, s.ciphertext
		FROM devices d JOIN device_credentials c ON c.device_id=d.id
		LEFT JOIN LATERAL (SELECT captured_at, ciphertext FROM config_snapshots
			WHERE device_id=d.id ORDER BY captured_at DESC, id DESC LIMIT 1) s ON TRUE
		ORDER BY d.name`)
	if err != nil {
		return nil, nil, http.StatusInternalServerError, "could not load devices"
	}
	defer rows.Close()
	for rows.Next() {
		var d roamingDevice
		var captured *time.Time
		var ciphertext []byte
		if err := rows.Scan(&d.ID, &d.Name, &captured, &ciphertext); err != nil {
			return nil, nil, http.StatusInternalServerError, "could not read devices"
		}
		if captured != nil && len(ciphertext) > 0 {
			text, err := openSecret(key, ciphertext, configSnapshotAAD(d.ID))
			if err != nil {
				return nil, nil, http.StatusInternalServerError, "a stored snapshot could not be decrypted; verify the configured encryption key"
			}
			if cfg, err := parseUCIExport(string(text)); err == nil {
				d.Cfg, d.CapturedAt = cfg, *captured
			}
		}
		devices = append(devices, d)
	}
	if rows.Err() != nil {
		return nil, nil, http.StatusInternalServerError, "could not read devices"
	}
	return devices, key, 0, ""
}

// roamingCheck serves GET /api/wifi/roaming-check. It decrypts stored snapshots, so it
// is admin-only like the other configuration reads.
func (a *app) roamingCheck(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{configExportOperation}) {
		return
	}
	devices, key, status, msg := a.loadRoamingDevices(r.Context())
	if msg != "" {
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusOK, analyzeRoaming(devices, key))
}

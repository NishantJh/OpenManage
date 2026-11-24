package main

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
)

// Roaming only works when every access point and radio offers the same network with
// the same security. This check reads each device's latest stored configuration
// snapshot (no SSH, nothing is changed) and reports where the Wi-Fi setup differs.
// Passphrases are compared by keyed digest and are never returned.

type roamingMember struct {
	DeviceID     string `json:"device_id"`
	DeviceName   string `json:"device_name"`
	Section      string `json:"section"`
	Band         string `json:"band"`
	Channel      string `json:"channel"`
	Encryption   string `json:"encryption"`
	Disabled     bool   `json:"disabled"`
	FastRoam     bool   `json:"fast_roaming"`     // 802.11r
	Neighbors    bool   `json:"neighbor_reports"` // 802.11k
	Steering     bool   `json:"bss_transition"`   // 802.11v
	Domain       string `json:"mobility_domain"`
	NeighborSync bool   `json:"neighbor_sync"` // nrsyncd installed and running
	// UplinkMedium comes from the connections store (C7d): cable or wifi_backhaul.
	UplinkMedium string `json:"uplink_medium,omitempty"`
	Live         bool   `json:"-"` // true when from a live read
	ssid         string
	passDigest   string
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
	// Excluded is true when the owner chose never to add roaming to this network.
	Excluded bool `json:"excluded"`
}

type roamingStaleDevice struct {
	Name       string     `json:"device_name"`
	CapturedAt *time.Time `json:"captured_at"`
}

type roamingReport struct {
	Networks    []roamingNetwork `json:"networks"`
	NoSnapshot  []string         `json:"devices_without_snapshot"`
	OldestSnap  *time.Time       `json:"oldest_snapshot_at"`
	DeviceCount int              `json:"device_count"`
	// The live fields are set only by POST /api/wifi/roaming-check/refresh.
	Live         bool                 `json:"live,omitempty"`
	CheckedAt    *time.Time           `json:"checked_at,omitempty"`
	LiveDevices  int                  `json:"live_devices,omitempty"`
	StaleDevices []roamingStaleDevice `json:"stale_devices,omitempty"`
}

// analyzeRoaming compares stored configurations. backhaul maps a device to its stored uplink
// medium (connections C7d); nil means no medium is known.
func analyzeRoaming(devices []roamingDevice, key []byte, backhaul map[string]string) roamingReport {
	report := roamingReport{Networks: []roamingNetwork{}, NoSnapshot: []string{}, DeviceCount: len(devices)}
	bySSID := map[string][]roamingMember{}
	apDevices := map[string]string{} // device id -> name, for devices that offer any network
	for _, d := range devices {
		if d.Cfg == nil {
			if d.Live {
				continue // a live device with no wireless configuration has nothing to compare
			}
			report.NoSnapshot = append(report.NoSnapshot, d.Name)
			continue
		}
		if !d.Live && (report.OldestSnap == nil || d.CapturedAt.Before(*report.OldestSnap)) {
			t := d.CapturedAt
			report.OldestSnap = &t
		}
		for _, m := range roamingMembers(d, key) {
			m.UplinkMedium = backhaul[d.ID]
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
	out := []roamingMember{}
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
			Steering:     get("ieee80211v") == "1" || get("bss_transition") == "1",
			Domain:       get("mobility_domain"),
			NeighborSync: d.NeighborSync,
			Live:         d.Live,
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

func radioBand(cfg uciConfig, radio string) string { return ucicfg.RadioBand(cfg, radio) }

func label(m roamingMember) string {
	name := m.DeviceName
	if m.Band != "" {
		name += " (" + bandName(m.Band) + ")"
	}
	return name
}

func bandName(b string) string { return ucicfg.BandLabel(b) }

func join(names []string) string {
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// roamingIssues compares every radio that offers one network name.
func roamingIssues(members []roamingMember, apDevices map[string]string) []roamingIssue {
	issues := []roamingIssue{}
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
	// neighbor_sync_missing: 802.11k is on for 2+ APs but nrsyncd (neighbor report sync)
	// is not running on any of them, so clients may not receive accurate neighbour lists.
	// Only check when we have live data (NeighborSync is only populated during a live refresh).
	hasLive := false
	for _, m := range members {
		if m.Live {
			hasLive = true
			break
		}
	}
	if hasLive && len(k[true]) >= 2 {
		hasSync := false
		for _, m := range members {
			if m.Neighbors && m.NeighborSync {
				hasSync = true
				break
			}
		}
		if !hasSync {
			add("note", "neighbor_sync_missing", "Neighbour reports (802.11k) are on for "+join(k[true])+" but neighbour report sync is not installed, so clients may not receive accurate neighbour lists. Install nrsyncd on these access points.")
		}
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
	// A Wi-Fi backhaul makes roaming to the cabled access points slower, whatever the
	// roaming options say. The medium comes from the connections store (C7d).
	backhaul := map[string]string{}
	for _, m := range members {
		if m.UplinkMedium == mediumWifiBackhaul {
			backhaul[m.DeviceID] = m.DeviceName
		}
	}
	if len(backhaul) > 0 {
		var names []string
		for _, name := range backhaul {
			names = append(names, name)
		}
		add("note", "wifi_backhaul", join(names)+" reach the router over Wi-Fi, so fast roaming between them and the cabled access points is limited.")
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

// roamingCheck serves GET /api/wifi/roaming-check. It decrypts stored snapshots, so it
// is admin-only like the other configuration reads.
func (a *app) roamingCheck(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{configExportOperation}) {
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "server encryption key is not configured")
		return
	}
	devices, status, msg := a.loadRoamingDevices(r.Context(), key)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	report := analyzeRoaming(devices, key, a.deviceMediums(r.Context()))
	excl, err := a.loadRoamingExcluded(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the excluded networks")
		return
	}
	applyRoamingExclusions(&report, excl)
	writeJSON(w, http.StatusOK, report)
}

// wirelessExportOperation reads only the wireless package. The roaming check needs the
// SSIDs, security modes, key digests and roaming flags, not the full configuration. The
// output can contain passphrases, so it is admin-only and never returned raw.
var wirelessExportOperation = operation{
	Name: "uci_export_wireless", Label: "Wi-Fi configuration export",
	Class: operationRead, Roles: rolesAdmin,
	Timeout: healthCheckTimeout, OutputLimit: 256 << 10,
	Audit: auditBestEffort, command: "uci export wireless",
}

// nrsyncdStatusOperation checks whether the 802.11k neighbor report sync daemon
// (nrsyncd) is installed and running on the device. It returns "installed" on
// success and "not_installed" otherwise.
var nrsyncdStatusOperation = operation{
	Name: "nrsyncd_status", Label: "Neighbor report sync status",
	Class: operationRead, Roles: rolesAdmin,
	Timeout: healthCheckTimeout, OutputLimit: healthOutputLimit,
	Audit: auditBestEffort, command: "sh -c 'ubus call nrsyncd status >/dev/null 2>&1 && echo installed || echo not_installed'",
}

// configuration live from every enrolled device, then returns the same comparison as GET.
// What it reads is stored as the newest snapshot (docs/device-data.md S0). A device that cannot be read
// keeps its last saved snapshot and is named in stale_devices. Admin-only.
func (a *app) refreshRoamingCheck(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{wirelessExportOperation}) {
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "server encryption key is not configured")
		return
	}
	devices, status, msg := a.loadRoamingDevices(r.Context(), key)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	checkedAt := time.Now().UTC()
	// Leave a few seconds of the request deadline for the response.
	liveCtx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	live, stale := a.readLiveRoamingDevices(liveCtx, devices)
	cancel()
	report := analyzeRoaming(live, key, a.deviceMediums(r.Context()))
	excl, err := a.loadRoamingExcluded(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the excluded networks")
		return
	}
	applyRoamingExclusions(&report, excl)
	report.Live = true
	report.CheckedAt = &checkedAt
	report.LiveDevices = len(live) - len(stale)
	if report.LiveDevices < 0 {
		report.LiveDevices = 0
	}
	report.StaleDevices = stale
	writeJSON(w, http.StatusOK, report)
}

// readLiveRoamingDevices reads at most three devices at a time. A failed read keeps the
// snapshot already loaded in devices and adds the device to stale.
func (a *app) readLiveRoamingDevices(ctx context.Context, devices []roamingDevice) ([]roamingDevice, []roamingStaleDevice) {
	return readLiveRoamingDevices(ctx, devices, a.readLiveWireless, a.readNrsyncdStatus)
}

func readLiveRoamingDevices(ctx context.Context, devices []roamingDevice, read func(context.Context, string) (uciConfig, string), readNrsyncd func(context.Context, string) bool) ([]roamingDevice, []roamingStaleDevice) {
	out := append([]roamingDevice(nil), devices...)
	type liveResult struct {
		cfg     uciConfig
		nrsyncd bool
		ok      bool
		at      time.Time
	}
	results := make([]liveResult, len(devices))
	const workers = 3
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i := range devices {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			cfg, msg := read(ctx, devices[i].ID)
			ns := false
			if msg == "" && readNrsyncd != nil {
				ns = readNrsyncd(ctx, devices[i].ID)
			}
			results[i] = liveResult{cfg: cfg, nrsyncd: ns, ok: msg == "", at: time.Now().UTC()}
		}()
	}
	wg.Wait()
	stale := []roamingStaleDevice{}
	for i := range out {
		if results[i].ok {
			out[i].Cfg = results[i].cfg
			out[i].CapturedAt = results[i].at
			out[i].Live = true
			out[i].NeighborSync = results[i].nrsyncd
			continue
		}
		out[i].Live = false
		var captured *time.Time
		if out[i].Cfg != nil {
			t := out[i].CapturedAt
			captured = &t
		}
		stale = append(stale, roamingStaleDevice{Name: out[i].Name, CapturedAt: captured})
	}
	sort.Slice(stale, func(i, j int) bool { return stale[i].Name < stale[j].Name })
	return out, stale
}

// readLiveWireless runs the fixed full configuration export over verified SSH, stores what it
// read (so a reload shows the same as Refresh) and parses it. The returned message is safe to
// show; the raw output never leaves this function.
func (a *app) readLiveWireless(ctx context.Context, deviceID string) (uciConfig, string) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		_, msg := targetError(err)
		return nil, msg
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		return nil, "could not open a verified SSH session"
	}
	defer session.Close()
	res := session.run(configExportOperation)
	if res.Status != "ok" {
		return nil, "could not read the Wi-Fi configuration"
	}
	cfg, err := parseUCIExport(res.Output)
	if err != nil {
		return nil, "the device did not return a readable Wi-Fi configuration"
	}
	// Best effort: the live answer is already in hand.
	_, fail := a.ingestConfigExportAs(ctx, ingestSourceRefresh, deviceID, "", false, res.Output)
	a.noteReadStored(ctx, deviceID, fail)
	return cfg, ""
}

// readNrsyncdStatus checks whether nrsyncd is installed and running on the device.
// Returns true if the daemon responds to ubus.
func (a *app) readNrsyncdStatus(ctx context.Context, deviceID string) bool {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return false
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		return false
	}
	defer session.Close()
	res := session.run(nrsyncdStatusOperation)
	running := res.Status == "ok" && strings.TrimSpace(res.Output) == "installed"
	if res.Status == "ok" {
		a.ingestNeighSync(ctx, ingestSourceRefresh, deviceID, running, nil)
	}
	return running
}

// non-zero status is the HTTP status for the returned message.
func (a *app) loadRoamingDevices(ctx context.Context, key []byte) ([]roamingDevice, int, string) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name
		FROM devices d JOIN device_credentials c ON c.device_id=d.id
		WHERE NOT d.wifi_absent
		ORDER BY d.name`)
	if err != nil {
		return nil, http.StatusInternalServerError, "could not load devices"
	}
	var devices []roamingDevice
	var ids []string
	for rows.Next() {
		var d roamingDevice
		if err := rows.Scan(&d.ID, &d.Name); err != nil {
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

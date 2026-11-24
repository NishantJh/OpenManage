package main

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Smart-home network preset (plan.md Section 12, R11; docs/wifi.md):
// 2.4 GHz only, WPA2 (psk2), PMF optional (ieee80211w=1), fast roaming off (ieee80211r=0,
// bss_transition=0), DTIM 3, automatically excluded from roaming profile runs.

var smartHomeNetPattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,32}$`)

type smartHomeDevicePlan struct {
	DeviceID   string   `json:"device_id"`
	DeviceName string   `json:"device_name"`
	Radio      string   `json:"radio,omitempty"`
	Sections2G []string `json:"sections_2g,omitempty"`
	Disable5G  []string `json:"disable_5g,omitempty"`
	Summary    string   `json:"summary"`
}

type smartHomePreviewResponse struct {
	Mode     string                `json:"mode"`
	SSID     string                `json:"ssid"`
	Network  string                `json:"network"`
	Settings map[string]string     `json:"settings"`
	Devices  []smartHomeDevicePlan `json:"devices"`
	Warnings []string              `json:"warnings"`
}

type smartHomeDeviceResult struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Status     string `json:"status"`
	Detail     string `json:"detail"`
}

type smartHomeApplyResponse struct {
	Mode              string                  `json:"mode"`
	SSID              string                  `json:"ssid"`
	GeneratedPassword string                  `json:"generated_password,omitempty"`
	Devices           []smartHomeDeviceResult `json:"devices"`
	Warnings          []string                `json:"warnings,omitempty"`
}

func smartHomePresetSettings() map[string]string {
	return map[string]string{
		"band":           "2.4 GHz only",
		"encryption":     "psk2",
		"ieee80211w":     "1",
		"ieee80211r":     "0",
		"bss_transition": "0",
		"dtim_period":    "3",
	}
}

// detectMainSSID identifies the fleet's primary home network (non-guest, non-IoT SSID carried by
// the most access points and bands) so the smart-home preset never alters main-network security.
func detectMainSSID(devices []roamingDevice) string {
	type stat struct {
		aps    int
		bands  int
		iotTag bool
	}
	stats := map[string]stat{}
	for _, d := range devices {
		seen := map[string]bool{}
		bandsBySSID := map[string]map[string]bool{}
		for path, typ := range d.Cfg {
			parts := strings.Split(path, ".")
			if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
				continue
			}
			if m := d.Cfg[path+".mode"]; m != "" && m != "ap" {
				continue
			}
			ssid := d.Cfg[path+".ssid"]
			if ssid == "" {
				continue
			}
			low := strings.ToLower(ssid)
			if strings.Contains(low, "guest") || d.Cfg[path+".network"] == "guest" {
				continue
			}
			if bandsBySSID[ssid] == nil {
				bandsBySSID[ssid] = map[string]bool{}
			}
			if b := radioBand(d.Cfg, "wireless."+d.Cfg[path+".device"]); b != "" {
				bandsBySSID[ssid][b] = true
			}
			if !seen[ssid] {
				seen[ssid] = true
				st := stats[ssid]
				st.aps++
				st.iotTag = strings.Contains(low, "iot") || strings.Contains(low, "smart") || strings.Contains(low, "sensor")
				stats[ssid] = st
			}
		}
		for s, bs := range bandsBySSID {
			st := stats[s]
			st.bands += len(bs)
			stats[s] = st
		}
	}
	best := ""
	var bestSt stat
	for s, st := range stats {
		if best == "" ||
			st.aps > bestSt.aps ||
			(st.aps == bestSt.aps && !st.iotTag && bestSt.iotTag) ||
			(st.aps == bestSt.aps && st.iotTag == bestSt.iotTag && st.bands > bestSt.bands) ||
			(st.aps == bestSt.aps && st.iotTag == bestSt.iotTag && st.bands == bestSt.bands && s < best) {
			best, bestSt = s, st
		}
	}
	return best
}

func deviceHasSSID(cfg uciConfig, ssid string) bool {
	return len(ssidWirelessSections(cfg, ssid)) > 0
}

func first2GRadio(cfg uciConfig) string {
	for _, r := range wirelessRadios(cfg) {
		if radioBand(cfg, "wireless."+r) == "2g" && uciSectionPattern.MatchString(r) {
			return r
		}
	}
	return ""
}

func planSmartHomePreset(devices []roamingDevice, mode, ssid, network string) (smartHomePreviewResponse, string) {
	if mode != "create" && mode != "apply_existing" {
		return smartHomePreviewResponse{}, "mode must be 'create' or 'apply_existing'"
	}
	if !validSSID(ssid) {
		return smartHomePreviewResponse{}, "enter a valid Wi-Fi name (1 to 32 characters)"
	}
	if network == "" {
		network = "lan"
	}
	if !smartHomeNetPattern.MatchString(network) {
		return smartHomePreviewResponse{}, "invalid network interface name (example: lan)"
	}

	resp := smartHomePreviewResponse{
		Mode:     mode,
		SSID:     ssid,
		Network:  network,
		Settings: smartHomePresetSettings(),
		Devices:  []smartHomeDevicePlan{},
		Warnings: []string{},
	}

	if mode == "create" {
		for _, d := range devices {
			if deviceHasSSID(d.Cfg, ssid) {
				return smartHomePreviewResponse{}, fmt.Sprintf("%q already exists on %s; pick a new SSID or apply the preset to an existing non-main network", ssid, d.Name)
			}
		}
		for _, d := range devices {
			r2 := first2GRadio(d.Cfg)
			if r2 == "" {
				continue
			}
			resp.Devices = append(resp.Devices, smartHomeDevicePlan{
				DeviceID:   d.ID,
				DeviceName: d.Name,
				Radio:      r2,
				Summary:    fmt.Sprintf("Create 2.4 GHz AP interface on %s (%s) with WPA2, PMF optional, DTIM 3, roaming off.", r2, network),
			})
		}
		if len(resp.Devices) == 0 {
			return smartHomePreviewResponse{}, "no enrolled device with a 2.4 GHz radio snapshot was found"
		}
		return resp, ""
	}

	mainSSID := detectMainSSID(devices)
	if mainSSID != "" && ssid == mainSSID {
		return smartHomePreviewResponse{}, fmt.Sprintf("%q looks like your main Wi-Fi network; create a separate smart-home SSID so main network security stays unchanged", ssid)
	}
	has56Disable := false
	for _, d := range devices {
		secs := ssidWirelessSections(d.Cfg, ssid)
		if len(secs) == 0 {
			continue
		}
		var secs2g, secsOther []string
		for _, sec := range secs {
			rad := d.Cfg["wireless."+sec+".device"]
			if radioBand(d.Cfg, "wireless."+rad) == "2g" {
				secs2g = append(secs2g, sec)
			} else if d.Cfg["wireless."+sec+".disabled"] != "1" {
				secsOther = append(secsOther, sec)
				has56Disable = true
			}
		}
		if len(secs2g) == 0 && len(secsOther) == 0 {
			continue
		}
		if len(secs2g) == 0 {
			return smartHomePreviewResponse{}, fmt.Sprintf("%s carries %q only on 5/6 GHz; create a separate 2.4 GHz smart-home SSID instead", d.Name, ssid)
		}
		for _, sec := range secs2g {
			baseEnc := strings.SplitN(d.Cfg["wireless."+sec+".encryption"], "+", 2)[0]
			switch baseEnc {
			case "psk", "psk2", "psk-mixed", "sae-mixed":
				if d.Cfg["wireless."+sec+".key"] == "" {
					return smartHomePreviewResponse{}, fmt.Sprintf("%s (%s) has no stored WPA2 passphrase; create a new smart-home SSID instead", d.Name, sec)
				}
			default:
				return smartHomePreviewResponse{}, fmt.Sprintf("%s (%s) uses %s without a WPA2 key; create a new smart-home SSID instead", d.Name, sec, baseEnc)
			}
		}
		summary := fmt.Sprintf("Set WPA2, PMF optional, DTIM 3, and 802.11r/v off on %s.", strings.Join(secs2g, ", "))
		if len(secsOther) > 0 {
			summary += " Disable non-2.4 GHz sections: " + strings.Join(secsOther, ", ") + "."
		}
		resp.Devices = append(resp.Devices, smartHomeDevicePlan{
			DeviceID:   d.ID,
			DeviceName: d.Name,
			Sections2G: secs2g,
			Disable5G:  secsOther,
			Summary:    summary,
		})
	}
	if len(resp.Devices) == 0 {
		return smartHomePreviewResponse{}, fmt.Sprintf("no access point currently carries %q on a 2.4 GHz radio", ssid)
	}
	if has56Disable {
		resp.Warnings = append(resp.Warnings, "Non-2.4 GHz interfaces for this SSID will be disabled so smart-home devices stay on 2.4 GHz.")
	}
	return resp, ""
}

// smartHomeCreateOperation creates a 2.4 GHz smart-home wifi-iface, reading SSID and passphrase
// from two lines on stdin so neither value ever appears in the SSH command line.
func smartHomeCreateOperation(radio, network string) operation {
	if !uciSectionPattern.MatchString(radio) {
		radio = "radio0"
	}
	if !smartHomeNetPattern.MatchString(network) {
		network = "lan"
	}
	cmd := fmt.Sprintf("sh -c '\n"+
		"IFS= read -r ssid || exit 1\n"+
		"IFS= read -r key || exit 1\n"+
		"[ -n \"$ssid\" ] && [ -n \"$key\" ] || exit 1\n"+
		"sec=$(uci add wireless wifi-iface) || exit 1\n"+
		"uci set \"wireless.${sec}.device=%s\" || exit 1\n"+
		"uci set \"wireless.${sec}.disabled=0\" || exit 1\n"+
		"uci set \"wireless.${sec}.mode=ap\" || exit 1\n"+
		"uci set \"wireless.${sec}.network=%s\" || exit 1\n"+
		"uci set \"wireless.${sec}.ssid=${ssid}\" || exit 1\n"+
		"uci set \"wireless.${sec}.encryption=psk2\" || exit 1\n"+
		"uci set \"wireless.${sec}.key=${key}\" || exit 1\n"+
		"uci set \"wireless.${sec}.ieee80211w=1\" || exit 1\n"+
		"uci set \"wireless.${sec}.ieee80211r=0\" || exit 1\n"+
		"uci set \"wireless.${sec}.dtim_period=3\" || exit 1\n"+
		"uci commit wireless || exit 1\n"+
		"wifi reload >/dev/null 2>&1 || true\n"+
		"echo \"ADDED_SECTION=${sec}\"\n"+
		"'", radio, network)
	return operation{
		Name: "opSmartHomeCreate", Label: "Create 2.4 GHz smart-home Wi-Fi network",
		Class: operationWrite, Roles: rolesAdmin,
		Timeout: 45 * time.Second, OutputLimit: 16 * 1024, Audit: auditTransactional,
		command: cmd,
	}
}

// smartHomeUpdateOperation updates existing validated wireless sections to match the smart-home preset.
func smartHomeUpdateOperation(secs2G, disableOther []string) operation {
	var b strings.Builder
	for _, s := range secs2G {
		if !uciSectionPattern.MatchString(s) {
			continue
		}
		fmt.Fprintf(&b, "uci set \"wireless.%s.disabled=0\" || exit 1\n", s)
		fmt.Fprintf(&b, "uci set \"wireless.%s.encryption=psk2\" || exit 1\n", s)
		fmt.Fprintf(&b, "uci set \"wireless.%s.ieee80211w=1\" || exit 1\n", s)
		fmt.Fprintf(&b, "uci set \"wireless.%s.ieee80211r=0\" || exit 1\n", s)
		// 802.11v is off when the option is absent. Never write bss_transition=0: wpad-basic
		// and -mini do not know the key and hostapd then fails to start the whole radio.
		fmt.Fprintf(&b, "uci -q delete \"wireless.%s.bss_transition\"\n", s)
		fmt.Fprintf(&b, "uci set \"wireless.%s.dtim_period=3\" || exit 1\n", s)
	}
	for _, s := range disableOther {
		if !uciSectionPattern.MatchString(s) {
			continue
		}
		fmt.Fprintf(&b, "uci set \"wireless.%s.disabled=1\" || exit 1\n", s)
	}
	cmd := "sh -c '\n" + b.String() + "uci commit wireless || exit 1\nwifi reload >/dev/null 2>&1 || true\necho UPDATED=1\n'"
	return operation{
		Name: "opSmartHomeUpdate", Label: "Apply smart-home preset to Wi-Fi network",
		Class: operationWrite, Roles: rolesAdmin,
		Timeout: 45 * time.Second, OutputLimit: 16 * 1024, Audit: auditTransactional,
		command: cmd,
	}
}

func (a *app) loadSmartHomeDevices(w http.ResponseWriter, r *http.Request) ([]roamingDevice, bool) {
	rows, err := a.db.Query(r.Context(), `SELECT id::text, name FROM devices WHERE EXISTS (SELECT 1 FROM device_credentials dc WHERE dc.device_id=devices.id) ORDER BY CASE WHEN role='router' THEN 1 ELSE 0 END, name`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load enrolled devices")
		return nil, false
	}
	var devs []roamingDevice
	for rows.Next() {
		var d roamingDevice
		if err := rows.Scan(&d.ID, &d.Name); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not load enrolled devices")
			return nil, false
		}
		devs = append(devs, d)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "could not load enrolled devices")
		return nil, false
	}
	rows.Close()
	for i := range devs {
		if sc, ok, _ := a.stateConfigOf(r.Context(), devs[i].ID); ok {
			devs[i].Cfg = sc.Cfg
		}
	}
	return devs, true
}

func (a *app) previewWifiSmartHome(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_wifi_smarthome") {
		return
	}
	var in struct {
		Mode    string `json:"mode"`
		SSID    string `json:"ssid"`
		Network string `json:"network"`
	}
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if in.Mode == "" {
		in.Mode = "create"
	}
	devs, ok := a.loadSmartHomeDevices(w, r)
	if !ok {
		return
	}
	plan, msg := planSmartHomePreset(devs, in.Mode, strings.TrimSpace(in.SSID), strings.TrimSpace(in.Network))
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (a *app) applyWifiSmartHome(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_wifi_smarthome") {
		return
	}
	var in struct {
		Mode                 string `json:"mode"`
		SSID                 string `json:"ssid"`
		Network              string `json:"network"`
		AcknowledgeReconnect bool   `json:"acknowledge_reconnect"`
	}
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if !in.AcknowledgeReconnect {
		writeError(w, http.StatusBadRequest, "tick the acknowledgement that Wi-Fi restarts briefly on each access point")
		return
	}
	if in.Mode == "" {
		in.Mode = "create"
	}
	devs, ok := a.loadSmartHomeDevices(w, r)
	if !ok {
		return
	}
	ssid := strings.TrimSpace(in.SSID)
	network := strings.TrimSpace(in.Network)
	plan, msg := planSmartHomePreset(devs, in.Mode, ssid, network)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	var genPass string
	if plan.Mode == "create" {
		p, err := generateWifiPassphrase()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not generate a network password")
			return
		}
		genPass = p
	}

	user := r.Context().Value(userContextKey).(authUser)
	results := make([]smartHomeDeviceResult, 0, len(plan.Devices))
	anyOK := false
	for _, dp := range plan.Devices {
		res := smartHomeDeviceResult{DeviceID: dp.DeviceID, DeviceName: dp.DeviceName, Status: "failed"}
		if busy := a.checkUsteerDeviceIdle(r.Context(), dp.DeviceID); busy != "" {
			res.Detail = "Skipped: " + busy + "."
			results = append(results, res)
			continue
		}
		dctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		target, terr := a.loadDeviceTarget(dctx, dp.DeviceID)
		if terr != nil {
			_, res.Detail = targetError(terr)
		} else if sess, serr := openDeviceSession(dctx, target, 45*time.Second); serr != nil {
			res.Detail = "Could not open a verified SSH session to the device."
		} else {
			var op operation
			var stdin []byte
			if plan.Mode == "create" {
				op = smartHomeCreateOperation(dp.Radio, plan.Network)
				stdin = []byte(plan.SSID + "\n" + genPass + "\n")
			} else {
				op = smartHomeUpdateOperation(dp.Sections2G, dp.Disable5G)
			}
			opRes := sess.runWriteRaw(op, stdin)
			if opRes.Status != "ok" {
				res.Detail = opRes.Error
				if res.Detail == "" {
					res.Detail = "Could not apply smart-home Wi-Fi settings."
				}
			} else {
				res.Status = "ok"
				res.Detail = dp.Summary
				anyOK = true
				exp := sess.run(withTimeout(10*time.Second, settingsExportOperation))
				if exp.Status == "ok" {
					a.ingestLiveExport(r.Context(), ingestSourceApply, dp.DeviceID, user.ID, true, exp.Output)
				}
			}
			sess.Close()
		}
		cancel()
		results = append(results, res)
	}

	if tx, err := a.db.Begin(r.Context()); err == nil {
		if anyOK {
			_, _ = tx.Exec(r.Context(), `INSERT INTO wifi_roaming_excluded(ssid, created_by) VALUES($1,$2) ON CONFLICT (ssid) DO NOTHING`, plan.SSID, user.ID)
			_ = setUserFact(r.Context(), tx, ufRoamingSkip, plan.SSID, user.ID, false)
		}
		_ = insertAuditEvent(r.Context(), tx, user.ID, "wifi.smart_home.apply", "wifi_smart_home", plan.SSID, map[string]any{
			"mode": plan.Mode, "network": plan.Network, "devices": len(results), "any_ok": anyOK,
		})
		_ = tx.Commit(r.Context())
	}
	if anyOK {
		a.invalidateNetworkState()
	}

	sort.Slice(results, func(i, j int) bool { return results[i].DeviceName < results[j].DeviceName })
	w.Header().Set("Cache-Control", "no-store")
	resp := smartHomeApplyResponse{
		Mode:     plan.Mode,
		SSID:     plan.SSID,
		Devices:  results,
		Warnings: plan.Warnings,
	}
	if plan.Mode == "create" && anyOK {
		resp.GeneratedPassword = genPass
	}
	writeJSON(w, http.StatusOK, resp)
}

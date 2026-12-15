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

// smartHomeApplyBudget bounds one access point: baseline, stage, 60 s rollback window, read-back.
const smartHomeApplyBudget = 3 * time.Minute

var smartHomeNetPattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,32}$`)

type smartHomeDevicePlan struct {
	DeviceID   string   `json:"device_id"`
	DeviceName string   `json:"device_name"`
	Radio      string   `json:"radio,omitempty"`
	Sections2G []string `json:"sections_2g,omitempty"`
	Disable5G  []string `json:"disable_5g,omitempty"`
	Summary    string   `json:"summary"`
	// KeptSecurity lists the sections whose encryption stays as it is (never downgraded).
	KeptSecurity []string `json:"kept_security,omitempty"`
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
		"encryption":     "psk2 for a new network; an existing network keeps its encryption",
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
		summary := fmt.Sprintf("Keep the network's encryption. Set DTIM 3 and 802.11r/v off on %s.", strings.Join(secs2g, ", "))
		if len(secsOther) > 0 {
			summary += " Optional: stop the 5/6 GHz copy (" + strings.Join(secsOther, ", ") + "); devices on it reconnect on 2.4 GHz."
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
		resp.Warnings = append(resp.Warnings, "This network is also offered on 5/6 GHz. Tick \"Stop the 5/6 GHz copy\" to keep smart-home devices on 2.4 GHz; devices on 5/6 GHz will reconnect. Without the tick the 5/6 GHz copy is left as it is.")
	}
	return resp, ""
}

// smartHomeCreateOps builds the staged operations for a new 2.4 GHz smart-home network on
// one device. The passphrase is a Secret placeholder filled in only while staging, so it never
// appears in a stored plan or an SSH command line.
func smartHomeCreateOps(cfg uciConfig, radio, network, ssid string) []vlanApplyOp {
	if !uciSectionPattern.MatchString(radio) {
		return nil
	}
	if !smartHomeNetPattern.MatchString(network) {
		network = "lan"
	}
	sec := freeSectionName(cfg, "wireless", "omsh_"+radio)
	ops := []vlanApplyOp{{Kind: "add_section", Config: "wireless", Section: sec, Type: "wifi-iface"}}
	for _, o := range [][2]string{
		{"device", radio}, {"mode", "ap"}, {"network", network}, {"ssid", ssid},
		{"encryption", "psk2"}, {"ieee80211w", "1"}, {"ieee80211r", "0"}, {"dtim_period", "3"},
	} {
		ops = append(ops, vlanApplyOp{Kind: "set_option", Config: "wireless", Section: sec, Option: o[0], Value: o[1]})
	}
	return append(ops, vlanApplyOp{Kind: "set_option", Config: "wireless", Section: sec, Option: "key",
		Value: vlanSSIDKeyPlaceholder, Secret: true})
}

// smartHomeUpdateOps builds the staged operations that bring existing sections to the
// smart-home preset. It never changes the encryption of an existing network: WPA3/SAE keeps
// its security, and the key is not rewritten. Only options that differ are written. Sections
// on other bands are disabled only when the administrator opted in.
func smartHomeUpdateOps(cfg uciConfig, secs2G, other []string, disableOther bool) []vlanApplyOp {
	var ops []vlanApplyOp
	set := func(sec, opt, want string) {
		if cfg["wireless."+sec+"."+opt] != want {
			ops = append(ops, vlanApplyOp{Kind: "set_option", Config: "wireless", Section: sec, Option: opt, Value: want})
		}
	}
	for _, sec := range secs2G {
		if !uciSectionPattern.MatchString(sec) {
			continue
		}
		set(sec, "disabled", "0")
		enc := strings.SplitN(cfg["wireless."+sec+".encryption"], "+", 2)[0]
		// PMF optional only where it is safe: not on SAE (needs required PMF) and never lowered.
		if (enc == "psk" || enc == "psk2" || enc == "psk-mixed") && (cfg["wireless."+sec+".ieee80211w"] == "" || cfg["wireless."+sec+".ieee80211w"] == "0") {
			set(sec, "ieee80211w", "1")
		}
		set(sec, "ieee80211r", "0")
		set(sec, "dtim_period", "3")
		// 802.11v is off when the option is absent. Never write bss_transition=0: wpad-basic
		// and -mini do not know the key and hostapd then fails to start the whole radio.
		if _, ok := cfg["wireless."+sec+".bss_transition"]; ok {
			ops = append(ops, vlanApplyOp{Kind: "delete_option", Config: "wireless", Section: sec, Option: "bss_transition"})
		}
	}
	if disableOther {
		for _, sec := range other {
			if uciSectionPattern.MatchString(sec) {
				set(sec, "disabled", "1")
			}
		}
	}
	return ops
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
		// DisableOtherBands is the explicit opt-in to stop the 5/6 GHz copy of an existing network.
		DisableOtherBands bool `json:"disable_other_bands"`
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
	cfgByID := map[string]uciConfig{}
	for _, d := range devs {
		cfgByID[d.ID] = d.Cfg
	}
	// Same pipeline as the guest and roaming changes: one access point at a time, each through
	// the staged apply (baseline snapshot, rpcd rollback, read-back over a fresh connection,
	// confirm). The first access point that does not finish stops the run, so the Wi-Fi never
	// goes down everywhere at once.
	results := make([]smartHomeDeviceResult, 0, len(plan.Devices))
	anyOK := false
	stopped := ""
	for _, dp := range plan.Devices {
		res := smartHomeDeviceResult{DeviceID: dp.DeviceID, DeviceName: dp.DeviceName, Status: "failed"}
		if stopped != "" {
			res.Status, res.Detail = "not_attempted", "Not attempted because "+stopped+" did not finish."
			results = append(results, res)
			continue
		}
		if busy := a.checkUsteerDeviceIdle(r.Context(), dp.DeviceID); busy != "" {
			res.Detail = "Skipped: " + busy + "."
			stopped = dp.DeviceName
			results = append(results, res)
			continue
		}
		cfg := cfgByID[dp.DeviceID]
		var ops []vlanApplyOp
		secret := ""
		if plan.Mode == "create" {
			ops = smartHomeCreateOps(cfg, dp.Radio, plan.Network, plan.SSID)
			secret = genPass
		} else {
			ops = smartHomeUpdateOps(cfg, dp.Sections2G, dp.Disable5G, in.DisableOtherBands)
			if len(ops) == 0 {
				res.Status, res.Detail = "ok", "Already matches the smart-home preset."
				results = append(results, res)
				continue
			}
		}
		if len(ops) == 0 {
			res.Detail = "Nothing could be planned for this device."
			stopped = dp.DeviceName
			results = append(results, res)
			continue
		}
		dctx, cancel := context.WithTimeout(r.Context(), smartHomeApplyBudget)
		unlock := a.vlanAPApplyLocks.lock(dp.DeviceID)
		detail, guards := a.applyVLANOps(dctx, dp.DeviceID, ops, user.ID, secret)
		unlock()
		cancel()
		if guards == nil {
			res.Detail = detail
			stopped = dp.DeviceName
		} else {
			res.Status, res.Detail = "ok", smartHomeDoneSummary(dp, in.DisableOtherBands)
			anyOK = true
		}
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

// smartHomeDoneSummary is the result line: the preview text with its optional 5/6 GHz sentence
// replaced by what actually happened.
func smartHomeDoneSummary(dp smartHomeDevicePlan, disabled bool) string {
	i := strings.Index(dp.Summary, " Optional:")
	if i < 0 {
		return dp.Summary
	}
	base := dp.Summary[:i]
	if disabled {
		return base + " Stopped the 5/6 GHz copy (" + strings.Join(dp.Disable5G, ", ") + ")."
	}
	return base + " The 5/6 GHz copy was left as it is."
}

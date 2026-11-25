package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
	"github.com/jackc/pgx/v5"
)

// Faster routing / hardware offload (docs/offload.md, NO0-NO3).
// Read-only detection rides the existing poll/refresh/health SSH sessions and stores one
// `system / offload` record per device in device_records. Applies go through runStagedApply
// (60 s rollback, fresh read-back) and refuse on SQM conflict, unproved hardware, or missing
// Wi-Fi disconnect opt-in.

const (
	offloadRecommendOn  = "recommend_on"
	offloadRecommendOff = "recommend_off"
	offloadNotAvailable = "not_available"

	offloadUnsupportedMsg     = "This board or firmware build does not support hardware/NSS offload; nothing was changed."
	offloadWifiUnsupportedMsg = "This board or firmware build does not support hardware/NSS Wi-Fi offload; nothing was changed."
)

// offloadDetectOperation reads board, devicetree compatible, loaded kernel modules, firewall/sqm
// UCI flags, SQM service state, and wireless interfaces using stock OpenWrt tools only.
var offloadDetectOperation = operation{
	Name: "offload_detect", Label: "Offload hardware detection", Class: operationRead, Roles: readOnlyRoles,
	Timeout: healthCheckTimeout, OutputLimit: 16 * 1024, Audit: auditBestEffort,
	command: `echo @@board; cat /etc/board.json 2>/dev/null
echo @@compat; cat /proc/device-tree/compatible 2>/dev/null; echo
echo @@modules; cat /proc/modules 2>/dev/null
echo @@uci; echo "flow_offloading=$(uci -q get firewall.@defaults[0].flow_offloading 2>/dev/null)"; echo "flow_offloading_hw=$(uci -q get firewall.@defaults[0].flow_offloading_hw 2>/dev/null)"; echo "sqm_uci=$(uci -q get sqm.@queue[0].enabled 2>/dev/null)"; echo "ecm_uci=$(uci -q get ecm.@general[0].enabled 2>/dev/null)"; echo "wed_uci=$(uci -q get wireless.@wifi-device[0].wed 2>/dev/null)"
echo @@sqm; if [ -x /etc/init.d/sqm ]; then /etc/init.d/sqm enabled && echo enabled=1 || echo enabled=0; /etc/init.d/sqm running && echo running=1 || echo running=0; fi
echo @@iw; iw dev 2>/dev/null
true`,
}

// offloadRecord is the parsed, typed state stored under `system / offload / state`.
type offloadRecord struct {
	Known            bool      `json:"known"`
	Chip             string    `json:"chip"`
	EnginesPresent   []string  `json:"engines_present"`
	EngineActive     []string  `json:"engine_active"`
	BuildSupports    []string  `json:"build_supports"`
	FlowOffloading   bool      `json:"flow_offloading"`
	FlowOffloadingHW bool      `json:"flow_offloading_hw"`
	WifiOffload      bool      `json:"wifi_offload"`
	SQMActive        bool      `json:"sqm_active"`
	ReadAt           time.Time `json:"read_at,omitempty"`
}

func emptyOffloadRecord() offloadRecord {
	return offloadRecord{
		EnginesPresent: []string{},
		EngineActive:   []string{},
		BuildSupports:  []string{},
	}
}

type offloadModuleInfo struct {
	useCount int
}

// parseOffloadDetect parses offloadDetectOperation output. Untrusted input: garbage or empty
// output leaves Known false so nothing bogus is stored.
func parseOffloadDetect(out string) offloadRecord {
	if !strings.Contains(out, "@@board") && !strings.Contains(out, "@@compat") &&
		!strings.Contains(out, "@@modules") && !strings.Contains(out, "@@uci") {
		return emptyOffloadRecord()
	}
	sections := splitOffloadSections(out)
	modelID, boardOK := parseOffloadBoard(sections["board"])
	compatTokens := parseOffloadCompat(sections["compat"])
	mods := parseOffloadModules(sections["modules"])
	uciVals, uciOK := parseOffloadKeyVals(sections["uci"])
	sqmVals, sqmOK := parseOffloadKeyVals(sections["sqm"])

	if !boardOK && len(compatTokens) == 0 && len(mods) == 0 && !uciOK && !sqmOK {
		return emptyOffloadRecord()
	}

	rec := emptyOffloadRecord()
	rec.Known = true
	rec.ReadAt = time.Now().UTC()
	rec.Chip = detectOffloadChip(compatTokens, modelID)
	rec.FlowOffloading = uciVals["flow_offloading"] == "1"
	rec.FlowOffloadingHW = uciVals["flow_offloading_hw"] == "1"
	rec.SQMActive = sqmVals["running"] == "1" || sqmVals["enabled"] == "1" || uciVals["sqm_uci"] == "1"

	present := map[string]bool{}
	supports := map[string]bool{}
	active := map[string]bool{}

	chipLower := strings.ToLower(rec.Chip)
	isNSSChip := containsAny(chipLower, "ipq807", "ipq60", "ipq50", "ipq806", "ipq95")
	isPPEChip := containsAny(chipLower, "mt7621", "mt7622", "mt7981", "mt7986", "mt7988")
	isWEDChip := containsAny(chipLower, "mt7981", "mt7986", "mt7988")

	if isNSSChip {
		present["nss"] = true
	}
	if isPPEChip {
		present["mtk_ppe"] = true
	}

	hasNSSMod := hasAnyMod(mods, "qca_nss_drv", "qca_nss_dp", "qca_nss_ppe", "ecm", "qca_nss_wifi", "ath11k_nss", "mac80211_nss")
	hasNSSWifiMod := hasAnyMod(mods, "qca_nss_wifi", "ath11k_nss", "mac80211_nss")
	hasECMMod := hasAnyMod(mods, "ecm")
	if hasNSSMod {
		present["nss"] = true
		supports["nss"] = true
		if hasNSSWifiMod {
			supports["nss_wifi"] = true
		}
		if hasECMMod || uciVals["ecm_uci"] == "1" || rec.FlowOffloading || rec.FlowOffloadingHW {
			active["nss"] = true
		}
	}

	if hasAnyMod(mods, "shortcut_fe", "shortcut_fe_cm", "shortcut_fe_ipv6", "fast_classifier", "sfe") {
		present["sfe"] = true
		supports["sfe"] = true
		active["sfe"] = true
	}

	hasPPEMod := hasAnyMod(mods, "mtk_ppe", "mtk_ppe_offload") || (isPPEChip && hasAnyMod(mods, "nf_flow_table_hw"))
	if hasPPEMod {
		present["mtk_ppe"] = true
		supports["mtk_ppe"] = true
		if rec.FlowOffloadingHW || (rec.FlowOffloading && hasAnyMod(mods, "mtk_ppe", "mtk_ppe_offload")) {
			active["mtk_ppe"] = true
		}
	}

	if wed, ok := mods["mtk_wed"]; ok {
		if isWEDChip || wed.useCount > 0 || !isPPEChip {
			present["mtk_wed"] = true
			supports["mtk_wed"] = true
			if wed.useCount > 0 || uciVals["wed_uci"] == "1" {
				active["mtk_wed"] = true
			}
		}
	}

	if hasAnyMod(mods, "nft_flow_offload", "nf_flow_table", "xt_FLOWOFFLOAD") {
		present["flow_offload"] = true
		supports["flow_offload"] = true
		if rec.FlowOffloading {
			active["flow_offload"] = true
		}
	}

	rec.WifiOffload = active["mtk_wed"] || (active["nss"] && hasNSSWifiMod)
	rec.EnginesPresent = sortedKeys(present)
	rec.BuildSupports = sortedKeys(supports)
	rec.EngineActive = sortedKeys(active)
	return rec
}

func splitOffloadSections(out string) map[string]string {
	sections := map[string]string{}
	var cur string
	var buf strings.Builder
	flush := func() {
		if cur != "" {
			sections[cur] = buf.String()
		}
		buf.Reset()
	}
	for _, line := range strings.Split(out, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "@@") {
			name := strings.TrimSpace(strings.TrimPrefix(trim, "@@"))
			if name == "board" || name == "compat" || name == "modules" || name == "uci" || name == "sqm" || name == "iw" {
				flush()
				cur = name
				continue
			}
		}
		if cur != "" {
			buf.WriteString(line)
			buf.WriteByte('\n')
		}
	}
	flush()
	return sections
}

func parseOffloadBoard(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	var bj struct {
		Model struct {
			ID string `json:"id"`
		} `json:"model"`
	}
	if json.Unmarshal([]byte(raw), &bj) != nil {
		return "", false
	}
	return cleanInventoryField(bj.Model.ID), true
}

func parseOffloadCompat(raw string) []string {
	replaced := strings.ReplaceAll(raw, "\x00", "\n")
	var out []string
	for _, part := range strings.Split(replaced, "\n") {
		if c := cleanInventoryField(part); c != "" {
			out = append(out, c)
		}
	}
	return out
}

func parseOffloadModules(raw string) map[string]offloadModuleInfo {
	mods := map[string]offloadModuleInfo{}
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		// Linux /proc/modules lines always have a numeric size in field 1 and use count in field 2.
		if _, err := strconv.Atoi(fields[1]); err != nil {
			continue
		}
		use, err := strconv.Atoi(fields[2])
		if err != nil {
			continue
		}
		name := strings.ToLower(strings.ReplaceAll(fields[0], "-", "_"))
		mods[name] = offloadModuleInfo{useCount: use}
	}
	return mods
}

func parseOffloadKeyVals(raw string) (map[string]string, bool) {
	vals := map[string]string{}
	anyValid := false
	for _, line := range strings.Split(raw, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch k {
		case "flow_offloading", "flow_offloading_hw", "sqm_uci", "ecm_uci", "wed_uci", "enabled", "running":
			anyValid = true
			if v != "" {
				vals[k] = v
			}
		}
	}
	return vals, anyValid
}

func detectOffloadChip(compat []string, modelID string) string {
	socMarkers := []string{"ipq807", "ipq60", "ipq50", "ipq806", "ipq95", "mt7988", "mt7986", "mt7981", "mt7622", "mt7621"}
	for _, tok := range compat {
		low := strings.ToLower(tok)
		for _, m := range socMarkers {
			if strings.Contains(low, m) {
				return tok
			}
		}
	}
	if len(compat) > 0 {
		return compat[len(compat)-1]
	}
	return modelID
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func hasAnyMod(mods map[string]offloadModuleInfo, names ...string) bool {
	for _, n := range names {
		if _, ok := mods[n]; ok {
			return true
		}
	}
	return false
}

func hasString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func offloadToDeviceRecord(o offloadRecord) deviceRecord {
	f := map[string]string{
		"chip":               cleanInventoryField(o.Chip),
		"engines_present":    strings.Join(o.EnginesPresent, ","),
		"engine_active":      strings.Join(o.EngineActive, ","),
		"build_supports":     strings.Join(o.BuildSupports, ","),
		"flow_offloading":    strconv.FormatBool(o.FlowOffloading),
		"flow_offloading_hw": strconv.FormatBool(o.FlowOffloadingHW),
		"wifi_offload":       strconv.FormatBool(o.WifiOffload),
		"sqm_active":         strconv.FormatBool(o.SQMActive),
	}
	return deviceRecord{Category: "system", Entity: entityOffload, Key: "state", Fields: f}
}

func offloadFromDeviceRecord(r deviceRecord, readAt time.Time) offloadRecord {
	o := emptyOffloadRecord()
	o.Known = true
	o.Chip = r.Fields["chip"]
	o.EnginesPresent = splitCSV(r.Fields["engines_present"])
	o.EngineActive = splitCSV(r.Fields["engine_active"])
	o.BuildSupports = splitCSV(r.Fields["build_supports"])
	o.FlowOffloading = r.Fields["flow_offloading"] == "true"
	o.FlowOffloadingHW = r.Fields["flow_offloading_hw"] == "true"
	o.WifiOffload = r.Fields["wifi_offload"] == "true"
	o.SQMActive = r.Fields["sqm_active"] == "true"
	o.ReadAt = readAt
	return o
}

func splitCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ingestOffloadFacts stores `system / offload / state`. Unknown reads keep any earlier stored record.
func (a *app) ingestOffloadFacts(ctx context.Context, source, deviceID string, o offloadRecord) {
	if !o.Known {
		return
	}
	a.ingestFactRecord(ctx, source, deviceID, offloadToDeviceRecord(o), false)
}

// isProvedPPEChip reports whether chip is in the verified MediaTek PPE table for NO3.
func isProvedPPEChip(chip string) bool {
	return containsAny(strings.ToLower(chip), "mt7621", "mt7622", "mt7981", "mt7986", "mt7988")
}

// offloadApplySupport reports what this device can safely apply in NO3 (software flow offload
// and verified MediaTek PPE hardware offload; NSS/SFE/WED remain unproved until NO4).
func offloadApplySupport(role string, o offloadRecord) (wiredSW, wiredHW, wifiHW bool) {
	if !o.Known || strings.TrimSpace(o.Chip) == "" {
		return false, false, false
	}
	if role == "access_point" {
		return false, false, false
	}
	wiredSW = hasString(o.BuildSupports, "flow_offload")
	wiredHW = isProvedPPEChip(o.Chip) && hasString(o.BuildSupports, "mtk_ppe")
	return wiredSW, wiredHW, false
}

type offloadInput struct {
	Role                 string
	Offload              offloadRecord
	SQMConfigEnabled     bool
	PerDeviceStatsOn     bool
	HasPolicyOrPerClient bool
	WANSpeedMbps         float64
	WeakCPU              bool
}

type offloadRecommendation struct {
	Wired             string   `json:"wired"`
	Wifi              string   `json:"wifi"`
	Reason            string   `json:"reason"`
	WifiReason        string   `json:"wifi_reason,omitempty"`
	Tradeoffs         []string `json:"tradeoffs"`
	UnsupportedReason string   `json:"unsupported_reason,omitempty"`
}

func buildOffloadTradeoffs(hasPolicy, hasWifi bool) []string {
	out := []string{
		"Smart queue (SQM) stops shaping offloaded traffic.",
		"Per-device traffic counters read low because offloaded packets bypass software counters.",
	}
	if hasPolicy {
		out = append(out, "Per-client firewall rules, IP sets, and policy routing may not see offloaded traffic.")
	}
	if hasWifi {
		out = append(out, "Wi-Fi offload may disable per-radio features (some roaming helpers or monitor mode) and briefly re-attach wireless clients.")
	}
	out = append(out, "Applying or changing offload causes a brief forwarding pause (a few seconds).")
	return out
}

// recommendOffload derives a plain-language wired and Wi-Fi recommendation from stored facts only.
func recommendOffload(in offloadInput) offloadRecommendation {
	o := in.Offload
	sqmOn := o.SQMActive || in.SQMConfigEnabled

	hasNSS := hasString(o.BuildSupports, "nss")
	hasPPE := hasString(o.BuildSupports, "mtk_ppe")
	hasSFE := hasString(o.BuildSupports, "sfe")
	hasFlow := hasString(o.BuildSupports, "flow_offload")
	hasWifi := hasString(o.BuildSupports, "mtk_wed") || hasString(o.BuildSupports, "nss_wifi")
	hasWiredAny := hasNSS || hasPPE || hasSFE || hasFlow

	missingNSS := hasString(o.EnginesPresent, "nss") && !hasNSS
	missingPPE := hasString(o.EnginesPresent, "mtk_ppe") && !hasPPE

	rec := offloadRecommendation{
		Wired:     offloadNotAvailable,
		Wifi:      offloadNotAvailable,
		Tradeoffs: buildOffloadTradeoffs(in.HasPolicyOrPerClient, hasWifi),
	}

	if !o.Known || strings.TrimSpace(o.Chip) == "" {
		rec.Reason = "Offload hardware has not been read from this device yet."
		rec.UnsupportedReason = "No offload hardware information has been read from this device yet; run a health check or refresh first."
		return rec
	}

	if in.Role == "access_point" {
		if hasWifi {
			if sqmOn {
				rec.Wifi = offloadRecommendOff
				rec.WifiReason = "Smart queue (SQM) is active and needs to see every packet."
				rec.Reason = rec.WifiReason
			} else if in.PerDeviceStatsOn {
				rec.Wifi = offloadRecommendOff
				rec.WifiReason = "Per-device traffic numbers are turned on and need to see every packet."
				rec.Reason = rec.WifiReason
			} else {
				rec.Wifi = offloadRecommendOn
				rec.WifiReason = "This chip can offload Wi-Fi traffic in hardware."
				rec.Reason = rec.WifiReason
			}
		} else {
			rec.Reason = "Wired routing offload applies to routers only; this access point has no supported Wi-Fi offload."
			rec.UnsupportedReason = offloadUnsupportedMsg
		}
		return rec
	}

	if !hasWiredAny && !hasWifi {
		if missingNSS {
			rec.Reason = "This firmware build has no NSS support for this chip."
			rec.UnsupportedReason = "This firmware build has no NSS support; nothing was changed."
		} else if missingPPE {
			rec.Reason = "This firmware build has no hardware PPE support for this chip."
			rec.UnsupportedReason = offloadUnsupportedMsg
		} else {
			rec.Reason = "Nothing to speed up here."
			rec.UnsupportedReason = offloadUnsupportedMsg
		}
		return rec
	}

	if missingNSS {
		rec.UnsupportedReason = "This firmware build has no NSS support; only software flow offload is present."
	}

	if hasWiredAny {
		switch {
		case sqmOn:
			rec.Wired = offloadRecommendOff
			rec.Reason = "Smart queue (SQM) and per-device numbers need to see every packet."
		case in.PerDeviceStatsOn:
			rec.Wired = offloadRecommendOff
			rec.Reason = "Per-device traffic numbers are turned on and need to see every packet."
		case hasNSS || hasPPE:
			rec.Wired = offloadRecommendOn
			rec.Reason = "This chip can route wired traffic in hardware."
		case hasSFE:
			rec.Wired = offloadRecommendOn
			rec.Reason = "This device has Shortcut Forwarding Engine (SFE) fast-path support."
		case hasFlow:
			if in.WeakCPU || in.WANSpeedMbps >= 300 || in.WANSpeedMbps == 0 {
				rec.Wired = offloadRecommendOn
				rec.Reason = "Software flow offload can speed up wired routing without hardware offload."
			} else {
				rec.Wired = offloadRecommendOff
				rec.Reason = "Your CPU handles this WAN speed without software flow offload."
			}
		}
	}

	if hasWifi {
		switch {
		case sqmOn:
			rec.Wifi = offloadRecommendOff
			rec.WifiReason = "Smart queue (SQM) needs to see every packet."
		case in.PerDeviceStatsOn:
			rec.Wifi = offloadRecommendOff
			rec.WifiReason = "Per-device traffic numbers are turned on and need to see every packet."
		default:
			rec.Wifi = offloadRecommendOn
			rec.WifiReason = "This chip can offload Wi-Fi traffic in hardware."
		}
	}

	return rec
}

type deviceOffloadUserOptIn struct {
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by,omitempty"`
}

type deviceOffloadResponse struct {
	DeviceID         string                  `json:"device_id"`
	DeviceName       string                  `json:"device_name"`
	Role             string                  `json:"role"`
	Offload          offloadRecord           `json:"offload"`
	Recommendation   offloadRecommendation   `json:"recommendation"`
	SupportsWiredSW  bool                    `json:"supports_wired_software"`
	SupportsWiredHW  bool                    `json:"supports_wired_hardware"`
	SupportsWifiHW   bool                    `json:"supports_wifi_hardware"`
	SQMConfigEnabled bool                    `json:"sqm_config_enabled"`
	UsageTrackingOn  bool                    `json:"usage_tracking_enabled"`
	UserOptIn        *deviceOffloadUserOptIn `json:"user_opt_in,omitempty"`
}

type applyOffloadRequest struct {
	Wired                 bool   `json:"wired"`
	Wifi                  bool   `json:"wifi"`
	Mode                  string `json:"mode,omitempty"`
	AcknowledgeDisconnect bool   `json:"acknowledge_disconnect"`
}

type applyOffloadResponse struct {
	Status string                `json:"status"`
	Detail string                `json:"detail"`
	State  deviceOffloadResponse `json:"state"`
}

func inspectStoredOffloadConfig(cfg ucicfg.Config) (sqmEnabled, hasPolicy bool, defaultsSection string) {
	defaultsSection = "@defaults[0]"
	if len(cfg) == 0 {
		return false, false, defaultsSection
	}
	if secs := ucicfg.Sections(cfg, "firewall", "defaults"); len(secs) > 0 {
		defaultsSection = secs[0]
	}
	for _, s := range ucicfg.Sections(cfg, "sqm", "queue") {
		if cfg["sqm."+s+".enabled"] == "1" {
			sqmEnabled = true
			break
		}
	}
	if len(ucicfg.Sections(cfg, "firewall", "ipset")) > 0 ||
		len(ucicfg.Sections(cfg, "network", "rule")) > 0 ||
		len(ucicfg.Sections(cfg, "network", "rule6")) > 0 {
		hasPolicy = true
	}
	if !hasPolicy {
		for _, s := range ucicfg.Sections(cfg, "firewall", "rule") {
			if cfg["firewall."+s+".src_mac"] != "" || cfg["firewall."+s+".src_ip"] != "" ||
				cfg["firewall."+s+".dest_ip"] != "" || cfg["firewall."+s+".ipset"] != "" ||
				cfg["firewall."+s+".mark"] != "" {
				hasPolicy = true
				break
			}
		}
	}
	return sqmEnabled, hasPolicy, defaultsSection
}

func (a *app) loadDeviceOffloadState(ctx context.Context, deviceID string) (deviceOffloadResponse, string, bool, error) {
	var devName, devRole string
	err := a.db.QueryRow(ctx, `SELECT name, role FROM devices WHERE id=$1`, deviceID).Scan(&devName, &devRole)
	if errors.Is(err, pgx.ErrNoRows) {
		return deviceOffloadResponse{}, "", false, nil
	}
	if err != nil {
		return deviceOffloadResponse{}, "", false, err
	}

	off := emptyOffloadRecord()
	var fields map[string]string
	var readAt time.Time
	err = a.db.QueryRow(ctx, `SELECT fields, read_at FROM device_records
		WHERE device_id=$1 AND category='system' AND entity=$2 AND key='state'`,
		deviceID, entityOffload).Scan(&fields, &readAt)
	if err == nil {
		off = offloadFromDeviceRecord(deviceRecord{Category: "system", Entity: entityOffload, Key: "state", Fields: fields}, readAt)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return deviceOffloadResponse{}, "", true, err
	}

	var usageOn bool
	if err := a.db.QueryRow(ctx, `SELECT usage_tracking_enabled FROM monitoring_settings WHERE id=TRUE`).Scan(&usageOn); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return deviceOffloadResponse{}, "", true, err
	}

	defaultsSection := "@defaults[0]"
	var sqmCfg, hasPolicy bool
	if sc, found, err := a.stateConfigOf(ctx, deviceID); err == nil && found {
		sqmCfg, hasPolicy, defaultsSection = inspectStoredOffloadConfig(sc.Cfg)
		// Reflect stored firewall flags if the offload probe hasn't run yet.
		if !off.Known {
			off.FlowOffloading = sc.Cfg["firewall."+defaultsSection+".flow_offloading"] == "1"
			off.FlowOffloadingHW = sc.Cfg["firewall."+defaultsSection+".flow_offloading_hw"] == "1"
		}
	}

	var optIn *deviceOffloadUserOptIn
	var optAt time.Time
	var optBy string
	err = a.db.QueryRow(ctx, `SELECT f.updated_at, COALESCE(u.username,'')
		FROM user_facts f LEFT JOIN users u ON u.id=f.updated_by
		WHERE f.kind=$1 AND f.key=$2`, ufOffload, deviceID).Scan(&optAt, &optBy)
	if err == nil {
		optIn = &deviceOffloadUserOptIn{UpdatedAt: optAt, UpdatedBy: optBy}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return deviceOffloadResponse{}, "", true, err
	}

	sw, hw, wifi := offloadApplySupport(devRole, off)
	rec := recommendOffload(offloadInput{
		Role:                 devRole,
		Offload:              off,
		SQMConfigEnabled:     sqmCfg,
		PerDeviceStatsOn:     usageOn,
		HasPolicyOrPerClient: hasPolicy,
	})

	resp := deviceOffloadResponse{
		DeviceID:         deviceID,
		DeviceName:       devName,
		Role:             devRole,
		Offload:          off,
		Recommendation:   rec,
		SupportsWiredSW:  sw,
		SupportsWiredHW:  hw,
		SupportsWifiHW:   wifi,
		SQMConfigEnabled: sqmCfg,
		UsageTrackingOn:  usageOn,
		UserOptIn:        optIn,
	}
	return resp, defaultsSection, true, nil
}

// getDeviceOffload serves GET /api/devices/{id}/offload from stored state only (zero SSH).
func (a *app) getDeviceOffload(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_device_offload") {
		return
	}
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	resp, _, found, err := a.loadDeviceOffloadState(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load offload status")
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// validateOffloadApply checks stored state, SQM, role, board support, and disconnect opt-in
// before opening any SSH session.
func validateOffloadApply(state deviceOffloadResponse, req applyOffloadRequest) (status int, msg string, wantSW, wantHW bool) {
	switch req.Mode {
	case "", "auto", "software", "hardware":
	default:
		return http.StatusBadRequest, "mode must be auto, software, or hardware", false, false
	}

	if req.Wifi {
		if !req.AcknowledgeDisconnect {
			return http.StatusBadRequest, "Acknowledge that Wi-Fi offload may disconnect wireless clients before applying.", false, false
		}
		if !state.SupportsWifiHW {
			return http.StatusConflict, offloadWifiUnsupportedMsg, false, false
		}
		if state.Offload.SQMActive || state.SQMConfigEnabled {
			return http.StatusConflict, "Smart queue (SQM) is active on this device. Turn off SQM before enabling faster routing.", false, false
		}
	}

	if req.Wired {
		if state.Role == "access_point" {
			return http.StatusConflict, "Wired routing offload applies to routers only; this access point does not route WAN traffic.", false, false
		}
		if !state.Offload.Known || strings.TrimSpace(state.Offload.Chip) == "" {
			return http.StatusConflict, offloadUnsupportedMsg, false, false
		}
		switch req.Mode {
		case "hardware":
			if !state.SupportsWiredHW {
				return http.StatusConflict, offloadUnsupportedMsg, false, false
			}
			wantSW, wantHW = true, true
		case "software":
			if !state.SupportsWiredSW {
				return http.StatusConflict, offloadUnsupportedMsg, false, false
			}
			wantSW, wantHW = true, false
		default: // "auto"
			if state.SupportsWiredHW {
				wantSW, wantHW = true, true
			} else if state.SupportsWiredSW {
				wantSW, wantHW = true, false
			} else {
				return http.StatusConflict, offloadUnsupportedMsg, false, false
			}
		}
		if state.Offload.SQMActive || state.SQMConfigEnabled {
			return http.StatusConflict, "Smart queue (SQM) is active on this device. Turn off SQM before enabling faster routing.", false, false
		}
		return 0, "", wantSW, wantHW
	}

	// Turning offload off: allow if anything is currently on or supported; refuse only on completely unsupported boards with nothing active.
	if !req.Wifi && !state.Offload.FlowOffloading && !state.Offload.FlowOffloadingHW &&
		!state.SupportsWiredSW && !state.SupportsWiredHW {
		return http.StatusConflict, offloadUnsupportedMsg, false, false
	}
	return 0, "", false, false
}

// applyDeviceOffload serves POST /api/devices/{id}/offload.
func (a *app) applyDeviceOffload(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_device_offload") {
		return
	}
	if !a.requireRouter(w, r, "apply_device_offload") {
		return
	}
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var req applyOffloadRequest
	if err := decodeJSONBody(w, r, deviceBodyLimit, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	unlock, ok := a.offloadLocks.tryLock(deviceID)
	if !ok {
		writeError(w, http.StatusConflict, "another offload change is running on this device")
		return
	}
	defer unlock()

	ctx := r.Context()
	state, defaultsSection, found, err := a.loadDeviceOffloadState(ctx, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load offload status")
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}

	if code, msg, _, _ := validateOffloadApply(state, req); code != 0 {
		writeError(w, code, msg)
		return
	}

	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check device state")
		return
	}
	busyMsg, berr := claimDevice(ctx, tx, deviceID, nil)
	_ = tx.Rollback(ctx)
	if berr != nil {
		writeError(w, http.StatusInternalServerError, "could not check device state")
		return
	}
	if busyMsg != "" {
		writeError(w, http.StatusConflict, busyMsg)
		return
	}

	_, _, wantSW, wantHW := validateOffloadApply(state, req)

	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		code, msg := targetError(err)
		writeError(w, code, msg)
		return
	}

	user := currentUser(r)
	if _, fail := a.captureSnapshot(ctx, deviceID, user.ID, false); fail != nil {
		writeError(w, fail.status, "could not take a baseline snapshot: "+fail.msg)
		return
	}

	session, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to the device")
		return
	}
	defer session.Close()

	// Pre-stage live detect in the same session to guard against outside SQM or board changes.
	if liveRes := session.run(offloadDetectOperation); liveRes.Status == "ok" {
		liveOff := parseOffloadDetect(liveRes.Output)
		if liveOff.Known {
			a.ingestOffloadFacts(ctx, ingestSourceApply, deviceID, liveOff)
			a.usageOffload.set(deviceID, liveOff.FlowOffloading, liveOff.FlowOffloadingHW)
			state.Offload = liveOff
			state.SupportsWiredSW, state.SupportsWiredHW, state.SupportsWifiHW = offloadApplySupport(state.Role, liveOff)
			if code, msg, nSW, nHW := validateOffloadApply(state, req); code != 0 {
				writeError(w, code, msg)
				return
			} else {
				wantSW, wantHW = nSW, nHW
			}
		}
	}

	swVal, hwVal := "0", "0"
	if wantSW {
		swVal = "1"
	}
	if wantHW {
		hwVal = "1"
	}

	var verifiedOffload offloadRecord
	outcome, detail := runStagedApply(stagedApplySpec{
		Target:           target,
		Session:          session,
		Grants:           [][]string{{"firewall", "read"}, {"firewall", "write"}},
		Touched:          []string{"firewall"},
		RecoverLostApply: true,
		Stage: func(rpcID string) string {
			res := session.runWrite(opUCISet, map[string]any{
				"ubus_rpc_session": rpcID,
				"config":           "firewall",
				"section":          defaultsSection,
				"values": map[string]string{
					"flow_offloading":    swVal,
					"flow_offloading_hw": hwVal,
				},
			})
			if res.Status != "ok" {
				return opUCISet.Label + " failed; nothing was applied"
			}
			return ""
		},
		Verify: func(verify *deviceSession, _ time.Time) string {
			gotSW, err1 := readUCIOption(verify, "firewall", defaultsSection, "flow_offloading")
			gotHW, err2 := readUCIOption(verify, "firewall", defaultsSection, "flow_offloading_hw")
			if err1 != nil || err2 != nil {
				return "could not read back firewall offload flags"
			}
			if (gotSW == "1") != wantSW || (gotHW == "1") != wantHW {
				return "offload flags did not match after applying"
			}
			if res := verify.run(offloadDetectOperation); res.Status == "ok" {
				verifiedOffload = parseOffloadDetect(res.Output)
			}
			return ""
		},
	})

	saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if outcome == "applied" {
		if _, fail := a.captureSnapshot(saveCtx, deviceID, user.ID, true); fail != nil {
			detail += "; the follow-up snapshot failed, so the next snapshot will show this change as drift"
		}
		if verifiedOffload.Known {
			a.ingestOffloadFacts(saveCtx, ingestSourceApply, deviceID, verifiedOffload)
			a.usageOffload.set(deviceID, verifiedOffload.FlowOffloading, verifiedOffload.FlowOffloadingHW)
		} else {
			updated := state.Offload
			updated.Known = true
			updated.FlowOffloading = wantSW
			updated.FlowOffloadingHW = wantHW
			a.ingestOffloadFacts(saveCtx, ingestSourceApply, deviceID, updated)
			a.usageOffload.set(deviceID, wantSW, wantHW)
		}
	}

	atx, err := a.db.Begin(saveCtx)
	if err == nil {
		defer atx.Rollback(saveCtx)
		if outcome == "applied" {
			err = setUserFact(saveCtx, atx, ufOffload, deviceID, user.ID, !wantSW && !wantHW)
		}
		if err == nil {
			err = insertAuditEvent(saveCtx, atx, user.ID, "device.offload."+outcome, "device", deviceID, map[string]any{
				"device_name": state.DeviceName,
				"wired":       wantSW,
				"hardware":    wantHW,
				"wifi":        false,
				"detail":      detail,
			})
		}
		if err == nil {
			err = atx.Commit(saveCtx)
		}
	}
	if err != nil {
		log.Printf("offload outcome audit failed for device %s: %v", deviceID, err)
	} else if outcome == "applied" {
		a.invalidateNetworkState()
	}

	nextState, _, _, _ := a.loadDeviceOffloadState(saveCtx, deviceID)
	writeJSON(w, http.StatusOK, applyOffloadResponse{
		Status: outcome,
		Detail: detail,
		State:  nextState,
	})
}

// readUCIOption returns one UCI option as the device holds it; an unset option reads as "".
func readUCIOption(s *deviceSession, config, section, option string) (string, error) {
	res := s.runWrite(opUCIGet, map[string]string{"config": config, "section": section, "option": option})
	if res.Status != "ok" {
		return "", errors.New(res.Error)
	}
	if res.Output == "" {
		return "", nil
	}
	var out struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal([]byte(res.Output), &out); err != nil {
		return "", errors.New("device returned an unreadable value")
	}
	var value string
	if err := json.Unmarshal(out.Value, &value); err != nil {
		return "", errors.New("device returned an unexpected value type")
	}
	return value, nil
}

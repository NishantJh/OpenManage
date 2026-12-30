package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// usteer + 802.11k neighbour sharing (nrsyncd) steering management and bounded daily auto-tune
// (docs/wifi.md R11 decisions 7, 7b, 7c). Pure planning, validation, and output parsing live here.

const (
	usteerMinRoamScanSNR    = 15
	usteerMaxRoamScanSNR    = 45
	usteerMinRoamTriggerSNR = 10
	usteerMaxRoamTriggerSNR = 35
	usteerMinMinSNR         = 0
	usteerMaxMinSNR         = 25
	usteerMinBandSteerSNR   = -80
	usteerMaxBandSteerSNR   = -45
	usteerTuneStepDB        = 2
	usteerAutoTuneInterval  = 24 * time.Hour

	nrsyncdVersion      = "1.0.5"
	nrsyncdPinnedURL    = "https://github.com/Fail-Safe/nrsyncd/archive/refs/tags/v1.0.5.tar.gz"
	nrsyncdPinnedSHA256 = "0bb7f9e9233582b32d7033879b3eaa30cefcdc924d95d93762a5d3391adcb6cb"
	nrsyncdMaxTarBytes  = 2 << 20 // 2 MiB
	nrsyncdStageDir     = "/tmp/.om-nrsyncd"
	nrsyncdStageTarPath = nrsyncdStageDir + "/nrsyncd.tar.gz"
)

type usteerSettings struct {
	Enabled                bool       `json:"enabled"`
	BandSteering           bool       `json:"band_steering"`
	AskToMove              bool       `json:"ask_to_move"`
	HardKick               bool       `json:"hard_kick"`
	HardKickAcknowledgedAt *time.Time `json:"hard_kick_acknowledged_at,omitempty"`
	AutoTune               bool       `json:"auto_tune"`
	RoamScanSNR            int        `json:"roam_scan_snr"`
	RoamTriggerSNR         int        `json:"roam_trigger_snr"`
	MinSNR                 int        `json:"min_snr"`
	BandSteeringMinSNR     int        `json:"band_steering_min_snr"`
	UpdatedAt              *time.Time `json:"updated_at,omitempty"`
	LastAutoTuneAt         *time.Time `json:"last_auto_tune_at,omitempty"`
}

func defaultUsteerSettings() usteerSettings {
	return usteerSettings{
		RoamScanSNR:        25,
		RoamTriggerSNR:     20,
		MinSNR:             0,
		BandSteeringMinSNR: -60,
	}
}

type usteerDeviceSetup struct {
	DeviceID         string `json:"device_id"`
	DeviceName       string `json:"device_name"`
	Status           string `json:"status"` // "ok", "partial", "failed", "pending"
	UsteerInstalled  bool   `json:"usteer_installed"`
	UsteerRunning    bool   `json:"usteer_running"`
	NrsyncdInstalled bool   `json:"nrsyncd_installed"`
	NrsyncdRunning   bool   `json:"nrsyncd_running"`
	UmdnsRunning     bool   `json:"umdns_running,omitempty"`
	ConfigApplied    bool   `json:"config_applied"`
	NoWifiRadios     bool   `json:"-"`
	// Known is false until the installed flags were read from the device; they are not a
	// "not installed" answer then.
	Known bool `json:"installed_known"`
	// NeedsSetup and Needs11k are false only when the last read proves that "Install & apply"
	// (and its 802.11k/v option) would change nothing on this device.
	NeedsSetup bool `json:"needs_setup"`
	Needs11k   bool `json:"needs_11k"`
	// FeedUnreachable: the index update failed or ran out of time, so nothing was installed.
	FeedUnreachable bool       `json:"-"`
	Detail          string     `json:"detail"`
	CheckedAt       *time.Time `json:"checked_at"`
}

type usteerTuningSuggestion struct {
	Setting  string          `json:"setting"`
	Label    string          `json:"label"`
	OldValue int             `json:"old_value"`
	NewValue int             `json:"new_value"`
	Unit     string          `json:"unit"`
	Reason   string          `json:"reason"`
	Evidence []advisorFigure `json:"evidence"`
}

type usteerTuningStep struct {
	ID            int64     `json:"id"`
	Source        string    `json:"source"`
	Setting       string    `json:"setting"`
	OldValue      string    `json:"old_value"`
	NewValue      string    `json:"new_value"`
	Reason        string    `json:"reason"`
	TroubleBefore *float64  `json:"trouble_before,omitempty"`
	Status        string    `json:"status"`
	UndoneByID    *int64    `json:"undone_by_id,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

type usteerStateResponse struct {
	Settings       usteerSettings          `json:"settings"`
	Devices        []usteerDeviceSetup     `json:"devices"`
	Suggestion     *usteerTuningSuggestion `json:"suggestion,omitempty"`
	History        []usteerTuningStep      `json:"history"`
	AutoTunePaused string                  `json:"auto_tune_paused,omitempty"`
	Warning        string                  `json:"warning,omitempty"`
}

// validateUsteerSettings checks numeric bounds and enforces the hard-kick acknowledgement rule:
// clients are never disconnected without explicit administrator opt-in.
func validateUsteerSettings(in usteerSettings, ackHardKick bool) string {
	if in.RoamScanSNR < usteerMinRoamScanSNR || in.RoamScanSNR > usteerMaxRoamScanSNR {
		return fmt.Sprintf("roam_scan_snr must be between %d and %d dB", usteerMinRoamScanSNR, usteerMaxRoamScanSNR)
	}
	if in.RoamTriggerSNR < usteerMinRoamTriggerSNR || in.RoamTriggerSNR > usteerMaxRoamTriggerSNR {
		return fmt.Sprintf("roam_trigger_snr must be between %d and %d dB", usteerMinRoamTriggerSNR, usteerMaxRoamTriggerSNR)
	}
	if in.RoamTriggerSNR > in.RoamScanSNR {
		return "roam_trigger_snr cannot exceed roam_scan_snr"
	}
	if in.MinSNR < usteerMinMinSNR || in.MinSNR > usteerMaxMinSNR {
		return fmt.Sprintf("min_snr must be between %d and %d dB", usteerMinMinSNR, usteerMaxMinSNR)
	}
	if in.BandSteeringMinSNR < usteerMinBandSteerSNR || in.BandSteeringMinSNR > usteerMaxBandSteerSNR {
		return fmt.Sprintf("band_steering_min_snr must be between %d and %d dBm", usteerMinBandSteerSNR, usteerMaxBandSteerSNR)
	}
	if in.HardKick && !ackHardKick {
		return "acknowledge that hard kick can briefly disconnect weak clients before enabling it"
	}
	return ""
}

// applyUsteerSettingValue validates and applies a single bounded tuning parameter update.
func applyUsteerSettingValue(set *usteerSettings, setting string, val int) (int, string) {
	switch setting {
	case "roam_trigger_snr":
		old := set.RoamTriggerSNR
		set.RoamTriggerSNR = val
		if msg := validateUsteerSettings(*set, true); msg != "" {
			set.RoamTriggerSNR = old
			return 0, msg
		}
		return old, ""
	case "roam_scan_snr":
		old := set.RoamScanSNR
		set.RoamScanSNR = val
		if msg := validateUsteerSettings(*set, true); msg != "" {
			set.RoamScanSNR = old
			return 0, msg
		}
		return old, ""
	case "band_steering_min_snr":
		old := set.BandSteeringMinSNR
		set.BandSteeringMinSNR = val
		if msg := validateUsteerSettings(*set, true); msg != "" {
			set.BandSteeringMinSNR = old
			return 0, msg
		}
		return old, ""
	default:
		return 0, "unsupported usteer tuning setting"
	}
}

// usteerConfigValues computes validated UCI options for /etc/config/usteer.
// By default usteer observes and only sends soft 802.11v hints when ask_to_move is enabled;
// forced disassociation / association denial is only set when hard_kick is explicitly opted in.
func usteerConfigValues(set usteerSettings) map[string]string {
	vals := map[string]string{
		"network":               "lan",
		"syslog":                "0",
		"local_mode":            "0",
		"ipv6":                  "0",
		"roam_scan_snr":         strconv.Itoa(set.RoamScanSNR),
		"roam_trigger_snr":      strconv.Itoa(set.RoamTriggerSNR),
		"band_steering_min_snr": strconv.Itoa(set.BandSteeringMinSNR),
		"roam_process_timeout":  "5",
		"signal_diff_threshold": "10",
		"assoc_steering":        "0",
		// usteer compares raw signals, which are weaker on 5 GHz, so hiding answers to a scan
		// can push a device to 2.4 GHz.
		"probe_steering":  "0",
		"min_snr":         "0",
		"roam_kick_delay": "0",
		// 1 = only ask. usteer's default (3) marks a disconnect as imminent and then forces it.
		"aggressiveness": "1",
		// Kicking on a busy channel disconnects clients too.
		"load_kick_enabled": "0",
	}
	if set.BandSteering {
		vals["band_steering_interval"] = "120000"
	} else {
		vals["band_steering_interval"] = "0"
	}
	if set.AskToMove {
		vals["roam_scan_tries"] = "3"
		vals["roam_scan_interval"] = "10000"
	} else {
		vals["roam_scan_tries"] = "0"
		vals["roam_scan_interval"] = "0"
	}
	if set.HardKick {
		vals["assoc_steering"] = "1"
		minSNR := set.MinSNR
		if minSNR < 10 {
			minSNR = 10
		}
		vals["min_snr"] = strconv.Itoa(minSNR)
		vals["roam_kick_delay"] = "5000"
		vals["aggressiveness"] = "3"
		delete(vals, "load_kick_enabled")
	}
	return vals
}

// usteerConfigMatches says whether a device's usteer configuration already holds everything a
// setup run would write (usteerConfigValues and usteerSSIDListCommands).
func usteerConfigMatches(cfg uciConfig, vals map[string]string, steerOnly []string) bool {
	sections := uciSections(cfg, "usteer", "usteer")
	if len(sections) == 0 {
		return false
	}
	p := "usteer." + sections[0] + "."
	for k, want := range vals {
		// An older usteer keeps the never-reached delay the setup script gives it.
		if k == "roam_kick_delay" && vals["aggressiveness"] == "1" && cfg[p+k] == "2147483647" {
			continue
		}
		if cfg[p+k] != want {
			return false
		}
	}
	if len(steerOnly) == 0 {
		return cfg[p+"om_ssid_list"] != "1"
	}
	have := strings.Split(cfg[p+"ssid_list"], "\n")
	slices.Sort(have)
	want := slices.Sorted(slices.Values(steerOnly))
	return cfg[p+"om_ssid_list"] == "1" && slices.Equal(have, want)
}

// latestAppliedTuneAt returns the timestamp of the newest applied tuning (or undo) step.
func latestAppliedTuneAt(history []usteerTuningStep) *time.Time {
	for _, s := range history {
		if s.Status == "applied" {
			t := s.CreatedAt
			return &t
		}
	}
	return nil
}

// suggestUsteerTuning recommends one bounded threshold change when enough data is collected.
// When a tuning step was applied recently, it waits for the follow-up window (3 days) and only
// measures events after that step so stale history cannot cause back-to-back daily steps.
func suggestUsteerTuning(in learnedInput, set usteerSettings, lastStepAt *time.Time, now time.Time) *usteerTuningSuggestion {
	if !set.Enabled {
		return nil
	}
	windowStart := now.Add(-learnedReadWindow)
	if lastStepAt != nil {
		if now.Sub(*lastStepAt) < time.Duration(learnedMinAfterDays)*24*time.Hour {
			return nil
		}
		if lastStepAt.After(windowStart) {
			windowStart = *lastStepAt
		}
	}
	all := learnedMeasure(in.Advisor, windowStart, now.Add(time.Nanosecond))
	if all.Days < usteerAutoTuneMinDays || all.Roams < learnedMinRoams || all.Clients < learnedMinClients {
		return nil
	}
	evidence := []advisorFigure{
		{Label: "Roams", Value: float64(all.Roams), Unit: ""},
		{Label: "Back-and-forth roams", Value: float64(all.Bounces), Unit: ""},
		{Label: "Sticky client-hours", Value: float64(all.StickyHours), Unit: "hours"},
		{Label: "Days of history", Value: float64(all.Days), Unit: "days"},
	}
	// The trigger is one value for every AP: with bouncing and sticky clients at once, either
	// step makes the other worse, so give no advice.
	if all.Bounces >= advisorPingPongMinBounces && all.StickyHours >= advisorStickyHours {
		return nil
	}
	// Bounce-heavy: lower roam_trigger_snr by 2 dB so usteer waits for a clearer gap before moving.
	if all.Bounces >= advisorPingPongMinBounces && set.RoamTriggerSNR >= usteerMinRoamTriggerSNR+usteerTuneStepDB {
		next := set.RoamTriggerSNR - usteerTuneStepDB
		return &usteerTuningSuggestion{
			Setting:  "roam_trigger_snr",
			Label:    "Roaming trigger SNR",
			OldValue: set.RoamTriggerSNR,
			NewValue: next,
			Unit:     "dB",
			Reason: fmt.Sprintf("Clients bounced back and forth %d times in the last %d days. Lowering the roaming trigger from %d dB to %d dB avoids pushing clients prematurely.",
				all.Bounces, all.Days, set.RoamTriggerSNR, next),
			Evidence: evidence,
		}
	}
	// Sticky-heavy: raise roam_trigger_snr by 2 dB (within roam_scan_snr) to hint earlier.
	if all.StickyHours >= advisorStickyHours && set.RoamTriggerSNR+usteerTuneStepDB <= set.RoamScanSNR && set.RoamTriggerSNR+usteerTuneStepDB <= usteerMaxRoamTriggerSNR {
		next := set.RoamTriggerSNR + usteerTuneStepDB
		return &usteerTuningSuggestion{
			Setting:  "roam_trigger_snr",
			Label:    "Roaming trigger SNR",
			OldValue: set.RoamTriggerSNR,
			NewValue: next,
			Unit:     "dB",
			Reason: fmt.Sprintf("Clients stayed on a weak AP for %d client-hours while a stronger AP was in range. Raising the roaming trigger from %d dB to %d dB sends 802.11v hints sooner.",
				all.StickyHours, set.RoamTriggerSNR, next),
			Evidence: evidence,
		}
	}
	return nil
}

// shouldStopAutoTune checks whether the newest applied auto-tune step (since lastPausedAt,
// if any) worsened roaming trouble after at least 3 days of follow-up history.
// usteerAutoTuneMinDays: Auto-tune needs a full week of data (weekday and weekend patterns differ).
// The advice report keeps learnedMinDays.
const usteerAutoTuneMinDays = 7

func shouldStopAutoTune(history []usteerTuningStep, lastPausedAt *time.Time, in learnedInput, now time.Time) (bool, string) {
	step, reason := worseAutoTuneStep(history, lastPausedAt, in, now)
	return step != nil, reason
}

// worseAutoTuneStep returns the newest auto-tune step after which roaming trouble rose, so the
// caller can put the old value back before it pauses (a senior admin reverts, then stops).
func worseAutoTuneStep(history []usteerTuningStep, lastPausedAt *time.Time, in learnedInput, now time.Time) (*usteerTuningStep, string) {
	for _, step := range history {
		if step.Source != "auto_tune" || step.Status != "applied" {
			continue
		}
		if lastPausedAt != nil && !step.CreatedAt.After(*lastPausedAt) {
			return nil, ""
		}
		before := learnedMeasure(in.Advisor, step.CreatedAt.Add(-learnedBeforeWindow), step.CreatedAt)
		after := learnedMeasure(in.Advisor, step.CreatedAt, now.Add(time.Nanosecond))
		status, _ := learnedVerdict(before, after)
		if status == "worse" {
			return &step, fmt.Sprintf("Roaming trouble rose after changing %s from %s to %s, so Auto-tune paused itself.",
				step.Setting, step.OldValue, step.NewValue)
		}
		return nil, ""
	}
	return nil, ""
}

var usteerKeyPattern = func(k string) bool {
	if k == "" || len(k) > 32 {
		return false
	}
	for _, r := range k {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}

func usteerSafeVal(v string) bool {
	if v == "lan" {
		return true
	}
	_, err := strconv.Atoi(v)
	return err == nil
}

// usteerSSIDListCommands limits steering to the named networks (usteer's "ssid_list", empty
// means all), so networks marked "Never add roaming" are not steered. No names means nothing is
// marked: only a list OpenManage wrote itself (om_ssid_list) is removed, never a hand-made one.
// Names go through printf octal escapes, so none of their bytes reach the shell as syntax.
func usteerSSIDListCommands(steerOnly []string) string {
	const s = "usteer.@usteer[0]."
	if len(steerOnly) == 0 {
		return "if [ \"$(uci -q get " + s + "om_ssid_list)\" = 1 ]; then uci -q delete " + s + "ssid_list; uci -q delete " + s + "om_ssid_list; fi\n"
	}
	var b strings.Builder
	b.WriteString("uci -q delete " + s + "ssid_list\n")
	for _, ssid := range steerOnly {
		var esc strings.Builder
		for _, c := range []byte(ssid) {
			fmt.Fprintf(&esc, "\\%03o", c)
		}
		b.WriteString("uci add_list " + s + "ssid_list=\"$(printf \"" + esc.String() + "\")\"\n")
	}
	b.WriteString("uci set " + s + "om_ssid_list=1\n")
	return b.String()
}

// nrsyncdRestartScript restarts nrsyncd without hanging on it. Its init script waits up to
// 5 minutes until there is one hostapd object per enabled AP network, then gives up. When the
// counts differ (a network on a switched-off radio, or one hostapd refused), the restart is left
// running on the device and the counts are reported instead.
const nrsyncdRestartScript = "  want=0\n" +
	"  wst=$(ubus -t 3 call network.wireless status 2>/dev/null)\n" +
	"  for s in $(uci -X -q show wireless | sed -n \"s/^wireless\\.\\([^.=]*\\)=wifi-iface$/\\1/p\"); do\n" +
	"    [ \"$(uci -q get \"wireless.$s.mode\")\" = ap ] && [ \"$(uci -q get \"wireless.$s.disabled\")\" != 1 ] || continue\n" +
	"    want=$((want+1))\n" +
	"    [ -n \"$wst\" ] || continue\n" +
	"    ifn=$(echo \"$wst\" | jsonfilter -e \"@[*].interfaces[@.section=\\\"$s\\\"].ifname\" 2>/dev/null)\n" +
	"    [ -n \"$ifn\" ] && [ -n \"$(ubus -t 3 list \"hostapd.$ifn\" 2>/dev/null)\" ] && continue\n" +
	"    off=\"\"; [ \"$(uci -q get \"wireless.$(uci -q get \"wireless.$s.device\").disabled\")\" = 1 ] && off=\" (its radio is off)\"\n" +
	"    echo \"NRSYNCD_OFF:$(uci -q get \"wireless.$s.ssid\")$off\"\n" +
	"  done\n" +
	"  up=$(ubus -t 3 list \"hostapd.*\" 2>/dev/null | wc -l)\n" +
	"  if [ $up -eq $want ]; then\n" +
	"    om_t " + feedUpdateSeconds + " /etc/init.d/nrsyncd restart >/dev/null 2>&1 || true\n" +
	"  else\n" +
	"    echo NRSYNCD_WAIT:$up:$want\n" +
	"    ( /etc/init.d/nrsyncd restart >/dev/null 2>&1 </dev/null & )\n" +
	"  fi\n"

// nrsyncdWaitWords explains a nrsyncd that cannot start yet, or "" when nothing is missing.
func nrsyncdWaitWords(out string) string {
	var up, want string
	var off []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "NRSYNCD_WAIT:"); ok {
			up, want, _ = strings.Cut(v, ":")
		}
		if v, ok := strings.CutPrefix(line, "NRSYNCD_OFF:"); ok {
			off = append(off, v)
		}
	}
	if up == "" {
		return ""
	}
	msg := "nrsyncd only starts when every enabled Wi-Fi network is broadcasting (enabled: " + want + ", broadcasting: " + up + ")."
	if len(off) > 0 {
		msg += " Not broadcasting: " + strings.Join(off, ", ") + ". Fix it or turn it off, then retry. A 5 GHz radio on a DFS channel is silent for 1 to 10 minutes while it checks for radar; refresh after that."
	} else {
		msg += " Fix or turn off the network that is not broadcasting, then retry. A 5 GHz radio on a DFS channel is silent for 1 to 10 minutes while it checks for radar; refresh after that."
	}
	return msg
}

// usteerSetupOperation installs usteer + nrsyncd (if missing), writes validated /etc/config/usteer
// options, enables/restarts both services when present, and reports structured key=value status.
// All interpolated keys and values are strictly validated integers or fixed literals.
func usteerSetupOperation(vals map[string]string, steerOnly ...string) operation {
	keys := make([]string, 0, len(vals))
	for k, v := range vals {
		if usteerKeyPattern(k) && usteerSafeVal(v) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var uciCmds strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&uciCmds, "uci set usteer.@usteer[0].%s=%s\n", k, vals[k])
	}
	// An older usteer has no "aggressiveness" and disconnects once roam_kick_delay runs out, even
	// after a polite ask. Give it a delay it never reaches.
	if vals["aggressiveness"] == "1" {
		uciCmds.WriteString("  grep -q aggressiveness /sbin/usteerd || uci set usteer.@usteer[0].roam_kick_delay=2147483647\n")
	}
	uciCmds.WriteString(usteerSSIDListCommands(steerOnly))
	cmd := "sh -c '\n" +
		feedGuardFnQuoted() + "\n" +
		"if ! uci -q show wireless 2>/dev/null | grep -q \"=wifi-device\" && ! ls /sys/class/ieee80211/* >/dev/null 2>&1; then\n" +
		"  echo no_wifi_radios=1\n" +
		"  exit 0\n" +
		"fi\n" +
		"need=\"\"\n" +
		"if command -v apk >/dev/null 2>&1; then\n" +
		"  [ -f /etc/init.d/usteer ] || apk info -e usteer >/dev/null 2>&1 || need=\"$need usteer\"\n" +
		"  [ -f /etc/init.d/umdns ] || apk info -e umdns >/dev/null 2>&1 || need=\"$need umdns\"\n" +
		"  if [ -n \"$need\" ]; then\n" +
		"    [ -f /etc/init.d/nrsyncd ] || need=\"$need nrsyncd\"\n" +
		"    echo STEP:update\n" +
		"    om_t " + feedUpdateSeconds + " apk update >/dev/null 2>&1 && OM_FEED_UPDATED=1 || echo \"INSTALL_ERR:update\"\n" +
		"    for p in $need; do\n" +
		"      [ -n \"$OM_FEED_UPDATED\" ] || { echo \"INSTALL_ERR:$p:feed\"; continue; }\n" +
		"      echo STEP:install:$p\n" +
		"      if om_guard $p 2>/tmp/.om-guard.err; then apk add \"$p\" >/dev/null 2>&1 || echo \"INSTALL_ERR:$p\"; else echo \"INSTALL_ERR:$p:$(sed -n 's/.*OM_GUARD://p' /tmp/.om-guard.err | head -n 1)\"; fi\n" +
		"    done\n" +
		"    rm -f /tmp/.om-guard.err\n" +
		"  fi\n" +
		"elif command -v opkg >/dev/null 2>&1; then\n" +
		"  [ -f /etc/init.d/usteer ] || opkg status usteer 2>/dev/null | grep -q \"Status: install\" || need=\"$need usteer\"\n" +
		"  [ -f /etc/init.d/umdns ] || opkg status umdns 2>/dev/null | grep -q \"Status: install\" || need=\"$need umdns\"\n" +
		"  if [ -n \"$need\" ]; then\n" +
		"    [ -f /etc/init.d/nrsyncd ] || need=\"$need nrsyncd\"\n" +
		"    echo STEP:update\n" +
		"    om_t " + feedUpdateSeconds + " opkg update >/dev/null 2>&1 && OM_FEED_UPDATED=1 || echo \"INSTALL_ERR:update\"\n" +
		"    for p in $need; do\n" +
		"      [ -n \"$OM_FEED_UPDATED\" ] || { echo \"INSTALL_ERR:$p:feed\"; continue; }\n" +
		"      echo STEP:install:$p\n" +
		"      if om_guard $p 2>/tmp/.om-guard.err; then opkg install \"$p\" >/dev/null 2>&1 || echo \"INSTALL_ERR:$p\"; else echo \"INSTALL_ERR:$p:$(sed -n 's/.*OM_GUARD://p' /tmp/.om-guard.err | head -n 1)\"; fi\n" +
		"    done\n" +
		"    rm -f /tmp/.om-guard.err\n" +
		"  fi\n" +
		"fi\n" +
		"cfg_ok=0\n" +
		"echo STEP:config\n" +
		"if [ -f /etc/init.d/usteer ]; then\n" +
		"  [ -f /etc/config/usteer ] || touch /etc/config/usteer\n" +
		"  uci -q get usteer.@usteer[0] >/dev/null 2>&1 || uci add usteer usteer >/dev/null 2>&1\n" +
		uciCmds.String() +
		"  uci commit usteer && cfg_ok=1\n" +
		"  /etc/init.d/usteer enable >/dev/null 2>&1 || true\n" +
		"  echo STEP:restart:usteer\n" +
		"  /etc/init.d/usteer restart >/dev/null 2>&1 || true\n" +
		"fi\n" +
		"if [ -f /etc/init.d/umdns ]; then\n" +
		"  /etc/init.d/umdns enable >/dev/null 2>&1 || true\n" +
		"  echo STEP:restart:umdns\n" +
		"  /etc/init.d/umdns restart >/dev/null 2>&1 || true\n" +
		"fi\n" +
		"if [ -f /etc/init.d/nrsyncd ]; then\n" +
		"  /etc/init.d/nrsyncd enable >/dev/null 2>&1 || true\n" +
		"  echo STEP:restart:nrsyncd\n" +
		nrsyncdRestartScript +
		"fi\n" +
		"u_inst=0; [ -f /etc/init.d/usteer ] && u_inst=1\n" +
		"n_inst=0; [ -f /etc/init.d/nrsyncd ] && n_inst=1\n" +
		"u_run=0; n_run=0\n" +
		"echo STEP:check\n" +
		"if [ \"$u_inst\" = 1 ] || [ \"$n_inst\" = 1 ]; then\n" +
		"  i=0\n" +
		"  while [ $i -lt 5 ]; do\n" +
		"    [ \"$u_inst\" = 1 ] && [ \"$u_run\" = 0 ] && { ubus -t 3 call usteer get_clients >/dev/null 2>&1 || ubus -t 3 call usteer local_info >/dev/null 2>&1; } && u_run=1\n" +
		"    [ \"$n_inst\" = 1 ] && [ \"$n_run\" = 0 ] && { ubus -t 3 call nrsyncd status >/dev/null 2>&1 || ubus -t 3 call service list '\\''{\"name\":\"nrsyncd\"}'\\'' 2>/dev/null | grep -q '\\''\"running\": true'\\''; } && n_run=1\n" +
		"    { [ \"$u_inst\" = 0 ] || [ \"$u_run\" = 1 ]; } && { [ \"$n_inst\" = 0 ] || [ \"$n_run\" = 1 ]; } && break\n" +
		"    sleep 1\n" +
		"    i=$((i+1))\n" +
		"  done\n" +
		"fi\n" +
		"m_run=0; ubus -t 3 call service list '\\''{\"name\":\"umdns\"}'\\'' 2>/dev/null | grep -q '\\''\"running\": true'\\'' && m_run=1\n" +
		"echo usteer_installed=$u_inst usteer_running=$u_run nrsyncd_installed=$n_inst nrsyncd_running=$n_run umdns_running=$m_run config_applied=$cfg_ok\n" +
		"'"
	return operation{
		Name: "opUsteerSetup", Label: "Configure usteer and 802.11k neighbour sync",
		Class: operationWrite, Roles: rolesAdmin,
		Timeout: 240 * time.Second, OutputLimit: 32 * 1024, Audit: auditTransactional,
		command: cmd,
	}
}

// usteerStepWords says what a setup run was doing at its last STEP: marker.
func usteerStepWords(out string) string {
	last := ""
	for _, f := range strings.Fields(out) {
		if step, ok := strings.CutPrefix(f, "STEP:"); ok {
			last = step
		}
	}
	verb, name, _ := strings.Cut(last, ":")
	switch verb {
	case "update":
		return "updating the package list"
	case "install":
		return "installing " + name
	case "config":
		return "writing the usteer settings"
	case "restart":
		return "restarting " + name
	case "check":
		return "checking that the services answer"
	}
	return ""
}

func parseUsteerSetupOutput(out string) usteerDeviceSetup {
	res := usteerDeviceSetup{Status: "failed"}
	var installErrs []string
	fields := strings.Fields(out)
	for _, f := range fields {
		if pkg, ok := strings.CutPrefix(f, "INSTALL_ERR:"); ok && pkg != "" {
			name, reason, _ := strings.Cut(pkg, ":")
			if name == "nrsyncd" && reason == "simulate" {
				// Not in stock feeds: expected, installed from the pinned archive next.
				continue
			}
			if msg, known := feedGuardMessages[reason]; known {
				pkg = name + " (" + msg + ")"
			}
			if pkg == "update" {
				continue // each package below names the feed reason
			}
			installErrs = append(installErrs, pkg)
			continue
		}
		parts := strings.SplitN(f, "=", 2)
		if len(parts) != 2 {
			continue
		}
		on := parts[1] == "1"
		switch parts[0] {
		case "usteer_installed":
			res.UsteerInstalled = on
		case "usteer_running":
			res.UsteerRunning = on
		case "nrsyncd_installed":
			res.NrsyncdInstalled = on
		case "nrsyncd_running":
			res.NrsyncdRunning = on
		case "umdns_running":
			res.UmdnsRunning = on
		case "config_applied":
			res.ConfigApplied = on
		case "no_wifi_radios":
			res.NoWifiRadios = on
		}
	}
	if res.NoWifiRadios {
		res.Status = "pending"
		res.Detail = "Skipped: device has no Wi-Fi radios."
		return res
	}
	errSuffix := ""
	if len(installErrs) > 0 {
		errSuffix = " Package install errors: " + strings.Join(installErrs, ", ") + "."
	}
	switch {
	case res.UsteerInstalled && res.UsteerRunning && res.NrsyncdInstalled && res.NrsyncdRunning && res.ConfigApplied:
		res.Status = "ok"
		res.Detail = "usteer and 802.11k neighbour sync (nrsyncd) are installed and running."
	case res.UsteerInstalled || res.NrsyncdInstalled || res.UsteerRunning || res.NrsyncdRunning:
		res.Status = "partial"
		var missing []string
		if !res.UsteerInstalled || !res.UsteerRunning {
			missing = append(missing, "usteer")
		}
		if !res.NrsyncdInstalled {
			missing = append(missing, "nrsyncd (not in stock OpenWrt feeds; give the OpenManage server HTTPS access to GitHub for nrsyncd v"+nrsyncdVersion+", or upload and confirm an nrsyncd .apk/.ipk package in Updates → Extra packages, then click Retry)")
		} else if !res.NrsyncdRunning {
			missing = append(missing, "nrsyncd (installed but not running)")
		}
		if !res.ConfigApplied {
			missing = append(missing, "UCI config")
		}
		res.Detail = "Incomplete setup: " + strings.Join(missing, ", ") + " not ready." + errSuffix
		if wait := nrsyncdWaitWords(out); wait != "" && !res.NrsyncdRunning {
			res.Detail += " " + wait
		}
	default:
		res.Status = "failed"
		res.Detail = "Could not install or start usteer and nrsyncd on this device." + errSuffix
	}
	return res
}

// build11kWirelessItems builds opt-in 802.11k/v UCI edits for active AP sections without
// altering existing SSIDs or passwords. On limited or unknown wpad builds (#786), it NEVER
// writes bss_transition (neither =1 nor =0) and explains why 802.11v was skipped.
func build11kWirelessItems(cfg uciConfig, wpad hostapdVariant, excluded map[string]bool) ([]configBatchInput, []string) {
	var items []configBatchInput
	var notes []string
	skippedV := false
	for _, sec := range apNetworks(cfg) {
		if ssid := cfg["wireless."+sec+".ssid"]; excluded[ssid] {
			notes = append(notes, "Left "+ssid+" unchanged because you chose never to add roaming to it.")
			continue
		}
		if cfg["wireless."+sec+".ieee80211k"] != "1" {
			items = append(items, configBatchInput{Setting: "wireless." + sec + ".ieee80211k", Value: "1"})
		}
		if wpad == variantFull {
			if cfg["wireless."+sec+".bss_transition"] != "1" {
				items = append(items, configBatchInput{Setting: "wireless." + sec + ".bss_transition", Value: "1"})
			}
		} else {
			skippedV = true
		}
	}
	if skippedV {
		notes = append(notes, "802.11k neighbour reports enabled; 802.11v (bss_transition) was left untouched because this device does not run a confirmed full wpad package.")
	}
	return items, notes
}

// usteerStateOperation reads what is installed and running. It changes nothing.
var usteerStateOperation = operation{
	Name: "usteer_state", Label: "Read usteer and 802.11k sync state",
	Class: operationRead, Roles: rolesAdmin,
	Timeout: healthCheckTimeout, OutputLimit: 4 * 1024, Audit: auditBestEffort,
	command: "sh -c '\n" +
		"if ! uci -q show wireless 2>/dev/null | grep -q \"=wifi-device\" && ! ls /sys/class/ieee80211/* >/dev/null 2>&1; then echo no_wifi_radios=1; exit 0; fi\n" +
		"u=0; [ -f /etc/init.d/usteer ] && u=1\n" +
		"n=0; [ -f /etc/init.d/nrsyncd ] && n=1\n" +
		"ur=0; [ $u = 1 ] && { ubus -t 3 call usteer get_clients >/dev/null 2>&1 || ubus -t 3 call usteer local_info >/dev/null 2>&1; } && ur=1\n" +
		"nr=0; [ $n = 1 ] && { ubus -t 3 call nrsyncd status >/dev/null 2>&1 || ubus -t 3 call service list '\\''{\"name\":\"nrsyncd\"}'\\'' 2>/dev/null | grep -q '\\''\"running\": true'\\''; } && nr=1\n" +
		"echo usteer_installed=$u usteer_running=$ur nrsyncd_installed=$n nrsyncd_running=$nr\n" +
		"'",
}

// parseUsteerState returns false when the output is not a full answer about a Wi-Fi device.
func parseUsteerState(out string) (usteerDeviceSetup, bool) {
	res := parseUsteerSetupOutput(out)
	return res, !res.NoWifiRadios && strings.Contains(out, "usteer_installed=") && strings.Contains(out, "nrsyncd_running=")
}

var usteerPkgEnvOperation = operation{
	Name: "usteer_pkg_env", Label: "Read device package manager and architecture",
	Class: operationRead, Roles: rolesAdmin,
	Timeout: healthCheckTimeout, OutputLimit: 4 * 1024, Audit: auditBestEffort,
	command: "sh -c 'pm=\"\"; command -v apk >/dev/null 2>&1 && pm=apk; [ -z \"$pm\" ] && command -v opkg >/dev/null 2>&1 && pm=opkg; " +
		"arch=$(sed -n \"s/^DISTRIB_ARCH='\\''\\(.*\\)'\\''$/\\1/p\" /etc/openwrt_release 2>/dev/null); " +
		"[ -z \"$arch\" ] && arch=$(opkg print-architecture 2>/dev/null | awk '\\''{a=$2} END{print a}'\\''); " +
		"[ -z \"$arch\" ] && arch=$(apk --print-arch 2>/dev/null || uname -m); " +
		"echo \"pm=$pm arch=$arch\"'",
}

var opNrsyncdStage = operation{
	Name: "opNrsyncdStage", Label: "Stage pinned nrsyncd v" + nrsyncdVersion + " archive",
	Class: operationWrite, Roles: rolesAdmin,
	Timeout: 45 * time.Second, OutputLimit: 8 * 1024, Audit: auditTransactional,
	command: "sh -c 'umask 077; rm -rf " + nrsyncdStageDir + " && mkdir -m 700 " + nrsyncdStageDir + " && cat > " + nrsyncdStageTarPath + "'",
}

var opNrsyncdInstall = operation{
	Name: "opNrsyncdInstall", Label: "Verify and install pinned nrsyncd v" + nrsyncdVersion,
	Class: operationWrite, Roles: rolesAdmin,
	Timeout: 180 * time.Second, OutputLimit: 32 * 1024, Audit: auditTransactional,
	command: "sh -c '\n" +
		"cleanup() { rm -rf " + nrsyncdStageDir + "; }\n" +
		"trap cleanup EXIT INT TERM\n" +
		"got=$(sha256sum " + nrsyncdStageTarPath + " 2>/dev/null | awk '\\''{print $1}'\\'')\n" +
		"[ \"$got\" = \"" + nrsyncdPinnedSHA256 + "\" ] || { echo \"sha256 mismatch\"; exit 1; }\n" +
		"tar xzf " + nrsyncdStageTarPath + " -C " + nrsyncdStageDir + " || exit 1\n" +
		feedGuardFnQuoted() + "\n" +
		"miss=\"\"\n" +
		"for p in umdns jsonfilter iwinfo; do\n" +
		"  if command -v apk >/dev/null 2>&1; then apk info -e $p >/dev/null 2>&1 || miss=1; else opkg list-installed 2>/dev/null | grep -q \"^$p -\" || miss=1; fi\n" +
		"done\n" +
		"if [ -n \"$miss\" ]; then om_guard umdns jsonfilter iwinfo 2>/dev/null || { echo \"OM_GUARD: the package feed is unreachable, space is short or an upgrade would be needed; nothing installed\"; exit 1; }; fi\n" +
		"sh " + nrsyncdStageDir + "/nrsyncd-" + nrsyncdVersion + "/scripts/install.sh --deps-auto-yes --no-start --add-sysupgrade </dev/null 2>&1\n" +
		"'",
}

var opNrsyncdCleanup = operation{
	Name: "opNrsyncdCleanup", Label: "Remove staged nrsyncd files",
	Class: operationWrite, Roles: rolesAdmin,
	Timeout: healthCheckTimeout, OutputLimit: 4 * 1024, Audit: auditBestEffort,
	command: "rm -rf " + nrsyncdStageDir,
}

func parseUsteerPkgEnv(out string) (pm, arch string) {
	for _, f := range strings.Fields(out) {
		k, v, ok := strings.Cut(f, "=")
		if !ok {
			continue
		}
		switch k {
		case "pm":
			pm = v
		case "arch":
			arch = v
		}
	}
	return pm, arch
}

func usteerPkgFormatForPM(pm string) string {
	switch pm {
	case "apk":
		return "apk"
	case "opkg":
		return "ipk"
	default:
		return ""
	}
}

func selectConfirmedNrsyncdSource(candidates []packageSource, pm, deviceArch string) (packageSource, bool) {
	wantFormat := usteerPkgFormatForPM(pm)
	if wantFormat == "" {
		return packageSource{}, false
	}
	var best packageSource
	found := false
	for _, c := range candidates {
		if c.Name != "nrsyncd" || c.Status != "confirmed" || c.Format != wantFormat {
			continue
		}
		if c.Arch != "all" && c.Arch != "noarch" && (deviceArch == "" || c.Arch != deviceArch) {
			continue
		}
		if !found || confirmedSourceAfter(c, best) {
			best = c
			found = true
		}
	}
	return best, found
}

func confirmedSourceAfter(a, b packageSource) bool {
	switch {
	case a.ConfirmedAt != nil && b.ConfirmedAt != nil:
		if !a.ConfirmedAt.Equal(*b.ConfirmedAt) {
			return a.ConfirmedAt.After(*b.ConfirmedAt)
		}
	case a.ConfirmedAt != nil && b.ConfirmedAt == nil:
		return true
	case a.ConfirmedAt == nil && b.ConfirmedAt != nil:
		return false
	}
	return a.ID > b.ID
}

func verifyPinnedNrsyncdTarball(data []byte) error {
	if len(data) == 0 {
		return errors.New("downloaded nrsyncd archive is empty")
	}
	if len(data) > nrsyncdMaxTarBytes {
		return errors.New("downloaded nrsyncd archive exceeds 2 MiB limit")
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != nrsyncdPinnedSHA256 {
		return errors.New("downloaded nrsyncd archive SHA-256 mismatch")
	}
	return nil
}

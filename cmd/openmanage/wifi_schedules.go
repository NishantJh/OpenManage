package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Wi-Fi network on-times and temporary pause schedules (plan.md Section 12, R10; docs/wifi.md).
// Pure window validation, BusyBox crontab block rendering, and clock checks live here.

const (
	wifiScheduleTagPrefix = "# BEGIN OPENMANAGE WIFI SCHEDULE "
	wifiScheduleTagEnd    = "# END OPENMANAGE WIFI SCHEDULE "
	wifiScheduleMaxWin    = 7
)

type wifiScheduleWindow struct {
	Days  []int  `json:"days"`  // 0 (Sunday) .. 6 (Saturday)
	Start string `json:"start"` // "HH:MM" 24h local device time
	End   string `json:"end"`   // "HH:MM" 24h local device time
}

type wifiScheduleApplyStatus struct {
	DeviceID     string     `json:"device_id"`
	DeviceName   string     `json:"device_name"`
	Status       string     `json:"status"`
	Detail       string     `json:"detail"`
	ClockWarning string     `json:"clock_warning,omitempty"`
	AppliedAt    *time.Time `json:"applied_at,omitempty"`
}

type wifiScheduleView struct {
	SSID        string                    `json:"ssid"`
	Enabled     bool                      `json:"enabled"`
	Windows     []wifiScheduleWindow      `json:"windows"`
	PausedUntil *time.Time                `json:"paused_until,omitempty"`
	Summary     string                    `json:"summary"`
	Consent     string                    `json:"consent"`
	ClockWarn   string                    `json:"clock_warning,omitempty"`
	Warnings    []string                  `json:"warnings,omitempty"`
	UpdatedAt   *time.Time                `json:"updated_at,omitempty"`
	Devices     []wifiScheduleApplyStatus `json:"devices"`
}

const wifiScheduleConsentText = "Devices on this network lose Wi-Fi at the off time."

func wifiScheduleSlug(ssid string) string {
	sum := sha256.Sum256([]byte(ssid))
	return hex.EncodeToString(sum[:8])
}

func parseClockHHMM(s string) (hour, min int, ok bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, 0, false
	}
	h, err1 := strconv.Atoi(s[:2])
	m, err2 := strconv.Atoi(s[3:])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

func normalizeScheduleWindows(in []wifiScheduleWindow) ([]wifiScheduleWindow, string) {
	if len(in) > wifiScheduleMaxWin {
		return nil, fmt.Sprintf("at most %d schedule windows are allowed per network", wifiScheduleMaxWin)
	}
	out := make([]wifiScheduleWindow, 0, len(in))
	for _, w := range in {
		if _, _, ok := parseClockHHMM(w.Start); !ok {
			return nil, "start time must be HH:MM (24-hour clock)"
		}
		if _, _, ok := parseClockHHMM(w.End); !ok {
			return nil, "end time must be HH:MM (24-hour clock)"
		}
		if w.Start == w.End {
			return nil, "on time and off time cannot be identical"
		}
		seen := map[int]bool{}
		var days []int
		for _, d := range w.Days {
			if d < 0 || d > 6 {
				return nil, "weekday must be between 0 (Sunday) and 6 (Saturday)"
			}
			if !seen[d] {
				seen[d] = true
				days = append(days, d)
			}
		}
		if len(days) == 0 {
			return nil, "pick at least one weekday for each schedule window"
		}
		sort.Ints(days)
		out = append(out, wifiScheduleWindow{Days: days, Start: w.Start, End: w.End})
	}
	return out, ""
}

func summarizeWifiSchedule(enabled bool, windows []wifiScheduleWindow, pausedUntil *time.Time, now time.Time) string {
	if pausedUntil != nil && pausedUntil.After(now) {
		return "Paused until " + pausedUntil.Local().Format("15:04 Mon")
	}
	if !enabled || len(windows) == 0 {
		return "Always on (no schedule)"
	}
	dayNames := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	parts := make([]string, 0, len(windows))
	for _, w := range windows {
		ds := make([]string, 0, len(w.Days))
		for _, d := range w.Days {
			if d >= 0 && d < len(dayNames) {
				ds = append(ds, dayNames[d])
			}
		}
		parts = append(parts, strings.Join(ds, "/")+" "+w.Start+"–"+w.End)
	}
	return strings.Join(parts, "; ")
}

func scheduleClockWarningFromCfg(cfg uciConfig) string {
	if cfg == nil {
		return ""
	}
	var reasons []string
	if ntp := cfg["system.ntp.enabled"]; ntp != "" && ntp != "1" {
		reasons = append(reasons, "NTP client is disabled")
	}
	if cfg["system.@system[0].zonename"] == "" && cfg["system.@system[0].timezone"] == "" {
		reasons = append(reasons, "timezone is not explicitly set")
	}
	if len(reasons) == 0 {
		return ""
	}
	return "Check device clock and timezone (" + strings.Join(reasons, ", ") + ") so off-times match local wall time."
}

// ssidWirelessSections returns the sorted UCI wireless wifi-iface section names carrying ssid.
func ssidWirelessSections(cfg uciConfig, ssid string) []string {
	if cfg == nil {
		return nil
	}
	var secs []string
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
			continue
		}
		sec := parts[1]
		if !uciSectionPattern.MatchString(sec) {
			continue
		}
		if mode := cfg[path+".mode"]; mode != "" && mode != "ap" {
			continue
		}
		if cfg[path+".ssid"] == ssid {
			secs = append(secs, sec)
		}
	}
	sort.Strings(secs)
	return secs
}

func scheduleDeviceLocation(cfg uciConfig) *time.Location {
	if cfg != nil {
		if zn := strings.TrimSpace(cfg["system.@system[0].zonename"]); zn != "" {
			if loc, err := time.LoadLocation(zn); err == nil {
				return loc
			}
		}
		tz := strings.TrimSpace(cfg["system.@system[0].timezone"])
		if strings.HasPrefix(tz, "UTC") || strings.HasPrefix(tz, "GMT") {
			return time.UTC
		}
	}
	return time.Local
}

func sortUniqueDays(days []int) []string {
	seen := map[int]bool{}
	var uniq []int
	for _, d := range days {
		norm := ((d % 7) + 7) % 7
		if !seen[norm] {
			seen[norm] = true
			uniq = append(uniq, norm)
		}
	}
	sort.Ints(uniq)
	out := make([]string, len(uniq))
	for i, d := range uniq {
		out[i] = strconv.Itoa(d)
	}
	return out
}

func scheduleActiveAt(windows []wifiScheduleWindow, t time.Time) bool {
	wd := int(t.Weekday())
	prevWd := (wd + 6) % 7
	curMin := t.Hour()*60 + t.Minute()
	for _, w := range windows {
		sh, sm, ok1 := parseClockHHMM(w.Start)
		eh, em, ok2 := parseClockHHMM(w.End)
		if !ok1 || !ok2 {
			continue
		}
		sMin, eMin := sh*60+sm, eh*60+em
		hasDay := func(day int) bool {
			for _, d := range w.Days {
				if d == day {
					return true
				}
			}
			return false
		}
		if eMin > sMin {
			if hasDay(wd) && curMin >= sMin && curMin < eMin {
				return true
			}
		} else {
			// Overnight window: [sMin..24:00) on d, or [00:00..eMin) on d+1.
			if (hasDay(wd) && curMin >= sMin) || (hasDay(prevWd) && curMin < eMin) {
				return true
			}
		}
	}
	return false
}

// wifiScheduleCronGuard waits (up to ~6 min, longer than the 5 min Wi-Fi rollback window) while rpcd holds
// a pending apply-with-rollback snapshot (/var/run/rpcd/snapshot-files, rpcd uci.c RPC_SNAPSHOT_FILES), then
// runs the toggle only when it is clear, so the cron never commits into an armed OM rollback or another
// apply. No "#" and no "%" in a cron command (BusyBox).
const wifiScheduleCronGuard = "n=0; while [ -n \"$(ls /var/run/rpcd/snapshot-files 2>/dev/null)\" ] && [ $n -lt 72 ]; do sleep 5; n=$((n+1)); done; [ -z \"$(ls /var/run/rpcd/snapshot-files 2>/dev/null)\" ] && "

// renderWifiScheduleCrontabBlock builds a tagged crontab block toggling each validated wireless
// section via stock uci/wifi commands. Empty windows + no active pause returns "".
func renderWifiScheduleCrontabBlock(slug string, sections []string, enabled bool, windows []wifiScheduleWindow, pausedUntil *time.Time, devLoc *time.Location, now time.Time) string {
	var validSecs []string
	for _, s := range sections {
		if uciSectionPattern.MatchString(s) {
			validSecs = append(validSecs, s)
		}
	}
	hasPause := pausedUntil != nil && pausedUntil.After(now)
	hasWindows := enabled && len(windows) > 0
	if len(validSecs) == 0 || (!hasPause && !hasWindows) {
		return ""
	}
	if devLoc == nil {
		devLoc = time.Local
	}

	buildToggle := func(disable bool) string {
		val := "0"
		if disable {
			val = "1"
		}
		var b strings.Builder
		for _, s := range validSecs {
			fmt.Fprintf(&b, "/sbin/uci set wireless.%s.disabled=%s; ", s, val)
		}
		b.WriteString("/sbin/uci commit wireless; /sbin/wifi reload >/dev/null 2>&1")
		return wifiScheduleCronGuard + "{ " + b.String() + "; }"
	}

	var out strings.Builder
	fmt.Fprintf(&out, "%s%s\n", wifiScheduleTagPrefix, slug)
	if hasWindows {
		for _, w := range windows {
			sh, sm, ok1 := parseClockHHMM(w.Start)
			eh, em, ok2 := parseClockHHMM(w.End)
			if !ok1 || !ok2 {
				continue
			}
			var offDayInts []int
			overnight := eh < sh || (eh == sh && em < sm)
			for _, d := range w.Days {
				if overnight {
					offDayInts = append(offDayInts, (d+1)%7)
				} else {
					offDayInts = append(offDayInts, d)
				}
			}
			fmt.Fprintf(&out, "%d %d * * %s %s\n", sm, sh, strings.Join(sortUniqueDays(w.Days), ","), buildToggle(false))
			fmt.Fprintf(&out, "%d %d * * %s %s\n", em, eh, strings.Join(sortUniqueDays(offDayInts), ","), buildToggle(true))
		}
	}
	if hasPause {
		t := pausedUntil.In(devLoc)
		if !hasWindows || scheduleActiveAt(windows, t) {
			// No "#" anywhere in a cron command: BusyBox crond treats it as a comment even inside
			// quotes and the whole command then fails (lab item 5). The line removes itself by its own marker.
			fmt.Fprintf(&out, "%d %d %d %d * %s; p=\"/tmp/om-p.$$\"; grep -v 'ompause_%s' /etc/crontabs/root > \"$p\" && mv \"$p\" /etc/crontabs/root; : ompause_%s\n",
				t.Minute(), t.Hour(), t.Day(), int(t.Month()), buildToggle(false), slug, slug)
		}
	}
	fmt.Fprintf(&out, "%s%s\n", wifiScheduleTagEnd, slug)
	return out.String()
}

// wifiScheduleApplyOperation updates the tagged block for slug in /etc/crontabs/root (supplied
// via stdin), restarts cron, and optionally toggles wireless.<sec>.disabled right away.
func wifiScheduleApplyOperation(slug string, sections []string, disableNow *bool) operation {
	var uciToggle strings.Builder
	if disableNow != nil {
		if *disableNow {
			for _, s := range sections {
				if uciSectionPattern.MatchString(s) {
					fmt.Fprintf(&uciToggle, "uci set \"wireless.%s.disabled=1\" || exit 1\n", s)
				}
			}
			if uciToggle.Len() > 0 {
				uciToggle.WriteString("uci commit wireless || exit 1\n")
				uciToggle.WriteString("wifi reload >/dev/null 2>&1 || true\n")
			}
		} else {
			uciToggle.WriteString("chg=0\n")
			for _, s := range sections {
				if uciSectionPattern.MatchString(s) {
					fmt.Fprintf(&uciToggle, "if [ \"$(uci -q get wireless.%s.disabled)\" = \"1\" ]; then uci set \"wireless.%s.disabled=0\" && chg=1; fi\n", s, s)
				}
			}
			uciToggle.WriteString("if [ \"$chg\" = \"1\" ]; then uci commit wireless && (wifi reload >/dev/null 2>&1 || true); fi\n")
		}
	}

	cmd := fmt.Sprintf("sh -c '\n"+
		"mkdir -p /etc/crontabs || exit 1\n"+
		"touch /etc/crontabs/root || exit 1\n"+
		"bak=\"/tmp/om-cron.bak.$$\"\n"+
		"nxt=\"/tmp/om-cron.next.$$\"\n"+
		"cp /etc/crontabs/root \"$bak\" || exit 1\n"+
		"awk -v b=\"%s%s\" -v e=\"%s%s\" '\\''\n"+
		"  $0 == b { skip = 1; next }\n"+
		"  $0 == e { skip = 0; next }\n"+
		"  !skip { print }\n"+
		"'\\'' \"$bak\" > \"$nxt\" || { rm -f \"$bak\" \"$nxt\"; exit 1; }\n"+
		"cat >> \"$nxt\" || { rm -f \"$bak\" \"$nxt\"; exit 1; }\n"+
		"mv \"$nxt\" /etc/crontabs/root || { rm -f \"$bak\" \"$nxt\"; exit 1; }\n"+
		"rm -f \"$bak\"\n"+
		"/etc/init.d/cron restart >/dev/null 2>&1 || /etc/init.d/cron reload >/dev/null 2>&1 || true\n"+
		"%s"+
		"if [ \"$(date +%%Y)\" -lt 2024 ] 2>/dev/null; then echo CLOCK_WARN=1; else echo CLOCK_OK=1; fi\n"+
		"'",
		wifiScheduleTagPrefix, slug,
		wifiScheduleTagEnd, slug,
		uciToggle.String(),
	)

	return operation{
		Name: "opWifiSchedule", Label: "Update Wi-Fi network schedule",
		Class: operationWrite, Roles: rolesAdmin,
		Timeout: 45 * time.Second, OutputLimit: 16 * 1024, Audit: auditTransactional,
		command: cmd,
	}
}

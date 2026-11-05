package main

import (
	"fmt"
	"sort"
	"strings"
)

// Built-image check: the build server reports the packages the finished image really
// contains (its "manifest"). Before anything is staged, that list is compared with what
// the device runs now. Losing something the device cannot be reached or managed without
// blocks the upgrade; losing anything else must be acknowledged at flash time.

const imageCheckListMax = 25

// wifiDriverPrefixes name Wi-Fi driver kernel modules. Losing one can silently remove a
// radio.
var wifiDriverPrefixes = []string{"kmod-mac80211", "kmod-cfg80211", "kmod-ath", "kmod-mt76", "kmod-mt79", "kmod-mt7",
	"kmod-brcm", "kmod-iwlwifi", "kmod-rt2", "kmod-rtw", "kmod-rtl8", "kmod-wil6210", "kmod-mwifiex", "kmod-carl9170",
	"kmod-b43", "kmod-rsi", "kmod-qca", "kmod-wlcore", "kmod-wl18"}

func hasAnyPrefix(name string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func isWifiDriver(name string) bool { return hasAnyPrefix(name, wifiDriverPrefixes) }

func isPackageManager(name string) bool {
	return name == "opkg" || name == "apk" || strings.HasPrefix(name, "apk-")
}

func isWpad(name string) bool {
	return strings.HasPrefix(name, "wpad") || (strings.HasPrefix(name, "hostapd") && name != "hostapd-common")
}

// driverFamily is the part of a driver name that stays the same between its variants,
// such as kmod-ath10k for kmod-ath10k-ct and kmod-ath10k-ct-smallbuffers.
func driverFamily(name string) string {
	parts := strings.SplitN(name, "-", 3)
	if len(parts) >= 2 {
		return parts[0] + "-" + parts[1]
	}
	return name
}

func capList(names []string) string {
	sort.Strings(names)
	if len(names) > imageCheckListMax {
		return strings.Join(names[:imageCheckListMax], ", ") + fmt.Sprintf(" and %d more", len(names)-imageCheckListMax)
	}
	return strings.Join(names, ", ")
}

// checkBuiltImage compares the build's package list with the device's pre-flash
// inventory. Blockers stop the upgrade; warnings list what would be lost otherwise.
// Packages the plan already announced as removed or unavailable are not repeated.
func checkBuiltImage(pre firmwareManifest, plan firmwarePlan, built map[string]string) (blockers, warnings []string) {
	if len(built) == 0 {
		return []string{"The build server did not report the package list of the image, so it cannot be checked against the device. Nothing was staged."}, nil
	}
	have := make(map[string]bool, len(built)*2)
	for name := range built {
		have[name] = true
		have[abiFree(name)] = true
	}
	installed := make(map[string]bool, len(pre.Packages)*2)
	for _, p := range pre.Packages {
		installed[p.Name] = true
		installed[abiFree(p.Name)] = true
	}
	builtAny := func(match func(string) bool) bool {
		for name := range built {
			if match(name) {
				return true
			}
		}
		return false
	}
	preAny := func(match func(string) bool) bool {
		for _, p := range pre.Packages {
			if match(p.Name) {
				return true
			}
		}
		return false
	}
	block := func(format string, args ...any) { blockers = append(blockers, fmt.Sprintf(format, args...)) }

	if !builtAny(isPackageManager) {
		block("The image has no package manager (opkg or apk), so packages could not be installed afterwards.")
	}
	if preAny(func(n string) bool { return n == "dropbear" }) && !builtAny(func(n string) bool { return n == "dropbear" || n == "openssh-server" }) {
		block("The image has no SSH server (dropbear); OpenManage could no longer reach the device.")
	}
	if installed["uhttpd"] && !have["uhttpd"] {
		block("The image does not contain uhttpd, the device's web server.")
	}
	if (installed["luci"] || installed["luci-base"]) && !have["luci"] && !have["luci-base"] {
		block("The device has LuCI, but the image does not contain it.")
	}
	if preAny(isWpad) && !builtAny(isWpad) {
		block("The image has no wpad/hostapd, so Wi-Fi access points would stop working.")
	}
	var lostDrivers []string
	for _, p := range pre.Packages {
		if !isWifiDriver(p.Name) || have[p.Name] || have[abiFree(p.Name)] {
			continue
		}
		family := driverFamily(p.Name)
		if builtAny(func(n string) bool { return isWifiDriver(n) && driverFamily(n) == family }) {
			continue
		}
		lostDrivers = append(lostDrivers, p.Name)
	}
	if len(lostDrivers) > 0 {
		block("The image lacks Wi-Fi driver packages the device uses: %s.", capList(lostDrivers))
	}

	announced := map[string]bool{}
	for _, list := range [][]string{plan.Dropped, plan.Unavailable} {
		for _, n := range list {
			announced[n] = true
		}
	}
	for _, p := range plan.Packages {
		if strings.HasPrefix(p, "-") {
			announced[strings.TrimPrefix(p, "-")] = true
		}
	}
	for _, r := range plan.Renamed {
		announced[r.From] = true
	}
	var lost []string
	for _, p := range pre.Packages {
		n := p.Name
		switch {
		case have[n] || have[abiFree(n)] || announced[n]:
		case strings.HasPrefix(n, "lib"), isWifiDriver(n), isPackageManager(n), isWpad(n):
			// Libraries change names between releases; the others are covered above.
		default:
			lost = append(lost, n)
		}
	}
	if len(lost) > 0 {
		warnings = append(warnings, fmt.Sprintf("The built image does not contain %d package(s) the device has now, and they will be lost: %s.", len(lost), capList(lost)))
	}
	return blockers, warnings
}

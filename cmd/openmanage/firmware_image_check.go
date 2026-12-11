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
	"kmod-b43", "kmod-mwl8k", "kmod-rsi", "kmod-qca", "kmod-wlcore", "kmod-wl18"}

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
	return strings.HasPrefix(name, "wpad") || (strings.HasPrefix(name, "hostapd") && name != "hostapd-common" && name != "hostapd-utils")
}

// baseCritical are packages without which the device may not come back reachable.
var baseCritical = map[string]bool{"base-files": true, "busybox": true, "procd": true, "ubus": true, "ubusd": true,
	"uci": true, "rpcd": true, "netifd": true, "kernel": true, "libc": true, "musl": true}

func capList(names []string) string {
	sort.Strings(names)
	if len(names) > imageCheckListMax {
		return strings.Join(names[:imageCheckListMax], ", ") + fmt.Sprintf(" and %d more", len(names)-imageCheckListMax)
	}
	return strings.Join(names, ", ")
}

// checkBuiltImage compares the build's package list with the device's pre-flash
// inventory. Blockers stop the upgrade; warnings list what would be lost otherwise.
// Packages the plan already announced (a plan warning covers unavailable ones, and "-name"
// removals are shown) are not repeated; dropped ones are, as no plan warning names them.
func checkBuiltImage(pre firmwareManifest, plan firmwarePlan, built map[string]string) (blockers, warnings []string) {
	if len(built) == 0 {
		return []string{"The build server did not report the package list of the image, so it cannot be checked against the device. Nothing was staged."}, nil
	}
	have := make(map[string]bool, len(built)*2)
	for name := range built {
		have[name] = true
		have[abiFree(name)] = true
		have[abiVersionFree(name)] = true
	}
	installed := make(map[string]bool, len(pre.Packages)*2)
	for _, p := range pre.Packages {
		installed[p.Name] = true
		installed[abiFree(p.Name)] = true
		installed[abiVersionFree(p.Name)] = true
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
	// OpenSSH is no substitute: it uses other key files and a new host key, which this
	// flow neither migrates nor re-pins.
	if installed["dropbear"] && !have["dropbear"] {
		block("The image does not contain dropbear, the SSH server OpenManage uses to reach the device.")
	}
	var lostBase []string
	for _, p := range pre.Packages {
		if baseCritical[p.Name] && !have[p.Name] {
			lostBase = append(lostBase, p.Name)
		}
	}
	if len(lostBase) > 0 {
		block("The image lacks core system packages the device needs to boot and be reached: %s.", capList(lostBase))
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
	renamed := map[string]string{}
	for _, r := range plan.Renamed {
		renamed[r.From] = r.To
	}
	removed := map[string]bool{}
	for _, p := range plan.Packages {
		if strings.HasPrefix(p, "-") {
			removed[strings.TrimPrefix(p, "-")] = true
		}
	}
	// Any kernel module may carry the management link and the inventory cannot say which,
	// so a lost one blocks, as it does for package sets. A module the plan renames counts
	// as present when its new name is in the image.
	var lostModules, lostDrivers []string
	for _, p := range pre.Packages {
		n := p.Name
		if !strings.HasPrefix(n, "kmod-") || have[n] || have[abiFree(n)] || have[abiVersionFree(n)] || (renamed[n] != "" && have[renamed[n]]) {
			continue
		}
		if isWifiDriver(n) {
			lostDrivers = append(lostDrivers, n)
		} else if !removed[n] {
			lostModules = append(lostModules, n)
		}
	}
	if len(lostDrivers) > 0 {
		block("The image lacks Wi-Fi driver packages the device uses: %s.", capList(lostDrivers))
	}
	if len(lostModules) > 0 {
		block("The image lacks kernel modules the device has, one of which may carry its network link: %s.", capList(lostModules))
	}

	announced := map[string]bool{}
	for _, list := range [][]string{plan.Unavailable} {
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
		// Only a rename that really happened accounts for the old name; a wpad variant
		// change can lose features (802.11r/v), so it still warns.
		if (have[r.To] || have[abiFree(r.To)] || have[abiVersionFree(r.To)]) && !isWpad(r.From) {
			announced[r.From] = true
		}
	}
	var lost []string
	for _, p := range pre.Packages {
		n := p.Name
		switch {
		case have[n] || have[abiFree(n)] || have[abiVersionFree(n)] || announced[n]:
		case strings.HasPrefix(n, "lib"), strings.HasPrefix(n, "kmod-"), isPackageManager(n), baseCritical[n]:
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

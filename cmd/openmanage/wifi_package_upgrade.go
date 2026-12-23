package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// R1b: replace the basic wpad build with the full one on one access point (needed for
// 802.11v BSS transition). This file holds the fixed vocabulary of that job: the
// allowlist of package pairs, the fixed commands, the device-side swap script template,
// the space maths, the uplink heuristic and the rollback decision. Nothing here touches
// a device; wifi_package_upgrade_run.go drives it over SSH. See
// docs/firmware.md.

const (
	wifiPkgDir         = "/tmp/.om-wifi-pkg"
	wifiPkgScriptName  = "swap.sh"
	wifiPkgStageTimout = 4 * time.Minute
	// wifiPkgJobTimeout bounds the whole job: staging, the detached swap and a possible
	// automatic rollback.
	wifiPkgJobTimeout = 20 * time.Minute

	// Space rules (KiB). An installed package takes more than its file: the expansion
	// factor is a deliberately conservative guess for ipk/apk to unpacked size.
	wifiPkgInstallExpansion = 3
	wifiPkgFlashMarginKB    = 1024
	// With the packages' own installed sizes the estimate is exact, so a smaller margin does.
	wifiPkgExactMarginKB = 1024
	wifiPkgTmpMarginKB   = 4096
	// Before anything is downloaded the sizes are unknown, so these floors apply.
	wifiPkgMinFlashKB = 4096
	wifiPkgMinTmpKB   = 8192
)

// wifiApkWorld is the apk world file the swap script edits; a variable so tests can
// point it at a scratch file.
var wifiApkWorld = "/etc/apk/world"

// wifiApkDriftOperation asks apk what installing the full build would change, without
// fetching or installing anything. It removes the installed build in the same transaction,
// exactly like the real swap, because the two builds conflict and a plain add would fail.
func wifiApkDriftOperation(pkg, old string) (operation, bool) {
	if !validPackageName(pkg) || !validPackageName(old) {
		return operation{}, false
	}
	return readOperation("wifi_package_apk_drift", "Check the package set",
		"apk add --simulate "+pkg+" '!"+old+"' </dev/null 2>/dev/null"), true
}

var wifiApkSimLine = regexp.MustCompile(`(?i)^\s*(?:\(\d+/\d+\)\s+)?(?:installing|upgrading|downgrading)\s+([A-Za-z0-9+._~:-]{1,80})(?:\s+\(([^)]{1,40})\))?`)

// wifiApkDrift reads the simulated apk plan and keeps every package that is added or whose
// version differs from the installed inventory. The Wi-Fi package itself is not a drift.
func wifiApkDrift(output string, installed []firmwarePackage, skip string) []wifiPackageChange {
	have := map[string]string{}
	for _, p := range installed {
		have[p.Name] = p.Version
	}
	seen := map[string]bool{}
	out := []wifiPackageChange{}
	for _, line := range strings.Split(output, "\n") {
		m := wifiApkSimLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil || m[1] == skip || seen[m[1]] {
			continue
		}
		from := have[m[1]]
		to := strings.TrimSpace(m[2])
		if i := strings.Index(to, "->"); i >= 0 {
			to = strings.TrimSpace(to[i+2:])
		}
		if to == "" && from == "" {
			continue // no version to show and nothing installed: not a change we can name
		}
		if to != "" && to == from {
			continue
		}
		seen[m[1]] = true
		out = append(out, wifiPackageChange{Name: m[1], From: from, To: to})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// wifiApkDriftCheck fails closed when apk cannot simulate the dependency changes.
// An empty drift list is meaningful only after a successful simulation.
func wifiApkDriftCheck(status, output string, installed []firmwarePackage, skip string) ([]wifiPackageChange, upgradeCheck) {
	if status != "ok" {
		return nil, upgradeCheck{Name: "package dependency simulation", Status: "failed",
			Detail: "the package manager could not check additional package changes; the upgrade is blocked"}
	}
	return wifiApkDrift(output, installed, skip), upgradeCheck{Name: "package dependency simulation", Status: "ok",
		Detail: "additional package changes were checked"}
}

// wifiPackageVariants is the only source of package names for this job: installed basic
// or mini build -> full build with the same TLS library. Mini builds have no TLS
// library, so they map to the default mbedtls full build. Names never come from a
// request.
var wifiPackageVariants = map[string]string{
	"wpad-basic-mbedtls": "wpad-mbedtls",
	"wpad-basic-wolfssl": "wpad-wolfssl",
	"wpad-basic-openssl": "wpad-openssl",
	"wpad-mini":          "wpad-mbedtls",
}

// wifiPackageFull lists builds that already support 802.11v; nothing to upgrade.
var wifiPackageFull = map[string]bool{
	"wpad-mbedtls": true, "wpad-wolfssl": true, "wpad-openssl": true, "wpad": true,
	"wpad-mesh-mbedtls": true, "wpad-mesh-wolfssl": true, "wpad-mesh-openssl": true,
}

// wifiSwapAllowed is the one allowlist for a pair: the installed build may be replaced by
// its full build of the same library (R1b), or by a mesh build (PS1), which any installed
// wpad build may become. Names never come from a request without passing this.
func wifiSwapAllowed(oldPkg, newPkg string) bool {
	if newPkg == "" || oldPkg == newPkg {
		return false
	}
	if wifiPackageVariants[oldPkg] == newPkg {
		return true
	}
	_, known := wifiPackageVariants[oldPkg]
	return meshWpadFull[newPkg] && (known || wifiPackageFull[oldPkg])
}

type wifiVariant struct {
	Current        string
	CurrentVersion string
	Target         string
	Full           bool
}

// wifiVariantFor finds the installed wpad build in the inventory.
//
// want is empty for the R1b upgrade (basic or mini to the full build of the same library). A
// non-empty want must be a wpad-mesh-* build: the installed build is then replaced by it, and a
// device that already runs want is Full (nothing to do).
func wifiVariantFor(m firmwareManifest, want string) (wifiVariant, []upgradeCheck) {
	checks := []upgradeCheck{}
	switch m.PackageManager {
	case "opkg":
	case "apk":
	default:
		return wifiVariant{}, append(checks, upgradeCheck{Name: "package manager", Status: "failed", Detail: "the device package manager is not supported"})
	}
	var found []firmwarePackage
	for _, p := range m.Packages {
		if _, ok := wifiPackageVariants[p.Name]; ok || wifiPackageFull[p.Name] {
			found = append(found, p)
		}
	}
	switch {
	case len(found) == 0:
		return wifiVariant{}, append(checks, upgradeCheck{Name: "Wi-Fi package", Status: "failed", Detail: "no supported wpad build is installed (basic or mini variants of mbedtls, wolfssl or openssl are supported)"})
	case len(found) > 1:
		return wifiVariant{}, append(checks, upgradeCheck{Name: "Wi-Fi package", Status: "failed", Detail: "more than one wpad build is installed; this is not a state to change automatically"})
	}
	p := found[0]
	if want != "" {
		if !meshWpadFull[want] {
			return wifiVariant{}, append(checks, upgradeCheck{Name: "Wi-Fi package", Status: "failed", Detail: want + " is not a supported mesh Wi-Fi package"})
		}
		if p.Name == want {
			return wifiVariant{Current: p.Name, CurrentVersion: p.Version, Full: true},
				append(checks, upgradeCheck{Name: "Wi-Fi package", Status: "ok", Detail: p.Name + " is already installed; nothing to change"})
		}
		if !wifiSwapAllowed(p.Name, want) {
			return wifiVariant{}, append(checks, upgradeCheck{Name: "Wi-Fi package", Status: "failed", Detail: p.Name + " cannot be replaced by " + want + " automatically"})
		}
		if p.Version == "" || !packageVersionPattern.MatchString(p.Version) {
			return wifiVariant{}, append(checks, upgradeCheck{Name: "Wi-Fi package", Status: "failed", Detail: "the installed version of " + p.Name + " could not be read, so it cannot be restored exactly"})
		}
		return wifiVariant{Current: p.Name, CurrentVersion: p.Version, Target: want},
			append(checks, upgradeCheck{Name: "Wi-Fi package", Status: "ok", Detail: p.Name + " " + p.Version + " can be replaced by " + want})
	}
	if wifiPackageFull[p.Name] {
		return wifiVariant{Current: p.Name, CurrentVersion: p.Version, Full: true},
			append(checks, upgradeCheck{Name: "Wi-Fi package", Status: "ok", Detail: p.Name + " is already a full build; nothing to upgrade"})
	}
	if p.Version == "" || !packageVersionPattern.MatchString(p.Version) {
		return wifiVariant{}, append(checks, upgradeCheck{Name: "Wi-Fi package", Status: "failed", Detail: "the installed version of " + p.Name + " could not be read, so it cannot be restored exactly"})
	}
	return wifiVariant{Current: p.Name, CurrentVersion: p.Version, Target: wifiPackageVariants[p.Name]},
		append(checks, upgradeCheck{Name: "Wi-Fi package", Status: "ok", Detail: p.Name + " " + p.Version + " can be replaced by " + wifiPackageVariants[p.Name]})
}

// ---- space ----

// wifiPackagePreSpace is the check made before anything is downloaded.
func wifiPackagePreSpace(overlayFreeKB, tmpFreeKB int64) []upgradeCheck {
	checks := []upgradeCheck{}
	add := func(name string, free, need int64) {
		switch {
		case free <= 0:
			checks = append(checks, upgradeCheck{Name: name, Status: "failed", Detail: "free space could not be read"})
		case free < need:
			checks = append(checks, upgradeCheck{Name: name, Status: "failed", Detail: fmt.Sprintf("%s KiB free, at least %s KiB needed", strconv.FormatInt(free, 10), strconv.FormatInt(need, 10))})
		default:
			checks = append(checks, upgradeCheck{Name: name, Status: "ok", Detail: fmt.Sprintf("%d KiB free (at least %d needed before download)", free, need)})
		}
	}
	add("flash space", overlayFreeKB, wifiPkgMinFlashKB)
	add("temporary space (/tmp)", tmpFreeKB, wifiPkgMinTmpKB)
	return checks
}

// wifiPackageFlashNeedKB is the flash room the swap needs when the installed sizes could
// not be read. Staged files live in /tmp, so flash holds only the installed set: the new
// one, or after a rollback the old one (the new one is removed first), so the larger of
// the two plus a margin is the peak. The download size times an expansion factor is a
// deliberately high guess; wifiPackageFlashNeedExactKB replaces it whenever possible.
func wifiPackageFlashNeedKB(newKB, oldKB int64) int64 {
	return wifiPkgInstallExpansion*max(newKB, oldKB) + wifiPkgFlashMarginKB
}

// wifiPackageFlashNeedExactKB uses the installed sizes the packages declare. The swap
// removes the old build as it adds the new set, so the net growth is new minus old; a
// rollback needs the old build back once the new set is removed.
func wifiPackageFlashNeedExactKB(newInstKB, oldInstKB int64) int64 {
	return max(newInstKB-oldInstKB, oldInstKB, 0) + wifiPkgExactMarginKB
}

// wifiPackageStagedSpace is the exact check made once both sets are staged. tmpFreeKB
// is measured after staging, so the staged files are already paid for; only the margin
// must remain.
//
// newInstKB and oldInstKB are the installed sizes the packages declare; zero or less means
// they could not be read, and the download size times an expansion factor is used instead.
func wifiPackageStagedSpace(newKB, oldKB, newInstKB, oldInstKB, overlayFreeKB, tmpFreeKB int64) []upgradeCheck {
	checks := []upgradeCheck{}
	need := wifiPackageFlashNeedKB(newKB, oldKB)
	how := fmt.Sprintf("largest of new %d KiB and old %d KiB staged, installed size estimated at %dx, %d KiB margin", newKB, oldKB, wifiPkgInstallExpansion, wifiPkgFlashMarginKB)
	if newInstKB > 0 && oldInstKB > 0 {
		need = wifiPackageFlashNeedExactKB(newInstKB, oldInstKB)
		how = fmt.Sprintf("new set installs %d KiB, the old build frees %d KiB, %d KiB margin", newInstKB, oldInstKB, wifiPkgExactMarginKB)
	}
	if overlayFreeKB < need {
		checks = append(checks, upgradeCheck{Name: "flash space for the swap", Status: "failed",
			Detail: fmt.Sprintf("%d KiB free in flash, %d KiB needed (%s)", overlayFreeKB, need, how)})
	} else {
		checks = append(checks, upgradeCheck{Name: "flash space for the swap", Status: "ok",
			Detail: fmt.Sprintf("%d KiB free in flash, %d KiB needed", overlayFreeKB, need)})
	}
	if tmpFreeKB < wifiPkgTmpMarginKB {
		checks = append(checks, upgradeCheck{Name: "temporary space (/tmp)", Status: "failed",
			Detail: fmt.Sprintf("only %d KiB left in /tmp after staging, %d KiB margin needed", tmpFreeKB, wifiPkgTmpMarginKB)})
	} else {
		checks = append(checks, upgradeCheck{Name: "temporary space (/tmp)", Status: "ok",
			Detail: fmt.Sprintf("%d KiB left in /tmp after staging both sets (%d KiB + %d KiB)", tmpFreeKB, newKB, oldKB)})
	}
	return checks
}

// ---- Wi-Fi read-back ----

type wifiReadback struct {
	Up       int // radios reported up by netifd
	Hostapd  int // hostapd ubus objects, one per AP interface
	BSSTrans int // of those, objects that offer BSS transition requests
	OK       bool
	// Off is set on a baseline when Wi-Fi is down because the configuration turns every radio
	// off (a fresh device). There is nothing to lose or to read back, so the swap is allowed.
	Off bool
}

var wifiReadbackPattern = regexp.MustCompile(`^up=(\d{1,3}) hostapd=(\d{1,3}) bss=(\d{1,3})$`)

func parseWifiReadback(line string) wifiReadback {
	m := wifiReadbackPattern.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return wifiReadback{}
	}
	up, _ := strconv.Atoi(m[1])
	h, _ := strconv.Atoi(m[2])
	b, _ := strconv.Atoi(m[3])
	return wifiReadback{Up: up, Hostapd: h, BSSTrans: b, OK: true}
}

// wifiReadbackGood: Wi-Fi is at least as up as before, every AP interface has a
// hostapd object, and (for the new build) each of them offers BSS transition.
func wifiReadbackGood(now, baseline wifiReadback, needTransition bool) bool {
	if baseline.Off {
		return now.OK
	}
	if !now.OK || !baseline.OK || now.Hostapd < 1 || now.Hostapd < baseline.Hostapd || now.Up < baseline.Up {
		return false
	}
	return !needTransition || now.BSSTrans >= now.Hostapd
}

// wifiHasNoRadio reports whether the wireless config names no radio, as on a device
// without Wi-Fi hardware.
func wifiHasNoRadio(wirelessLines []string) bool {
	for _, line := range wirelessLines {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && strings.HasPrefix(key, "wireless.") && strings.Trim(value, "'\"") == "wifi-device" {
			return false
		}
	}
	return true
}

// wifiOffByConfig reports whether the wireless config leaves no network switched on: every
// wifi-iface is disabled, or sits on a disabled radio. An empty config counts as off. A fresh
// OpenWrt ships this way, and a swap there cannot cut anything off.
func wifiOffByConfig(wirelessLines []string) bool {
	type sec struct{ typ, device, disabled string }
	secs := map[string]*sec{}
	for _, line := range wirelessLines {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		rest, found := strings.CutPrefix(key, "wireless.")
		if !ok || !found || rest == "" {
			continue
		}
		value = strings.Trim(value, "'\"")
		name, opt, _ := strings.Cut(rest, ".")
		s := secs[name]
		if s == nil {
			if len(secs) >= 64 {
				continue
			}
			s = &sec{}
			secs[name] = s
		}
		switch opt {
		case "":
			s.typ = value
		case "device":
			s.device = value
		case "disabled":
			s.disabled = value
		}
	}
	for _, s := range secs {
		if s.typ != "wifi-iface" || s.disabled == "1" {
			continue
		}
		if d := secs[s.device]; d != nil && d.disabled == "1" {
			continue
		}
		return false
	}
	return true
}

// ---- uplink heuristic ----

type wifiUplink struct {
	DefaultDev  string
	DefaultKind string // wired, wireless, bridge
	Members     map[string]string
	WifiClient  []string // enabled wifi-iface sections in sta, mesh or adhoc mode, or ap with wds
	Known       bool
}

var uplinkNamePattern = regexp.MustCompile(`^[A-Za-z0-9._@:-]{1,32}$`)

// parseWifiUplink reads the "@@uplink" and "@@wireless" sections of the probe.
func parseWifiUplink(uplinkLines, wirelessLines []string) wifiUplink {
	u := wifiUplink{Members: map[string]string{}}
	validKind := func(k string) bool { return k == "wired" || k == "wireless" || k == "bridge" }
	for _, line := range uplinkLines {
		f := strings.Fields(line)
		if len(f) != 3 || !uplinkNamePattern.MatchString(f[1]) || !validKind(f[2]) {
			continue
		}
		switch f[0] {
		case "default":
			u.DefaultDev, u.DefaultKind, u.Known = f[1], f[2], true
		case "member":
			if len(u.Members) < 64 {
				u.Members[f[1]] = f[2]
			}
		}
	}
	type section struct {
		typ, mode, disabled, wds string
	}
	secs := map[string]*section{}
	order := []string{}
	for _, line := range wirelessLines {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		value = strings.Trim(value, "'\"")
		rest, found := strings.CutPrefix(key, "wireless.")
		if !found || rest == "" {
			continue
		}
		name, opt, _ := strings.Cut(rest, ".")
		s := secs[name]
		if s == nil {
			if len(secs) >= 64 {
				continue
			}
			s = &section{}
			secs[name] = s
			order = append(order, name)
		}
		switch opt {
		case "":
			s.typ = value
		case "mode":
			s.mode = value
		case "disabled":
			s.disabled = value
		case "wds":
			s.wds = value
		}
	}
	for _, name := range order {
		s := secs[name]
		if s.typ != "wifi-iface" || s.disabled == "1" {
			continue
		}
		if s.mode == "sta" || s.mode == "mesh" || s.mode == "adhoc" || (s.mode == "ap" && s.wds == "1") {
			u.WifiClient = append(u.WifiClient, name)
		}
	}
	return u
}

// wifiUplinkCheck refuses unless the AP demonstrably has a wired path to the router.
// It is a heuristic over live state (see docs/firmware.md): when in doubt it
// refuses, because replacing the Wi-Fi package restarts Wi-Fi and a Wi-Fi-only uplink
// would cut the AP off from OpenManage, and from the router, mid-swap.
func wifiUplinkCheck(u wifiUplink) upgradeCheck {
	const name = "wired uplink"
	if len(u.WifiClient) > 0 {
		return upgradeCheck{Name: name, Status: "failed", Detail: "this AP has a Wi-Fi client, mesh, ad-hoc or WDS interface (" + strings.Join(u.WifiClient, ", ") + "), so its link to the router may be wireless. Restarting Wi-Fi could cut it off."}
	}
	if !u.Known {
		return upgradeCheck{Name: name, Status: "failed", Detail: "no default route was found, so the way this AP reaches the router could not be confirmed as wired"}
	}
	switch u.DefaultKind {
	case "wireless":
		return upgradeCheck{Name: name, Status: "failed", Detail: "the default route leaves through a wireless interface (" + u.DefaultDev + ")"}
	case "bridge":
		wired := []string{}
		for m, kind := range u.Members {
			if kind == "wired" {
				wired = append(wired, m)
			}
		}
		if len(wired) == 0 {
			return upgradeCheck{Name: name, Status: "failed", Detail: "the bridge " + u.DefaultDev + " has no wired port, so its only way to the router would be Wi-Fi"}
		}
		return upgradeCheck{Name: name, Status: "ok", Detail: "default route via " + u.DefaultDev + " with a wired port and no Wi-Fi client or mesh interface"}
	default:
		return upgradeCheck{Name: name, Status: "ok", Detail: "default route via wired interface " + u.DefaultDev + " and no Wi-Fi client or mesh interface"}
	}
}

// ---- fixed device commands ----

// wifiReadbackShell defines rb, which sets UP, H and B: radios up, hostapd objects
// and hostapd objects that offer BSS transition requests. OpenWrt's hostapd registers
// the bss_transition_request ubus method only when built with CONFIG_WNM, which the
// full builds set and the basic and mini builds do not.
const wifiReadbackShell = `rb() {
UP=$(ubus call network.wireless status 2>/dev/null | grep -c '"up": true')
H=0; B=0
for o in $(ubus list 'hostapd.*' 2>/dev/null); do
H=$((H+1))
if ubus -v list "$o" 2>/dev/null | grep -q '"bss_transition_request"'; then B=$((B+1)); fi
done
}
`

// wifiProbeCommand is read-only: uplink facts, Wi-Fi state, free /tmp and whether a
// staging directory is left over.
const wifiProbeCommand = `exec 2>/dev/null
` + wifiReadbackShell + `cls() { if [ -d /sys/class/net/$1/wireless ] || [ -e /sys/class/net/$1/phy80211 ]; then echo wireless; elif [ -d /sys/class/net/$1/bridge ]; then echo bridge; else echo wired; fi; }
echo @@uplink
d=$(ip -4 route show default | awk '{for(i=1;i<NF;i++)if($i=="dev"){print $(i+1);exit}}')
if [ -n "$d" ]; then
echo "default $d $(cls $d)"
if [ -d /sys/class/net/$d/brif ]; then for m in $(ls /sys/class/net/$d/brif); do echo "member $m $(cls $m)"; done; fi
fi
echo @@wireless; uci -q show wireless
echo @@tmp; df -k /tmp
echo @@wifi; rb; echo "up=$UP hostapd=$H bss=$B"
echo @@stage; if [ -e ` + wifiPkgDir + ` ]; then echo present; else echo absent; fi
echo @@swapstatus; cat ` + wifiPkgDir + `/status
true`

var wifiProbeOperation = operation{
	Name: "wifi_package_probe", Label: "Wi-Fi package probe", Class: operationRead,
	Roles: rolesAdmin, Timeout: healthCheckTimeout, OutputLimit: firmwareInventoryLimit,
	Audit: auditBestEffort, command: wifiProbeCommand,
}

var wifiReadbackOperation = operation{
	Name: "wifi_package_readback", Label: "Wi-Fi read-back", Class: operationRead,
	Roles: rolesAdmin, Timeout: healthCheckTimeout, OutputLimit: 256,
	Audit: auditBestEffort, command: "exec 2>/dev/null\n" + wifiReadbackShell + `rb; echo "up=$UP hostapd=$H bss=$B"`,
}

var wifiStatusOperation = operation{
	Name: "wifi_package_status", Label: "Wi-Fi package swap status", Class: operationRead,
	Roles: rolesAdmin, Timeout: healthCheckTimeout, OutputLimit: 64,
	Audit: auditBestEffort, command: "cat " + wifiPkgDir + "/status 2>/dev/null",
}

// wifiInstalledSizeShell defines sz DIR, which prints the total installed size in bytes
// that the staged packages declare (apk: apk query Installed-Size, opkg: Installed-Size), or "bad"
// when any file's size cannot be read.
const wifiInstalledSizeShell = `sz() { t=0; for f in "$1"/*.apk "$1"/*.ipk; do [ -f "$f" ] || continue; ` +
	`case "$f" in *.apk) n=${f##*/}; n=${n%%_*}; b=$(apk query --fields name,installed-size "$n" 2>/dev/null | awk '/^Installed-Size:/{print $2; exit}');; ` +
	`*) b=$(tar -xzOf "$f" ./control.tar.gz 2>/dev/null | tar -xzO ./control 2>/dev/null | awk '/^Installed-Size:/{print $2; exit}');; esac; ` +
	`case "$b" in ''|*[!0-9]*) echo bad; return;; esac; t=$((t+b)); done; echo $t; };`

// wifiStagedListOperation lists what was downloaded and the free /tmp left.
var wifiStagedListOperation = operation{
	Name: "wifi_package_staged", Label: "List staged Wi-Fi packages", Class: operationRead,
	Roles: rolesAdmin, Timeout: healthCheckTimeout, OutputLimit: 16 * 1024,
	Audit: auditBestEffort,
	command: "exec 2>/dev/null; echo @@new; ls -1 " + wifiPkgDir + "/new; echo @@old; ls -1 " + wifiPkgDir + "/old" +
		"; echo @@size; du -sk " + wifiPkgDir + "/new " + wifiPkgDir + "/old" +
		"; echo @@isize; " + wifiInstalledSizeShell + " echo \"new $(sz " + wifiPkgDir + "/new)\"; echo \"old $(sz " + wifiPkgDir + "/old)\"; echo @@tmp; df -k /tmp; true",
}

// wifiCacheCleanOperation removes what the package manager keeps after the staged install: apk's
// download cache and opkg's downloaded files and lists. Best effort; the installed packages are not
// touched, and later installs fetch fresh lists.
func wifiCacheCleanOperation(manager string) operation {
	cmd := "rm -f /var/cache/apk/* /etc/apk/cache/* 2>/dev/null; true"
	if manager == "opkg" {
		cmd = "rm -f /var/opkg-lists/* /tmp/*.ipk 2>/dev/null; true"
	}
	return packageOperation("wifi_package_cache_clean_"+manager, "Remove package manager caches", cmd, healthCheckTimeout)
}

var (
	opWifiPkgCleanup = packageOperation("wifi_package_cleanup", "Remove staged Wi-Fi packages", "rm -rf "+wifiPkgDir, healthCheckTimeout)
	// mkdir fails if the directory exists, so a local process cannot pre-create it.
	opWifiPkgMkdir = packageOperation("wifi_package_mkdir", "Create staging directory",
		"umask 077; mkdir -m 700 "+wifiPkgDir+" && mkdir "+wifiPkgDir+"/new "+wifiPkgDir+"/old", healthCheckTimeout)
	opWifiPkgHash = packageOperation("wifi_package_hash", "Record staged package hashes",
		"cd "+wifiPkgDir+" && sha256sum new/* old/* > staged.sha256", healthCheckTimeout)
	opWifiPkgWriteScript = packageOperation("wifi_package_script", "Write the swap script",
		"umask 077; cat > "+wifiPkgDir+"/"+wifiPkgScriptName, healthCheckTimeout)
	// The script runs in its own session with its output discarded, so a dropped SSH
	// connection cannot interrupt it.
	opWifiPkgStart = packageOperation("wifi_package_swap", "Start the Wi-Fi package swap",
		"( setsid sh "+wifiPkgDir+"/"+wifiPkgScriptName+" </dev/null >/dev/null 2>&1 & )", healthCheckTimeout)
	// The status file still says "ok" from the swap; it is removed first so the poll
	// that follows cannot mistake that for the rollback's result.
	opWifiPkgRollback = packageOperation("wifi_package_rollback", "Start the Wi-Fi package rollback",
		"rm -f "+wifiPkgDir+"/status && ( setsid sh "+wifiPkgDir+"/"+wifiPkgScriptName+" rollback </dev/null >/dev/null 2>&1 & )", healthCheckTimeout)
)

type wifiStageOps struct {
	Feeds, StageNew, StageOld operation
	// StageOldFeed is the fallback when the exact installed build left the feed: the feed's current
	// build of the same package (with any dependency the device lacks at the feed's version).
	StageOldFeed operation
}

// wifiOpkgListsHashCheck fails unless every staged .ipk in the current directory has
// its SHA-256 listed in a package list that opkg update fetched (and checked against
// the feed signature). opkg download itself checks no hash. Lists may be gzipped.
const wifiOpkgListsHashCheck = `for f in *.ipk; do [ -f "$f" ] || exit 1; h=$(sha256sum "$f" | cut -d' ' -f1); ok=0; ` +
	`for l in /var/opkg-lists/*; do case "$l" in *.sig) continue;; esac; ` +
	`if { gunzip -c "$l" 2>/dev/null || cat "$l"; } | grep -qx "SHA256sum: $h"; then ok=1; break; fi; done; ` +
	`[ "$ok" = 1 ] || exit 1; done`

// wifiStageOperations builds the fixed download commands. The old and new names must be
// an allowlist pair, and the old version is the validated version the device reports.
//
// opkg-lede writes --download-only and download results to the current directory (not
// --tmp-dir), so each command changes into its staging directory first. The old build
// is fetched with "opkg download": "install --force-reinstall" would remove the
// installed package before downloading, even with --download-only.
func wifiStageOperations(manager, oldPkg, oldVersion, newPkg string) (wifiStageOps, bool) {
	if !wifiSwapAllowed(oldPkg, newPkg) || !packageVersionPattern.MatchString(oldVersion) || (manager != "opkg" && manager != "apk") {
		return wifiStageOps{}, false
	}
	newDir, oldDir := wifiPkgDir+"/new", wifiPkgDir+"/old"
	if manager == "apk" {
		// apk fetch checks each package against the signed index it came from. --recursive
		// returns the whole closure, so files for packages the device already has at that
		// version are deleted: installing those would only pin them in /etc/apk/world. The
		// old build is fetched at its installed version (apk 3.0.5 refuses a versioned name without --recursive), then every other file is deleted. Files are named
		// <name>_<version>.apk so they can be matched to the inventory.
		const spec = " --pkgname-spec '${name}_${version}.apk' "
		prune := ` && awk '/^P:/{p=substr($0,3)} /^V:/{v=substr($0,3)} /^$/{if(p!="")print p"_"v".apk";p=v=""} END{if(p!="")print p"_"v".apk"}' /lib/apk/db/installed | while read -r f; do rm -f "$f"; done`
		return wifiStageOps{
			StageOldFeed: packageOperation("wifi_package_stage_old_feed_apk", "Download the feed's build of the installed Wi-Fi package", "cd "+oldDir+" && apk fetch --recursive"+spec+oldPkg+" </dev/null >/dev/null 2>&1"+prune, wifiPkgStageTimout),
			Feeds:        packageOperation("wifi_package_feeds_apk", "Refresh package lists", "apk update </dev/null >/dev/null 2>&1", wifiPkgStageTimout),
			StageNew:     packageOperation("wifi_package_stage_new_apk", "Download the full Wi-Fi package", "cd "+newDir+" && apk fetch --recursive"+spec+newPkg+" </dev/null >/dev/null 2>&1"+prune, wifiPkgStageTimout),
			StageOld:     packageOperation("wifi_package_stage_old_apk", "Download the installed Wi-Fi package", "cd "+oldDir+" && apk fetch --recursive"+spec+oldPkg+"="+oldVersion+" </dev/null >/dev/null 2>&1 && for f in *.apk; do [ \"$f\" = '"+oldPkg+"_"+oldVersion+".apk' ] || rm -f \"$f\"; done && [ -f '"+oldPkg+"_"+oldVersion+".apk' ]", wifiPkgStageTimout),
		}, true
	}
	return wifiStageOps{
		Feeds:    packageOperation("wifi_package_feeds_opkg", "Refresh package lists", "opkg update </dev/null >/dev/null 2>&1", wifiPkgStageTimout),
		StageNew: packageOperation("wifi_package_stage_new_opkg", "Download the full Wi-Fi package", "cd "+newDir+" && opkg --download-only install "+newPkg+" </dev/null >/dev/null 2>&1", wifiPkgStageTimout),
		StageOld: packageOperation("wifi_package_stage_old_opkg", "Download the installed Wi-Fi package", "cd "+oldDir+" && opkg download "+oldPkg+" </dev/null >/dev/null 2>&1 && "+wifiOpkgListsHashCheck, wifiPkgStageTimout),
	}, true
}

var stagedFilePattern = regexp.MustCompile(`^[A-Za-z0-9+._~:-]{1,200}\.(ipk|apk)$`)

// parseStagedList reads the "@@new/@@old/@@size/@@tmp" listing.
type stagedListing struct {
	New, Old       []string
	NewKB, OldKB   int64
	NewInstKB      int64 // installed size the staged packages declare; 0 when unreadable
	OldInstKB      int64
	TmpFreeKB      int64
	SizesRead, Bad bool
}

func parseStagedListing(output string) stagedListing {
	sec := splitInventorySections(output)
	l := stagedListing{}
	clean := func(lines []string) []string {
		out := []string{}
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if !stagedFilePattern.MatchString(line) || len(out) >= 64 {
				l.Bad = true
				continue
			}
			out = append(out, line)
		}
		return out
	}
	l.New, l.Old = clean(sec["new"]), clean(sec["old"])
	for _, line := range sec["size"] {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		kb, err := strconv.ParseInt(f[0], 10, 64)
		if err != nil || kb < 0 {
			continue
		}
		switch f[1] {
		case wifiPkgDir + "/new":
			l.NewKB, l.SizesRead = kb, true
		case wifiPkgDir + "/old":
			l.OldKB = kb
		}
	}
	for _, line := range sec["isize"] {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		b, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil || b <= 0 || b > 1<<40 {
			continue
		}
		switch f[0] {
		case "new":
			l.NewInstKB = (b + 1023) / 1024
		case "old":
			l.OldInstKB = (b + 1023) / 1024
		}
	}
	_, l.TmpFreeKB = parseDF(sec["tmp"])
	return l
}

// stagedFileMatches reports whether a downloaded file is package name at version:
// opkg names it <name>_<version>_<arch>.ipk, the apk staging commands <name>_<version>.apk.
func stagedFileMatches(file, name, version string) bool {
	return (strings.HasPrefix(file, name+"_"+version+"_") && strings.HasSuffix(file, ".ipk")) || file == name+"_"+version+".apk"
}

// verifyStaged checks that the old set is exactly the installed versions needed to go
// back (every file is an installed package at its installed version and the wpad build
// is among them), and that the new set contains the full package.
func verifyStaged(l stagedListing, v wifiVariant, installed []firmwarePackage) []upgradeCheck {
	checks := []upgradeCheck{}
	if l.Bad {
		return append(checks, upgradeCheck{Name: "staged files", Status: "failed", Detail: "the staging directory holds files with unexpected names"})
	}
	hasNew := false
	for _, f := range l.New {
		if strings.HasPrefix(f, v.Target+"_") {
			hasNew = true
		}
	}
	if !hasNew {
		checks = append(checks, upgradeCheck{Name: "full package download", Status: "failed", Detail: v.Target + " could not be downloaded from the package feeds"})
	} else {
		checks = append(checks, upgradeCheck{Name: "full package download", Status: "ok", Detail: fmt.Sprintf("%s and its dependencies staged (%d files)", v.Target, len(l.New))})
	}
	// The exact installed build is preferred. When it left the feed (the feed carries a newer
	// build of the same package for this release), the feed's build of the same package is the
	// rollback: same release, dependencies resolved together by the package manager, no lone
	// package upgrade of anything else.
	exactOld, feedOld := false, false
	for _, f := range l.Old {
		match := false
		for _, p := range installed {
			if p.Version != "" && stagedFileMatches(f, p.Name, p.Version) {
				match = true
				if p.Name == v.Current {
					exactOld = true
				}
				break
			}
		}
		if !match && strings.HasPrefix(f, v.Current+"_") {
			feedOld = true
		}
	}
	switch {
	case exactOld:
		checks = append(checks, upgradeCheck{Name: "old package download", Status: "ok", Detail: fmt.Sprintf("%s %s staged for rollback (%d files)", v.Current, v.CurrentVersion, len(l.Old))})
	case feedOld:
		checks = append(checks, upgradeCheck{Name: "old package download", Status: "warning", Detail: "the installed " + v.Current + " " + v.CurrentVersion + " left the package feed, so a rollback would use the feed's current build of the same package (same release). Wi-Fi comes back the same way"})
	default:
		checks = append(checks, upgradeCheck{Name: "old package download", Status: "failed", Detail: "the package feed offers no " + v.Current + " to go back to, so the swap could not be undone if needed"})
	}
	if !l.SizesRead {
		checks = append(checks, upgradeCheck{Name: "staged size", Status: "failed", Detail: "the size of the staged files could not be read"})
	}
	return checks
}

// ---- swap script ----

// wifiSwapScript renders the detached swap script from a fixed template. Its only
// inputs are the directory, the manager and an allowlist package pair; it uses staged
// files only, and checks them against the recorded hashes first.
//
// Statuses written to <dir>/status: verifying, swapping, ok, rolling-back, rolled-back,
// rollback-failed, stage-corrupt. Run with "rollback" it only restores the old set.
func wifiSwapScript(dir, manager, oldPkg, newPkg string) (string, bool) {
	if !wifiSwapAllowed(oldPkg, newPkg) || strings.ContainsAny(dir, "' \n\\$`\"") || dir == "" {
		return "", false
	}
	var swap, back string
	switch manager {
	case "opkg":
		// opkg remove drops only the named package (dependencies stay). install gets local
		// paths only; opkg prefers files given by hand, and every dependency that was not
		// already installed is staged next to the package. No --force-reinstall: with it
		// opkg first force-removes every installed package of the same names.
		swap = `opkg remove --force-depends "$OLD" >/dev/null 2>&1 && opkg install "$D"/new/*.ipk >/dev/null 2>&1`
		back = `opkg remove --force-depends "$NEW" >/dev/null 2>&1; opkg install "$D"/old/*.ipk >/dev/null 2>&1`
	case "apk":
		// One transaction adds the staged files and conflicts the other build away, so
		// nothing the new build needs (hostapd-common) is removed on the way. Local files
		// are untrusted to apk (OpenWrt signs the index, not each package), so
		// --allow-untrusted applies; they were checked against hashes recorded at staging.
		// apk pins a file it installs in /etc/apk/world by checksum, which would stop later
		// upgrades: pins for the staged names and the leftover "!name" are removed after.
		swap = `apk add --no-network --allow-untrusted "$D"/new/*.apk "!$OLD" >/dev/null 2>&1 && apk_unpin new "$OLD"`
		back = `apk add --no-network --allow-untrusted "$D"/old/*.apk "!$NEW" >/dev/null 2>&1 && apk_unpin old "$NEW"`
	default:
		return "", false
	}
	r := strings.NewReplacer("@DIR@", dir, "@OLD@", oldPkg, "@NEW@", newPkg, "@SWAP@", swap, "@BACK@", back, "@READBACK@", wifiReadbackShell, "@WORLD@", wifiApkWorld)
	return r.Replace(wifiSwapTemplate), true
}

const wifiSwapTemplate = `#!/bin/sh
# Generated by OpenManage from a fixed template. Uses staged files only.
trap '' HUP
D='@DIR@'
OLD='@OLD@'
NEW='@NEW@'
setst() { echo "$1" > "$D/status.tmp" && mv "$D/status.tmp" "$D/status"; }
@READBACK@
apk_unpin() {
for f in "$D/$1"/*.apk; do n=${f##*/}; n=${n%_*}; sed -i "s|^$n><.*|$n|" @WORLD@; done
sed -i "/^!$2\$/d" @WORLD@
}
WIFI_OFF=0 # set to 1 by OpenManage when every radio is off in the config (fresh device)
do_swap() { @SWAP@; }
do_back() { @BACK@; }
wifi_restart() { /etc/init.d/wpad restart >/dev/null 2>&1; sleep 2; wifi reload >/dev/null 2>&1; }
# settle waits up to 152 s for Wi-Fi to come back as it was; $1=1 also needs BSS transition.
# It reads the live state (BASE_* come from this run's own read), never a stored config.
# A 5 GHz radio on a DFS channel listens for at least 60 s (longer on weather-radar
# channels) before it transmits, so 60 s would roll back swaps that worked.
settle() {
# No access point interface existed when the script started (fresh or reset device, radios up or
# not): there is no Wi-Fi to bring back, so only the packages are checked (by OpenManage).
if [ "$BASE_H" -lt 1 ]; then return 0; fi
i=0
while [ "$i" -lt 38 ]; do
rb
if [ "$H" -ge 1 ] && [ "$H" -ge "$BASE_H" ] && [ "$UP" -ge "$BASE_UP" ]; then
if [ "$1" != 1 ] || [ "$B" -ge "$H" ]; then return 0; fi
fi
i=$((i+1)); sleep 4
done
return 1
}
rollback() {
setst rolling-back
if do_back; then
wifi_restart
if settle 0; then setst rolled-back; else setst rollback-failed; fi
else
setst rollback-failed
fi
}
cd "$D" || exit 1
if [ "$1" = rollback ]; then
read BASE_UP BASE_H < "$D/baseline" || { setst rollback-failed; exit 1; }
rollback
exit 0
fi
setst verifying
if ! sha256sum -c "$D/staged.sha256" >/dev/null 2>&1; then setst stage-corrupt; exit 1; fi
rb; BASE_UP=$UP; BASE_H=$H
echo "$BASE_UP $BASE_H" > "$D/baseline"
setst swapping
if do_swap; then
wifi_restart
if settle 1; then setst ok; exit 0; fi
fi
rollback
exit 0
`

// ---- decision ----

type wifiVerification struct {
	Checked      bool // the independent check could be made
	NewInstalled bool
	OldRemoved   bool
	Wifi         wifiReadback
	Baseline     wifiReadback
}

const (
	wifiDecisionAccept         = "accept"
	wifiDecisionRollback       = "rollback"
	wifiDecisionRolledBack     = "rolled_back"
	wifiDecisionRollbackFailed = "rollback_failed"
	wifiDecisionNoChange       = "no_change"
	wifiDecisionUnknown        = "unknown"
)

// wifiUpgradeDecision turns the script's final status and OpenManage's independent
// read-back into one action. The script's own "ok" is never trusted alone, and an
// unreachable or unreadable device is reported as unknown rather than guessed at.
func wifiUpgradeDecision(scriptStatus string, v wifiVerification) string {
	switch scriptStatus {
	case "ok":
		if !v.Checked {
			return wifiDecisionUnknown
		}
		if !v.NewInstalled || !v.OldRemoved || !wifiReadbackGood(v.Wifi, v.Baseline, true) {
			return wifiDecisionRollback
		}
		return wifiDecisionAccept
	case "rolled-back":
		return wifiDecisionRolledBack
	case "rollback-failed":
		return wifiDecisionRollbackFailed
	case "stage-corrupt":
		return wifiDecisionNoChange
	}
	return wifiDecisionUnknown
}

func wifiStatusTerminal(s string) bool {
	switch s {
	case "ok", "rolled-back", "rollback-failed", "stage-corrupt":
		return true
	}
	return false
}

func wifiStatusKnown(s string) bool {
	return wifiStatusTerminal(s) || s == "verifying" || s == "swapping" || s == "rolling-back"
}

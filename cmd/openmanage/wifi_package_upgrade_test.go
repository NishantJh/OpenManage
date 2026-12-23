package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWifiApkDrift(t *testing.T) {
	t.Parallel()
	installed := []firmwarePackage{
		{Name: "wpad-basic-mbedtls", Version: "2025.01.1"},
		{Name: "ucode", Version: "2025.01.1"},
		{Name: "libubox20250101", Version: "2025.01.1"},
	}
	withDrift := `Installing wpad-mbedtls (2025.02.1)
Upgrading ucode (2025.01.1 -> 2025.02.1)
Installing ucode-mod-ubus (2025.02.1)
`
	got := wifiApkDrift(withDrift, installed, "wpad-mbedtls")
	if len(got) != 2 || got[0].Name != "ucode" || got[0].From != "2025.01.1" || got[0].To != "2025.02.1" ||
		got[1].Name != "ucode-mod-ubus" || got[1].From != "" || got[1].To != "2025.02.1" {
		t.Fatalf("drift = %+v", got)
	}
	noDrift := "Installing wpad-mbedtls (2025.01.1)\nUpgrading ucode (2025.01.1 -> 2025.01.1)\n"
	if got := wifiApkDrift(noDrift, installed, "wpad-mbedtls"); len(got) != 0 {
		t.Fatalf("no drift = %+v", got)
	}
	if got := wifiApkDrift("something else\n", installed, "wpad-mbedtls"); len(got) != 0 {
		t.Fatalf("unreadable output = %+v", got)
	}
}

func TestWifiApkDriftCheckFailsClosed(t *testing.T) {
	t.Parallel()
	installed := []firmwarePackage{{Name: "ucode", Version: "1.0"}}
	if drift, check := wifiApkDriftCheck("error", "", installed, "wpad-mbedtls"); check.Status != "failed" || len(drift) != 0 {
		t.Fatalf("failed simulation must block with no inferred drift: drift=%+v check=%+v", drift, check)
	}
	if drift, check := wifiApkDriftCheck("ok", "Installing ucode-mod-ubus (1.1)\\n", installed, "wpad-mbedtls"); check.Status != "ok" || len(drift) != 1 || drift[0].Name != "ucode-mod-ubus" {
		t.Fatalf("successful simulation must expose additional packages: drift=%+v check=%+v", drift, check)
	}
}

func TestWifiPackageAllowlist(t *testing.T) {
	t.Parallel()
	for old, full := range wifiPackageVariants {
		if !validPackageName(old) || !validPackageName(full) {
			t.Errorf("invalid name in allowlist: %q -> %q", old, full)
		}
		if _, isKey := wifiPackageVariants[full]; isKey {
			t.Errorf("target %q must not itself be an upgradeable variant", full)
		}
		if !wifiPackageFull[full] {
			t.Errorf("target %q must be listed as a full build", full)
		}
	}
	// The TLS flavour is kept.
	for old, full := range map[string]string{
		"wpad-basic-mbedtls": "wpad-mbedtls", "wpad-basic-wolfssl": "wpad-wolfssl", "wpad-basic-openssl": "wpad-openssl",
	} {
		if wifiPackageVariants[old] != full {
			t.Errorf("%s -> %s, want %s", old, wifiPackageVariants[old], full)
		}
	}

	m := func(manager string, pkgs ...firmwarePackage) firmwareManifest {
		return firmwareManifest{PackageManager: manager, Packages: pkgs}
	}
	if v, checks := wifiVariantFor(m("apk", firmwarePackage{Name: "wpad-basic-mbedtls", Version: "2025.08.26~ca266cc2-r7"}), ""); checksFailed(checks) || v.Target != "wpad-mbedtls" {
		t.Errorf("apk basic build should be upgradable: %+v %+v", v, checks)
	}
	if v, checks := wifiVariantFor(m("apk", firmwarePackage{Name: "wpad-openssl", Version: "2025.08.26~ca266cc2-r7"}), ""); checksFailed(checks) || !v.Full {
		t.Errorf("apk full build should be reported as already full: %+v %+v", v, checks)
	}
	v, checks := wifiVariantFor(m("opkg", firmwarePackage{Name: "wpad-basic-mbedtls", Version: "2024.03.12-r1"}), "")
	if checksFailed(checks) || v.Target != "wpad-mbedtls" || v.Full {
		t.Fatalf("basic mbedtls: %+v %+v", v, checks)
	}
	if v, checks = wifiVariantFor(m("opkg", firmwarePackage{Name: "wpad-mbedtls", Version: "1"}), ""); checksFailed(checks) || !v.Full {
		t.Fatalf("full build should be reported as already full: %+v %+v", v, checks)
	}
	if v, checks := wifiVariantFor(m("apk", firmwarePackage{Name: "wpad-openssl", Version: "2025.08.26~ca266cc2-r7"}), ""); checksFailed(checks) || !v.Full {
		t.Fatalf("apk device with a full build has nothing to upgrade and must not be refused: %+v %+v", v, checks)
	}
	for name, mf := range map[string]firmwareManifest{
		"no wpad":        m("opkg", firmwarePackage{Name: "dropbear", Version: "1"}),
		"two wpad":       m("opkg", firmwarePackage{Name: "wpad-basic-mbedtls", Version: "1"}, firmwarePackage{Name: "wpad-mini", Version: "1"}),
		"unknown wpad":   m("opkg", firmwarePackage{Name: "wpad-custom", Version: "1"}),
		"no version":     m("opkg", firmwarePackage{Name: "wpad-basic-mbedtls"}),
		"bad manager":    m("rpm", firmwarePackage{Name: "wpad-basic-mbedtls", Version: "1"}),
		"hostile string": m("opkg", firmwarePackage{Name: "wpad-basic-mbedtls", Version: "1; reboot"}),
	} {
		if _, checks := wifiVariantFor(mf, ""); !checksFailed(checks) {
			t.Errorf("%s should be refused: %+v", name, checks)
		}
	}
}

func TestWifiStageOperationsCommands(t *testing.T) {
	t.Parallel()
	ops, ok := wifiStageOperations("opkg", "wpad-basic-mbedtls", "2024.03.12-r1", "wpad-mbedtls")
	if !ok {
		t.Fatal("opkg pair refused")
	}
	for name, want := range map[string]string{
		ops.Feeds.command: "opkg update </dev/null >/dev/null 2>&1",
		// opkg-lede saves --download-only and download results in the current directory.
		ops.StageNew.command: "cd " + wifiPkgDir + "/new && opkg --download-only install wpad-mbedtls </dev/null >/dev/null 2>&1",
		ops.StageOld.command: "cd " + wifiPkgDir + "/old && opkg download wpad-basic-mbedtls </dev/null >/dev/null 2>&1 && " + wifiOpkgListsHashCheck,
	} {
		if name != want {
			t.Errorf("opkg command = %q, want %q", name, want)
		}
	}
	// Regression: "install --force-reinstall" removes the installed package even with
	// --download-only, so it must never be part of staging.
	for _, op := range []operation{ops.Feeds, ops.StageNew, ops.StageOld} {
		if strings.Contains(op.command, "force-reinstall") || strings.Contains(op.command, "remove") || strings.Contains(op.command, "--tmp-dir") {
			t.Errorf("staging command can change the device or misplace files: %q", op.command)
		}
	}
	aops, ok := wifiStageOperations("apk", "wpad-basic-mbedtls", "2025.08.26~ca266cc2-r7", "wpad-mbedtls")
	if !ok {
		t.Fatal("apk pair refused")
	}
	if !strings.Contains(aops.StageNew.command, "apk fetch --recursive --pkgname-spec '${name}_${version}.apk' wpad-mbedtls") || !strings.Contains(aops.StageNew.command, "/lib/apk/db/installed") {
		t.Errorf("apk new staging: %q", aops.StageNew.command)
	}
	if want := "cd " + wifiPkgDir + "/old && apk fetch --recursive --pkgname-spec '${name}_${version}.apk' wpad-basic-mbedtls=2025.08.26~ca266cc2-r7 </dev/null >/dev/null 2>&1 && for f in *.apk; do [ \"$f\" = 'wpad-basic-mbedtls_2025.08.26~ca266cc2-r7.apk' ] || rm -f \"$f\"; done && [ -f 'wpad-basic-mbedtls_2025.08.26~ca266cc2-r7.apk' ]"; aops.StageOld.command != want {
		t.Errorf("apk old staging = %q", aops.StageOld.command)
	}
	for _, op := range []operation{aops.Feeds, aops.StageNew, aops.StageOld} {
		if strings.Contains(op.command, "--allow-untrusted") || strings.Contains(op.command, " add ") || strings.Contains(op.command, " del ") {
			t.Errorf("apk staging must not change packages: %q", op.command)
		}
	}
	for _, op := range []operation{ops.Feeds, ops.StageNew, ops.StageOld, opWifiPkgCleanup, opWifiPkgMkdir, opWifiPkgHash, opWifiPkgWriteScript, opWifiPkgStart, opWifiPkgRollback} {
		if op.Class != operationWrite || len(op.Roles) != 1 || op.Roles[0] != "admin" {
			t.Errorf("%s must be an admin-only write operation: %+v", op.Name, op)
		}
	}
	// Names outside the allowlist, mismatched pairs, hostile versions and unknown
	// managers never produce a command.
	for _, c := range []struct{ mgr, old, ver, nw string }{
		{"opkg", "wpad-basic-mbedtls", "1", "wpad-wolfssl"},
		{"opkg", "luci-base", "1", "wpad-mbedtls"},
		{"opkg", "wpad-basic-mbedtls", "1'; reboot; '", "wpad-mbedtls"},
		{"opkg", "wpad-basic-mbedtls", "1 2", "wpad-mbedtls"},
		{"opkg", "wpad-mbedtls", "1", "wpad-mbedtls"},
		{"rpm", "wpad-basic-mbedtls", "1", "wpad-mbedtls"},
		{"opkg", "", "1", ""},
	} {
		if _, ok := wifiStageOperations(c.mgr, c.old, c.ver, c.nw); ok {
			t.Errorf("must refuse %+v", c)
		}
	}
	if _, ok := wifiSwapScript(wifiPkgDir, "opkg", "wpad-basic-mbedtls", "wpad-wolfssl"); ok {
		t.Error("script for a mismatched pair must be refused")
	}
	if _, ok := wifiSwapScript("/tmp/a b", "opkg", "wpad-basic-mbedtls", "wpad-mbedtls"); ok {
		t.Error("script for an unsafe directory must be refused")
	}
	if _, ok := wifiSwapScript(wifiPkgDir, "rpm", "wpad-basic-mbedtls", "wpad-mbedtls"); ok {
		t.Error("script for an unknown manager must be refused")
	}
}

func TestWifiPackageSpaceMaths(t *testing.T) {
	t.Parallel()
	// Flash need = 3 x the larger of new and old + 1024 KiB margin.
	if got := wifiPackageFlashNeedKB(500, 300); got != 3*500+1024 {
		t.Fatalf("flash need = %d", got)
	}
	need := wifiPackageFlashNeedKB(500, 300)
	if c := wifiPackageStagedSpace(500, 300, 0, 0, need, wifiPkgTmpMarginKB); checksFailed(c) {
		t.Errorf("exact fit should pass: %+v", c)
	}
	c := wifiPackageStagedSpace(500, 300, 0, 0, need-1, wifiPkgTmpMarginKB)
	if !checksFailed(c) || c[0].Name != "flash space for the swap" || c[0].Status != "failed" || !strings.Contains(c[0].Detail, "needed") {
		t.Errorf("one KiB short in flash must fail with a reason: %+v", c)
	}
	c = wifiPackageStagedSpace(500, 300, 0, 0, need, wifiPkgTmpMarginKB-1)
	if !checksFailed(c) || c[1].Status != "failed" {
		t.Errorf("short /tmp must fail: %+v", c)
	}
	if got := ceilKB(1); got != 1 {
		t.Errorf("ceilKB(1) = %d", got)
	}
	if c := wifiPackagePreSpace(wifiPkgMinFlashKB, wifiPkgMinTmpKB); checksFailed(c) {
		t.Errorf("floors should pass: %+v", c)
	}
	if c := wifiPackagePreSpace(wifiPkgMinFlashKB-1, wifiPkgMinTmpKB); !checksFailed(c) {
		t.Errorf("low flash must fail: %+v", c)
	}
	if c := wifiPackagePreSpace(wifiPkgMinFlashKB, 0); !checksFailed(c) {
		t.Errorf("unreadable /tmp must fail: %+v", c)
	}
}

func lines(s string) []string { return strings.Split(strings.TrimSpace(s), "\n") }

func TestWifiUplinkRefusal(t *testing.T) {
	t.Parallel()
	wired := lines("default br-lan bridge\nmember lan1 wired\nmember phy0-ap0 wireless")
	apOnly := lines("config wifi-iface\nwireless.default_radio0=wifi-iface\nwireless.default_radio0.mode='ap'\nwireless.default_radio1=wifi-iface\nwireless.default_radio1.mode='ap'")
	for name, c := range map[string]struct {
		uplink, wireless []string
		wantOK           bool
	}{
		"wired bridge":          {wired, apOnly, true},
		"wired port":            {lines("default eth0 wired"), apOnly, true},
		"no default route":      {nil, apOnly, false},
		"default via wifi":      {lines("default phy0-sta0 wireless"), apOnly, false},
		"bridge without wired":  {lines("default br-lan bridge\nmember phy0-ap0 wireless"), apOnly, false},
		"sta interface":         {wired, lines("wireless.cfg1=wifi-iface\nwireless.cfg1.mode='sta'"), false},
		"mesh interface":        {wired, lines("wireless.mesh0=wifi-iface\nwireless.mesh0.mode='mesh'"), false},
		"anonymous sta":         {wired, lines("wireless.@wifi-iface[1]=wifi-iface\nwireless.@wifi-iface[1].mode='sta'"), false},
		"disabled sta":          {wired, lines("wireless.cfg1=wifi-iface\nwireless.cfg1.mode='sta'\nwireless.cfg1.disabled='1'"), true},
		"wds ap":                {wired, lines("wireless.cfg1=wifi-iface\nwireless.cfg1.mode='ap'\nwireless.cfg1.wds='1'"), false},
		"garbage lines ignored": {append(lines("default br-lan; reboot bridge"), "default ../x wired"), apOnly, false},
	} {
		got := wifiUplinkCheck(parseWifiUplink(c.uplink, c.wireless))
		if (got.Status == "ok") != c.wantOK {
			t.Errorf("%s: %+v, wantOK=%v", name, got, c.wantOK)
		}
		if !c.wantOK && got.Detail == "" {
			t.Errorf("%s: refusal needs a reason", name)
		}
	}
}

func TestVerifyStagedPaths(t *testing.T) {
	t.Parallel()
	v := wifiVariant{Current: "wpad-basic-mbedtls", CurrentVersion: "2024.03.12-r1", Target: "wpad-mbedtls"}
	installed := []firmwarePackage{
		{Name: "wpad-basic-mbedtls", Version: "2024.03.12-r1"}, {Name: "libc", Version: "1.2.5-r4"},
	}
	good := stagedListing{
		New: []string{"wpad-mbedtls_2024.03.12-r1_aarch64.ipk", "libmbedtls_3_aarch64.ipk"},
		Old: []string{"wpad-basic-mbedtls_2024.03.12-r1_aarch64.ipk"}, NewKB: 800, OldKB: 300, SizesRead: true,
	}
	if c := verifyStaged(good, v, installed); checksFailed(c) {
		t.Fatalf("good opkg set refused: %+v", c)
	}
	// The feed only offered a different version than the one installed.
	wrongVersion := good
	wrongVersion.Old = []string{"wpad-basic-mbedtls_2025.01.01-r1_aarch64.ipk"}
	if c := verifyStaged(wrongVersion, v, installed); checksFailed(c) {
		t.Errorf("the feed's build of the same package is an allowed rollback: %+v", c)
	}
	otherPkg := good
	otherPkg.Old = []string{"libc_9_aarch64.ipk"}
	if c := verifyStaged(otherPkg, v, installed); !checksFailed(c) {
		t.Errorf("an old set without the Wi-Fi package must be refused: %+v", c)
	}
	noOld := good
	noOld.Old = nil
	if c := verifyStaged(noOld, v, installed); !checksFailed(c) {
		t.Errorf("a missing old set must be refused: %+v", c)
	}
	noNew := good
	noNew.New = []string{"libmbedtls_3_aarch64.ipk"}
	if c := verifyStaged(noNew, v, installed); !checksFailed(c) {
		t.Errorf("a missing new package must be refused: %+v", c)
	}
	bad := parseStagedListing("@@new\nwpad-mbedtls_1_x.ipk\n$(reboot).ipk\n@@old\n@@size\n10\t" + wifiPkgDir + "/new\n")
	if !bad.Bad || len(bad.New) != 1 {
		t.Errorf("unexpected names must be flagged: %+v", bad)
	}
	l := parseStagedListing("@@new\na_1_x.ipk\n@@old\nb_1_x.ipk\n@@size\n120\t" + wifiPkgDir + "/new\n30\t" + wifiPkgDir + "/old\n@@tmp\nFilesystem 1K-blocks Used Available Use% Mounted on\ntmpfs 60000 150 59850 1% /tmp\n")
	if l.NewKB != 120 || l.OldKB != 30 || l.TmpFreeKB != 59850 || !l.SizesRead {
		t.Errorf("listing = %+v", l)
	}
}

func TestWifiUpgradeDecision(t *testing.T) {
	t.Parallel()
	base := wifiReadback{Up: 2, Hostapd: 2, BSSTrans: 0, OK: true}
	good := wifiVerification{Checked: true, NewInstalled: true, OldRemoved: true, Baseline: base,
		Wifi: wifiReadback{Up: 2, Hostapd: 2, BSSTrans: 2, OK: true}}
	with := func(f func(*wifiVerification)) wifiVerification { v := good; f(&v); return v }
	for name, c := range map[string]struct {
		status string
		v      wifiVerification
		want   string
	}{
		"clean success":          {"ok", good, wifiDecisionAccept},
		"new package missing":    {"ok", with(func(v *wifiVerification) { v.NewInstalled = false }), wifiDecisionRollback},
		"old package still here": {"ok", with(func(v *wifiVerification) { v.OldRemoved = false }), wifiDecisionRollback},
		"wifi radio down":        {"ok", with(func(v *wifiVerification) { v.Wifi.Up = 1 }), wifiDecisionRollback},
		"hostapd object lost":    {"ok", with(func(v *wifiVerification) { v.Wifi.Hostapd = 1; v.Wifi.BSSTrans = 1 }), wifiDecisionRollback},
		"no bss transition":      {"ok", with(func(v *wifiVerification) { v.Wifi.BSSTrans = 1 }), wifiDecisionRollback},
		"unreadable readback":    {"ok", with(func(v *wifiVerification) { v.Wifi = wifiReadback{} }), wifiDecisionRollback},
		"cannot check":           {"ok", wifiVerification{}, wifiDecisionUnknown},
		"script rolled back":     {"rolled-back", wifiVerification{}, wifiDecisionRolledBack},
		"rollback failed":        {"rollback-failed", wifiVerification{}, wifiDecisionRollbackFailed},
		"staged files corrupt":   {"stage-corrupt", wifiVerification{}, wifiDecisionNoChange},
		"still running":          {"swapping", wifiVerification{}, wifiDecisionUnknown},
		"no status":              {"", wifiVerification{}, wifiDecisionUnknown},
		"junk status":            {"ok; reboot", good, wifiDecisionUnknown},
	} {
		if got := wifiUpgradeDecision(c.status, c.v); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	if !wifiReadbackGood(wifiReadback{Up: 3, Hostapd: 2, BSSTrans: 2, OK: true}, base, true) {
		t.Error("more radios up than before is fine")
	}
	if r := parseWifiReadback("up=2 hostapd=2 bss=2\n"); !r.OK || r.BSSTrans != 2 {
		t.Errorf("parse: %+v", r)
	}
	for _, bad := range []string{"", "up=x hostapd=1 bss=1", "up=1 hostapd=1 bss=1; reboot", "up=1000 hostapd=1 bss=1"} {
		if parseWifiReadback(bad).OK {
			t.Errorf("must reject %q", bad)
		}
	}
}

// ---- the real script, run with stub package managers ----

const wifiStubManager = `#!/bin/sh
# Stub for opkg and apk: records calls and flips the "installed variant" file.
S="$STATE"
echo "$(basename "$0") $*" >> "$S/log"
verb=""
for a in "$@"; do case "$a" in -*) ;; *) verb="$a"; break;; esac; done
case "$verb" in
remove|del)
  for last; do :; done
  [ -e "$S/fail_remove" ] && exit 1
  echo none > "$S/variant"; exit 0;;
install|add)
  for a in "$@"; do
  case "$a" in
  */new/*) [ -e "$S/fail_install_new" ] && exit 1; echo new > "$S/variant"; touch "$S/seen_new"; exit 0;;
  */old/*) [ -e "$S/fail_install_old" ] && exit 1; echo old > "$S/variant"; exit 0;;
  esac
  done
  exit 0;;
esac
exit 0
`

const wifiStubUbus = `#!/bin/sh
S="$STATE"
v=$(cat "$S/variant")
if [ "$1" = call ]; then
  if [ -e "$S/wifi_down_$v" ]; then exit 0; fi
  if [ -e "$S/wifi_down_late" ] && [ -e "$S/seen_new" ]; then exit 0; fi
  echo '{ "radio0": { "up": true } }'; exit 0
fi
if [ "$1" = list ]; then
  if [ -e "$S/wifi_down_$v" ]; then exit 0; fi
  if [ -e "$S/wifi_down_late" ] && [ -e "$S/seen_new" ]; then exit 0; fi
  echo hostapd.wlan0; exit 0
fi
if [ "$1" = -v ]; then
  echo "'hostapd.wlan0' @abc"
  if [ "$v" = new ] && [ ! -e "$S/nobss" ]; then echo '"bss_transition_request":{"addr":"String"}'; fi
  exit 0
fi
exit 0
`

type wifiScriptRun struct {
	dir, state, bin, world string
}

func newWifiScriptRun(t *testing.T, manager string) wifiScriptRun {
	t.Helper()
	root := t.TempDir()
	r := wifiScriptRun{dir: filepath.Join(root, "d"), state: filepath.Join(root, "state"), bin: filepath.Join(root, "bin")}
	ext := map[string]string{"opkg": "ipk", "apk": "apk"}[manager]
	for _, d := range []string{filepath.Join(r.dir, "new"), filepath.Join(r.dir, "old"), r.state, r.bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, content string, mode os.FileMode) {
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(r.dir, "new", "wpad-mbedtls_1."+ext), "new package", 0o644)
	write(filepath.Join(r.dir, "old", "wpad-basic-mbedtls_1."+ext), "old package", 0o644)
	r.world = filepath.Join(root, "world")
	write(r.world, "base-files\nhostapd-common\n", 0o644)
	old := wifiApkWorld
	wifiApkWorld = r.world
	t.Cleanup(func() { wifiApkWorld = old })
	write(filepath.Join(r.bin, manager), wifiStubManager, 0o755)
	write(filepath.Join(r.bin, "ubus"), wifiStubUbus, 0o755)
	write(filepath.Join(r.bin, "wifi"), "#!/bin/sh\nexit 0\n", 0o755)
	write(filepath.Join(r.bin, "sleep"), "#!/bin/sh\nexit 0\n", 0o755)
	write(filepath.Join(r.state, "variant"), "old\n", 0o644)
	cmd := exec.Command("sh", "-c", "cd "+r.dir+" && sha256sum new/* old/* > staged.sha256")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("hash: %v %s", err, out)
	}
	script, ok := wifiSwapScript(r.dir, manager, "wpad-basic-mbedtls", "wpad-mbedtls")
	if !ok {
		t.Fatal("script refused")
	}
	write(filepath.Join(r.dir, wifiPkgScriptName), script, 0o700)
	return r
}

func (r wifiScriptRun) run(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{filepath.Join(r.dir, wifiPkgScriptName)}, args...)...)
	cmd.Env = []string{"PATH=" + r.bin + ":/usr/bin:/bin", "STATE=" + r.state}
	if out, err := cmd.CombinedOutput(); err != nil && !strings.Contains(err.Error(), "exit status 1") {
		t.Fatalf("script: %v %s", err, out)
	}
}

func (r wifiScriptRun) read(t *testing.T, name string) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(r.state, name))
	if name == "status" {
		b, _ = os.ReadFile(filepath.Join(r.dir, "status"))
	}
	return strings.TrimSpace(string(b))
}

func (r wifiScriptRun) flag(t *testing.T, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.state, name), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWifiSwapScript(t *testing.T) {
	// Serial: the test swaps a package-level variable.
	for _, manager := range []string{"opkg", "apk"} {
		manager := manager
		t.Run(manager, func(t *testing.T) {
			if _, err := exec.LookPath("sh"); err != nil {
				t.Skip("no sh")
			}
			cases := []struct {
				name    string
				setup   func(r wifiScriptRun)
				status  string
				variant string
				mustLog []string
			}{
				{"success", func(r wifiScriptRun) {}, "ok", "new", []string{"wpad-basic-mbedtls", "/new/"}},
				{"install of the new package fails", func(r wifiScriptRun) { r.flag(t, "fail_install_new") }, "rolled-back", "old", nil},
				{"removal fails", func(r wifiScriptRun) { r.flag(t, "fail_remove") }, map[string]string{"opkg": "rolled-back", "apk": "ok"}[manager], map[string]string{"opkg": "old", "apk": "new"}[manager], nil},
				{"no BSS transition after the swap", func(r wifiScriptRun) { r.flag(t, "nobss") }, "rolled-back", "old", nil},
				{"wifi stays down with the new package", func(r wifiScriptRun) { r.flag(t, "wifi_down_new") }, "rolled-back", "old", nil},
				{"new fails and the old cannot be put back", func(r wifiScriptRun) { r.flag(t, "fail_install_new"); r.flag(t, "fail_install_old") }, "rollback-failed", map[string]string{"opkg": "none", "apk": "old"}[manager], nil},
				{"wifi does not come back after rollback", func(r wifiScriptRun) { r.flag(t, "nobss"); r.flag(t, "wifi_down_late") }, "rollback-failed", "old", nil},
				// Radios up but no access point interface at the start (a reset device): nothing to bring back.
				{"no access point interface at the start", func(r wifiScriptRun) { r.flag(t, "wifi_down_old") }, "ok", "new", nil},
			}
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					r := newWifiScriptRun(t, manager)
					c.setup(r)
					r.run(t)
					if got := r.read(t, "status"); got != c.status {
						t.Fatalf("status = %q, want %q (log: %s)", got, c.status, r.read(t, "log"))
					}
					if got := r.read(t, "variant"); got != c.variant {
						t.Errorf("variant = %q, want %q", got, c.variant)
					}
					for _, want := range c.mustLog {
						if !strings.Contains(r.read(t, "log"), want) {
							t.Errorf("log lacks %q: %s", want, r.read(t, "log"))
						}
					}
				})
			}

			t.Run("staged file changed after hashing", func(t *testing.T) {
				r := newWifiScriptRun(t, manager)
				ext := map[string]string{"opkg": "ipk", "apk": "apk"}[manager]
				if err := os.WriteFile(filepath.Join(r.dir, "new", "wpad-mbedtls_1."+ext), []byte("tampered"), 0o644); err != nil {
					t.Fatal(err)
				}
				r.run(t)
				if got := r.read(t, "status"); got != "stage-corrupt" {
					t.Fatalf("status = %q", got)
				}
				if log := r.read(t, "log"); log != "" || r.read(t, "variant") != "old" {
					t.Errorf("nothing may change when the hashes do not match; log=%q", log)
				}
			})

			t.Run("explicit rollback restores the old set", func(t *testing.T) {
				r := newWifiScriptRun(t, manager)
				r.run(t)
				if r.read(t, "status") != "ok" || r.read(t, "variant") != "new" {
					t.Fatal("setup swap failed")
				}
				r.run(t, "rollback")
				if r.read(t, "status") != "rolled-back" || r.read(t, "variant") != "old" {
					t.Errorf("status=%q variant=%q", r.read(t, "status"), r.read(t, "variant"))
				}
			})
		})
	}
}

func TestWifiSwapScriptHasNoNetworkCommandsOrUserText(t *testing.T) {
	t.Parallel()
	for _, manager := range []string{"opkg", "apk"} {
		script, ok := wifiSwapScript(wifiPkgDir, manager, "wpad-basic-wolfssl", "wpad-wolfssl")
		if !ok {
			t.Fatal("script refused")
		}
		for _, banned := range []string{"update", "fetch", "wget", "curl", "uclient", "--download-only", "--force-reinstall", "@DIR@", "@OLD@", "@NEW@", "@SWAP@", "@BACK@", "@WORLD@", "@READBACK@"} {
			if strings.Contains(script, banned) {
				t.Errorf("%s script contains %q", manager, banned)
			}
		}
		if out, err := exec.Command("sh", "-n", "-c", script).CombinedOutput(); err != nil {
			t.Errorf("%s script does not parse: %v %s", manager, err, out)
		}
	}
}

// The old build is fetched with "opkg download", which checks no hash, so the staging
// command accepts it only if its SHA-256 is in a fetched (signature-checked) list.
func TestWifiOpkgListsHashCheck(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("sha256sum"); err != nil {
		t.Skip("no sha256sum")
	}
	root := t.TempDir()
	lists, stage := filepath.Join(root, "lists"), filepath.Join(root, "stage")
	for _, d := range []string{lists, stage} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pkg := filepath.Join(stage, "wpad-basic-mbedtls_1_x.ipk")
	if err := os.WriteFile(pkg, []byte("package"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum, err := exec.Command("sha256sum", pkg).Output()
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.Fields(string(sum))[0]
	check := strings.ReplaceAll(wifiOpkgListsHashCheck, "/var/opkg-lists", lists)
	run := func() error {
		cmd := exec.Command("sh", "-c", check)
		cmd.Dir = stage
		return cmd.Run()
	}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(lists, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("openwrt_base", "Package: other\nSHA256sum: "+strings.Repeat("0", 64)+"\n")
	write("openwrt_base.sig", "SHA256sum: "+hash+"\n")
	if run() == nil {
		t.Error("a file whose hash is in no list (only in a .sig file) must be refused")
	}
	write("openwrt_packages", "Package: wpad-basic-mbedtls\nSHA256sum: "+hash+"\n")
	if err := run(); err != nil {
		t.Errorf("a listed hash must be accepted: %v", err)
	}
	if _, err := exec.LookPath("gzip"); err == nil {
		if err := os.Remove(filepath.Join(lists, "openwrt_packages")); err != nil {
			t.Fatal(err)
		}
		write("openwrt_packages", "Package: wpad-basic-mbedtls\nSHA256sum: "+hash+"\n")
		if out, err := exec.Command("gzip", "-n", filepath.Join(lists, "openwrt_packages")).CombinedOutput(); err != nil {
			t.Fatalf("gzip: %v %s", err, out)
		}
		if err := os.Rename(filepath.Join(lists, "openwrt_packages.gz"), filepath.Join(lists, "openwrt_packages")); err != nil {
			t.Fatal(err)
		}
		if err := run(); err != nil {
			t.Errorf("a hash in a gzipped list must be accepted: %v", err)
		}
	}
	if err := os.Remove(pkg); err != nil {
		t.Fatal(err)
	}
	if run() == nil {
		t.Error("an empty staging directory must be refused")
	}
}

func TestWifiApkDriftOperationRemovesInstalledBuild(t *testing.T) {
	t.Parallel()
	op, ok := wifiApkDriftOperation("wpad-mbedtls", "wpad-basic-mbedtls")
	if !ok || !strings.Contains(op.command, "apk add --simulate wpad-mbedtls '!wpad-basic-mbedtls'") {
		t.Fatalf("op = %+v ok = %v", op, ok)
	}
	if _, ok := wifiApkDriftOperation("wpad-mbedtls", "bad name; rm"); ok {
		t.Fatal("an invalid installed name must be refused")
	}
}

func TestWifiSwapAllowedMesh(t *testing.T) {
	t.Parallel()
	ok := [][2]string{
		{"wpad-basic-mbedtls", "wpad-mesh-openssl"}, {"wpad-mini", "wpad-mesh-openssl"},
		{"wpad-openssl", "wpad-mesh-openssl"}, {"wpad-mbedtls", "wpad-mesh-wolfssl"},
		{"wpad-mesh-mbedtls", "wpad-mesh-openssl"}, {"wpad-basic-mbedtls", "wpad-mbedtls"},
	}
	for _, c := range ok {
		if !wifiSwapAllowed(c[0], c[1]) {
			t.Errorf("%s -> %s should be allowed", c[0], c[1])
		}
	}
	bad := [][2]string{
		{"wpad-mesh-openssl", "wpad-mesh-openssl"}, {"wpad-openssl", "wpad-basic-openssl"},
		{"hostapd", "wpad-mesh-openssl"}, {"wpad-basic-mbedtls", ""}, {"wpad-basic-mbedtls", "wpad-openssl"},
		{"wpad-openssl", "wpad-mbedtls"}, {"wpad-mini", "evil; rm -rf /"},
	}
	for _, c := range bad {
		if wifiSwapAllowed(c[0], c[1]) {
			t.Errorf("%s -> %s must be refused", c[0], c[1])
		}
	}
}

func TestWifiVariantForMeshWant(t *testing.T) {
	t.Parallel()
	mf := func(pkg, ver string) firmwareManifest {
		return firmwareManifest{PackageManager: "apk", Packages: []firmwarePackage{{Name: pkg, Version: ver}}}
	}
	v, checks := wifiVariantFor(mf("wpad-basic-mbedtls", "2025.08.26~ca266cc2-r7"), "wpad-mesh-openssl")
	if checksFailed(checks) || v.Target != "wpad-mesh-openssl" || v.Full {
		t.Fatalf("basic -> mesh: %+v %+v", v, checks)
	}
	if v, checks = wifiVariantFor(mf("wpad-mesh-openssl", "1"), "wpad-mesh-openssl"); checksFailed(checks) || !v.Full {
		t.Fatalf("already mesh must be Full: %+v %+v", v, checks)
	}
	if _, checks = wifiVariantFor(mf("wpad-basic-mbedtls", "2025.08.26~ca266cc2-r7"), "wpad-openssl"); !checksFailed(checks) {
		t.Fatal("non-mesh want must fail")
	}
	if _, checks = wifiVariantFor(mf("wpad-openssl", ""), "wpad-mesh-openssl"); !checksFailed(checks) {
		t.Fatal("unreadable version must fail")
	}
}

func TestWifiStageAndScriptAcceptMeshPair(t *testing.T) {
	t.Parallel()
	if _, ok := wifiStageOperations("apk", "wpad-openssl", "2025.08.26~ca266cc2-r7", "wpad-mesh-openssl"); !ok {
		t.Fatal("stage ops must accept an allowlisted mesh pair")
	}
	if _, ok := wifiSwapScript(wifiPkgDir, "apk", "wpad-openssl", "wpad-mesh-openssl"); !ok {
		t.Fatal("swap script must accept an allowlisted mesh pair")
	}
	if _, ok := wifiSwapScript(wifiPkgDir, "apk", "wpad-openssl", "wpad-basic-openssl"); ok {
		t.Fatal("downgrade pair must be refused")
	}
}

func TestWifiSpaceFailed(t *testing.T) {
	t.Parallel()
	if !wifiSpaceFailed([]upgradeCheck{{Name: "flash space", Status: "failed"}}) {
		t.Fatal("flash space failure must be detected")
	}
	if !wifiSpaceFailed([]upgradeCheck{{Name: "temporary space (/tmp)", Status: "failed"}}) {
		t.Fatal("tmp space failure must be detected")
	}
	if wifiSpaceFailed([]upgradeCheck{{Name: "flash space", Status: "ok"}, {Name: "Wi-Fi is up", Status: "failed"}}) {
		t.Fatal("other failures are not space failures")
	}
}

// Lab proof 2026-12-03: AX23 swap wpad-basic-mbedtls -> wpad-mesh-openssl was refused at
// 3x download (2516 KiB) + 1 MiB = 8572 KiB with 6448 KiB free, but really used ~2.8 MB.
func TestWifiPackageSpaceUsesInstalledSizes(t *testing.T) {
	t.Parallel()
	if c := wifiPackageStagedSpace(2516, 600, 0, 0, 6448, wifiPkgTmpMarginKB); !checksFailed(c) {
		t.Fatal("without installed sizes the conservative estimate still applies")
	}
	if c := wifiPackageStagedSpace(2516, 600, 3400, 600, 6448, wifiPkgTmpMarginKB); checksFailed(c) {
		t.Errorf("net growth 2800 KiB + margin fits in 6448 KiB: %+v", c)
	}
	if got := wifiPackageFlashNeedExactKB(3400, 600); got != 2800+wifiPkgExactMarginKB {
		t.Errorf("need = %d", got)
	}
	// Old build larger than the new: rollback needs the old one back.
	if got := wifiPackageFlashNeedExactKB(500, 900); got != 900+wifiPkgExactMarginKB {
		t.Errorf("need = %d", got)
	}
	need := wifiPackageFlashNeedExactKB(3400, 600)
	if c := wifiPackageStagedSpace(2516, 600, 3400, 600, need-1, wifiPkgTmpMarginKB); !checksFailed(c) {
		t.Error("one KiB short must fail")
	}
}

func TestParseStagedListingInstalledSizes(t *testing.T) {
	t.Parallel()
	l := parseStagedListing("@@new\na_1.apk\n@@old\nb_1.apk\n@@isize\nnew 3481600\nold 614401\n@@tmp\n")
	if l.NewInstKB != 3400 || l.OldInstKB != 601 {
		t.Errorf("sizes = %d / %d", l.NewInstKB, l.OldInstKB)
	}
	l = parseStagedListing("@@new\na_1.apk\n@@old\nb_1.apk\n@@isize\nnew bad\nold 12\n@@tmp\n")
	if l.NewInstKB != 0 || l.OldInstKB != 1 {
		t.Errorf("unreadable size must stay 0: %d / %d", l.NewInstKB, l.OldInstKB)
	}
}

func TestWifiHasNoRadio(t *testing.T) {
	t.Parallel()
	if !wifiHasNoRadio(nil) {
		t.Error("an empty wireless config has no radio")
	}
	if wifiHasNoRadio([]string{"wireless.radio0=wifi-device", "wireless.radio0.disabled='1'"}) {
		t.Error("a switched-off radio is still a radio")
	}
}

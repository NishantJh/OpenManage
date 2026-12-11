package main

import (
	"strings"
	"testing"
)

func pkgs(names ...string) []firmwarePackage {
	out := make([]firmwarePackage, 0, len(names))
	for _, n := range names {
		out = append(out, firmwarePackage{Name: n, Version: "1"})
	}
	return out
}

func manifestOf(names ...string) map[string]string {
	m := map[string]string{}
	for _, n := range names {
		m[n] = "1"
	}
	return m
}

var fullDevice = []string{"netifd", "busybox", "dropbear", "uhttpd", "luci", "luci-base", "opkg", "wpad-openssl", "kmod-ath10k-ct", "kmod-mac80211", "usteer", "libc"}

func TestCheckBuiltImageBlocksCriticalLoss(t *testing.T) {
	t.Parallel()
	pre := firmwareManifest{Packages: pkgs(fullDevice...)}
	cases := map[string]struct {
		drop string // package missing from the image
		want string
	}{
		"luci":        {"luci", "LuCI"},
		"uhttpd":      {"uhttpd", "uhttpd"},
		"dropbear":    {"dropbear", "SSH server"},
		"manager":     {"opkg", "package manager"},
		"wpad":        {"wpad-openssl", "wpad"},
		"wifi driver": {"kmod-ath10k-ct", "Wi-Fi driver"},
		"netifd":      {"netifd", "core system"},
	}
	for name, c := range cases {
		built := manifestOf(fullDevice...)
		delete(built, c.drop)
		if c.drop == "luci" {
			delete(built, "luci-base")
		}
		blockers, _ := checkBuiltImage(pre, firmwarePlan{}, built)
		if len(blockers) != 1 || !strings.Contains(blockers[0], c.want) {
			t.Errorf("%s: blockers = %v", name, blockers)
		}
	}
}

func TestCheckBuiltImageDoesNotAcceptLookalikes(t *testing.T) {
	t.Parallel()
	pre := firmwareManifest{Packages: pkgs("dropbear", "kmod-rt2800-pci", "kmod-mwl8k", "kmod-ath10k-ct", "kmod-e1000")}
	built := manifestOf("openssh-server", "kmod-rt2800-usb", "kmod-ath10k")
	blockers, _ := checkBuiltImage(pre, firmwarePlan{}, built)
	joined := strings.Join(blockers, " ")
	for _, want := range []string{"dropbear", "kmod-rt2800-pci", "kmod-mwl8k", "kmod-ath10k-ct", "kmod-e1000"} {
		if !strings.Contains(joined, want) {
			t.Errorf("blockers %q lack %s", joined, want)
		}
	}
}

func TestCheckBuiltImageAcceptsEquivalents(t *testing.T) {
	t.Parallel()
	pre := firmwareManifest{Packages: pkgs(fullDevice...)}
	built := manifestOf("netifd", "libc", "busybox", "dropbear", "uhttpd", "luci-base", "apk-mbedtls", "wpad-mbedtls", "kmod-ath10k-ct", "kmod-mac80211", "usteer")
	blockers, warnings := checkBuiltImage(pre, firmwarePlan{}, built)
	if len(blockers) != 0 {
		t.Fatalf("blockers = %v", blockers)
	}
	// "luci" meta package and "libc" are not warnings: luci-base stands for LuCI, libs are ignored.
	for _, w := range warnings {
		if strings.Contains(w, "libc") {
			t.Fatalf("libraries must not be reported: %v", warnings)
		}
	}
}

func TestCheckBuiltImageAcceptsABIVersionRename(t *testing.T) {
	t.Parallel()
	// A same-release reinstall renames libgcc1 -> libgcc and jansson4 -> jansson. The old
	// names are not losses when the base name is in the image.
	pre := firmwareManifest{Packages: pkgs(append(fullDevice, "libgcc1", "jansson4")...)}
	built := manifestOf(append(fullDevice, "libgcc", "jansson")...)
	blockers, warnings := checkBuiltImage(pre, firmwarePlan{}, built)
	if len(blockers) != 0 || len(warnings) != 0 {
		t.Fatalf("blockers=%v warnings=%v", blockers, warnings)
	}
}

func TestCheckBuiltImageWarnsOnOtherLossAndSkipsAnnounced(t *testing.T) {
	t.Parallel()
	pre := firmwareManifest{Packages: pkgs(append(fullDevice, "watchcat", "owut", "luci-theme-fluent", "ethtool")...)}
	built := manifestOf(fullDevice...)
	delete(built, "usteer")
	plan := firmwarePlan{Unavailable: []string{"luci-theme-fluent"}, Packages: []string{"-ethtool"}}
	blockers, warnings := checkBuiltImage(pre, plan, built)
	if len(blockers) != 0 || len(warnings) != 1 {
		t.Fatalf("blockers=%v warnings=%v", blockers, warnings)
	}
	w := warnings[0]
	for _, want := range []string{"usteer", "watchcat", "owut", "3 package"} {
		if !strings.Contains(w, want) {
			t.Errorf("warning %q lacks %q", w, want)
		}
	}
	for _, not := range []string{"luci-theme-fluent", "ethtool"} {
		if strings.Contains(w, not) {
			t.Errorf("warning %q repeats announced %q", w, not)
		}
	}
}

func TestCheckBuiltImageNeedsAManifest(t *testing.T) {
	t.Parallel()
	blockers, _ := checkBuiltImage(firmwareManifest{Packages: pkgs("busybox")}, firmwarePlan{}, nil)
	if len(blockers) != 1 || !strings.Contains(blockers[0], "did not report") {
		t.Fatalf("blockers = %v", blockers)
	}
}

func TestCheckBuiltImageIgnoresAbsentOptionalParts(t *testing.T) {
	t.Parallel()
	// A device without LuCI, wpad or dropbear must not be forced to gain them.
	pre := firmwareManifest{Packages: pkgs("busybox", "opkg")}
	blockers, warnings := checkBuiltImage(pre, firmwarePlan{}, manifestOf("busybox", "apk-mbedtls"))
	if len(blockers) != 0 || len(warnings) != 0 {
		t.Fatalf("blockers=%v warnings=%v", blockers, warnings)
	}
}

func TestCheckBuiltImageListIsCapped(t *testing.T) {
	t.Parallel()
	var names []string
	for i := 0; i < 40; i++ {
		names = append(names, "pkg-"+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	_, warnings := checkBuiltImage(firmwareManifest{Packages: pkgs(names...)}, firmwarePlan{}, manifestOf("busybox"))
	if len(warnings) != 1 || !strings.Contains(warnings[0], "and 15 more") {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestCheckBuiltImageRenameNeedsItsTarget(t *testing.T) {
	t.Parallel()
	pre := firmwareManifest{Packages: pkgs("busybox", "oldname")}
	plan := firmwarePlan{Renamed: []packageRename{{From: "oldname", To: "newname"}}}
	if _, w := checkBuiltImage(pre, plan, manifestOf("busybox", "newname")); len(w) != 0 {
		t.Fatalf("a completed rename must not warn: %v", w)
	}
	if _, w := checkBuiltImage(pre, plan, manifestOf("busybox")); len(w) != 1 || !strings.Contains(w[0], "oldname") {
		t.Fatalf("a rename whose target is missing must warn: %v", w)
	}
}

func TestCheckBuiltImageWarnsWhenWpadVariantChanges(t *testing.T) {
	t.Parallel()
	pre := firmwareManifest{Packages: pkgs("busybox", "wpad-openssl")}
	_, w := checkBuiltImage(pre, firmwarePlan{}, manifestOf("busybox", "wpad-basic-mbedtls"))
	if len(w) != 1 || !strings.Contains(w[0], "wpad-openssl") {
		t.Fatalf("warnings = %v", w)
	}
	plan := firmwarePlan{Packages: []string{"-wpad-openssl"}}
	if _, w := checkBuiltImage(pre, plan, manifestOf("busybox", "wpad-basic-mbedtls")); len(w) != 0 {
		t.Fatalf("an announced removal must not warn: %v", w)
	}
}

func TestCheckBuiltImageWpadRenameStillWarnsAndUtilsIsNotWpad(t *testing.T) {
	t.Parallel()
	pre := firmwareManifest{Packages: pkgs("busybox", "wpad-openssl")}
	plan := firmwarePlan{Renamed: []packageRename{{From: "wpad-openssl", To: "wpad-basic-mbedtls"}}}
	if _, w := checkBuiltImage(pre, plan, manifestOf("busybox", "apk-mbedtls", "wpad-basic-mbedtls")); len(w) != 1 {
		t.Fatalf("warnings = %v", w)
	}
	pre = firmwareManifest{Packages: pkgs("busybox", "hostapd-utils")}
	b, w := checkBuiltImage(pre, firmwarePlan{}, manifestOf("busybox", "apk-mbedtls"))
	if len(b) != 0 || len(w) != 1 {
		t.Fatalf("blockers=%v warnings=%v", b, w)
	}
}

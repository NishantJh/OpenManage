package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseFeedPackages(t *testing.T) {
	got, ok := parseFeedPackages("htop, luci-app-sqm  htop libstdc++6")
	if !ok || !reflect.DeepEqual(got, []string{"htop", "luci-app-sqm", "libstdc++6"}) {
		t.Fatal(got, ok)
	}
	for _, bad := range []string{"", "-U", "--force-depends", "a;reboot", "$(id)", "a`id`", "../x", "http://x/y", "x.apk", "x.ipk", "Htop", "a b c d e f g h i j k"} {
		if _, ok := parseFeedPackages(bad); ok {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestFeedPackageOperationIsGuarded(t *testing.T) {
	op := feedPackageOperation([]string{"htop"})
	if !strings.Contains(op.command, "om_guard htop || exit 3; om_add htop") || op.Class != operationWrite {
		t.Fatal(op.command)
	}
}

func TestWifiApkDriftReadsNumberedPlan(t *testing.T) {
	got := wifiApkDrift("(1/1) Upgrading libx (1.0-r0 -> 1.1-r0)\n", []firmwarePackage{{Name: "libx", Version: "1.0-r0"}}, "wpad")
	if len(got) != 1 || got[0].To != "1.1-r0" {
		t.Fatalf("%+v", got)
	}
}

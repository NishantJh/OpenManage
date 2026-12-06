package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDeriveNetworkMode(t *testing.T) {
	ap := networkModeDevice{ID: "a", Role: "access_point"}
	router := networkModeDevice{ID: "r", Role: "router"}
	wan := uciConfig{"network.wan": "interface"}
	dhcp := uciConfig{"dhcp.lan": "dhcp"}
	cases := []struct {
		name     string
		devices  []networkModeDevice
		cfgs     map[string]uciConfig
		unlocked bool
		want     string
	}{
		{"locked stays router", []networkModeDevice{ap}, nil, false, "router"},
		{"no devices", nil, nil, true, "ap_only"},
		{"access points only", []networkModeDevice{ap}, map[string]uciConfig{"a": {"network.lan": "interface"}}, true, "ap_only"},
		{"missing config keeps router", []networkModeDevice{ap}, nil, true, "router"},
		{"router added", []networkModeDevice{ap, router}, nil, true, "router"},
		{"router offline keeps its role", []networkModeDevice{router}, nil, true, "router"},
		{"router deleted", []networkModeDevice{ap}, map[string]uciConfig{"a": {"network.lan": "interface"}}, true, "ap_only"},
		{"unroled router with WAN", []networkModeDevice{ap}, map[string]uciConfig{"a": wan}, true, "router"},
		{"unroled router with DHCP", []networkModeDevice{ap}, map[string]uciConfig{"a": dhcp}, true, "router"},
		{"unroled access point", []networkModeDevice{ap}, map[string]uciConfig{"a": {"network.lan": "interface"}}, true, "ap_only"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := deriveNetworkMode(c.devices, c.cfgs, c.unlocked, "unknown")
			if got.Mode != c.want {
				t.Fatalf("mode = %q, want %q (%s)", got.Mode, c.want, got.Reason)
			}
		})
	}
}

func TestRouterCapabilityAllowed(t *testing.T) {
	routerCap := routerCapability{Action: "x", Requires: "router"}
	dhcpCap := routerCapability{Action: "y", Requires: "dhcp"}
	if !routerCapabilityAllowed(routerCap, "router", false) {
		t.Fatal("router capability must pass in router mode")
	}
	if routerCapabilityAllowed(routerCap, "ap_only", true) {
		t.Fatal("router capability must fail in AP-only mode")
	}
	if !routerCapabilityAllowed(dhcpCap, "router", true) {
		t.Fatal("DHCP capability must pass with a DHCP host")
	}
	if routerCapabilityAllowed(dhcpCap, "router", false) {
		t.Fatal("DHCP capability must fail without a DHCP host")
	}
}

// Every handler that calls requireRouter must have a capability row, and every row must
// be used, like the permission table's guard test.
func TestRouterCapabilitiesCoverEveryGuard(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	use := regexp.MustCompile(`requireRouter\(w, r, "(\w+)"`)
	used := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range use.FindAllStringSubmatch(string(src), -1) {
			used[m[1]] = true
			if _, ok := routerCapabilityFor(m[1]); !ok {
				t.Errorf("%s uses router action %q that is not in routerCapabilities", f, m[1])
			}
		}
	}
	for _, c := range routerCapabilities {
		if !used[c.Action] {
			t.Errorf("routerCapabilities entry %q is not used by any handler", c.Action)
		}
	}
}

func TestNetworkStateCarriesMode(t *testing.T) {
	a, _ := newWifiTestApp(t)
	rec := httptest.NewRecorder()
	a.getNetworkState(rec, attentionTestRequest("GET", "/api/network-state", "", "admin", ""))
	body := rec.Body.String()
	for _, want := range []string{`"network_mode":"router"`, `"router_kind":"unknown"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("want %s in %s", want, body)
		}
	}
}

func TestRouterKindClaim(t *testing.T) {
	if got := routerKindClaim("openwrt", "other"); !strings.Contains(got, "does not look like it") {
		t.Fatalf("openwrt vs other: %q", got)
	}
	if got := routerKindClaim("other", "openwrt"); !strings.Contains(got, "looks like it is") {
		t.Fatalf("other vs openwrt: %q", got)
	}
	for _, pair := range [][2]string{{"openwrt", "openwrt"}, {"other", "other"}, {"unknown", "other"}, {"openwrt", "unknown"}} {
		if got := routerKindClaim(pair[0], pair[1]); got != "" {
			t.Errorf("%v raised %q", pair, got)
		}
	}
}

func TestDeriveNetworkModeDHCPClientAPWithWANSections(t *testing.T) {
	cfgs := map[string]uciConfig{"a": {"network.lan.proto": "dhcp", "network.wan": "interface", "network.wan6": "interface", "dhcp.lan": "dhcp"}}
	info := deriveNetworkMode([]networkModeDevice{{ID: "a", Role: "access_point"}}, cfgs, true, "unknown")
	if info.Mode != "ap_only" {
		t.Fatalf("mode %q: %s", info.Mode, info.Reason)
	}
}

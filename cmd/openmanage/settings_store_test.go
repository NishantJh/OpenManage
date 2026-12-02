package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"
)

// Every section type the settings catalog names must have a typed record category, so a catalog
// page never reads from "other / uci section" (docs/settings-full.md 6.1).
func TestCatalogSectionTypesHaveCategories(t *testing.T) {
	t.Parallel()
	var fields []settingscatalog.Field
	for _, p := range settingscatalog.Pages {
		fields = append(fields, p.Fields...)
	}
	for _, o := range []string{"ssid", "channel"} {
		f, _ := settingscatalog.WirelessField("x", o)
		fields = append(fields, f)
	}
	for _, o := range []string{"domain", "start"} {
		f, _ := settingscatalog.DHCPField("dnsmasq", o)
		fields = append(fields, f)
		g, _ := settingscatalog.DHCPField("lan", o)
		fields = append(fields, g)
	}
	n, _ := settingscatalog.NetworkInterfaceField("lan", "proto")
	fields = append(fields, n, settingscatalog.FirewallZoneField("lan", "input", "lan"))
	for _, f := range fields {
		if f.SectionType == "" {
			continue
		}
		if cat, _ := recordClass(f.Config, f.SectionType); cat == "other" {
			t.Errorf("%s: section type %s/%s has no typed record category", f.Key, f.Config, f.SectionType)
		}
	}
	for pkg, typ := range map[string]string{"dropbear": "dropbear", "uhttpd": "uhttpd", "firewall": "defaults", "network": "globals", "dhcp": "dnsmasq"} {
		if cat, _ := recordClass(pkg, typ); cat == "other" {
			t.Errorf("%s/%s is untyped", pkg, typ)
		}
	}
}

const settingsStoreFixture = `package system

config system
	option hostname 'Hall'
	option timezone 'UTC'

package dropbear

config dropbear
	option Port '22'
	option PasswordAuth 'on'

package network

config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.9'
	option netmask '255.255.255.0'

package wireless

config wifi-device 'radio0'
	option channel '36'

config wifi-iface
	option device 'radio0'
	option mode 'ap'
	option ssid 'Home'
	option encryption 'psk2'
	option key 'planted-secret-key'
`

// The settings view is built from a stored configuration alone: no network, no database.
func TestBuildDeviceSettingsFromStoredConfig(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(settingsStoreFixture)
	if err != nil {
		t.Fatal(err)
	}
	read := time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
	out := buildDeviceSettings("dev1", stateConfig{Cfg: cfg, ReadAt: read, Source: "poll"}, "192.168.1.9", []byte("0123456789abcdef0123456789abcdef"), true)
	if !out.ReadAt.Equal(read) || out.ReadSource != "poll" || !out.CapturedAt.Equal(read) {
		t.Errorf("freshness: %+v", out)
	}
	if len(out.Packages["system"].Sections) == 0 || len(out.Fields) == 0 || len(out.InterfaceFields) == 0 {
		t.Errorf("view is empty: %d system sections, %d wifi fields, %d interface fields", len(out.Packages["system"].Sections), len(out.Fields), len(out.InterfaceFields))
	}
	for _, sec := range out.Packages["wireless"].Sections {
		for _, o := range sec.Options {
			if o.Name == "key" && (o.Value != "" || !o.Secret) {
				t.Errorf("wifi key not redacted: %+v", o)
			}
		}
	}
	// Read-only users get the same view with nothing editable.
	ro := buildDeviceSettings("dev1", stateConfig{Cfg: cfg}, "192.168.1.9", []byte("0123456789abcdef0123456789abcdef"), false)
	for _, f := range append(ro.Fields, ro.InterfaceFields...) {
		if f.Editable {
			t.Errorf("%s editable without permission", f.Key)
		}
	}
}

// The settings GET must never reach a device: it may not open an SSH session or run an operation.
func TestGetDeviceSettingsOpensNoSSH(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "settings_view.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil || (fn.Name.Name != "getDeviceSettings" && fn.Name.Name != "buildDeviceSettings") {
			continue
		}
		found = true
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				switch fun := c.Fun.(type) {
				case *ast.Ident:
					if fun.Name == "openDeviceSession" || fun.Name == "ingestLiveExport" {
						t.Errorf("%s calls %s: the settings read must come from the store", fn.Name.Name, fun.Name)
					}
				case *ast.SelectorExpr:
					if fun.Sel.Name == "run" {
						t.Errorf("%s runs a device operation", fn.Name.Name)
					}
				}
			}
			return true
		})
	}
	if !found {
		t.Fatal("getDeviceSettings not found")
	}
}

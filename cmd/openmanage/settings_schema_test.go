package main

import (
	"strings"
	"testing"
)

func TestSettingsSchemaWellFormed(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, page := range settingsPages {
		if page.Key == "" || page.Label == "" || page.Group == "" {
			t.Fatalf("page %q has an empty key, label or group", page.Key)
		}
		if seen[page.Key] {
			t.Fatalf("duplicate page key %q", page.Key)
		}
		seen[page.Key] = true
		for _, f := range page.Fields {
			if f.Key == "" || f.Label == "" || f.Config == "" || f.Section == "" || f.Option == "" {
				t.Fatalf("page %q field %q is missing key/label/config/section/option", page.Key, f.Key)
			}
			if f.Kind == kindEnum && len(f.Options) == 0 {
				t.Fatalf("page %q field %q is an enum without options", page.Key, f.Key)
			}
			if f.Secret && f.Kind != kindSecret {
				t.Fatalf("page %q field %q is marked secret but is not a secret kind", page.Key, f.Key)
			}
			if f.UnlockRequired && f.Key != "wireless.@wifi-iface[0].ssid" && f.Key != "wireless.@wifi-iface[0].encryption" {
				t.Fatalf("page %q field %q unexpectedly requires unlock", page.Key, f.Key)
			}
		}
	}
}

func TestNetworkInterfaceFieldsResolve(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"network.guest.proto", "network.guest.device", "network.guest.ipaddr", "network.guest.mtu"} {
		f, ok := settingsField(key)
		if !ok || f.SectionType != "interface" || f.Group != "guest" {
			t.Fatalf("%s did not resolve: %+v ok=%v", key, f, ok)
		}
	}
	if _, ok := settingsField("network.guest.unknown_option"); ok {
		t.Fatal("unknown network option must not resolve")
	}
	device, ok := settingsField("network.guest.device")
	if !ok || !batchEditableField(device) {
		t.Fatalf("a generated interface device field must be editable: %+v", device)
	}
	if _, msg := validateConfigBatch(configBatchRequest{
		BaseVersions:          map[string]string{"network": "v"},
		Changes:               []configBatchInput{{Setting: "network.guest.device", Value: "br-guest"}},
		AcknowledgeDisruption: true,
	}); msg != "" {
		t.Fatalf("generated interface field preview rejected: %s", msg)
	}
	dhcp := uciConfig{"network.lan": "interface", "network.lan.proto": "dhcp", "network.lan.device": "br-lan"}
	for _, f := range interfaceFields(dhcp, "192.168.1.1") {
		if f.Key == "network.lan.device" {
			t.Fatal("a DHCP LAN interface's device must stay read-only: it carries the management path")
		}
	}
}

func TestWirelessNetworkFieldsResolve(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"wireless.home.hidden", "wireless.home.isolate", "wireless.home.network", "wireless.home.wmm", "wireless.home.dtim_period", "wireless.home.max_inactivity", "wireless.radio0.txpower"} {
		if _, ok := settingsField(key); !ok {
			t.Fatalf("%s did not resolve", key)
		}
	}
	f, _ := settingsField("wireless.home.hidden")
	if f.SectionType != "wifi-iface" || f.Kind != kindBool {
		t.Fatalf("hidden = %+v", f)
	}
}

func TestDHCPFieldsResolve(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"dhcp.@dnsmasq[0]": "dnsmasq", "dhcp.@dnsmasq[0].domain": "home",
		"dhcp.lan": "dhcp", "dhcp.lan.start": "100", "dhcp.lan.limit": "50",
		"dhcp.guest": "dhcp", "dhcp.guest.start": "20",
	}
	dnsmasq, odhcpd := detectDNSService(cfg)
	if dnsmasq != "@dnsmasq[0]" || odhcpd != "" {
		t.Fatalf("detect = %q %q", dnsmasq, odhcpd)
	}
	fields := dhcpFields(cfg)
	if len(fields) < 8 {
		t.Fatalf("got %d fields", len(fields))
	}
	for _, key := range []string{"dhcp.guest.start", "dhcp.guest.limit", "dhcp.@dnsmasq[0].server", "dhcp.@dnsmasq[0].cachesize"} {
		if _, ok := settingsField(key); !ok {
			t.Fatalf("%s did not resolve", key)
		}
	}
	server, _ := settingsField("dhcp.@dnsmasq[0].server")
	if msg := server.Validate("/example.com/192.0.2.53"); msg != "" {
		t.Fatalf("per-domain upstream server rejected: %s", msg)
	}
	if msg := server.Validate("/bad/"); msg == "" {
		t.Fatal("malformed per-domain server accepted")
	}
	for _, bad := range []string{"2,1.1.1.1", "6,not-an-ip", "3,2606:4700::1", "15,bad domain"} {
		if validDNSOption(bad) == "" {
			t.Fatalf("accepted DHCP option %q", bad)
		}
	}
	for _, ok := range []string{"6,192.168.1.10", "6,1.1.1.1,9.9.9.9", "3,192.168.1.1", "15,home.lan"} {
		if msg := validDNSOption(ok); msg != "" {
			t.Fatalf("rejected %q: %s", ok, msg)
		}
	}
}

func TestUpstreamDNSListIsBatchEditable(t *testing.T) {
	t.Parallel()
	f, ok := settingsField("dhcp.dnsmasq.server")
	if !ok || !batchEditableField(f) {
		t.Fatalf("upstream DNS list must be editable: %+v ok=%v", f, ok)
	}
	if f.Risk != riskDisruptive {
		t.Fatalf("upstream DNS must need the disruption acknowledgement: %+v", f)
	}
}

func TestSettingsFieldValidators(t *testing.T) {
	t.Parallel()
	cases := []struct {
		key, value string
		wantOK     bool
	}{
		{"system.hostname", "hall-ap", true},
		{"system.hostname", "-bad", false},
		{"system.hostname", "has space", false},
		{"network.lan.ipaddr", "203.0.113.1", true},
		{"network.lan.ipaddr", "2001:db8::1", false},
		{"network.lan.ipaddr", "not-an-ip", false},
		{"network.lan.proto", "static", true},
		{"network.lan.proto", "bogus", false},
		{"dropbear.port", "22", true},
		{"dropbear.port", "70000", false},
		{"dropbear.port", "ssh", false},
		{"wireless.radio0.channel", "auto", true},
		{"wireless.radio0.channel", "233", true},
		{"wireless.radio0.channel", "+2", false},
		{"wireless.radio0.channel", "234", false},
		{"wireless.@wifi-iface[0].ssid", "OpenManage guest", true},
		{"wireless.@wifi-iface[0].ssid", strings.Repeat("x", 33), false},
		{"wireless.@wifi-iface[0].ssid", "guest\nnetwork", false},
		{"wireless.@wifi-iface[0].disabled", "0", true},
		{"wireless.@wifi-iface[0].disabled", "yes", false},
		{"system.ntp.server", "0.pool.ntp.org", true},
		{"system.ntp.server", "203.0.113.5\n2001:db8::1", true},
		{"system.ntp.server", "bad host", false},
		{"system.ntp.server", "a..b", false},
		{"system.ntp.server", "", false},
		{"system.ntp.server", "ok.example\n-bad-", false},
		{"wireless.@wifi-iface[0].encryption", "wpa2", false},
		{"wireless.@wifi-iface[0].encryption", "none", false},
		{"wireless.@wifi-iface[0].encryption", "psk2", true},
		{"dhcp.lan.start", "100", true},
		{"dhcp.lan.start", "300", false},
	}
	for _, c := range cases {
		f, ok := settingsField(c.key)
		if !ok {
			t.Fatalf("no field with key %q", c.key)
		}
		if f.Validate == nil {
			t.Fatalf("field %q has no validator", c.key)
		}
		got := f.Validate(c.value) == ""
		if got != c.wantOK {
			t.Errorf("validate(%q, %q) ok=%v, want %v", c.key, c.value, got, c.wantOK)
		}
	}
}

func TestWirelessFieldsFollowTheLiveSections(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.radio0":                  "wifi-device",
		"wireless.radio1":                  "wifi-device",
		"wireless.default_radio0":          "wifi-iface",
		"wireless.default_radio0.mode":     "ap",
		"wireless.iot":                     "wifi-iface",
		"wireless.sta":                     "wifi-iface",
		"wireless.sta.mode":                "sta",
		"wireless.@wifi-iface[10]":         "wifi-iface",
		"wireless.@wifi-iface[2]":          "wifi-iface",
		"wireless.@wifi-iface[2].mode":     "mesh",
		"wireless.default_radio0.key":      "never-listed",
		"network.lan":                      "interface",
		"wireless.radio0.channel":          "36",
		"wireless.default_radio0.ssid":     "Home",
		"wireless.default_radio0.disabled": "0",
	}
	var keys []string
	for _, f := range wirelessFields(cfg) {
		keys = append(keys, f.Key)
		if f.Option == "key" || f.Secret {
			t.Fatalf("passphrase must never be listed as a field: %q", f.Key)
		}
		if f.Group == "" || f.SectionType == "" {
			t.Fatalf("%q is missing its group or section type", f.Key)
		}
	}
	seen := map[string]bool{}
	for _, k := range keys {
		seen[k] = true
	}
	for _, k := range []string{
		"wireless.radio0.channel", "wireless.radio0.htmode", "wireless.radio0.country", "wireless.radio0.txpower",
		"wireless.default_radio0.ssid", "wireless.default_radio0.encryption", "wireless.default_radio0.hidden",
		"wireless.default_radio0.isolate", "wireless.default_radio0.network", "wireless.default_radio0.wmm",
		"wireless.default_radio0.dtim_period", "wireless.default_radio0.max_inactivity",
		"wireless.default_radio0.ieee80211r", "wireless.default_radio0.ieee80211k", "wireless.default_radio0.bss_transition",
		"wireless.@wifi-iface[10].ssid", "wireless.iot.ssid",
	} {
		if !seen[k] {
			t.Errorf("missing %q in %v", k, keys)
		}
	}
	for _, k := range []string{"wireless.sta.ssid", "wireless.@wifi-iface[2].ssid", "wireless.default_radio0.key"} {
		if seen[k] {
			t.Errorf("%q must not be listed", k)
		}
	}
	if !naturalLess("@wifi-iface[2]", "@wifi-iface[10]") {
		t.Error("anonymous sections must sort numerically")
	}
}

func TestWirelessFieldKeysAreStrict(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"wireless.default_radio0.key", "wireless.x.auth_secret", "wireless.a b.ssid", "wireless..ssid", "wireless.x.y.ssid", "wireless.x;rm.ssid", "network.lan.ssid"} {
		if _, ok := settingsField(key); ok {
			t.Errorf("%q must not resolve to a field", key)
		}
	}
	f, ok := settingsField("wireless.default_radio0.ssid")
	if !ok || !f.UnlockRequired || f.SectionType != "wifi-iface" || f.Group != "default_radio0" {
		t.Fatalf("named SSID field = %+v ok=%v", f, ok)
	}
	// A radio option on a network section (or the reverse) is a different section type.
	cfg := uciConfig{"wireless.radio0": "wifi-device", "wireless.radio0.ssid": "x"}
	if _, exists := readSettingFromConfig(cfg, f); exists {
		t.Error("an ssid field must not resolve against a wifi-device section")
	}
}

func TestWirelessWritesRefuseNonAccessPointNetworks(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{"wireless.sta": "wifi-iface", "wireless.sta.mode": "sta", "wireless.sta.disabled": "0",
		"wireless.ap": "wifi-iface", "wireless.ap.mode": "ap", "wireless.ap.disabled": "0"}
	sta, _ := settingsField("wireless.sta.disabled")
	ap, _ := settingsField("wireless.ap.disabled")
	if _, exists := readSettingFromConfig(cfg, sta); exists {
		t.Error("a client-mode network must not be writable")
	}
	if _, exists := readSettingFromConfig(cfg, ap); !exists {
		t.Error("an access-point network must be writable")
	}
}

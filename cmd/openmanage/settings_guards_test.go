package main

import (
	"strings"
	"testing"
)

func TestAPDHCPGuard(t *testing.T) {
	t.Parallel()
	pool := []configBatchItem{{Setting: "dhcp.lan.start", NewValue: "100"}, {Setting: "dhcp.lan.limit", NewValue: "50"}}
	if apDHCPGuard("access_point", false, pool) == "" {
		t.Fatal("an AP that is not the DHCP host must not change pool allocation")
	}
	if apDHCPGuard("access_point", true, pool) != "" {
		t.Fatal("the DHCP host may change its pools even with the AP role")
	}
	if apDHCPGuard("router", false, pool) != "" {
		t.Fatal("a router may change its pools")
	}
	if apDHCPGuard("access_point", false, []configBatchItem{{Setting: "dhcp.lan.ignore", NewValue: "1"}}) != "" {
		t.Fatal("an AP must still be able to switch its own DHCP off")
	}
	if apDHCPGuard("access_point", false, []configBatchItem{{Setting: "dhcp.lan.ignore", NewValue: "0"}}) == "" {
		t.Fatal("an AP must not switch its DHCP server on")
	}
	if apDHCPGuard("access_point", false, []configBatchItem{{Setting: "dhcp.lan.ignore", Remove: true}}) == "" {
		t.Fatal("removing ignore must not enable DHCP on an AP")
	}
	if apDHCPGuard("access_point", true, []configBatchItem{{Setting: "dhcp.lan.ignore", NewValue: "0"}}) != "" {
		t.Fatal("the DHCP host may switch its server on")
	}
	if apDHCPGuard("access_point", false, []configBatchItem{{Setting: "dhcp.lan.leasetime", NewValue: "12h"}}) != "" {
		t.Fatal("a lease time does not allocate addresses and must stay allowed")
	}
}

func TestUnicastInSubnet(t *testing.T) {
	t.Parallel()
	if unicastInSubnet("192.168.1.2", "255.255.255.0") != "" {
		t.Fatal("a normal host address was rejected")
	}
	if unicastInSubnet("192.168.1.0", "255.255.255.0") == "" {
		t.Fatal("the network address was accepted")
	}
	if unicastInSubnet("192.168.1.255", "255.255.255.0") == "" {
		t.Fatal("the broadcast address was accepted")
	}
	if unicastInSubnet("192.168.1.2", "") != "" {
		t.Fatal("a missing mask must skip the check rather than guess")
	}
}

func TestDHCPPoolRangeGuard(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"dhcp.lan":            "dhcp",
		"dhcp.lan.interface":  "lan",
		"dhcp.lan.start":      "100",
		"dhcp.lan.limit":      "50",
		"network.lan":         "interface",
		"network.lan.ipaddr":  "192.168.1.1",
		"network.lan.netmask": "255.255.255.0",
	}
	if msg := dhcpPoolRangeGuard(cfg, []configBatchItem{{Setting: "dhcp.lan.limit", NewValue: "50"}}); msg != "" {
		t.Fatalf("a pool inside the subnet was rejected: %s", msg)
	}
	if msg := dhcpPoolRangeGuard(cfg, []configBatchItem{{Setting: "dhcp.lan.start", NewValue: "250"}}); msg == "" {
		t.Fatal("a pool past the broadcast address was accepted")
	}
	if msg := dhcpPoolRangeGuard(cfg, []configBatchItem{{Setting: "dhcp.lan.start", NewValue: "1"}}); msg == "" {
		t.Fatal("a pool that includes the router address was accepted")
	}
}

func TestDHCPPoolRangeGuardOtherValueFromDevice(t *testing.T) {
	t.Parallel()
	base := func() uciConfig {
		return uciConfig{
			"dhcp.lan":            "dhcp",
			"dhcp.lan.interface":  "lan",
			"dhcp.lan.start":      "100",
			"dhcp.lan.limit":      "200",
			"network.lan":         "interface",
			"network.lan.ipaddr":  "192.168.1.1",
			"network.lan.netmask": "255.255.255.0",
		}
	}
	// Only start changes; limit 200 already on the device: 250+200 runs past the subnet.
	if msg := dhcpPoolRangeGuard(base(), []configBatchItem{{Setting: "dhcp.lan.start", NewValue: "250"}}); msg == "" {
		t.Fatal("start 250 with device limit 200 was accepted")
	}
	// Only limit changes; start 100 on the device: 100+156 passes the broadcast address.
	if msg := dhcpPoolRangeGuard(base(), []configBatchItem{{Setting: "dhcp.lan.limit", NewValue: "156"}}); msg == "" {
		t.Fatal("limit 156 with device start 100 was accepted")
	}
	if msg := dhcpPoolRangeGuard(base(), []configBatchItem{{Setting: "dhcp.lan.limit", NewValue: "154"}}); msg != "" {
		t.Fatalf("a pool ending at .254 was rejected: %s", msg)
	}
	// Unset start/limit use the dnsmasq defaults (100/150) instead of skipping the check.
	cfg := base()
	delete(cfg, "dhcp.lan.start")
	delete(cfg, "dhcp.lan.limit")
	if msg := dhcpPoolRangeGuard(cfg, []configBatchItem{{Setting: "dhcp.lan.start", NewValue: "250"}}); msg == "" {
		t.Fatal("start 250 with default limit was accepted")
	}
	// CIDR address with no netmask option.
	cfg = base()
	cfg["network.lan.ipaddr"] = "192.168.1.1/24"
	delete(cfg, "network.lan.netmask")
	if msg := dhcpPoolRangeGuard(cfg, []configBatchItem{{Setting: "dhcp.lan.start", NewValue: "250"}}); msg == "" {
		t.Fatal("start 250 on a CIDR-addressed interface was accepted")
	}
}

// Settings safety L0b: free text that can stop a service is checked before any write.
func TestLeaseTimeAndCountryValidators(t *testing.T) {
	t.Parallel()
	for v, ok := range map[string]bool{
		"12h": true, "2m": true, "infinite": true, "120": true, "1d": true, "1w": true, "120s": true, "43200": true,
		"abc": false, "0": false, "30s": false, "12": false, "12 h": false, "1m": false, "": false, "12H": false, "-1h": false, "1.5h": false, "012h": false,
	} {
		if got := validLeaseTime(v) == ""; got != ok {
			t.Errorf("lease time %q accepted=%v, want %v", v, got, ok)
		}
	}
	for _, key := range []string{"dhcp.lan.leasetime", "dhcp.guest.leasetime"} {
		f, ok := settingsField(key)
		if !ok || f.Validate("abc") == "" || f.Validate("12h") != "" {
			t.Errorf("%s does not use the lease time check (found=%v)", key, ok)
		}
	}
	f, ok := settingsField("wireless.radio0.country")
	if !ok || f.Validate("XX") == "" || f.Validate("de") == "" || f.Validate("DE") != "" || f.Validate("IN") != "" || f.Validate("00") != "" {
		t.Errorf("country check wrong (found=%v)", ok)
	}
	if len(countryCodes) != 250 {
		t.Errorf("country list has %d codes, want 249 ISO codes plus 00", len(countryCodes))
	}
	if _, ok := settingsField("dhcp.lan.interface"); ok {
		t.Error("dhcp.lan.interface is still editable")
	}
}

func TestExistingNamesAndRadioBandGuards(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"network.lan": "interface", "network.lan.device": "br-lan", "network.lan.proto": "static", "network.lan.ipaddr": "192.168.1.1",
		"network.guest": "interface", "network.guest.device": "br-guest",
		"network.wan": "interface", "network.wan.device": "eth1",
		"network.@device[0]": "device", "network.@device[0].name": "br-lan", "network.@device[0].ports": "lan1 lan2",
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "2g", "wireless.radio0.channel": "6", "wireless.radio0.htmode": "HT20",
		"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g", "wireless.radio1.channel": "36", "wireless.radio1.htmode": "VHT80",
		"wireless.radio2": "wifi-device", "wireless.radio2.channel": "1",
		"wireless.w0": "wifi-iface", "wireless.w0.device": "radio0", "wireless.w0.mode": "ap", "wireless.w0.network": "lan",
	}
	one := func(setting, value string) []configBatchItem {
		return []configBatchItem{{Setting: setting, NewValue: value}}
	}
	for _, c := range []struct {
		name  string
		items []configBatchItem
		want  string // part of the refusal, "" = allowed
	}{
		{"wifi network that exists", one("wireless.w0.network", "guest"), ""},
		{"two wifi networks", one("wireless.w0.network", "lan guest"), ""},
		{"wifi network typo", one("wireless.w0.network", "nosuch"), `no network called "nosuch"`},
		{"wifi network empty", one("wireless.w0.network", ""), "choose the network"},
		{"interface device that exists", one("network.guest.device", "br-lan"), ""},
		{"interface device bridge port", one("network.guest.device", "lan2"), ""},
		{"interface device typo", one("network.guest.device", "br-lna"), `no interface or bridge called "br-lna"`},
		{"channel 36 on 2.4 GHz", one("wireless.radio0.channel", "36"), "channels 1 to 14"},
		{"channel 11 on 2.4 GHz", one("wireless.radio0.channel", "11"), ""},
		{"auto on 2.4 GHz", one("wireless.radio0.channel", "auto"), ""},
		{"channel 6 on 5 GHz", one("wireless.radio1.channel", "6"), "channels 36 to 177"},
		{"channel 149 on 5 GHz", one("wireless.radio1.channel", "149"), ""},
		{"VHT80 on 2.4 GHz", one("wireless.radio0.htmode", "VHT80"), "20 or 40 MHz"},
		{"HE80 on 2.4 GHz", one("wireless.radio0.htmode", "HE80"), "20 or 40 MHz"},
		{"HT40 on 2.4 GHz", one("wireless.radio0.htmode", "HT40"), ""},
		{"VHT80 on 5 GHz", one("wireless.radio1.htmode", "VHT80"), ""},
		{"unknown band is not judged", one("wireless.radio2.channel", "100"), ""},
		{"undo restores the old valid values", []configBatchItem{{Setting: "wireless.radio0.channel", NewValue: "6"}, {Setting: "wireless.radio0.htmode", NewValue: "HT20"}, {Setting: "wireless.w0.network", NewValue: "lan"}}, ""},
		{"removing htmode", []configBatchItem{{Setting: "wireless.radio0.htmode", Remove: true}}, ""},
	} {
		got := settingsGuardMessage("router", true, cfg, c.items)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	// The settings view offers what exists, so the page shows a choice, not a text box.
	var network, device settingField
	for _, f := range wirelessFields(cfg) {
		if f.Key == "wireless.w0.network" {
			network = f
		}
	}
	for _, f := range interfaceFields(cfg, "192.168.1.1") {
		if f.Key == "network.guest.device" {
			device = f
		}
	}
	if network.Kind != kindEnum || strings.Join(network.Options, ",") != "guest,lan,wan" {
		t.Errorf("Wi-Fi network field: kind=%s options=%v", network.Kind, network.Options)
	}
	if device.Kind != kindEnum || strings.Join(device.Options, ",") != "br-guest,br-lan,eth1,lan1,lan2" {
		t.Errorf("interface device field: kind=%s options=%v", device.Kind, device.Options)
	}
}

func TestWifiSecurityGuardAndCapabilities(t *testing.T) {
	t.Parallel()
	items := []configBatchItem{
		{Setting: "wireless.w0.encryption", NewValue: "sae"},
	}
	pskCfg := uciConfig{"wireless.w0.encryption": "psk2", "wireless.w0.key": "secretpass"}
	if msg := wifiSecurityGuard(variantFull, pskCfg, items); msg != "" {
		t.Fatalf("variantFull unexpected error: %q", msg)
	}
	if msg := wifiSecurityGuard(variantUnknown, pskCfg, items); !strings.Contains(msg, "Wi-Fi package is unknown") {
		t.Fatalf("variantUnknown must fail closed for SAE, got %q", msg)
	}
	if msg := wifiSecurityGuard(variantUnknown, pskCfg, []configBatchItem{{Setting: "wireless.w0.encryption", NewValue: "owe"}}); !strings.Contains(msg, "Wi-Fi package is unknown") {
		t.Fatalf("variantUnknown must fail closed for OWE, got %q", msg)
	}
	if msg := wifiSecurityGuard(variantUnknown, pskCfg, []configBatchItem{{Setting: "wireless.w0.encryption", NewValue: "psk2"}}); msg != "" {
		t.Fatalf("variantUnknown psk2 unexpected error: %q", msg)
	}
	for _, v := range []hostapdVariant{variantMini, variantBasic, variantUnknown} {
		if msg := wifiSecurityGuard(v, pskCfg, []configBatchItem{{Setting: "wireless.w0.bss_transition", NewValue: "0"}}); !strings.Contains(msg, "bss_transition=0") {
			t.Fatalf("%s bss_transition=0 must be refused, got %q", v, msg)
		}
		if msg := wifiSecurityGuard(v, pskCfg, []configBatchItem{{Setting: "wireless.w0.bss_transition", Remove: true}}); msg != "" {
			t.Fatalf("%s bss_transition removal unexpected error: %q", v, msg)
		}
		if msg := wifiSecurityGuard(v, pskCfg, []configBatchItem{{Setting: "wireless.w0.ieee80211w", NewValue: "2"}}); msg == "" {
			t.Fatalf("%s ieee80211w=2 must be refused", v)
		}
	}
	for _, v := range []hostapdVariant{variantMini, variantBasic} {
		if msg := wifiSecurityGuard(v, pskCfg, items); !strings.Contains(msg, "full wpad package") {
			t.Fatalf("%s expected full wpad guard, got %q", v, msg)
		}
		if msg := wifiSecurityGuard(v, pskCfg, []configBatchItem{{Setting: "wireless.w0.encryption", NewValue: "owe"}}); !strings.Contains(msg, "full wpad package") {
			t.Fatalf("%s OWE expected full wpad guard, got %q", v, msg)
		}
		if msg := wifiSecurityGuard(v, pskCfg, []configBatchItem{{Setting: "wireless.w0.encryption", NewValue: "psk2"}}); msg != "" {
			t.Fatalf("%s psk2 unexpected error: %q", v, msg)
		}
	}
	// Switching from passwordless OWE/open to PSK/SAE without a key must be refused.
	oweNoKey := uciConfig{"wireless.w0.encryption": "owe"}
	if msg := wifiSecurityGuard(variantFull, oweNoKey, []configBatchItem{{Setting: "wireless.w0.encryption", NewValue: "psk2"}}); !strings.Contains(msg, "needs a passphrase") {
		t.Fatalf("owe -> psk2 with empty key expected passphrase refusal, got %q", msg)
	}
	// A passphrase written in the same batch (setup on a fresh AP) satisfies the guard, for that
	// section only.
	staged := map[string]string{"w0": "generated-pass"}
	if msg := wifiSecurityGuard(variantFull, oweNoKey, []configBatchItem{{Setting: "wireless.w0.encryption", NewValue: "psk2"}}, staged); msg != "" {
		t.Fatalf("open -> psk2 with a staged passphrase unexpected error: %q", msg)
	}
	other := map[string]string{"w1": "generated-pass"}
	if msg := wifiSecurityGuard(variantFull, oweNoKey, []configBatchItem{{Setting: "wireless.w0.encryption", NewValue: "psk2"}}, other); !strings.Contains(msg, "needs a passphrase") {
		t.Fatalf("a passphrase staged for another section must not count, got %q", msg)
	}
	oweWithKey := uciConfig{"wireless.w0.encryption": "owe", "wireless.w0.key": "secretpass"}
	if msg := wifiSecurityGuard(variantFull, oweWithKey, []configBatchItem{{Setting: "wireless.w0.encryption", NewValue: "psk2"}}); msg != "" {
		t.Fatalf("owe -> psk2 with key unexpected error: %q", msg)
	}

	cfg := uciConfig{
		"wireless.w0":            "wifi-iface",
		"wireless.w0.device":     "radio0",
		"wireless.w0.mode":       "ap",
		"wireless.w0.encryption": "psk2",
	}
	fields := applyWifiSecurityCapabilities(wirelessFields(cfg), cfg, wifiPackageInfo{Variant: variantBasic, Package: "wpad-basic-mbedtls"})
	for _, f := range fields {
		if f.Key == "wireless.w0.encryption" {
			for _, opt := range f.Options {
				if opt == "sae" || opt == "sae-mixed" || opt == "owe" {
					t.Fatalf("basic wpad must not expose %q in %v", opt, f.Options)
				}
			}
			if !strings.Contains(f.Help, "are hidden because") {
				t.Fatalf("expected hidden-options explanation in help: %q", f.Help)
			}
		}
	}
	// Preserve current value when the interface already uses sae-mixed.
	cfg["wireless.w0.encryption"] = "sae-mixed"
	fields = applyWifiSecurityCapabilities(wirelessFields(cfg), cfg, wifiPackageInfo{Variant: variantBasic, Package: "wpad-basic-mbedtls"})
	foundCurrent := false
	for _, f := range fields {
		if f.Key == "wireless.w0.encryption" {
			for _, opt := range f.Options {
				if opt == "sae-mixed" {
					foundCurrent = true
				}
			}
		}
	}
	if !foundCurrent {
		t.Fatal("expected current sae-mixed option to remain in choices")
	}
	cfg["wireless.w0.encryption"] = "psk2"
	fields = applyWifiSecurityCapabilities(wirelessFields(cfg), cfg, wifiPackageInfo{Variant: variantUnknown})
	for _, f := range fields {
		if f.Key == "wireless.w0.encryption" {
			for _, opt := range f.Options {
				if opt == "sae" || opt == "sae-mixed" || opt == "owe" {
					t.Fatalf("unknown wpad must not expose %q in %v", opt, f.Options)
				}
			}
		}
	}
	if caps := deviceWifiCapabilitiesFor(wifiPackageInfo{Variant: variantUnknown}, 0); caps.SupportsWPA3 || caps.SupportsOWE || caps.WpadReason == "" {
		t.Fatalf("unknown wpad capabilities must fail closed: %+v", caps)
	}
}

func TestAccessGuard(t *testing.T) {
	cfg := uciConfig{
		"network.lan": "interface", "network.wan": "interface", "network.guest": "interface",
		"firewall.z1": "zone", "firewall.z1.name": "wan", "firewall.z1.network": "wan guest",
	}
	item := func(key, val string, remove bool) []configBatchItem {
		return []configBatchItem{{Setting: key, NewValue: val, Remove: remove}}
	}
	cases := []struct {
		name  string
		items []configBatchItem
		bad   bool
	}{
		{"ssh on lan", item("dropbear.interface", "lan", false), false},
		{"ssh on wan", item("dropbear.interface", "wan", false), true},
		{"ssh on wan zone member", item("dropbear.interface", "guest", false), true},
		{"ssh on missing net", item("dropbear.interface", "nope", false), true},
		{"ssh interface removed", item("dropbear.interface", "", true), true},
		{"web local", item("uhttpd.listen_https", "192.168.1.1:443", false), false},
		{"web wildcard", item("uhttpd.listen_http", "0.0.0.0:80\n[::]:80", false), false},
		{"web public", item("uhttpd.listen_http", "8.8.8.8:80", false), true},
		{"password off", item("dropbear.password_auth", "off", false), false},
	}
	for _, c := range cases {
		msg := accessGuard(cfg, c.items)
		if (msg != "") != c.bad {
			t.Errorf("%s: got %q, bad=%v", c.name, msg, c.bad)
		}
	}
}

func TestAccessFieldsEditable(t *testing.T) {
	for key, want := range map[string]bool{
		"dropbear.password_auth": true, "dropbear.interface": true, "uhttpd.listen_https": true,
		"uhttpd.rfc1918_filter": true, "dropbear.port": false,
	} {
		f, ok := settingsField(key)
		if !ok || batchEditableField(f) != want {
			t.Errorf("%s editable=%v want %v (found %v)", key, batchEditableField(f), want, ok)
		}
	}
	f, _ := settingsField("uhttpd.listen_http")
	if f.Validate("192.168.1.1:80") != "" || f.Validate("host:80") == "" || f.Validate("1.1.1.1:0") == "" {
		t.Error("listen validator wrong")
	}
}

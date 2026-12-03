package main

import "testing"

func TestWifiNetworkKey(t *testing.T) {
	cfg := uciConfig{
		"wireless.a":              "wifi-iface",
		"wireless.a.ssid":         "Home",
		"wireless.a.encryption":   "psk2+ccmp",
		"wireless.a.key":          "hunter2hunter2",
		"wireless.b":              "wifi-iface",
		"wireless.b.ssid":         "Wpa3",
		"wireless.b.encryption":   "sae",
		"wireless.b.key":          "old-key-12345",
		"wireless.b.sae_password": "sae-key-12345",
		"wireless.c":              "wifi-iface",
		"wireless.c.ssid":         "Open",
		"wireless.c.encryption":   "none",
		"wireless.d":              "wifi-iface",
		"wireless.d.ssid":         "NoKey",
		"wireless.d.encryption":   "psk2",
		"wireless.radio0":         "wifi-device",
	}
	cases := []struct {
		section, key string
		ok, reason   bool
	}{
		{"a", "hunter2hunter2", true, false},
		{"b", "sae-key-12345", true, false},
		{"c", "", true, true},
		{"d", "", true, true},
		{"radio0", "", false, false},
		{"zz", "", false, false},
	}
	for _, c := range cases {
		_, _, key, reason, ok := wifiNetworkKey(cfg, c.section)
		if key != c.key || ok != c.ok || (reason != "") != c.reason {
			t.Errorf("%s: key=%q ok=%v reason=%q", c.section, key, ok, reason)
		}
	}
}

func TestRevealWifiKeyAdminOnly(t *testing.T) {
	if canDo(roleOperator, "reveal_wifi_key") || !canDo(roleAdmin, "reveal_wifi_key") {
		t.Fatal("reveal_wifi_key must be admin only")
	}
}

package main

import (
	"strings"
	"testing"
)

func guestPassCfg(extra map[string]string) uciConfig {
	cfg := uciConfig{
		"network.guest": "interface",
		"wireless.g1":   "wifi-iface", "wireless.g1.mode": "ap", "wireless.g1.network": "guest",
		"wireless.g1.ssid": "Guests", "wireless.g1.encryption": "sae-mixed", "wireless.g1.key": "x", "wireless.g1.ieee80211w": "1",
	}
	for k, v := range extra {
		cfg[k] = v
	}
	return cfg
}

func TestGuestPassPlansSwitch(t *testing.T) {
	t.Parallel()
	n := guestPassNetworks(guestPassCfg(nil), "dev-1", nil)
	if len(n) != 1 || !n[0].Available || n[0].Enabled {
		t.Fatalf("unexpected: %+v", n)
	}
	if n[0].File != "/etc/hostapd/om-guest.psk" || len(n[0].Changes) != 3 {
		t.Fatalf("file/changes: %+v", n[0])
	}
	for _, c := range n[0].Changes {
		if c.Option == "key" || c.Option == "ssid" {
			t.Fatalf("SSID or key must never change: %+v", c)
		}
	}
}

func TestGuestPassAlreadyEnabled(t *testing.T) {
	t.Parallel()
	n := guestPassNetworks(guestPassCfg(map[string]string{
		"wireless.g1.encryption": "psk2", "wireless.g1.ieee80211w": "0", "wireless.g1.wpa_psk_file": "/etc/hostapd/om-guest.psk"}), "dev-1", nil)
	if !n[0].Available || !n[0].Enabled || len(n[0].Changes) != 0 {
		t.Fatalf("unexpected: %+v", n[0])
	}
}

func TestGuestKeepWarnings(t *testing.T) {
	t.Parallel()
	cfg := guestPassCfg(map[string]string{
		"wireless.g1.encryption": "psk2", "wireless.g1.ieee80211w": "0", "wireless.g1.wpa_psk_file": "/etc/hostapd/om-guest.psk"})
	if got := guestKeepWarnings(cfg, "dev-1", nil, nil); len(got) != 1 || !strings.Contains(got[0], "sysupgrade keep list") {
		t.Fatalf("missing keep warning: %v", got)
	}
	if got := guestKeepWarnings(cfg, "dev-1", []string{"/etc/hostapd/om-guest.psk"}, nil); len(got) != 0 {
		t.Fatalf("kept file must not warn: %v", got)
	}
}

func TestGuestPassUnavailable(t *testing.T) {
	t.Parallel()
	cases := map[string]map[string]string{
		"open":     {"wireless.g1.encryption": "none"},
		"sae only": {"wireless.g1.encryption": "sae"},
		"no key":   {"wireless.g1.key": ""},
		"bad file": {"wireless.g1.wpa_psk_file": "/root/x"},
	}
	for name, extra := range cases {
		n := guestPassNetworks(guestPassCfg(extra), "dev-1", nil)
		if len(n) != 1 || n[0].Available || n[0].Reason == "" || len(n[0].Changes) != 0 {
			t.Errorf("%s: %+v", name, n)
		}
	}
}

func TestGuestPassFindsSharedLanGuestByDeviceID(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.om_guest_radio0":            "wifi-iface",
		"wireless.om_guest_radio0.mode":       "ap",
		"wireless.om_guest_radio0.network":    "lan",
		"wireless.om_guest_radio0.ssid":       "Guest-Wifi",
		"wireless.om_guest_radio0.encryption": "psk2",
		"wireless.om_guest_radio0.key":        "visitor-pass-123",
	}
	labels := map[string]bool{guestNetworkFactKey("dev-abc", "om_guest_radio0"): true}
	n := guestPassNetworks(cfg, "dev-abc", labels)
	if len(n) != 1 || n[0].SSID != "Guest-Wifi" || !n[0].Available {
		t.Fatalf("expected shared lan guest network to match by deviceID: %+v", n)
	}
}

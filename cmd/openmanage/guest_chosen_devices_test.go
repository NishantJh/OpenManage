package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// A new access point must never be offered another access point's guest network.
func TestNetworkProfileLeavesGuestNetworksOut(t *testing.T) {
	t.Parallel()
	cfg := mkCfg(map[string]string{
		"wireless.default_radio0": "wifi-iface", "wireless.default_radio0.ssid": "Home", "wireless.default_radio0.network": "lan",
		"wireless.om_guest_radio0": "wifi-iface", "wireless.om_guest_radio0.ssid": "Guest-Wifi", "wireless.om_guest_radio0.network": "lan",
		"wireless.wifinet2": "wifi-iface", "wireless.wifinet2.ssid": "Visitors", "wireless.wifinet2.network": "guest",
	})
	p, _ := deriveNetworkProfile([]uciConfig{cfg})
	if !slices.Equal(p.SSIDs, []string{"Home"}) {
		t.Fatalf("SSIDs = %v, want only Home", p.SSIDs)
	}
}

// Copying settings must not rename a target's network to a guest network.
func TestTemplateIgnoresGuestSections(t *testing.T) {
	t.Parallel()
	cfg := mkCfg(map[string]string{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "2g",
		"wireless.om_guest_radio0": "wifi-iface", "wireless.om_guest_radio0.ssid": "Guest-Wifi", "wireless.om_guest_radio0.device": "radio0",
	})
	if got := templateAPSections(cfg); len(got) != 0 {
		t.Fatalf("guest sections offered for copying: %+v", got)
	}
}

const twoRadioStatus = `{"radio0":{"up":true,"interfaces":[{"section":"om_guest_radio0","ifname":"phy0-ap2"}]},
"radio1":{"up":true,"interfaces":[{"section":"om_guest_radio1","ifname":"phy1-ap1"}]}}`

// Settings can read back correctly while hostapd never starts the new network.
func TestGuestNotDoneUntilBroadcasting(t *testing.T) {
	t.Parallel()
	radios := []guestRadioPlan{{Band: "2g", Radio: "radio0", Section: "om_guest_radio0"}, {Band: "5g", Radio: "radio1", Section: "om_guest_radio1"}}
	health := func(hostapd string) applyHealth {
		return parseApplyHealth("@@wireless\n" + twoRadioStatus + "\n@@hostapd\n" + hostapd)
	}
	one := health("== hostapd.phy0-ap2\n{\"status\":\"ENABLED\"}\n")
	if got := guestNotBroadcasting(one, "Guest-Wifi", radios); !strings.Contains(got, "5 GHz") || strings.Contains(got, "2.4") {
		t.Fatalf("reason = %q, want 5 GHz only", got)
	}
	both := health("== hostapd.phy0-ap2\n{\"status\":\"ENABLED\"}\n== hostapd.phy1-ap1\n{\"status\":\"DFS\"}\n")
	if got := guestNotBroadcasting(both, "Guest-Wifi", radios); got != "" {
		t.Fatalf("reason = %q, want none", got)
	}
	// AP with a DFS channel: only the radio's first network has a hostapd object during the check.
	cac := parseApplyHealth("@@wireless\n" + `{"radio0":{"up":true,"interfaces":[{"section":"om_guest_radio0","ifname":"phy0-ap2"}]},
"radio1":{"up":true,"interfaces":[{"section":"default_radio1","ifname":"phy1-ap0"},{"section":"om_guest_radio1","ifname":"phy1-ap1"}]}}` +
		"\n@@hostapd\n== hostapd.phy0-ap2\n{\"status\":\"ENABLED\"}\n== hostapd.phy1-ap0\n{\"status\":\"DFS\"}\n")
	if got := guestNotBroadcasting(cac, "Guest-Wifi", radios); got != "" {
		t.Fatalf("radar check read as failure: %q", got)
	}
}

func TestGuestStopIsSeen(t *testing.T) {
	t.Parallel()
	poll := "@@ hostapd.phy0-ap2\n{}\n@@ wifi\n" + twoRadioStatus
	on, ok := onAirSections(poll)
	if !ok || !slices.Equal(on, []string{"om_guest_radio0"}) {
		t.Fatalf("on air = %v, %v", on, ok)
	}
	if _, ok := onAirSections("@@ wifi\n"); ok {
		t.Fatal("no wireless status must mean unknown, not off")
	}
	cfg := mkCfg(map[string]string{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "2g",
		"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g",
		"wireless.om_guest_radio0": "wifi-iface", "wireless.om_guest_radio0.device": "radio0", "wireless.om_guest_radio0.ssid": "Guest-Wifi",
		"wireless.om_guest_radio1": "wifi-iface", "wireless.om_guest_radio1.device": "radio1", "wireless.om_guest_radio1.ssid": "Guest-Wifi",
		"wireless.main1": "wifi-iface", "wireless.main1.device": "radio1", "wireless.main1.ssid": "Home",
	})
	off := offAirNetworks(cfg, strings.Join(on, "\n")+"\nmain1", nil)
	if len(off) != 1 || off[0].Section != "om_guest_radio1" {
		t.Fatalf("off air = %+v", off)
	}
	if items := offAirItems(off); len(items) != 1 || !strings.HasPrefix(items[0].Title, "Guest-Wifi is not broadcasting") {
		t.Fatalf("items = %+v", items)
	}
	if off := offAirNetworks(cfg, "main1", map[string]bool{"Guest-Wifi": true}); len(off) != 0 {
		t.Fatalf("a scheduled network is meant to go off: %+v", off)
	}
}

func TestSilentRadioIsOneCard(t *testing.T) {
	t.Parallel()
	cfg := mkCfg(map[string]string{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "5g",
		"wireless.a": "wifi-iface", "wireless.a.device": "radio0", "wireless.a.ssid": "Home",
		"wireless.b": "wifi-iface", "wireless.b.device": "radio0", "wireless.b.ssid": "Guests",
	})
	items := offAirItems(offAirNetworks(cfg, "", nil))
	if len(items) != 1 || !strings.HasPrefix(items[0].Title, "5 GHz Wi-Fi is not broadcasting") {
		t.Fatalf("items = %+v", items)
	}
}

func TestRadarWaitIsNotAFault(t *testing.T) {
	t.Parallel()
	poll := "##radar\nphy1-ap0\n##usteer\n@@ hostapd.phy1-ap0\n{}\n@@ wifi\n" +
		`{"radio1":{"interfaces":[{"section":"a","ifname":"phy1-ap0"},{"section":"b","ifname":"phy1-ap1"}]}}`
	radar := strings.Join(radarSections(poll), "\n")
	if radar != "a\nb" {
		t.Fatalf("radar sections = %q", radar)
	}
	now := time.Now()
	if got := waitingSections(radar, now.Add(-time.Minute).Format(time.RFC3339), now); got != radar {
		t.Fatalf("a short wait must be quiet, got %q", got)
	}
	if got := waitingSections(radar, now.Add(-20*time.Minute).Format(time.RFC3339), now); got != "" {
		t.Fatalf("a wait that never ends is a fault, got %q", got)
	}
}

func TestUnmatchableNamesAreUnknown(t *testing.T) {
	t.Parallel()
	cfg := mkCfg(map[string]string{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "2g",
		"wireless.@wifi-iface[0]": "wifi-iface", "wireless.@wifi-iface[0].device": "radio0", "wireless.@wifi-iface[0].ssid": "Home",
	})
	if off := offAirNetworks(cfg, "", nil); len(off) != 0 {
		t.Fatalf("anonymous section flagged: %+v", off)
	}
	if _, ok := onAirSections("@@ wifi\n" + `{"radio0":{"interfaces":[{"ifname":"phy0-ap0"}]}}`); ok {
		t.Fatal("a status without section names must mean unknown")
	}
}

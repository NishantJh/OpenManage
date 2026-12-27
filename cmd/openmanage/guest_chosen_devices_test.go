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

const repairPoll = "@@ hostapd.phy0-ap0\n{\"clients\":{}}\n@@ hostapd.phy1-ap0\n{\"clients\":{\"aa:bb:cc:dd:ee:ff\":{\"assoc\":true}}}\n@@ wifi\n" +
	`{"radio0":{"interfaces":[{"section":"a","ifname":"phy0-ap0"}]},"radio1":{"interfaces":[{"section":"b","ifname":"phy1-ap0"}]}}`

func TestRepairKnowsWhoIsConnected(t *testing.T) {
	t.Parallel()
	if macs, known := radioClients(repairPoll, "radio0"); !known || len(macs) != 0 {
		t.Fatalf("radio0 = %v %v, want empty", macs, known)
	}
	if macs, known := radioClients(repairPoll, "radio1"); !known || len(macs) != 1 {
		t.Fatalf("radio1 = %v %v, want one", macs, known)
	}
	both := strings.Replace(repairPoll, `{"clients":{}}`, `{"clients":{"aa:bb:cc:dd:ee:ff":{"assoc":true}}}`, 1)
	if macs, _ := radioClients(both, "radio1"); len(macs) != 1 {
		t.Fatalf("a phone listed on both radios must count on each: %v", macs)
	}
	broken := strings.Replace(repairPoll, `{"clients":{}}`, "timed out", 1)
	if _, known := radioClients(broken, "radio0"); known {
		t.Fatal("an unreadable client list must not count as nobody")
	}
	if _, known := radioClients("", "radio0"); known {
		t.Fatal("no answer must not count as nobody")
	}
	cfg := mkCfg(map[string]string{"wireless.m": "wifi-iface", "wireless.m.device": "radio0", "wireless.m.mode": "mesh"})
	if !radioHasLink(cfg, "radio0") || radioHasLink(cfg, "radio1") {
		t.Fatal("a mesh link must block the automatic restart")
	}
}

func TestRepairWaitsForASecondPollAndResets(t *testing.T) {
	t.Parallel()
	var r repairTries
	if got := r.observe("d", []string{"radio1"}); len(got) != 0 {
		t.Fatalf("first sight acted: %v", got)
	}
	if got := r.observe("d", []string{"radio1"}); len(got) != 1 {
		t.Fatalf("second sight = %v", got)
	}
	r.add("d|radio1")
	r.add("d|radio1")
	if r.count("d|radio1") < repairMaxTries {
		t.Fatal("tries not counted")
	}
	r.observe("d", nil)
	if r.count("d|radio1") != 0 {
		t.Fatal("a healthy radio must reset the tries")
	}
}

func TestHealthCheckReportsSilentWifi(t *testing.T) {
	t.Parallel()
	cfg := mkCfg(map[string]string{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "2g",
		"wireless.a": "wifi-iface", "wireless.a.device": "radio0", "wireless.a.mode": "ap", "wireless.a.ssid": "Hall",
	})
	up := "@@ hostapd.phy0-ap0\n{}\n@@ wifi\n" + `{"radio0":{"interfaces":[{"section":"a","ifname":"phy0-ap0"}]}}`
	if row, ok := wifiHealthRow(cfg, up, true, nil); !ok || row.Status != "ok" {
		t.Fatalf("on air = %+v %v", row, ok)
	}
	down := strings.Replace(up, "@@ hostapd.phy0-ap0\n{}\n", "", 1)
	if row, _ := wifiHealthRow(cfg, down, true, nil); row.Status != "error" || !strings.Contains(row.Error, "Not broadcasting") {
		t.Fatalf("off air = %+v", row)
	}
	if row, _ := wifiHealthRow(cfg, "", false, nil); !strings.Contains(row.Error, "Could not check") {
		t.Fatalf("unread = %+v", row)
	}
	if _, ok := wifiHealthRow(mkCfg(map[string]string{}), up, true, nil); ok {
		t.Fatal("a device without Wi-Fi gets no row")
	}
}

func TestRepairSilentRadioAtOnce(t *testing.T) {
	t.Parallel()
	off := []offAir{{Radio: "radio1"}, {Radio: "radio1", Section: "a"}, {Radio: "radio0", Section: "b"}}
	if got := repairCandidates(off, nil); len(got) != 1 || got[0] != "radio1" {
		t.Fatalf("first sight = %v, want only the silent radio", got)
	}
	if got := repairCandidates(off, []string{"radio1", "radio0"}); len(got) != 2 {
		t.Fatalf("second sight = %v", got)
	}
}

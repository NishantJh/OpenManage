package main

import (
	"strings"
	"testing"
)

const healthUp = "@@dnsmasq\n" + `{"dnsmasq":{"instances":{"cfg01411c":{"running":true,"pid":1234}}}}` + "\n" +
	"@@wireless\n" + `{"radio0":{"up":true,"interfaces":[]},"radio1":{"up":true,"interfaces":[]}}` + "\n"

func TestApplyHealthCompare(t *testing.T) {
	before := parseApplyHealth(healthUp)
	if !before.DnsmasqRunning || !before.RadiosUp["radio0"] {
		t.Fatalf("parse: %+v", before)
	}
	dnsDown := parseApplyHealth(strings.Replace(healthUp, `"running":true`, `"running":false`, 1))
	if msg := before.compare(dnsDown, true, true); !strings.Contains(msg, "dnsmasq") {
		t.Fatalf("dnsmasq stop not seen: %q", msg)
	}
	if msg := before.compare(dnsDown, false, true); msg != "" {
		t.Fatalf("dhcp not watched but blamed: %q", msg)
	}
	radioDown := parseApplyHealth(strings.Replace(healthUp, `"radio1":{"up":true`, `"radio1":{"up":false`, 1))
	if msg := before.compare(radioDown, true, true); !strings.Contains(msg, "radio1") {
		t.Fatalf("radio down not seen: %q", msg)
	}
	if msg := before.compare(parseApplyHealth(healthUp), true, true); msg != "" {
		t.Fatalf("healthy flagged: %q", msg)
	}
	// Already down before the change: not blamed on it.
	if msg := radioDown.compare(radioDown, true, true); msg != "" {
		t.Fatalf("pre-existing outage blamed: %q", msg)
	}
	// Unreadable state judges nothing.
	if msg := parseApplyHealth("").compare(radioDown, true, true); msg != "" {
		t.Fatalf("unknown before state judged: %q", msg)
	}
	// #786: radio reports up, but hostapd BSS failed to reach ENABLED.
	hapUp := parseApplyHealth(healthUp + "@@hostapd\nhostapd.phy0-ap0 ENABLED\nhostapd.phy1-ap0 ENABLED\n")
	hapFail := parseApplyHealth(healthUp + "@@hostapd\nhostapd.phy0-ap0 ENABLED\nhostapd.phy1-ap0 UNINITIALIZED\n")
	if msg := hapUp.compare(hapFail, false, true); !strings.Contains(msg, "ENABLED") || !strings.Contains(msg, "hostapd.phy1-ap0") {
		t.Fatalf("hostapd BSS non-ENABLED not caught: %q", msg)
	}
	hapDropped := parseApplyHealth(healthUp + "@@hostapd\n")
	if msg := hapUp.compare(hapDropped, false, true); !strings.Contains(msg, "ENABLED") {
		t.Fatalf("missing hostapd BSS not caught: %q", msg)
	}
	if msg := hapUp.compare(hapUp, false, true); msg != "" {
		t.Fatalf("healthy hostapd flagged: %q", msg)
	}
}

func TestHealthWatches(t *testing.T) {
	if d, w := healthWatches([]string{"system"}); d || w {
		t.Fatal("system change must not watch services")
	}
	if d, w := healthWatches([]string{"dhcp"}); !d || w {
		t.Fatal("dhcp watches dnsmasq only")
	}
	if d, w := healthWatches([]string{"wireless"}); d || !w {
		t.Fatal("wireless watches radios only")
	}
	if d, w := healthWatches(nil); !d || !w {
		t.Fatal("unknown watches all")
	}
}

const channelInfo = `@@wireless
{"radio0":{"up":true,"interfaces":[{"ifname":"phy0-ap0"}]},"radio1":{"up":true,"interfaces":[{"ifname":"phy1-ap0"}]}}
@@if phy0-ap0
	wiphy 0
@@if phy1-ap0
	wiphy 1
@@phy phy0
		* 2412.0 MHz [1] (20.0 dBm)
		* 2462.0 MHz [11] (20.0 dBm)
		* 2467.0 MHz [12] (disabled)
@@phy phy1
		* 5180.0 MHz [36] (23.0 dBm)
		* 5260.0 MHz [52] (23.0 dBm) (radar detection)
		* 5700.0 MHz [140] (disabled)
`

func healthRadioCfg() uciConfig {
	return uciConfig{"wireless.radio0": "wifi-device", "wireless.radio0.band": "2g", "wireless.radio1": "wifi-device", "wireless.radio1.band": "5g"}
}

func TestRadioChannelListGuard(t *testing.T) {
	item := func(radio, ch string) []configBatchItem {
		return []configBatchItem{{Setting: "wireless." + radio + ".channel", NewValue: ch}}
	}
	if msg := radioChannelListGuard(healthRadioCfg(), item("radio0", "11"), channelInfo); msg != "" {
		t.Fatalf("allowed channel refused: %q", msg)
	}
	if msg := radioChannelListGuard(healthRadioCfg(), item("radio0", "12"), channelInfo); msg == "" {
		t.Fatal("country-disabled channel accepted")
	}
	if msg := radioChannelListGuard(healthRadioCfg(), item("radio1", "140"), channelInfo); msg == "" {
		t.Fatal("disabled 5 GHz channel accepted")
	}
	if msg := radioChannelListGuard(healthRadioCfg(), item("radio1", "36"), ""); !strings.Contains(msg, "could not read") {
		t.Fatalf("unreadable list must fail closed: %q", msg)
	}
	if msg := radioChannelListGuard(healthRadioCfg(), item("radio1", "auto"), ""); msg != "" {
		t.Fatalf("auto needs no list: %q", msg)
	}
	both := append(item("radio0", "12"), configBatchItem{Setting: "wireless.radio0.country", NewValue: "JP"})
	if msg := radioChannelListGuard(healthRadioCfg(), both, channelInfo); msg != "" {
		t.Fatalf("country change judged against the old list: %q", msg)
	}
}

func TestDFSChannelGuard(t *testing.T) {
	item := func(radio, ch string) []configBatchItem {
		return []configBatchItem{{Setting: "wireless." + radio + ".channel", NewValue: ch}}
	}
	if dfsChannelGuard(healthRadioCfg(), item("radio1", "100")) == "" {
		t.Fatal("DFS accepted")
	}
	for _, ok := range []string{"36", "149", "165", "auto"} {
		if msg := dfsChannelGuard(healthRadioCfg(), item("radio1", ok)); msg != "" {
			t.Fatalf("%s refused: %s", ok, msg)
		}
	}
	if dfsChannelGuard(healthRadioCfg(), item("radio0", "6")) != "" {
		t.Fatal("2.4 GHz channel 6 is not DFS")
	}
}

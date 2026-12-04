package main

import (
	"strings"
	"testing"
)

const healthUp = "@@dnsmasq\n" + `{"dnsmasq":{"instances":{"cfg01411c":{"running":true,"pid":1234}}}}` + "\n" +
	"@@wireless\n" + `{"radio0":{"up":true,"interfaces":[]},"radio1":{"up":true,"interfaces":[]}}` + "\n"

func TestApplyHealthCompare(t *testing.T) {
	t.Parallel()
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
}

func TestHealthWatches(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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

const dfsChannelInfo = `@@wireless
{"radio1":{"up":true,"interfaces":[{"ifname":"phy1-ap0"}]}}
@@if phy1-ap0
	wiphy 1
@@clients phy1-ap0
3
@@phy phy1
		* 5180.0 MHz [36] (23.0 dBm)
		* 5260.0 MHz [52] (23.0 dBm) (radar detection)
		* 5500.0 MHz [100] (23.0 dBm) (radar detection)
		* 5580.0 MHz [116] (23.0 dBm) (radar detection)
		* 5600.0 MHz [120] (23.0 dBm) (radar detection)
		* 5640.0 MHz [128] (23.0 dBm) (radar detection)
		* 5745.0 MHz [149] (23.0 dBm)
@@dfs phy1
		* 5260.0 MHz [52]
DFS state: unavailable
		* 5500.0 MHz [100]
DFS state: usable
		* 5580.0 MHz [116]
DFS state: usable
		* 5600.0 MHz [120]
DFS state: usable
		* 5640.0 MHz [128]
DFS state: usable
@@reg
global
country DE: DFS-ETSI
phy#1
country DE: DFS-ETSI
`

func TestDFSChannelGuard(t *testing.T) {
	t.Parallel()
	item := func(radio, ch string) []configBatchItem {
		return []configBatchItem{{Setting: "wireless." + radio + ".channel", NewValue: ch}}
	}
	cfg := healthRadioCfg()
	cfg["wireless.radio1.htmode"] = "VHT20"
	on := dfsGuard{Unlocked: true, AllowDFS: true, ChannelList: dfsChannelInfo}
	cases := []struct {
		name    string
		cfg     uciConfig
		items   []configBatchItem
		guard   dfsGuard
		refused bool
		reason  string
	}{
		{"locked", cfg, item("radio1", "100"), dfsGuard{}, true, ""},
		{"unlocked switch off", cfg, item("radio1", "100"), dfsGuard{Unlocked: true}, true, "turn on DFS"},
		{"on usable", cfg, item("radio1", "100"), on, false, ""},
		{"on unavailable", cfg, item("radio1", "52"), on, true, "unavailable"},
		{"on weather", cfg, item("radio1", "120"), on, true, "weather"},
		{"on unreadable", cfg, item("radio1", "100"), dfsGuard{Unlocked: true, AllowDFS: true}, true, "could not read"},
		{"on not allowed", cfg, item("radio1", "60"), on, true, "not allowed"},
		{"on non-DFS", cfg, item("radio1", "36"), on, false, ""},
		{"2.4 GHz never DFS", cfg, item("radio0", "6"), on, false, ""},
	}
	for _, c := range cases {
		msg := dfsChannelGuard(c.cfg, c.items, c.guard)
		if (msg != "") != c.refused {
			t.Errorf("%s: refused=%v, msg=%q", c.name, msg != "", msg)
			continue
		}
		if c.reason != "" && !strings.Contains(msg, c.reason) {
			t.Errorf("%s: msg %q does not mention %q", c.name, msg, c.reason)
		}
	}
	// The locked message is exactly the one shipped before the gate existed.
	want := "channel 100 needs radar checking (DFS), which keeps the radio off for about a minute; pick a channel from 36 to 48 or 149 to 165"
	if got := dfsChannelGuard(cfg, item("radio1", "100"), dfsGuard{}); got != want {
		t.Fatalf("locked message changed:\n got %q\nwant %q", got, want)
	}
}

func TestDFSChannelGuardWidthOverWeather(t *testing.T) {
	t.Parallel()
	item := []configBatchItem{{Setting: "wireless.radio1.channel", NewValue: "116"}}
	on := dfsGuard{Unlocked: true, AllowDFS: true, ChannelList: dfsChannelInfo}
	for _, htmode := range []string{"VHT80", "HE160"} {
		cfg := healthRadioCfg()
		cfg["wireless.radio1.htmode"] = htmode
		if msg := dfsChannelGuard(cfg, item, on); msg == "" {
			t.Fatalf("%s over a weather channel accepted", htmode)
		}
	}
	// The same channel at 20 MHz does not overlap 120-128.
	cfg := healthRadioCfg()
	cfg["wireless.radio1.htmode"] = "VHT20"
	if msg := dfsChannelGuard(cfg, item, on); msg != "" {
		t.Fatalf("20 MHz channel 116 refused: %s", msg)
	}
}

func TestDFSPreviewNote(t *testing.T) {
	t.Parallel()
	item := configBatchItem{Setting: "wireless.radio1.channel", NewValue: "100"}
	note := dfsPreviewNote(healthRadioCfg(), item, parseACScan(dfsChannelInfo))
	for _, want := range []string{"radio1", "about 1 minute", "3 connected devices"} {
		if !strings.Contains(note, want) {
			t.Fatalf("note %q does not mention %q", note, want)
		}
	}
	// No client count read: no invented number.
	unknown := parseACScan(strings.Split(dfsChannelInfo, "@@clients")[0])
	note = dfsPreviewNote(healthRadioCfg(), item, unknown)
	if !strings.Contains(note, "the connected devices will drop") || strings.Contains(note, "0 connected") {
		t.Fatalf("unknown count guessed: %q", note)
	}
}

// A change that deletes a Wi-Fi interface expects its hostapd object to vanish; without
// that expectation (or when it is only disabled, not gone) the check still fails.
func TestApplyHealthRemovedWifiIface(t *testing.T) {
	t.Parallel()
	const wl = "@@hostapd\n== hostapd.wlan0\n{\"status\":\"ENABLED\"}\n== hostapd.wlan0-1\n{\"status\":\"ENABLED\"}\n"
	const gone = "@@hostapd\n== hostapd.wlan0\n{\"status\":\"ENABLED\"}\n"
	const disabled = "@@hostapd\n== hostapd.wlan0\n{\"status\":\"ENABLED\"}\n== hostapd.wlan0-1\n{\"status\":\"DISABLED\"}\n"
	before, afterGone, afterDisabled := parseApplyHealth(wl), parseApplyHealth(gone), parseApplyHealth(disabled)
	if msg := before.compare(afterGone, false, true); !strings.Contains(msg, "wlan0-1") {
		t.Fatalf("vanished iface without removal expected must fail: %q", msg)
	}
	before.RemovalExpected = true
	if msg := before.compare(afterGone, false, true); msg != "" {
		t.Fatalf("removed iface blamed: %q", msg)
	}
	if msg := before.compare(afterDisabled, false, true); !strings.Contains(msg, "wlan0-1") {
		t.Fatalf("disabled iface must still fail: %q", msg)
	}
}

// Undo of an added om_dnsmasq section stops dnsmasq on purpose; without that expectation a
// stop is still a failure (lab 2026-12-04, V10 undo).
func TestApplyHealthDnsmasqRemovalExpected(t *testing.T) {
	t.Parallel()
	const up = "@@dnsmasq\n{\"dnsmasq\":{\"instances\":{\"i\":{\"running\":true}}}}\n"
	const down = "@@dnsmasq\n{}\n"
	before, after := parseApplyHealth(up), parseApplyHealth(down)
	if !before.DnsmasqKnown || !before.DnsmasqRunning || !after.DnsmasqKnown || after.DnsmasqRunning {
		t.Fatalf("fixture not parsed as up then down: %+v %+v", before, after)
	}
	if msg := before.compare(after, true, false); !strings.Contains(msg, "dnsmasq") {
		t.Fatalf("stop without a removal must fail: %q", msg)
	}
	before.DnsmasqRemovalExpected = true
	if msg := before.compare(after, true, false); msg != "" {
		t.Fatalf("expected removal blamed: %q", msg)
	}
}

// Another dnsmasq section left behind keeps the health watch on; only deleting every
// dnsmasq section expects dnsmasq to stop.
func TestAllDnsmasqDeleted(t *testing.T) {
	t.Parallel()
	only := uciConfig{"dhcp.om_dnsmasq": "dnsmasq", "dhcp.lan": "dhcp"}
	both := uciConfig{"dhcp.om_dnsmasq": "dnsmasq", "dhcp.cfg01": "dnsmasq"}
	del := map[string]bool{"om_dnsmasq": true}
	if !allDnsmasqDeleted(only, del) {
		t.Fatal("undo of the only dnsmasq section must expect a stop")
	}
	if allDnsmasqDeleted(both, del) {
		t.Fatal("a remaining dnsmasq section must keep the watch on")
	}
	if allDnsmasqDeleted(uciConfig{"dhcp.lan": "dhcp"}, del) {
		t.Fatal("no dnsmasq section: nothing to expect")
	}
}

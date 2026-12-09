package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const freshAX23 = `package system
config system
	option hostname 'OpenWrt'
	option timezone 'UTC'
package network
config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'
package dhcp
config dhcp 'lan'
	option interface 'lan'
package wireless
config wifi-device 'radio0'
	option type 'mac80211'
	option band '2g'
	option disabled '1'
config wifi-iface 'default_radio0'
	option device 'radio0'
	option mode 'ap'
	option ssid 'OpenWrt'
	option encryption 'none'
	option disabled '1'
config wifi-device 'radio1'
	option type 'mac80211'
	option band '5g'
	option disabled '1'
config wifi-iface 'default_radio1'
	option device 'radio1'
	option mode 'ap'
	option ssid 'OpenWrt'
	option encryption 'none'
	option disabled '1'
`

func planValue(p setupPlan, key string) (string, bool) {
	for _, it := range p.Items {
		if it.Key == key {
			return it.After, true
		}
	}
	return "", false
}

func apAnswers() setupAnswers {
	return setupAnswers{Country: "GB", SSID: "Home", Name: "Hall", Address: "192.168.1.20", GatewayDNS: "192.168.1.1", FullWpad: true, UplinkChecked: true}
}

func TestFreshAX23GetsFullAPPlan(t *testing.T) {
	t.Parallel()
	p := buildSetupPlan(setupRoleAP, mustCfg(t, freshAX23), 0, apAnswers())
	if p.Mode != setupFresh {
		t.Fatalf("mode = %s", p.Mode)
	}
	want := map[string]string{
		"wireless.radio0.country":            "GB",
		"wireless.radio0.channel":            "1",
		"wireless.radio0.htmode":             "HT20",
		"wireless.radio1.channel":            "36",
		"wireless.radio1.htmode":             "VHT80",
		"wireless.default_radio0.ssid":       "Home",
		"wireless.default_radio0.encryption": "psk2+ccmp",
		"wireless.default_radio0.disabled":   "0",
		"wireless.default_radio0.ieee80211k": "1",
		"wireless.default_radio0.ieee80211r": "0",
		"dhcp.lan.ignore":                    "1",
		"dhcp.lan.ra":                        "disabled",
		"dhcp.lan.dhcpv6":                    "disabled",
		"dhcp.lan.ndp":                       "disabled",
		"network.lan.ipaddr":                 "192.168.1.20",
		"network.lan.gateway":                "192.168.1.1",
		"network.lan.dns":                    "192.168.1.1",
		"system.@system[0].hostname":         "Hall",
	}
	for k, v := range want {
		if got, ok := planValue(p, k); !ok || got != v {
			t.Errorf("%s = %q (present %v), want %q", k, got, ok, v)
		}
	}
	if len(p.Needs) != 0 || len(p.Blocked) != 0 {
		t.Errorf("needs %v blocked %v", p.Needs, p.Blocked)
	}
}

func TestAdoptModeKeepsExistingNetworks(t *testing.T) {
	t.Parallel()
	cfg := mustCfg(t, strings.Replace(strings.ReplaceAll(freshAX23, "'OpenWrt'\n\toption encryption 'none'\n\toption disabled '1'", "'Mine'\n\toption encryption 'sae'"), "option hostname 'OpenWrt'", "option hostname 'Old'", 1))
	p := buildSetupPlan(setupRoleAP, cfg, 0, apAnswers())
	if p.Mode != setupAdopt {
		t.Fatalf("mode = %s", p.Mode)
	}
	if _, ok := planValue(p, "wireless.default_radio0.ssid"); ok {
		t.Error("adopt mode must not rewrite an existing SSID")
	}
	if _, ok := planValue(p, "wireless.default_radio0.encryption"); ok {
		t.Error("adopt mode must not rewrite existing security")
	}
}

func TestUserPackagesOrChangedLANMeanAdopt(t *testing.T) {
	t.Parallel()
	cfg := mustCfg(t, freshAX23)
	if !isFreshDevice(cfg, 0) || isFreshDevice(cfg, 1) {
		t.Error("user-installed packages must end the fresh fingerprint")
	}
	cfg["network.lan.ipaddr"] = "192.168.1.1/24"
	if !isFreshDevice(cfg, 0) {
		t.Error("25.12 CIDR list address must still read fresh")
	}
	if a, m := lanAddress(cfg); a != "192.168.1.1" || m != "255.255.255.0" {
		t.Errorf("lanAddress = %s %s", a, m)
	}
	cfg["network.lan.ipaddr"] = "10.9.0.1"
	if !isFreshDevice(cfg, 0) {
		t.Error("prepare-helper moved LAN must still read fresh")
	}
	delete(cfg, "network.lan.ipaddr")
	if isFreshDevice(cfg, 0) {
		t.Error("no LAN address is never fresh")
	}
}

func TestNoFullWpadSkipsRoamingWithANote(t *testing.T) {
	t.Parallel()
	in := apAnswers()
	in.FullWpad = false
	p := buildSetupPlan(setupRoleAP, mustCfg(t, freshAX23), 0, in)
	if _, ok := planValue(p, "wireless.default_radio0.ieee80211k"); ok {
		t.Error("11k planned without a full wpad")
	}
	if len(p.Notes) == 0 || !strings.Contains(p.Notes[0], "wpad") {
		t.Errorf("notes = %v", p.Notes)
	}
}

func TestMissingBandIsSkippedNotGuessed(t *testing.T) {
	t.Parallel()
	cfg := mustCfg(t, strings.Replace(freshAX23, "\toption band '5g'\n", "", 1))
	p := buildSetupPlan(setupRoleAP, cfg, 0, apAnswers())
	if _, ok := planValue(p, "wireless.radio1.channel"); ok {
		t.Error("a channel was planned for a radio with no known band")
	}
	found := false
	for _, s := range p.Skipped {
		found = found || strings.Contains(s.Label, "radio1")
	}
	if !found {
		t.Errorf("skipped = %v", p.Skipped)
	}
}

func TestSecondAPNearUses40MHz(t *testing.T) {
	t.Parallel()
	in := apAnswers()
	in.SecondAPNear = true
	p := buildSetupPlan(setupRoleAP, mustCfg(t, freshAX23), 0, in)
	if got, _ := planValue(p, "wireless.radio1.htmode"); got != "VHT40" {
		t.Errorf("htmode = %q", got)
	}
}

func TestMissingAnswersAreListedNotGuessed(t *testing.T) {
	t.Parallel()
	p := buildSetupPlan(setupRoleAP, mustCfg(t, freshAX23), 0, setupAnswers{FullWpad: true})
	got := strings.Join(p.Needs, ",")
	for _, n := range []string{"country", "ssid", "name", "address", "router"} {
		if !strings.Contains(got, n) {
			t.Errorf("needs %q missing in %q", n, got)
		}
	}
}

func TestUplinkInWANBlocks(t *testing.T) {
	t.Parallel()
	in := apAnswers()
	in.UplinkInWAN = true
	p := buildSetupPlan(setupRoleAP, mustCfg(t, freshAX23), 0, in)
	if len(p.Blocked) == 0 {
		t.Error("an AP cabled into its WAN port must be blocked")
	}
}

// No secret reaches a plan: the answers have no password field, key items carry a note, and a
// secret already in the stored config is never copied into Before or After.
func TestNoSecretReachesAPlan(t *testing.T) {
	t.Parallel()
	cfg := mustCfg(t, freshAX23+"\n")
	cfg["wireless.default_radio0.key"] = "stored-passphrase-1234"
	cfg["network.wan.password"] = "stored-pppoe-secret"
	for _, role := range []string{setupRoleAP, setupRoleRouter} {
		in := apAnswers()
		in.WANType, in.WANUsername = "pppoe", "user@isp"
		raw, err := json.Marshal(buildSetupPlan(role, cfg, 0, in))
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"stored-passphrase-1234", "stored-pppoe-secret"} {
			if strings.Contains(string(raw), secret) {
				t.Errorf("%s plan leaks %q", role, secret)
			}
		}
	}
	p := buildSetupPlan(setupRoleAP, cfg, 0, apAnswers())
	sealed := 0
	for _, it := range p.Items {
		if it.Sealed {
			sealed++
			if it.After != setupSealedNote || it.Before != "" {
				t.Errorf("sealed item %s shows a value", it.Key)
			}
		}
	}
	if sealed == 0 {
		t.Error("expected sealed password items")
	}
}

func TestRouterPlan(t *testing.T) {
	t.Parallel()
	in := setupAnswers{Name: "Router", Address: "192.168.1.1", WANType: "pppoe", WANUsername: "u@isp", CPUCores: 4, SQMChosen: true, LANNetmask: "255.255.255.0", DHCPStart: "100", DHCPLimit: "150"}
	p := buildSetupPlan(setupRoleRouter, mustCfg(t, freshAX23), 0, in)
	for k, v := range map[string]string{
		"network.wan.proto":                     "pppoe",
		"network.wan.username":                  "u@isp",
		"network.globals.packet_steering":       "1",
		"firewall.@defaults[0].flow_offloading": "0",
		"dhcp.lan.start":                        "100",
	} {
		if got, ok := planValue(p, k); !ok || got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	in.SQMChosen = false
	p = buildSetupPlan(setupRoleRouter, mustCfg(t, freshAX23), 0, in)
	if got, _ := planValue(p, "firewall.@defaults[0].flow_offloading"); got != "1" {
		t.Errorf("offloading without SQM = %q", got)
	}
}

func TestUnknownRoleIsBlocked(t *testing.T) {
	t.Parallel()
	if p := buildSetupPlan("switch", mustCfg(t, freshAX23), 0, setupAnswers{}); len(p.Blocked) == 0 {
		t.Error("unknown role should block")
	}
}

func TestTwoAPsDisagreeingAreReported(t *testing.T) {
	t.Parallel()
	a := mustCfg(t, strings.Replace(freshAX23, "disabled '1'\n", "disabled '0'\n", -1))
	b := mustCfg(t, strings.Replace(freshAX23, "disabled '1'\n", "disabled '0'\n", -1))
	for _, c := range []uciConfig{a, b} {
		c["wireless.default_radio0.ssid"] = "Home"
		c["wireless.default_radio0.encryption"] = "psk2+ccmp"
		c["wireless.radio0.country"] = "GB"
	}
	b["wireless.default_radio0.encryption"] = "sae-mixed"
	b["wireless.radio0.country"] = "DE"
	p, conflicts := deriveNetworkProfile([]uciConfig{a, b})
	if len(conflicts) != 2 {
		t.Fatalf("conflicts = %v", conflicts)
	}
	if p.Country != "DE" && p.Country != "GB" || len(p.SSIDs) == 0 {
		t.Errorf("profile = %+v", p)
	}
	_, none := deriveNetworkProfile([]uciConfig{a, a})
	if len(none) != 0 {
		t.Errorf("agreeing devices gave %v", none)
	}
}

// An AP adopted in follow mode takes its address by DHCP: setup must neither ask for an address
// nor plan a static one.
func TestFollowModeAPSkipsAddress(t *testing.T) {
	t.Parallel()
	cfg := strings.Replace(freshAX23, "option proto 'static'\n\toption ipaddr '192.168.1.1'\n\toption netmask '255.255.255.0'", "option proto 'dhcp'", 1)
	in := apAnswers()
	in.Address, in.GatewayDNS = "", ""
	p := buildSetupPlan(setupRoleAP, mustCfg(t, cfg), 0, in)
	if len(p.Needs) != 0 {
		t.Fatalf("needs = %v", p.Needs)
	}
	for _, k := range []string{"network.lan.ipaddr", "network.lan.gateway", "network.lan.dns"} {
		if _, ok := planValue(p, k); ok {
			t.Errorf("%s must not be planned in follow mode", k)
		}
	}
	if _, ok := planValue(p, "dhcp.lan.ignore"); !ok {
		t.Error("DHCP-off still planned")
	}
}

func TestSetupKeepsWiFi6Mode(t *testing.T) {
	t.Parallel()
	cfg := strings.NewReplacer(
		"option band '2g'", "option band '2g'\n\toption htmode 'HE20'",
		"option band '5g'", "option band '5g'\n\toption htmode 'HE80'",
	).Replace(freshAX23)
	p := buildSetupPlan(setupRoleAP, mustCfg(t, cfg), 0, apAnswers())
	// Already HE20 / HE80: nothing to change, and never a drop to HT/VHT.
	for _, k := range []string{"wireless.radio0.htmode", "wireless.radio1.htmode"} {
		if got, ok := planValue(p, k); ok {
			t.Errorf("%s = %q, want unchanged", k, got)
		}
	}
	in := apAnswers()
	in.SecondAPNear = true
	p = buildSetupPlan(setupRoleAP, mustCfg(t, cfg), 0, in)
	if got, _ := planValue(p, "wireless.radio1.htmode"); got != "HE40" {
		t.Errorf("second AP near htmode = %q, want HE40", got)
	}
}

func TestHtmodeFor(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		cur, band string
		w         int
		want      string
	}{
		{"", "2g", 20, "HT20"}, {"", "5g", 80, "VHT80"}, {"NOHT", "5g", 80, "VHT80"},
		{"HT40", "2g", 20, "HT20"}, {"he80", "5g", 80, "HE80"}, {"VHT160", "5g", 40, "VHT40"},
		{"EHT80", "5g", 80, "EHT80"}, {"HT20", "5g", 80, "HT40"},
	} {
		if got := htmodeFor(c.cur, c.band, c.w); got != c.want {
			t.Errorf("htmodeFor(%q,%s,%d) = %q, want %q", c.cur, c.band, c.w, got, c.want)
		}
	}
}

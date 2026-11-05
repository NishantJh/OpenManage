package main

import (
	"strings"
	"testing"
)

func meshAP() uciConfig {
	return uciConfig{
		"wireless.radio0": "wifi-device", "wireless.radio0.country": "DE",
		"wireless.w0": "wifi-iface", "wireless.w0.device": "radio0", "wireless.w0.mode": "ap", "wireless.w0.ssid": "Home", "wireless.w0.encryption": "sae", "wireless.w0.ieee80211w": "2",
		"wireless.m0": "wifi-iface", "wireless.m0.device": "radio0", "wireless.m0.mode": "mesh", "wireless.m0.mesh_id": "mesh", "wireless.m0.key": "meshsecret",
		"wireless.w1": "wifi-iface", "wireless.w1.device": "radio0", "wireless.w1.mode": "ap", "wireless.w1.wds": "1", "wireless.w1.ssid": "Home", "wireless.w1.encryption": "sae", "wireless.w1.ieee80211w": "2",
	}
}

func TestMeshFindingAndFix(t *testing.T) {
	cfg := meshAP()
	got := practiceCodes(practiceChecks(practiceDevice{ID: "1", Name: "a", Role: "access_point", Cfg: cfg}))
	if !strings.Contains(got, "mesh_on_ap:m0") || !strings.Contains(got, "mesh_on_ap:w1") {
		t.Fatalf("codes = %s", got)
	}
	if strings.Contains(practiceCodes(practiceChecks(practiceDevice{ID: "2", Name: "r", Role: "router", Cfg: cfg})), "mesh_on_ap") {
		t.Error("router flagged")
	}
	cfg["wireless.m0.disabled"] = "1"
	if strings.Contains(practiceCodes(practiceChecks(practiceDevice{ID: "1", Name: "a", Role: "access_point", Cfg: cfg})), "mesh_on_ap:m0") {
		t.Error("disabled mesh flagged")
	}
	cfg = meshAP()
	ch, info, ok := practiceFix(cfg, "mesh_on_ap:m0")
	if !ok || len(ch) != 1 || ch[0].Setting != "wireless.m0.disabled" || ch[0].Value != "1" || !info.Disruptive {
		t.Errorf("mesh fix = %+v %+v %v", ch, info, ok)
	}
	ch, _, ok = practiceFix(cfg, "mesh_on_ap:w1")
	if !ok || ch[0].Setting != "wireless.w1.wds" || ch[0].Value != "0" {
		t.Errorf("wds fix = %+v %v", ch, ok)
	}
	if _, _, ok := practiceFix(cfg, "mesh_on_ap:w0"); ok {
		t.Error("plain AP interface got a mesh fix")
	}
	// SSID and key are never part of the fix.
	for _, c := range ch {
		if strings.Contains(c.Setting, "ssid") || strings.Contains(c.Setting, "key") {
			t.Error("fix touches ssid or key")
		}
	}
}

func TestMeshUplinkProof(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		ok    bool
	}{
		{"bridge, gateway on wired port", []string{"default br-lan bridge", "gwport lan1 wired", "meshpeers 0", "wdspeers 0"}, true},
		{"plain wired default", []string{"default eth0 wired", "meshpeers 0", "wdspeers 0"}, true},
		{"gateway via mesh port", []string{"default br-lan bridge", "gwport mesh0 wireless", "meshpeers 1", "wdspeers 0"}, false},
		{"gateway port unknown", []string{"default br-lan bridge", "meshpeers 0", "wdspeers 0"}, false},
		{"default over wifi", []string{"default phy0-sta0 wireless", "meshpeers 0", "wdspeers 0"}, false},
		{"no default route", []string{"meshpeers 0", "wdspeers 0"}, false},
		{"wired but mesh peers connected", []string{"default br-lan bridge", "gwport lan1 wired", "meshpeers 2", "wdspeers 0"}, false},
		{"wired but wds peers", []string{"default br-lan bridge", "gwport lan1 wired", "meshpeers 0", "wdspeers 1"}, false},
		{"garbage peer count", []string{"default br-lan bridge", "gwport lan1 wired", "meshpeers x"}, false},
		{"bad kind ignored", []string{"default br-lan bogus", "meshpeers 0"}, false},
	}
	for _, c := range cases {
		if ok, why := meshUplinkProof(parseMeshUplink(c.lines)); ok != c.ok || (!ok && why == "") {
			t.Errorf("%s: ok=%v why=%q", c.name, ok, why)
		}
	}
}

func TestMeshOffAllowedOnlyForDisabled(t *testing.T) {
	cfg := meshAP()
	if f, _ := settingsField("wireless.m0.disabled"); true {
		if _, ok := readSettingFromConfig(cfg, f); !ok {
			t.Error("mesh disabled should be readable")
		}
	}
	f, _ := settingsField("wireless.m0.ssid")
	if _, ok := readSettingFromConfig(cfg, f); ok {
		t.Error("other mesh options must stay locked")
	}
}

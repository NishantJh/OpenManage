package main

import "testing"

// A named router (not fresh) whose Wi-Fi networks are all switched off, like a NanoPi with no radios in use.
const namedRouterWifiOff = `package system
config system
	option hostname 'HomeRouter'
package network
config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'
config interface 'wan'
	option proto 'pppoe'
package dhcp
config dhcp 'lan'
	option interface 'lan'
package wireless
config wifi-device 'radio0'
	option type 'mac80211'
	option band '5g'
config wifi-iface 'wifinet1'
	option device 'radio0'
	option mode 'ap'
	option ssid 'Old'
	option encryption 'psk2'
	option disabled '1'
config wifi-iface 'wifinet2'
	option device 'radio0'
	option mode 'ap'
	option ssid 'Old2'
	option encryption 'psk2'
	option disabled '1'
`

func routerAnswers() setupAnswers {
	return setupAnswers{Country: "IN", SSID: "Home", Name: "Router", Address: "192.168.1.1", WANType: "pppoe", WANUsername: "u", FullWpad: false}
}

func planTouchesWifi(items []setupItem, skip map[string]bool) bool {
	for _, it := range items {
		if !skip[it.Key] && len(it.Key) >= 9 && it.Key[:9] == "wireless." {
			return true
		}
	}
	return false
}

func assertNoWifiItems(t *testing.T, p setupPlan) {
	t.Helper()
	for _, it := range p.Items {
		if len(it.Key) >= 9 && it.Key[:9] == "wireless." {
			t.Errorf("plan touches Wi-Fi: %s -> %s", it.Key, it.After)
		}
	}
	for _, n := range p.Notes {
		if n == "Fast-roaming options need a full wpad package. Setup still works without; the Wi-Fi package upgrade is a separate click." {
			t.Errorf("wpad hint shown with no Wi-Fi in use")
		}
	}
	if planTouchesWifi(p.Items, nil) {
		t.Errorf("planTouchesWifi true")
	}
}

func TestRouterWifiIgnoredPlanHasNoWifi(t *testing.T) {
	t.Parallel()
	in := routerAnswers()
	in.WifiAbsent = true
	assertNoWifiItems(t, buildSetupPlan(setupRoleRouter, mustCfg(t, namedRouterWifiOff), 0, in))
}

func TestRouterAllWifiOffIsLeftAlone(t *testing.T) {
	t.Parallel()
	assertNoWifiItems(t, buildSetupPlan(setupRoleRouter, mustCfg(t, namedRouterWifiOff), 0, routerAnswers()))
}

func TestNamedDeviceIsNotRenamed(t *testing.T) {
	t.Parallel()
	p := buildSetupPlan(setupRoleRouter, mustCfg(t, namedRouterWifiOff), 0, routerAnswers())
	if _, ok := planValue(p, "system.@system[0].hostname"); ok {
		t.Fatal("already-named device must keep its name")
	}
	if len(p.Needs) != 0 {
		t.Fatalf("needs: %v", p.Needs)
	}
}

func TestFreshDeviceStillGetsWifiAndName(t *testing.T) {
	t.Parallel()
	p := buildSetupPlan(setupRoleAP, mustCfg(t, freshAX23), 0, apAnswers())
	if _, ok := planValue(p, "system.@system[0].hostname"); !ok {
		t.Fatal("fresh device must be named")
	}
	if !planTouchesWifi(p.Items, nil) {
		t.Fatal("fresh AP plan must include Wi-Fi")
	}
}

func TestPracticeHidesWifiFindingsWhenIgnored(t *testing.T) {
	t.Parallel()
	cfg := mustCfg(t, namedRouterWifiOff+"\n")
	cfg["wireless.wifinet1.disabled"] = "0"
	cfg["wireless.wifinet1.encryption"] = "none"
	d := practiceDevice{ID: "x", Name: "R", Role: "router", Cfg: cfg}
	if r := analyzePractice([]practiceDevice{d}); len(r.Findings) == 0 {
		t.Fatal("setup: expected a Wi-Fi finding")
	}
	d.WifiAbsent = true
	for _, f := range analyzePractice([]practiceDevice{d}).Findings {
		if isWifiPracticeCode(f.Code) {
			t.Errorf("Wi-Fi finding shown while ignored: %s", f.Code)
		}
	}
}

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func templateFixture() (uciConfig, uciConfig) {
	src := uciConfig{
		"wireless.radio0":                    "wifi-device",
		"wireless.radio0.band":               "5g",
		"wireless.radio0.country":            "IN",
		"wireless.default_radio0":            "wifi-iface",
		"wireless.default_radio0.device":     "radio0",
		"wireless.default_radio0.mode":       "ap",
		"wireless.default_radio0.ssid":       "HomeWiFi",
		"wireless.default_radio0.encryption": "psk2",
		"wireless.default_radio0.key":        "correct-horse-battery",
		"system.@system[0]":                  "system",
		"system.@system[0].timezone":         "IST-5:30",
	}
	tgt := uciConfig{
		"wireless.radio0":                    "wifi-device",
		"wireless.radio0.band":               "5g",
		"wireless.default_radio0":            "wifi-iface",
		"wireless.default_radio0.device":     "radio0",
		"wireless.default_radio0.mode":       "ap",
		"wireless.default_radio0.ssid":       "OpenWrt",
		"wireless.default_radio0.encryption": "psk2",
		"wireless.default_radio0.key":        "another-passphrase",
		"system.@system[0]":                  "system",
		"system.@system[0].timezone":         "UTC",
	}
	return src, tgt
}

func TestTemplatePlanCopiesValuesButNeverThePassphrase(t *testing.T) {
	src, tgt := templateFixture()
	plan := templatePlan{Settings: []templateSetting{}, Wifi: []templateWifi{}, Skipped: []templateSkip{}}
	(&app{}).templatePlanSettings(&plan, "access_point", "access_point", src, tgt)

	if len(plan.Wifi) != 1 || plan.Wifi[0].TargetSection != "default_radio0" {
		t.Fatalf("expected one passphrase item, got %+v", plan.Wifi)
	}
	if plan.Wifi[0].SSID != "HomeWiFi" {
		t.Fatalf("passphrase item must name the source network: %+v", plan.Wifi[0])
	}
	foundSSID := false
	for _, item := range plan.Settings {
		if item.Key == "wireless.default_radio0.ssid" && item.After == "HomeWiFi" {
			foundSSID = true
		}
	}
	if !foundSSID {
		t.Fatalf("expected an SSID change, got %+v", plan.Settings)
	}
	encoded, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"correct-horse-battery", "another-passphrase"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("plan JSON leaked a passphrase: %s", encoded)
		}
	}
}

func TestTemplateSkipsNonCanonicalSystemSection(t *testing.T) {
	src, tgt := templateFixture()
	delete(src, "system.@system[0]")
	delete(src, "system.@system[0].timezone")
	delete(tgt, "system.@system[0]")
	delete(tgt, "system.@system[0].timezone")
	src["system.system"] = "system"
	src["system.system.timezone"] = "IST-5:30"
	tgt["system.system"] = "system"
	tgt["system.system.timezone"] = "UTC"
	plan := templatePlan{Settings: []templateSetting{}, Wifi: []templateWifi{}, Skipped: []templateSkip{}}
	(&app{}).templatePlanSettings(&plan, "access_point", "access_point", src, tgt)
	for _, item := range plan.Settings {
		if item.Key == "system.timezone" {
			t.Fatalf("a named system section must not produce a timezone item: %+v", item)
		}
	}
	skipped := false
	for _, s := range plan.Skipped {
		if s.Label == "Timezone" {
			skipped = true
		}
	}
	if !skipped {
		t.Fatalf("expected a skip note for the non-standard system section: %+v", plan.Skipped)
	}
}

func TestTemplateRadiosMapsBandOnce(t *testing.T) {
	cfg := uciConfig{
		"wireless.radio0":      "wifi-device",
		"wireless.radio0.band": "5g",
		"wireless.radio1":      "wifi-device",
		"wireless.radio1.band": "5g",
		"wireless.radio2":      "wifi-device",
		"wireless.radio2.band": "2g",
	}
	radios := templateRadios(cfg)
	if radios["5g"] != "" {
		t.Fatalf("an ambiguous band must not resolve: %+v", radios)
	}
	if radios["2g"] != "radio2" {
		t.Fatalf("expected radio2 on 2.4 GHz: %+v", radios)
	}
}

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlanSmartHomePresetAndOperations(t *testing.T) {
	t.Parallel()
	cfgMain := uciConfig{
		"wireless.radio0":                "wifi-device",
		"wireless.radio0.band":           "2g",
		"wireless.radio1":                "wifi-device",
		"wireless.radio1.band":           "5g",
		"wireless.default_radio0":        "wifi-iface",
		"wireless.default_radio0.device": "radio0",
		"wireless.default_radio0.ssid":   "HomeWiFi",
		"wireless.default_radio1":        "wifi-iface",
		"wireless.default_radio1.device": "radio1",
		"wireless.default_radio1.ssid":   "HomeWiFi",
		"wireless.default_radio1.key":    "supersecret123",
		"wireless.iot_radio0":            "wifi-iface",
		"wireless.iot_radio0.device":     "radio0",
		"wireless.iot_radio0.ssid":       "LegacyIoT",
		"wireless.iot_radio0.encryption": "psk2+ccmp",
		"wireless.iot_radio0.key":        "legacypass123",
		"wireless.iot_radio1":            "wifi-iface",
		"wireless.iot_radio1.device":     "radio1",
		"wireless.iot_radio1.ssid":       "LegacyIoT",
		"wireless.iot_radio1.encryption": "psk2+ccmp",
		"wireless.iot_radio1.key":        "legacypass123",
	}
	devs := []roamingDevice{
		{ID: "d1", Name: "Living room AP", Cfg: cfgMain},
	}

	if mainSSID := detectMainSSID(devs); mainSSID != "HomeWiFi" {
		t.Fatalf("detectMainSSID = %q, want HomeWiFi (non-IoT multi-band preference)", mainSSID)
	}

	// Creating a brand-new SSID picks 2.4 GHz radio0.
	plan, msg := planSmartHomePreset(devs, "create", "SmartHome", "lan")
	if msg != "" || len(plan.Devices) != 1 || plan.Devices[0].Radio != "radio0" {
		t.Fatalf("create plan = (%+v, %q)", plan, msg)
	}
	// Duplicate SSID refused for create.
	if _, msg := planSmartHomePreset(devs, "create", "HomeWiFi", "lan"); msg == "" {
		t.Fatal("duplicate SSID must be refused for create mode")
	}
	// Applying preset to the main SSID must be refused cleanly.
	if _, msg := planSmartHomePreset(devs, "apply_existing", "HomeWiFi", "lan"); !strings.Contains(msg, "main") {
		t.Fatalf("apply_existing on main SSID must be refused, got %q", msg)
	}
	// Applying preset to a 5 GHz-only or keyless SSID must be refused cleanly.
	cfg5Only := uciConfig{
		"wireless.radio0":           "wifi-device",
		"wireless.radio0.band":      "2g",
		"wireless.radio1":           "wifi-device",
		"wireless.radio1.band":      "5g",
		"wireless.main0":            "wifi-iface",
		"wireless.main0.device":     "radio0",
		"wireless.main0.ssid":       "Main",
		"wireless.main1":            "wifi-iface",
		"wireless.main1.device":     "radio1",
		"wireless.main1.ssid":       "Main",
		"wireless.only5":            "wifi-iface",
		"wireless.only5.device":     "radio1",
		"wireless.only5.ssid":       "FiveOnlyIoT",
		"wireless.only5.encryption": "psk2",
		"wireless.only5.key":        "passphrase123",
		"wireless.nokey":            "wifi-iface",
		"wireless.nokey.device":     "radio0",
		"wireless.nokey.ssid":       "OpenIoT",
	}
	if _, msg := planSmartHomePreset([]roamingDevice{{ID: "d2", Name: "AP2", Cfg: cfg5Only}}, "apply_existing", "FiveOnlyIoT", "lan"); msg == "" {
		t.Fatal("apply_existing on 5 GHz-only SSID must be refused")
	}
	if _, msg := planSmartHomePreset([]roamingDevice{{ID: "d2", Name: "AP2", Cfg: cfg5Only}}, "apply_existing", "OpenIoT", "lan"); msg == "" {
		t.Fatal("apply_existing on keyless SSID must be refused")
	}
	// Applying preset to a non-main existing SSID disables 5 GHz and tunes 2.4 GHz.
	updPlan, msg := planSmartHomePreset(devs, "apply_existing", "LegacyIoT", "lan")
	if msg != "" || len(updPlan.Devices) != 1 || len(updPlan.Devices[0].Sections2G) != 1 || len(updPlan.Devices[0].Disable5G) != 1 {
		t.Fatalf("apply_existing plan = (%+v, %q)", updPlan, msg)
	}

	// The passphrase is a secret placeholder, never a literal in the stored operations.
	ops := smartHomeCreateOps(devs[0].Cfg, "radio0", "lan", "NewIoT")
	var sawKey, sawAdd bool
	for _, op := range ops {
		if op.Kind == "add_section" {
			sawAdd = true
		}
		if op.Option == "key" {
			sawKey = op.Secret
		}
	}
	if !sawAdd || !sawKey {
		t.Fatalf("create ops must add a section and carry the key as a secret: %+v", ops)
	}
}

// An existing network never loses security: encryption is untouched, SAE keeps its PMF, and
// the other bands are only disabled with the explicit opt-in.
func TestSmartHomeUpdateNeverDowngrades(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.a": "wifi-iface", "wireless.a.encryption": "sae-mixed", "wireless.a.ieee80211w": "2", "wireless.a.key": "k",
		"wireless.b": "wifi-iface", "wireless.b.encryption": "psk2", "wireless.b.bss_transition": "1",
	}
	ops := smartHomeUpdateOps(cfg, []string{"a", "b"}, []string{"c"}, false)
	for _, op := range ops {
		if op.Option == "encryption" || op.Option == "key" {
			t.Fatalf("update must not write %s: %+v", op.Option, op)
		}
		if op.Section == "a" && op.Option == "ieee80211w" {
			t.Fatalf("SAE section PMF must be untouched: %+v", op)
		}
		if op.Section == "c" {
			t.Fatalf("other bands must stay without opt-in: %+v", op)
		}
		if op.Option == "bss_transition" && op.Kind != "delete_option" {
			t.Fatalf("bss_transition must only be removed: %+v", op)
		}
	}
	cfg["wireless.c"], cfg["wireless.c.disabled"] = "wifi-iface", "0"
	withOpt := smartHomeUpdateOps(cfg, []string{"a"}, []string{"c"}, true)
	found := false
	for _, op := range withOpt {
		found = found || (op.Section == "c" && op.Option == "disabled" && op.Value == "1")
	}
	if !found {
		t.Fatalf("opt-in must disable the other band: %+v", withOpt)
	}
}

func TestSmartHomeRBACAndAck(t *testing.T) {
	t.Parallel()
	if !canDo("admin", "preview_wifi_smarthome") || canDo("operator", "apply_wifi_smarthome") || canDo("readonly", "preview_wifi_smarthome") {
		t.Fatal("smart-home RBAC mismatch")
	}
	a := &app{}
	req := httptest.NewRequest(http.MethodPost, "/api/wifi/smart-home/apply", strings.NewReader(`{"mode":"create","ssid":"IoT","acknowledge_reconnect":false}`))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u1", Role: "admin"}))
	rec := httptest.NewRecorder()
	a.applyWifiSmartHome(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing reconnect ack returned %d, want 400", rec.Code)
	}
}

// wpad-basic and -mini reject the bss_transition key and then fail to start the whole radio
// (lab item 5), so no smart-home operation may write it.
func TestSmartHomeOpsNeverWriteBssTransition(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{"wireless.om_test": "wifi-iface", "wireless.om_test.bss_transition": "1"}
	all := append(smartHomeCreateOps(cfg, "radio0", "lan", "X"), smartHomeUpdateOps(cfg, []string{"om_test"}, nil, false)...)
	for _, op := range all {
		if op.Option == "bss_transition" && op.Kind == "set_option" {
			t.Errorf("writes bss_transition: %+v", op)
		}
	}
}

func TestSmartHomeDoneSummary(t *testing.T) {
	t.Parallel()
	dp := smartHomeDevicePlan{Summary: "Keep it. Optional: stop the 5/6 GHz copy (x).", Disable5G: []string{"x"}}
	if got := smartHomeDoneSummary(dp, true); strings.Contains(got, "Optional") || !strings.Contains(got, "Stopped") {
		t.Fatal(got)
	}
	if got := smartHomeDoneSummary(dp, false); strings.Contains(got, "Optional") || !strings.Contains(got, "left as it is") {
		t.Fatal(got)
	}
}

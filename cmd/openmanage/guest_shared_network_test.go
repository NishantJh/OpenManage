package main

import (
	"testing"
)

func mkCfg(pairs map[string]string) uciConfig {
	cfg := uciConfig{}
	for k, v := range pairs {
		cfg[k] = v
	}
	return cfg
}

func TestGuestRadiosEnabledAndOrdered(t *testing.T) {
	t.Parallel()
	cfg := mkCfg(map[string]string{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "2g",
		"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g",
		"wireless.radio2": "wifi-device", "wireless.radio2.band": "2g", "wireless.radio2.disabled": "1",
		"wireless.radio3": "wifi-device", "wireless.radio3.band": "60g",
	})
	got := guestRadios(cfg)
	if len(got) != 2 {
		t.Fatalf("got %d radios, want 2: %+v", len(got), got)
	}
	if got[0].Band != "2g" || got[0].Radio != "radio0" || got[0].Section != "om_guest_radio0" {
		t.Fatalf("first radio wrong: %+v", got[0])
	}
	if got[1].Band != "5g" || got[1].Radio != "radio1" || got[1].Section != "om_guest_radio1" {
		t.Fatalf("second radio wrong: %+v", got[1])
	}
}

func TestPlanGuestNetworkSkipsWithReasons(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		input  guestDeviceInput
		status string
		reason string
	}{
		{"no snapshot", guestDeviceInput{ID: "a", Name: "A"}, "skipped", "no stored configuration snapshot"},
		{"no radios", guestDeviceInput{ID: "a", Name: "A", HasSnapshot: true, Cfg: mkCfg(nil)}, "skipped", "no Wi-Fi radios"},
		{"ssid already there", guestDeviceInput{ID: "a", Name: "A", HasSnapshot: true, Cfg: mkCfg(map[string]string{
			"wireless.radio0": "wifi-device", "wireless.radio0.band": "2g",
			"wireless.w0": "wifi-iface", "wireless.w0.ssid": "Guests",
		})}, "skipped", "already has a network named Guests"},
		{"section collision", guestDeviceInput{ID: "a", Name: "A", HasSnapshot: true, Cfg: mkCfg(map[string]string{
			"wireless.radio0": "wifi-device", "wireless.radio0.band": "2g",
			"wireless.om_guest_radio0": "wifi-iface", "wireless.om_guest_radio0.ssid": "old",
		})}, "skipped", "already has a section named om_guest_radio0"},
		{"ready", guestDeviceInput{ID: "a", Name: "A", Role: "router", HasSnapshot: true, Cfg: mkCfg(map[string]string{
			"wireless.radio0": "wifi-device", "wireless.radio0.band": "2g",
			"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g",
		})}, "ready", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := planGuestNetwork([]guestDeviceInput{tc.input}, "Guests")
			if len(got) != 1 {
				t.Fatalf("got %d entries, want 1", len(got))
			}
			if got[0].Status != tc.status {
				t.Fatalf("status = %q, want %q", got[0].Status, tc.status)
			}
			if tc.status == "skipped" && got[0].Reason == "" {
				t.Fatal("skip must carry a reason")
			}
			if tc.status == "ready" {
				if len(got[0].Radios) != 2 {
					t.Fatalf("ready plan has %d radios, want 2", len(got[0].Radios))
				}
				if got[0].Radios[0].Section != "om_guest_radio0" || got[0].Radios[1].Section != "om_guest_radio1" {
					t.Fatalf("sections wrong: %+v", got[0].Radios)
				}
			}
		})
	}
}

func TestSortGuestDevicesAccessPointsFirst(t *testing.T) {
	t.Parallel()
	entries := []guestDevicePlan{
		{DeviceID: "r", Role: "router"},
		{DeviceID: "a1", Role: "access_point"},
		{DeviceID: "a2", Role: "access_point"},
	}
	sortGuestDevices(entries)
	if entries[0].DeviceID != "a1" || entries[1].DeviceID != "a2" || entries[2].DeviceID != "r" {
		t.Fatalf("router not last: %+v", entries)
	}
}

func TestGuestPlanStillFresh(t *testing.T) {
	t.Parallel()
	radios := []guestRadioPlan{{Band: "2g", Radio: "radio0", Section: "om_guest_radio0"}}
	live := mkCfg(map[string]string{"wireless.radio0": "wifi-device"})
	if got := guestPlanStillFresh(live, "Guests", radios); got != "" {
		t.Fatalf("fresh plan rejected: %q", got)
	}
	live["wireless.radio0"] = "wifi-iface"
	if got := guestPlanStillFresh(live, "Guests", radios); got == "" {
		t.Fatal("radio gone not caught")
	}
	live["wireless.radio0"] = "wifi-device"
	live["wireless.om_guest_radio0"] = "wifi-iface"
	if got := guestPlanStillFresh(live, "Guests", radios); got == "" {
		t.Fatal("section collision not caught")
	}
	delete(live, "wireless.om_guest_radio0")
	live["wireless.w9"] = "wifi-iface"
	live["wireless.w9.ssid"] = "Guests"
	if got := guestPlanStillFresh(live, "Guests", radios); got == "" {
		t.Fatal("ssid collision not caught")
	}
}

func TestValidateGuestSSIDAndPassphrase(t *testing.T) {
	t.Parallel()
	if validateGuestSSID("") == "" {
		t.Fatal("empty ssid accepted")
	}
	if validateGuestSSID(string(make([]byte, 33))) == "" {
		t.Fatal("33-byte ssid accepted")
	}
	if validateGuestSSID("Guest 123") != "" {
		t.Fatal("ssid with a space accepted; control characters only are refused")
	}
	if validateGuestSSID("Guest-123") != "" {
		t.Fatal("valid ssid refused")
	}
	if validateGuestPassphrase("short") == "" {
		t.Fatal("short passphrase accepted")
	}
	if validateGuestPassphrase(string(make([]byte, 64))) == "" {
		t.Fatal("64-byte passphrase accepted")
	}
	if validateGuestPassphrase("good-pass") != "" {
		t.Fatal("valid passphrase refused")
	}
}

func TestGuestSectionName(t *testing.T) {
	t.Parallel()
	if got := guestSectionName("radio0"); got != "om_guest_radio0" {
		t.Fatalf("got %q", got)
	}
}

func TestGuestNetworkFactKey(t *testing.T) {
	t.Parallel()
	if got := guestNetworkFactKey("d1", "om_guest_radio0"); got != "d1|om_guest_radio0" {
		t.Fatalf("got %q", got)
	}
}

func TestGuestRunOutcome(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		entries []guestDevicePlan
		status  string
	}{
		{"all applied", []guestDevicePlan{{Status: "applied"}, {Status: "applied"}}, "applied"},
		{"first failed", []guestDevicePlan{{Status: "failed"}, {Status: "ready"}}, "failed"},
		{"second failed", []guestDevicePlan{{Status: "applied"}, {Status: "failed"}}, "partial"},
		{"none applied", []guestDevicePlan{{Status: "skipped"}}, "failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, detail := guestRunOutcome(tc.entries)
			if status != tc.status {
				t.Fatalf("status = %q, want %q (detail %q)", status, tc.status, detail)
			}
		})
	}
}

func TestGuestNetworkNameHonoursLabel(t *testing.T) {
	t.Parallel()
	cfg := mkCfg(map[string]string{
		"network.lan": "interface",
		"wireless.g0": "wifi-iface", "wireless.g0.network": "lan",
	})
	labelled := map[string]bool{guestNetworkFactKey("d1", "g0"): true}
	if got := guestNetworkName(cfg, "lan", "d1", "g0", labelled); got != "lan" {
		t.Fatalf("labelled section not recognised: %q", got)
	}
	if got := guestNetworkName(cfg, "lan", "d1", "g0", nil); got != "" {
		t.Fatalf("unlabelled lan section treated as guest: %q", got)
	}
}

func TestGuestAccessPointsWithLabel(t *testing.T) {
	t.Parallel()
	cfg := mkCfg(map[string]string{
		"network.lan": "interface",
		"wireless.g0": "wifi-iface", "wireless.g0.network": "lan",
		"wireless.g0.mode": "ap", "wireless.g0.ssid": "Guests",
		"wireless.g0.encryption": "psk2", "wireless.g0.key": "guest-pass",
	})
	labelled := map[string]bool{guestNetworkFactKey("d1", "g0"): true}
	aps := guestAccessPoints(cfg, "d1", labelled)
	if len(aps) != 1 {
		t.Fatalf("got %d APs, want 1", len(aps))
	}
	if aps[0].Network != "lan" || aps[0].SSID != "Guests" {
		t.Fatalf("AP wrong: %+v", aps[0])
	}
	// Without the label the same section is not a guest network.
	aps = guestAccessPoints(cfg, "d1", nil)
	if len(aps) != 0 {
		t.Fatalf("unlabelled section produced %d APs, want 0", len(aps))
	}
}

func TestGuestValuesMatchWithMetadata(t *testing.T) {
	t.Parallel()
	real := `{"values":{".anonymous":false,".type":"wifi-iface",".name":"om_guest_radio0","ssid":"G","network":"lan","isolate":"1","device":"radio0"}}`
	if !guestValuesMatch(real, "G") {
		t.Fatal("real ubus output with metadata must match")
	}
	for _, bad := range []string{
		`{"values":{"ssid":"X","network":"lan","isolate":"1"}}`,
		`{"values":{"ssid":"G","network":"guest","isolate":"1"}}`,
		`{"values":{"ssid":"G","network":"lan"}}`,
		`not json`,
	} {
		if guestValuesMatch(bad, "G") {
			t.Fatalf("must not match: %s", bad)
		}
	}
}

func TestGuestSectionPresent(t *testing.T) {
	t.Parallel()
	if !guestSectionPresent(`{"values":{".anonymous":false,"ssid":"G"}}`) {
		t.Fatal("section with values is present")
	}
	for _, gone := range []string{"", "{}", `{"values":{}}`, "not json"} {
		if guestSectionPresent(gone) {
			t.Fatalf("must read as gone: %q", gone)
		}
	}
}

package main

import (
	"strings"
	"testing"
	"time"
)

func practiceCodes(fs []practiceFinding) string {
	var c []string
	for _, f := range fs {
		c = append(c, f.Code)
	}
	return strings.Join(c, ",")
}

func TestPracticeChecksApAndRouter(t *testing.T) {
	t.Parallel()
	ap := uciConfig{
		"system.ntp": "timeserver", "system.ntp.enabled": "0",
		"dhcp.lan": "dhcp", "dhcp.lan.interface": "lan",
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "2g", "wireless.radio0.htmode": "HT40",
		"wireless.w0": "wifi-iface", "wireless.w0.device": "radio0", "wireless.w0.mode": "ap", "wireless.w0.ssid": "Home",
		"wireless.w0.encryption": "psk2", "wireless.w0.key": "super-secret-pass",
		"wireless.w1": "wifi-iface", "wireless.w1.device": "radio0", "wireless.w1.mode": "ap", "wireless.w1.ssid": "Cafe", "wireless.w1.encryption": "none",
		"wireless.w2": "wifi-iface", "wireless.w2.device": "radio0", "wireless.w2.mode": "ap", "wireless.w2.ssid": "Off", "wireless.w2.encryption": "none", "wireless.w2.disabled": "1",
	}
	router := uciConfig{
		"firewall.z": "zone", "firewall.z.name": "wan", "firewall.z.input": "ACCEPT",
		"dropbear.d": "dropbear", "upnpd.config": "upnpd", "upnpd.config.enabled": "1",
	}
	good := uciConfig{
		"system.ntp": "timeserver", "dhcp.lan": "dhcp", "dhcp.lan.ignore": "1",
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "5g", "wireless.radio0.country": "DE",
		"wireless.w0": "wifi-iface", "wireless.w0.device": "radio0", "wireless.w0.mode": "ap", "wireless.w0.encryption": "sae", "wireless.w0.ieee80211w": "2",
	}
	rep := analyzePractice([]practiceDevice{
		{ID: "1", Name: "attic", Role: "access_point", CapturedAt: time.Now(), Cfg: ap},
		{ID: "2", Name: "main", Role: "router", CapturedAt: time.Now().Add(-time.Hour), Cfg: router},
		{ID: "3", Name: "hall", Role: "access_point", CapturedAt: time.Now(), Cfg: good},
		{ID: "4", Name: "spare", Role: "access_point"},
	})
	got := practiceCodes(rep.Findings)
	for _, want := range []string{"ntp_off", "ap_dhcp_on", "wifi_open:w1", "wifi_no_pmf:w0", "wifi_country:radio0", "wifi_wide_2g:radio0", "wan_input_open", "ssh_all_interfaces", "upnp_on"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if strings.Contains(got, "wifi_open:w2") {
		t.Error("disabled network was flagged")
	}
	for _, f := range rep.Findings {
		if f.DeviceID == "3" {
			t.Errorf("clean device flagged: %+v", f)
		}
		if strings.Contains(f.Title+f.Reason, "super-secret-pass") {
			t.Error("secret leaked into finding")
		}
	}
	if rep.Findings[0].Severity != "problem" || rep.Checked != 3 || len(rep.NoSnapshot) != 1 || rep.NoSnapshot[0] != "spare" {
		t.Errorf("report = %+v", rep)
	}
	if rep.OldestSnap == nil || !rep.OldestSnap.Before(time.Now().Add(-30*time.Minute)) {
		t.Errorf("oldest = %v", rep.OldestSnap)
	}
}

func TestApplyDismissalsMovesOnlyMatching(t *testing.T) {
	t.Parallel()
	r := practiceReport{Findings: []practiceFinding{
		{DeviceID: "a", Code: "ntp_off"}, {DeviceID: "b", Code: "ntp_off"}, {DeviceID: "a", Code: "upnp_on"},
	}, Dismissed: []practiceFinding{}}
	applyDismissals(&r, map[[2]string]bool{{"a", "ntp_off"}: true})
	if len(r.Findings) != 2 || len(r.Dismissed) != 1 || r.Dismissed[0].DeviceID != "a" || r.Dismissed[0].Code != "ntp_off" {
		t.Fatalf("unexpected split: %+v", r)
	}
}

func TestPracticeCodePattern(t *testing.T) {
	t.Parallel()
	for _, c := range []string{"ntp_off", "wifi_open:default_radio0", "wifi_country:radio1", "wifi_open:@wifi-iface[0]"} {
		if !practiceCodeRe.MatchString(c) {
			t.Errorf("%q should be valid", c)
		}
	}
	for _, c := range []string{"", "a b", "x;y", strings.Repeat("a", 81)} {
		if practiceCodeRe.MatchString(c) {
			t.Errorf("%q should be invalid", c)
		}
	}
}

func TestPracticeFixes(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"system.ntp": "timeserver", "system.ntp.enabled": "0",
		"dhcp.lan": "dhcp", "dhcp.lan.interface": "lan",
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "2g", "wireless.radio0.htmode": "HT40",
		"wireless.radio1": "wifi-device", "wireless.radio1.band": "2g", "wireless.radio1.htmode": "HT40+",
		"wireless.w0": "wifi-iface", "wireless.w0.device": "radio0", "wireless.w0.mode": "ap", "wireless.w0.encryption": "psk2", "wireless.w0.key": "super-secret-pass",
	}
	cases := []struct {
		code, key, value string
		disruptive       bool
	}{
		{"ntp_off", "system.ntp.enabled", "1", false},
		{"ap_dhcp_on", "dhcp.lan.ignore", "1", true},
		{"wifi_no_pmf:w0", "wireless.w0.ieee80211w", "1", true},
		{"wifi_wide_2g:radio0", "wireless.radio0.htmode", "HT20", true},
	}
	for _, c := range cases {
		in, info, ok := practiceFix(cfg, c.code)
		if !ok || len(in) != 1 || in[0].Setting != c.key || in[0].Value != c.value || info.Disruptive != c.disruptive {
			t.Errorf("%s: got %v %v %v", c.code, in, info, ok)
		}
		if ok {
			if _, msg := validateConfigBatch(configBatchRequest{BaseVersions: map[string]string{"x": "y"}, Changes: in, AcknowledgeDisruption: true}); msg != "" {
				t.Errorf("%s: batch invalid: %s", c.code, msg)
			}
		}
	}
	// No fix: unknown value, secret-needing or human-decision findings, missing section.
	for _, code := range []string{"wifi_wide_2g:radio1", "wifi_open:w0", "wifi_weak:w0", "wan_input_open", "ssh_all_interfaces", "upnp_on", "wifi_country:radio0", "wifi_no_pmf:nope"} {
		if _, _, ok := practiceFix(cfg, code); ok {
			t.Errorf("%s should have no fix", code)
		}
	}
	// Already right: no fix.
	cfg["system.ntp.enabled"] = "1"
	if _, _, ok := practiceFix(cfg, "ntp_off"); ok {
		t.Error("ntp_off fix offered when already on")
	}
	// Findings carry the fix hint, and it never includes values from the config.
	cfg["system.ntp.enabled"] = "0"
	for _, f := range practiceChecks(practiceDevice{ID: "1", Name: "a", Role: "access_point", Cfg: cfg}) {
		if f.Code == "ntp_off" && (f.Fix == nil || strings.Contains(f.Fix.Summary, "secret")) {
			t.Errorf("ntp_off fix hint: %+v", f.Fix)
		}
	}
}

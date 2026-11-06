package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func roamingCfg(ssid, enc, pass, band string, extra map[string]string) uciConfig {
	cfg := uciConfig{
		"wireless.radio0":          "wifi-device",
		"wireless.radio0.band":     band,
		"wireless.radio0.channel":  "auto",
		"wireless.main":            "wifi-iface",
		"wireless.main.device":     "radio0",
		"wireless.main.mode":       "ap",
		"wireless.main.ssid":       ssid,
		"wireless.main.encryption": enc,
		"wireless.main.key":        pass,
	}
	for k, v := range extra {
		cfg["wireless.main."+k] = v
	}
	return cfg
}

func issueCodes(n roamingNetwork) string {
	var codes []string
	for _, i := range n.Issues {
		codes = append(codes, i.Code)
	}
	return strings.Join(codes, ",")
}

func TestRoamingCheckFindsMismatchesWithoutLeakingPassphrases(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	r := map[string]string{"ieee80211r": "1", "mobility_domain": "a1b2"}
	devices := []roamingDevice{
		{ID: "1", Name: "hall", CapturedAt: time.Now(), Cfg: roamingCfg("Home", "sae-mixed", "first-secret-pass", "5g", r)},
		{ID: "2", Name: "attic", CapturedAt: time.Now(), Cfg: roamingCfg("Home", "psk2", "second-secret-pass", "5g", map[string]string{"ieee80211r": "1", "mobility_domain": "ffff"})},
		{ID: "3", Name: "cellar", CapturedAt: time.Now(), Cfg: roamingCfg("Guest", "psk2", "guest-secret-pass", "2g", nil)},
		{ID: "4", Name: "spare"},
	}
	report := analyzeRoaming(devices, key)
	var home, guest *roamingNetwork
	for i := range report.Networks {
		switch report.Networks[i].SSID {
		case "Home":
			home = &report.Networks[i]
		case "Guest":
			guest = &report.Networks[i]
		}
	}
	if home == nil || guest == nil {
		t.Fatalf("networks = %+v", report.Networks)
	}
	codes := issueCodes(*home)
	for _, want := range []string{"encryption_differs", "passphrase_differs", "mobility_domain_differs", "missing_on_device"} {
		if !strings.Contains(codes, want) {
			t.Errorf("Home issues %q lack %s", codes, want)
		}
	}
	if home.Uniform {
		t.Error("Home must not be uniform")
	}
	if len(report.NoSnapshot) != 1 || report.NoSnapshot[0] != "spare" {
		t.Errorf("no-snapshot list = %v", report.NoSnapshot)
	}
	out, _ := json.Marshal(report)
	for _, secret := range []string{"first-secret-pass", "second-secret-pass", "guest-secret-pass"} {
		if strings.Contains(string(out), secret) {
			t.Fatalf("report leaked a passphrase: %s", out)
		}
	}
}

func TestRoamingCheckAcceptsUniformSetupAndSkipsClientNetworks(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	same := map[string]string{"ieee80211r": "1", "mobility_domain": "a1b2", "ieee80211k": "1", "ieee80211v": "1"}
	cfg := func() uciConfig {
		c := roamingCfg("Home", "sae-mixed", "shared-secret-pass", "5g", same)
		c["wireless.uplink"] = "wifi-iface"
		c["wireless.uplink.mode"] = "sta"
		c["wireless.uplink.ssid"] = "Upstream"
		return c
	}
	report := analyzeRoaming([]roamingDevice{
		{ID: "1", Name: "hall", CapturedAt: time.Now(), Cfg: cfg()},
		{ID: "2", Name: "attic", CapturedAt: time.Now(), Cfg: cfg()},
	}, key)
	if len(report.Networks) != 1 || report.Networks[0].SSID != "Home" {
		t.Fatalf("client-mode networks must be skipped: %+v", report.Networks)
	}
	if !report.Networks[0].Uniform {
		t.Fatalf("a uniform setup reported issues: %+v", report.Networks[0].Issues)
	}
}

func TestRoamingCheckFlagsMixedFastRoamingAndMissingBand(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	devices := []roamingDevice{
		{ID: "1", Name: "hall", CapturedAt: time.Now(), Cfg: roamingCfg("Home", "sae-mixed", "p-pass-word", "5g", map[string]string{"ieee80211r": "1", "mobility_domain": "a1b2"})},
		{ID: "2", Name: "attic", CapturedAt: time.Now(), Cfg: roamingCfg("Home", "sae-mixed", "p-pass-word", "2g", nil)},
	}
	codes := issueCodes(analyzeRoaming(devices, key).Networks[0])
	for _, want := range []string{"fast_roaming_mixed", "band_missing"} {
		if !strings.Contains(codes, want) {
			t.Errorf("issues %q lack %s", codes, want)
		}
	}
}

func TestRoamingCheckEndpointIsAdminOnly(t *testing.T) {
	for _, role := range []string{"operator", "readonly"} {
		req := httptest.NewRequest(http.MethodGet, "/api/wifi/roaming-check", nil)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
		rec := httptest.NewRecorder()
		(&app{}).roamingCheck(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: got %d, want 403", role, rec.Code)
		}
	}
}

// The page reads issues, members and devices_without_snapshot with .map/.join, so a network
// with nothing to report must serialise [] and never null (null blanked the whole Wi-Fi page).
func TestRoamingReportJSONHasNoNullLists(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	report := analyzeRoaming([]roamingDevice{{ID: "1", Name: "hall", CapturedAt: time.Now(), Cfg: roamingCfg("Home", "psk2", "a-secret-pass", "5g", nil)}}, key)
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"issues":null`) || strings.Contains(string(raw), `"members":null`) {
		t.Fatalf("report has a null list: %s", raw)
	}
}

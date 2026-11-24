package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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
	report := analyzeRoaming(devices, key, nil)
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
	}, key, nil)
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
	codes := issueCodes(analyzeRoaming(devices, key, nil).Networks[0])
	for _, want := range []string{"fast_roaming_mixed", "band_missing"} {
		if !strings.Contains(codes, want) {
			t.Errorf("issues %q lack %s", codes, want)
		}
	}
}

// The roaming check names an access point on a Wi-Fi backhaul, read from the connections
// store (C7d), because roaming to it is slower whatever the options say.
func TestRoamingCheckFlagsWifiBackhaul(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	cfg := roamingCfg("Home", "psk2", "p-pass-word", "5g", map[string]string{"ieee80211r": "1", "mobility_domain": "a1b2"})
	devices := []roamingDevice{
		{ID: "1", Name: "hall", CapturedAt: time.Now(), Cfg: cfg},
		{ID: "2", Name: "attic", CapturedAt: time.Now(), Cfg: cfg},
	}
	report := analyzeRoaming(devices, key, map[string]string{"1": mediumCable, "2": mediumWifiBackhaul})
	codes := issueCodes(report.Networks[0])
	if !strings.Contains(codes, "wifi_backhaul") || report.Networks[0].Uniform {
		t.Fatalf("issues %q, uniform=%v", codes, report.Networks[0].Uniform)
	}
	var text string
	for _, i := range report.Networks[0].Issues {
		if i.Code == "wifi_backhaul" {
			text = i.Text
		}
	}
	if !strings.Contains(text, "attic") {
		t.Fatalf("backhaul note = %q", text)
	}
	// Two cabled access points get no such note.
	report = analyzeRoaming(devices, key, map[string]string{"1": mediumCable, "2": mediumCable})
	if strings.Contains(issueCodes(report.Networks[0]), "wifi_backhaul") {
		t.Fatalf("cabled setup flagged: %+v", report.Networks[0].Issues)
	}
}

func TestRoamingCheckEndpointIsAdminOnly(t *testing.T) {
	handlers := []http.HandlerFunc{(&app{}).roamingCheck, (&app{}).refreshRoamingCheck}
	for _, h := range handlers {
		for _, role := range []string{"operator", "readonly"} {
			req := httptest.NewRequest(http.MethodGet, "/api/wifi/roaming-check", nil)
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
			rec := httptest.NewRecorder()
			h(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s: got %d, want 403", role, rec.Code)
			}
		}
	}
}

func TestWirelessExportOperationIsAdminReadOnly(t *testing.T) {
	op := wirelessExportOperation
	if op.Class != operationRead || op.Audit != auditBestEffort || op.Timeout <= 0 || op.OutputLimit <= 0 ||
		op.allows("operator") || !op.allows("admin") || op.command != "uci export wireless" {
		t.Fatalf("wireless export operation = %+v", op)
	}
}

func TestReadLiveRoamingDevicesFallsBackAndBoundsWorkers(t *testing.T) {
	snapshot := roamingCfg("Home", "psk2", "a-secret-pass", "5g", nil)
	devices := []roamingDevice{
		{ID: "1", Name: "live", CapturedAt: time.Now().Add(-time.Hour), Cfg: snapshot},
		{ID: "2", Name: "offline", CapturedAt: time.Now().Add(-2 * time.Hour), Cfg: snapshot},
		{ID: "3", Name: "nosnap"},
	}
	var active, peak atomic.Int32
	readSlow := func(context.Context, string) (uciConfig, string) {
		n := active.Add(1)
		for {
			m := peak.Load()
			if n <= m || peak.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		active.Add(-1)
		return nil, "offline"
	}
	read := func(ctx context.Context, id string) (uciConfig, string) {
		if id == "1" {
			return snapshot, ""
		}
		return readSlow(ctx, id)
	}
	live, stale := readLiveRoamingDevices(context.Background(), devices, read, func(context.Context, string) bool { return false })
	if !live[0].Live || live[1].Live || live[2].Live {
		t.Fatalf("live flags = %v %v %v", live[0].Live, live[1].Live, live[2].Live)
	}
	if live[1].Cfg == nil || !live[1].CapturedAt.Equal(devices[1].CapturedAt) {
		t.Fatal("a failed live read must keep the saved snapshot")
	}
	if len(stale) != 2 || stale[0].Name != "nosnap" || stale[1].Name != "offline" {
		t.Fatalf("stale = %+v", stale)
	}
	if stale[0].CapturedAt != nil || stale[1].CapturedAt == nil {
		t.Fatalf("stale snapshot times = %+v", stale)
	}
	if peak.Load() > 3 {
		t.Fatalf("peak concurrency = %d, want at most 3", peak.Load())
	}
}

func TestAnalyzeRoamingLiveIgnoresSnapshotAgeAndEmptyLiveDevice(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	now := time.Now()
	snapshotAt := now.Add(-2 * time.Hour)
	report := analyzeRoaming([]roamingDevice{
		{ID: "1", Name: "live", Live: true, CapturedAt: now, Cfg: roamingCfg("Home", "psk2", "p", "5g", nil)},
		{ID: "2", Name: "stale", CapturedAt: snapshotAt, Cfg: roamingCfg("Home", "psk2", "p", "5g", nil)},
		{ID: "3", Name: "empty", Live: true},
	}, key, nil)
	if report.OldestSnap == nil || !report.OldestSnap.Equal(snapshotAt) {
		t.Fatalf("oldest snapshot = %v", report.OldestSnap)
	}
	if len(report.NoSnapshot) != 0 {
		t.Fatalf("a live device with no wireless config is not a missing snapshot: %v", report.NoSnapshot)
	}
}

// The page reads issues, members and devices_without_snapshot with .map/.join, so a network
// with nothing to report must serialise [] and never null (null blanked the whole Wi-Fi page).
func TestRoamingReportJSONHasNoNullLists(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	report := analyzeRoaming([]roamingDevice{{ID: "1", Name: "hall", CapturedAt: time.Now(), Cfg: roamingCfg("Home", "psk2", "a-secret-pass", "5g", nil)}}, key, nil)
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"issues":null`) || strings.Contains(string(raw), `"members":null`) {
		t.Fatalf("report has a null list: %s", raw)
	}
}

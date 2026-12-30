package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestValidateUsteerSettingsAndConfigValues(t *testing.T) {
	t.Parallel()
	def := defaultUsteerSettings()
	if msg := validateUsteerSettings(def, false); msg != "" {
		t.Fatalf("default settings must validate, got %q", msg)
	}
	vals := usteerConfigValues(def)
	if vals["assoc_steering"] != "0" || vals["min_snr"] != "0" || vals["roam_kick_delay"] != "0" || vals["band_steering_interval"] != "0" {
		t.Fatalf("default config must stay non-disruptive observe-only, got %+v", vals)
	}

	kick := def
	kick.HardKick = true
	if msg := validateUsteerSettings(kick, false); !strings.Contains(msg, "acknowledge") {
		t.Fatalf("hard kick without ack must be refused, got %q", msg)
	}
	if msg := validateUsteerSettings(kick, true); msg != "" {
		t.Fatalf("hard kick with ack unexpected error: %q", msg)
	}
	kvals := usteerConfigValues(kick)
	if kvals["assoc_steering"] != "1" || kvals["min_snr"] != "10" || kvals["roam_kick_delay"] != "5000" {
		t.Fatalf("hard kick config mismatch: %+v", kvals)
	}

	bad := def
	bad.RoamTriggerSNR = 30
	bad.RoamScanSNR = 20
	if msg := validateUsteerSettings(bad, false); !strings.Contains(msg, "exceed") {
		t.Fatalf("trigger > scan expected error, got %q", msg)
	}
}

func TestSuggestUsteerTuningAndAutoTuneStop(t *testing.T) {
	t.Parallel()
	now := advBase.Add(4 * 24 * time.Hour)
	set := defaultUsteerSettings()
	set.Enabled = true

	// Collecting data: fewer than 3 days / 10 roams -> nil.
	emptyIn := learnedInput{Advisor: advInput(nil)}
	if got := suggestUsteerTuning(emptyIn, set, nil, now); got != nil {
		t.Fatalf("expected nil while collecting data, got %+v", got)
	}

	// Build 8 days (auto-tune needs a week) with 4 clients and frequent bounces -> lowers roam_trigger_snr by 2.
	var hours []advisorHour
	var roams []advisorRoam
	for d := 0; d < 8; d++ {
		hours = append(hours,
			advisorHour{ClientID: "c1", DeviceID: "ap1", Hour: now.Add(-time.Duration(d*24+1) * time.Hour), Stats: statsOf(-60, 4, true).summary()},
			advisorHour{ClientID: "c2", DeviceID: "ap1", Hour: now.Add(-time.Duration(d*24+2) * time.Hour), Stats: statsOf(-60, 4, true).summary()},
			advisorHour{ClientID: "c3", DeviceID: "ap1", Hour: now.Add(-time.Duration(d*24+3) * time.Hour), Stats: statsOf(-60, 4, true).summary()},
		)
	}
	for i := 0; i < 4; i++ {
		base := now.Add(-time.Duration(i+1) * 12 * time.Hour)
		c := []string{"c1", "c2", "c3", "c4"}[i%4]
		roams = append(roams,
			advisorRoam{ClientID: c, From: "ap1", To: "ap2", At: base},
			advisorRoam{ClientID: c, From: "ap2", To: "ap1", At: base.Add(2 * time.Minute)},
			advisorRoam{ClientID: c, From: "ap1", To: "ap2", At: base.Add(5 * time.Minute)},
		)
	}
	bounceIn := learnedInput{Advisor: advInput(hours)}
	bounceIn.Advisor.Roams = roams
	sug := suggestUsteerTuning(bounceIn, set, nil, now)
	if sug == nil || sug.Setting != "roam_trigger_snr" || sug.NewValue != 18 {
		t.Fatalf("bounce suggestion = %+v, want roam_trigger_snr -> 18", sug)
	}

	// Cooldown: a step applied 24 h ago suppresses repeat suggestion on stale 30-day history.
	recentStep := now.Add(-24 * time.Hour)
	if again := suggestUsteerTuning(bounceIn, set, &recentStep, now); again != nil {
		t.Fatalf("expected cooldown to suppress repeat suggestion, got %+v", again)
	}

	// Bouncing and sticky together: the trigger is global, so either step worsens one. No advice.
	bothHours := append([]advisorHour{}, hours...)
	for d := 0; d < 8; d++ {
		h := now.Add(-time.Duration(d*24+4) * time.Hour)
		bothHours = append(bothHours,
			advisorHour{ClientID: "c4", DeviceID: "ap1", Hour: h, Stats: statsOf(-82, 4, true).summary()},
			advisorHour{ClientID: "c4", DeviceID: "ap2", Hour: h, Stats: statsOf(-60, 4, false).summary()},
		)
	}
	both := learnedInput{Advisor: advInput(bothHours)}
	both.Advisor.Roams = roams
	if got := suggestUsteerTuning(both, set, nil, now); got != nil {
		t.Fatalf("conflicting evidence must give no suggestion, got %+v", got)
	}

	// Verify applyUsteerSettingValue updates and enforces bounds.
	old, msg := applyUsteerSettingValue(&set, "roam_trigger_snr", 18)
	if msg != "" || old != 20 || set.RoamTriggerSNR != 18 {
		t.Fatalf("applyUsteerSettingValue = (%d, %q), set=%+v", old, msg, set)
	}
	if _, msg := applyUsteerSettingValue(&set, "roam_trigger_snr", 99); msg == "" {
		t.Fatal("expected out-of-range error")
	}

	// Sticky clients (without bounces): raises roam_trigger_snr by 2.
	stickySet := defaultUsteerSettings()
	stickySet.Enabled = true
	stickySet.RoamTriggerSNR = 18
	var stickyHours []advisorHour
	for d := 0; d < 8; d++ {
		h := now.Add(-time.Duration(d*24+1) * time.Hour)
		stickyHours = append(stickyHours,
			advisorHour{ClientID: "c1", DeviceID: "ap1", Hour: h, Stats: statsOf(-82, 4, true).summary()},
			advisorHour{ClientID: "c1", DeviceID: "ap2", Hour: h, Stats: statsOf(-60, 4, false).summary()},
			advisorHour{ClientID: "c2", DeviceID: "ap1", Hour: h.Add(-time.Hour), Stats: statsOf(-65, 4, true).summary()},
			advisorHour{ClientID: "c3", DeviceID: "ap1", Hour: h.Add(-2 * time.Hour), Stats: statsOf(-65, 4, true).summary()},
		)
	}
	var calmRoams []advisorRoam
	for i := 0; i < 10; i++ {
		calmRoams = append(calmRoams, advisorRoam{ClientID: []string{"c1", "c2", "c3"}[i%3], From: "ap1", To: "ap2", At: now.Add(-time.Duration(i+1) * 5 * time.Hour)})
	}
	stickyIn := learnedInput{Advisor: advInput(stickyHours)}
	stickyIn.Advisor.Roams = calmRoams
	sug = suggestUsteerTuning(stickyIn, stickySet, nil, now)
	if sug == nil || sug.Setting != "roam_trigger_snr" || sug.NewValue != 20 {
		t.Fatalf("sticky suggestion = %+v, want roam_trigger_snr -> 20", sug)
	}

	// shouldStopAutoTune pauses when post-step trouble rose significantly.
	stepTime := now.Add(-4 * 24 * time.Hour)
	worseHours := []advisorHour{}
	for d := 1; d <= 4; d++ {
		worseHours = append(worseHours,
			advisorHour{ClientID: "c1", DeviceID: "ap1", Hour: stepTime.Add(-time.Duration(d*24) * time.Hour), Stats: statsOf(-65, 4, true).summary()},
			advisorHour{ClientID: "c1", DeviceID: "ap1", Hour: stepTime.Add(time.Duration(d*24) * time.Hour), Stats: statsOf(-82, 4, true).summary()},
			advisorHour{ClientID: "c1", DeviceID: "ap2", Hour: stepTime.Add(time.Duration(d*24) * time.Hour), Stats: statsOf(-60, 4, false).summary()},
		)
	}
	stopIn := learnedInput{Advisor: advInput(worseHours)}
	history := []usteerTuningStep{{
		ID: 1, Source: "auto_tune", Status: "applied", Setting: "roam_trigger_snr", OldValue: "20", NewValue: "18", CreatedAt: stepTime,
	}}
	stop, reason := shouldStopAutoTune(history, nil, stopIn, now)
	if !stop || !strings.Contains(reason, "Auto-tune paused") {
		t.Fatalf("shouldStopAutoTune = (%v, %q), want pause", stop, reason)
	}
	// If paused after the step, re-enabling auto-tune must not re-fire on that historical step.
	pausedAt := stepTime.Add(3 * 24 * time.Hour)
	if stop, _ := shouldStopAutoTune(history, &pausedAt, stopIn, now); stop {
		t.Fatal("expected historical step before pausedAt to be ignored")
	}
}

func TestUsteerSetupOperationAndOutputParser(t *testing.T) {
	t.Parallel()
	vals := usteerConfigValues(defaultUsteerSettings())
	vals["bad key; rm -rf"] = "1"
	vals["roam_scan_snr"] = "25; id"
	op := usteerSetupOperation(vals)
	if op.Name != "opUsteerSetup" || len(op.Roles) != 1 || op.Roles[0] != "admin" {
		t.Fatalf("unexpected operation metadata: %+v", op)
	}
	if strings.Contains(op.command, "rm -rf") || strings.Contains(op.command, "id\n") {
		t.Fatalf("unsafe key/value leaked into command: %s", op.command)
	}
	if !strings.Contains(op.command, "opkg update") || !strings.Contains(op.command, "need=\"$need nrsyncd\"") {
		t.Fatalf("opkg update must run whenever either package is missing: %s", op.command)
	}
	if !strings.Contains(op.command, "no_wifi_radios=1") || !strings.Contains(op.command, "/sys/class/ieee80211") {
		t.Fatalf("usteerSetupOperation must skip devices without Wi-Fi radios: %s", op.command)
	}
	if !strings.Contains(op.command, "[ -f /etc/init.d/nrsyncd ]") || !strings.Contains(op.command, "need=\"$need umdns\"") {
		t.Fatalf("usteerSetupOperation must detect pre-installed nrsyncd and ensure umdns: %s", op.command)
	}
	if !strings.Contains(op.command, `ubus -t 3 call service list '\''{"name":"nrsyncd"}'\''`) || !strings.Contains(op.command, `"running": true`) {
		t.Fatalf("usteerSetupOperation must include procd service status fallback for nrsyncd: %s", op.command)
	}

	noWifi := parseUsteerSetupOutput("no_wifi_radios=1")
	if !noWifi.NoWifiRadios || noWifi.Status != "pending" || !strings.Contains(noWifi.Detail, "no Wi-Fi radios") {
		t.Fatalf("expected no_wifi_radios skip, got %+v", noWifi)
	}
	ok := parseUsteerSetupOutput("usteer_installed=1 usteer_running=1 nrsyncd_installed=1 nrsyncd_running=1 umdns_running=1 config_applied=1")
	if ok.Status != "ok" || !ok.UsteerRunning || !ok.NrsyncdRunning || !ok.UmdnsRunning || !ok.ConfigApplied {
		t.Fatalf("expected ok, got %+v", ok)
	}
	partial := parseUsteerSetupOutput("INSTALL_ERR:nrsyncd\nusteer_installed=1 usteer_running=1 nrsyncd_installed=0 nrsyncd_running=0 config_applied=1")
	if partial.Status != "partial" || !strings.Contains(partial.Detail, "Updates → Extra packages") || !strings.Contains(partial.Detail, "nrsyncd v1.0.5") || !strings.Contains(partial.Detail, "Package install errors: nrsyncd") {
		t.Fatalf("expected partial with actionable guidance + package install error, got %+v", partial)
	}
	stopped := parseUsteerSetupOutput("usteer_installed=1 usteer_running=1 nrsyncd_installed=1 nrsyncd_running=0 config_applied=1")
	if stopped.Status != "partial" || !strings.Contains(stopped.Detail, "installed but not running") {
		t.Fatalf("expected partial installed-but-not-running detail, got %+v", stopped)
	}
	failed := parseUsteerSetupOutput("usteer_installed=0 usteer_running=0 nrsyncd_installed=0 nrsyncd_running=0 config_applied=0")
	if failed.Status != "failed" {
		t.Fatalf("expected failed, got %+v", failed)
	}
}

func TestBuild11kWirelessItemsAndOptInGuard(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.w0":      "wifi-iface",
		"wireless.w0.mode": "ap",
		"wireless.w0.ssid": "Home",
	}
	itemsFull, notesFull := build11kWirelessItems(cfg, variantFull, nil)
	if len(itemsFull) != 2 || len(notesFull) != 0 {
		t.Fatalf("full wpad should stage ieee80211k+bss_transition, got %+v, notes=%v", itemsFull, notesFull)
	}
	for _, v := range []hostapdVariant{variantBasic, variantMini, variantUnknown} {
		items, notes := build11kWirelessItems(cfg, v, nil)
		if len(items) != 1 || items[0].Setting != "wireless.w0.ieee80211k" || items[0].Value != "1" {
			t.Fatalf("%s must write ONLY ieee80211k=1, got %+v", v, items)
		}
		if len(notes) == 0 {
			t.Fatalf("%s must include note explaining bss_transition was skipped", v)
		}
	}

	a := &app{}
	req := httptest.NewRequest(http.MethodPost, "/api/wifi/usteer/setup", strings.NewReader(`{"apply_wireless_11k":true,"acknowledge_wireless_opt_in":false}`))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u1", Role: "admin"}))
	rec := httptest.NewRecorder()
	a.setupWifiUsteer(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("apply_wireless_11k without opt-in ack returned %d, want 400", rec.Code)
	}
}

func TestUsteerHandlerRBAC(t *testing.T) {
	t.Parallel()
	if !canDo("readonly", "get_wifi_usteer") {
		t.Fatal("readonly should be allowed to view usteer settings")
	}
	for _, action := range []string{"put_wifi_usteer", "setup_wifi_usteer", "apply_wifi_usteer_tune", "undo_wifi_usteer_tune"} {
		for _, role := range []string{"readonly", "operator"} {
			if canDo(role, action) {
				t.Fatalf("role %s must not be allowed to %s", role, action)
			}
		}
		if !canDo("admin", action) {
			t.Fatalf("admin must be allowed to %s", action)
		}
	}

	a := &app{}
	for _, tc := range []struct {
		name   string
		method string
		body   string
		fn     http.HandlerFunc
	}{
		{"put", http.MethodPut, `{}`, a.putWifiUsteer},
		{"setup", http.MethodPost, `{}`, a.setupWifiUsteer},
		{"apply", http.MethodPost, `{}`, a.applyWifiUsteerTune},
		{"undo", http.MethodPost, ``, a.undoWifiUsteerTune},
	} {
		req := httptest.NewRequest(tc.method, "/api/wifi/usteer", strings.NewReader(tc.body))
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u1", Role: "operator"}))
		rec := httptest.NewRecorder()
		tc.fn(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s for operator returned %d, want 403", tc.name, rec.Code)
		}
	}
}

func TestSelectConfirmedNrsyncdSource(t *testing.T) {
	t.Parallel()
	if pm, arch := parseUsteerPkgEnv("pm=apk arch=aarch64_cortex-a53"); pm != "apk" || arch != "aarch64_cortex-a53" {
		t.Fatalf("parseUsteerPkgEnv = (%q, %q)", pm, arch)
	}
	if usteerPkgFormatForPM("apk") != "apk" || usteerPkgFormatForPM("opkg") != "ipk" || usteerPkgFormatForPM("unknown") != "" {
		t.Fatal("unexpected usteerPkgFormatForPM mapping")
	}

	tOld := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tNew := tOld.Add(time.Hour)
	candidates := []packageSource{
		{ID: 1, Name: "other", Status: "confirmed", Format: "apk", Arch: "all", ConfirmedAt: &tNew},
		{ID: 2, Name: "nrsyncd", Status: "pending", Format: "apk", Arch: "all", ConfirmedAt: &tNew},
		{ID: 3, Name: "nrsyncd", Status: "confirmed", Format: "ipk", Arch: "aarch64_cortex-a53", ConfirmedAt: &tNew},
		{ID: 4, Name: "nrsyncd", Status: "confirmed", Format: "apk", Arch: "x86_64", ConfirmedAt: &tNew},
		{ID: 5, Name: "nrsyncd", Status: "confirmed", Format: "apk", Arch: "all", ConfirmedAt: &tOld},
		{ID: 6, Name: "nrsyncd", Status: "confirmed", Format: "apk", Arch: "aarch64_cortex-a53", ConfirmedAt: &tNew},
	}

	got, ok := selectConfirmedNrsyncdSource(candidates, "apk", "aarch64_cortex-a53")
	if !ok || got.ID != 6 {
		t.Fatalf("selectConfirmedNrsyncdSource(apk, aarch64_cortex-a53) = (%+v, %v), want ID 6", got, ok)
	}
	gotNoarch, ok := selectConfirmedNrsyncdSource([]packageSource{
		{ID: 7, Name: "nrsyncd", Status: "confirmed", Format: "ipk", Arch: "noarch", ConfirmedAt: &tOld},
	}, "opkg", "mips_24kc")
	if !ok || gotNoarch.ID != 7 {
		t.Fatalf("selectConfirmedNrsyncdSource(opkg, mips_24kc) = (%+v, %v), want ID 7", gotNoarch, ok)
	}
	if _, ok := selectConfirmedNrsyncdSource(candidates, "opkg", "mips_24kc"); ok {
		t.Fatal("expected no match for mismatched arch")
	}
	if _, ok := selectConfirmedNrsyncdSource(candidates, "", "aarch64_cortex-a53"); ok {
		t.Fatal("expected no match for empty package manager")
	}
}

func TestPinnedNrsyncdOpsAndVerification(t *testing.T) {
	t.Parallel()
	if !strings.Contains(nrsyncdPinnedURL, "v"+nrsyncdVersion+".tar.gz") {
		t.Fatalf("unexpected pinned URL %q", nrsyncdPinnedURL)
	}
	if opNrsyncdStage.Class != operationWrite || !strings.Contains(opNrsyncdStage.command, "/tmp/.om-nrsyncd/nrsyncd.tar.gz") {
		t.Fatalf("unexpected opNrsyncdStage: %+v", opNrsyncdStage)
	}
	if opNrsyncdInstall.Class != operationWrite {
		t.Fatalf("opNrsyncdInstall must be write operation")
	}
	for _, want := range []string{
		nrsyncdPinnedSHA256,
		"/tmp/.om-nrsyncd/nrsyncd-" + nrsyncdVersion + "/scripts/install.sh",
		"--deps-auto-yes",
		"--no-start",
		"--add-sysupgrade",
		"rm -rf /tmp/.om-nrsyncd",
		"trap cleanup EXIT",
	} {
		if !strings.Contains(opNrsyncdInstall.command, want) {
			t.Fatalf("opNrsyncdInstall missing %q: %s", want, opNrsyncdInstall.command)
		}
	}
	if strings.Contains(opNrsyncdInstall.command, "--fix-wireless") {
		t.Fatalf("opNrsyncdInstall must never pass --fix-wireless: %s", opNrsyncdInstall.command)
	}
	if !strings.Contains(opNrsyncdCleanup.command, "rm -rf /tmp/.om-nrsyncd") {
		t.Fatalf("unexpected opNrsyncdCleanup: %s", opNrsyncdCleanup.command)
	}
	if !strings.Contains(usteerPkgEnvOperation.command, "opkg print-architecture") || usteerPkgEnvOperation.Class != operationRead {
		t.Fatalf("unexpected usteerPkgEnvOperation: %+v", usteerPkgEnvOperation)
	}

	if err := verifyPinnedNrsyncdTarball(nil); err == nil {
		t.Fatal("expected empty tarball to fail")
	}
	if err := verifyPinnedNrsyncdTarball([]byte("not-nrsyncd")); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected SHA-256 mismatch error, got %v", err)
	}
	if err := verifyPinnedNrsyncdTarball(bytes.Repeat([]byte("a"), nrsyncdMaxTarBytes+1)); err == nil {
		t.Fatal("expected oversized tarball to fail")
	}

	// Verify redirect host allowlist.
	for _, u := range []string{
		"https://github.com/Fail-Safe/nrsyncd/archive/refs/tags/v1.0.5.tar.gz",
		"https://codeload.github.com/Fail-Safe/nrsyncd/tar.gz/refs/tags/v1.0.5",
		"https://objects.githubusercontent.com/something",
	} {
		parsed, _ := url.Parse(u)
		if !nrsyncdRedirectAllowed(parsed) {
			t.Fatalf("expected %s to be allowed", u)
		}
	}
	for _, u := range []string{
		"http://github.com/a/b",
		"https://evil.example/a/b",
	} {
		parsed, _ := url.Parse(u)
		if nrsyncdRedirectAllowed(parsed) {
			t.Fatalf("expected %s to be refused", u)
		}
	}

	// Verify fetchPinnedNrsyncdTarball rejects bad hash and bad status from HTTP server.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad-hash" {
			_, _ = w.Write([]byte("wrong-payload"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	if _, err := fetchPinnedNrsyncdTarball(context.Background(), srv.Client(), srv.URL+"/missing"); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("expected HTTP 404 error, got %v", err)
	}
	if _, err := fetchPinnedNrsyncdTarball(context.Background(), srv.Client(), srv.URL+"/bad-hash"); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected SHA-256 mismatch from server, got %v", err)
	}

	// Sanity check pinned hash format (64 lowercase hex chars).
	if len(nrsyncdPinnedSHA256) != hex.EncodedLen(sha256.Size) {
		t.Fatalf("invalid pinned SHA-256 length: %d", len(nrsyncdPinnedSHA256))
	}
}

func TestParseUsteerSetupOutputGuardReasons(t *testing.T) {
	out := "INSTALL_ERR:usteer:feed INSTALL_ERR:nrsyncd:simulate usteer_installed=0 usteer_running=0 nrsyncd_installed=0 nrsyncd_running=0 config_applied=0"
	res := parseUsteerSetupOutput(out)
	if !strings.Contains(res.Detail, "usteer (the device could not reach its package feed") {
		t.Fatalf("detail hides reason: %q", res.Detail)
	}
	if strings.Contains(res.Detail, "nrsyncd (the package cannot") {
		t.Fatalf("nrsyncd feed miss must not be reported: %q", res.Detail)
	}
}

// A network marked "Never add roaming" never gets 802.11k or 802.11v from the opt-in.
func TestBuild11kSkipsExcludedNetwork(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{"wireless.a": "wifi-iface", "wireless.a.mode": "ap", "wireless.a.ssid": "Guest"}
	items, notes := build11kWirelessItems(cfg, variantFull, map[string]bool{"Guest": true})
	if len(items) != 0 || len(notes) != 1 {
		t.Fatalf("items %+v notes %v", items, notes)
	}
}

// usteer steers only networks that are not marked, and names cannot break the shell script.
func TestUsteerSteersOnlyUnmarkedNetworks(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{"wireless.a": "wifi-iface", "wireless.a.ssid": "Home", "wireless.b": "wifi-iface", "wireless.b.ssid": "Guest"}
	got := steerableSSIDs([]roamingDevice{{Cfg: cfg}}, map[string]bool{"Guest": true})
	if len(got) != 1 || got[0] != "Home" {
		t.Fatalf("steerable = %v", got)
	}
	if got := steerableSSIDs([]roamingDevice{{Cfg: cfg}}, map[string]bool{"Guest": true, "Home": true}); len(got) != 1 || got[0] != usteerNoNetwork {
		t.Fatalf("all marked must not mean steer all: %v", got)
	}
	name := `a'b "$(reboot)`
	script := "uci() { if [ \"$1\" = add_list ]; then printf '%s' \"${2#*=}\"; fi; return 0; }\n" + usteerSSIDListCommands([]string{name})
	out, err := exec.Command("sh", "-c", script).Output()
	if err != nil || string(out) != name {
		t.Fatalf("shell saw %q, err %v", out, err)
	}
	if strings.Contains(usteerSSIDListCommands([]string{name}), "'") {
		t.Fatal("the commands sit inside sh -c quotes and must hold no single quote")
	}
}

// usteer's default "aggressiveness" (3) follows a transition request with a forced disconnect.
func TestUsteerNeverKicksWithoutHardKick(t *testing.T) {
	set := defaultUsteerSettings()
	set.BandSteering, set.AskToMove = true, true
	vals := usteerConfigValues(set)
	if vals["aggressiveness"] != "1" || vals["load_kick_enabled"] != "0" || vals["probe_steering"] != "0" {
		t.Fatalf("vals = %v", vals)
	}
	cmd := usteerSetupOperation(vals).command
	if !strings.Contains(cmd, "grep -q aggressiveness /sbin/usteerd || uci set usteer.@usteer[0].roam_kick_delay=2147483647") {
		t.Fatalf("an usteer without aggressiveness must get an endless kick delay: %s", cmd)
	}
	set.HardKick = true
	if vals := usteerConfigValues(set); vals["aggressiveness"] != "3" || vals["load_kick_enabled"] != "" {
		t.Fatalf("hard kick keeps usteer's behaviour: %v", vals)
	}
	if strings.Contains(usteerSetupOperation(usteerConfigValues(set)).command, "2147483647") {
		t.Fatal("hard kick must keep its own delay")
	}
}

func TestUsteerConfigMatches(t *testing.T) {
	t.Parallel()
	vals := usteerConfigValues(defaultUsteerSettings())
	cfg := func(edit func(uciConfig)) uciConfig {
		c := uciConfig{"usteer.@usteer[0]": "usteer"}
		for k, v := range vals {
			c["usteer.@usteer[0]."+k] = v
		}
		if edit != nil {
			edit(c)
		}
		return c
	}
	const p = "usteer.@usteer[0]."
	for name, tc := range map[string]struct {
		cfg   uciConfig
		steer []string
		want  bool
	}{
		"applied":            {cfg(nil), nil, true},
		"no usteer config":   {uciConfig{}, nil, false},
		"changed value":      {cfg(func(c uciConfig) { c[p+"roam_trigger_snr"] = "1" }), nil, false},
		"older usteer":       {cfg(func(c uciConfig) { c[p+"roam_kick_delay"] = "2147483647" }), nil, true},
		"opt-out not set":    {cfg(nil), []string{"Home"}, false},
		"opt-out set":        {cfg(func(c uciConfig) { c[p+"om_ssid_list"], c[p+"ssid_list"] = "1", "B\nA" }), []string{"A", "B"}, true},
		"opt-out now lifted": {cfg(func(c uciConfig) { c[p+"om_ssid_list"] = "1" }), nil, false},
	} {
		if got := usteerConfigMatches(tc.cfg, vals, tc.steer); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

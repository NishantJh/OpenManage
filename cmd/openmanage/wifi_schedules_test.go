package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestWifiScheduleValidationAndCrontab(t *testing.T) {
	if _, msg := normalizeScheduleWindows([]wifiScheduleWindow{{Days: []int{1, 2, 1}, Start: "07:00", End: "22:30"}}); msg != "" {
		t.Fatalf("valid window failed: %q", msg)
	}
	if _, msg := normalizeScheduleWindows([]wifiScheduleWindow{{Days: []int{8}, Start: "07:00", End: "22:30"}}); msg == "" {
		t.Fatal("invalid weekday must be refused")
	}
	if _, msg := normalizeScheduleWindows([]wifiScheduleWindow{{Days: []int{1}, Start: "25:00", End: "22:30"}}); msg == "" {
		t.Fatal("invalid start clock must be refused")
	}
	if _, msg := normalizeScheduleWindows([]wifiScheduleWindow{{Days: []int{1}, Start: "08:00", End: "08:00"}}); msg == "" {
		t.Fatal("identical start/end must be refused")
	}

	slug := wifiScheduleSlug("GuestNet")
	if len(slug) != 16 {
		t.Fatalf("unexpected slug %q", slug)
	}
	now := time.Date(2026, 11, 23, 8, 0, 0, 0, time.UTC) // Monday
	pauseAt := now.Add(2 * time.Hour)                    // 10:00 UTC -> inside [07:30..21:15]
	block := renderWifiScheduleCrontabBlock(slug, []string{"wifinet1", "bad; rm -rf"}, true, []wifiScheduleWindow{
		{Days: []int{1, 5}, Start: "07:30", End: "21:15"},
	}, &pauseAt, time.UTC, now)
	for _, line := range strings.Split(block, "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		if strings.Contains(line, "#") {
			t.Fatalf("a cron command must not contain # (BusyBox crond cuts it): %s", line)
		}
	}
	if !strings.Contains(block, wifiScheduleTagPrefix+slug) || !strings.Contains(block, wifiScheduleTagEnd+slug) {
		t.Fatalf("missing begin/end tags: %s", block)
	}
	if strings.Contains(block, "rm -rf") || !strings.Contains(block, "/sbin/uci set wireless.wifinet1.disabled=0") || !strings.Contains(block, "/sbin/uci set wireless.wifinet1.disabled=1") {
		t.Fatalf("unexpected crontab block: %s", block)
	}
	if !strings.Contains(block, "/var/run/rpcd/snapshot-files") || strings.Contains(block, "%") {
		t.Fatalf("cron toggle must wait on pending rpcd rollback and hold no percent sign: %s", block)
	}
	if !strings.Contains(block, ": ompause_"+slug) || !strings.Contains(block, "grep -v 'ompause_"+slug+"'") {
		t.Fatalf("expected self-removing pause line in crontab block: %s", block)
	}

	// Overnight windows must deduplicate and sort off-days, convert pause times to device local TZ,
	// and skip the pause resume line when pausedUntil falls inside an off-window.
	nyLoc := time.FixedZone("EST", -5*3600)
	if loc := scheduleDeviceLocation(uciConfig{"system.@system[0].zonename": "UTC"}); loc.String() != "UTC" {
		t.Fatalf("expected UTC location, got %v", loc)
	}
	overnight := renderWifiScheduleCrontabBlock(slug, []string{"wifinet1"}, true, []wifiScheduleWindow{
		{Days: []int{6, 5, 5}, Start: "22:00", End: "06:00"},
	}, &pauseAt, nyLoc, now)
	if !strings.Contains(overnight, "0 6 * * 0,6 ") {
		t.Fatalf("expected sorted deduped overnight off-days 0,6, got:\n%s", overnight)
	}
	if strings.Contains(overnight, "ompause_") {
		t.Fatalf("pause resuming at 05:00 local Mon (outside Sat/Fri 22:00-06:00) must not emit resume cron: %s", overnight)
	}
	activeResume := time.Date(2026, 11, 28, 4, 30, 0, 0, time.UTC) // Fri 23:30 EST -> inside Fri 22:00-06:00
	overnightPaused := renderWifiScheduleCrontabBlock(slug, []string{"wifinet1"}, true, []wifiScheduleWindow{
		{Days: []int{5}, Start: "22:00", End: "06:00"},
	}, &activeResume, nyLoc, time.Date(2026, 11, 28, 3, 0, 0, 0, time.UTC))
	if !strings.Contains(overnightPaused, "30 23 27 11 * ") || !strings.Contains(overnightPaused, "ompause_"+slug) {
		t.Fatalf("expected EST-converted self-removing pause line (23:30 Nov 27), got:\n%s", overnightPaused)
	}

	// Disabled + no pause removes the block cleanly.
	if empty := renderWifiScheduleCrontabBlock(slug, []string{"wifinet1"}, false, nil, nil, time.UTC, now); empty != "" {
		t.Fatalf("expected empty block when disabled and unpaused, got %q", empty)
	}

	// Verify BusyBox word safety and roles on wifiScheduleApplyOperation.
	dis := true
	op := wifiScheduleApplyOperation(slug, []string{"wifinet1"}, &dis)
	if op.Name != "opWifiSchedule" || len(op.Roles) != 1 || op.Roles[0] != "admin" {
		t.Fatalf("unexpected operation meta: %+v", op)
	}
	if !strings.Contains(op.command, "awk -v") || !strings.Contains(op.command, `uci set "wireless.wifinet1.disabled=1"`) {
		t.Fatalf("unexpected apply script: %s", op.command)
	}
	for _, w := range regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`).FindAllString(op.command, -1) {
		if w == "perl" || w == "python" || w == "systemctl" || w == "bash" {
			t.Fatalf("disallowed non-BusyBox tool %q in %s", w, op.command)
		}
	}
}

func TestWifiScheduleRBAC(t *testing.T) {
	if !canDo("readonly", "get_wifi_schedules") {
		t.Fatal("readonly should be allowed to list schedules")
	}
	for _, act := range []string{"put_wifi_schedule", "delete_wifi_schedule", "apply_wifi_schedule", "pause_wifi_schedule", "resume_wifi_schedule"} {
		for _, role := range []string{"readonly", "operator"} {
			if canDo(role, act) {
				t.Fatalf("%s must not be allowed for %s", act, role)
			}
		}
	}
	a := &app{}
	req := httptest.NewRequest(http.MethodPut, "/api/wifi/schedules/Guest", strings.NewReader(`{}`))
	req.SetPathValue("ssid", "Guest")
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u1", Role: "operator"}))
	rec := httptest.NewRecorder()
	a.putWifiSchedule(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("operator PUT returned %d, want 403", rec.Code)
	}

	// Verify ServeMux decodes SSIDs containing spaces and rejects out-of-range duration_minutes.
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/wifi/schedules/{ssid}/pause", a.pauseWifiSchedule)
	req2 := httptest.NewRequest(http.MethodPost, "/api/wifi/schedules/Guest%20WiFi/pause", strings.NewReader(`{"duration_minutes":5}`))
	req2 = req2.WithContext(context.WithValue(req2.Context(), userContextKey, authUser{ID: "u1", Role: "admin"}))
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusBadRequest {
		t.Fatalf("out-of-range duration_minutes returned %d, want 400: %s", rec2.Code, rec2.Body.String())
	}
}

func TestScheduleClockWarningFromCfg(t *testing.T) {
	if w := scheduleClockWarningFromCfg(uciConfig{"system.@system[0].zonename": "UTC", "system.ntp.enabled": "1"}); w != "" {
		t.Fatalf("expected no clock warning with NTP + zonename, got %q", w)
	}
	w := scheduleClockWarningFromCfg(uciConfig{"system.ntp.enabled": "0"})
	if !strings.Contains(w, "NTP client is disabled") || !strings.Contains(w, "timezone is not explicitly set") {
		t.Fatalf("expected both clock warning reasons, got %q", w)
	}
}

func TestScheduledWifiToggleNotFlaggedAsDrift(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	apID := ids["AP1"]

	baseExport := `package system
config system
	option hostname 'AP1'
	option zonename 'UTC'
config timeserver 'ntp'
	option enabled '1'

package network
config interface 'lan'
	option proto 'static'

package wireless
config wifi-device 'radio0'
	option band '2g'
config wifi-iface 'wifinet1'
	option device 'radio0'
	option mode 'ap'
	option ssid 'Guest WiFi'
	option disabled '0'
`
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourcePoll, apID, "", false, baseExport); fail != nil {
		t.Fatalf("baseline ingest failed: %+v", fail)
	}

	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_schedules(ssid, enabled, windows) VALUES('Guest WiFi', TRUE, '[]'::jsonb)`); err != nil {
		t.Fatalf("insert schedule: %v", err)
	}

	cronDisabledExport := strings.Replace(baseExport, "option disabled '0'", "option disabled '1'", 1)
	res, fail := a.ingestConfigExportAs(ctx, ingestSourceOutsideChange, apID, "", false, cronDisabledExport)
	if fail != nil {
		t.Fatalf("scheduled toggle ingest failed: %+v", fail)
	}
	if res.Snapshot.Drift {
		t.Fatalf("expected scheduled toggle not to set drift=true")
	}

	outsideExport := strings.Replace(cronDisabledExport, "option hostname 'AP1'", "option hostname 'Tampered'", 1)
	res2, fail := a.ingestConfigExportAs(ctx, ingestSourceOutsideChange, apID, "", false, outsideExport)
	if fail != nil {
		t.Fatalf("outside change ingest failed: %+v", fail)
	}
	if !res2.Snapshot.Drift {
		t.Fatalf("expected non-schedule outside change to set drift=true")
	}
}

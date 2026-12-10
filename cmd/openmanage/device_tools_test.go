package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidToolTarget(t *testing.T) {
	t.Parallel()
	valid := []string{"1.1.1.1", "192.168.1.1", "2606:4700:4700::1111", "one.one.one.one", "router.lan", "a-b_c"}
	for _, target := range valid {
		if !validToolTarget(target) {
			t.Errorf("%q should be a valid target", target)
		}
	}
	invalid := []string{"", " ", "1.1.1.1; reboot", "a b", "a|b", "$(reboot)", "`id`", "-c 10", "a'b", `a"b`, "a/b", "a\nb", strings.Repeat("a", 254)}
	for _, target := range invalid {
		if validToolTarget(target) {
			t.Errorf("%q should be refused", target)
		}
	}
}

func TestToolRateLimitIsPerUser(t *testing.T) {
	// Serial: the test swaps a package-level variable.
	toolRuns = newSendRateLimiter(2, time.Minute)
	now := time.Now()
	if ok, _ := toolRuns.allow("user-a", now); !ok {
		t.Fatal("first run should be allowed")
	}
	if ok, _ := toolRuns.allow("user-a", now); !ok {
		t.Fatal("second run should be allowed")
	}
	if ok, retry := toolRuns.allow("user-a", now); ok || retry <= 0 {
		t.Fatalf("third run = (%v, %v), want refused with a retry delay", ok, retry)
	}
	if ok, _ := toolRuns.allow("user-b", now); !ok {
		t.Fatal("another user must have its own budget")
	}
	toolRuns = newSendRateLimiter(toolRunsPerMinute, time.Minute)
}

func TestToolCommandsKeepTheTargetOnStdin(t *testing.T) {
	t.Parallel()
	for name, op := range deviceToolOperations {
		if !strings.Contains(op.command, `case "$t"`) || !strings.Contains(op.command, `"$t"`) {
			t.Errorf("%s: command must gate and quote $t", name)
		}
		if strings.Contains(op.command, "${t}") {
			t.Errorf("%s: the target must stay quoted as $t", name)
		}
		if op.Roles[0] != "admin" && op.Roles[0] != "operator" || op.Class != operationRead {
			t.Errorf("%s: class/roles = %v %v, want read and operator", name, op.Class, op.Roles)
		}
	}
}

func TestParseLocatePrevious(t *testing.T) {
	t.Parallel()
	if got := parseLocatePrevious("noise\nprevious=timer\n"); got != "timer" {
		t.Fatalf("previous = %q", got)
	}
	if got := parseLocatePrevious("previous=none"); got != "none" {
		t.Fatalf("none = %q", got)
	}
	if got := parseLocatePrevious(""); got != "" {
		t.Fatalf("empty = %q", got)
	}
}

func TestLocateDeviceClaimsDirectOpAndReleasesOnError(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	devID := ids["AP1"]
	a.ingestBoardFacts(ctx, ingestSourcePoll, devID, boardLayout{Known: true, SwitchKind: "none", LEDs: []boardLED{{Name: "green:status", Role: "running", Trigger: "default-on"}}})
	// Hold a locate claim and verify a second locate returns 409 Conflict.
	release, busy, err := claimDirectOp(ctx, a.db, devID, "locate")
	if err != nil || busy != "" {
		t.Fatalf("initial claim: busy=%q err=%v", busy, err)
	}
	// A firmware flash or another direct op sees the device as busy while locate runs.
	_, busy2, err := claimDirectOp(ctx, a.db, devID, "firmware")
	if err != nil || busy2 == "" {
		t.Fatalf("concurrent claim must be refused: busy=%q err=%v", busy2, err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/devices/"+devID+"/locate", strings.NewReader(`{}`))
	req.SetPathValue("id", devID)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: "admin"}))
	rec := httptest.NewRecorder()
	a.locateDevice(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("locate while claimed: status %d body %s", rec.Code, rec.Body.String())
	}
	release()

	// After release, locate claims, fails at SSH (no reachable host), and releases the claim.
	req2 := httptest.NewRequest(http.MethodPost, "/api/devices/"+devID+"/locate", strings.NewReader(`{}`))
	req2.SetPathValue("id", devID)
	req2 = req2.WithContext(context.WithValue(req2.Context(), userContextKey, authUser{ID: "u", Role: "admin"}))
	rec2 := httptest.NewRecorder()
	a.locateDevice(rec2, req2)
	if rec2.Code == http.StatusConflict {
		t.Fatalf("locate after release should not 409: %d %s", rec2.Code, rec2.Body.String())
	}
	var active int
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM device_direct_ops WHERE device_id=$1`, devID).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active != 0 {
		t.Fatalf("device_direct_ops leaked %d row(s) after error", active)
	}
}

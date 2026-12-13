package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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
	if got := parseLocateRestore("noise\nprevious=timer\n").Trigger; got != "timer" {
		t.Fatalf("previous = %q", got)
	}
	if got := parseLocateRestore("previous=none").Trigger; got != "none" {
		t.Fatalf("none = %q", got)
	}
	if got := parseLocateRestore("").Trigger; got != "" {
		t.Fatalf("empty = %q", got)
	}
	st := parseLocateRestore("previous=none\nbrightness=1\nmulti_intensity=255 128 0\n")
	if st.Trigger != "none" || st.Brightness != "1" || st.MultiIntensity != "255 128 0" {
		t.Fatalf("restore = %+v", st)
	}
	bad := parseLocateRestore("previous=none;rm\nbrightness=1;x\nmulti_intensity=1;2\n")
	if bad.Trigger != "" || bad.Brightness != "" || bad.MultiIntensity != "" {
		t.Fatalf("invalid values must be dropped: %+v", bad)
	}
}

// fakeJSONFilterBin writes a tiny POSIX sh jsonfilter shim into dir so locateStartOperation
// and stopLocateOperation can run unmodified against a fake sysfs directory on any Linux host.
func fakeJSONFilterBin(t *testing.T) string {
	t.Helper()
	binDir := t.TempDir()
	script := `#!/bin/sh
# Minimal jsonfilter -e '@.<key>' shim for unit tests.
key=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "-e" ]; then key="${2#@.}"; shift 2; else shift; fi
done
input=$(cat)
python3 -c 'import json,sys
d=json.loads(sys.argv[1])
v=d.get(sys.argv[2],"")
if v != "":
    sys.stdout.write(str(v))
' "$input" "$key"
`
	p := filepath.Join(binDir, "jsonfilter")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return binDir
}

func runLocateShell(t *testing.T, binDir, sysfsDir, rawCmd string, payload map[string]string, syncSleep bool) (string, error) {
	t.Helper()
	cmdText := strings.ReplaceAll(rawCmd, "/sys/class/leds", sysfsDir)
	if syncSleep {
		// Replace the 30 s background sleep with a synchronous 0 s restore so the test observes
		// the restored sysfs files deterministically without waiting 30 s.
		cmdText = strings.ReplaceAll(cmdText, "sleep 30;", "sleep 0;")
		cmdText = strings.ReplaceAll(cmdText, ") >/dev/null 2>&1 &", ") >/dev/null 2>&1;")
	}
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", cmdText)
	cmd.Stdin = strings.NewReader(string(b) + "\n")
	cmd.Env = append(os.Environ(), "PATH="+binDir+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestLocateCommandsRestoreBrightnessAndMultiIntensity(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 needed for jsonfilter test shim")
	}
	binDir := fakeJSONFilterBin(t)

	// Case 1: power LED with trigger=none, brightness=1, no multi_intensity (AX23 regression).
	t.Run("none trigger restores brightness without multi_intensity", func(t *testing.T) {
		sysfs := t.TempDir()
		ledDir := filepath.Join(sysfs, "green:power")
		if err := os.MkdirAll(ledDir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(ledDir, "trigger"), []byte("[none] timer default-on\n"), 0o644)
		_ = os.WriteFile(filepath.Join(ledDir, "brightness"), []byte("1\n"), 0o644)
		_ = os.WriteFile(filepath.Join(ledDir, "delay_on"), []byte("0\n"), 0o644)
		_ = os.WriteFile(filepath.Join(ledDir, "delay_off"), []byte("0\n"), 0o644)

		out, err := runLocateShell(t, binDir, sysfs, locateStartOperation.command, map[string]string{"led": "green:power"}, true)
		if err != nil {
			t.Fatalf("start failed: %v (%s)", err, out)
		}
		st := parseLocateRestore(out)
		if st.Trigger != "none" || st.Brightness != "1" || st.MultiIntensity != "" {
			t.Fatalf("parsed restore = %+v (out=%q)", st, out)
		}
		trig, _ := os.ReadFile(filepath.Join(ledDir, "trigger"))
		bri, _ := os.ReadFile(filepath.Join(ledDir, "brightness"))
		if strings.TrimSpace(string(trig)) != "none" || strings.TrimSpace(string(bri)) != "1" {
			t.Fatalf("after auto-restore: trigger=%q brightness=%q", trig, bri)
		}

		// Simulate kernel zeroing brightness on trigger change, then Stop restores brightness=1.
		_ = os.WriteFile(filepath.Join(ledDir, "trigger"), []byte("none [timer]\n"), 0o644)
		_ = os.WriteFile(filepath.Join(ledDir, "brightness"), []byte("0\n"), 0o644)
		stopOut, err := runLocateShell(t, binDir, sysfs, stopLocateOperation.command, map[string]string{
			"led": "green:power", "trigger": st.Trigger, "brightness": st.Brightness,
		}, false)
		if err != nil || !strings.Contains(stopOut, "restored") {
			t.Fatalf("stop failed: %v (%s)", err, stopOut)
		}
		trig, _ = os.ReadFile(filepath.Join(ledDir, "trigger"))
		bri, _ = os.ReadFile(filepath.Join(ledDir, "brightness"))
		if strings.TrimSpace(string(trig)) != "none" || strings.TrimSpace(string(bri)) != "1" {
			t.Fatalf("after stop: trigger=%q brightness=%q", trig, bri)
		}
	})

	// Case 2: multicolor LED with multi_intensity file present.
	t.Run("none trigger restores multi_intensity and brightness", func(t *testing.T) {
		sysfs := t.TempDir()
		ledDir := filepath.Join(sysfs, "rgb:status")
		if err := os.MkdirAll(ledDir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(ledDir, "trigger"), []byte("[none] timer\n"), 0o644)
		_ = os.WriteFile(filepath.Join(ledDir, "brightness"), []byte("255\n"), 0o644)
		_ = os.WriteFile(filepath.Join(ledDir, "multi_intensity"), []byte("255 128 0\n"), 0o644)
		_ = os.WriteFile(filepath.Join(ledDir, "delay_on"), []byte("0\n"), 0o644)
		_ = os.WriteFile(filepath.Join(ledDir, "delay_off"), []byte("0\n"), 0o644)

		out, err := runLocateShell(t, binDir, sysfs, locateStartOperation.command, map[string]string{"led": "rgb:status"}, true)
		if err != nil {
			t.Fatalf("start failed: %v (%s)", err, out)
		}
		st := parseLocateRestore(out)
		if st.Trigger != "none" || st.Brightness != "255" || st.MultiIntensity != "255 128 0" {
			t.Fatalf("parsed restore = %+v", st)
		}
		_ = os.WriteFile(filepath.Join(ledDir, "brightness"), []byte("0\n"), 0o644)
		_ = os.WriteFile(filepath.Join(ledDir, "multi_intensity"), []byte("0 0 0\n"), 0o644)
		if stopOut, err := runLocateShell(t, binDir, sysfs, stopLocateOperation.command, map[string]string{
			"led": "rgb:status", "trigger": st.Trigger, "brightness": st.Brightness, "multi_intensity": st.MultiIntensity,
		}, false); err != nil || !strings.Contains(stopOut, "restored") {
			t.Fatalf("stop failed: %v (%s)", err, stopOut)
		}
		bri, _ := os.ReadFile(filepath.Join(ledDir, "brightness"))
		mi, _ := os.ReadFile(filepath.Join(ledDir, "multi_intensity"))
		if strings.TrimSpace(string(bri)) != "255" || strings.TrimSpace(string(mi)) != "255 128 0" {
			t.Fatalf("after stop: brightness=%q multi_intensity=%q", bri, mi)
		}
	})

	// Case 3: non-none trigger (e.g. netdev) must NOT overwrite brightness.
	t.Run("non-none trigger leaves brightness untouched", func(t *testing.T) {
		sysfs := t.TempDir()
		ledDir := filepath.Join(sysfs, "green:wan")
		if err := os.MkdirAll(ledDir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(ledDir, "trigger"), []byte("none [timer]\n"), 0o644)
		_ = os.WriteFile(filepath.Join(ledDir, "brightness"), []byte("0\n"), 0o644)
		if stopOut, err := runLocateShell(t, binDir, sysfs, stopLocateOperation.command, map[string]string{
			"led": "green:wan", "trigger": "netdev", "brightness": "1",
		}, false); err != nil || !strings.Contains(stopOut, "restored") {
			t.Fatalf("stop failed: %v (%s)", err, stopOut)
		}
		trig, _ := os.ReadFile(filepath.Join(ledDir, "trigger"))
		bri, _ := os.ReadFile(filepath.Join(ledDir, "brightness"))
		if strings.TrimSpace(string(trig)) != "netdev" || strings.TrimSpace(string(bri)) != "0" {
			t.Fatalf("non-none trigger should not write brightness: trigger=%q brightness=%q", trig, bri)
		}
	})

	// Case 4: shell case guards reject invalid characters.
	t.Run("shell case rejects unsafe inputs", func(t *testing.T) {
		sysfs := t.TempDir()
		ledDir := filepath.Join(sysfs, "green:power")
		_ = os.MkdirAll(ledDir, 0o755)
		for _, payload := range []map[string]string{
			{"led": "../etc", "trigger": "none"},
			{"led": "green:power", "trigger": "none;id"},
			{"led": "green:power", "trigger": "none", "brightness": "1;id"},
			{"led": "green:power", "trigger": "none", "multi_intensity": "1;id"},
		} {
			if _, err := runLocateShell(t, binDir, sysfs, stopLocateOperation.command, payload, false); err == nil {
				t.Fatalf("expected shell case refusal for %+v", payload)
			}
		}
	})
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

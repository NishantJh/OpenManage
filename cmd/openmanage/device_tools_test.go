package main

import (
	"strings"
	"testing"
	"time"
)

func TestValidToolTarget(t *testing.T) {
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
	toolRuns = newSendRateLimiter(2, time.Minute)
	t.Cleanup(func() { toolRuns = newSendRateLimiter(toolRunsPerMinute, time.Minute) })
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
}

func TestLocateActiveRefusesASecondStart(t *testing.T) {
	locateRestores.Lock()
	locateRestores.byDevice = map[string]locateRestore{}
	locateRestores.Unlock()
	t.Cleanup(func() {
		locateRestores.Lock()
		locateRestores.byDevice = map[string]locateRestore{}
		locateRestores.Unlock()
	})
	now := time.Now()
	locateRestores.Lock()
	locateRestores.byDevice["d1"] = locateRestore{prev: "none", until: now.Add(20 * time.Second)}
	locateRestores.Unlock()
	if left, active := locateActive("d1", now); !active || left <= 0 {
		t.Fatalf("active locate = (%v, %v), want active with time left", left, active)
	}
	if _, active := locateActive("d1", now.Add(21*time.Second)); active {
		t.Fatal("an expired locate must not count as active")
	}
	if _, active := locateActive("d1", now.Add(21*time.Second)); active {
		t.Fatal("expired state must be cleared")
	}
}

func TestToolCommandsKeepTheTargetOnStdin(t *testing.T) {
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

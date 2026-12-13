package main

import (
	"strings"
	"testing"
)

func TestKickPatterns(t *testing.T) {
	for _, ok := range []string{"phy0-ap0", "wlan1", "phy1-ap0.1"} {
		if !kickIfacePattern.MatchString(ok) {
			t.Errorf("interface %q should pass", ok)
		}
	}
	for _, bad := range []string{"", "a b", "a;b", "$(x)", "a\"b", strings.Repeat("a", 33)} {
		if kickIfacePattern.MatchString(bad) {
			t.Errorf("interface %q should fail", bad)
		}
	}
	if !kickMACPattern.MatchString("aa:bb:cc:00:11:22") || kickMACPattern.MatchString("AA:BB:CC:00:11:22") || kickMACPattern.MatchString("aa:bb:cc:00:11") {
		t.Error("MAC pattern must take lower-case colon form only")
	}
}

func TestKickOperationIsFixedAndGated(t *testing.T) {
	op := kickClientOperation
	if op.Class != operationWrite {
		t.Fatal("kick is a write operation")
	}
	for _, want := range []string{`del_client`, `"reason\":5`, `$((b*1000))`, `*[!A-Za-z0-9_.-]*) exit 2`, `*[!0-9a-f:]*) exit 2`} {
		if !strings.Contains(op.command, want) {
			t.Errorf("command lacks %q", want)
		}
	}
}

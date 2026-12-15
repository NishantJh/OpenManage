package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseRestoreExpect(t *testing.T) {
	e := parseRestoreExpect("radio=radio1\nradio=radio0\ndnsmasq=1\nnoise\n")
	if len(e.Radios) != 2 || e.Radios[0] != "radio0" || !e.Dnsmasq {
		t.Fatalf("%+v", e)
	}
	if e := parseRestoreExpect(""); len(e.Radios) != 0 || e.Dnsmasq {
		t.Fatalf("empty: %+v", e)
	}
}

func TestRestoreHealthProblem(t *testing.T) {
	good := applyWANProbe{Known: true, GatewayOK: true, PublicOK: true, DNSOK: true}
	exp := restoreExpect{Radios: []string{"radio0", "radio1"}, Dnsmasq: true}
	up := applyHealth{DnsmasqKnown: true, DnsmasqRunning: true, RadiosKnown: true, RadiosUp: map[string]bool{"radio0": true, "radio1": true}}
	if got := restoreHealthProblem(exp, up, good, good); got != "" {
		t.Fatalf("healthy: %q", got)
	}
	down := up
	down.RadiosUp = map[string]bool{"radio0": true, "radio1": false}
	down.DnsmasqRunning = false
	got := restoreHealthProblem(exp, down, good, applyWANProbe{Known: true, GatewayOK: true})
	for _, want := range []string{"dnsmasq", "radio1", "internet"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	// A radio the config does not expect, or a line that was down before, is not blamed.
	if got := restoreHealthProblem(restoreExpect{}, down, applyWANProbe{Known: true}, applyWANProbe{Known: true}); got != "" {
		t.Fatalf("not expected: %q", got)
	}
}

func TestSafetyBackupNote(t *testing.T) {
	sb := safetyBackup{ID: "x", CapturedAt: time.Date(2026, 12, 15, 7, 0, 0, 0, time.UTC)}
	if n := sb.note(false); !strings.Contains(n, "2026-12-15 07:00 UTC") || !strings.Contains(n, "restore it from Backups") {
		t.Fatal(n)
	}
	if !strings.Contains(sb.note(true), "kept as the backup") {
		t.Fatal(sb.note(true))
	}
	if (safetyBackup{}).note(true) != "" {
		t.Fatal("no backup, no note")
	}
}

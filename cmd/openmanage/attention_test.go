package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSortAttentionSeverityThenAge(t *testing.T) {
	old := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	recent := old.Add(48 * time.Hour)
	items := []attentionItem{
		{Key: "note-new", Severity: "note", Since: recent, Title: "A note"},
		{Key: "warning-new", Severity: "warning", Since: recent, Title: "A warning"},
		{Key: "warning-old", Severity: "warning", Since: old, Title: "An old warning"},
		{Key: "problem", Severity: "problem", Since: recent, Title: "A problem"},
	}
	got := sortAttention(items)
	want := []string{"problem", "warning-old", "warning-new", "note-new"}
	for i, key := range want {
		if got[i].Key != key {
			t.Fatalf("position %d = %q, want %q (all: %+v)", i, got[i].Key, key, got)
		}
	}
}

func TestAttentionKeyPattern(t *testing.T) {
	valid := []string{
		"device_offline:550e8400-e29b-41d4-a716-446655440000",
		"best_practice:550e8400-e29b-41d4-a716-446655440000:wifi_open[radio0]",
		"ipam_pool:550e8400-e29b-41d4-a716-446655440000:192.168.1.0_24",
	}
	for _, key := range valid {
		if !attentionKeyRe.MatchString(key) {
			t.Fatalf("valid key rejected: %q", key)
		}
	}
	invalid := []string{"", ":leading", "with space", "with/slash", strings.Repeat("a", 201)}
	for _, key := range invalid {
		if attentionKeyRe.MatchString(key) {
			t.Fatalf("invalid key accepted: %q", key)
		}
	}
	if got := attentionKeyPart("192.168.1.0/24"); got != "192.168.1.0_24" {
		t.Fatalf("key part = %q", got)
	}
	if got := attentionKeyPart("  "); got != "unknown" {
		t.Fatalf("empty key part = %q", got)
	}
}

func TestAttentionDismissedJSONIsFlat(t *testing.T) {
	until := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	body, err := json.Marshal(attentionDismissed{
		attentionItem:  attentionItem{Key: "device_offline:x", Title: "Offline"},
		DismissedUntil: until,
	})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got["key"] != "device_offline:x" || got["dismissed_until"] == nil || got["title"] != "Offline" {
		t.Fatalf("dismissed JSON = %s", body)
	}
}

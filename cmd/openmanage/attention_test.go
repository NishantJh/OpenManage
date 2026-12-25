package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSortAttentionSeverityThenAge(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	valid := []string{
		"device_offline:550e8400-e29b-41d4-a716-446655440000",
		"best_practice:550e8400-e29b-41d4-a716-446655440000:wifi_open[radio0]",
		"ipam_pool:550e8400-e29b-41d4-a716-446655440000:192.168.1.0_24",
		"advisor:sticky_clients:Living_room_AP,Upstairs_AP",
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

func TestAdvisorAttentionItems(t *testing.T) {
	t.Parallel()
	from := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	to := from.Add(6 * time.Hour)
	client := advisorClientRef{ID: "c1", Label: "Pixel 8", MACHint: "…:ab"}
	suggestion := func(code, kind, severity, title string, devices ...string) advisorSuggestion {
		return advisorSuggestion{
			Code: code, Kind: kind, Severity: severity, Title: title, Detail: "detail for " + code,
			Devices: devices,
			Evidence: advisorEvidence{From: from, To: to, ClientCount: 1,
				Clients: []advisorClientRef{client},
				Figures: []advisorFigure{{Label: "Figure", Value: 12, Unit: "dBm"}}},
		}
	}
	report := advisorReport{From: from, To: to, Suggestions: []advisorSuggestion{
		suggestion("sticky_clients", "setting", "warning", "Sticky", "B", "A"),
		suggestion("ap_overlap", "setting", "note", "Overlap", "A"),
		suggestion("ping_pong", "setting", "warning", "Ping pong", "A", "B"),
		suggestion("channel_clash", "setting", "note", "Channel", "A"),
		suggestion("sticky_clients", "physical", "warning", "Physical", "A"),
		suggestion("weak_coverage", "setting", "note", "Coverage", "A"),
	}}
	items := advisorAttentionItems(report, to)
	if len(items) != 4 {
		t.Fatalf("items = %d, want 4: %+v", len(items), items)
	}
	for _, item := range items {
		if item.Source != "advisor" || !attentionKeyRe.MatchString(item.Key) {
			t.Fatalf("bad item: %+v", item)
		}
		if item.Dismissible != (item.Severity == "note") {
			t.Fatalf("dismissible mismatch: %+v", item)
		}
	}
	if len(items[0].Evidence.Figures) != 1 || items[0].Evidence.Figures[0].Label != "Figure" {
		t.Fatalf("figures = %+v", items[0].Evidence.Figures)
	}

	// Device order must not change the key.
	reordered := report
	reordered.Suggestions = append([]advisorSuggestion(nil), report.Suggestions...)
	reordered.Suggestions[0].Devices = []string{"A", "B"}
	again := advisorAttentionItems(reordered, to)
	if len(again) != 4 || again[0].Key != items[0].Key {
		t.Fatalf("key changed with device order: %q vs %q", items[0].Key, again[0].Key)
	}

	// Two channel clashes on the same AP pair (2.4 and 5 GHz) must not share a key.
	bands := advisorReport{From: from, To: to, Suggestions: []advisorSuggestion{
		suggestion("channel_clash", "setting", "note", "Pair clash on 2.4 GHz", "A", "B"),
		suggestion("channel_clash", "setting", "note", "Pair clash on 5 GHz", "A", "B"),
	}}
	bandItems := advisorAttentionItems(bands, to)
	if len(bandItems) != 2 || bandItems[0].Key == bandItems[1].Key {
		t.Fatalf("band clash keys collide: %+v", bandItems)
	}

	// The advisor's client labels and masked MACs never enter the feed.
	body, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "Pixel 8") || strings.Contains(string(body), "…:ab") {
		t.Fatalf("client data leaked into attention items: %s", body)
	}
}

func TestAttentionDismissedJSONIsFlat(t *testing.T) {
	t.Parallel()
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

// A feed without firmware items means "up to date" only when the release list was read.
func TestFirmwareCheckState(t *testing.T) {
	if got := (&app{}).firmwareCheckState(t.Context(), []string{"firmware"}); got != "failed" {
		t.Fatalf("unavailable source: got %q, want failed", got)
	}
}

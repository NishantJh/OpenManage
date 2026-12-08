package main

import "testing"

func TestResolveSectionRefCountsNamedSections(t *testing.T) {
	secs := []uciConfigSection{
		{ID: "cfgaaa111", Type: "redirect", Index: 0},
		{ID: "lan", Type: "zone", Index: 1},
		{ID: "mynamed", Type: "redirect", Index: 2},
		{ID: "cfgbbb222", Type: "redirect", Index: 3},
	}
	for ref, want := range map[string]string{
		"@redirect[0]": "cfgaaa111",
		"@redirect[1]": "mynamed",
		"@redirect[2]": "cfgbbb222",
		"@zone[0]":     "lan",
		"cfgaaa111":    "cfgaaa111",
	} {
		got, ok := resolveSectionRef(secs, ref)
		if !ok || got != want {
			t.Errorf("resolveSectionRef(%q) = %q, %v; want %q", ref, got, ok, want)
		}
	}
	for _, ref := range []string{"@redirect[3]", "@rule[0]", "@redirect[x]", ""} {
		if id, ok := resolveSectionRef(secs, ref); ok {
			t.Errorf("resolveSectionRef(%q) = %q, want no match", ref, id)
		}
	}
}

func TestBuildSectionBatchItemResolvesPositionalDelete(t *testing.T) {
	live := map[string][]uciConfigSection{"firewall": {
		{ID: "cfg103837", Type: "redirect", Values: map[string]any{"name": "Game server", "dest_port": "25565"}},
	}}
	item, status, msg := buildSectionBatchItem(live, configBatchInput{Op: "delete_section", Config: "firewall", Section: "@redirect[0]", SectionType: "redirect"})
	if msg != "" || status != 0 {
		t.Fatalf("status %d msg %q", status, msg)
	}
	if item.Section != "cfg103837" || item.Setting != "firewall.cfg103837" {
		t.Errorf("item = %+v, want the real section ID", item)
	}
	if _, status, _ := buildSectionBatchItem(live, configBatchInput{Op: "delete_section", Config: "firewall", Section: "@redirect[1]", SectionType: "redirect"}); status != 409 {
		t.Errorf("a stale reference must conflict, got status %d", status)
	}
}

func TestSectionOpAllowedTypesCoverCatalogEditors(t *testing.T) {
	for _, k := range []string{"system/led", "fstab/mount"} {
		if !sectionOpAllowedTypes[k] {
			t.Errorf("%s is edited on a settings page but not allowed for section operations", k)
		}
	}
}

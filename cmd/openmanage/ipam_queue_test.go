package main

import "testing"

func TestBuildCheckQueueOrderAndDedupe(t *testing.T) {
	in := queueInput{
		Conflicts: []ipamConflict{
			{Kind: "x_note", IP: "192.168.1.9", Severity: severityNote, Message: "note"},
			{Kind: conflictDuplicateHostname, IP: "192.168.1.20", IPs: []string{"192.168.1.20", "192.168.1.21"}, Severity: severityWarning, Message: "warn"},
			{Kind: conflictIPMultipleMACs, IP: "192.168.1.5", Severity: severityProblem, Message: "problem"},
		},
		Cards: []queueCards{{DeviceID: "d1", Cards: []dhcpCheckCard{
			{Kind: checkDuplicateIP, IP: "192.168.1.5", Title: "same ip as conflict"},
			{Kind: checkDuplicateName, IP: "192.168.1.21", Title: "same ip as warning"},
			{Kind: checkNoName, IP: "192.168.1.30", Title: "no name"},
			{Kind: checkStale, IP: "192.168.1.31", Title: "stale"},
		}}},
		Pools: []poolSuggestion{
			{DeviceID: "d1", Status: "ok"},
			{DeviceID: "d1", Status: "none"},
			{DeviceID: "d1", Interface: "lan", Status: "suggest", Suggested: &poolRange{}},
		},
	}
	got := buildCheckQueue(in)
	want := []string{queueConflict + "|problem", queueConflict + "|warning", queueDHCP + "|advice", queueDHCP + "|advice", queuePool + "|advice"}
	if len(got) != len(want) {
		t.Fatalf("got %d items, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if g := got[i].Source + "|" + got[i].Severity; g != w {
			t.Errorf("item %d = %s, want %s", i, g, w)
		}
	}
	if got[2].Title != "no name" || got[3].Title != "stale" {
		t.Errorf("card order not kept: %q %q", got[2].Title, got[3].Title)
	}
	seen := map[string]bool{}
	for _, it := range got {
		if seen[it.ID] {
			t.Errorf("duplicate id %s", it.ID)
		}
		seen[it.ID] = true
	}
}

func TestBuildCheckQueueEmpty(t *testing.T) {
	if got := buildCheckQueue(queueInput{}); got == nil || len(got) != 0 {
		t.Fatalf("want empty non-nil, got %#v", got)
	}
}

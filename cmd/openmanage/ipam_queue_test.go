package main

import (
	"strings"
	"testing"
	"time"
)

func TestBuildCheckQueueOrderAndDedupe(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	if got := buildCheckQueue(queueInput{}); got == nil || len(got) != 0 {
		t.Fatalf("want empty non-nil, got %#v", got)
	}
}

// A dual-MAC pair makes one conflict per MAC with the same kind and first address. The queue id
// must still tell them apart (keyed MAC digest), so a Skip applies to one card only.
func TestBuildCheckQueueConflictIDsForDualMACPair(t *testing.T) {
	t.Parallel()
	key := []byte("0123456789abcdef0123456789abcdef")
	macA, macB := "aa:bb:cc:00:00:01", "aa:bb:cc:00:00:02"
	conflict := func(mac string) ipamConflict {
		return ipamConflict{Kind: conflictMACMultipleRes, IP: "192.168.1.20", Severity: severityProblem,
			Message: "same pair", IPs: []string{"192.168.1.20", "192.168.1.21"}, mac: mac}
	}
	got := buildCheckQueue(queueInput{Conflicts: []ipamConflict{conflict(macA), conflict(macB)}, Key: key})
	if len(got) != 2 || got[0].ID == got[1].ID {
		t.Fatalf("dual-MAC conflicts shared an item id: %+v", got)
	}
	for _, it := range got {
		if strings.Contains(it.ID, macA) || strings.Contains(it.ID, macB) {
			t.Fatalf("queue id leaks a full MAC: %s", it.ID)
		}
	}
	// A conflict with a different address set keeps a different id too.
	other := got[0].ID
	changed := buildCheckQueue(queueInput{Conflicts: []ipamConflict{{Kind: conflictMACMultipleRes, IP: "192.168.1.20",
		Severity: severityProblem, IPs: []string{"192.168.1.20"}, mac: macA}}, Key: key})
	if len(changed) != 1 || changed[0].ID == other {
		t.Fatalf("address set not part of the id: %s vs %+v", other, changed)
	}
}

// P10: two cards about identical host entries stay separate queue items, so Skip and the guided
// fixes apply to the section the person saw, not to whichever duplicate sorted first.
func TestBuildCheckQueueKeysDHCPCardsBySection(t *testing.T) {
	t.Parallel()
	got := buildCheckQueue(queueInput{Cards: []queueCards{{DeviceID: "d1", Cards: []dhcpCheckCard{
		{Kind: checkNoName, Key: "cfg_a", IP: "192.168.1.30", Title: "no name"},
		{Kind: checkNoName, Key: "cfg_b", IP: "192.168.1.30", Title: "no name"},
	}}}})
	if len(got) != 2 || got[0].ID == got[1].ID {
		t.Fatalf("identical cards shared an item id: %+v", got)
	}
}

func TestFilterIPAMQueueSkipAndLater(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	items := []queueItem{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	later := now.Add(7 * 24 * time.Hour)
	visible, hidden := filterIPAMQueue(items, map[string]ipamQueueDismissal{
		"a": {ItemID: "a", Mode: "skip"},
		"b": {ItemID: "b", Mode: "later", HiddenUntil: &later},
	}, now)
	if len(visible) != 1 || visible[0].ID != "c" {
		t.Fatalf("visible = %+v", visible)
	}
	if len(hidden) != 2 || !hidden[0].Skipped || !hidden[1].Skipped || hidden[1].DismissedUntil == nil {
		t.Fatalf("hidden = %+v", hidden)
	}
	// A Later row comes back after seven days; a Skip row stays hidden.
	visible, hidden = filterIPAMQueue(items, map[string]ipamQueueDismissal{
		"a": {ItemID: "a", Mode: "skip"},
		"b": {ItemID: "b", Mode: "later", HiddenUntil: &later},
	}, now.Add(8*24*time.Hour))
	if len(visible) != 2 || len(hidden) != 1 || hidden[0].ID != "a" {
		t.Fatalf("after seven days: visible=%+v hidden=%+v", visible, hidden)
	}
}

package main

import (
	"strings"
	"testing"
)

// A fresh AP: setup turns an open "OpenWrt" network into a protected one. Undoing the whole run
// must put the open network back, which the editor's own undo refuses (locked, "none" not offered).
func freshApSetupItems() []configBatchItem {
	return []configBatchItem{
		{Setting: "wireless.default_radio0.ssid", OldValue: "OpenWrt", NewValue: "Home", UnlockExisting: true},
		{Setting: "wireless.default_radio0.encryption", OldValue: "none", NewValue: "psk2", UnlockExisting: true},
	}
}

func freshApAfter() uciConfig {
	return uciConfig{
		"wireless.default_radio0":            "wifi-iface",
		"wireless.default_radio0.ssid":       "Home",
		"wireless.default_radio0.encryption": "psk2",
	}
}

func TestSetupUndoRestoresLockedAndOpenValues(t *testing.T) {
	items := freshApSetupItems()
	if _, _, why := undoInputsWithSections(freshApAfter(), nil, items); why == "" {
		t.Fatal("the settings-history undo must still refuse locked values")
	}
	in, _, why := undoInputsWithSections(freshApAfter(), nil, items, undoOptions{RestoreLocked: true})
	if why != "" || len(in) != 2 {
		t.Fatalf("got %+v %q", in, why)
	}
	for _, c := range in {
		if !c.UnlockExisting {
			t.Errorf("%s must unlock the existing value", c.Setting)
		}
	}
	if in[1].Value != "none" || !in[1].Restore {
		t.Errorf("encryption restore = %+v", in[1])
	}
	if msg := validateBatchValue(settingFieldMust(t, "wireless.default_radio0.encryption"), "none", false); msg == "" {
		t.Error("the editor must still refuse encryption none")
	}
}

func settingFieldMust(t *testing.T, key string) settingField {
	t.Helper()
	f, ok := settingsField(key)
	if !ok {
		t.Fatalf("no field %s", key)
	}
	return f
}

func TestSetupUndoableSQLDropsOnlyTheUnlockRule(t *testing.T) {
	if strings.Contains(setupUndoableSQL, "unlock_existing") {
		t.Fatal("setup undo SQL still refuses unlocked batches")
	}
	if !strings.Contains(batchUndoableSQL, "unlock_existing") {
		t.Fatal("settings undo SQL lost its unlock rule")
	}
	if !strings.Contains(setupUndoableSQL, "undo_of IS NULL") || !strings.Contains(setupUndoableSQL, "u.undo_of=c.id") {
		t.Fatal("setup undo SQL lost another rule")
	}
}

func TestSetupUndoBatchValidates(t *testing.T) {
	in, _, why := undoInputsWithSections(freshApAfter(), nil, freshApSetupItems(), undoOptions{RestoreLocked: true})
	if why != "" {
		t.Fatal(why)
	}
	req := configBatchRequest{BaseVersions: map[string]string{"wireless": "v1"}, Changes: in, AcknowledgeDisruption: true}
	if _, msg := validateConfigBatch(req); msg != "" {
		t.Fatalf("undo batch refused: %s", msg)
	}
	items, status, msg := buildConfigBatchItemsWithSections(freshApAfter(), nil, in)
	if status != 0 || len(items) != 2 || !items[1].Restore || !items[1].UnlockExisting {
		t.Fatalf("items = %+v %d %s", items, status, msg)
	}
	// A client cannot ask for Restore: it is not read from JSON.
	req.Changes[1].Restore = false
	if _, msg := validateConfigBatch(req); msg == "" {
		t.Error("encryption none must be refused without the server-set restore flag")
	}
}

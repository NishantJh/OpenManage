package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestReadyEntryChangeIDs(t *testing.T) {
	t.Parallel()
	t.Run("keeps only ready entries with a stored change, order kept", func(t *testing.T) {
		entries := []roamingEntry{
			{DeviceID: "a", Status: entryReady, ChangeID: 5},
			{DeviceID: "b", Status: entryReady, ChangeID: 0},
			{DeviceID: "c", Status: entryApplied, ChangeID: 7},
			{DeviceID: "d", Status: entrySkipped, ChangeID: 9},
			{DeviceID: "e", Status: entryReady, ChangeID: 8},
		}
		got := readyEntryChangeIDs(entries)
		if !reflect.DeepEqual(got, []int64{5, 8}) {
			t.Fatalf("readyEntryChangeIDs = %v, want [5 8]", got)
		}
	})
	t.Run("nil input gives nil", func(t *testing.T) {
		if got := readyEntryChangeIDs(nil); got != nil {
			t.Fatalf("readyEntryChangeIDs(nil) = %v, want nil", got)
		}
	})
}

func TestEntryDeviceIDs(t *testing.T) {
	t.Parallel()
	t.Run("lists every device in entry order", func(t *testing.T) {
		got := entryDeviceIDs([]roamingEntry{{DeviceID: "b"}, {DeviceID: "a"}, {DeviceID: "c"}})
		if !reflect.DeepEqual(got, []string{"b", "a", "c"}) {
			t.Fatalf("entryDeviceIDs = %v, want [b a c]", got)
		}
	})
	t.Run("empty input gives an empty non-nil slice", func(t *testing.T) {
		got := entryDeviceIDs([]roamingEntry{})
		if got == nil || len(got) != 0 {
			t.Fatalf("entryDeviceIDs(empty) = %v, want empty non-nil slice", got)
		}
	})
}

func TestHasAppliedEntries(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		entries []roamingEntry
		want    bool
	}{
		{"applied present", []roamingEntry{{Status: entryReady}, {Status: entryApplied}}, true},
		{"none applied", []roamingEntry{{Status: entryReady}, {Status: entryFailed}}, false},
		{"empty", nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := hasAppliedEntries(c.entries); got != c.want {
				t.Fatalf("hasAppliedEntries = %v, want %v", got, c.want)
			}
		})
	}
}

func TestDecodeRunJSON(t *testing.T) {
	t.Parallel()
	t.Run("fills both outputs", func(t *testing.T) {
		entries := []byte(`[{"device_id":"a","status":"ready","change_id":5},{"device_id":"b","status":"applied"}]`)
		warnings := []byte(`["one","two"]`)
		var outEntries []roamingEntry
		var outWarnings []string
		if err := decodeRunJSON(entries, warnings, &outEntries, &outWarnings); err != nil {
			t.Fatalf("decodeRunJSON failed: %v", err)
		}
		if len(outEntries) != 2 || outEntries[0].DeviceID != "a" || outEntries[0].Status != entryReady ||
			outEntries[0].ChangeID != 5 || outEntries[1].DeviceID != "b" || outEntries[1].Status != entryApplied {
			t.Fatalf("entries decoded wrong: %+v", outEntries)
		}
		if !reflect.DeepEqual(outWarnings, []string{"one", "two"}) {
			t.Fatalf("warnings decoded wrong: %+v", outWarnings)
		}
	})
	t.Run("bad entries json errors", func(t *testing.T) {
		var outEntries []roamingEntry
		var outWarnings []string
		if err := decodeRunJSON([]byte("not json"), []byte(`[]`), &outEntries, &outWarnings); err == nil {
			t.Fatal("bad entries json must error")
		}
	})
	t.Run("bad warnings json errors", func(t *testing.T) {
		var outEntries []roamingEntry
		var outWarnings []string
		if err := decodeRunJSON([]byte(`[]`), []byte("not json"), &outEntries, &outWarnings); err == nil {
			t.Fatal("bad warnings json must error")
		}
	})
}

func TestFindFirmwareRolloutMember(t *testing.T) {
	t.Parallel()
	first := firmwareRolloutMember{DeviceID: "11111111-1111-1111-1111-111111111111", DeviceName: "first"}
	second := firmwareRolloutMember{DeviceID: "22222222-2222-2222-2222-222222222222", DeviceName: "second"}
	rollout := firmwareRollout{Devices: []firmwareRolloutMember{first, second}}
	t.Run("found", func(t *testing.T) {
		got, ok := findFirmwareRolloutMember(rollout, second.DeviceID)
		if !ok || !reflect.DeepEqual(got, second) {
			t.Fatalf("findFirmwareRolloutMember returned %+v, %v, want the second member", got, ok)
		}
	})
	t.Run("not found gives the zero value", func(t *testing.T) {
		got, ok := findFirmwareRolloutMember(rollout, "33333333-3333-3333-3333-333333333333")
		if ok || !reflect.DeepEqual(got, firmwareRolloutMember{}) {
			t.Fatalf("findFirmwareRolloutMember returned %+v, %v, want the zero value, false", got, ok)
		}
	})
}

// queuedRolloutMember builds a member the way the existing rollout tests do: an immutable plan
// with a matching digest, queued and without an upgrade.
func queuedRolloutMember(t *testing.T, name, planVersion string) firmwareRolloutMember {
	t.Helper()
	m := firmwareRolloutMember{
		DeviceID:                  name + "-id",
		DeviceName:                name,
		Model:                     "OpenWrt x86",
		CurrentRelease:            "24.10.4",
		BoardName:                 "generic",
		Target:                    "x86/64",
		InventoryID:               17,
		InventoryDigest:           "digest-" + name,
		DesiredPackageSetRevision: 3,
	}
	plan := firmwarePlan{Version: planVersion}
	encoded, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	m.Plan = encoded
	m.PlanDigest, err = firmwareRolloutPlanDigest(m, plan.Version, plan)
	if err != nil {
		t.Fatal(err)
	}
	m.Status = "queued"
	return m
}

func TestValidateFirmwareRolloutPlans(t *testing.T) {
	t.Parallel()
	t.Run("all members queued with matching digest gives nil", func(t *testing.T) {
		rollout := firmwareRollout{Version: "25.12.2", Devices: []firmwareRolloutMember{
			queuedRolloutMember(t, "router-1", "25.12.2"),
			queuedRolloutMember(t, "router-2", "25.12.2"),
		}}
		if err := validateFirmwareRolloutPlans(rollout); err != nil {
			t.Fatalf("valid rollout rejected: %v", err)
		}
	})
	t.Run("empty devices gives nil", func(t *testing.T) {
		if err := validateFirmwareRolloutPlans(firmwareRollout{Version: "25.12.2"}); err != nil {
			t.Fatalf("empty rollout rejected: %v", err)
		}
	})
	t.Run("member not queued errors with its device name", func(t *testing.T) {
		member := queuedRolloutMember(t, "router-1", "25.12.2")
		member.Status = "started"
		err := validateFirmwareRolloutPlans(firmwareRollout{Version: "25.12.2", Devices: []firmwareRolloutMember{member}})
		if err == nil || err.Error() != "device router-1: rollout membership is not in its initial queued state" {
			t.Fatalf("not-queued member error = %v, want the queued-state message with the device name", err)
		}
	})
	t.Run("member with an upgrade id errors", func(t *testing.T) {
		member := queuedRolloutMember(t, "router-1", "25.12.2")
		upgradeID := int64(5)
		member.UpgradeID = &upgradeID
		err := validateFirmwareRolloutPlans(firmwareRollout{Version: "25.12.2", Devices: []firmwareRolloutMember{member}})
		if err == nil || err.Error() != "device router-1: rollout membership is not in its initial queued state" {
			t.Fatalf("upgraded member error = %v, want the queued-state message", err)
		}
	})
	t.Run("plan version differs from the campaign", func(t *testing.T) {
		member := queuedRolloutMember(t, "router-1", "25.12.3")
		err := validateFirmwareRolloutPlans(firmwareRollout{Version: "25.12.2", Devices: []firmwareRolloutMember{member}})
		if err == nil || err.Error() != "device router-1: the stored rollout plan target does not match the campaign" {
			t.Fatalf("version mismatch error = %v, want the does-not-match-the-campaign message", err)
		}
	})
}

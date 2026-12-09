package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func meshGroupTestAP(id, name, ch5, ch2 string) meshGroupAP {
	return meshGroupAP{DeviceID: id, Name: name, Has5G: ch5 != "", Channel5G: ch5, Channel2G: ch2}
}

func meshGroupTestInput() meshGroupPlanInput {
	return meshGroupPlanInput{
		DeviceID: "new-device", Mode: "join", GroupID: "stored:1",
		GroupName: "Home Wi-Fi", Backhaul: "wired", PartnerDeviceID: "ap-1",
		Members: []meshGroupMemberView{
			{DeviceID: "ap-1", DeviceName: "Hall AP", Backhaul: "wired", Status: "ready"},
			{DeviceID: "ap-2", DeviceName: "Kitchen AP", Backhaul: "wired", Status: "ready"},
		},
		APs: map[string]meshGroupAP{
			"new-device": meshGroupTestAP("new-device", "New AP", "36", "1"),
			"ap-1":       meshGroupTestAP("ap-1", "Hall AP", "36", "1"),
			"ap-2":       meshGroupTestAP("ap-2", "Kitchen AP", "36", "6"),
		},
		Wpad:       meshWpadResult{Ready: true},
		Signal5G:   intPtr(-60),
		Signal2G:   intPtr(-60),
		HasOtherAP: true, PartnerKnown: true, DeviceConfigKnown: true, WifiLinkUnlocked: true,
	}
}

func intPtr(v int) *int { return &v }

func TestMeshGroupPlanJoinWired(t *testing.T) {
	plan := buildMeshGroupPlan(meshGroupTestInput())
	if !plan.Ready || len(plan.Blockers) != 0 {
		t.Fatalf("join wired blocked: %+v", plan)
	}
	if len(plan.Steps) != 2 || plan.Steps[0].Step != "ap_setup" || plan.Steps[1].Step != "roaming_profile" {
		t.Fatalf("join wired steps: %+v", plan.Steps)
	}
	if plan.GroupName != "Home Wi-Fi" {
		t.Fatalf("group name: %q", plan.GroupName)
	}
}

func TestMeshGroupPlanJoinWifi(t *testing.T) {
	in := meshGroupTestInput()
	in.Backhaul = "wifi"
	plan := buildMeshGroupPlan(in)
	if !plan.Ready || len(plan.Blockers) != 0 {
		t.Fatalf("join wifi blocked: %+v", plan)
	}
	if len(plan.Steps) != 3 || plan.Steps[2].Step != "link_by_wifi" {
		t.Fatalf("join wifi steps: %+v", plan.Steps)
	}
	if len(plan.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %+v", plan.Warnings)
	}
}

func TestMeshGroupPlanNewNeedsPartner(t *testing.T) {
	in := meshGroupTestInput()
	in.Mode, in.GroupID, in.PartnerDeviceID, in.PartnerKnown = "new", "", "", false
	plan := buildMeshGroupPlan(in)
	if plan.Ready || !strings.Contains(strings.Join(plan.Blockers, " "), "Pick the first access point") {
		t.Fatalf("new without a partner: %+v", plan)
	}
}

func TestMeshGroupPlanNewNoSecondAP(t *testing.T) {
	in := meshGroupTestInput()
	in.Mode, in.GroupID, in.PartnerDeviceID, in.PartnerKnown, in.HasOtherAP = "new", "", "", false, false
	plan := buildMeshGroupPlan(in)
	if plan.Ready || !strings.Contains(strings.Join(plan.Blockers, " "), "Add another access point first") {
		t.Fatalf("new without a second AP: %+v", plan)
	}
}

func TestMeshGroupPlanWpadMismatch(t *testing.T) {
	in := meshGroupTestInput()
	in.Mode, in.GroupID, in.Backhaul = "new", "", "wifi"
	in.Wpad = meshWpadResult{Ready: false, Message: "Every node needs the same full wpad-mesh package."}
	plan := buildMeshGroupPlan(in)
	if plan.Ready || !strings.Contains(strings.Join(plan.Blockers, " "), "wpad-mesh") {
		t.Fatalf("wpad mismatch accepted: %+v", plan)
	}
}

func TestMeshGroupPlan24GHzFallback(t *testing.T) {
	in := meshGroupTestInput()
	in.Mode, in.GroupID, in.Backhaul = "new", "", "wifi"
	in.APs["new-device"] = meshGroupTestAP("new-device", "New AP", "", "1")
	in.Signal5G = nil
	in.Signal2G = intPtr(-60)
	plan := buildMeshGroupPlan(in)
	if !plan.Ready || !strings.Contains(strings.Join(plan.Warnings, " "), "2.4 GHz") {
		t.Fatalf("2.4 GHz fallback not offered: %+v", plan)
	}
}

func TestMeshGroupPlan24GHzTooWeak(t *testing.T) {
	in := meshGroupTestInput()
	in.Mode, in.GroupID, in.Backhaul = "new", "", "wifi"
	in.APs["new-device"] = meshGroupTestAP("new-device", "New AP", "", "1")
	in.Signal5G = nil
	in.Signal2G = intPtr(-80)
	plan := buildMeshGroupPlan(in)
	if plan.Ready || !strings.Contains(strings.Join(plan.Blockers, " "), "2.4 GHz signal is too weak") {
		t.Fatalf("weak 2.4 GHz accepted: %+v", plan)
	}
}

func TestMeshGroupPlanTwoHop(t *testing.T) {
	in := meshGroupTestInput()
	in.Backhaul = "wifi"
	in.PartnerDeviceID = "ap-2"
	in.Members = []meshGroupMemberView{
		{DeviceID: "ap-1", DeviceName: "Hall AP", Backhaul: "wired", Status: "ready"},
		{DeviceID: "ap-2", DeviceName: "Kitchen AP", Backhaul: "wifi", ParentDeviceID: "ap-1", Status: "ready"},
	}
	plan := buildMeshGroupPlan(in)
	if !plan.Ready || !strings.Contains(strings.Join(plan.Warnings, " "), "second Wi-Fi hop") {
		t.Fatalf("two-hop warning missing: %+v", plan)
	}
}

func TestMeshGroupPlanChannelSpread(t *testing.T) {
	in := meshGroupTestInput()
	in.Backhaul = "wifi"
	in.APs["ap-2"] = meshGroupTestAP("ap-2", "Kitchen AP", "149", "6")
	plan := buildMeshGroupPlan(in)
	if !strings.Contains(strings.Join(plan.Warnings, " "), "channel spread") {
		t.Fatalf("channel spread warning missing: %+v", plan)
	}
}

func TestMeshGroupPlanNameTooLong(t *testing.T) {
	in := meshGroupTestInput()
	in.GroupName = strings.Repeat("a", meshGroupMaxNameLen+1)
	plan := buildMeshGroupPlan(in)
	if plan.Ready || !strings.Contains(strings.Join(plan.Blockers, " "), "64 characters") {
		t.Fatalf("long name accepted: %+v", plan)
	}
}

func TestMeshGroupPlanNoSecret(t *testing.T) {
	plan := buildMeshGroupPlan(meshGroupTestInput())
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ToLower(string(raw))
	for _, word := range []string{"passphrase", "secret", "private_key", "psk", "mesh_key"} {
		if strings.Contains(text, word) {
			t.Fatalf("plan contains %q: %s", word, raw)
		}
	}
}

func TestMeshGroupDerivedIDStable(t *testing.T) {
	a := derivedMeshGroupID([]string{"b", "a", "c"})
	b := derivedMeshGroupID([]string{"c", "b", "a"})
	if a != b || !strings.HasPrefix(a, "derived:") {
		t.Fatalf("derived id not stable: %q %q", a, b)
	}
}

func TestMeshGroupRoutesAreDarkWhileLocked(t *testing.T) {
	if meshJoinUnlocked {
		t.Skip("gate is unlocked; the mesh-group routes are expected")
	}
	var paths []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		paths = append(paths, pattern)
	})
	for _, p := range paths {
		if strings.Contains(p, "/mesh-groups") {
			t.Fatalf("locked gate registered %s", p)
		}
	}
}

func TestFilterMeshIDsDropsRouters(t *testing.T) {
	got := filterMeshIDs([]string{"a", "r", "b"}, map[string]bool{"r": true})
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("got %v", got)
	}
}

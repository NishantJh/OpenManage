package main

import (
	"strings"
	"testing"
	"time"
)

func fixDevice(id, name, p2, p5, ch2 string) roamingDevice {
	cfg := radioCfg("2g", 1, "HT20", p2)
	cfg["wireless.radio0.channel"] = ch2
	cfg["wireless.radio1"] = "wifi-device"
	cfg["wireless.radio1.band"] = "5g"
	cfg["wireless.radio1.channel"] = "36"
	cfg["wireless.radio1.htmode"] = "VHT80"
	cfg["wireless.radio1.txpower"] = p5
	return planTestDevice(id, name, cfg)
}

func powerChanged(plan advisorRadioPlan, device string) bool {
	for _, b := range plan.Batches {
		for _, i := range b.Items {
			if b.DeviceName == device && strings.HasSuffix(i.Setting, ".txpower") {
				return true
			}
		}
	}
	return false
}

// "Devices cling to AP1" wants them on AP3, so no other finding may make AP3 quieter.
func TestRadioPlanNeverQuietsTheAccessPointClientsShouldMoveTo(t *testing.T) {
	t.Parallel()
	devices := []roamingDevice{fixDevice("d1", "AP1", "", "", "1"), fixDevice("d2", "AP2", "", "", "6"), fixDevice("d3", "AP3", "20", "20", "11")}
	rep := advisorReport{Suggestions: []advisorSuggestion{
		{Code: "sticky_clients", Kind: "setting", Title: "Devices cling to AP1", DeviceIDs: []string{"d1"}, StrongerIDs: []string{"d3"}},
		{Code: "ping_pong", Kind: "setting", Title: "Devices bounce between AP2 and AP3", DeviceIDs: []string{"d2", "d3"}},
	}}
	plan := buildAdvisorRadioPlan(rep, devices, map[string]string{}, time.Now())
	if powerChanged(plan, "AP3") {
		t.Fatalf("AP3 is where clinging devices should go, but its power is lowered: %+v", plan.Batches)
	}
	bounce := rep.Suggestions[1].Fix
	if bounce == nil || len(bounce.Items) != 0 || !strings.Contains(bounce.Why, "Devices cling to AP1") {
		t.Fatalf("bounce finding must say why nothing is offered and name the other finding: %+v", bounce)
	}
}

// Two access points that each have clinging devices heard better by the other: quieting
// both only shrinks coverage.
func TestRadioPlanOpposingClingFindingsLowerNeither(t *testing.T) {
	t.Parallel()
	devices := []roamingDevice{fixDevice("d1", "AP1", "20", "20", "1"), fixDevice("d2", "AP2", "20", "20", "6")}
	rep := advisorReport{Suggestions: []advisorSuggestion{
		{Code: "sticky_clients", Kind: "setting", Title: "Devices cling to AP1", DeviceIDs: []string{"d1"}, StrongerIDs: []string{"d2"}},
		{Code: "sticky_clients", Kind: "setting", Title: "Devices cling to AP2", DeviceIDs: []string{"d2"}, StrongerIDs: []string{"d1"}},
	}}
	plan := buildAdvisorRadioPlan(rep, devices, map[string]string{}, time.Now())
	if len(plan.Batches) != 0 || !strings.Contains(rep.Suggestions[0].Fix.Why, "Devices cling to AP2") {
		t.Fatalf("plan = %+v, fix = %+v", plan.Batches, rep.Suggestions[0].Fix)
	}
}

func TestRadioPlanFixNamesItsOwnChangeOnly(t *testing.T) {
	t.Parallel()
	devices := []roamingDevice{fixDevice("d1", "AP1", "20", "20", "1"), fixDevice("d3", "AP3", "20", "20", "11")}
	rep := advisorReport{Suggestions: []advisorSuggestion{
		{Code: "sticky_clients", Kind: "setting", Title: "Devices cling to AP1", DeviceIDs: []string{"d1"}, StrongerIDs: []string{"d3"}},
	}}
	buildAdvisorRadioPlan(rep, devices, map[string]string{}, time.Now())
	fix := rep.Suggestions[0].Fix
	if fix == nil || len(fix.Items) != 1 || fix.Items[0] != (advisorFixItem{Kind: "power", DeviceID: "d1"}) {
		t.Fatalf("fix = %+v", fix)
	}
}

// 2.4 GHz channels are 20 MHz wide and 5 MHz apart: only 1, 6 and 11 are offered.
func TestRadioPlan24GHzOffersOnlyNonOverlappingChannels(t *testing.T) {
	t.Parallel()
	devices := []roamingDevice{fixDevice("d1", "AP1", "20", "20", "1"), fixDevice("d2", "AP2", "20", "20", "1")}
	rep := advisorReport{Suggestions: []advisorSuggestion{{Code: "channel_clash", Kind: "setting", Devices: []string{"AP1", "AP2"},
		RadioPair: &advisorRadioPair{
			A: advisorRadio{DeviceID: "d1", Radio: "radio0", Band: "2g", Channel: 1},
			B: advisorRadio{DeviceID: "d2", Radio: "radio0", Band: "2g", Channel: 1},
		}}}}
	plan := buildAdvisorRadioPlan(rep, devices, map[string]string{}, time.Now())
	if got := itemValue(t, plan, "AP2", "wireless.radio0.channel"); got != "6" {
		t.Fatalf("2.4 GHz channel = %s, want 6", got)
	}
}

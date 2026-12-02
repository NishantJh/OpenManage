package main

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func planTestDevice(id, name string, cfg uciConfig) roamingDevice {
	return roamingDevice{ID: id, Name: name, Cfg: cfg}
}

func radioCfg(band string, channel int, htmode, txpower string) uciConfig {
	return uciConfig{
		"wireless.radio0":         "wifi-device",
		"wireless.radio0.band":    band,
		"wireless.radio0.channel": strconv.Itoa(channel),
		"wireless.radio0.htmode":  htmode,
		"wireless.radio0.txpower": txpower,
	}
}

func TestAdvisorRadioPlanCombinesPowerAndChannel(t *testing.T) {
	t.Parallel()
	devices := []roamingDevice{
		planTestDevice("d1", "Main router", radioCfg("5g", 36, "VHT80", "20")),
		planTestDevice("d2", "Living room AP", radioCfg("2g", 6, "HT20", "18")),
		planTestDevice("d3", "Upstairs AP", radioCfg("2g", 6, "HT20", "6")),
	}
	rep := advisorReport{Suggestions: []advisorSuggestion{
		{Code: "sticky_clients", Kind: "setting", DeviceIDs: []string{"d2"}},
		{Code: "ap_overlap", Kind: "setting", DeviceIDs: []string{"d1", "d3"}},
		{Code: "channel_clash", Kind: "setting", Devices: []string{"Living room AP", "Upstairs AP"},
			RadioPair: &advisorRadioPair{
				A: advisorRadio{DeviceID: "d2", Radio: "radio0", Band: "2g", Channel: 6},
				B: advisorRadio{DeviceID: "d3", Radio: "radio0", Band: "2g", Channel: 6},
			}},
	}}
	roles := map[string]string{"d1": "router", "d2": "access_point", "d3": "access_point"}
	plan := buildAdvisorRadioPlan(rep, devices, roles, time.Now())
	if len(plan.Batches) != 3 {
		t.Fatalf("batches = %+v, want 3", plan.Batches)
	}
	if plan.Batches[0].DeviceName != "Living room AP" || plan.Batches[1].DeviceName != "Upstairs AP" || plan.Batches[2].DeviceName != "Main router" {
		t.Fatalf("order = %s, %s, %s; want APs then router", plan.Batches[0].DeviceName, plan.Batches[1].DeviceName, plan.Batches[2].DeviceName)
	}
	if got := itemValue(t, plan, "Living room AP", "wireless.radio0.txpower"); got != "15" {
		t.Fatalf("living-room txpower = %s, want 15", got)
	}
	if got := itemValue(t, plan, "Main router", "wireless.radio0.txpower"); got != "17" {
		t.Fatalf("router txpower = %s, want 17", got)
	}
	if got := itemValue(t, plan, "Upstairs AP", "wireless.radio0.channel"); got != "1" {
		t.Fatalf("upstairs channel = %s, want 1", got)
	}
	if len(plan.Skipped) != 0 {
		t.Fatalf("skipped = %+v, want none", plan.Skipped)
	}
}

func itemValue(t *testing.T, plan advisorRadioPlan, device, setting string) string {
	t.Helper()
	for _, b := range plan.Batches {
		if b.DeviceName != device {
			continue
		}
		for _, item := range b.Items {
			if item.Setting == setting {
				return item.NewValue
			}
		}
	}
	t.Fatalf("no %s on %s in %+v", setting, device, plan.Batches)
	return ""
}

func TestAdvisorRadioPlanClampsAndSkipsAutomaticPower(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.radio0": "wifi-device", "wireless.radio0.band": "5g", "wireless.radio0.channel": "36",
		"wireless.radio0.htmode": "VHT80", "wireless.radio0.txpower": "7",
		"wireless.radio1": "wifi-device", "wireless.radio1.band": "2g", "wireless.radio1.channel": "6",
		"wireless.radio1.htmode": "HT20", "wireless.radio1.txpower": "0",
		"wireless.radio2": "wifi-device", "wireless.radio2.band": "6g", "wireless.radio2.channel": "5",
		"wireless.radio2.htmode": "HE80", "wireless.radio2.txpower": "6",
	}
	rep := advisorReport{Suggestions: []advisorSuggestion{{Code: "sticky_clients", Kind: "setting", DeviceIDs: []string{"d2"}}}}
	plan := buildAdvisorRadioPlan(rep, []roamingDevice{planTestDevice("d2", "Hall AP", cfg)}, map[string]string{"d2": "access_point"}, time.Now())
	if got := itemValue(t, plan, "Hall AP", "wireless.radio0.txpower"); got != "6" {
		t.Fatalf("clamped txpower = %s, want 6", got)
	}
	var auto, minimum bool
	for _, s := range plan.Skipped {
		if strings.Contains(s.Reason, "automatic power") {
			auto = true
		}
		if strings.Contains(s.Reason, "safe minimum") {
			minimum = true
		}
	}
	if !auto || !minimum {
		t.Fatalf("skipped = %+v, want automatic and minimum reasons", plan.Skipped)
	}
}

func TestAdvisorRadioPlanSkipsWhenNoChannelFits(t *testing.T) {
	t.Parallel()
	cfg := radioCfg("5g", 36, "VHT80", "20")
	cfg["wireless.radio0.channels"] = "36 40 44 48 52 56 60 64"
	cfg2 := radioCfg("5g", 36, "VHT80", "20")
	cfg2["wireless.radio0.channels"] = "36 40 44 48 52 56 60 64"
	devices := []roamingDevice{
		planTestDevice("d1", "Hall AP", cfg),
		planTestDevice("d2", "Loft AP", cfg2),
	}
	rep := advisorReport{Suggestions: []advisorSuggestion{{Code: "channel_clash", Kind: "setting", Devices: []string{"Hall AP", "Loft AP"},
		RadioPair: &advisorRadioPair{
			A: advisorRadio{DeviceID: "d1", Radio: "radio0", Band: "5g", Channel: 36},
			B: advisorRadio{DeviceID: "d2", Radio: "radio0", Band: "5g", Channel: 36},
		}}}}
	plan := buildAdvisorRadioPlan(rep, devices, map[string]string{"d1": "access_point", "d2": "access_point"}, time.Now())
	if len(plan.Batches) != 0 {
		t.Fatalf("batches = %+v, want none", plan.Batches)
	}
	if len(plan.Skipped) != 1 || !strings.Contains(plan.Skipped[0].Reason, "No non-overlapping channel") {
		t.Fatalf("skipped = %+v, want a no-channel reason", plan.Skipped)
	}
}

func TestAdvisorRadioPlanSkipsMissingSnapshot(t *testing.T) {
	t.Parallel()
	rep := advisorReport{Suggestions: []advisorSuggestion{{Code: "sticky_clients", Kind: "setting", DeviceIDs: []string{"d2"}}}}
	plan := buildAdvisorRadioPlan(rep, []roamingDevice{planTestDevice("d2", "Hall AP", nil)}, map[string]string{"d2": "access_point"}, time.Now())
	if len(plan.Batches) != 0 || len(plan.Skipped) != 1 || !strings.Contains(plan.Skipped[0].Reason, "no stored configuration snapshot") {
		t.Fatalf("plan = %+v, want one skipped device", plan)
	}
}

func TestAdvisorRadioPlanListsPhysical(t *testing.T) {
	t.Parallel()
	rep := advisorReport{Suggestions: []advisorSuggestion{
		{Code: "weak_coverage", Kind: "physical", Title: "Weak Wi-Fi in the bedroom"},
	}}
	plan := buildAdvisorRadioPlan(rep, nil, nil, time.Now())
	if len(plan.Physical) != 1 || plan.Physical[0] != "Weak Wi-Fi in the bedroom" {
		t.Fatalf("physical = %+v", plan.Physical)
	}
}

func TestBuildAdvisorRadioPlanDFSRadar(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.radio1":         "wifi-device",
		"wireless.radio1.band":    "5g",
		"wireless.radio1.channel": "52",
		"wireless.radio1.htmode":  "VHT80",
		"wireless.w1":             "wifi-iface",
		"wireless.w1.device":      "radio1",
		"wireless.w1.mode":        "ap",
		"wireless.w1.ssid":        "Home",
	}
	dev := planTestDevice("d2", "Hall AP", cfg)
	rep := analyzeAdvisor(advisorInput{
		Radios:      []advisorRadio{{DeviceID: "d2", Radio: "radio1", Band: "5g", Channel: 52, CapturedAt: advBase}},
		Radar:       []advisorRadarEvent{{DeviceID: "d2", Channel: 52, Count: 3, LastSeen: advBase.Format(time.RFC3339)}},
		Devices:     []roamingDevice{dev},
		DeviceNames: map[string]string{"d2": "Hall AP"},
	}, advBase)
	plan := buildAdvisorRadioPlan(rep, []roamingDevice{dev}, map[string]string{"d2": "access_point"}, time.Now())
	if len(plan.Batches) != 1 || len(plan.Batches[0].Changes) != 1 {
		t.Fatalf("plan batches = %+v, skipped = %+v", plan.Batches, plan.Skipped)
	}
	ch := plan.Batches[0].Changes[0]
	if ch.Setting != "wireless.radio1.channel" || ch.Value == "52" || ch.Value == "" {
		t.Fatalf("planned DFS fix = %+v", ch)
	}
}

func TestBuildAdvisorRadioPlanTwoDFSMovesStayDistinct(t *testing.T) {
	t.Parallel()
	mkCfg := func(ch string) uciConfig {
		return uciConfig{
			"wireless.radio1":         "wifi-device",
			"wireless.radio1.band":    "5g",
			"wireless.radio1.channel": ch,
			"wireless.radio1.htmode":  "VHT80",
			"wireless.w1":             "wifi-iface",
			"wireless.w1.device":      "radio1",
			"wireless.w1.mode":        "ap",
			"wireless.w1.ssid":        "Home",
		}
	}
	d1 := planTestDevice("d1", "AP 1", mkCfg("52"))
	d2 := planTestDevice("d2", "AP 2", mkCfg("100"))
	rep := analyzeAdvisor(advisorInput{
		Radios: []advisorRadio{
			{DeviceID: "d1", Radio: "radio1", Band: "5g", Channel: 52, CapturedAt: advBase},
			{DeviceID: "d2", Radio: "radio1", Band: "5g", Channel: 100, CapturedAt: advBase},
		},
		Radar: []advisorRadarEvent{
			{DeviceID: "d1", Channel: 52, Count: 3, LastSeen: advBase.Format(time.RFC3339)},
			{DeviceID: "d2", Channel: 100, Count: 4, LastSeen: advBase.Format(time.RFC3339)},
		},
		Devices:     []roamingDevice{d1, d2},
		DeviceNames: map[string]string{"d1": "AP 1", "d2": "AP 2"},
	}, advBase)
	plan := buildAdvisorRadioPlan(rep, []roamingDevice{d1, d2}, map[string]string{"d1": "access_point", "d2": "access_point"}, time.Now())
	if len(plan.Batches) != 2 {
		t.Fatalf("batches = %+v, skipped = %+v", plan.Batches, plan.Skipped)
	}
	ch1 := plan.Batches[0].Changes[0].Value
	ch2 := plan.Batches[1].Changes[0].Value
	if ch1 == ch2 {
		t.Fatalf("two planned DFS moves collided on channel %s", ch1)
	}
}

func TestBuildAdvisorRadioPlanDFSSkipDeduplicated(t *testing.T) {
	t.Parallel()
	rep := advisorReport{
		Suggestions: []advisorSuggestion{
			{Code: "dfs_radar", Kind: "setting", Devices: []string{"Unknown AP"}, DeviceIDs: []string{"d9"}},
			{Code: "dfs_radar", Kind: "setting", Devices: []string{"Unknown AP"}, DeviceIDs: []string{"d9"}},
		},
	}
	plan := buildAdvisorRadioPlan(rep, nil, nil, time.Now())
	if len(plan.Skipped) != 1 || !strings.Contains(plan.Skipped[0].Reason, "no stored configuration snapshot") {
		t.Fatalf("expected 1 deduplicated skip for missing snapshot, got %+v", plan.Skipped)
	}
}

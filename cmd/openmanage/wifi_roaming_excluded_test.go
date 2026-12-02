package main

import (
	"testing"

	"github.com/NishantJh/OpenManage/cmd/openmanage/advisor"
)

func TestApplyRoamingExclusions(t *testing.T) {
	t.Parallel()
	rep := roamingReport{Networks: []roamingNetwork{
		{SSID: "Home", Issues: []roamingIssue{{Level: "problem", Code: "fast_roaming_mixed"}}},
		{SSID: "Hall-IoT", Issues: []roamingIssue{{Level: "problem", Code: "fast_roaming_mixed"}}},
	}}
	applyRoamingExclusions(&rep, map[string]bool{"Hall-IoT": true})
	if rep.Networks[0].Excluded || len(rep.Networks[0].Issues) != 1 {
		t.Fatalf("Home must be untouched: %+v", rep.Networks[0])
	}
	iot := rep.Networks[1]
	if !iot.Excluded || len(iot.Issues) != 0 || !iot.Uniform {
		t.Fatalf("Hall-IoT must be excluded with no issues: %+v", iot)
	}
}

func TestAdvisorSkipsExcludedNetwork(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.a":      "wifi-iface",
		"wireless.a.ssid": "Hall-IoT",
		"wireless.a.mode": "ap",
	}
	in := advisorInput{Devices: []roamingDevice{{ID: "d1", Name: "AP1", Cfg: cfg}}}
	if got := advisor.RoamingGaps(in, []string{"d1"}); len(got) == 0 {
		t.Fatal("expected gaps before exclusion")
	}
	in.RoamingExcluded = map[string]bool{"Hall-IoT": true}
	if got := advisor.RoamingGaps(in, []string{"d1"}); len(got) != 0 {
		t.Fatalf("excluded network must give no gaps: %v", got)
	}
}

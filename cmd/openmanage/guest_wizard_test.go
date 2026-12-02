package main

import (
	"strings"
	"testing"
	"time"
)

func TestGuestWizardPlanReady(t *testing.T) {
	t.Parallel()
	p, msg := buildGuestWizardPlan(vlanPlanTestInputs(), guestWizardRequest{}, time.Now())
	if msg != "" || !p.Ready || !p.ReadOnly || p.VLANID != 20 {
		t.Fatalf("%q %#v", msg, p)
	}
	var kinds []string
	for _, s := range p.Steps {
		kinds = append(kinds, s.Kind)
		if (s.Kind == "ap" || s.Kind == "ssid") && !s.NeedsTest {
			t.Fatalf("step %s must need the path test", s.Kind)
		}
	}
	want := "router,path_test,switch,ap,ssid"
	if got := strings.Join(kinds, ","); got != want {
		t.Fatalf("steps %s want %s", got, want)
	}
	// No SSID step before the path test.
	for i, k := range kinds {
		if k == "ssid" && i < 2 {
			t.Fatal("ssid before path test")
		}
	}
}

func TestGuestWizardRefusesWithoutRouter(t *testing.T) {
	t.Parallel()
	in := vlanPlanTestInputs()
	for i := range in {
		if in[i].Role == "router" {
			in[i].Role = "access_point"
		}
	}
	p, msg := buildGuestWizardPlan(in, guestWizardRequest{}, time.Now())
	if msg != "" || p.Ready || p.Alternative != "share" || len(p.Steps) != 0 || !strings.Contains(p.Refusal, "Share guest Wi-Fi") {
		t.Fatalf("%q %#v", msg, p)
	}
}

func TestGuestWizardRefusesWirelessOnlyAP(t *testing.T) {
	t.Parallel()
	inputs := vlanPlanTestInputs()
	inputs[1].Obs = parseVLANObservation(`release 24.10.0
kind br-lan bridge
link br-lan up 0
kind phy0-ap0 wifi
link phy0-ap0 up 0
neigh 192.168.1.1 aa:bb:cc:00:00:01
brport br-lan phy0-ap0 3
fdb br-lan AA:BB:CC:00:00:01 03 00
`)
	p, msg := buildGuestWizardPlan(inputs, guestWizardRequest{}, time.Now())
	if msg != "" || p.Ready || p.Alternative != "share" {
		t.Fatalf("%q %#v", msg, p)
	}
}

func TestGuestWizardLeavesOutChosenAP(t *testing.T) {
	t.Parallel()
	in := vlanPlanTestInputs()
	p, _ := buildGuestWizardPlan(in, guestWizardRequest{Include: []string{"none"}}, time.Now())
	if !p.Ready || len(p.Skipped) != 1 {
		t.Fatalf("%#v", p)
	}
	for _, s := range p.Steps {
		if s.Kind == "ap" || s.Kind == "ssid" {
			t.Fatalf("unexpected %s step", s.Kind)
		}
	}
}

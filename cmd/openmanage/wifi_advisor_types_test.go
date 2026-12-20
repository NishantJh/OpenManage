package main

import "testing"

func TestClassifyClientType(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"Dads-iPhone": clientTypePhone, "Galaxy-S23": clientTypePhone, "iPad-Air": clientTypeTablet,
		"galaxy-tab-s8": clientTypeTablet, "MacBook-Pro": clientTypeLaptop, "DESKTOP-AB12": clientTypeLaptop,
		"LivingRoom-TV": clientTypeTV, "Roku-Ultra": clientTypeTV, "shellyplug-1": clientTypeSmart,
		"ESP_1A2B": clientTypeOther, "Galaxy Tab S9": clientTypeTablet, "esp32-sensor": clientTypeSmart, "": clientTypeOther, "xyz": clientTypeOther,
	}
	for name, want := range cases {
		if got := classifyClientType(name); got != want {
			t.Errorf("%q: got %s want %s", name, got, want)
		}
	}
}

func TestTypeQualityFlagsClingingType(t *testing.T) {
	t.Parallel()
	var hours []advisorHour
	// Two laptops cling for 6 hours each (connected to weak ap1, ap2 strong); two phones sit well.
	for _, c := range []string{"l1", "l2"} {
		for h := 0; h < 6; h++ {
			hours = append(hours, hourRow(c, "ap1", h, -80, true), hourRow(c, "ap2", h, -60, false))
		}
	}
	for _, c := range []string{"p1", "p2"} {
		for h := 0; h < 6; h++ {
			hours = append(hours, hourRow(c, "ap1", h, -55, true), hourRow(c, "ap2", h, -70, false))
		}
	}
	in := advInput(hours)
	in.ClientTypes = map[string]string{"l1": clientTypeLaptop, "l2": clientTypeLaptop, "p1": clientTypePhone, "p2": clientTypePhone}
	rep := analyzeAdvisor(in, advBase)
	got := findCode(rep, "type_sticky")
	if len(got) != 1 || got[0].Title != "Laptops hold on to weak Wi-Fi more than other devices" {
		t.Fatalf("suggestions: %+v", got)
	}
	var lap *advisorTypeStat
	for i := range rep.Types {
		if rep.Types[i].Type == clientTypeLaptop {
			lap = &rep.Types[i]
		}
	}
	if lap == nil || lap.Clients != 2 || lap.StickyHours != 12 || lap.ConnectedHours != 12 || lap.StickyPercent != 100 {
		t.Fatalf("laptop stat: %+v", lap)
	}
}

func TestTypeQualityNoFlagWhenAllTypesCling(t *testing.T) {
	t.Parallel()
	var hours []advisorHour
	for _, c := range []string{"l1", "l2", "p1", "p2"} {
		for h := 0; h < 6; h++ {
			hours = append(hours, hourRow(c, "ap1", h, -80, true), hourRow(c, "ap2", h, -60, false))
		}
	}
	in := advInput(hours)
	in.ClientTypes = map[string]string{"l1": clientTypeLaptop, "l2": clientTypeLaptop, "p1": clientTypePhone, "p2": clientTypePhone}
	if got := findCode(analyzeAdvisor(in, advBase), "type_sticky"); len(got) != 0 {
		t.Fatalf("expected none: %+v", got)
	}
}

func TestTypeQualityCountsRoamsAndBounces(t *testing.T) {
	t.Parallel()
	in := advInput(nil)
	in.ClientTypes = map[string]string{"c1": clientTypeTV}
	in.Roams = []advisorRoam{
		{ClientID: "c1", From: "ap1", To: "ap2", At: advBase},
		{ClientID: "c1", From: "ap2", To: "ap1", At: advBase.Add(5 * 60e9)},
	}
	rep := analyzeAdvisor(in, advBase)
	if len(rep.Types) != 1 || rep.Types[0].Roams != 2 || rep.Types[0].BackAndForth != 1 || rep.Types[0].Clients != 1 {
		t.Fatalf("types: %+v", rep.Types)
	}
	// Mobile devices still count roams, but not back-and-forth bounces.
	in.ClientTypes = map[string]string{"c1": clientTypePhone}
	rep = analyzeAdvisor(in, advBase)
	if len(rep.Types) != 1 || rep.Types[0].Roams != 2 || rep.Types[0].BackAndForth != 0 {
		t.Fatalf("phone types: %+v", rep.Types)
	}
}

func TestTypeQualityNeedsTwoClientsWithHours(t *testing.T) {
	t.Parallel()
	var hours []advisorHour
	for h := 0; h < 12; h++ {
		hours = append(hours, hourRow("l1", "ap1", h, -80, true), hourRow("l1", "ap2", h, -60, false))
	}
	for _, c := range []string{"p1", "p2"} {
		for h := 0; h < 6; h++ {
			hours = append(hours, hourRow(c, "ap1", h, -55, true), hourRow(c, "ap2", h, -70, false))
		}
	}
	in := advInput(hours)
	in.ClientTypes = map[string]string{"l1": clientTypeLaptop, "l2": clientTypeLaptop, "p1": clientTypePhone, "p2": clientTypePhone}
	in.Roams = []advisorRoam{{ClientID: "l2", From: "ap1", To: "ap2", At: advBase}}
	if got := findCode(analyzeAdvisor(in, advBase), "type_sticky"); len(got) != 0 {
		t.Fatalf("one laptop with hours must not flag the type: %+v", got)
	}
}

func TestTypesNeverNil(t *testing.T) {
	t.Parallel()
	if rep := analyzeAdvisor(advInput(nil), advBase); rep.Types == nil {
		t.Fatal("types must serialize as [], not null")
	}
}

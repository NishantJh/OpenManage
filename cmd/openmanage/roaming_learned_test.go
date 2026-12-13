package main

import (
	"testing"
	"time"
)

// learnedDays builds n days of hourly rows ending at advBase: client c is connected to ap1 at
// -80 dBm while ap2 hears it at -60 (sticky) or, when good, connected at -55.
func learnedDays(n int, client string, sticky bool, end time.Time) []advisorHour {
	var out []advisorHour
	for d := 0; d < n; d++ {
		at := end.Add(-time.Duration(d)*24*time.Hour - time.Hour)
		if sticky {
			out = append(out, advisorHour{ClientID: client, DeviceID: "ap1", Hour: at, Stats: statsOf(-80, 4, true).summary()},
				advisorHour{ClientID: client, DeviceID: "ap2", Hour: at, Stats: statsOf(-60, 4, false).summary()})
		} else {
			out = append(out, advisorHour{ClientID: client, DeviceID: "ap1", Hour: at, Stats: statsOf(-55, 4, true).summary()})
		}
	}
	return out
}

func learnedRoams(n int, client string, end time.Time) []advisorRoam {
	var out []advisorRoam
	for i := 0; i < n; i++ {
		at := end.Add(-time.Duration(i) * 5 * time.Minute)
		if i%2 == 0 {
			out = append(out, advisorRoam{ClientID: client, From: "ap1", To: "ap2", At: at})
		} else {
			out = append(out, advisorRoam{ClientID: client, From: "ap2", To: "ap1", At: at})
		}
	}
	return out
}

var learnedNets = []learnedNetwork{{SSID: "Home", APs: []string{"Bedroom", "Hall"}}}

func TestLearnedCollectingUntilEnoughData(t *testing.T) {
	t.Parallel()
	in := learnedInput{Advisor: advInput(learnedDays(2, "c1", true, advBase)), Networks: learnedNets}
	in.Advisor.Roams = learnedRoams(12, "c1", advBase)
	rep := analyzeLearned(in, advBase)
	if rep.Progress.Ready || len(rep.Suggestions) != 0 {
		t.Fatalf("must still be collecting: %+v", rep.Progress)
	}
	if rep.Progress.Days != 2 || rep.Progress.Clients != 1 || rep.Progress.Roams != 12 {
		t.Fatalf("progress: %+v", rep.Progress)
	}
}

func TestLearnedSuggestsProfileWhenReadyAndNotApplied(t *testing.T) {
	t.Parallel()
	var hours []advisorHour
	var roams []advisorRoam
	for _, c := range []string{"c1", "c2", "c3"} {
		hours = append(hours, learnedDays(4, c, true, advBase)...)
		roams = append(roams, learnedRoams(6, c, advBase.Add(-30*time.Minute))...)
	}
	in := learnedInput{Advisor: advInput(hours), Networks: append([]learnedNetwork{{SSID: "Done", APs: []string{"A", "B"}, Applied: true}, {SSID: "Solo", APs: []string{"A"}}}, learnedNets...)}
	in.Advisor.Roams = roams
	rep := analyzeLearned(in, advBase)
	if !rep.Progress.Ready {
		t.Fatalf("should be ready: %+v", rep.Progress)
	}
	if len(rep.Suggestions) != 1 || rep.Suggestions[0].SSID != "Home" {
		t.Fatalf("only the unprofiled multi-AP network: %+v", rep.Suggestions)
	}
	if rep.Overall.Bounces == 0 || rep.Overall.StickyHours == 0 {
		t.Fatalf("evidence: %+v", rep.Overall)
	}
}

func TestLearnedNoSuggestionWhenRoamingIsFine(t *testing.T) {
	t.Parallel()
	var hours []advisorHour
	var roams []advisorRoam
	for i, c := range []string{"c1", "c2", "c3"} {
		hours = append(hours, learnedDays(4, c, false, advBase)...)
		for j := 0; j < 4; j++ { // spaced one-way roams, no bounces
			roams = append(roams, advisorRoam{ClientID: c, From: "ap1", To: "ap2", At: advBase.Add(-time.Duration(i*10+j) * 4 * time.Hour)})
		}
	}
	in := learnedInput{Advisor: advInput(hours), Networks: learnedNets}
	in.Advisor.Roams = roams
	rep := analyzeLearned(in, advBase)
	if !rep.Progress.Ready || len(rep.Suggestions) != 0 {
		t.Fatalf("nothing to suggest: %+v %+v", rep.Progress, rep.Suggestions)
	}
}

func TestLearnedBeforeAfterVerdicts(t *testing.T) {
	t.Parallel()
	applied := advBase.Add(-5 * 24 * time.Hour)
	mk := func(afterSticky bool, afterDays int) learnedInput {
		hours := learnedDays(5, "c1", true, applied) // 5 troubled days before
		hours = append(hours, learnedDays(afterDays, "c1", afterSticky, advBase)...)
		in := learnedInput{Advisor: advInput(hours), Applied: []learnedAppliedRun{{ID: 7, SSID: "Home", AppliedAt: applied}}}
		return in
	}
	cases := []struct {
		name   string
		sticky bool
		days   int
		want   string
	}{
		{"too early", false, 2, "waiting"},
		{"better", false, 5, "better"},
		{"worse is not the same as better", true, 5, "similar"},
	}
	for _, c := range cases {
		rep := analyzeLearned(mk(c.sticky, c.days), advBase)
		if len(rep.Comparisons) != 1 || rep.Comparisons[0].Status != c.want {
			t.Fatalf("%s: %+v", c.name, rep.Comparisons)
		}
	}
	// More trouble after: every day sticky for several clients.
	in := mk(true, 5)
	for _, c := range []string{"c2", "c3"} {
		in.Advisor.Hours = append(in.Advisor.Hours, learnedDays(5, c, true, advBase)...)
	}
	rep := analyzeLearned(in, advBase)
	if rep.Comparisons[0].Status != "worse" {
		t.Fatalf("worse: %+v", rep.Comparisons[0])
	}
}

func TestLearnedUsesNewestAppliedRunOnly(t *testing.T) {
	t.Parallel()
	in := learnedInput{Advisor: advInput(nil), Applied: []learnedAppliedRun{
		{ID: 1, SSID: "Home", AppliedAt: advBase.Add(-10 * 24 * time.Hour)},
		{ID: 2, SSID: "Home", AppliedAt: advBase.Add(-2 * 24 * time.Hour)},
	}}
	rep := analyzeLearned(in, advBase)
	if len(rep.Comparisons) != 1 || rep.Comparisons[0].RunID != 2 {
		t.Fatalf("%+v", rep.Comparisons)
	}
}

func TestLearnedNetworksPersonalSecurityOnly(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(`package wireless
config wifi-iface 'a'
	option mode 'ap'
	option ssid 'Home'
	option encryption 'sae'
config wifi-iface 'b'
	option mode 'ap'
	option ssid 'Corp'
	option encryption 'wpa2'
config wifi-iface 'c'
	option mode 'ap'
	option ssid 'Off'
	option encryption 'psk2'
	option disabled '1'
`)
	if err != nil {
		t.Fatal(err)
	}
	nets := learnedNetworks([]roamingDevice{{ID: "1", Name: "Hall", Cfg: cfg}, {ID: "2", Name: "Bed", Cfg: cfg}}, map[string]bool{"Home": true}, nil)
	if len(nets) != 1 || nets[0].SSID != "Home" || len(nets[0].APs) != 2 || !nets[0].Applied {
		t.Fatalf("%+v", nets)
	}
	// Excluded SSIDs are omitted.
	if ex := learnedNetworks([]roamingDevice{{ID: "1", Name: "Hall", Cfg: cfg}}, nil, map[string]bool{"Home": true}); len(ex) != 0 {
		t.Fatalf("excluded SSID should be omitted: %+v", ex)
	}
	// Network already carrying 802.11r/k in UCI is marked Applied even without a profile run row.
	cfgOn, err := parseUCIExport(`package wireless
config wifi-iface 'a'
	option mode 'ap'
	option ssid 'Home'
	option encryption 'sae'
	option ieee80211r '1'
	option ieee80211k '1'
	option ft_over_ds '0'
	option mobility_domain '1234'
`)
	if err != nil {
		t.Fatal(err)
	}
	if on := learnedNetworks([]roamingDevice{{ID: "1", Name: "Hall", Cfg: cfgOn}}, nil, nil); len(on) != 1 || !on[0].Applied {
		t.Fatalf("already-configured UCI roaming should be marked Applied: %+v", on)
	}
}

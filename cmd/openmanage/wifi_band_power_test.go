package main

import (
	"strings"
	"testing"
	"time"
)

func dualBandCfg(p24, p5 string) uciConfig {
	cfg := uciConfig{}
	for radio, v := range map[string][3]string{"radio0": {"2g", "1", p24}, "radio1": {"5g", "36", p5}} {
		cfg["wireless."+radio] = "wifi-device"
		cfg["wireless."+radio+".band"] = v[0]
		cfg["wireless."+radio+".channel"] = v[1]
		cfg["wireless."+radio+".txpower"] = v[2]
		s := "wireless.default_" + radio
		cfg[s], cfg[s+".device"], cfg[s+".mode"], cfg[s+".ssid"] = "wifi-iface", radio, "ap", "Home"
	}
	return cfg
}

// Devices join the band that sounds louder, so 2.4 GHz at or above 5 GHz power keeps them on 2.4.
func TestBandPowerAdvice(t *testing.T) {
	t.Parallel()
	run := func(cfg uciConfig, excluded map[string]bool) (advisorReport, advisorRadioPlan) {
		devices := []roamingDevice{planTestDevice("d1", "Hall AP", cfg)}
		rep := analyzeAdvisor(advisorInput{Devices: devices, DeviceNames: map[string]string{"d1": "Hall AP"}, RoamingExcluded: excluded}, time.Now())
		kept := rep.Suggestions[:0]
		for _, s := range rep.Suggestions {
			if s.Code == "band_power" {
				kept = append(kept, s)
			}
		}
		rep.Suggestions = kept
		return rep, buildAdvisorRadioPlan(rep, devices, map[string]string{"d1": "access_point"}, time.Now())
	}
	rep, plan := run(dualBandCfg("22", "20"), nil)
	if len(rep.Suggestions) != 1 || !strings.Contains(rep.Suggestions[0].Detail, "2.4 GHz-only devices") {
		t.Fatalf("suggestions = %+v", rep.Suggestions)
	}
	if got := itemValue(t, plan, "Hall AP", "wireless.radio0.txpower"); got != "16" {
		t.Fatalf("2.4 GHz target = %s, want 16", got)
	}
	if len(plan.Batches[0].Changes) != 1 || rep.Suggestions[0].Fix == nil || len(rep.Suggestions[0].Fix.Items) != 1 {
		t.Fatalf("only 2.4 GHz changes, through the card's review: %+v %+v", plan.Batches, rep.Suggestions[0].Fix)
	}
	mesh := dualBandCfg("22", "20")
	mesh["wireless.mesh0"], mesh["wireless.mesh0.device"], mesh["wireless.mesh0.mode"] = "wifi-iface", "radio0", "mesh"
	for name, cfg := range map[string]uciConfig{"2.4 GHz carries the uplink": mesh, "already lower": dualBandCfg("16", "20"), "automatic power": dualBandCfg("", "")} {
		if rep, _ := run(cfg, nil); len(rep.Suggestions) != 0 {
			t.Errorf("%s: %+v", name, rep.Suggestions)
		}
	}
	if rep, _ := run(dualBandCfg("22", "20"), map[string]bool{"Home": true}); len(rep.Suggestions) != 0 {
		t.Errorf("no-roaming network: %+v", rep.Suggestions)
	}
}

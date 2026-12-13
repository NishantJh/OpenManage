package main

import (
	"strings"
	"testing"
)

func ledRecs(lines ...string) []deviceRecord {
	var recs []deviceRecord
	for _, l := range lines {
		p := strings.Split(l, "|")
		recs = append(recs, deviceRecord{Category: "device", Entity: entityLED, Key: p[0], Fields: map[string]string{
			"role": ledRoleFromName(p[0]), "trigger": p[1], "brightness": p[2], "max": p[3], "multi": p[4], "can_timer": p[5], "can_pattern": p[6]}})
	}
	return recs
}

func TestLEDParts(t *testing.T) {
	for _, c := range []struct{ in, color, fn string }{
		{"green:status", "green", "status"}, {"tp-link:blue:wlan-2g", "blue", "wlan-2g"}, {"red:power", "red", "power"},
		{"mt76-phy0", "", "mt76-phy0"}, {"amber:status", "yellow", "status"}, {"rgb:status", "", "status"}, {"white", "white", "white"},
	} {
		if co, fn := ledParts(c.in); co != c.color || fn != c.fn {
			t.Errorf("%s: got %q %q", c.in, co, fn)
		}
	}
}

func TestLEDGroupsSkipPortAndWifi(t *testing.T) {
	u := ledUnitsFromRecords(ledRecs("green:status|none|1|1||true|true", "red:status|none|0|1||true|false",
		"green:lan|none|0|1||false|false", "green:wlan|none|0|1||false|false"))
	g := ledGroups(u)
	if len(g) != 1 || g[0].Key != "status" || !g[0].CanColor || len(g[0].LEDs) != 2 || !g[0].CanBreathe || !g[0].CanBlink {
		t.Fatalf("%+v", g)
	}
}

func TestLEDPlanTwoSingleColorLEDs(t *testing.T) {
	u := ledUnitsFromRecords(ledRecs("green:status|none|0|1||true|false", "red:status|none|0|1||true|false"))
	g, _ := pickLEDGroup(ledGroups(u), "")
	acts, approx := ledPlan(g, ledStyle{"red", "fast"})
	if approx || len(acts) != 2 || acts[1].LED != "red:status" || acts[1].Trigger != "timer" || acts[0].Trigger != "none" || acts[0].Brightness != 0 {
		t.Fatalf("red fast: %+v approx=%v", acts, approx)
	}
	acts, _ = ledPlan(g, ledStyle{"yellow", "steady"})
	if acts[0].Brightness != 1 || acts[1].Brightness != 1 {
		t.Errorf("yellow from red+green: %+v", acts)
	}
	acts, approx = ledPlan(g, ledStyle{"blue", "steady"})
	if !approx || acts[0].Brightness != 1 {
		t.Errorf("blue falls back and says so: %+v %v", acts, approx)
	}
	// Breathing needs the pattern trigger; without it the look is steady and flagged.
	acts, approx = ledPlan(g, ledStyle{"green", "breathe"})
	if !approx || acts[0].Trigger != "none" {
		t.Errorf("breathe without pattern: %+v %v", acts, approx)
	}
}

func TestLEDPlanMulticolorAndPattern(t *testing.T) {
	u := ledUnitsFromRecords(ledRecs("rgb:status|none|0|255|blue green red|true|true"))
	g, _ := pickLEDGroup(ledGroups(u), "")
	if !g.CanColor {
		t.Fatal("multicolor LED can show colors")
	}
	acts, approx := ledPlan(g, ledStyle{"yellow", "breathe"})
	if approx || len(acts) != 1 || acts[0].Intensity != "0 160 255" || acts[0].Trigger != "pattern" || acts[0].Pattern != "0 1000 255 1000" {
		t.Fatalf("%+v %v", acts, approx)
	}
	if acts, _ = ledPlan(g, ledStyle{"off", ""}); acts[0].Trigger != "none" || acts[0].Brightness != 0 {
		t.Errorf("off: %+v", acts)
	}
}

func TestLEDSingleColorUsesPatternPreset(t *testing.T) {
	u := ledUnitsFromRecords(ledRecs("blue:status|default-on|1|1||true|false"))
	g, _ := pickLEDGroup(ledGroups(u), "")
	m := defaultLEDMapping(g)
	if g.CanColor || m[ledOK].Pattern != "steady" || m[ledLinkDown].Pattern != "fast" || !validLEDMapping(m) {
		t.Fatalf("%+v %+v", g, m)
	}
	acts, approx := ledPlan(g, m[ledLinkDown])
	if approx || acts[0].DelayOn != 150 {
		t.Errorf("%+v", acts)
	}
}

func TestLEDMatches(t *testing.T) {
	u := ledUnitsFromRecords(ledRecs("green:status|none|1|1||true|false"))
	if !ledMatches([]ledAction{{LED: "green:status", Trigger: "none", Brightness: 1}}, u) {
		t.Error("same look")
	}
	if ledMatches([]ledAction{{LED: "green:status", Trigger: "timer", Brightness: 1}}, u) || ledMatches([]ledAction{{LED: "x", Trigger: "none"}}, u) {
		t.Error("different look")
	}
}

func TestLEDStateFromProbe(t *testing.T) {
	p := parseLEDProbe("gw=192.168.1.1\ndev=br-lan\ndrv=\ngwok=1\nnet=1")
	cases := []struct {
		p                   ledProbe
		status, judge, want string
	}{
		{p, "online", "internet", ledOK},
		{p, "degraded", "internet", ledAttention},
		{ledProbe{Gateway: "g", GatewayOK: true, Known: true}, "online", "internet", ledNoInternet},
		{ledProbe{Gateway: "g", GatewayOK: true, Known: true}, "online", "gateway", ledOK},
		{ledProbe{Gateway: "", Known: true}, "online", "internet", ledLinkDown},
		{ledProbe{Gateway: "g", Dev: "usb0", Driver: "rndis_host", GatewayOK: true, NetOK: true, Known: true}, "online", "internet", ledTether},
		{ledProbe{}, "online", "internet", ""},
	}
	for i, c := range cases {
		if got := ledStateFrom(c.p, c.status, c.judge); got != c.want {
			t.Errorf("case %d: got %q want %q", i, got, c.want)
		}
	}
	if p := parseLEDProbe("gw=1.1.1.1; rm\ndev=a b"); p.Gateway != "" || p.Dev != "" {
		t.Errorf("odd tokens dropped: %+v", p)
	}
}

func TestLEDViewAndMappingValidation(t *testing.T) {
	v := buildLEDView(nil, ledConfig{})
	if v.Available || v.Reason == "" || v.Groups == nil {
		t.Errorf("no LEDs: %+v", v)
	}
	u := ledUnitsFromRecords(ledRecs("green:status|none|1|1||true|true", "red:status|none|0|1||true|true"))
	v = buildLEDView(u, ledConfig{Enabled: true})
	if !v.Available || len(v.States) != len(ledStates) || v.Custom || v.Group != "status" {
		t.Fatalf("%+v", v)
	}
	if validLEDMapping(ledMapping{"ok": {"green", "steady"}}) || validLEDMapping(func() ledMapping {
		m := defaultLEDMapping(ledGroup{CanColor: true})
		m[ledOK] = ledStyle{"pink", "steady"}
		return m
	}()) {
		t.Error("bad mappings accepted")
	}
}

func TestLEDApplyInput(t *testing.T) {
	m := ledApplyInput(ledAction{LED: "a", Trigger: "timer", Brightness: 1, DelayOn: 700, DelayOff: 700})
	if m["delay_on"] != "700" || m["trigger"] != "timer" || m["intensity"] != "" {
		t.Errorf("%+v", m)
	}
}

func TestBoardFactsParsesColorFields(t *testing.T) {
	l := parseBoardFacts("@@board\n{\"model\":{\"id\":\"x\"}}\n@@leds\nrgb:status|none [pattern] timer|0|255|red green blue\nold|none|0\n")
	if len(l.LEDs) != 2 || l.LEDs[0].Max != 255 || l.LEDs[0].Multi != "red green blue" || !l.LEDs[0].CanPattern || !l.LEDs[0].CanTimer || l.LEDs[1].Max != 0 {
		t.Fatalf("%+v", l.LEDs)
	}
	if got := cleanMultiIndex("red; rm"); got != "" {
		t.Errorf("odd index kept: %q", got)
	}
}

func TestLEDGroupsSkipBoardNamedActivityLights(t *testing.T) {
	u := ledUnitsFromRecords(ledRecs("green:lan|none|0|1||true|false", "green:wan|none|0|1||true|false", "orange:wan|none|0|1||true|false",
		"mt76-phy0|none|0|255||true|false", "green:wifi5g|none|0|1||true|false", "green:power|none|1|1||true|false", "green:wps|none|0|1||true|false"))
	for i := range u {
		u[i].Role = u[i].Function // board.json keys give roles such as "lan"
	}
	g := ledGroups(u)
	if len(g) != 2 || g[0].Key != "power" || g[1].Key != "wps" {
		t.Fatalf("%+v", g)
	}
}

func TestLEDWriteCommandsTolerateAbsentFields(t *testing.T) {
	// jsonfilter exits 1 for a missing field; assignments must not be chained with &&.
	for _, op := range []operation{ledApplyOperation, ledRestoreOperation} {
		if strings.Contains(op.command, "&& t=$(f") || strings.Contains(op.command, "&& i=$(f") || strings.Contains(op.command, "&& on=$(f") {
			t.Errorf("%s chains field reads with &&", op.Name)
		}
	}
}

func TestLEDProbeOtherServiceAndOneStepBreathing(t *testing.T) {
	if p := parseLEDProbe("gw=1.1.1.1\nledsvc=wan-led\nledsvc=other\nnet=1"); p.OtherService != "wan-led" {
		t.Errorf("%+v", p)
	}
	u := ledUnitsFromRecords(ledRecs("green:status|none|0|1||true|true"))
	g, _ := pickLEDGroup(ledGroups(u), "")
	if _, approx := ledPlan(g, ledStyle{"green", "breathe"}); !approx {
		t.Error("breathing on a 1-step light is a blink: flag it")
	}
	u = ledUnitsFromRecords(ledRecs("green:status|none|0|255||true|true"))
	g, _ = pickLEDGroup(ledGroups(u), "")
	if _, approx := ledPlan(g, ledStyle{"green", "breathe"}); approx {
		t.Error("a ramping light breathes for real")
	}
}

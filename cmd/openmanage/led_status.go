package main

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Status light (docs/dev/design/led-status.md). Pure logic: group the device LEDs read by the
// board facts (S14), choose a look for each network state, and turn a look into the sysfs
// writes that show it. Nothing here touches a device or the database.

// Network states a light can show. Each is judged from one fixed read of the device.
const (
	ledOK         = "ok"
	ledAttention  = "attention"
	ledTether     = "tether"
	ledNoInternet = "no_internet"
	ledLinkDown   = "link_down"
)

var ledStates = []struct{ Key, Label, Help string }{
	{ledOK, "All good", "The device reaches its gateway and the internet."},
	{ledAttention, "Needs a look", "The device answers but a health check failed."},
	{ledTether, "Phone or modem link", "The internet comes in over a USB or mobile link."},
	{ledNoInternet, "No internet", "The device reaches its gateway but not the internet."},
	{ledLinkDown, "Link down", "The device has no route or cannot reach its gateway."},
}

func validLEDState(s string) bool {
	for _, st := range ledStates {
		if st.Key == s {
			return true
		}
	}
	return false
}

// Colors and patterns a state can use.
var (
	ledColors   = []string{"green", "yellow", "red", "blue", "white", "off"}
	ledPatterns = []string{"steady", "breathe", "slow", "fast"}
)

type ledStyle struct {
	Color   string `json:"color"`
	Pattern string `json:"pattern"`
}

// ledMapping maps every state to a style.
type ledMapping map[string]ledStyle

// validLEDMapping accepts only a full mapping of known words (the browser sends it).
func validLEDMapping(m ledMapping) bool {
	if len(m) != len(ledStates) {
		return false
	}
	for _, st := range ledStates {
		s, ok := m[st.Key]
		if !ok || !inList(ledColors, s.Color) || (s.Color != "off" && !inList(ledPatterns, s.Pattern)) {
			return false
		}
	}
	return true
}

func inList(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ledUnit is one LED as the light logic sees it.
type ledUnit struct {
	Name       string
	Color      string // red, green, blue, yellow, white; "" when the name has none
	Function   string
	Role       string
	Trigger    string
	Brightness int
	Max        int
	Multi      []string // channel order of a multicolor LED
	CanTimer   bool
	CanPattern bool
}

// ledGroup is the LEDs that share one function (green:status + red:status, or one lone LED).
// A group is the unit the user picks.
type ledGroup struct {
	Key, Label string
	LEDs       []ledUnit
	Colors     []string // distinct lit colors the group can show
	CanColor   bool
	CanBlink   bool
	CanBreathe bool
	rank       int
}

var ledColorWords = map[string]string{"red": "red", "green": "green", "blue": "blue", "yellow": "yellow", "amber": "yellow",
	"orange": "yellow", "white": "white"}

var ledSplit = regexp.MustCompile(`[:]+`)

// ledParts reads the kernel naming scheme (devicename:color:function) loosely: any colon word
// that is a color is the color, the last other word is the function. Names with no colon use the
// whole name as the function.
func ledParts(name string) (color, function string) {
	n := strings.ToLower(name)
	words := ledSplit.Split(n, -1)
	if len(words) == 1 {
		if c, ok := ledColorWords[n]; ok {
			return c, n
		}
		return "", n
	}
	var rest []string
	for _, w := range words {
		if c, ok := ledColorWords[w]; ok && color == "" {
			color = c
			continue
		}
		if w != "" {
			rest = append(rest, w)
		}
	}
	if len(rest) > 1 {
		rest = rest[1:] // the first word is the device name (tp-link, mt76-phy0)
	}
	if len(rest) == 0 {
		return color, name
	}
	return color, rest[len(rest)-1]
}

// ledUnitsFromRecords builds units from the stored `device / led` records.
func ledUnitsFromRecords(recs []deviceRecord) []ledUnit {
	var out []ledUnit
	for _, r := range recs {
		if r.Category != "device" || r.Entity != entityLED {
			continue
		}
		u := ledUnit{Name: r.Key, Role: r.Fields["role"], Trigger: r.Fields["trigger"],
			CanTimer: r.Fields["can_timer"] == "true", CanPattern: r.Fields["can_pattern"] == "true"}
		u.Color, u.Function = ledParts(r.Key)
		u.Brightness, _ = strconv.Atoi(r.Fields["brightness"])
		u.Max, _ = strconv.Atoi(r.Fields["max"])
		if u.Max <= 0 {
			u.Max = 1
		}
		u.Multi = strings.Fields(r.Fields["multi"])
		if len(u.Multi) > 0 {
			u.Color = ""
		}
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ledGroups groups units by function. Port and Wi-Fi activity lights are left out: they are
// driven by traffic and would only confuse a status light.
func ledGroups(units []ledUnit) []ledGroup {
	by := map[string]*ledGroup{}
	var order []string
	for _, u := range units {
		if ledIsActivity(u) {
			continue
		}
		g := by[u.Function]
		if g == nil {
			g = &ledGroup{Key: u.Function, Label: u.Function}
			by[u.Function] = g
			order = append(order, u.Function)
		}
		g.LEDs = append(g.LEDs, u)
	}
	var out []ledGroup
	for _, k := range order {
		g := by[k]
		seen := map[string]bool{}
		multi := false
		for _, u := range g.LEDs {
			if len(u.Multi) > 0 {
				multi = true
			} else if u.Color != "" && !seen[u.Color] {
				seen[u.Color] = true
				g.Colors = append(g.Colors, u.Color)
			}
			g.CanBlink = g.CanBlink || u.CanTimer
			g.CanBreathe = g.CanBreathe || u.CanPattern
		}
		sort.Strings(g.Colors)
		g.CanColor = multi || len(g.Colors) > 1
		g.rank = 1
		if g.LEDs[0].Role == "running" {
			g.rank = 0
		}
		if g.CanColor {
			g.rank -= 2
		}
		out = append(out, *g)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].rank < out[j].rank })
	return out
}

// pickLEDGroup returns the group with this key, or the best default.
func pickLEDGroup(groups []ledGroup, key string) (ledGroup, bool) {
	for _, g := range groups {
		if g.Key == key {
			return g, true
		}
	}
	if len(groups) > 0 {
		return groups[0], true
	}
	return ledGroup{}, false
}

// defaultLEDMapping is the Simple preset. A group that can show colors uses colors; a single
// color group tells the states apart by pattern only.
func defaultLEDMapping(g ledGroup) ledMapping {
	if g.CanColor {
		return ledMapping{
			ledOK:         {"green", "breathe"},
			ledAttention:  {"yellow", "slow"},
			ledTether:     {"blue", "breathe"},
			ledNoInternet: {"red", "slow"},
			ledLinkDown:   {"red", "fast"},
		}
	}
	return ledMapping{
		ledOK:         {"green", "steady"},
		ledAttention:  {"green", "slow"},
		ledTether:     {"green", "breathe"},
		ledNoInternet: {"green", "slow"},
		ledLinkDown:   {"green", "fast"},
	}
}

// ledAction is the write set for one LED.
type ledAction struct {
	LED        string `json:"led"`
	Trigger    string `json:"trigger"` // none, timer or pattern
	Brightness int    `json:"brightness"`
	DelayOn    int    `json:"delay_on,omitempty"`
	DelayOff   int    `json:"delay_off,omitempty"`
	Intensity  string `json:"intensity,omitempty"`
	Pattern    string `json:"pattern,omitempty"`
}

var ledRGB = map[string]map[string]int{
	"red":    {"red": 255},
	"green":  {"green": 255},
	"blue":   {"blue": 255},
	"yellow": {"red": 255, "green": 160},
	"white":  {"red": 255, "green": 255, "blue": 255},
}

// ledPlan turns one style into writes for every LED of the group, and says whether the look is
// an approximation (a wanted color or pattern the hardware cannot show).
func ledPlan(g ledGroup, st ledStyle) (acts []ledAction, approx bool) {
	off := func(u ledUnit) ledAction { return ledAction{LED: u.Name, Trigger: "none"} }
	if st.Color == "off" {
		for _, u := range g.LEDs {
			acts = append(acts, off(u))
		}
		return acts, false
	}
	// Which single-color LEDs light for this color.
	lit := map[string]bool{}
	hasMulti := false
	for _, u := range g.LEDs {
		hasMulti = hasMulti || len(u.Multi) > 0
	}
	switch {
	case hasMulti:
	case g.CanColor:
		want := ledRGB[st.Color]
		for _, u := range g.LEDs {
			if u.Color == st.Color {
				lit[u.Name] = true
			}
		}
		if len(lit) == 0 { // no exact LED: red+green make yellow
			ok := len(want) > 0
			for ch := range want {
				found := false
				for _, u := range g.LEDs {
					found = found || u.Color == ch
				}
				ok = ok && found
			}
			if ok {
				for _, u := range g.LEDs {
					if _, in := want[u.Color]; in {
						lit[u.Name] = true
					}
				}
			}
		}
		if len(lit) == 0 { // the color cannot be shown: use the first LED and say so
			lit[g.LEDs[0].Name] = true
			approx = true
		}
	default:
		for _, u := range g.LEDs {
			lit[u.Name] = true
		}
	}
	for _, u := range g.LEDs {
		multi := len(u.Multi) > 0
		if !multi && !lit[u.Name] {
			acts = append(acts, off(u))
			continue
		}
		a := ledAction{LED: u.Name, Trigger: "none", Brightness: u.Max}
		if multi {
			parts := make([]string, len(u.Multi))
			for i, ch := range u.Multi {
				parts[i] = strconv.Itoa(ledRGB[st.Color][ch])
			}
			a.Intensity = strings.Join(parts, " ")
		}
		switch st.Pattern {
		case "slow", "fast":
			if u.CanTimer {
				a.Trigger, a.DelayOn, a.DelayOff = "timer", 700, 700
				if st.Pattern == "fast" {
					a.DelayOn, a.DelayOff = 150, 150
				}
			} else {
				approx = true
			}
		case "breathe":
			if u.CanPattern {
				a.Trigger, a.Pattern = "pattern", "0 1000 "+strconv.Itoa(u.Max)+" 1000"
				// A light with one brightness step cannot ramp: it blinks once a second.
				approx = approx || u.Max <= 1
			} else {
				approx = true
			}
		}
		acts = append(acts, a)
	}
	return acts, approx
}

// ledMatches reports whether the LEDs as last read already show the plan, so a poll that finds
// the light as wanted writes nothing.
func ledMatches(acts []ledAction, units []ledUnit) bool {
	cur := map[string]ledUnit{}
	for _, u := range units {
		cur[u.Name] = u
	}
	for _, a := range acts {
		u, ok := cur[a.LED]
		if !ok || u.Trigger != a.Trigger {
			return false
		}
		if a.Trigger == "none" && u.Brightness != a.Brightness {
			return false
		}
	}
	return true
}

// ledIsActivity is true for port and Wi-Fi activity lights, judged by the LED's own name (the
// stored role can be a board.json key such as "lan"). They show traffic, not status.
func ledIsActivity(u ledUnit) bool {
	n := strings.ToLower(u.Name)
	if u.Role == "port" || u.Role == "wifi" {
		return true
	}
	for _, w := range []string{"lan", "wan", "port", "eth", "wlan", "wifi", "wi-fi", "mt76", "phy", "wireless", "2g", "5g", "6g", "usb"} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

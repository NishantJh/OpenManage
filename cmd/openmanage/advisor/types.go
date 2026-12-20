package advisor

import (
	"fmt"
	"math"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
)

// Device is one stored configuration snapshot the rules read. Live is true when the config
// came from a live read, not a saved snapshot.
type Device struct {
	ID           string
	Name         string
	CapturedAt   time.Time
	Cfg          ucicfg.Config
	Live         bool
	NeighborSync bool
}

// Device types for the roaming advisor. A type is a guess from the device name; it is never
// stored. One source for the strings, so the labels and the main classifier cannot drift.
const (
	TypePhone  = "phone"
	TypeTablet = "tablet"
	TypeLaptop = "laptop"
	TypeTV     = "tv"
	TypeSmart  = "smart-home"
	TypeOther  = "other"
)

// TypeLabel is one display row of the device-type summary.
type TypeLabel struct{ Type, Label string }

// TypeLabels is the display order and wording of the types.
var TypeLabels = []TypeLabel{
	{TypePhone, "Phones"}, {TypeTablet, "Tablets"}, {TypeLaptop, "Laptops"},
	{TypeTV, "TVs and streamers"}, {TypeSmart, "Smart home devices"}, {TypeOther, "Other devices"},
}

// Roam quality per device type (plan.md Section 12, R5 gap). Phones, laptops and smart-home
// devices roam differently, so one number for all clients hides that, say, laptops cling to a
// weak AP while phones move freely. Read-only, same data as the other rules.
const (
	// A type needs this many devices and connected client-hours before it is judged.
	advisorTypeMinClients = 2
	advisorTypeMinHours   = 10
	// A type is flagged when it clings in at least this share of its connected hours and at
	// least advisorTypeRelative times the share of every other type together.
	advisorTypeStickyShare = 0.25
	advisorTypeRelative    = 2.0
)

type TypeStat struct {
	Type           string  `json:"type"`
	Label          string  `json:"label"`
	Clients        int     `json:"clients"`
	ConnectedHours int     `json:"connected_hours"`
	StickyHours    int     `json:"sticky_hours"`
	StickyPercent  float64 `json:"sticky_percent"`
	Roams          int     `json:"roams"`
	BackAndForth   int     `json:"back_and_forth"` // roams back to the AP just left, within PingPongWindow
}

func (in Input) typeOf(client string) string {
	if t := in.ClientTypes[client]; t != "" {
		return t
	}
	return TypeOther
}

// IsMobileType reports whether a device type is a mobile device that naturally roams between
// access points. Ping-pong warnings only look at static devices.
func IsMobileType(t string) bool {
	return t == TypePhone || t == TypeTablet || t == TypeLaptop
}

// TypeQuality returns one row per device type that has data, in display order, and a note for
// a type that clings far more than the rest.
func TypeQuality(in Input, idx Index) ([]TypeStat, []Suggestion) {
	stats := map[string]*TypeStat{}
	clients := map[string]map[string]bool{}
	hourClients := map[string]map[string]bool{} // clients with connected-hour data
	spans := map[string]*hourSpan{}
	get := func(t string) *TypeStat {
		if stats[t] == nil {
			stats[t] = &TypeStat{Type: t}
			clients[t] = map[string]bool{}
			hourClients[t] = map[string]bool{}
			spans[t] = &hourSpan{}
		}
		return stats[t]
	}
	for client, byHour := range idx {
		t := in.typeOf(client)
		for hour, byDev := range byHour {
			if _, ok := ConnectedAP(byDev); !ok {
				continue
			}
			st := get(t)
			clients[t][client] = true
			hourClients[t][client] = true
			st.ConnectedHours++
			if _, _, _, _, ok := StickyHour(byDev); ok {
				st.StickyHours++
				spans[t].add(hour)
			}
		}
	}
	byClient := map[string][]Roam{}
	for _, r := range in.Roams {
		if r.From != "" && r.To != "" && r.From != r.To {
			byClient[r.ClientID] = append(byClient[r.ClientID], r)
		}
	}
	for _, client := range Keys(byClient) {
		t := in.typeOf(client)
		st := get(t)
		clients[t][client] = true
		rs := byClient[client]
		sortRoams(rs)
		st.Roams += len(rs)
		if !IsMobileType(t) {
			st.BackAndForth += CountBounces(rs)
		}
	}
	out := []TypeStat{}
	var sugg []Suggestion
	totalHours, totalSticky := 0, 0
	for _, st := range stats {
		totalHours += st.ConnectedHours
		totalSticky += st.StickyHours
	}
	for _, lt := range TypeLabels {
		st := stats[lt.Type]
		if st == nil {
			continue
		}
		st.Label = lt.Label
		st.Clients = len(clients[lt.Type])
		if st.ConnectedHours > 0 {
			st.StickyPercent = math.Round(float64(st.StickyHours)/float64(st.ConnectedHours)*1000) / 10
		}
		out = append(out, *st)
		// Compare with every other type together.
		otherHours, otherSticky := totalHours-st.ConnectedHours, totalSticky-st.StickyHours
		if len(hourClients[lt.Type]) < advisorTypeMinClients || st.ConnectedHours < advisorTypeMinHours || otherHours < advisorTypeMinHours {
			continue
		}
		share, otherShare := float64(st.StickyHours)/float64(st.ConnectedHours), float64(otherSticky)/float64(otherHours)
		if share < advisorTypeStickyShare || share < advisorTypeRelative*otherShare {
			continue
		}
		s := Suggestion{
			Code: "type_sticky", Kind: "setting", Severity: "note",
			Title: fmt.Sprintf("%s hold on to weak Wi-Fi more than other devices", lt.Label),
			Detail: fmt.Sprintf("%s stayed on a weak access point while a stronger one was in range in %.0f%% of their connected hours; other devices did so in %.0f%%. Some devices of this type roam late by design.",
				lt.Label, share*100, otherShare*100),
			Setting: "Turn on 802.11k and 802.11v on all access points so these devices are told about better neighbours, and use usteer steering where it is installed. Do not force-disconnect them.",
			Devices: []string{},
		}
		setEvidence(&s, hourSpan{spans[lt.Type].from, spans[lt.Type].to.Add(time.Hour)}, clients[lt.Type],
			Figure{lt.Label + ", clinging share of hours", math.Round(share * 100), "%"},
			Figure{"Other devices, clinging share of hours", math.Round(otherShare * 100), "%"},
			Figure{"Connected hours", float64(st.ConnectedHours), "hours"})
		sugg = append(sugg, s)
	}
	return out, sugg
}

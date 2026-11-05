package main

import (
	"fmt"
	"math"
	"time"
)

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

type advisorTypeStat struct {
	Type           string  `json:"type"`
	Label          string  `json:"label"`
	Clients        int     `json:"clients"`
	ConnectedHours int     `json:"connected_hours"`
	StickyHours    int     `json:"sticky_hours"`
	StickyPercent  float64 `json:"sticky_percent"`
	Roams          int     `json:"roams"`
	BackAndForth   int     `json:"back_and_forth"` // roams back to the AP just left, within advisorPingPongWindow
}

func (in advisorInput) typeOf(client string) string {
	if t := in.ClientTypes[client]; t != "" {
		return t
	}
	return clientTypeOther
}

// typeQuality returns one row per device type that has data, in display order, and a note for
// a type that clings far more than the rest.
func typeQuality(in advisorInput, idx advisorIndex) ([]advisorTypeStat, []advisorSuggestion) {
	stats := map[string]*advisorTypeStat{}
	clients := map[string]map[string]bool{}
	hourClients := map[string]map[string]bool{} // clients with connected-hour data
	spans := map[string]*timeSpan{}
	get := func(t string) *advisorTypeStat {
		if stats[t] == nil {
			stats[t] = &advisorTypeStat{Type: t}
			clients[t] = map[string]bool{}
			hourClients[t] = map[string]bool{}
			spans[t] = &timeSpan{}
		}
		return stats[t]
	}
	for client, byHour := range idx {
		t := in.typeOf(client)
		for hour, byDev := range byHour {
			if _, ok := connectedAP(byDev); !ok {
				continue
			}
			st := get(t)
			clients[t][client] = true
			hourClients[t][client] = true
			st.ConnectedHours++
			if _, _, _, _, ok := stickyHour(byDev); ok {
				st.StickyHours++
				spans[t].add(hour)
			}
		}
	}
	byClient := map[string][]advisorRoam{}
	for _, r := range in.Roams {
		if r.From != "" && r.To != "" && r.From != r.To {
			byClient[r.ClientID] = append(byClient[r.ClientID], r)
		}
	}
	for _, client := range advisorKeys(byClient) {
		t := in.typeOf(client)
		st := get(t)
		clients[t][client] = true
		rs := byClient[client]
		sortRoams(rs)
		st.Roams += len(rs)
		st.BackAndForth += countBounces(rs)
	}
	out := []advisorTypeStat{}
	var sugg []advisorSuggestion
	totalHours, totalSticky := 0, 0
	for _, st := range stats {
		totalHours += st.ConnectedHours
		totalSticky += st.StickyHours
	}
	for _, lt := range clientTypeLabels {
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
		s := advisorSuggestion{
			Code: "type_sticky", Kind: "setting", Severity: "note",
			Title: fmt.Sprintf("%s hold on to weak Wi-Fi more than other devices", lt.Label),
			Detail: fmt.Sprintf("%s stayed on a weak access point while a stronger one was in range in %.0f%% of their connected hours; other devices did so in %.0f%%. Some devices of this type roam late by design.",
				lt.Label, share*100, otherShare*100),
			Setting: "Turn on 802.11k and 802.11v on all access points so these devices are told about better neighbours, and use usteer steering where it is installed. Do not force-disconnect them.",
			Devices: []string{},
		}
		setEvidence(&s, timeSpan{spans[lt.Type].from, spans[lt.Type].to.Add(time.Hour)}, clients[lt.Type],
			advisorFigure{lt.Label + ", clinging share of hours", math.Round(share * 100), "%"},
			advisorFigure{"Other devices, clinging share of hours", math.Round(otherShare * 100), "%"},
			advisorFigure{"Connected hours", float64(st.ConnectedHours), "hours"})
		sugg = append(sugg, s)
	}
	return out, sugg
}

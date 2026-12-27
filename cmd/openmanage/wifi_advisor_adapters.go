package main

import (
	"fmt"
	"strconv"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/advisor"
)

// The advisor rules live in cmd/openmanage/advisor. These aliases and wrappers keep the API,
// the apply plan, roaming learning and the existing tests unchanged.
type roamingDevice = advisor.Device

type (
	advisorInput      = advisor.Input
	advisorReport     = advisor.Report
	advisorSuggestion = advisor.Suggestion
	advisorRadio      = advisor.Radio
	advisorRadioPair  = advisor.RadioPair
	advisorEvidence   = advisor.Evidence
	advisorFigure     = advisor.Figure
	advisorClientRef  = advisor.ClientRef
	advisorRadarEvent = advisor.RadarEvent
	advisorTypeStat   = advisor.TypeStat
	advisorHour       = advisor.Hour
	advisorRoam       = advisor.Roam
	advisorFix        = advisor.Fix
	advisorFixItem    = advisor.FixItem
	hourSummary       = advisor.HourSummary
	advisorIndex      = advisor.Index
)

const (
	advisorWindow             = advisor.Window
	advisorMinHourSamples     = advisor.MinHourSamples
	advisorWeakDBM            = advisor.WeakDBM
	advisorStickyMarginDB     = advisor.StickyMarginDB
	advisorStickyHours        = advisor.StickyHours
	advisorPingPongWindow     = advisor.PingPongWindow
	advisorPingPongMinBounces = advisor.PingPongMinBounces
	advisorMaxClientRefs      = advisor.MaxClientRefs
)

func analyzeAdvisor(in advisorInput, now time.Time) advisorReport { return advisor.Analyze(in, now) }

func indexHours(hours []advisorHour) advisorIndex { return advisor.IndexHours(hours) }

func advisorKeys[V any](m map[string]V) []string { return advisor.Keys(m) }

func connectedAP(byDev map[string]hourSummary) (string, bool) { return advisor.ConnectedAP(byDev) }

func strongestAP(byDev map[string]hourSummary, skip string) (string, float64, bool) {
	return advisor.StrongestAP(byDev, skip)
}

func stickyHour(byDev map[string]hourSummary) (cur, other string, curMed, otherMed float64, ok bool) {
	return advisor.StickyHour(byDev)
}

func round1(v float64) float64 { return advisor.Round1(v) }

func countBounces(rs []advisorRoam) int { return advisor.CountBounces(rs) }

// The snapshot-to-radio adapter stays in the main package: it reads stored snapshots through
// roamingMembers, which the advisor package must not depend on.
func advisorRadios(devices []roamingDevice, key []byte) []advisorRadio {
	var out []advisorRadio
	seen := map[string]bool{}
	for _, d := range devices {
		if d.Cfg == nil {
			continue
		}
		for _, m := range roamingMembers(d, key) {
			ch, err := strconv.Atoi(m.Channel)
			// A disabled radio transmits nothing even when its interfaces are enabled.
			radioOff := d.Cfg["wireless."+d.Cfg["wireless."+m.Section+".device"]+".disabled"] == "1"
			if m.Disabled || radioOff || err != nil || ch <= 0 || m.Band == "" {
				continue
			}
			k := fmt.Sprintf("%s|%s|%d", d.ID, m.Band, ch)
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, advisorRadio{DeviceID: d.ID, Radio: d.Cfg["wireless."+m.Section+".device"], Band: m.Band, Channel: ch, CapturedAt: d.CapturedAt})
		}
	}
	return out
}

func (s signalStats) summary() hourSummary {
	return hourSummary{Samples: s.Samples, Connected: s.Connected, Median: s.median()}
}

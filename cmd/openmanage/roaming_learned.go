package main

import (
	"math"
	"sort"
	"time"
)

// Learned roaming settings (plan.md Section 12, R8). Advice only. It collects nothing of its
// own: it reads the hourly signal summaries and roaming history that R5 already uses, waits
// until there is enough of them ("collecting data"), then suggests turning on the R1 roaming
// profile for networks that lack it, with the evidence. After a profile is applied it compares
// roaming trouble before and after. It never contacts a device and never applies anything: the
// suggestion points at the R1 preview, which asks for one confirmation, takes a backup and can
// be undone. usteer thresholds and transmit power are not suggested yet (no managed write path).
//
// Everything below is a pure function of its input so it can be tested without a database.

const (
	// Enough data before any suggestion: distinct days with signal history, roams, and distinct
	// roaming devices. Fewer and a single phone or a single evening would drive the advice.
	learnedMinDays    = 3
	learnedMinRoams   = 10
	learnedMinClients = 3

	// Before/after: how much history the "before" side uses, and the days of data the "after"
	// side needs before a verdict is given.
	learnedBeforeWindow = 7 * 24 * time.Hour
	learnedMinAfterDays = 3
	// A change smaller than this share of the "before" rate is called similar.
	learnedChangeShare = 0.2

	// How far back the report reads (history is kept 30 days).
	learnedReadWindow = 30 * 24 * time.Hour
)

type learnedProgress struct {
	Ready      bool `json:"ready"`
	Days       int  `json:"days"`
	NeedDays   int  `json:"need_days"`
	Roams      int  `json:"roams"`
	NeedRoams  int  `json:"need_roams"`
	Clients    int  `json:"clients"`
	NeedClient int  `json:"need_clients"`
}

// learnedMetrics is roaming trouble over a time range. Rates are per day of observed history.
type learnedMetrics struct {
	Days          int     `json:"days"`
	Roams         int     `json:"roams"`
	Clients       int     `json:"clients"`
	Bounces       int     `json:"bounces"`
	StickyHours   int     `json:"sticky_hours"`
	ConnHours     int     `json:"connected_hours"`
	WeakHours     int     `json:"weak_hours"`
	RoamsPerDay   float64 `json:"roams_per_day"`
	TroublePerDay float64 `json:"trouble_per_day"` // bounces + sticky client-hours, per day
	WeakShare     float64 `json:"weak_share"`      // share of connected client-hours with a weak median
}

type learnedSuggestion struct {
	SSID     string          `json:"ssid"`
	Title    string          `json:"title"`
	Detail   string          `json:"detail"`
	Setting  string          `json:"setting"`
	APs      []string        `json:"access_points"`
	Evidence []advisorFigure `json:"evidence"`
}

type learnedComparison struct {
	SSID      string         `json:"ssid"`
	RunID     int64          `json:"run_id"`
	AppliedAt time.Time      `json:"applied_at"`
	Status    string         `json:"status"` // "waiting", "better", "worse", "similar"
	Detail    string         `json:"detail"`
	Before    learnedMetrics `json:"before"`
	After     learnedMetrics `json:"after"`
	AfterDays int            `json:"after_days"`
	NeedAfter int            `json:"need_after_days"`
}

type learnedReport struct {
	GeneratedAt time.Time           `json:"generated_at"`
	Progress    learnedProgress     `json:"progress"`
	Overall     learnedMetrics      `json:"overall"`
	Suggestions []learnedSuggestion `json:"suggestions"`
	Comparisons []learnedComparison `json:"comparisons"`
	Notes       []string            `json:"notes"`
}

// learnedNetwork is one SSID that the access points offer, with whether the roaming profile
// is already applied to it.
type learnedNetwork struct {
	SSID    string
	APs     []string // AP names, sorted
	Applied bool
}

// learnedAppliedRun is an applied, not undone, roaming profile run.
type learnedAppliedRun struct {
	ID        int64
	SSID      string
	AppliedAt time.Time
}

type learnedInput struct {
	Advisor  advisorInput
	Networks []learnedNetwork
	Applied  []learnedAppliedRun
}

func inRange(t, from, to time.Time) bool { return !t.Before(from) && t.Before(to) }

// learnedMeasure computes the metrics for [from, to).
func learnedMeasure(in advisorInput, from, to time.Time) learnedMetrics {
	in = in.RoamingOnly()
	sub := advisorInput{DeviceNames: in.DeviceNames, Rooms: in.Rooms, ClientTypes: in.ClientTypes}
	days := map[string]bool{}
	for _, h := range in.Hours {
		if inRange(h.Hour, from, to) {
			sub.Hours = append(sub.Hours, h)
			if h.Stats.Samples >= advisorMinHourSamples {
				days[h.Hour.UTC().Format("2006-01-02")] = true
			}
		}
	}
	roamers := map[string]bool{}
	for _, r := range in.Roams {
		if inRange(r.At, from, to) && r.From != "" && r.To != "" && r.From != r.To {
			sub.Roams = append(sub.Roams, r)
			roamers[r.ClientID] = true
		}
	}
	m := learnedMetrics{Days: len(days), Roams: len(sub.Roams), Clients: len(roamers)}
	m.Bounces = learnedBounces(sub.Roams, sub.ClientTypes)
	idx := indexHours(sub.Hours)
	for _, byHour := range idx {
		for _, byDev := range byHour {
			cur, ok := connectedAP(byDev)
			if !ok {
				continue
			}
			m.ConnHours++
			curMed := byDev[cur].Median
			if curMed < advisorWeakDBM {
				m.WeakHours++
				if _, otherMed, ok := strongestAP(byDev, cur); ok && otherMed-curMed >= advisorStickyMarginDB {
					m.StickyHours++
				}
			}
		}
	}
	if m.Days > 0 {
		d := float64(m.Days)
		m.RoamsPerDay = round1(float64(m.Roams) / d)
		m.TroublePerDay = round1(float64(m.Bounces+m.StickyHours) / d)
	}
	if m.ConnHours > 0 {
		m.WeakShare = math.Round(float64(m.WeakHours)/float64(m.ConnHours)*1000) / 10
	}
	return m
}

// learnedBounces counts A to B to A roams by one static client within the ping-pong window.
// Mobile devices (phones, tablets and laptops) are ignored because roaming is normal for them.
func learnedBounces(roams []advisorRoam, types map[string]string) int {
	byClient := map[string][]advisorRoam{}
	for _, r := range roams {
		if isMobileClientType(types[r.ClientID]) {
			continue
		}
		byClient[r.ClientID] = append(byClient[r.ClientID], r)
	}
	n := 0
	for _, rs := range byClient {
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].At.Before(rs[j].At) })
		for i := 1; i < len(rs); i++ {
			p, c := rs[i-1], rs[i]
			if p.To == c.From && p.From == c.To && c.At.Sub(p.At) <= advisorPingPongWindow {
				n++
			}
		}
	}
	return n
}

// analyzeLearned builds the report. now bounds the data (nothing later is read).
func analyzeLearned(in learnedInput, now time.Time) learnedReport {
	rep := learnedReport{GeneratedAt: now, Suggestions: []learnedSuggestion{}, Comparisons: []learnedComparison{}, Notes: append([]string{}, in.Advisor.Notes...)}
	all := learnedMeasure(in.Advisor, now.Add(-learnedReadWindow), now.Add(time.Nanosecond))
	rep.Overall = all
	rep.Progress = learnedProgress{Days: all.Days, NeedDays: learnedMinDays, Roams: all.Roams, NeedRoams: learnedMinRoams, Clients: all.Clients, NeedClient: learnedMinClients}
	rep.Progress.Ready = all.Days >= learnedMinDays && all.Roams >= learnedMinRoams && all.Clients >= learnedMinClients

	// Newest applied run per SSID.
	latest := map[string]learnedAppliedRun{}
	for _, r := range in.Applied {
		if cur, ok := latest[r.SSID]; !ok || r.AppliedAt.After(cur.AppliedAt) {
			latest[r.SSID] = r
		}
	}
	ssids := make([]string, 0, len(latest))
	for s := range latest {
		ssids = append(ssids, s)
	}
	sort.Strings(ssids)
	for _, s := range ssids {
		run := latest[s]
		c := learnedComparison{SSID: s, RunID: run.ID, AppliedAt: run.AppliedAt, NeedAfter: learnedMinAfterDays}
		c.Before = learnedMeasure(in.Advisor, run.AppliedAt.Add(-learnedBeforeWindow), run.AppliedAt)
		c.After = learnedMeasure(in.Advisor, run.AppliedAt, now.Add(time.Nanosecond))
		c.AfterDays = c.After.Days
		c.Status, c.Detail = learnedVerdict(c.Before, c.After)
		rep.Comparisons = append(rep.Comparisons, c)
	}

	if !rep.Progress.Ready {
		return rep
	}
	if all.Bounces == 0 && all.StickyHours < advisorStickyHours {
		rep.Notes = append(rep.Notes, "Roaming looks fine in the collected data, so nothing is suggested.")
		return rep
	}
	for _, n := range in.Networks {
		if n.Applied || len(n.APs) < 2 {
			continue
		}
		rep.Suggestions = append(rep.Suggestions, learnedSuggestion{
			SSID:    n.SSID,
			Title:   "Turn on fast roaming for " + n.SSID,
			Detail:  "Devices bounce between access points or stay on a weak one while a stronger one is in range. The roaming profile switches on 802.11r, k and v for this network on every access point that offers it.",
			Setting: "802.11r, 802.11k and 802.11v for " + n.SSID,
			APs:     n.APs,
			Evidence: []advisorFigure{
				{Label: "Roams", Value: float64(all.Roams), Unit: ""},
				{Label: "Devices that roamed", Value: float64(all.Clients), Unit: ""},
				{Label: "Back-and-forth roams", Value: float64(all.Bounces), Unit: ""},
				{Label: "Client-hours stuck on a weak access point", Value: float64(all.StickyHours), Unit: ""},
				{Label: "Days of history", Value: float64(all.Days), Unit: "days"},
			},
		})
	}
	return rep
}

// learnedVerdict compares trouble per day. The metrics are fleet wide (signal history is not
// stored per network), so with several networks the result is a guide, not proof.
func learnedVerdict(before, after learnedMetrics) (string, string) {
	if after.Days < learnedMinAfterDays {
		return "waiting", "Collecting data after the change. A verdict needs at least 3 days of history after it."
	}
	if before.Days == 0 {
		return "waiting", "There is no history from before the change to compare with."
	}
	b, a := before.TroublePerDay, after.TroublePerDay
	switch {
	case b == 0 && a == 0:
		return "similar", "No roaming trouble was seen before or after."
	case a <= b*(1-learnedChangeShare):
		return "better", "Roaming trouble per day went down."
	case a >= b*(1+learnedChangeShare):
		return "worse", "Roaming trouble per day went up. Consider undoing the roaming profile."
	}
	return "similar", "Roaming trouble per day is about the same."
}

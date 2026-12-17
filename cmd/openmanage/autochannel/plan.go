// Package autochannel is the pure auto channel planner (code review D5): no database, no SSH.
package autochannel

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"
)

// Auto channel by congestion (plan.md R9, docs/wifi.md). This file is the
// pure planner: it takes what the scans saw and the stored history, and decides which radios
// should change channel. It never talks to a device.

const (
	congestedFloor  = 4.0  // below this cost the current channel is fine
	improve         = 0.30 // best candidate must be at least 30 % cheaper
	minGain         = 3.0  // and cheaper by at least this much
	UrgentCost      = 20.0 // a radio with clients is only moved when at least this congested
	streakNeeded    = 2    // same target proposed in this many consecutive cycles
	cooldown        = 6 * time.Hour
	failureCooldown = 24 * time.Hour
	busyWeight      = 0.2 // cost per percent of measured busy airtime
	ScanMaxClients  = 3   // radios with more devices than this are not scanned
)

// Channel describes one channel a radio's regulatory domain allows.
type Channel struct {
	DFS         bool // radar detection required
	Unavailable bool // DFS channel in its non-occupancy period (or state unknown): never a candidate
}

// Neighbour is one other network heard in a scan. SSIDs are deliberately not kept.
type Neighbour struct {
	BSSID   string
	Channel int
	Signal  float64 // dBm
	Width   int     // MHz when the scan reported it, else 20
	Owner   string  // key of the enrolled radio this network belongs to, empty for foreign
}

// Radio is everything the planner needs about one 5 GHz or 6 GHz radio.
type Radio struct {
	DeviceID, DeviceName, Radio string
	Band                        string // "5g" or "6g"
	Channel                     int
	CurrentWasAuto              bool
	WidthMHz                    int
	Allowed                     map[int]Channel
	Neighbours                  []Neighbour
	Busy                        map[int]float64 // channel -> percent of airtime busy with others
	Clients                     int
	Skip                        string       // non-empty: radio is not eligible, with the reason
	NeedsScan                   bool         // eligible, but no scan data yet (phase one of a read)
	DFSRegion                   string       // ETSI, FCC, JP, UNSET or unknown from `iw reg get`
	Country                     string       // regulatory country code, "" when unreadable
	DFSNote                     string       // plain line when the country has no radar rules
	RadarRepeat                 map[int]bool // DFS channels with repeated recent radar on this device: not a candidate
}

func (r Radio) Key() string { return r.DeviceID + "/" + r.Radio }

type Settings struct {
	AllowDFS bool
}

// History is the stored state of one radio between cycles.
type History struct {
	PendingTarget int
	PendingCount  int
	LastChange    time.Time
	LastFailure   time.Time
}

type Decision struct {
	Radio    Radio
	Action   string // keep, waiting, cooldown, deferred, skip, change
	Target   int    // channel to move to when Action is "change", or the proposal otherwise
	CostNow  float64
	CostBest float64
	Reason   string
	Pending  int // proposal to remember for the streak (0 clears it)
	PendingN int
	Proposed int
}

// Weather: the 5 GHz weather-radar channels (120 to 128) have a long availability check
// and are never used.
// StaticDFS is the one DFS channel list: 5 GHz 52-144. The advisor and the settings
// editor call it, and auto channel checks it as well. The device's own radar flag can be
// missing for a regulatory domain, so both are checked.
func StaticDFS(band string, ch int) bool { return band == "5g" && ch >= 52 && ch <= 144 }

func Weather(ch int) bool { return ch >= 120 && ch <= 128 }

// Width reads the channel width in MHz from an OpenWrt htmode such as VHT80 or HE160.
func Width(htmode string) int {
	i := len(htmode)
	for i > 0 && htmode[i-1] >= '0' && htmode[i-1] <= '9' {
		i--
	}
	w, err := strconv.Atoi(htmode[i:])
	if err != nil || w < 20 {
		return 20
	}
	return w
}

var blocks5G = map[int][][]int{
	40:  {{36, 40}, {44, 48}, {52, 56}, {60, 64}, {100, 104}, {108, 112}, {116, 120}, {124, 128}, {132, 136}, {140, 144}, {149, 153}, {157, 161}, {165, 169}},
	80:  {{36, 40, 44, 48}, {52, 56, 60, 64}, {100, 104, 108, 112}, {116, 120, 124, 128}, {132, 136, 140, 144}, {149, 153, 157, 161}},
	160: {{36, 40, 44, 48, 52, 56, 60, 64}, {100, 104, 108, 112, 116, 120, 124, 128}, {149, 153, 157, 161, 165, 169, 173, 177}},
}

// Covered returns the 20 MHz channels used when the primary channel is ch at width w, or
// nil when that width does not fit there.
func Covered(band string, ch, w int) []int {
	if w <= 20 {
		return []int{ch}
	}
	if band == "6g" {
		n := w / 20
		if n < 1 || ch < 1 || (ch-1)%4 != 0 {
			return nil
		}
		idx := (ch - 1) / 4
		start := idx / n * n
		out := make([]int, 0, n)
		for i := 0; i < n; i++ {
			out = append(out, 1+4*(start+i))
		}
		return out
	}
	for _, block := range blocks5G[w] {
		for _, c := range block {
			if c == ch {
				return block
			}
		}
	}
	return nil
}

// SignalWeight turns a signal into interference weight: 10 for a very strong network, falling
// quickly, near 0 for a faint one. The channel congestion chart estimates a bar for a channel
// without a measured busy time with the same scale.
func SignalWeight(signal float64) float64 {
	x := (signal + 95) / 50
	if x < 0 {
		x = 0
	}
	if x > 1 {
		x = 1
	}
	return 10 * x * x
}

// Usable reports whether candidate ch may be used: every channel it covers is allowed, and
// DFS and weather channels are filtered.
func Usable(r Radio, ch int, set Settings) ([]int, bool) {
	cov := Covered(r.Band, ch, r.WidthMHz)
	if cov == nil {
		return nil, false
	}
	for _, c := range cov {
		info, ok := r.Allowed[c]
		if !ok || Weather(c) || info.Unavailable {
			return nil, false
		}
		if (info.DFS || StaticDFS(r.Band, c)) && !set.AllowDFS {
			return nil, false
		}
		if r.RadarRepeat[c] {
			return nil, false
		}
	}
	return cov, true
}

// Cost is the congestion cost of putting radio r on ch. A neighbour counts when any 20 MHz
// channel of its own width overlaps the candidate. chosen holds the channel already picked
// this cycle for fleet radios (by radio key), used in place of the scanned one.
func Cost(r Radio, ch int, covered []int, chosen map[string]int) float64 {
	in := map[int]bool{}
	for _, c := range covered {
		in[c] = true
	}
	overlaps := func(n Neighbour, c int) bool {
		cov := Covered(r.Band, c, n.Width)
		if cov == nil {
			cov = []int{c}
		}
		for _, x := range cov {
			if in[x] {
				return true
			}
		}
		return false
	}
	var cost float64
	for _, n := range r.Neighbours {
		if n.Owner != "" {
			continue // handled below with the channel the fleet radio will actually use
		}
		if overlaps(n, n.Channel) {
			cost += SignalWeight(n.Signal)
		}
	}
	for _, n := range r.Neighbours {
		if n.Owner == "" {
			continue
		}
		c := n.Channel
		if v, ok := chosen[n.Owner]; ok {
			c = v
		}
		if overlaps(n, c) {
			cost += SignalWeight(n.Signal)
		}
	}
	var busy float64
	for _, c := range covered {
		if b := r.Busy[c]; b > busy {
			busy = b
		}
	}
	return cost + busy*busyWeight
}

// Plan proposes a channel per eligible radio, then applies the stability rules.
// Radios of one band are decided worst first, and each choice is visible to the radios
// decided after it, so access points that hear each other avoid each other.
func Plan(radios []Radio, hist map[string]History, now time.Time, set Settings) []Decision {
	out := make([]Decision, len(radios))
	byBand := map[string][]int{}
	for i, r := range radios {
		out[i] = Decision{Radio: r, Action: "keep"}
		if r.Skip != "" {
			out[i].Action, out[i].Reason = "skip", r.Skip
			continue
		}
		byBand[r.Band] = append(byBand[r.Band], i)
	}
	for _, idx := range byBand {
		// chosen maps a fleet radio key to the channel it will use after this plan.
		chosen := map[string]int{}
		now0 := map[int]float64{}
		for _, i := range idx {
			r := radios[i]
			cov := Covered(r.Band, r.Channel, r.WidthMHz)
			if cov == nil {
				cov = []int{r.Channel}
			}
			now0[i] = Cost(r, r.Channel, cov, chosen)
		}
		sort.SliceStable(idx, func(a, b int) bool { return now0[idx[a]] > now0[idx[b]] })
		for _, i := range idx {
			r := radios[i]
			d := &out[i]
			cov := Covered(r.Band, r.Channel, r.WidthMHz)
			if cov == nil {
				cov = []int{r.Channel}
			}
			d.CostNow = Cost(r, r.Channel, cov, chosen)
			d.CostBest = d.CostNow
			best := r.Channel
			cands := make([]int, 0, len(r.Allowed))
			for c := range r.Allowed {
				cands = append(cands, c)
			}
			sort.Ints(cands)
			for _, c := range cands {
				ccov, ok := Usable(r, c, set)
				if !ok || c == r.Channel {
					continue
				}
				cost := Cost(r, c, ccov, chosen) + tieBreak(r, c)
				if cost < d.CostBest-1e-9 {
					d.CostBest, best = cost, c
				}
			}
			d.Proposed = 0
			if best != r.Channel && d.CostNow >= congestedFloor &&
				d.CostBest <= d.CostNow*(1-improve) && d.CostNow-d.CostBest >= minGain {
				d.Proposed = best
			}
			d.Target = best
			gate(d, hist[r.Key()], now)
			// Later radios see this radio on its new channel only when it is really being
			// written this cycle; a radio that is waiting, cooling down or held back for
			// connected devices stays where it is.
			if d.Action == "change" {
				chosen[r.Key()] = d.Proposed
			}
		}
	}
	return out
}

// tieBreak nudges equal-cost choices: on 6 GHz the preferred scanning channels are found
// faster by clients, and a smaller move is calmer than a large one.
func tieBreak(r Radio, c int) float64 {
	t := 0.001 * math.Abs(float64(c-r.Channel)) / 10
	if r.Band == "6g" && (c-5)%16 != 0 {
		t += 0.01
	}
	return t
}

// gate applies the stability rules to a proposal.
func gate(d *Decision, h History, now time.Time) {
	if d.Action == "skip" {
		return
	}
	if d.Proposed == 0 {
		d.Action, d.Pending, d.PendingN = "keep", 0, 0
		d.Reason = fmt.Sprintf("Channel %d is fine: congestion %.1f, best other %.1f is not enough better.", d.Radio.Channel, d.CostNow, d.CostBest)
		return
	}
	n := 1
	if h.PendingTarget == d.Proposed {
		n = h.PendingCount + 1
	}
	d.Pending, d.PendingN = d.Proposed, n
	switch {
	case !h.LastFailure.IsZero() && now.Sub(h.LastFailure) < failureCooldown:
		d.Action, d.Reason = "cooldown", "A recent change on this radio failed or rolled back; waiting before trying again."
	case !h.LastChange.IsZero() && now.Sub(h.LastChange) < cooldown:
		d.Action, d.Reason = "cooldown", "Changed less than 6 hours ago; waiting."
	case n < streakNeeded:
		d.Action, d.Reason = "waiting", fmt.Sprintf("Channel %d looks better; confirming on the next check.", d.Proposed)
	case d.Radio.Clients > 0 && d.CostNow < UrgentCost:
		d.Action, d.Reason = "deferred", fmt.Sprintf("Channel %d looks better, but %d device(s) are connected and the current channel is not bad enough to disconnect them.", d.Proposed, d.Radio.Clients)
	default:
		d.Action = "change"
		d.Reason = fmt.Sprintf("Congestion %.1f on channel %d; %.1f on channel %d.", d.CostNow, d.Radio.Channel, d.CostBest, d.Proposed)
	}
}

// InQuietHours reports whether now falls in the optional no-change window. Times are
// "HH:MM"; a window may cross midnight. Bad input means no quiet window.
func InQuietHours(now time.Time, start, end string) bool {
	s, ok1 := ParseClock(start)
	e, ok2 := ParseClock(end)
	if !ok1 || !ok2 || s == e {
		return false
	}
	m := now.Hour()*60 + now.Minute()
	if s < e {
		return m >= s && m < e
	}
	return m >= s || m < e
}

// ParseClock reads "HH:MM" as minutes since midnight.
func ParseClock(v string) (int, bool) {
	if len(v) != 5 || v[2] != ':' {
		return 0, false
	}
	h, err1 := strconv.Atoi(v[:2])
	m, err2 := strconv.Atoi(v[3:])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

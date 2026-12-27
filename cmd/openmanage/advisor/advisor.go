// Package advisor is the pure roaming advisor (code review D5): no database, no SSH.
package advisor

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
)

// DFSChannel reports whether a 5 GHz channel needs radar detection. It uses the one list
// in autochannel, so the advisor, auto channel and the settings editor cannot drift apart.
func DFSChannel(band string, ch int) bool { return autochannel.StaticDFS(band, ch) }

// Roaming advisor (plan.md Section 12, R5). Read-only: it turns the hourly signal summaries
// (wifi_signal_hourly), the roaming history (wifi_client_events) and the stored configuration
// snapshots into suggestions, each with its evidence. It never contacts a device and never
// changes anything; a suggestion that needs a settings change only describes the setting, and
// a physical suggestion is informational. Clients appear only as their keyed hash ID and
// masked MAC hint, never as a MAC.
//
// Every rule is a pure function of Input so it can be tested without a database.

const (
	// Window is how far back the rules look. Summaries and history are kept 30 days;
	// a week covers weekday and weekend patterns without old layouts skewing the result.
	Window = 7 * 24 * time.Hour
	// MinHourSamples is how many readings one client-AP-hour needs to be used.
	MinHourSamples = 2
	// WeakDBM: a median below this is a weak link (video calls and streaming suffer).
	WeakDBM = -75.0

	// Sticky clients: the connected AP is weak while another AP is stronger by the margin, in at
	// least StickyHours separate hours.
	StickyMarginDB = 10.0
	StickyHours    = 3

	// Coverage: the best AP for a place is weak in at least the share of at least this many
	// client-hours.
	advisorCoverageMinHours  = 6
	advisorCoverageWeakShare = 0.9

	// Overlap: two APs hear the same client well (both at or above the strong level) and about
	// equally (within the spread), in at least the share of at least this many shared client-hours.
	advisorOverlapStrongDBM = -67.0
	advisorOverlapSpreadDB  = 6.0
	advisorOverlapMinShared = 10
	advisorOverlapShare     = 0.5

	// Ping-pong: a client roams A to B and back to A within the window, at least this many times
	// for the pair. Roams are seen at poll resolution (60 s to 10 min), so the window allows a
	// couple of polls.
	PingPongWindow     = 15 * time.Minute
	PingPongMinBounces = 3

	// Channels: 2.4 GHz channels are 5 MHz apart and about 20 MHz wide, so channel numbers
	// closer than this overlap. 5 and 6 GHz count only the same channel number.
	advisorBand24Spacing = 5

	// DFS radar hits seen at least this many times on a 5 GHz DFS channel suggest moving off it.
	advisorRadarMinHits = 3

	MaxClientRefs = 10
)

// HourSummary is all the rules need from one client-AP-hour. The 61-bucket histogram is reduced
// to its median while rows are read and never retained, so the in-memory index stays small.
type HourSummary struct {
	Samples   int
	Connected int
	Median    float64
}

type Hour struct {
	ClientID string // hex client key
	DeviceID string
	Hour     time.Time
	Stats    HourSummary
	// NoRoam marks history on a network the owner never wants roaming for.
	NoRoam bool
}

type Roam struct {
	ClientID string
	From, To string
	At       time.Time
	NoRoam   bool
}

type Radio struct {
	DeviceID   string
	Radio      string
	Band       string
	Channel    int
	CapturedAt time.Time
}

type RadarEvent struct {
	DeviceID string
	Channel  int
	Count    int
	LastSeen string
}

type Input struct {
	Hours       []Hour
	Roams       []Roam
	Radios      []Radio
	Radar       []RadarEvent
	Devices     []Device // latest stored snapshots, for the combined apply plan
	DeviceNames map[string]string
	Rooms       map[string]string // device ID -> floor plan room name, when the AP is placed
	ClientTypes map[string]string // client ID -> device type (see classifyClientType); missing means unknown
	Notes       []string          // data-quality notes, such as truncated history
	// RoamingExcluded holds network names the owner never wants roaming advice for.
	RoamingExcluded map[string]bool
	// NeighSync is each access point's stored "neighbour report sync is running" fact. A
	// missing entry means it was never read, so nothing is claimed about it.
	NeighSync map[string]bool
}

// RoamingOnly drops the history of networks marked "Never add roaming". Roaming rules read the
// result; coverage and channel rules read the full input.
func (in Input) RoamingOnly() Input {
	skip := map[string]bool{}
	for _, h := range in.Hours {
		if h.NoRoam {
			skip[h.ClientID+h.Hour.String()] = true
		}
	}
	hours := []Hour{}
	for _, h := range in.Hours {
		if !skip[h.ClientID+h.Hour.String()] {
			hours = append(hours, h)
		}
	}
	roams := []Roam{}
	for _, r := range in.Roams {
		if !r.NoRoam {
			roams = append(roams, r)
		}
	}
	in.Hours, in.Roams = hours, roams
	return in
}

type ClientRef struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	MACHint string `json:"mac_hint"` // masked
	Vendor  string `json:"vendor,omitempty"`
	MAC     string `json:"mac,omitempty"` // full address, administrators only; filled per request
}

type Figure struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
}

type Evidence struct {
	From        time.Time   `json:"from"`
	To          time.Time   `json:"to"`
	ClientCount int         `json:"client_count"`
	Clients     []ClientRef `json:"clients"` // at most MaxClientRefs
	Figures     []Figure    `json:"figures"`
}

type Suggestion struct {
	Code     string   `json:"code"`
	Kind     string   `json:"kind"`     // "setting": changes a device setting; "physical": informational only
	Severity string   `json:"severity"` // "warning" or "note"
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Setting  string   `json:"setting,omitempty"` // the suggested setting, as text; empty for physical suggestions
	Devices  []string `json:"devices"`           // AP names involved
	Evidence Evidence `json:"evidence"`

	ClientIDs []string `json:"-"`
	// DeviceIDs and the radio pair are filled by the rules for the combined apply plan; they
	// are never serialised, so a client cannot pick a different target.
	DeviceIDs  []string   `json:"-"`
	RadioPair  *RadioPair `json:"-"`
	RadarRadio *Radio     `json:"-"`
	// StrongerIDs are the access points that clinging devices should move to. No finding may
	// make one of them quieter.
	StrongerIDs []string `json:"-"`
	// Fix is what "Review fix" on this finding's card changes, filled with the radio plan.
	Fix *Fix `json:"fix,omitempty"`
}

// FixItem names one change of the optimize preview that belongs to a finding.
type FixItem struct {
	Kind     string `json:"kind"` // "roaming", "channel" or "power"
	DeviceID string `json:"device_id,omitempty"`
	SSID     string `json:"ssid,omitempty"`
}

// Fix lists the changes one finding offers. Why says what stops a change that would
// otherwise be offered.
type Fix struct {
	Items []FixItem `json:"items"`
	Why   string    `json:"why,omitempty"`
}

// RadioPair is the two radios a channel-clash suggestion is about.
type RadioPair struct{ A, B Radio }

type Report struct {
	GeneratedAt time.Time    `json:"generated_at"`
	From        time.Time    `json:"from"`
	To          time.Time    `json:"to"`
	HoursSeen   int          `json:"hours_seen"`
	Notes       []string     `json:"notes"`
	Types       []TypeStat   `json:"types"` // roam quality per device type
	Suggestions []Suggestion `json:"suggestions"`
}

// indexed is the hourly data grouped client -> hour -> AP.
type Index map[string]map[time.Time]map[string]HourSummary

func IndexHours(hours []Hour) Index {
	idx := Index{}
	for _, h := range hours {
		if h.Stats.Samples < MinHourSamples {
			continue
		}
		if idx[h.ClientID] == nil {
			idx[h.ClientID] = map[time.Time]map[string]HourSummary{}
		}
		if idx[h.ClientID][h.Hour] == nil {
			idx[h.ClientID][h.Hour] = map[string]HourSummary{}
		}
		idx[h.ClientID][h.Hour][h.DeviceID] = h.Stats
	}
	return idx
}

func Keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// span tracks the first and last hour of some evidence.
type hourSpan struct{ from, to time.Time }

func (t *hourSpan) add(at time.Time) {
	if t.from.IsZero() || at.Before(t.from) {
		t.from = at
	}
	if at.After(t.to) {
		t.to = at
	}
}

func Round1(v float64) float64 { return math.Round(v*10) / 10 }

func (in Input) name(id string) string {
	if n := in.DeviceNames[id]; n != "" {
		return n
	}
	return "an access point"
}

func (in Input) names(ids ...string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, in.name(id))
	}
	sort.Strings(out)
	return out
}

// place names where an AP is: its floor plan room, else the AP itself.
func (in Input) place(id string) string {
	if r := in.Rooms[id]; r != "" {
		return r
	}
	return "near " + in.name(id)
}

func setEvidence(s *Suggestion, span hourSpan, clients map[string]bool, figures ...Figure) {
	s.ClientIDs = Keys(clients)
	s.Evidence = Evidence{From: span.from, To: span.to, ClientCount: len(clients), Clients: []ClientRef{}, Figures: figures}
}

// Analyze runs every rule. now only stamps the report; the rules use the data given.
func Analyze(in Input, now time.Time) Report {
	idx := IndexHours(in.Hours)
	seenHours := map[time.Time]bool{}
	for _, byHour := range idx {
		for h := range byHour {
			seenHours[h] = true
		}
	}
	rep := Report{GeneratedAt: now, From: now.Add(-Window), To: now, HoursSeen: len(seenHours),
		Notes: append([]string{}, in.Notes...), Suggestions: []Suggestion{}}
	roaming := in.RoamingOnly()
	roamIdx := IndexHours(roaming.Hours)
	typeStats, typeSuggestions := TypeQuality(roaming, roamIdx)
	rep.Types = typeStats
	if len(idx) == 0 {
		rep.Notes = append(rep.Notes, "There is no signal history yet. Turn on device tracking in the monitoring settings and give it a few hours; signal rules also need usteer on the access points.")
	}
	rep.Suggestions = append(rep.Suggestions, stickyClients(roaming, roamIdx)...)
	rep.Suggestions = append(rep.Suggestions, weakCoverage(in, idx)...)
	rep.Suggestions = append(rep.Suggestions, apOverlap(roaming, roamIdx)...)
	rep.Suggestions = append(rep.Suggestions, pingPong(roaming)...)
	rep.Suggestions = append(rep.Suggestions, channelClashes(in, idx)...)
	rep.Suggestions = append(rep.Suggestions, dfsRadarHits(in)...)
	rep.Suggestions = append(rep.Suggestions, SmartHomeTuningAdvice(in)...)
	rep.Suggestions = append(rep.Suggestions, typeSuggestions...)
	rep.Suggestions = append(rep.Suggestions, neighborSyncMissing(in)...)
	// The web page reads these as arrays; a nil slice would serialize as null and blank the page.
	for i := range rep.Suggestions {
		e := &rep.Suggestions[i].Evidence
		if e.Clients == nil {
			e.Clients = []ClientRef{}
		}
		if e.Figures == nil {
			e.Figures = []Figure{}
		}
		if rep.Suggestions[i].Devices == nil {
			rep.Suggestions[i].Devices = []string{}
		}
	}
	sort.SliceStable(rep.Suggestions, func(i, j int) bool {
		a, b := rep.Suggestions[i], rep.Suggestions[j]
		if (a.Severity == "warning") != (b.Severity == "warning") {
			return a.Severity == "warning"
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Title < b.Title
	})
	return rep
}

// ConnectedAP is the AP the client was associated to for most of the hour, if any.
func ConnectedAP(byDev map[string]HourSummary) (string, bool) {
	best, ok := "", false
	for _, id := range Keys(byDev) {
		s := byDev[id]
		if s.Connected == 0 {
			continue
		}
		if !ok || s.Connected > byDev[best].Connected {
			best, ok = id, true
		}
	}
	return best, ok
}

// StrongestAP is the AP with the highest median among those usable, excluding skip.
func StrongestAP(byDev map[string]HourSummary, skip string) (string, float64, bool) {
	best, bestMed, ok := "", 0.0, false
	for _, id := range Keys(byDev) {
		if id == skip {
			continue
		}
		if m := byDev[id].Median; !ok || m > bestMed {
			best, bestMed, ok = id, m, true
		}
	}
	return best, bestMed, ok
}

// StickyHour says whether the client clung to a weak AP this hour: the connected AP is below
// WeakDBM while another AP is at least StickyMarginDB stronger.
func StickyHour(byDev map[string]HourSummary) (cur, other string, curMed, otherMed float64, ok bool) {
	cur, ok = ConnectedAP(byDev)
	if !ok {
		return
	}
	curMed = byDev[cur].Median
	other, otherMed, ok = StrongestAP(byDev, cur)
	if !ok || curMed >= WeakDBM || otherMed-curMed < StickyMarginDB {
		return "", "", 0, 0, false
	}
	return
}

type stickyAcc struct {
	hours      int
	cur, other float64
	span       hourSpan
	otherAP    map[string]int
}

// stickyClients: the connected AP is weak while another AP hears the client at least
// StickyMarginDB stronger, in at least StickyHours separate hours.
func stickyClients(in Input, idx Index) []Suggestion {
	type key struct{ client, dev string }
	acc := map[key]*stickyAcc{}
	for client, byHour := range idx {
		for hour, byDev := range byHour {
			cur, other, curMed, otherMed, ok := StickyHour(byDev)
			if !ok {
				continue
			}
			a := acc[key{client, cur}]
			if a == nil {
				a = &stickyAcc{otherAP: map[string]int{}}
				acc[key{client, cur}] = a
			}
			a.hours++
			a.cur += curMed
			a.other += otherMed
			a.otherAP[other]++
			a.span.add(hour)
		}
	}
	type group struct {
		clients    map[string]bool
		hours      int
		cur, other float64
		span       hourSpan
		otherAP    map[string]int
	}
	groups := map[string]*group{}
	keys := make([]key, 0, len(acc))
	for k := range acc {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].dev != keys[j].dev {
			return keys[i].dev < keys[j].dev
		}
		return keys[i].client < keys[j].client
	})
	for _, k := range keys {
		a := acc[k]
		if a.hours < StickyHours {
			continue
		}
		g := groups[k.dev]
		if g == nil {
			g = &group{clients: map[string]bool{}, otherAP: map[string]int{}}
			groups[k.dev] = g
		}
		g.clients[k.client] = true
		g.hours += a.hours
		g.cur += a.cur
		g.other += a.other
		g.span.add(a.span.from)
		g.span.add(a.span.to)
		for id, n := range a.otherAP {
			g.otherAP[id] += n
		}
	}
	var out []Suggestion
	for _, dev := range Keys(groups) {
		g := groups[dev]
		// The AP that most often hears these clients best is the one to compare with.
		topOther := ""
		for _, id := range Keys(g.otherAP) {
			if topOther == "" || g.otherAP[id] > g.otherAP[topOther] {
				topOther = id
			}
		}
		s := Suggestion{
			Code: "sticky_clients", Kind: "setting", Severity: "warning",
			Title: fmt.Sprintf("Devices cling to %s", in.name(dev)),
			Detail: fmt.Sprintf("These devices stayed connected to %s with a weak signal while another access point (most often %s) heard them at least %.0f dB stronger, in several separate hours.",
				in.name(dev), in.name(topOther), StickyMarginDB),
			Setting:     roamingAdvice(in, []string{dev, topOther}, false, fmt.Sprintf("Lowering the transmit power slightly on %s helps it let go of far-away devices sooner.", in.name(dev))),
			StrongerIDs: Keys(g.otherAP),
			Devices:     in.names(dev, topOther),
			// Only the AP clients cling to is too loud; the stronger one must keep its power.
			DeviceIDs: []string{dev},
		}
		n := float64(g.hours)
		setEvidence(&s, hourSpan{g.span.from, g.span.to.Add(time.Hour)}, g.clients,
			Figure{"Connected AP, typical signal", Round1(g.cur / n), "dBm"},
			Figure{"Stronger AP, typical signal", Round1(g.other / n), "dBm"},
			Figure{"Hours affected (all devices)", float64(g.hours), "hours"})
		out = append(out, s)
	}
	return out
}

// weakCoverage: the best AP for a place is weak nearly every time. A place is the floor plan
// room of the strongest AP, else that AP. The strongest AP per client-hour stands in for the
// room because the data does not locate a client more finely than that.
func weakCoverage(in Input, idx Index) []Suggestion {
	type acc struct {
		total, weak int
		weakSum     float64
		clients     map[string]bool
		aps         map[string]bool
		span        hourSpan
	}
	places := map[string]*acc{}
	for client, byHour := range idx {
		for hour, byDev := range byHour {
			best, med, ok := StrongestAP(byDev, "")
			if !ok {
				continue
			}
			p := in.place(best)
			a := places[p]
			if a == nil {
				a = &acc{clients: map[string]bool{}, aps: map[string]bool{}}
				places[p] = a
			}
			a.total++
			a.aps[best] = true
			if med < WeakDBM {
				a.weak++
				a.weakSum += med
				a.clients[client] = true
				a.span.add(hour)
			}
		}
	}
	var out []Suggestion
	for _, p := range Keys(places) {
		a := places[p]
		if a.total < advisorCoverageMinHours || float64(a.weak)/float64(a.total) < advisorCoverageWeakShare {
			continue
		}
		s := Suggestion{
			Code: "weak_coverage", Kind: "physical", Severity: "warning",
			Title: "Weak Wi-Fi " + strings.TrimPrefix(p, "near ") + coverageSuffix(p),
			Detail: fmt.Sprintf("Even the strongest access point here is weak (below %.0f dBm) in %d of %d checked hours. Moving this access point closer, or adding one, is the usual fix. OpenManage cannot do this for you.",
				WeakDBM, a.weak, a.total),
			Devices:   in.names(Keys(a.aps)...),
			DeviceIDs: Keys(a.aps),
		}
		setEvidence(&s, hourSpan{a.span.from, a.span.to.Add(time.Hour)}, a.clients,
			Figure{"Best AP, typical signal", Round1(a.weakSum / float64(a.weak)), "dBm"},
			Figure{"Weak share of hours", math.Round(float64(a.weak) / float64(a.total) * 100), "%"})
		out = append(out, s)
	}
	return out
}

func coverageSuffix(place string) string {
	if strings.HasPrefix(place, "near ") {
		return " " + place
	}
	return ""
}

// apOverlap: two APs hear the same clients well and about equally, so they cover mostly the
// same space.
func apOverlap(in Input, idx Index) []Suggestion {
	type pair struct{ a, b string }
	type acc struct {
		shared, heavy int
		clients       map[string]bool
		aMed, bMed    float64
		span          hourSpan
	}
	pairs := map[pair]*acc{}
	for client, byHour := range idx {
		for hour, byDev := range byHour {
			ids := Keys(byDev)
			for i := 0; i < len(ids); i++ {
				for j := i + 1; j < len(ids); j++ {
					p := pair{ids[i], ids[j]}
					a := pairs[p]
					if a == nil {
						a = &acc{clients: map[string]bool{}}
						pairs[p] = a
					}
					a.shared++
					am, bm := byDev[ids[i]].Median, byDev[ids[j]].Median
					if am >= advisorOverlapStrongDBM && bm >= advisorOverlapStrongDBM && math.Abs(am-bm) <= advisorOverlapSpreadDB {
						a.heavy++
						a.aMed += am
						a.bMed += bm
						a.clients[client] = true
						a.span.add(hour)
					}
				}
			}
		}
	}
	keys := make([]pair, 0, len(pairs))
	for p := range pairs {
		keys = append(keys, p)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].a != keys[j].a {
			return keys[i].a < keys[j].a
		}
		return keys[i].b < keys[j].b
	})
	var out []Suggestion
	for _, p := range keys {
		a := pairs[p]
		if a.shared < advisorOverlapMinShared || float64(a.heavy)/float64(a.shared) < advisorOverlapShare {
			continue
		}
		s := Suggestion{
			Code: "ap_overlap", Kind: "setting", Severity: "note",
			Title: fmt.Sprintf("%s and %s cover the same space", in.name(p.a), in.name(p.b)),
			Detail: fmt.Sprintf("Both hear the same devices strongly (above %.0f dBm, within %.0f dB of each other) in %d of %d shared hours. Some overlap is needed for roaming; this much usually means one access point is not needed here or is too loud.",
				advisorOverlapStrongDBM, advisorOverlapSpreadDB, a.heavy, a.shared),
			Setting:   fmt.Sprintf("Lower the transmit power on %s or %s a little (for example by 3 dB), or move one of them.", in.name(p.a), in.name(p.b)),
			Devices:   in.names(p.a, p.b),
			DeviceIDs: []string{p.a, p.b},
		}
		n := float64(a.heavy)
		setEvidence(&s, hourSpan{a.span.from, a.span.to.Add(time.Hour)}, a.clients,
			Figure{in.name(p.a) + ", typical signal", Round1(a.aMed / n), "dBm"},
			Figure{in.name(p.b) + ", typical signal", Round1(a.bMed / n), "dBm"},
			Figure{"Overlapping share of hours", math.Round(n / float64(a.shared) * 100), "%"})
		out = append(out, s)
	}
	return out
}

// GapSSIDs lists the networks on these access points that miss a roaming option.
func GapSSIDs(in Input, ids []string) []string {
	out := map[string]bool{}
	for _, gap := range RoamingGaps(in, ids) {
		if a, b := strings.Index(gap, " ("), strings.LastIndex(gap, "): "); a >= 0 && b > a {
			out[gap[a+2:b]] = true
		}
	}
	return Keys(out)
}

// RoamingGaps checks the given access points against the roaming checklist (802.11r,
// 802.11k, 802.11v) using their stored snapshots, and returns the options that are off, per
// network. It lets the advice name what is actually missing instead of guessing.
func RoamingGaps(in Input, ids []string) []string {
	byID := map[string]Device{}
	for _, d := range in.Devices {
		byID[d.ID] = d
	}
	seen := map[string]bool{}
	var gaps []string
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			gaps = append(gaps, s)
		}
	}
	for _, id := range ids {
		d, ok := byID[id]
		if !ok || d.Cfg == nil {
			continue
		}
		for path, typ := range d.Cfg {
			parts := strings.Split(path, ".")
			if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
				continue
			}
			if mode := d.Cfg[path+".mode"]; mode != "" && mode != "ap" {
				continue
			}
			if d.Cfg[path+".disabled"] == "1" {
				continue
			}
			ssid := d.Cfg[path+".ssid"]
			if ssid == "" || in.RoamingExcluded[ssid] {
				continue
			}
			if d.Cfg[path+".ieee80211r"] != "1" {
				add(d.Name + " (" + ssid + "): 802.11r is off")
			}
			if d.Cfg[path+".ieee80211k"] != "1" {
				add(d.Name + " (" + ssid + "): 802.11k is off")
			}
			if d.Cfg[path+".bss_transition"] != "1" && d.Cfg[path+".ieee80211v"] != "1" {
				add(d.Name + " (" + ssid + "): 802.11v is off")
			}
		}
	}
	sort.Strings(gaps)
	return gaps
}

// advisorHasUsteer reports whether usteer is configured on any of the given access points,
// from their stored snapshots.
func advisorHasUsteer(in Input, ids []string) bool {
	byID := map[string]Device{}
	for _, d := range in.Devices {
		byID[d.ID] = d
	}
	for _, id := range ids {
		d, ok := byID[id]
		if !ok {
			continue
		}
		for path := range d.Cfg {
			if strings.HasPrefix(path, "usteer") {
				return true
			}
		}
	}
	return false
}

// neighSyncOff says every one of the access points was read and none runs the sync.
func (in Input) neighSyncOff(ids []string) bool {
	for _, id := range ids {
		if running, read := in.NeighSync[id]; !read || running {
			return false
		}
	}
	return true
}

// neighborSyncMissing suggests installing 802.11k neighbor report sync (nrsyncd) when
// 802.11k is enabled on 2+ devices sharing an SSID. Without it, clients may not receive
// accurate neighbour lists even though 802.11k is turned on.
func neighborSyncMissing(in Input) []Suggestion {
	byID := map[string]Device{}
	for _, d := range in.Devices {
		byID[d.ID] = d
	}
	// Group devices by SSID, tracking which have 802.11k enabled.
	bySSID := map[string][]string{} // SSID -> device IDs with 802.11k on
	for _, d := range in.Devices {
		if d.Cfg == nil {
			continue
		}
		for path, typ := range d.Cfg {
			parts := strings.Split(path, ".")
			if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
				continue
			}
			if mode := d.Cfg[path+".mode"]; mode != "" && mode != "ap" {
				continue
			}
			if d.Cfg[path+".disabled"] == "1" {
				continue
			}
			ssid := d.Cfg[path+".ssid"]
			if ssid == "" || in.RoamingExcluded[ssid] {
				continue
			}
			if d.Cfg[path+".ieee80211k"] == "1" {
				bySSID[ssid] = append(bySSID[ssid], d.ID)
			}
		}
	}
	var out []Suggestion
	for _, ssid := range Keys(bySSID) {
		ids := bySSID[ssid]
		if len(ids) < 2 {
			continue
		}
		// Deduplicate device IDs.
		seen := map[string]bool{}
		var unique []string
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				unique = append(unique, id)
			}
		}
		if len(unique) < 2 || !in.neighSyncOff(unique) {
			continue
		}
		s := Suggestion{
			Code: "neighbor_sync_missing", Kind: "setting", Severity: "note",
			Title: fmt.Sprintf("Neighbour report sync is not running for %q", ssid),
			Detail: fmt.Sprintf("802.11k (neighbour reports) is on for %d access points serving %q, but neighbour report sync (nrsyncd) is not running on them. Without it, clients may not receive accurate neighbour lists, so 802.11k is less effective.",
				len(unique), ssid),
			Setting:   "Set up 802.11k neighbour report sync (nrsyncd) on these access points so they share neighbour lists over the network.",
			Devices:   in.names(unique...),
			DeviceIDs: unique,
			Evidence:  Evidence{Clients: []ClientRef{}, Figures: []Figure{}},
		}
		out = append(out, s)
	}
	return out
}

// off, mentions usteer only when it is configured, and adds the given physical hint.
// steerHint is for bouncing only: a higher usteer threshold makes a clinging device cling longer.
func roamingAdvice(in Input, ids []string, steerHint bool, powerHint string) string {
	var parts []string
	if gaps := RoamingGaps(in, ids); len(gaps) > 0 {
		parts = append(parts, "Turn on "+strings.Join(gaps, "; ")+".")
	}
	if steerHint && advisorHasUsteer(in, ids) {
		parts = append(parts, "usteer is installed; raise its signal-difference threshold so devices are not pushed back and forth.")
	}
	if powerHint != "" {
		parts = append(parts, powerHint)
	}
	if len(parts) == 0 {
		parts = append(parts, "The roaming options are already on; no setting change is needed.")
	}
	return strings.Join(parts, " ")
}

// pingPong: a client roams A to B and straight back to A. Roam counts between the pair are
// reported with it.
func pingPong(in Input) []Suggestion {
	type pair struct{ a, b string }
	norm := func(x, y string) pair {
		if x > y {
			x, y = y, x
		}
		return pair{x, y}
	}
	byClient := map[string][]Roam{}
	for _, r := range in.Roams {
		if r.From != "" && r.To != "" && r.From != r.To {
			byClient[r.ClientID] = append(byClient[r.ClientID], r)
		}
	}
	type acc struct {
		roams, bounces int
		clients        map[string]bool
		perClient      map[string]int
		span           hourSpan
	}
	pairs := map[pair]*acc{}
	get := func(p pair) *acc {
		a := pairs[p]
		if a == nil {
			a = &acc{clients: map[string]bool{}, perClient: map[string]int{}}
			pairs[p] = a
		}
		return a
	}
	for _, client := range Keys(byClient) {
		if IsMobileType(in.typeOf(client)) {
			continue
		}
		rs := byClient[client]
		sortRoams(rs)
		for i, r := range rs {
			a := get(norm(r.From, r.To))
			a.roams++
			a.span.add(r.At)
			if i > 0 {
				prev := rs[i-1]
				if prev.To == r.From && prev.From == r.To && r.At.Sub(prev.At) <= PingPongWindow {
					a.bounces++
					a.clients[client] = true
					a.perClient[client]++
				}
			}
		}
	}
	keys := make([]pair, 0, len(pairs))
	for p := range pairs {
		keys = append(keys, p)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].a != keys[j].a {
			return keys[i].a < keys[j].a
		}
		return keys[i].b < keys[j].b
	})
	var out []Suggestion
	for _, p := range keys {
		a := pairs[p]
		if a.bounces < PingPongMinBounces {
			continue
		}
		worst := 0
		for _, n := range a.perClient {
			if n > worst {
				worst = n
			}
		}
		s := Suggestion{
			Code: "ping_pong", Kind: "setting", Severity: "warning",
			Title: fmt.Sprintf("Devices bounce between %s and %s", in.name(p.a), in.name(p.b)),
			Detail: fmt.Sprintf("Devices moved from one of these access points to the other and back within %d minutes, %d times. That usually means both are about equally strong where the devices sit, or steering is too eager.",
				int(PingPongWindow.Minutes()), a.bounces),
			Setting:   roamingAdvice(in, []string{p.a, p.b}, true, "Lowering the transmit power on one of the two can also help."),
			Devices:   in.names(p.a, p.b),
			DeviceIDs: []string{p.a, p.b},
		}
		setEvidence(&s, hourSpan{a.span.from, a.span.to}, a.clients,
			Figure{"Roams between the two", float64(a.roams), "roams"},
			Figure{"Back-and-forth roams", float64(a.bounces), "roams"},
			Figure{"Most for one device", float64(worst), "roams"})
		out = append(out, s)
	}
	return out
}

func sortRoams(rs []Roam) {
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].At.Before(rs[j].At) })
}

// CountBounces counts roams, in time order, that go straight back to the AP just left within
// PingPongWindow.
func CountBounces(rs []Roam) int {
	n := 0
	for i := 1; i < len(rs); i++ {
		prev, r := rs[i-1], rs[i]
		if prev.To == r.From && prev.From == r.To && r.At.Sub(prev.At) <= PingPongWindow {
			n++
		}
	}
	return n
}

// ChannelsOverlap says whether two channels on one band interfere.
func ChannelsOverlap(band string, a, b int) bool {
	if band == "2g" {
		d := a - b
		if d < 0 {
			d = -d
		}
		return d < advisorBand24Spacing
	}
	return a == b
}

// channelClashes: two different APs on the same or overlapping channels of one band, from
// their stored configuration snapshots. Far-apart APs may reuse a channel safely, so a pair
// that also hears common clients is a warning and the rest are notes.
func channelClashes(in Input, idx Index) []Suggestion {
	radios := append([]Radio(nil), in.Radios...)
	sort.Slice(radios, func(i, j int) bool {
		a, b := radios[i], radios[j]
		if a.Band != b.Band {
			return a.Band < b.Band
		}
		if a.DeviceID != b.DeviceID {
			return a.DeviceID < b.DeviceID
		}
		return a.Channel < b.Channel
	})
	var out []Suggestion
	seen := map[string]bool{}
	for i := 0; i < len(radios); i++ {
		for j := i + 1; j < len(radios); j++ {
			a, b := radios[i], radios[j]
			if a.Band != b.Band || a.DeviceID == b.DeviceID || !ChannelsOverlap(a.Band, a.Channel, b.Channel) {
				continue
			}
			k := a.Band + "|" + a.DeviceID + "|" + b.DeviceID
			if seen[k] {
				continue
			}
			seen[k] = true
			shared := map[string]bool{}
			var span hourSpan
			for client, byHour := range idx {
				for hour, byDev := range byHour {
					_, okA := byDev[a.DeviceID]
					_, okB := byDev[b.DeviceID]
					if okA && okB {
						shared[client] = true
						span.add(hour)
					}
				}
			}
			same := a.Channel == b.Channel
			what := "overlapping channels"
			if same {
				what = "the same channel"
			}
			s := Suggestion{
				Code: "channel_clash", Kind: "setting", Severity: "note",
				Title: fmt.Sprintf("%s and %s share %s on %s", in.name(a.DeviceID), in.name(b.DeviceID), what, ucicfg.BandLabel(a.Band)),
				Detail: fmt.Sprintf("%s uses channel %d and %s uses channel %d. Access points that can hear each other on one channel share its airtime, which slows both.",
					in.name(a.DeviceID), a.Channel, in.name(b.DeviceID), b.Channel),
				Setting:   channelAdvice(a.Band),
				Devices:   in.names(a.DeviceID, b.DeviceID),
				DeviceIDs: []string{a.DeviceID, b.DeviceID},
				RadioPair: &RadioPair{A: a, B: b},
			}
			from, to := a.CapturedAt, b.CapturedAt
			if to.Before(from) {
				from, to = to, from
			}
			if len(shared) > 0 {
				s.Severity = "warning"
				s.Detail += " Both hear the same devices, so they are within range of each other."
				if span.from.Before(from) || from.IsZero() {
					from = span.from
				}
				if span.to.Add(time.Hour).After(to) {
					to = span.to.Add(time.Hour)
				}
			}
			setEvidence(&s, hourSpan{from, to}, shared,
				Figure{in.name(a.DeviceID) + " channel", float64(a.Channel), ""},
				Figure{in.name(b.DeviceID) + " channel", float64(b.Channel), ""})
			out = append(out, s)
		}
	}
	return out
}

func channelAdvice(band string) string {
	if band == "2g" {
		return "Put neighbouring access points on channels 1, 6 and 11 so they do not overlap."
	}
	return "Give neighbouring access points different channels."
}

// dfsRadarHits raises a warning when stored hostapd logs show repeated radar detections
// (at least advisorRadarMinHits) on a 5 GHz DFS channel. Nothing moves on its own; when the
// radio is known, Apply-all can plan a move to a free non-DFS channel.
func dfsRadarHits(in Input) []Suggestion {
	if len(in.Radar) == 0 {
		return nil
	}
	devByID := map[string]Device{}
	for _, d := range in.Devices {
		devByID[d.ID] = d
	}
	events := append([]RadarEvent(nil), in.Radar...)
	sort.Slice(events, func(i, j int) bool {
		if events[i].DeviceID != events[j].DeviceID {
			return events[i].DeviceID < events[j].DeviceID
		}
		return events[i].Channel < events[j].Channel
	})
	seen := map[string]bool{}
	var out []Suggestion
	for _, ev := range events {
		if ev.Count < advisorRadarMinHits || !DFSChannel("5g", ev.Channel) {
			continue
		}
		k := ev.DeviceID + "|" + strconv.Itoa(ev.Channel)
		if seen[k] {
			continue
		}
		seen[k] = true
		var matched *Radio
		for i := range in.Radios {
			r := in.Radios[i]
			if r.DeviceID != ev.DeviceID || r.Band != "5g" {
				continue
			}
			if r.Channel == ev.Channel {
				cp := r
				matched = &cp
				break
			}
			if matched == nil && DFSChannel("5g", r.Channel) {
				cp := r
				matched = &cp
			}
		}
		if matched == nil {
			if dev, ok := devByID[ev.DeviceID]; ok && dev.Cfg != nil {
				has5g, hasDFSorAuto := false, false
				var autoRadio string
				for _, radio := range ucicfg.WirelessRadios(dev.Cfg) {
					if dev.Cfg["wireless."+radio+".disabled"] == "1" {
						continue
					}
					if ucicfg.RadioBand(dev.Cfg, "wireless."+radio) != "5g" {
						continue
					}
					has5g = true
					rawCh := strings.TrimSpace(dev.Cfg["wireless."+radio+".channel"])
					ch, err := strconv.Atoi(rawCh)
					if rawCh == "" || rawCh == "auto" || err != nil || ch <= 0 {
						hasDFSorAuto = true
						if autoRadio == "" {
							autoRadio = radio
						}
					} else if DFSChannel("5g", ch) {
						hasDFSorAuto = true
					}
				}
				if has5g && !hasDFSorAuto {
					// Already on a fixed non-DFS 5 GHz channel; do not keep warning about old ring-buffer lines.
					continue
				}
				if autoRadio != "" {
					matched = &Radio{
						DeviceID:   ev.DeviceID,
						Radio:      autoRadio,
						Band:       "5g",
						Channel:    ev.Channel,
						CapturedAt: dev.CapturedAt,
					}
				}
			}
		}
		var at time.Time
		if ev.LastSeen != "" {
			at, _ = time.Parse(time.RFC3339, ev.LastSeen)
		}
		devName := in.name(ev.DeviceID)
		s := Suggestion{
			Code: "dfs_radar", Kind: "setting", Severity: "warning",
			Title: fmt.Sprintf("Radar hit %s on channel %d", devName, ev.Channel),
			Detail: fmt.Sprintf("%s saw radar at least %d times on DFS channel %d. Radar forces the radio quiet for about a minute during checks and drops clients while it switches channels.",
				devName, ev.Count, ev.Channel),
			Setting:    "Move the 5 GHz radio to a non-DFS channel (36 to 48 or 149 to 165).",
			Devices:    []string{devName},
			DeviceIDs:  []string{ev.DeviceID},
			RadarRadio: matched,
			Evidence: Evidence{
				From:    at,
				To:      at,
				Clients: []ClientRef{},
				Figures: []Figure{
					{Label: "Radar hits", Value: float64(ev.Count), Unit: "at least"},
					{Label: "Channel", Value: float64(ev.Channel), Unit: ""},
				},
			},
		}
		out = append(out, s)
	}
	return out
}

// SmartHomeTuningAdvice raises one plain suggestion when stored 2.4 GHz or smart-home SSIDs
// use settings known to break smart-home / IoT devices (WPA3-only, required PMF, 802.11r, or
// disabled 802.11b/g legacy rates).
func SmartHomeTuningAdvice(in Input) []Suggestion {
	smartClients := 0
	for _, t := range in.ClientTypes {
		if t == TypeSmart {
			smartClients++
		}
	}
	issues := map[string]bool{}
	devs := map[string]bool{}
	ssids := map[string]bool{}
	has2G := false
	for _, dev := range in.Devices {
		if dev.Cfg == nil {
			continue
		}
		for path, typ := range dev.Cfg {
			parts := strings.Split(path, ".")
			if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
				continue
			}
			if m := dev.Cfg[path+".mode"]; m != "" && m != "ap" {
				continue
			}
			if dev.Cfg[path+".disabled"] == "1" {
				continue
			}
			ssid := dev.Cfg[path+".ssid"]
			if ssid == "" {
				continue
			}
			band := ucicfg.RadioBand(dev.Cfg, "wireless."+dev.Cfg[path+".device"])
			lowSSID := strings.ToLower(ssid)
			isSmartNamed := strings.Contains(lowSSID, "iot") || strings.Contains(lowSSID, "smart") ||
				strings.Contains(lowSSID, "sensor")
			if band != "2g" && !isSmartNamed {
				continue
			}
			if smartClients == 0 && !isSmartNamed {
				continue
			}
			enc := strings.SplitN(dev.Cfg[path+".encryption"], "+", 2)[0]
			found := false
			if enc == "sae" {
				issues["WPA3-only (sae)"] = true
				found = true
			}
			if dev.Cfg[path+".ieee80211w"] == "2" {
				issues["required PMF (ieee80211w=2)"] = true
				found = true
			}
			if dev.Cfg[path+".ieee80211r"] == "1" {
				issues["fast roaming (802.11r)"] = true
				found = true
			}
			if band == "2g" && dev.Cfg["wireless."+dev.Cfg[path+".device"]+".legacy_rates"] == "0" {
				issues["legacy 802.11b/g rates disabled"] = true
				found = true
			}
			if found {
				if band == "2g" {
					has2G = true
				}
				devs[dev.Name] = true
				ssids[ssid] = true
			}
		}
	}
	if len(issues) == 0 {
		return nil
	}
	issueList := Keys(issues)
	ssidList := Keys(ssids)
	devList := Keys(devs)
	sev := "note"
	if smartClients > 0 {
		sev = "warning"
	}
	plural := ""
	if len(ssidList) != 1 {
		plural = "s"
	}
	prefix := "Smart-home network"
	if has2G {
		prefix = "2.4 GHz network"
	}
	return []Suggestion{{
		Code:     "smart_home_tuning",
		Kind:     "setting",
		Severity: sev,
		Title:    "Wi-Fi settings may block smart-home devices",
		Detail: fmt.Sprintf("%s%s (%s) currently use %s, which many plugs, bulbs, and sensors fail to join. Use a separate 2.4 GHz smart-home network on Wi-Fi > Networks (WPA2, PMF optional, fast roaming off, DTIM 3).",
			prefix, plural, strings.Join(ssidList, ", "), strings.Join(issueList, ", ")),
		Setting: "Add a smart-home network in Wi-Fi > Networks (2.4 GHz, WPA2, PMF optional, 802.11r/v off, DTIM 3).",
		Devices: devList,
		Evidence: Evidence{
			Clients: []ClientRef{},
			Figures: []Figure{
				{Label: "Smart-home clients seen", Value: float64(smartClients), Unit: ""},
				{Label: "Affected SSIDs", Value: float64(len(ssidList)), Unit: ""},
			},
		},
	}}
}

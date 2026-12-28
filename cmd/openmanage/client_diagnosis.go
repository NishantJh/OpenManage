package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Pillar 11 (docs/guided-care.md S7a): a read-only diagnosis for one Wi-Fi client.
// Everything comes from stored state, hourly signal summaries and association events; no
// device is contacted. MACs stay masked and the text names only the client/AP.

type diagVerdict struct {
	Code     string            `json:"code"`
	Severity string            `json:"severity"`
	Text     string            `json:"text"`
	Evidence attentionEvidence `json:"evidence"`
	Action   *attentionAction  `json:"action,omitempty"`
}

type clientDiagnosis struct {
	ClientID       string        `json:"client_id"`
	Label          string        `json:"label"`
	MACHint        string        `json:"mac_hint"`
	DeviceID       string        `json:"device_id"`
	DeviceName     string        `json:"device_name"`
	RoomName       string        `json:"room_name"`
	SignalDBM      *int          `json:"signal_dbm,omitempty"`
	Band           string        `json:"band,omitempty"`
	Channel        int           `json:"channel,omitempty"`
	Confidence     string        `json:"confidence"`
	ConnectedSince *time.Time    `json:"connected_since,omitempty"`
	Roams24h       int           `json:"roams_24h"`
	PingPong24h    int           `json:"ping_pong_24h"`
	Disconnects24h int           `json:"disconnects_24h"`
	Roams7d        int           `json:"roams_7d"`
	LeaseKnown     bool          `json:"lease_known"`
	Verdicts       []diagVerdict `json:"verdicts"`
	Next           *diagVerdict  `json:"next,omitempty"`
}

type diagHour struct {
	DeviceID string
	Hour     time.Time
	Stats    hourSummary
	NoRoam   bool // on a network marked "Never add roaming"
}

type diagInput struct {
	Hours          []diagHour
	Disconnects24h int
	PingPong24h    int
	ClientType     string
	Connected      bool
	LeaseChecked   bool
	LeaseKnown     bool
}

const (
	diagWeakDBM      = -72.0
	diagFarMarginDB  = 10.0
	diagFarMinHours  = 3
	diagDropWindow   = 5 * time.Minute
	diagMaxDrops     = 6
	diagMinPingPongs = 4
	diagWindow       = 24 * time.Hour
)

// diagnoseClient turns stored facts into ordered, plain-language verdicts. The first
// verdict with an action is the recommended next step.
func diagnoseClient(in diagInput, now time.Time) []diagVerdict {
	from := now.Add(-diagWindow)
	out := []diagVerdict{}

	hours := map[time.Time]map[string]hourSummary{}
	noRoam := map[time.Time]bool{}
	for _, h := range in.Hours {
		if h.Hour.Before(from) {
			continue
		}
		if hours[h.Hour] == nil {
			hours[h.Hour] = map[string]hourSummary{}
		}
		hours[h.Hour][h.DeviceID] = h.Stats
		if h.NoRoam {
			noRoam[h.Hour] = true
		}
	}
	farHours := 0
	for hour, byAP := range hours {
		if noRoam[hour] {
			continue
		}
		if _, _, _, _, ok := stickyHour(byAP); ok {
			farHours++
		}
	}
	if farHours >= diagFarMinHours {
		out = append(out, diagVerdict{
			Code: "far_ap", Severity: "warning",
			Text: fmt.Sprintf("It stayed on an access point with a weak signal while a stronger one was in range for %d hours in the last day. Moving it closer, or lowering the far access point's power, should help.", farHours),
			Evidence: attentionEvidence{From: attentionTime(from), To: attentionTime(now),
				Figures: []attentionFigure{{Label: "Hours a stronger access point was in range", Value: float64(farHours), Unit: "hours"}}},
			Action: &attentionAction{Kind: "navigate", Path: "/configuration", Label: "Open Wi-Fi advice"},
		})
	}

	connectedHours, weakHours := 0, 0
	for _, byAP := range hours {
		ap, ok := connectedAP(byAP)
		if !ok || byAP[ap].Connected == 0 {
			continue
		}
		connectedHours++
		if byAP[ap].Median < diagWeakDBM {
			weakHours++
		}
	}
	if connectedHours > 0 && weakHours*2 > connectedHours {
		pct := weakHours * 100 / connectedHours
		out = append(out, diagVerdict{
			Code: "weak_signal", Severity: "warning",
			Text: fmt.Sprintf("The signal was weak for %d of %d connected hours (%d%%) in the last day.", weakHours, connectedHours, pct),
			Evidence: attentionEvidence{From: attentionTime(from), To: attentionTime(now),
				Figures: []attentionFigure{{Label: "Weak connected hours", Value: float64(weakHours), Unit: "hours"}, {Label: "Connected hours", Value: float64(connectedHours), Unit: "hours"}}},
			Action: &attentionAction{Kind: "navigate", Path: "/configuration", Label: "Open Wi-Fi advice"},
		})
	}

	if in.Disconnects24h > diagMaxDrops {
		out = append(out, diagVerdict{
			Code: "many_drops", Severity: "warning",
			Text: fmt.Sprintf("It disconnected and reconnected within five minutes %d times in the last day. That usually means it is at the edge of coverage.", in.Disconnects24h),
			Evidence: attentionEvidence{From: attentionTime(from), To: attentionTime(now),
				Figures: []attentionFigure{{Label: "Drops that reconnected", Value: float64(in.Disconnects24h), Unit: "drops"}}},
			Action: &attentionAction{Kind: "navigate", Path: "/configuration", Label: "Open Wi-Fi advice"},
		})
	}

	if in.PingPong24h >= diagMinPingPongs && !isMobileClientType(in.ClientType) {
		out = append(out, diagVerdict{
			Code: "ping_pong", Severity: "note",
			Text: fmt.Sprintf("It moved back and forth between access points %d times in the last day. Both access points are probably about equally strong where it sits.", in.PingPong24h),
			Evidence: attentionEvidence{From: attentionTime(from), To: attentionTime(now),
				Figures: []attentionFigure{{Label: "Back-and-forth roams", Value: float64(in.PingPong24h), Unit: "roams"}}},
			Action: &attentionAction{Kind: "navigate", Path: "/configuration", Label: "Open Wi-Fi advice"},
		})
	}

	if in.Connected && in.LeaseChecked && !in.LeaseKnown {
		out = append(out, diagVerdict{
			Code: "no_lease", Severity: "note",
			Text:     "It is connected to Wi-Fi but does not have an address in the router's latest lease poll. It may be using a fixed address, or the lease table may be stale.",
			Evidence: attentionEvidence{From: attentionTime(from), To: attentionTime(now)},
			Action:   &attentionAction{Kind: "navigate", Path: "/addresses", Label: "Open addresses"},
		})
	}

	if len(out) == 0 {
		out = append(out, diagVerdict{
			Code: "ok", Severity: "note",
			Text:     "No problem found in the last 24 hours.",
			Evidence: attentionEvidence{From: attentionTime(from), To: attentionTime(now)},
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		return attentionSeverityRank(out[i].Severity) < attentionSeverityRank(out[j].Severity)
	})
	return out
}

// diagnoseWifiClient serves GET /api/wifi-clients/{id}/diagnosis for every signed-in role.
func (a *app) diagnoseWifiClient(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "diagnose_wifi_client") {
		return
	}
	id := r.PathValue("id")
	if !clientIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid client ID")
		return
	}
	d, status, msg := a.loadClientDiagnosis(r.Context(), id, time.Now())
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *app) loadClientDiagnosis(ctx context.Context, id string, now time.Time) (clientDiagnosis, int, string) {
	d := clientDiagnosis{ClientID: id, Verdicts: []diagVerdict{}}
	var ciphertext []byte
	var estRoom, pinnedRoom string
	var connected bool
	var freq int
	err := a.db.QueryRow(ctx, `SELECT COALESCE(NULLIF(c.label,''),c.dhcp_name), c.mac_hint,
			s.device_id::text, d.name, s.signal_dbm,
			COALESCE(s.est_confidence,'associated-only'), s.connected, s.connected_since,
			COALESCE(s.est_room_id,''), COALESCE(c.pinned_room_id,''), c.mac_ciphertext,
			CASE WHEN s.connected AND s.last_seen > NOW() - (2 * m.client_poll_interval_seconds * INTERVAL '1 second')
				THEN COALESCE(s.freq_mhz,0) ELSE 0 END
		FROM wifi_clients c
		JOIN wifi_client_state s ON s.client_key=c.client_key
		JOIN devices d ON d.id=s.device_id
		CROSS JOIN monitoring_settings m
		WHERE encode(c.client_key,'hex')=$1`, id).Scan(
		&d.Label, &d.MACHint, &d.DeviceID, &d.DeviceName, &d.SignalDBM,
		&d.Confidence, &connected, &d.ConnectedSince, &estRoom, &pinnedRoom, &ciphertext, &freq)
	d.Band, d.Channel = wifiBandChannel(freq)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, http.StatusNotFound, "client not found"
	}
	if err != nil {
		return d, http.StatusInternalServerError, "could not read the client"
	}

	roomID := estRoom
	if roomID == "" {
		roomID = pinnedRoom
	}
	if roomID != "" {
		if layout, err := a.loadFloorLayout(ctx); err == nil {
			for _, room := range layout.Rooms {
				if room.ID == roomID {
					d.RoomName = room.Name
					break
				}
			}
		}
	}

	from := now.Add(-7 * 24 * time.Hour)
	skip, err := a.loadRoamSkip(ctx, from)
	if err != nil {
		return d, http.StatusInternalServerError, "could not read the client's signal history"
	}
	hrows, err := a.db.Query(ctx, `SELECT device_id::text, hour, samples, connected_samples,
			min_dbm, max_dbm, histogram
		FROM wifi_signal_hourly
		WHERE client_key=decode($1,'hex') AND hour >= $2
		ORDER BY hour`, id, from)
	if err != nil {
		return d, http.StatusInternalServerError, "could not read the client's signal history"
	}
	var hours []diagHour
	for hrows.Next() {
		var deviceID string
		var hour time.Time
		var st signalStats
		var hist []int32
		if err := hrows.Scan(&deviceID, &hour, &st.Samples, &st.Connected, &st.Min, &st.Max, &hist); err != nil {
			hrows.Close()
			return d, http.StatusInternalServerError, "could not read the client's signal history"
		}
		for i := 0; i < len(hist) && i < signalBins; i++ {
			st.Hist[i] = int(hist[i])
		}
		hours = append(hours, diagHour{DeviceID: deviceID, Hour: hour, Stats: st.summary(), NoRoam: skip.hour(id, hour)})
	}
	hrows.Close()
	if err := hrows.Err(); err != nil {
		return d, http.StatusInternalServerError, "could not read the client's signal history"
	}

	erows, err := a.db.Query(ctx, `SELECT kind, COALESCE(from_device_id::text,''), COALESCE(to_device_id::text,''), at
		FROM wifi_client_events
		WHERE client_key=decode($1,'hex') AND at >= $2
		ORDER BY at`, id, from)
	if err != nil {
		return d, http.StatusInternalServerError, "could not read the client's event history"
	}
	var events []diagEvent
	for erows.Next() {
		var e diagEvent
		if err := erows.Scan(&e.Kind, &e.From, &e.To, &e.At); err != nil {
			erows.Close()
			return d, http.StatusInternalServerError, "could not read the client's event history"
		}
		e.NoRoam = skip.event(id, e.At)
		events = append(events, e)
	}
	erows.Close()
	if err := erows.Err(); err != nil {
		return d, http.StatusInternalServerError, "could not read the client's event history"
	}

	since24 := now.Add(-diagWindow)
	for _, e := range events {
		if e.Kind != "roam" {
			continue
		}
		d.Roams7d++
		if e.At.After(since24) {
			d.Roams24h++
		}
	}
	d.PingPong24h = countBounces(diagRoams(events, since24))
	d.Disconnects24h = countDrops(events, since24)

	leaseChecked, leaseKnown := a.clientLeaseState(id, ciphertext, now)
	d.LeaseKnown = leaseKnown
	input := diagInput{
		Hours: hours, Disconnects24h: d.Disconnects24h, PingPong24h: d.PingPong24h,
		ClientType: classifyClientType(d.Label),
		Connected:  connected, LeaseChecked: leaseChecked, LeaseKnown: leaseKnown,
	}
	d.Verdicts = diagnoseClient(input, now)
	for i := range d.Verdicts {
		if d.Verdicts[i].Action != nil {
			d.Next = &d.Verdicts[i]
			break
		}
	}
	return d, 0, ""
}

type diagEvent struct {
	Kind   string
	From   string
	To     string
	At     time.Time
	NoRoam bool
}

func diagRoams(events []diagEvent, since time.Time) []advisorRoam {
	out := []advisorRoam{}
	for _, e := range events {
		if e.Kind != "roam" || e.At.Before(since) || e.From == "" || e.To == "" || e.NoRoam {
			continue
		}
		out = append(out, advisorRoam{From: e.From, To: e.To, At: e.At})
	}
	return out
}

// countDrops counts disconnects followed by a connect or roam within five minutes. A phone
// leaving the house is not a drop.
func countDrops(events []diagEvent, since time.Time) int {
	n := 0
	for i, e := range events {
		if e.Kind != "disconnect" || e.At.Before(since) {
			continue
		}
		for _, next := range events[i+1:] {
			if next.At.Sub(e.At) > diagDropWindow {
				break
			}
			if next.Kind == "connect" || next.Kind == "roam" {
				n++
				break
			}
		}
	}
	return n
}

// clientLeaseState checks the in-memory leases from the latest router polls. It never has a
// client MAC in clear in the database, so the client's sealed MAC is opened just in memory.
func (a *app) clientLeaseState(clientID string, ciphertext []byte, now time.Time) (checked, known bool) {
	key, err := encryptionKey()
	if err != nil || len(ciphertext) == 0 {
		return false, false
	}
	rawKey, err := hex.DecodeString(clientID)
	if err != nil {
		return false, false
	}
	mac, err := openSecret(key, ciphertext, clientAAD(rawKey))
	if err != nil {
		return false, false
	}
	return a.ipamObs.leaseState(strings.TrimSpace(string(mac)), now)
}

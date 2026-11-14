package main

import (
	"net/http"
	"sort"
	"strconv"
	"time"
)

// Pillar 11 S3a (docs/updateplan-build.md): a read-only whole-home Wi-Fi score, one row per
// day. It exists to study real data for a week before any trial changes quality. No writes.
//
// Inputs are the hourly signal summaries and association events the client poll already
// stores. A "client-hour" is one client in one hour with at least one connected sample; the
// same client seen by several access points in that hour counts once, using the row with the
// most connected samples.

const (
	scoreBadSignalDBM = -72.0
	scoreEnoughHours  = 50.0
	scoreMaxDays      = 90
	scoreDefaultDays  = 14
	scoreDropWindow   = 5 * time.Minute
)

type dayScore struct {
	Day            time.Time `json:"day"`
	ClientHours    float64   `json:"client_hours"`
	BadHoursPct    float64   `json:"bad_hours_pct"`
	PingPongPer100 float64   `json:"ping_pong_per_100"`
	DropsPer100    float64   `json:"drops_per_100"`
	Score          float64   `json:"score"`
	Enough         bool      `json:"enough"`
}

type scoreHour struct {
	ClientID  string
	Hour      time.Time
	Connected int
	Median    float64
}

type scoreEvent struct {
	ClientID string
	Kind     string
	From     string
	To       string
	At       time.Time
}

func scoreDay(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

func scoreRound(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

// scoreDropDays counts disconnects that reconnect within five minutes, keyed by the UTC day
// of the disconnect. A client that leaves the house is not a drop.
func scoreDropDays(events []scoreEvent) map[time.Time]int {
	out := map[time.Time]int{}
	for i, e := range events {
		if e.Kind != "disconnect" {
			continue
		}
		for _, next := range events[i+1:] {
			if next.At.Sub(e.At) > scoreDropWindow {
				break
			}
			if next.Kind == "connect" || next.Kind == "roam" {
				out[scoreDay(e.At)]++
				break
			}
		}
	}
	return out
}

// buildDailyScores is pure so the thresholds, de-duplication and event day assignment can be
// table-tested. Days from `from` to `to` (UTC) are always present, even when empty.
func buildDailyScores(hours []scoreHour, events []scoreEvent, from, to time.Time) []dayScore {
	start, end := scoreDay(from), scoreDay(to)
	type clientHour struct {
		client string
		hour   time.Time
	}
	best := map[clientHour]scoreHour{}
	for _, h := range hours {
		if h.Connected <= 0 {
			continue
		}
		key := clientHour{client: h.ClientID, hour: h.Hour.UTC()}
		if cur, ok := best[key]; !ok || h.Connected > cur.Connected {
			best[key] = h
		}
	}

	byDay := map[time.Time]*dayScore{}
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		byDay[day] = &dayScore{Day: day}
	}
	counts := map[time.Time]struct {
		bad, pingPong, drops int
	}{}
	for _, h := range best {
		day := scoreDay(h.Hour)
		d, ok := byDay[day]
		if !ok {
			continue
		}
		d.ClientHours++
		if h.Median < scoreBadSignalDBM {
			c := counts[day]
			c.bad++
			counts[day] = c
		}
	}

	byClient := map[string][]scoreEvent{}
	for _, e := range events {
		if e.ClientID == "" {
			continue
		}
		byClient[e.ClientID] = append(byClient[e.ClientID], e)
	}
	for _, list := range byClient {
		sort.SliceStable(list, func(i, j int) bool { return list[i].At.Before(list[j].At) })
		var roams []advisorRoam
		for _, e := range list {
			if e.Kind == "roam" && e.From != "" && e.To != "" {
				roams = append(roams, advisorRoam{From: e.From, To: e.To, At: e.At})
			}
		}
		for i := 1; i < len(roams); i++ {
			prev, r := roams[i-1], roams[i]
			if prev.To == r.From && prev.From == r.To && r.At.Sub(prev.At) <= advisorPingPongWindow {
				day := scoreDay(r.At)
				if _, ok := byDay[day]; ok {
					c := counts[day]
					c.pingPong++
					counts[day] = c
				}
			}
		}
		for day, n := range scoreDropDays(list) {
			if _, ok := byDay[day]; !ok {
				continue
			}
			c := counts[day]
			c.drops += n
			counts[day] = c
		}
	}

	out := make([]dayScore, 0, len(byDay))
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		d := byDay[day]
		c := counts[day]
		if d.ClientHours > 0 {
			d.BadHoursPct = scoreRound(float64(c.bad) / d.ClientHours * 100)
			d.PingPongPer100 = scoreRound(float64(c.pingPong) / d.ClientHours * 100)
			d.DropsPer100 = scoreRound(float64(c.drops) / d.ClientHours * 100)
			d.Score = scoreRound(d.BadHoursPct + 0.5*d.PingPongPer100 + 0.5*d.DropsPer100)
		}
		d.Enough = d.ClientHours >= scoreEnoughHours
		out = append(out, *d)
	}
	return out
}

// wifiScore serves GET /api/wifi/score?days=14. Admin and operator: it names no client and
// returns aggregate numbers only. Nothing is written.
func (a *app) wifiScore(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin", "operator") {
		return
	}
	days := scoreDefaultDays
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > scoreMaxDays {
			writeError(w, http.StatusBadRequest, "days must be between 1 and 90")
			return
		}
		days = n
	}
	now := time.Now().UTC()
	from := scoreDay(now).AddDate(0, 0, -(days - 1))
	until := scoreDay(now).AddDate(0, 0, 1)

	rows, err := a.db.Query(r.Context(), `SELECT encode(client_key,'hex'), hour, connected_samples,
			samples, min_dbm, max_dbm, histogram
		FROM wifi_signal_hourly WHERE hour >= $1 AND hour < $2 ORDER BY hour`, from, until)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the signal history")
		return
	}
	var hours []scoreHour
	for rows.Next() {
		var clientID string
		var hour time.Time
		var connected int
		var st signalStats
		var hist []int32
		if err := rows.Scan(&clientID, &hour, &connected, &st.Samples, &st.Min, &st.Max, &hist); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not read the signal history")
			return
		}
		st.Connected = connected
		for i := 0; i < len(hist) && i < signalBins; i++ {
			st.Hist[i] = int(hist[i])
		}
		hours = append(hours, scoreHour{ClientID: clientID, Hour: hour, Connected: connected, Median: st.median()})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the signal history")
		return
	}

	eventRows, err := a.db.Query(r.Context(), `SELECT encode(client_key,'hex'), kind,
			COALESCE(from_device_id::text,''), COALESCE(to_device_id::text,''), at
		FROM wifi_client_events WHERE at >= $1 AND at < $2 ORDER BY at`, from, until.Add(5*time.Minute))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the roaming history")
		return
	}
	var events []scoreEvent
	for eventRows.Next() {
		var e scoreEvent
		if err := eventRows.Scan(&e.ClientID, &e.Kind, &e.From, &e.To, &e.At); err != nil {
			eventRows.Close()
			writeError(w, http.StatusInternalServerError, "could not read the roaming history")
			return
		}
		events = append(events, e)
	}
	eventRows.Close()
	if err := eventRows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the roaming history")
		return
	}

	writeJSON(w, http.StatusOK, buildDailyScores(hours, events, from, scoreDay(now)))
}

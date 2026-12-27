package main

import (
	"log"
	"net/http"
	"sort"
	"strconv"
	"time"
)

// Pillar 11 S3a (docs/guided-care.md): a read-only whole-home Wi-Fi score, one row per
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

// QS1 (docs/guided-care.md "QS. Wi-Fi quality score on Home"): weights of the four parts in
// the overall quality number. They live here, in one file, so no reader or browser invents
// its own. Speed and retries have no stored input until QS2, so they are left out of the mean
// and the day is marked partial. The good/fair/poor word uses provisional cut-offs (scoreGoodAt).
const (
	scoreWeightCoverage  = 40
	scoreWeightStability = 40
	scoreWeightSpeed     = 10
	scoreWeightRetries   = 10
)

// QS2 (docs/guided-care.md): the speed and retries parts come from `iw station dump`. A link
// rate at or above scoreSpeedFullMbps scores 100, at or below scoreSpeedZeroMbps scores 0. A
// retry-and-fail share at or above scoreRetryFullPct scores 0, at 0% scores 100.
const (
	scoreSpeedFullMbps = 400.0
	scoreSpeedZeroMbps = 10.0
	scoreRetryFullPct  = 20.0
)

// Provisional cut-offs for the word (owner decision 2026-12-02): quality at or above
// scoreGoodAt is good, at or above scoreFairAt is fair, else poor. Revisit after the D4 week
// of real rows. This is the only place the numbers live.
const (
	scoreGoodAt = 80.0
	scoreFairAt = 60.0
)

func scoreWord(quality float64) string {
	switch {
	case quality >= scoreGoodAt:
		return "good"
	case quality >= scoreFairAt:
		return "fair"
	}
	return "poor"
}

func scoreSpeed(rateMbps float64) float64 {
	if rateMbps <= scoreSpeedZeroMbps {
		return 0
	}
	if rateMbps >= scoreSpeedFullMbps {
		return 100
	}
	return (rateMbps - scoreSpeedZeroMbps) / (scoreSpeedFullMbps - scoreSpeedZeroMbps) * 100
}

func scoreRetries(retryPct float64) float64 {
	if retryPct <= 0 {
		return 100
	}
	if retryPct >= scoreRetryFullPct {
		return 0
	}
	return 100 - retryPct/scoreRetryFullPct*100
}

type dayScore struct {
	Day            time.Time `json:"day"`
	ClientHours    float64   `json:"client_hours"`
	BadHoursPct    float64   `json:"bad_hours_pct"`
	PingPongPer100 float64   `json:"ping_pong_per_100"`
	DropsPer100    float64   `json:"drops_per_100"`
	Score          float64   `json:"score"`
	Enough         bool      `json:"enough"`
	// Quality is the weighted mean of the parts that have data, 0-100, higher is better.
	// The parts are omitted when the stored data cannot measure them.
	Coverage  *float64 `json:"coverage,omitempty"`
	Stability *float64 `json:"stability,omitempty"`
	Speed     *float64 `json:"speed,omitempty"`
	Retries   *float64 `json:"retries,omitempty"`
	Quality   float64  `json:"quality"`
	// Partial is true when any part has no data. Speed and retries need the QS2 client poll and
	// a device with `iw`; without them the card says "based on coverage and stability".
	Partial bool `json:"partial"`
	// Weakest names the lowest part and Cause says it in plain words, using the same cause
	// words as the client quality word. Both are empty when every measured part is 100.
	Weakest string `json:"weakest,omitempty"`
	Cause   string `json:"cause,omitempty"`
	// Word is good, fair or poor from the provisional cut-offs below. Empty when the day has
	// no measured part. The browser shows this word and never derives its own.
	Word string `json:"word,omitempty"`
}

// scorePart is one input to the weighted mean. HasData is false when the stored rows say
// nothing about it, so it is left out instead of being counted as zero.
type scorePart struct {
	Name    string
	Score   float64
	Weight  int
	HasData bool
}

// scoreOverall combines the parts that have data. The weakest part and its plain cause are
// reported only when that part is below 100, so a perfect day has no invented problem.
func scoreOverall(parts []scorePart, dropsPer100, pingPongPer100 float64) (quality float64, partial bool, weakest, cause string) {
	sum, weight, lowest := 0.0, 0, 101.0
	for _, p := range parts {
		if !p.HasData {
			partial = true
			continue
		}
		sum += p.Score * float64(p.Weight)
		weight += p.Weight
		if p.Score < lowest {
			lowest, weakest = p.Score, p.Name
		}
	}
	if weight == 0 {
		return 0, true, "", ""
	}
	quality = scoreRound(sum / float64(weight))
	if lowest >= 100 {
		return quality, partial, "", ""
	}
	switch weakest {
	case "coverage":
		cause = "Some devices had weak signal for hours."
	case "stability":
		if dropsPer100 >= pingPongPer100 {
			cause = "Some devices dropped and reconnected often."
		} else {
			cause = "Some devices moved back and forth between access points."
		}
	case "speed":
		cause = "Some devices connected at a low link rate."
	case "retries":
		cause = "Some devices had to resend many frames."
	}
	return quality, partial, weakest, cause
}

type scoreHour struct {
	ClientID  string
	Hour      time.Time
	Connected int
	Median    float64
	// QS2: the latest `iw station dump` sample in this client-hour. Nil when the device has no
	// `iw` or the field was absent, so the part is left out instead of counted as zero.
	LinkRateMbps *int
	TxPackets    *int64
	TxRetries    *int64
	TxFailed     *int64
}

type scoreEvent struct {
	ClientID string
	Kind     string
	From     string
	To       string
	At       time.Time
	NoRoam   bool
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
// table-tested. Days from `from` to `to` (UTC) are always present, even when empty. types maps
// a client ID to its guessed device type; mobile devices are left out of the ping-pong count.
func buildDailyScores(hours []scoreHour, events []scoreEvent, from, to time.Time, types map[string]string) []dayScore {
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
		cur, ok := best[key]
		if !ok {
			best[key] = h
			continue
		}
		// Keep the station sample even when another AP's row has more connected samples.
		if h.LinkRateMbps == nil && h.TxPackets == nil {
			h.LinkRateMbps, h.TxPackets, h.TxRetries, h.TxFailed = cur.LinkRateMbps, cur.TxPackets, cur.TxRetries, cur.TxFailed
		}
		if h.Connected > cur.Connected {
			best[key] = h
		} else if cur.LinkRateMbps == nil && cur.TxPackets == nil {
			cur.LinkRateMbps, cur.TxPackets, cur.TxRetries, cur.TxFailed = h.LinkRateMbps, h.TxPackets, h.TxRetries, h.TxFailed
			best[key] = cur
		}
	}

	byDay := map[time.Time]*dayScore{}
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		byDay[day] = &dayScore{Day: day}
	}
	// QS2: one station sample per client per day, the latest hour. The counters are cumulative
	// since association, so summing hours would count the same frames again.
	latestStation := map[time.Time]map[string]scoreHour{}
	for _, h := range best {
		if h.LinkRateMbps == nil && h.TxPackets == nil {
			continue
		}
		day := scoreDay(h.Hour)
		if _, ok := byDay[day]; !ok {
			continue
		}
		m := latestStation[day]
		if m == nil {
			m = map[string]scoreHour{}
			latestStation[day] = m
		}
		if cur, ok := m[h.ClientID]; !ok || h.Hour.After(cur.Hour) {
			m[h.ClientID] = h
		}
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
	for client, list := range byClient {
		sort.SliceStable(list, func(i, j int) bool { return list[i].At.Before(list[j].At) })
		if !isMobileClientType(types[client]) {
			var roams []advisorRoam
			for _, e := range list {
				if e.Kind == "roam" && e.From != "" && e.To != "" && !e.NoRoam {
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
			coverage := scoreRound(100 - d.BadHoursPct)
			stability := scoreRound(100 - d.DropsPer100 - d.PingPongPer100)
			if stability < 0 {
				stability = 0
			}
			d.Coverage, d.Stability = &coverage, &stability
			var rateSum float64
			var rateN int
			var packets, retries, failed int64
			for _, h := range latestStation[day] {
				if h.LinkRateMbps != nil {
					rateSum += float64(*h.LinkRateMbps)
					rateN++
				}
				if h.TxPackets != nil {
					packets += *h.TxPackets
					if h.TxRetries != nil {
						retries += *h.TxRetries
					}
					if h.TxFailed != nil {
						failed += *h.TxFailed
					}
				}
			}
			speedPart := scorePart{Name: "speed", Weight: scoreWeightSpeed}
			if rateN > 0 {
				v := scoreRound(scoreSpeed(rateSum / float64(rateN)))
				d.Speed, speedPart.Score, speedPart.HasData = &v, v, true
			}
			retriesPart := scorePart{Name: "retries", Weight: scoreWeightRetries}
			if packets > 0 {
				v := scoreRound(scoreRetries(float64(retries+failed) / float64(packets) * 100))
				d.Retries, retriesPart.Score, retriesPart.HasData = &v, v, true
			}
			d.Quality, d.Partial, d.Weakest, d.Cause = scoreOverall([]scorePart{
				{Name: "coverage", Score: coverage, Weight: scoreWeightCoverage, HasData: true},
				{Name: "stability", Score: stability, Weight: scoreWeightStability, HasData: true},
				speedPart,
				retriesPart,
			}, d.DropsPer100, d.PingPongPer100)
			if d.Coverage != nil || d.Stability != nil || d.Speed != nil || d.Retries != nil {
				d.Word = scoreWord(d.Quality)
			}
		} else {
			d.Partial = true
		}
		d.Enough = d.ClientHours >= scoreEnoughHours
		out = append(out, *d)
	}
	return out
}

// wifiScore serves GET /api/wifi/score?days=14. Admin and operator: it names no client and
// returns aggregate numbers only. Nothing is written.
func (a *app) wifiScore(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "wifi_score") {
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
			samples, min_dbm, max_dbm, histogram, link_rate_mbps, tx_packets, tx_retries, tx_failed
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
		var linkRate *int
		var txPackets, txRetries, txFailed *int64
		if err := rows.Scan(&clientID, &hour, &connected, &st.Samples, &st.Min, &st.Max, &hist,
			&linkRate, &txPackets, &txRetries, &txFailed); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not read the signal history")
			return
		}
		st.Connected = connected
		for i := 0; i < len(hist) && i < signalBins; i++ {
			st.Hist[i] = int(hist[i])
		}
		hours = append(hours, scoreHour{ClientID: clientID, Hour: hour, Connected: connected, Median: st.median(),
			LinkRateMbps: linkRate, TxPackets: txPackets, TxRetries: txRetries, TxFailed: txFailed})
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
	skip, err := a.loadRoamSkip(r.Context(), from)
	if err != nil {
		eventRows.Close()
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
		e.NoRoam = skip.event(e.ClientID, e.At)
		events = append(events, e)
	}
	eventRows.Close()
	if err := eventRows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the roaming history")
		return
	}

	types := map[string]string{}
	trows, err := a.db.Query(r.Context(), `SELECT encode(client_key,'hex'), COALESCE(NULLIF(label,''),dhcp_name) FROM wifi_clients`)
	if err != nil {
		log.Printf("wifi score: could not read client types")
	} else {
		for trows.Next() {
			var id, label string
			if trows.Scan(&id, &label) == nil {
				types[id] = classifyClientType(label)
			}
		}
		if err := trows.Err(); err != nil {
			log.Printf("wifi score: could not read client types")
		}
		trows.Close()
	}
	writeJSON(w, http.StatusOK, buildDailyScores(hours, events, from, scoreDay(now), types))
}

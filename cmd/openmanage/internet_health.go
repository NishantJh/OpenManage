package main

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Internet health history (docs/dev/design/internet-health.md). Once a minute each router sends
// four small pings to its gateway, 1.1.1.1 and 9.9.9.9 (about 12 packets a minute in total).
// Loss, average delay and jitter go to internet_health_samples, kept 7 days. Speed is never
// measured here: the chart reads the speed tests that SQM already stores. Nothing comes from the
// browser, and the sampler skips a router while a night tune run is using the line.

const (
	internetHealthEvery   = time.Minute
	internetHealthTimeout = 30 * time.Second
	internetHealthKeep    = 7 * 24 * time.Hour
	internetHealthPings   = 4
)

// netGatewayShell sets $gw to the first default gateway. A PPPoE or other point-to-point WAN has
// no "via" address (route -n shows 0.0.0.0), so the peer address of the default route's device
// is used instead. It stays empty when the device has no default route.
const netGatewayShell = `gw=$(route -n 2>/dev/null | awk '$1=="0.0.0.0" && $2!="0.0.0.0"{print $2; exit}'); ` +
	`[ -n "$gw" ] || gw=$(ip -4 route show default 2>/dev/null | awk '{for(i=1;i<NF;i++) if($i=="via"){print $(i+1); exit}}'); ` +
	`[ -n "$gw" ] || { d=$(route -n 2>/dev/null | awk '$1=="0.0.0.0"{print $8; exit}'); ` +
	`[ -n "$d" ] && gw=$(ip -4 addr show dev "$d" 2>/dev/null | awk '/ peer /{sub("/.*","",$4); print $4; exit}'); }; `

// A fixed read: the gateway comes from the routing table, the public hosts are constants.
var internetHealthOperation = netOperation("health_internet_sample", "Sample internet health", internetHealthTimeout,
	netGatewayShell+
		`for t in gateway 1.1.1.1 9.9.9.9; do a=$t; [ "$t" = gateway ] && a=$gw; `+
		`[ -n "$a" ] && [ "$a" != 0.0.0.0 ] || continue; echo "@@t $t"; `+
		`ping -c 4 -W 2 "$a" 2>&1 | grep -E 'time=|packet loss'; done; true`)

type internetSample struct {
	Target string
	Loss   int
	AvgMs  *float64
	Jitter *float64
}

var netTimeRe = regexp.MustCompile(`time=([0-9.]+) ?ms`)

// parseInternetSamples reads the sampler output. Jitter is the mean gap between neighbouring
// replies, so it needs two replies.
func parseInternetSamples(out string) []internetSample {
	var res []internetSample
	var cur *internetSample
	var times []float64
	flush := func() {
		if cur == nil {
			return
		}
		if len(times) > 0 {
			sum := 0.0
			for _, t := range times {
				sum += t
			}
			avg := sum / float64(len(times))
			cur.AvgMs = &avg
		}
		if len(times) > 1 {
			gap := 0.0
			for i := 1; i < len(times); i++ {
				gap += math.Abs(times[i] - times[i-1])
			}
			j := gap / float64(len(times)-1)
			cur.Jitter = &j
		}
		res = append(res, *cur)
		cur, times = nil, nil
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "@@t" {
			flush()
			if len(res) >= 3 {
				return res
			}
			cur = &internetSample{Target: f[1], Loss: 100}
			continue
		}
		if cur == nil {
			continue
		}
		if m := netLossRe.FindStringSubmatch(line); m != nil {
			if v, err := strconv.Atoi(m[1]); err == nil && v >= 0 && v <= 100 {
				cur.Loss = v
			}
		} else if m := netTimeRe.FindStringSubmatch(line); m != nil {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil && v >= 0 && v < 60000 {
				times = append(times, v)
			}
		}
	}
	flush()
	return res
}

func (a *app) internetHealthEnabled(ctx context.Context) bool {
	var on bool
	if err := a.db.QueryRow(ctx, `SELECT enabled FROM internet_health_settings WHERE id=TRUE`).Scan(&on); err != nil {
		return true
	}
	return on
}

func (a *app) internetHealthLoop(ctx context.Context) {
	t := time.NewTicker(internetHealthEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if !a.internetHealthEnabled(ctx) {
				continue
			}
			ids, err := a.internetHealthRouters(ctx)
			if err != nil {
				continue
			}
			runBounded(ctx, ids, a.sampleInternetHealth)
		}
	}
}

// internetHealthRouters lists routers that are online. Access points are not sampled: only the
// router carries the line to the internet.
func (a *app) internetHealthRouters(ctx context.Context) ([]string, error) {
	rows, err := a.db.Query(ctx, `SELECT id::text FROM devices WHERE role='router' AND status IN ('online','degraded') ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (a *app) sampleInternetHealth(parent context.Context, deviceID string) {
	if _, busy := sqmNightActive.Load(deviceID); busy {
		return
	}
	ctx, cancel := context.WithTimeout(parent, internetHealthTimeout+10*time.Second)
	defer cancel()
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return
	}
	session, err := openPooledDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		return
	}
	defer session.Close()
	res := session.run(internetHealthOperation)
	if res.Status != "ok" {
		return
	}
	now := time.Now().UTC().Truncate(time.Second)
	for _, s := range parseInternetSamples(res.Output) {
		if _, err := a.db.Exec(ctx, `INSERT INTO internet_health_samples(device_id,ts,target,loss_pct,avg_ms,jitter_ms)
			VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, deviceID, now, s.Target, s.Loss, s.AvgMs, s.Jitter); err != nil {
			log.Printf("internet health sample not stored")
			return
		}
	}
}

func (a *app) pruneInternetHealth(ctx context.Context) {
	_, _ = a.db.Exec(ctx, `DELETE FROM internet_health_samples WHERE ts < $1`, time.Now().Add(-internetHealthKeep))
}

type internetPoint struct {
	T      int64    `json:"t"`
	Loss   float64  `json:"loss"`
	Ms     *float64 `json:"ms"`
	Jitter *float64 `json:"jitter"`
	Lo     *float64 `json:"lo"`
	Hi     *float64 `json:"hi"`
}

type internetSeries struct {
	Target string          `json:"target"`
	Points []internetPoint `json:"points"`
}

type internetSpeedPoint struct {
	T        int64   `json:"t"`
	Down     float64 `json:"down_mbps"`
	Up       float64 `json:"up_mbps"`
	IdleMs   int     `json:"idle_ms"`
	LoadedMs int     `json:"loaded_ms"`
	Shaped   bool    `json:"shaped"`
}

var internetRanges = map[string]struct {
	Span   time.Duration
	Bucket int
}{
	"1h":  {time.Hour, 60},
	"24h": {24 * time.Hour, 300},
	"7d":  {7 * 24 * time.Hour, 1800},
}

type internetOutage struct {
	Start   int64 `json:"start"`
	End     int64 `json:"end"`
	Seconds int64 `json:"seconds"`
	Ongoing bool  `json:"ongoing"`
	// Cause is "provider_link" (the gateway lost packets too), "beyond_provider" (the gateway
	// answered) or "unknown" (no gateway readings).
	Cause string `json:"cause"`
}

type internetLossAt struct {
	T    int64
	Loss float64
}

// internetOutages joins minutes where the public hosts lost half or more of their packets.
// Readings less than 150 s apart belong to one outage; each reading counts for one minute.
// A silence with no readings (router offline) is not an outage: only measured loss is.
func internetOutages(at []internetLossAt, now int64) []internetOutage {
	out := []internetOutage{}
	var cur *internetOutage
	for _, p := range at {
		if p.Loss < 50 {
			if cur != nil {
				out = append(out, *cur)
				cur = nil
			}
			continue
		}
		if cur != nil && p.T-cur.End > 150 {
			out = append(out, *cur)
			cur = nil
		}
		if cur == nil {
			cur = &internetOutage{Start: p.T, End: p.T}
		}
		cur.End = p.T
	}
	if cur != nil {
		out = append(out, *cur)
	}
	for i := range out {
		out[i].Seconds = out[i].End - out[i].Start + 60
		out[i].Ongoing = now-out[i].End <= 150
	}
	return out
}

// internetOutageCauses sets Cause on each outage from the gateway's per-minute loss.
func internetOutageCauses(outs []internetOutage, gw []internetLossAt) {
	for i := range outs {
		o := &outs[i]
		o.Cause = "unknown"
		lost, seen := 0, 0
		for _, g := range gw {
			if g.T < o.Start-30 || g.T > o.End+30 {
				continue
			}
			seen++
			if g.Loss >= 50 {
				lost++
			}
		}
		// The main cause wins: an outage where the gateway was lost for at least half of its
		// readings is the provider line, otherwise it is beyond the provider.
		if seen == 0 {
			continue
		}
		if lost*2 >= seen {
			o.Cause = "provider_link"
		} else {
			o.Cause = "beyond_provider"
		}
	}
}

func (a *app) lossRows(ctx context.Context, deviceID string, span time.Duration, gateway bool) []internetLossAt {
	op := "<>"
	if gateway {
		op = "="
	}
	rows, err := a.db.Query(ctx, `SELECT extract(epoch FROM ts)::bigint, avg(loss_pct)::float8
		FROM internet_health_samples WHERE device_id=$1 AND ts >= $2 AND target `+op+` 'gateway'
		GROUP BY ts ORDER BY ts`, deviceID, time.Now().Add(-span))
	if err != nil {
		return nil
	}
	defer rows.Close()
	var at []internetLossAt
	for rows.Next() {
		var p internetLossAt
		if rows.Scan(&p.T, &p.Loss) == nil {
			at = append(at, p)
		}
	}
	return at
}

func (a *app) internetOutagesFor(ctx context.Context, deviceID string, span time.Duration) []internetOutage {
	outs := internetOutages(a.lossRows(ctx, deviceID, span, false), time.Now().Unix())
	internetOutageCauses(outs, a.lossRows(ctx, deviceID, span, true))
	return outs
}

// internetMinute is one minute over the public hosts.
type internetMinute struct {
	T      int64
	Loss   float64
	Ms     *float64
	Jitter *float64
}

type internetSummary struct {
	UptimePct  *float64 `json:"uptime_pct"`
	MeasuredS  int64    `json:"measured_s"`
	LossPct    *float64 `json:"loss_pct"`
	MedianMs   *float64 `json:"median_ms"`
	P95Ms      *float64 `json:"p95_ms"`
	JitterMs   *float64 `json:"jitter_ms"`
	BaselineMs *float64 `json:"baseline_ms"`
	LastAt     *int64   `json:"last_at"`
}

// percentile is percentile_cont: linear interpolation between the closest ranks. v is sorted in place.
func percentile(v []float64, q float64) *float64 {
	if len(v) == 0 {
		return nil
	}
	sort.Float64s(v)
	pos := q * float64(len(v)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	r := v[lo] + (v[hi]-v[lo])*(pos-float64(lo))
	return &r
}

// summarizeInternet reduces per-minute public readings. Uptime counts the minutes where the
// public hosts lost less than half of their packets.
func summarizeInternet(min []internetMinute, baseline *float64) internetSummary {
	s := internetSummary{BaselineMs: baseline}
	if len(min) == 0 {
		return s
	}
	up, lossSum := 0, 0.0
	var ms, jit []float64
	var last int64
	for _, m := range min {
		if m.Loss < 50 {
			up++
		}
		lossSum += m.Loss
		if m.Ms != nil {
			ms = append(ms, *m.Ms)
		}
		if m.Jitter != nil {
			jit = append(jit, *m.Jitter)
		}
		if m.T > last {
			last = m.T
		}
	}
	n := float64(len(min))
	u := float64(up) / n * 100
	l := lossSum / n
	s.UptimePct, s.LossPct, s.LastAt = &u, &l, &last
	s.MeasuredS = int64(len(min)) * 60
	s.MedianMs = percentile(ms, 0.5)
	s.P95Ms = percentile(ms, 0.95)
	s.JitterMs = percentile(jit, 0.5)
	return s
}

func (a *app) internetSummaryFor(ctx context.Context, deviceID string, span time.Duration) internetSummary {
	var baseline *float64
	_ = a.db.QueryRow(ctx, `SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY avg_ms)::float8
		FROM internet_health_samples WHERE device_id=$1 AND ts >= $2 AND target <> 'gateway' AND avg_ms IS NOT NULL`,
		deviceID, time.Now().Add(-internetHealthKeep)).Scan(&baseline)
	rows, err := a.db.Query(ctx, `SELECT extract(epoch FROM ts)::bigint, avg(loss_pct)::float8, avg(avg_ms)::float8, avg(jitter_ms)::float8
		FROM internet_health_samples WHERE device_id=$1 AND ts >= $2 AND target <> 'gateway'
		GROUP BY ts ORDER BY ts`, deviceID, time.Now().Add(-span))
	if err != nil {
		return internetSummary{BaselineMs: baseline}
	}
	defer rows.Close()
	var min []internetMinute
	for rows.Next() {
		var m internetMinute
		if rows.Scan(&m.T, &m.Loss, &m.Ms, &m.Jitter) == nil {
			min = append(min, m)
		}
	}
	return summarizeInternet(min, baseline)
}

// internetWAN is the stored network check (read only) for the facts row.
type internetWAN struct {
	Proto       string   `json:"proto,omitempty"`
	Addr        string   `json:"addr,omitempty"`
	Private     bool     `json:"private"`
	UptimeS     int64    `json:"uptime_s,omitempty"`
	IPChanges7d int      `json:"ip_changes_7d"`
	IPChangeAt  []int64  `json:"ip_change_at"`
	Gateway     string   `json:"gateway,omitempty"`
	GatewayMs   *float64 `json:"gateway_ms"`
	DNSMs       *int     `json:"dns_ms"`
	CheckedAt   int64    `json:"checked_at"`
}

// internetWANFrom maps the stored fields. It returns nil when the record holds no usable check.
func internetWANFrom(f map[string]string) *internetWAN {
	var h healthNet
	if f == nil || json.Unmarshal([]byte(f["result"]), &h) != nil || h.CheckedAt.IsZero() {
		return nil
	}
	w := &internetWAN{Proto: h.WANProto, Addr: h.WANAddr, Private: h.WANPrivate, UptimeS: h.WANUptimeS,
		IPChanges7d: h.IPChanges, IPChangeAt: []int64{}, Gateway: h.Gateway, CheckedAt: h.CheckedAt.Unix()}
	if h.GatewayPng.Sent {
		w.GatewayMs = h.GatewayPng.AvgMs
	}
	if len(h.DNS) > 0 && h.DNS[0].OK {
		ms := h.DNS[0].Ms
		w.DNSMs = &ms
	}
	w.IPChangeAt = append(w.IPChangeAt, parseTimes(f["ip_change_times"])...)
	if w.Proto == "" && w.Addr == "" && w.Gateway == "" {
		return nil
	}
	return w
}

func (a *app) internetWANFor(ctx context.Context, deviceID string) *internetWAN {
	f, err := a.loadNetRecord(ctx, deviceID)
	if err != nil {
		return nil
	}
	return internetWANFrom(f)
}

func (a *app) getInternetHealth(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_internet_health") {
		return
	}
	rng, ok := internetRanges[r.URL.Query().Get("range")]
	if !ok {
		rng = internetRanges["24h"]
	}
	ctx := r.Context()
	deviceID := strings.ToLower(r.URL.Query().Get("device"))
	var name string
	var err error
	if deviceID == "" {
		err = a.db.QueryRow(ctx, `SELECT id::text,name FROM devices WHERE role='router'
			ORDER BY (status IN ('online','degraded')) DESC, created_at, id LIMIT 1`).Scan(&deviceID, &name)
	} else if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	} else {
		err = a.db.QueryRow(ctx, `SELECT name FROM devices WHERE id=$1 AND role='router'`, deviceID).Scan(&name)
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": a.internetHealthEnabled(ctx), "device": nil, "series": []internetSeries{}, "speed": []internetSpeedPoint{}, "outages": []internetOutage{}})
		return
	}
	rows, err := a.db.Query(ctx, `SELECT target,
		extract(epoch FROM date_bin(make_interval(secs => $3), ts, TIMESTAMPTZ '2000-01-01'))::bigint,
		avg(loss_pct)::float8, avg(avg_ms)::float8, avg(jitter_ms)::float8,
		min(avg_ms)::float8, max(avg_ms)::float8
		FROM internet_health_samples WHERE device_id=$1 AND ts >= $2
		GROUP BY 1,2 ORDER BY 1,2`, deviceID, time.Now().Add(-rng.Span), rng.Bucket)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read internet health")
		return
	}
	defer rows.Close()
	order := []string{"gateway", "1.1.1.1", "9.9.9.9"}
	by := map[string]*internetSeries{}
	for _, t := range order {
		by[t] = &internetSeries{Target: t, Points: []internetPoint{}}
	}
	for rows.Next() {
		var t string
		var p internetPoint
		if err := rows.Scan(&t, &p.T, &p.Loss, &p.Ms, &p.Jitter, &p.Lo, &p.Hi); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read internet health")
			return
		}
		if s := by[t]; s != nil {
			s.Points = append(s.Points, p)
		}
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read internet health")
		return
	}
	series := []internetSeries{}
	for _, t := range order {
		if len(by[t].Points) > 0 {
			series = append(series, *by[t])
		}
	}
	speed := []internetSpeedPoint{}
	recent := []internetSpeedPoint{}
	if hist, err := a.loadSpeedHistory(ctx, deviceID); err == nil {
		cut := time.Now().Add(-rng.Span)
		for _, h := range hist {
			p := internetSpeedPoint{T: h.TestedAt.Unix(), Down: h.DownMbps, Up: h.UpMbps, IdleMs: h.IdleMs, LoadedMs: h.LoadedMs, Shaped: h.Shaped}
			if h.TestedAt.After(cut) {
				speed = append(speed, p)
			}
			recent = append(recent, p)
		}
		if len(recent) > 5 {
			recent = recent[len(recent)-5:]
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": a.internetHealthEnabled(ctx), "device": map[string]string{"id": deviceID, "name": name},
		"range": r.URL.Query().Get("range"), "bucket_s": rng.Bucket, "series": series, "speed": speed, "speed_recent": recent,
		"outages": a.internetOutagesFor(ctx, deviceID, rng.Span),
		"summary": a.internetSummaryFor(ctx, deviceID, rng.Span),
		"wan":     a.internetWANFor(ctx, deviceID),
	})
}

func (a *app) putInternetHealth(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_internet_health") {
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil || in.Enabled == nil {
		writeError(w, http.StatusBadRequest, "enabled must be true or false")
		return
	}
	if _, err := a.db.Exec(r.Context(), `UPDATE internet_health_settings SET enabled=$1, updated_at=NOW() WHERE id=TRUE`, *in.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the setting")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": *in.Enabled})
}

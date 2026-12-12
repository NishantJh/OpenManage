package main

import (
	"context"
	"math"
	"net/http"
	"sort"
	"sync"
	"time"
)

type clientSignalPoint struct {
	Hour         time.Time `json:"hour"`
	MedianDBM    *int      `json:"median_dbm"`
	MinDBM       *int      `json:"min_dbm"`
	MaxDBM       *int      `json:"max_dbm"`
	LinkRateMbps *int      `json:"link_rate_mbps"`
	RetryPct     *float64  `json:"retry_pct"`
	Samples      int       `json:"samples"`
}

type clientSignalResponse struct {
	ClientID string              `json:"client_id"`
	Range    string              `json:"range"`
	Points   []clientSignalPoint `json:"points"`
}

type rawSignalHourRow struct {
	Hour         time.Time
	Samples      int
	MinDBM       int
	MaxDBM       int
	Hist         []int32
	LinkRateMbps *int
	TxPackets    *int64
	TxRetries    *int64
}

type clientSignalCacheEntry struct {
	at  time.Time
	res clientSignalResponse
}

var clientSignalCache = struct {
	sync.Mutex
	items map[string]clientSignalCacheEntry
}{items: map[string]clientSignalCacheEntry{}}

const (
	clientSignalCacheTTL = 60 * time.Second
	clientSignalMaxRows  = 168
	clientSignalCacheMax = 256
)

// buildClientSignalPoints merges per-AP hourly rows for the same hour into at most 168 hourly
// points, deriving median dBm from the stored 61-bucket histogram and retry % from cumulative
// station counters. Missing values stay nil (JSON null), never 0.
func buildClientSignalPoints(rows []rawSignalHourRow) []clientSignalPoint {
	type bucket struct {
		stats     signalStats
		rateSum   int64
		rateCount int64
		txPackets int64
		txRetries int64
		hasTx     bool
	}
	byHour := map[time.Time]*bucket{}
	for _, r := range rows {
		if r.Samples <= 0 {
			continue
		}
		h := r.Hour.UTC().Truncate(time.Hour)
		b, ok := byHour[h]
		if !ok {
			b = &bucket{}
			b.stats.Min = r.MinDBM
			b.stats.Max = r.MaxDBM
			byHour[h] = b
		} else {
			if r.MinDBM < b.stats.Min {
				b.stats.Min = r.MinDBM
			}
			if r.MaxDBM > b.stats.Max {
				b.stats.Max = r.MaxDBM
			}
		}
		b.stats.Samples += r.Samples
		for i := 0; i < len(r.Hist) && i < signalBins; i++ {
			b.stats.Hist[i] += int(r.Hist[i])
		}
		if r.LinkRateMbps != nil && *r.LinkRateMbps > 0 {
			b.rateSum += int64(*r.LinkRateMbps)
			b.rateCount++
		}
		if r.TxPackets != nil && *r.TxPackets > 0 && r.TxRetries != nil && *r.TxRetries >= 0 {
			b.txPackets += *r.TxPackets
			b.txRetries += *r.TxRetries
			b.hasTx = true
		}
	}
	hours := make([]time.Time, 0, len(byHour))
	for h := range byHour {
		hours = append(hours, h)
	}
	sort.Slice(hours, func(i, j int) bool { return hours[i].Before(hours[j]) })
	if len(hours) > clientSignalMaxRows {
		hours = hours[len(hours)-clientSignalMaxRows:]
	}
	out := make([]clientSignalPoint, 0, len(hours))
	for _, h := range hours {
		b := byHour[h]
		med := int(math.Round(b.stats.median()))
		mn, mx := b.stats.Min, b.stats.Max
		pt := clientSignalPoint{
			Hour:      h,
			MedianDBM: &med,
			MinDBM:    &mn,
			MaxDBM:    &mx,
			Samples:   b.stats.Samples,
		}
		if b.rateCount > 0 {
			avg := int(math.Round(float64(b.rateSum) / float64(b.rateCount)))
			pt.LinkRateMbps = &avg
		}
		if b.hasTx && b.txPackets > 0 {
			pct := math.Round((float64(b.txRetries)*1000)/float64(b.txPackets)) / 10
			if pct > 100 {
				pct = 100
			}
			pt.RetryPct = &pct
		}
		out = append(out, pt)
	}
	return out
}

func (a *app) loadClientSignal(ctx context.Context, id, rangeKey string, now time.Time) (clientSignalResponse, error) {
	hours := 24
	if rangeKey == "7d" {
		hours = 168
	} else {
		rangeKey = "24h"
	}
	cacheKey := id + ":" + rangeKey
	clientSignalCache.Lock()
	if ent, ok := clientSignalCache.items[cacheKey]; ok && now.Sub(ent.at) < clientSignalCacheTTL {
		clientSignalCache.Unlock()
		return ent.res, nil
	}
	clientSignalCache.Unlock()

	from := now.UTC().Add(-time.Duration(hours) * time.Hour)
	rows, err := a.db.Query(ctx, `SELECT hour, samples, min_dbm, max_dbm, histogram,
			link_rate_mbps, tx_packets, tx_retries
		FROM wifi_signal_hourly
		WHERE client_key=decode($1,'hex') AND hour >= $2
		ORDER BY hour ASC
		LIMIT 512`, id, from)
	if err != nil {
		return clientSignalResponse{}, err
	}
	defer rows.Close()
	raw := []rawSignalHourRow{}
	for rows.Next() {
		var r rawSignalHourRow
		if err := rows.Scan(&r.Hour, &r.Samples, &r.MinDBM, &r.MaxDBM, &r.Hist,
			&r.LinkRateMbps, &r.TxPackets, &r.TxRetries); err != nil {
			return clientSignalResponse{}, err
		}
		raw = append(raw, r)
	}
	if err := rows.Err(); err != nil {
		return clientSignalResponse{}, err
	}
	res := clientSignalResponse{
		ClientID: id,
		Range:    rangeKey,
		Points:   buildClientSignalPoints(raw),
	}
	clientSignalCache.Lock()
	if len(clientSignalCache.items) >= clientSignalCacheMax {
		clientSignalCache.items = map[string]clientSignalCacheEntry{}
	}
	clientSignalCache.items[cacheKey] = clientSignalCacheEntry{at: now, res: res}
	clientSignalCache.Unlock()
	return res, nil
}

// wifiClientSignal handles GET /api/wifi-clients/{id}/signal?range=24h|7d.
// Store-only read of wifi_signal_hourly; cached 60 s and capped at 168 hourly points.
func (a *app) wifiClientSignal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !clientIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid client ID")
		return
	}
	rng := r.URL.Query().Get("range")
	if rng != "7d" {
		rng = "24h"
	}
	res, err := a.loadClientSignal(r.Context(), id, rng, time.Now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read signal history")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

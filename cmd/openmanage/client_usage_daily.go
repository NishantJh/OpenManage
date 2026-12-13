package main

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"time"
)

type clientUsageDay struct {
	Day       string `json:"day"`
	DownBytes int64  `json:"down_bytes"`
	UpBytes   int64  `json:"up_bytes"`
}

type clientUsageDailyResponse struct {
	ClientID      string           `json:"client_id"`
	Days          int              `json:"days"`
	Enabled       bool             `json:"enabled"`
	NlbwAvailable bool             `json:"nlbw_available"`
	Source        string           `json:"source"` // "nlbwmon" | "wifi" | "none"
	TodayDown     int64            `json:"today_down_bytes"`
	TodayUp       int64            `json:"today_up_bytes"`
	TotalDown     int64            `json:"total_down_bytes"`
	TotalUp       int64            `json:"total_up_bytes"`
	PeakHour      *time.Time       `json:"peak_hour"`
	PeakBytes     int64            `json:"peak_bytes"`
	Daily         []clientUsageDay `json:"daily"`
}

type rawUsageHour struct {
	Hour      time.Time
	DownBytes int64
	UpBytes   int64
}

// buildClientUsageDaily aggregates hourly usage rows into at most `days` UTC daily buckets
// (today + days-1 past days) so "7 days" always has at most 7 daily rows and totals agree
// to the byte with the daily rows.
func buildClientUsageDaily(clientID string, rows []rawUsageHour, days int, now time.Time) clientUsageDailyResponse {
	if days != 30 {
		days = 7
	}
	todayStart := now.UTC().Truncate(24 * time.Hour)
	windowStart := todayStart.AddDate(0, 0, -(days - 1))
	todayKey := todayStart.Format("2006-01-02")
	byDay := map[string]*clientUsageDay{}
	var totalDown, totalUp, todayDown, todayUp, peakBytes int64
	var peakHour *time.Time

	for _, r := range rows {
		if r.DownBytes < 0 || r.UpBytes < 0 {
			continue
		}
		h := r.Hour.UTC().Truncate(time.Hour)
		if h.Before(windowStart) {
			continue
		}
		dayKey := h.Format("2006-01-02")
		d, ok := byDay[dayKey]
		if !ok {
			d = &clientUsageDay{Day: dayKey}
			byDay[dayKey] = d
		}
		d.DownBytes += r.DownBytes
		d.UpBytes += r.UpBytes
		totalDown += r.DownBytes
		totalUp += r.UpBytes
		if dayKey == todayKey {
			todayDown += r.DownBytes
			todayUp += r.UpBytes
		}
		sum := r.DownBytes + r.UpBytes
		if sum > peakBytes {
			peakBytes = sum
			hv := h
			peakHour = &hv
		}
	}

	keys := make([]string, 0, len(byDay))
	for k := range byDay {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > days {
		keys = keys[len(keys)-days:]
	}
	daily := make([]clientUsageDay, 0, len(keys))
	for _, k := range keys {
		daily = append(daily, *byDay[k])
	}

	return clientUsageDailyResponse{
		ClientID:  clientID,
		Days:      days,
		TodayDown: todayDown,
		TodayUp:   todayUp,
		TotalDown: totalDown,
		TotalUp:   totalUp,
		PeakHour:  peakHour,
		PeakBytes: peakBytes,
		Daily:     daily,
	}
}

func (a *app) loadClientUsageDaily(ctx context.Context, id string, days int, now time.Time) (clientUsageDailyResponse, error) {
	if days != 30 {
		days = 7
	}
	var enabled bool
	if err := a.db.QueryRow(ctx, `SELECT usage_tracking_enabled FROM monitoring_settings WHERE id=TRUE`).Scan(&enabled); err != nil {
		return clientUsageDailyResponse{}, err
	}
	nlbwAvail := a.usageNlbw.any()

	const window = `hour >= (date_trunc('day', NOW() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC') - ($2::int - 1) * INTERVAL '1 day'`
	readTable := func(table string) ([]rawUsageHour, error) {
		rows, err := a.db.Query(ctx, `SELECT hour, down_bytes, up_bytes FROM `+table+`
			WHERE client_key=decode($1,'hex') AND `+window+`
			ORDER BY hour ASC LIMIT 720`, id, days)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []rawUsageHour{}
		for rows.Next() {
			var r rawUsageHour
			if err := rows.Scan(&r.Hour, &r.DownBytes, &r.UpBytes); err != nil {
				return nil, err
			}
			out = append(out, r)
		}
		return out, rows.Err()
	}

	source := "nlbwmon"
	rows, err := readTable("usage_device_hourly")
	if err != nil {
		return clientUsageDailyResponse{}, err
	}
	if len(rows) == 0 {
		wifiRows, err := readTable("usage_client_hourly")
		if err != nil {
			return clientUsageDailyResponse{}, err
		}
		if len(wifiRows) > 0 {
			rows = wifiRows
			source = "wifi"
		} else {
			source = "none"
		}
	}

	res := buildClientUsageDaily(id, rows, days, now)
	res.Enabled = enabled
	res.NlbwAvailable = nlbwAvail
	res.Source = source
	return res, nil
}

// wifiClientUsageDaily handles GET /api/wifi-clients/{id}/usage?days=7|30.
// Downsamples hourly rows to <= 30 UTC days server-side. Store-only read.
func (a *app) wifiClientUsageDaily(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_client_usage") {
		return
	}
	id := r.PathValue("id")
	if !clientIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid client ID")
		return
	}
	days := 7
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n == 30 {
			days = 30
		}
	}
	res, err := a.loadClientUsageDaily(r.Context(), id, days, time.Now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read usage history")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

package main

import (
	"context"
	"math"
	"net/http"
	"sort"
	"time"
)

const (
	clientRoamsMaxRows = 50
	clientRoamsMaxDays = 14
	clientRoamsScanCap = 500
)

type clientRoamItem struct {
	FromDeviceID   string    `json:"from_device_id,omitempty"`
	FromDeviceName string    `json:"from_device_name,omitempty"`
	ToDeviceID     string    `json:"to_device_id,omitempty"`
	ToDeviceName   string    `json:"to_device_name,omitempty"`
	SignalDBM      *int      `json:"signal_dbm"`
	Bounce         bool      `json:"bounce"`
	At             time.Time `json:"at"`
}

type clientAPTime struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Seconds    int64  `json:"seconds"`
}

type clientRoamsResponse struct {
	ClientID      string           `json:"client_id"`
	WindowDays    int              `json:"window_days"`
	Excluded      bool             `json:"excluded"`
	RoamCount     int              `json:"roam_count"`
	RoamsPerDay   float64          `json:"roams_per_day"`
	PingPongCount int              `json:"ping_pong_count"`
	Drops         int              `json:"drops"`
	TimeOnAP      []clientAPTime   `json:"time_on_ap"`
	Roams         []clientRoamItem `json:"roams"`
}

type rawRoamEvent struct {
	Kind      string
	FromID    string
	FromName  string
	ToID      string
	ToName    string
	SignalDBM *int
	At        time.Time
	NoRoam    bool
}

// roamingRoams are the moves that count for bounce findings.
func roamingRoams(clientID string, sorted []rawRoamEvent) []advisorRoam {
	out := []advisorRoam{}
	for _, e := range sorted {
		if e.Kind == "roam" && e.FromID != "" && e.ToID != "" && !e.NoRoam {
			out = append(out, advisorRoam{ClientID: clientID, From: e.FromID, To: e.ToID, At: e.At})
		}
	}
	return out
}

// buildClientRoamsSummary computes bounce flags, roams/day, ping-pong count (reusing
// learnedBounces), drop count (reusing countDrops), and per-AP dwell time from chronologically
// sorted wifi_client_events. Returns at most 50 newest roams. Mobile devices (phones, tablets
// and laptops) roam naturally, so they get no bounce flags or ping-pong count.
func buildClientRoamsSummary(clientID string, events []rawRoamEvent, windowDays int, now time.Time, clientType string) clientRoamsResponse {
	if windowDays <= 0 {
		windowDays = 7
	}
	if windowDays > clientRoamsMaxDays {
		windowDays = clientRoamsMaxDays
	}
	sorted := append([]rawRoamEvent(nil), events...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At.Before(sorted[j].At) })

	diagEvents := make([]diagEvent, 0, len(sorted))
	roamIdxs := []int{}
	advisorRoams := []advisorRoam{}
	names := map[string]string{}
	for idx, e := range sorted {
		if e.FromID != "" && e.FromName != "" {
			names[e.FromID] = e.FromName
		}
		if e.ToID != "" && e.ToName != "" {
			names[e.ToID] = e.ToName
		}
		diagEvents = append(diagEvents, diagEvent{Kind: e.Kind, From: e.FromID, To: e.ToID, At: e.At})
		if e.Kind == "roam" && e.FromID != "" && e.ToID != "" {
			roamIdxs = append(roamIdxs, idx)
			advisorRoams = append(advisorRoams, advisorRoam{
				ClientID: clientID,
				From:     e.FromID,
				To:       e.ToID,
				At:       e.At,
			})
		}
	}

	// Mark individual bounce roams using the same A->B->A within advisorPingPongWindow rule.
	// Mobile devices are left alone: moving between access points is normal for them.
	bounceAt := map[int]bool{}
	if !isMobileClientType(clientType) {
		for i := 1; i < len(advisorRoams); i++ {
			p, c := advisorRoams[i-1], advisorRoams[i]
			if p.To == c.From && p.From == c.To && c.At.Sub(p.At) <= advisorPingPongWindow && !sorted[roamIdxs[i]].NoRoam {
				bounceAt[roamIdxs[i]] = true
			}
		}
	}

	// Derive time spent on each AP from connect/roam/disconnect intervals within the window.
	dwell := map[string]int64{}
	var curAP string
	var curSince time.Time
	for _, e := range sorted {
		if curAP != "" && e.At.After(curSince) {
			dwell[curAP] += int64(e.At.Sub(curSince).Seconds())
		}
		switch e.Kind {
		case "connect", "roam":
			curAP = e.ToID
			curSince = e.At
		case "disconnect":
			curAP = ""
		}
	}
	if curAP != "" && now.After(curSince) {
		dwell[curAP] += int64(now.Sub(curSince).Seconds())
	}

	timeOnAP := make([]clientAPTime, 0, len(dwell))
	for id, sec := range dwell {
		if sec <= 0 {
			continue
		}
		name := names[id]
		if name == "" {
			name = id
		}
		timeOnAP = append(timeOnAP, clientAPTime{DeviceID: id, DeviceName: name, Seconds: sec})
	}
	sort.Slice(timeOnAP, func(i, j int) bool {
		if timeOnAP[i].Seconds != timeOnAP[j].Seconds {
			return timeOnAP[i].Seconds > timeOnAP[j].Seconds
		}
		return timeOnAP[i].DeviceName < timeOnAP[j].DeviceName
	})

	// Newest 50 roams first.
	roams := make([]clientRoamItem, 0, min(len(roamIdxs), clientRoamsMaxRows))
	for i := len(roamIdxs) - 1; i >= 0 && len(roams) < clientRoamsMaxRows; i-- {
		idx := roamIdxs[i]
		e := sorted[idx]
		roams = append(roams, clientRoamItem{
			FromDeviceID:   e.FromID,
			FromDeviceName: e.FromName,
			ToDeviceID:     e.ToID,
			ToDeviceName:   e.ToName,
			SignalDBM:      e.SignalDBM,
			Bounce:         bounceAt[idx],
			At:             e.At,
		})
	}

	since := now.Add(-time.Duration(windowDays) * 24 * time.Hour)
	roamsPerDay := math.Round((float64(len(advisorRoams))/float64(windowDays))*10) / 10
	return clientRoamsResponse{
		ClientID:      clientID,
		WindowDays:    windowDays,
		RoamCount:     len(advisorRoams),
		RoamsPerDay:   roamsPerDay,
		PingPongCount: learnedBounces(roamingRoams(clientID, sorted), map[string]string{clientID: clientType}),
		Drops:         countDrops(diagEvents, since),
		TimeOnAP:      timeOnAP,
		Roams:         roams,
	}
}

func (a *app) loadClientRoams(ctx context.Context, id string, now time.Time) (clientRoamsResponse, error) {
	days := 7
	var configuredDays int
	if err := a.db.QueryRow(ctx, `SELECT roam_history_days FROM monitoring_settings WHERE id=TRUE`).Scan(&configuredDays); err == nil && configuredDays > 0 {
		days = configuredDays
	}
	if days > clientRoamsMaxDays {
		days = clientRoamsMaxDays
	}
	var label string
	_ = a.db.QueryRow(ctx, `SELECT COALESCE(NULLIF(label,''), dhcp_name) FROM wifi_clients WHERE client_key=decode($1,'hex')`, id).Scan(&label)

	from := now.UTC().Add(-time.Duration(days) * 24 * time.Hour)
	skip, err := a.loadRoamSkip(ctx, from)
	if err != nil {
		return clientRoamsResponse{}, err
	}
	rows, err := a.db.Query(ctx, `SELECT e.kind,
			COALESCE(e.from_device_id::text,''), COALESCE(fd.name,''),
			COALESCE(e.to_device_id::text,''), COALESCE(td.name,''),
			e.signal_dbm, e.at
		FROM wifi_client_events e
		LEFT JOIN devices fd ON fd.id = e.from_device_id
		LEFT JOIN devices td ON td.id = e.to_device_id
		WHERE e.client_key=decode($1,'hex') AND e.at >= $2
		ORDER BY e.at DESC
		LIMIT $3`, id, from, clientRoamsScanCap)
	if err != nil {
		return clientRoamsResponse{}, err
	}
	defer rows.Close()
	events := []rawRoamEvent{}
	for rows.Next() {
		var e rawRoamEvent
		if err := rows.Scan(&e.Kind, &e.FromID, &e.FromName, &e.ToID, &e.ToName, &e.SignalDBM, &e.At); err != nil {
			return clientRoamsResponse{}, err
		}
		e.NoRoam = skip.event(id, e.At)
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return clientRoamsResponse{}, err
	}
	res := buildClientRoamsSummary(id, events, days, now, classifyClientType(label))
	res.Excluded = skip.client(id)
	return res, nil
}

// wifiClientRoams handles GET /api/wifi-clients/{id}/roams.
// Bounded store-only read (<= 50 newest roams, range <= roam_history_days, capped at 14 d).
func (a *app) wifiClientRoams(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !clientIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid client ID")
		return
	}
	res, err := a.loadClientRoams(r.Context(), id, time.Now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read roam history")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

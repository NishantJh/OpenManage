package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// OB5 SQM tuner (docs/one-button-setup.md 7.4), same gate as OB4. It reads the stored
// speed-test history and tc counters, suggests one bounded rate change, and in Auto mode
// applies it through the normal settings batch. Auto is off by default, never runs while
// the device is busy, and never runs on a metered line.

const (
	sqmTunerAsk  = "ask"
	sqmTunerAuto = "auto"

	sqmTunerMinRatio    = 0.50
	sqmTunerMaxRatio    = 0.95
	sqmTunerRaiseRatio  = 1.10
	sqmTunerLowerStep   = 0.95
	sqmTunerLatencyRise = 30
	sqmTunerIdleFor     = 5 * time.Minute
	sqmTunerMinGap      = 6 * time.Hour
)

type sqmTunerSettings struct {
	Mode           string    `json:"mode"`
	ScheduledTests bool      `json:"scheduled_tests"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type sqmTunerSuggestion struct {
	Action          string `json:"action"` // raise, lower, or empty
	CurrentKbps     int    `json:"current_kbps"`
	RecommendedKbps int    `json:"recommended_kbps"`
	MinKbps         int    `json:"min_kbps"`
	MaxKbps         int    `json:"max_kbps"`
	Reason          string `json:"reason"`
	Bounds          string `json:"bounds"`
}

// buildSQMTunerSuggestion applies the tuner rules. Lowering wins over raising when both
// fire, because lag is the problem the tuner exists to fix. The result is always inside
// 50-95% of the best measured speed.
func buildSQMTunerSuggestion(history []speedTestResult, stats tcStats, currentKbps, bestKbps int) sqmTunerSuggestion {
	out := sqmTunerSuggestion{CurrentKbps: currentKbps}
	if bestKbps <= 0 {
		out.Reason = "Run a speed test first: the tuner needs a measured speed."
		return out
	}
	out.MinKbps = int(float64(bestKbps) * sqmTunerMinRatio)
	out.MaxKbps = int(float64(bestKbps) * sqmTunerMaxRatio)
	out.Bounds = "Between 50% and 95% of the best measured speed."
	if currentKbps <= 0 {
		out.Reason = "SQM is not set up yet; use the offer first."
		return out
	}
	// Lowering: two loaded tests at least 30 ms over idle, or drops with overlimits.
	lagging := 0
	for _, s := range history {
		if s.LoadedMs > 0 && s.IdleMs > 0 && s.LoadedMs-s.IdleMs >= sqmTunerLatencyRise {
			lagging++
		}
	}
	if lagging >= 2 || (stats.Dropped > 0 && stats.Overlimits > 0) {
		next := int(float64(currentKbps) * sqmTunerLowerStep)
		if next < out.MinKbps {
			next = out.MinKbps
		}
		if next < currentKbps {
			out.Action, out.RecommendedKbps = "lower", next
			out.Reason = "Calls and games still lag under load, so a slightly lower rate keeps the queue on the router."
			return out
		}
	}
	// Raising: the last three tests are all at least 10% above the set rate.
	if len(history) >= 3 {
		last := history[len(history)-3:]
		allFaster := true
		sum := 0.0
		for _, s := range last {
			if s.DownMbps <= 0 || s.DownMbps*1000 < float64(currentKbps)*sqmTunerRaiseRatio {
				allFaster = false
			}
			sum += s.DownMbps
		}
		if allFaster {
			next := int(sum / 3 * 0.90 * 1000)
			if next > out.MaxKbps {
				next = out.MaxKbps
			}
			if next > currentKbps {
				out.Action, out.RecommendedKbps = "raise", next
				out.Reason = "The internet is faster than the limit we set, so a higher rate uses more of it."
				return out
			}
		}
	}
	out.Reason = "The set rate matches the measured speed."
	return out
}

// sqmTunerDue decides whether a scheduled speed test may run: opt-in, not metered, WAN
// idle for five minutes, off-peak (02:00-05:00 UTC), and at least six hours since the last.
func sqmTunerDue(lastTest, now time.Time, wanIdle, metered bool) bool {
	if metered || !wanIdle {
		return false
	}
	if now.Hour() < 2 || now.Hour() >= 5 {
		return false
	}
	return lastTest.IsZero() || now.Sub(lastTest) >= sqmTunerMinGap
}

func (a *app) loadSQMTunerSettings(ctx context.Context, deviceID string) (sqmTunerSettings, error) {
	out := sqmTunerSettings{Mode: sqmTunerAsk}
	err := a.db.QueryRow(ctx, `SELECT mode,scheduled_tests,updated_at FROM sqm_tuner_settings WHERE device_id=$1`, deviceID).
		Scan(&out.Mode, &out.ScheduledTests, &out.UpdatedAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	return out, nil
}

// loadSpeedHistory returns the newest 20 stored speed tests, oldest first.
func (a *app) loadSpeedHistory(ctx context.Context, deviceID string) ([]speedTestResult, error) {
	rows, err := a.db.Query(ctx, `SELECT key,fields FROM device_records
		WHERE device_id=$1 AND category='probe' AND entity=$2 AND key LIKE 'history:%'
		ORDER BY key DESC LIMIT 20`, deviceID, sqmEntitySpeed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []speedTestResult
	for rows.Next() {
		var key string
		var raw []byte
		if err := rows.Scan(&key, &raw); err != nil {
			return nil, err
		}
		var f map[string]string
		if json.Unmarshal(raw, &f) != nil {
			continue
		}
		out = append(out, speedTestResult{
			DownMbps: parseFloat(f["down_mbps"]), UpMbps: parseFloat(f["up_mbps"]),
			IdleMs: atoi(f["idle_ms"]), LoadedMs: atoi(f["loaded_ms"]), Host: f["host"],
			Metered: f["metered"] == "true",
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DownMbps < out[j].DownMbps })
	return out, rows.Err()
}

func (a *app) storeSpeedHistory(ctx context.Context, deviceID string, res speedTestResult) {
	key := "history:" + res.TestedAt.UTC().Format(time.RFC3339Nano)
	a.ingestFactRecord(ctx, ingestSourceRefresh, deviceID, deviceRecord{
		Category: "probe", Entity: sqmEntitySpeed, Key: key,
		Fields: map[string]string{
			"down_mbps": strconv.FormatFloat(res.DownMbps, 'f', 2, 64),
			"up_mbps":   strconv.FormatFloat(res.UpMbps, 'f', 2, 64),
			"idle_ms":   strconv.Itoa(res.IdleMs), "loaded_ms": strconv.Itoa(res.LoadedMs),
			"host": res.Host, "metered": strconv.FormatBool(res.Metered),
			"tested_at": res.TestedAt.Format(time.RFC3339),
		},
	}, true)
}

// currentSQMRates reads the shaped rates from the plan items, or 0 when SQM is not set up.
func currentSQMRates(plan sqmPlan) (down, up int) {
	for _, it := range plan.Items {
		switch it.Key {
		case "sqm.@queue[0].download":
			down = atoi(it.After)
		case "sqm.@queue[0].upload":
			up = atoi(it.After)
		}
	}
	return
}

func (a *app) getSQMTuner(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_sqm_tuner") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	settings, err := a.loadSQMTunerSettings(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the tuner settings")
		return
	}
	state, err := a.loadSQMState(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the SQM state")
		return
	}
	history, err := a.loadSpeedHistory(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the speed history")
		return
	}
	best := 0
	for _, s := range history {
		if int(s.DownMbps*1000) > best {
			best = int(s.DownMbps * 1000)
		}
	}
	if state.Speed != nil && int(state.Speed.DownMbps*1000) > best {
		best = int(state.Speed.DownMbps * 1000)
	}
	down, _ := currentSQMRates(state.Plan)
	suggestion := buildSQMTunerSuggestion(history, state.Stats, down, best)
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": settings, "suggestion": suggestion, "history": history,
	})
}

func (a *app) putSQMTuner(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_sqm_tuner") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		Mode           string `json:"mode"`
		ScheduledTests bool   `json:"scheduled_tests"`
	}
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid tuner settings")
		return
	}
	if in.Mode != sqmTunerAsk && in.Mode != sqmTunerAuto {
		writeError(w, http.StatusBadRequest, "mode must be ask or auto")
		return
	}
	user := currentUser(r)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the tuner settings")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `INSERT INTO sqm_tuner_settings(device_id,mode,scheduled_tests,updated_by,updated_at)
		VALUES($1,$2,$3,$4,NOW()) ON CONFLICT (device_id) DO UPDATE SET mode=EXCLUDED.mode,
		scheduled_tests=EXCLUDED.scheduled_tests, updated_by=EXCLUDED.updated_by, updated_at=NOW()`,
		deviceID, in.Mode, in.ScheduledTests, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the tuner settings")
		return
	}
	if err = insertAuditEvent(r.Context(), tx, user.ID, "device.sqm.tuner_settings", "device", deviceID,
		map[string]any{"mode": in.Mode, "scheduled_tests": in.ScheduledTests}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the tuner settings")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the tuner settings")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mode": in.Mode, "scheduled_tests": in.ScheduledTests})
}

// applySQMRate applies a two-item rate change through the normal settings batch.
func (a *app) applySQMRate(ctx context.Context, deviceID, userID string, downKbps, upKbps int) (string, string, error) {
	_, cfg, err := readDeviceUCIExport(ctx, a, deviceID)
	if err != nil {
		return "", "", err
	}
	key, err := encryptionKey()
	if err != nil {
		return "", "", err
	}
	items := []configBatchItem{}
	for _, it := range []struct {
		key, label, value string
	}{
		{"sqm.@queue[0].download", "Download speed", strconv.Itoa(downKbps)},
		{"sqm.@queue[0].upload", "Upload speed", strconv.Itoa(upKbps)},
	} {
		f, ok := settingsField(it.key)
		if !ok || !batchEditableField(f) {
			return "", "", errSQMRateUnavailable
		}
		items = append(items, configBatchItem{Setting: f.Key, Label: it.label, OldValue: cfg[it.key], NewValue: it.value,
			UnlockExisting: requiresExistingValueUnlock(f, cfg[it.key])})
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback(ctx)
	rec, err := insertConfigBatchPreview(ctx, tx, userID, deviceID, items, settingsVersionMap(cfg, key), true)
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return "", "", err
	}
	batch, code, msg := a.executeConfigChangeBatch(ctx, deviceID, rec.ID, userID)
	if code != 0 {
		return "", msg, nil
	}
	return batch.Status, batch.Detail, nil
}

var errSQMRateUnavailable = &sqmError{"the SQM rate settings are not available on this device"}

type sqmError struct{ msg string }

func (e *sqmError) Error() string { return e.msg }

func (a *app) runSQMTuner(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "run_sqm_tuner") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	settings, err := a.loadSQMTunerSettings(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the tuner settings")
		return
	}
	if settings.Mode == sqmTunerAuto && a.scheduledJobBusy(r.Context(), deviceID) {
		writeJSON(w, http.StatusOK, map[string]any{"mode": settings.Mode, "applied": false, "busy": true})
		return
	}
	state, err := a.loadSQMState(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the SQM state")
		return
	}
	history, err := a.loadSpeedHistory(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the speed history")
		return
	}
	best := 0
	for _, s := range history {
		if int(s.DownMbps*1000) > best {
			best = int(s.DownMbps * 1000)
		}
	}
	currentDown, currentUp := currentSQMRates(state.Plan)
	suggestion := buildSQMTunerSuggestion(history, state.Stats, currentDown, best)
	if settings.Mode != sqmTunerAuto || suggestion.Action == "" {
		writeJSON(w, http.StatusOK, map[string]any{"mode": settings.Mode, "suggestion": suggestion, "applied": false})
		return
	}
	up := currentUp
	if currentDown > 0 {
		up = int(float64(currentUp) * float64(suggestion.RecommendedKbps) / float64(currentDown))
	}
	if up <= 0 {
		up = suggestion.RecommendedKbps / 4
	}
	status, detail, err := a.applySQMRate(r.Context(), deviceID, currentUser(r).ID, suggestion.RecommendedKbps, up)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mode": settings.Mode, "suggestion": suggestion, "applied": status == "applied", "status": status, "detail": detail})
}

func (a *app) applySQMTuner(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_sqm_tuner") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		DownloadKbps int `json:"download_kbps"`
		UploadKbps   int `json:"upload_kbps"`
	}
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil || in.DownloadKbps <= 0 {
		writeError(w, http.StatusBadRequest, "a positive download rate is required")
		return
	}
	if in.UploadKbps <= 0 {
		in.UploadKbps = in.DownloadKbps / 4
	}
	status, detail, err := a.applySQMRate(r.Context(), deviceID, currentUser(r).ID, in.DownloadKbps, in.UploadKbps)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "detail": detail})
}

// runDueSQMTests runs the opt-in scheduled speed tests. It is called by the monitoring
// scheduler; it never runs on a metered line, a busy device, or outside the off-peak window.
func (a *app) runDueSQMTests(ctx context.Context) {
	if !sqmUnlocked {
		return
	}
	rows, err := a.db.Query(ctx, `SELECT device_id::text FROM sqm_tuner_settings WHERE scheduled_tests=TRUE`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		if a.scheduledJobBusy(ctx, id) {
			continue
		}
		state, err := a.loadSQMState(ctx, id)
		if err != nil || state.Speed == nil {
			continue
		}
		// WAN idle: the last tc sample has no backlog and no new packets since the previous one.
		wanIdle := state.Stats.Known && state.Stats.BacklogBytes == 0
		if !sqmTunerDue(state.Speed.TestedAt, time.Now().UTC(), wanIdle, state.Speed.Metered) {
			continue
		}
		res, err := sqmSpeedTest(ctx, state.Speed.Metered)
		if err != nil {
			continue
		}
		a.storeSpeedHistory(ctx, id, res)
	}
}

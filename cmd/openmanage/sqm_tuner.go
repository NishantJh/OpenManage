package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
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
		if currentKbps > 0 {
			out.Reason = "Tests taken while smart queue is on read the capped rate. Use Find best settings: it pauses smart queue to measure the real line."
		}
		return out
	}
	out.MinKbps = int(float64(bestKbps) * sqmTunerMinRatio)
	out.MaxKbps = int(float64(bestKbps) * sqmTunerMaxRatio)
	out.Bounds = "Between 50% and 95% of the best measured speed."
	if currentKbps <= 0 {
		out.Reason = "SQM is not set up yet; use the offer first."
		return out
	}
	// A limit far under the real line speed is the bug this tuner exists to undo: raise to
	// 90% of the best measured (SQM-off) speed.
	if currentKbps < out.MinKbps {
		next := int(float64(bestKbps) * 0.90)
		if next > out.MaxKbps {
			next = out.MaxKbps
		}
		if next > currentKbps {
			out.Action, out.RecommendedKbps = "raise", next
			out.Reason = "The limit is far below your measured line speed, so most of your internet is unused."
			return out
		}
	}
	// Lowering: at least two of the most recent three tests at least 30 ms over idle.
	// Looking only at recent tests prevents ancient pre-SQM lagging runs from cutting the
	// rate repeatedly on every check, and requiring two prevents a single bad sample from
	// lowering the rate. Cumulative tc drop/overlimit counters never trigger a cut.
	recent := history
	if len(recent) > 3 {
		recent = recent[len(recent)-3:]
	}
	lagging := 0
	for _, s := range recent {
		if s.LoadedMs > 0 && s.IdleMs > 0 && s.LoadedMs-s.IdleMs >= sqmTunerLatencyRise {
			lagging++
		}
	}
	if lagging >= 2 {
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
	// Raising: the last three unshaped tests are all at least 10% above the set rate. A test
	// taken while SQM shaped the line reads the capped rate and must not block a raise.
	unshaped := make([]speedTestResult, 0, len(history))
	for _, s := range history {
		if !s.Shaped {
			unshaped = append(unshaped, s)
		}
	}
	if len(unshaped) >= 3 {
		last := unshaped[len(unshaped)-3:]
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

// bestMeasuredKbps is the fastest download measured with SQM off. A test taken while SQM
// shaped the line reads the capped rate, so it is never the line speed.
func bestMeasuredKbps(history []speedTestResult, latest *speedTestResult) int {
	best := 0
	all := append([]speedTestResult{}, history...)
	if latest != nil {
		all = append(all, *latest)
	}
	for _, s := range all {
		if s.Shaped {
			continue
		}
		if k := int(s.DownMbps * 1000); k > best {
			best = k
		}
	}
	return best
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
		res := speedTestResult{
			DownMbps: parseFloat(f["down_mbps"]), UpMbps: parseFloat(f["up_mbps"]),
			IdleMs: atoi(f["idle_ms"]), LoadedMs: atoi(f["loaded_ms"]), Host: f["host"], Skipped: f["skipped"],
			Metered: f["metered"] == "true", Shaped: f["shaped"] == "true",
		}
		// Records written before the shaped marker existed have no field. Treat a missing
		// marker as shaped: a capped rate must never be used as the line speed.
		if _, ok := f["shaped"]; !ok {
			res.Shaped = true
		}
		if t, err := time.Parse(time.RFC3339, f["tested_at"]); err == nil {
			res.TestedAt = t
		}
		out = append(out, res)
	}
	// The query returns newest first; the rules read the last three as the most recent.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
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
			"host": res.Host, "skipped": res.Skipped, "metered": strconv.FormatBool(res.Metered), "shaped": strconv.FormatBool(res.Shaped),
			"tested_at": res.TestedAt.Format(time.RFC3339),
		},
	}, true)
}

// currentSQMRates reads the rates the device really shapes with from its stored queue
// section, or 0 when SQM is off or not set up. The queue section may be named (sqm.eth1)
// or anonymous (sqm.@queue[0]). The offer plan holds the rates the offer would set, never
// these, so the tuner must not read the plan.
func currentSQMRates(cfg uciConfig) (down, up int) {
	section, found := sqmQueueSection(cfg)
	if !found || cfg["sqm."+section+".enabled"] != "1" {
		return 0, 0
	}
	return atoi(cfg["sqm."+section+".download"]), atoi(cfg["sqm."+section+".upload"])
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
	best := bestMeasuredKbps(history, state.Speed)
	down := state.CurrentDownKbps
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
		Mode                  string `json:"mode"`
		ScheduledTests        bool   `json:"scheduled_tests"`
		AcknowledgeDisconnect bool   `json:"acknowledge_disconnect"`
	}
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid tuner settings")
		return
	}
	if in.Mode != sqmTunerAsk && in.Mode != sqmTunerAuto {
		writeError(w, http.StatusBadRequest, "mode must be ask or auto")
		return
	}
	if in.Mode == sqmTunerAuto && !in.AcknowledgeDisconnect {
		writeError(w, http.StatusBadRequest, "tick the confirmation: Auto changes the SQM rate on its own and the internet pauses for a few seconds")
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
		scheduled_tests=EXCLUDED.scheduled_tests, night_tune=sqm_tuner_settings.night_tune AND EXCLUDED.mode='auto', updated_by=EXCLUDED.updated_by, updated_at=NOW()`,
		deviceID, in.Mode, in.ScheduledTests, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the tuner settings")
		return
	}
	if err = insertAuditEvent(r.Context(), tx, user.ID, "device.sqm.tuner_settings", "device", deviceID,
		map[string]any{"mode": in.Mode, "scheduled_tests": in.ScheduledTests, "auto_acknowledged": in.AcknowledgeDisconnect}); err != nil {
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
	return a.setSQMQueue(ctx, deviceID, userID, configBatchSetting, nil, downKbps, upKbps)
}

// setSQMQueue changes the enabled flag (when enabled is not nil) and the rates of the
// device's own queue section, named or anonymous, as one normal settings batch (audited,
// read back, rolled back on loss of contact). Values already set are left alone. setting
// labels the batch in the history; a night run passes configNightBatchSetting so its
// pause/restore batches group under one row.
func (a *app) setSQMQueue(ctx context.Context, deviceID, userID, setting string, enabled *bool, downKbps, upKbps int) (string, string, error) {
	_, cfg, err := readDeviceUCIExport(ctx, a, deviceID)
	if err != nil {
		return "", "", err
	}
	section, found := sqmQueueSection(cfg)
	if !found {
		return "", "", errSQMRateUnavailable
	}
	key, err := encryptionKey()
	if err != nil {
		return "", "", err
	}
	type want struct{ option, label, value string }
	var wants []want
	if enabled != nil {
		v := "0"
		if *enabled {
			v = "1"
		}
		wants = append(wants, want{"enabled", "Smart queue on", v})
	}
	if downKbps > 0 {
		wants = append(wants, want{"download", "Download speed", strconv.Itoa(downKbps)})
	}
	if upKbps > 0 {
		wants = append(wants, want{"upload", "Upload speed", strconv.Itoa(upKbps)})
	}
	items := []configBatchItem{}
	for _, w := range wants {
		k := "sqm." + section + "." + w.option
		if cfg[k] == w.value {
			continue
		}
		f, ok := settingsField(k)
		if !ok || !batchEditableField(f) {
			return "", "", errSQMRateUnavailable
		}
		items = append(items, configBatchItem{Setting: f.Key, Label: w.label, OldValue: cfg[k], NewValue: w.value,
			UnlockExisting: requiresExistingValueUnlock(f, cfg[k])})
	}
	if len(items) == 0 {
		return "applied", "Nothing to change.", nil
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback(ctx)
	rec, err := insertConfigBatchPreviewAs(ctx, tx, userID, deviceID, setting, items, settingsVersionMap(cfg, key), true)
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
	w, r, end, tracked := a.trackDevice(w, r, "sqm_tuner", deviceID, "", "Reading the device")
	if !tracked {
		return
	}
	defer end()
	// Check now reads the device first: the rates and counters must be live, not a snapshot.
	if status, msg := a.readSQMLive(r.Context(), deviceID); status != 0 {
		writeError(w, status, msg)
		return
	}
	jobStep(r.Context(), deviceID, "Testing the internet speed")
	speedNote := a.tunerLiveSpeedTest(r.Context(), deviceID)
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
	best := bestMeasuredKbps(history, nil)
	currentDown, currentUp := state.CurrentDownKbps, state.CurrentUpKbps
	suggestion := buildSQMTunerSuggestion(history, state.Stats, currentDown, best)
	if settings.Mode != sqmTunerAuto || suggestion.Action == "" {
		writeJSON(w, http.StatusOK, map[string]any{"mode": settings.Mode, "suggestion": suggestion, "applied": false, "speed_test": speedNote})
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
	writeJSON(w, http.StatusOK, map[string]any{"mode": settings.Mode, "suggestion": suggestion, "applied": status == "applied", "status": status, "detail": detail, "speed_test": speedNote})
}

// tunerLiveSpeedTest is the fresh reading behind Check now: one test on the device, stored
// like the scheduled one. It never runs while a night run owns the device or the line is
// busy (a test then reads low and lags other devices), and a failure only leaves the
// stored history in place. The result says which: "ran", "busy", "night_run" or an error.
func (a *app) tunerLiveSpeedTest(ctx context.Context, deviceID string) string {
	if _, running := sqmNightActive.Load(deviceID); running {
		return "night_run"
	}
	state, err := a.loadSQMState(ctx, deviceID)
	if err != nil {
		return "no_state"
	}
	if rate, ok := a.wanRate(ctx, deviceID); ok && rate > a.sqmBusyLimit(ctx, deviceID) {
		return "busy"
	}
	tctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	// No stored test yet is the usual first Check now: treat the line as not metered.
	metered := state.Speed != nil && state.Speed.Metered
	res, _, err := sqmSpeedTest(tctx, a, deviceID, metered)
	if err != nil {
		return "failed: " + err.Error()
	}
	// SQM on means the test read the capped rate; mark it, as the scheduled test does.
	res.Shaped = state.CurrentDownKbps > 0
	a.storeSpeedHistory(ctx, deviceID, res)
	a.storeSpeedLatest(ctx, deviceID, res)
	return "ran"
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
	// Reserve the device for this write. A night run takes the same reservation, so a run
	// that starts after this check cannot slip in between the reads and the apply and score
	// a rate this request did not set.
	if _, running := sqmNightActive.LoadOrStore(deviceID, true); running {
		writeError(w, http.StatusConflict, "a smart queue test is running on this device; try again when it finishes")
		return
	}
	defer sqmNightActive.Delete(deviceID)
	var in struct {
		DownloadKbps          int  `json:"download_kbps"`
		UploadKbps            int  `json:"upload_kbps"`
		AcknowledgeDisconnect bool `json:"acknowledge_disconnect"`
	}
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil || in.DownloadKbps <= 0 {
		writeError(w, http.StatusBadRequest, "a positive download rate is required")
		return
	}
	if !in.AcknowledgeDisconnect {
		writeError(w, http.StatusBadRequest, "tick the confirmation: applying SQM restarts the shaper and the internet pauses for a few seconds")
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
	best := bestMeasuredKbps(history, nil)
	currentDown, currentUp := state.CurrentDownKbps, state.CurrentUpKbps
	suggestion := buildSQMTunerSuggestion(history, state.Stats, currentDown, best)
	if suggestion.MaxKbps <= 0 {
		writeError(w, http.StatusConflict, "run a speed test first: the tuner needs a measured speed")
		return
	}
	if in.DownloadKbps < suggestion.MinKbps {
		in.DownloadKbps = suggestion.MinKbps
	}
	if in.DownloadKbps > suggestion.MaxKbps {
		in.DownloadKbps = suggestion.MaxKbps
	}
	if currentDown > 0 && currentUp > 0 {
		in.UploadKbps = int(float64(currentUp) * float64(in.DownloadKbps) / float64(currentDown))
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

// storedSQMStats returns the stored tc sample and when it was read.
func (a *app) storedSQMStats(ctx context.Context, deviceID string) (time.Time, tcStats) {
	var raw []byte
	var readAt time.Time
	if err := a.db.QueryRow(ctx, `SELECT fields,read_at FROM device_records
		WHERE device_id=$1 AND category='probe' AND entity=$2 AND key='latest'`, deviceID, sqmEntityStats).Scan(&raw, &readAt); err != nil {
		return time.Time{}, tcStats{}
	}
	var f map[string]string
	if json.Unmarshal(raw, &f) != nil {
		return time.Time{}, tcStats{}
	}
	return readAt, tcStats{
		Known: f["known"] == "true", Interface: f["interface"],
		SentBytes: atoi64(f["sent_bytes"]), SentPackets: atoi64(f["sent_packets"]),
		Dropped: atoi64(f["dropped"]), Overlimits: atoi64(f["overlimits"]),
		Requeues: atoi64(f["requeues"]), BacklogBytes: atoi64(f["backlog_bytes"]),
		BacklogPackets: atoi64(f["backlog_packets"]), PeakDelayMs: atoi(f["peak_delay_ms"]),
	}
}

// runDueSQMTests runs the opt-in scheduled speed tests. It is called by the monitoring
// scheduler; it never runs on a metered line, a busy device, or outside the off-peak window.
// It reads the live tc counters so a stale stored sample cannot claim the WAN is idle.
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
	if rows.Err() != nil {
		rows.Close()
		return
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
		// Read the previous sample before the live probe replaces it.
		storedAt, stored := a.storedSQMStats(ctx, id)
		live, err := a.probeSQM(ctx, id)
		if err != nil {
			continue
		}
		// Idle means a low average rate since a sample at least five minutes old. Strictly no
		// bytes would never happen on a home network (IoT, cameras, phones).
		wanIdle := false
		if live.Stats.Known && stored.Known && !storedAt.IsZero() && time.Since(storedAt) >= sqmTunerIdleFor && live.Stats.SentBytes >= stored.SentBytes {
			perSec := float64(live.Stats.SentBytes-stored.SentBytes) / time.Since(storedAt).Seconds()
			wanIdle = perSec < a.sqmBusyLimit(ctx, id)
		}
		if !sqmTunerDue(state.Speed.TestedAt, time.Now(), wanIdle, state.Speed.Metered) {
			continue
		}
		res, _, err := sqmSpeedTest(ctx, a, id, state.Speed.Metered)
		if err != nil {
			continue
		}
		// The scheduled test runs with SQM on, so it reads the capped rate. Mark it, or the
		// tuner treats the capped rate as the line speed.
		res.Shaped = state.CurrentDownKbps > 0
		a.storeSpeedHistory(ctx, id, res)
		a.storeSpeedLatest(ctx, id, res)
	}
}

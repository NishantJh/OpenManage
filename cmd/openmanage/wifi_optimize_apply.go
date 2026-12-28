package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Pillar 11 S2b (docs/guided-care.md): apply the previewed Wi-Fi changes one access
// point at a time on the server, with a fixed settle between them, and undo in reverse order.
// Every write still goes through the existing settings-batch engine: rollback timer, read-back
// over a fresh connection, confirm, audit. Roaming runs keep their own one-AP-at-a-time engine.

const (
	optimizeApplyTimeout     = 30 * time.Minute
	optimizeApplyStale       = 90 * time.Minute
	optimizePreflightTimeout = 2 * time.Minute
	optimizeSettle           = 90 * time.Second
	optimizeApplyBodyLimit   = 16 * 1024
)

type optimizeApplyRequest struct {
	Items                 []int64 `json:"items"`
	AcknowledgeDisconnect bool    `json:"acknowledge_disconnect"`
}

type optimizeUndoRequest struct {
	AcknowledgeDisconnect bool `json:"acknowledge_disconnect"`
}

type optimizeApplyItem struct {
	ID           int64
	Position     int
	Kind         string
	DeviceID     string
	DeviceName   string
	SSID         string
	RoamingRunID int64
	BatchID      int64
	Changes      []advisorRadioItem
	Notice       string
	Status       string
	Detail       string
}

type optimizeApplyResult struct {
	ID      int64
	Kind    string
	Status  string
	Detail  string
	BatchID int64
}

// applyWifiOptimize serves POST /api/wifi/optimize/{id}/apply.
func (a *app) applyWifiOptimize(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_wifi_optimize") {
		return
	}
	runID, ok := pathInt64(r, "id")
	var in optimizeApplyRequest
	if !ok || decodeJSONBody(w, r, optimizeApplyBodyLimit, &in) != nil {
		writeError(w, http.StatusBadRequest, "invalid Wi-Fi change request")
		return
	}
	if !in.AcknowledgeDisconnect {
		writeError(w, http.StatusBadRequest, "confirm that each changed access point drops Wi-Fi briefly and devices reconnect")
		return
	}
	if len(in.Items) == 0 || len(in.Items) > 50 {
		writeError(w, http.StatusBadRequest, "choose between 1 and 50 changes")
		return
	}
	selected := map[int64]bool{}
	ids := make([]int64, 0, len(in.Items))
	for _, id := range in.Items {
		if selected[id] {
			continue
		}
		selected[id] = true
		ids = append(ids, id)
	}
	user := r.Context().Value(userContextKey).(authUser)
	items, err := a.loadOptimizeApplyItems(r.Context(), runID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "optimize run not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not read the optimize run")
		return
	}
	chosen := []optimizeApplyItem{}
	for _, item := range items {
		if selected[item.ID] {
			if item.Status != "planned" {
				writeError(w, http.StatusBadRequest, "some selected changes are no longer available; preview again")
				return
			}
			chosen = append(chosen, item)
		}
	}
	if len(chosen) != len(selected) {
		writeError(w, http.StatusBadRequest, "some selected changes are not in this preview")
		return
	}
	status, msg := a.claimOptimizeApply(r.Context(), runID, ids, user.ID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	// Before the first write, make sure every selected radio still matches the preview. A
	// mismatch fails the whole run with nothing written. The request has a longer deadline
	// for this read, and the response is deferred until it finishes.
	checkCtx, cancel := context.WithTimeout(r.Context(), optimizePreflightTimeout)
	defer cancel()
	if detail, ok := a.optimizePreflight(checkCtx, chosen); !ok {
		a.failOptimizeApply(runID, ids, detail, user.ID)
		writeError(w, http.StatusConflict, detail)
		return
	}
	go a.runWifiOptimizeApply(runID, user.ID, chosen)
	view, err := a.loadOptimizeRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi change")
		return
	}
	writeJSON(w, http.StatusAccepted, view)
}

// undoWifiOptimize serves POST /api/wifi/optimize/{id}/undo.
func (a *app) undoWifiOptimize(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "undo_wifi_optimize") {
		return
	}
	runID, ok := pathInt64(r, "id")
	var in optimizeUndoRequest
	if !ok || decodeJSONBody(w, r, optimizeApplyBodyLimit, &in) != nil {
		writeError(w, http.StatusBadRequest, "invalid undo request")
		return
	}
	if !in.AcknowledgeDisconnect {
		writeError(w, http.StatusBadRequest, "confirm that each changed access point drops Wi-Fi briefly and devices reconnect")
		return
	}
	if acRunning.Load() {
		writeError(w, http.StatusConflict, "an automatic channel check is running; try again when it finishes")
		return
	}
	if a.optimizeChangeRunning(r.Context()) {
		writeError(w, http.StatusConflict, "another Wi-Fi change is running")
		return
	}
	tag, err := a.db.Exec(r.Context(), `UPDATE wifi_optimize_runs SET status='undoing',started_at=NOW(),detail=''
		WHERE id=$1 AND status IN ('applied','partially_applied','failed')`, runID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		writeError(w, http.StatusConflict, "another Wi-Fi change is running")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the undo")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusConflict, "this change cannot be undone now")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	go a.runWifiOptimizeUndo(runID, user.ID)
	view, err := a.loadOptimizeRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the undo")
		return
	}
	writeJSON(w, http.StatusAccepted, view)
}

func (a *app) claimOptimizeApply(ctx context.Context, runID int64, selected []int64, userID string) (int, string) {
	if acRunning.Load() {
		return http.StatusConflict, "an automatic channel check is running; try again when it finishes"
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return http.StatusInternalServerError, "could not start the Wi-Fi change"
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE wifi_optimize_runs SET status='applying',started_at=NOW(),detail=''
		WHERE id=$1 AND status='previewed' AND expires_at>NOW()`, runID)
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		return http.StatusConflict, "another Wi-Fi change is running"
	case err != nil:
		return http.StatusInternalServerError, "could not start the Wi-Fi change"
	case tag.RowsAffected() == 0:
		return http.StatusConflict, "this preview was already used or has expired; preview again"
	}
	if _, err := tx.Exec(ctx, `UPDATE wifi_optimize_items SET status='skipped',detail='Not selected.'
		WHERE run_id=$1 AND status='planned' AND NOT (id=ANY($2))`, runID, selected); err != nil {
		return http.StatusInternalServerError, "could not start the Wi-Fi change"
	}
	if userID != "" {
		if err := insertAuditEvent(ctx, tx, userID, "wifi.optimize.apply", "wifi_optimize", strconv.FormatInt(runID, 10),
			map[string]any{"run_id": runID, "phase": "started", "items": selected}); err != nil {
			return http.StatusInternalServerError, "could not start the Wi-Fi change"
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return http.StatusInternalServerError, "could not start the Wi-Fi change"
	}
	return 0, ""
}

// optimizeSettingsMatch reports whether every selected change still matches the live value.
// An absent option and an empty old value are the same state.
func optimizeSettingsMatch(cfg uciConfig, changes []advisorRadioItem) bool {
	for _, change := range changes {
		if cfg[change.Setting] != change.OldValue {
			return false
		}
	}
	return true
}

// optimizePreflight compares each selected radio change with the live configuration. The
// settings-batch engine checks versions again at apply time; this is the whole-run check
// before anything is written.
func (a *app) optimizePreflight(ctx context.Context, items []optimizeApplyItem) (string, bool) {
	return optimizePreflightWith(ctx, items, func(ctx context.Context, deviceID string) (uciConfig, error) {
		_, cfg, err := readDeviceUCIExport(ctx, a, deviceID)
		return cfg, err
	})
}

func optimizePreflightWith(ctx context.Context, items []optimizeApplyItem, read func(context.Context, string) (uciConfig, error)) (string, bool) {
	cfgByDevice := map[string]uciConfig{}
	for _, item := range items {
		if item.Kind == "roaming" {
			continue
		}
		name := item.DeviceName
		if name == "" {
			name = "an access point"
		}
		cfg, ok := cfgByDevice[item.DeviceID]
		if !ok {
			live, err := read(ctx, item.DeviceID)
			if err != nil {
				return "Could not read " + name + ". Preview again when it is reachable.", false
			}
			cfg = live
			cfgByDevice[item.DeviceID] = cfg
		}
		if !optimizeSettingsMatch(cfg, item.Changes) {
			return "Settings on " + name + " changed since the preview. Preview again.", false
		}
	}
	return "", true
}

func (a *app) failOptimizeApply(runID int64, selected []int64, detail, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `UPDATE wifi_optimize_runs SET status='failed',detail=$2,finished_at=NOW()
		WHERE id=$1 AND status='applying'`, runID, detail); err != nil {
		return
	}
	if _, err = tx.Exec(ctx, `UPDATE wifi_optimize_items SET status='failed',detail=$3
		WHERE run_id=$1 AND id=ANY($2) AND status='planned'`, runID, selected, detail); err != nil {
		_ = tx.Rollback(ctx)
		if _, fbErr := a.db.Exec(ctx, `UPDATE wifi_optimize_runs SET status='failed',detail=$2,finished_at=NOW()
			WHERE id=$1 AND status='applying'`, runID, detail); fbErr != nil {
			log.Printf("optimize apply: fallback run status update failed: %v", fbErr)
		}
		return
	}
	if userID != "" {
		if err = insertAuditEvent(ctx, tx, userID, "wifi.optimize.apply", "wifi_optimize", strconv.FormatInt(runID, 10),
			map[string]any{"run_id": runID, "phase": "refused", "items": selected}); err != nil {
			_ = tx.Rollback(ctx)
			if _, fbErr := a.db.Exec(ctx, `UPDATE wifi_optimize_runs SET status='failed',detail=$2,finished_at=NOW()
				WHERE id=$1 AND status='applying'`, runID, detail); fbErr != nil {
				log.Printf("optimize apply: fallback run status update failed: %v", fbErr)
			}
			return
		}
	}
	commitRunFinish(ctx, tx, "optimize apply")
}

func (a *app) loadOptimizeApplyItems(ctx context.Context, runID int64) ([]optimizeApplyItem, error) {
	rows, err := a.db.Query(ctx, `SELECT i.id,i.position,i.kind,COALESCE(i.device_id::text,''),COALESCE(d.name,''),
			COALESCE(i.ssid,''),COALESCE(i.roaming_run_id,0),i.changes,i.notice,i.status,i.detail,COALESCE(i.batch_id,0)
		FROM wifi_optimize_items i LEFT JOIN devices d ON d.id=i.device_id
		WHERE i.run_id=$1 ORDER BY i.position`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []optimizeApplyItem{}
	for rows.Next() {
		var item optimizeApplyItem
		var changes []byte
		if err := rows.Scan(&item.ID, &item.Position, &item.Kind, &item.DeviceID, &item.DeviceName,
			&item.SSID, &item.RoamingRunID, &changes, &item.Notice, &item.Status, &item.Detail, &item.BatchID); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(changes, &item.Changes); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// runWifiOptimizeItems applies selected items in order and stops at the first failure. A
// changed or unreachable device after the first write is skipped, so the rest can continue.
// It is pure apart from the callbacks, so the order and settle rules are testable.
func runWifiOptimizeItems(ctx context.Context, items []optimizeApplyItem,
	apply func(context.Context, optimizeApplyItem, bool) (string, string, int64),
	settle func(context.Context) error, persist func(optimizeApplyResult)) (string, string) {
	applied, skipped, failed := 0, 0, false
	stopped := false
	for i, item := range items {
		if failed || stopped || ctx.Err() != nil {
			persist(optimizeApplyResult{ID: item.ID, Kind: item.Kind, Status: "skipped",
				Detail: "Not attempted because an earlier change did not finish."})
			skipped++
			continue
		}
		outcome, detail, batchID := apply(ctx, item, applied > 0)
		result := optimizeApplyResult{ID: item.ID, Kind: item.Kind, Status: outcome, Detail: detail, BatchID: batchID}
		switch outcome {
		case "applied":
			applied++
		case "skipped":
			skipped++
		default:
			failed = true
			stopped = true
		}
		persist(result)
		if outcome == "applied" && i < len(items)-1 {
			if err := settle(ctx); err != nil {
				failed = true
				stopped = true
			}
		}
	}
	switch {
	case failed && applied > 0:
		return "partially_applied", "Stopped after " + countAPs(applied) + "; earlier changes stay in place."
	case failed:
		return "failed", "No selected change was applied."
	case skipped > 0 && applied > 0:
		return "partially_applied", "Some access points were skipped; the rest finished."
	case skipped > 0:
		return "failed", "No selected change was applied."
	}
	return "applied", "All selected changes finished."
}

func (a *app) runWifiOptimizeApply(runID int64, userID string, items []optimizeApplyItem) {
	ctx, cancel := context.WithTimeout(context.Background(), optimizeApplyTimeout)
	defer cancel()
	results := []optimizeApplyResult{}
	job := a.startOptimizeJob(ctx, "optimize_apply", items)
	defer job.finish()
	status, detail := runWifiOptimizeItems(ctx, items,
		func(ctx context.Context, item optimizeApplyItem, written bool) (string, string, int64) {
			job.step(wifiJobID(item.ID), "Applying and checking the Wi-Fi")
			a.persistOptimizeItem(optimizeApplyResult{ID: item.ID, Kind: item.Kind, Status: "applying", Detail: "Applying…"})
			return a.applyWifiOptimizeItem(ctx, item, userID, written)
		},
		func(ctx context.Context) error { return sleepCtx(ctx, optimizeSettle) },
		func(result optimizeApplyResult) {
			results = append(results, result)
			a.persistOptimizeItem(result)
			job.done(wifiJobID(result.ID), jobResult(result.Status), result.Detail)
		})
	a.finishWifiOptimizeRun(runID, userID, "apply", status, detail, items, results)
}

func (a *app) applyWifiOptimizeItem(ctx context.Context, item optimizeApplyItem, userID string, written bool) (string, string, int64) {
	switch item.Kind {
	case "roaming":
		if item.RoamingRunID == 0 {
			return "failed", "The roaming preview is missing; preview again.", 0
		}
		if _, status, msg := a.claimRoamingRun(ctx, item.RoamingRunID, userID); status != 0 {
			if written {
				return "skipped", msg, 0
			}
			return "failed", msg, 0
		}
		a.runRoamingRunCtxSettle(ctx, item.RoamingRunID, userID, func(ctx context.Context) error {
			return sleepCtx(ctx, optimizeSettle)
		})
		var run roamingRun
		if err := scanRoamingRun(a.db.QueryRow(ctx, `SELECT `+roamingRunColumns+` FROM roaming_profile_runs WHERE id=$1`, item.RoamingRunID), &run); err != nil {
			return "failed", "Could not read the roaming result.", 0
		}
		switch run.Status {
		case "applied":
			return "applied", run.Detail, 0
		case "partial", "failed":
			return "failed", run.Detail, 0
		}
		return "failed", "The roaming change did not finish.", 0
	case "channel", "power":
		return a.applyWifiOptimizeRadio(ctx, item, userID, written)
	}
	return "failed", "Unknown change type.", 0
}

func (a *app) applyWifiOptimizeRadio(ctx context.Context, item optimizeApplyItem, userID string, written bool) (string, string, int64) {
	name := item.DeviceName
	if name == "" {
		name = "an access point"
	}
	key, err := encryptionKey()
	if err != nil {
		return "failed", "Settings changes are disabled: server encryption key is not configured.", 0
	}
	_, cfg, err := readDeviceUCIExport(ctx, a, item.DeviceID)
	if err != nil {
		if written {
			return "skipped", name + " could not be read; it was skipped after earlier changes.", 0
		}
		return "failed", "Could not read " + name + ".", 0
	}
	for _, change := range item.Changes {
		if !optimizeSettingsMatch(cfg, []advisorRadioItem{change}) {
			if written {
				return "skipped", "Settings on " + name + " changed; it was skipped after earlier changes.", 0
			}
			return "failed", "Settings on " + name + " changed since the preview. Preview again.", 0
		}
	}
	inputs := make([]configBatchItem, 0, len(item.Changes))
	for _, change := range item.Changes {
		inputs = append(inputs, configBatchItem{Setting: change.Setting, Label: change.Label,
			OldValue: change.OldValue, NewValue: change.NewValue})
	}
	versions := settingsVersionMap(cfg, key)
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "failed", "Could not record the settings preview.", 0
	}
	rec, err := insertConfigBatchPreview(ctx, tx, userID, item.DeviceID, inputs, versions, true)
	if err != nil {
		_ = tx.Rollback(ctx)
		return "failed", "Could not record the settings preview.", 0
	}
	if err := tx.Commit(ctx); err != nil {
		return "failed", "Could not record the settings preview.", 0
	}
	// Link the batch before executing it, so a crash after a successful write is still
	// undoable through this run.
	a.persistOptimizeBatch(item.ID, rec.ID)
	batch, status, msg := a.executeConfigChangeBatch(ctx, item.DeviceID, rec.ID, userID)
	if status != 0 {
		return "failed", msg, rec.ID
	}
	if batch.Status == "applied" {
		return "applied", batch.Detail, rec.ID
	}
	if batch.Detail == "" {
		batch.Detail = "The access point did not confirm the change."
	}
	return "failed", batch.Detail, rec.ID
}

func (a *app) persistOptimizeItem(result optimizeApplyResult) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var batch any
	if result.BatchID > 0 {
		batch = result.BatchID
	}
	_, _ = a.db.Exec(ctx, `UPDATE wifi_optimize_items SET status=$2,detail=$3,batch_id=COALESCE($4,batch_id)
		WHERE id=$1`, result.ID, result.Status, result.Detail, batch)
}

func (a *app) persistOptimizeBatch(itemID, batchID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = a.db.Exec(ctx, `UPDATE wifi_optimize_items SET batch_id=$2 WHERE id=$1`, itemID, batchID)
}

func (a *app) finishWifiOptimizeRun(runID int64, userID, action, status, detail string, items []optimizeApplyItem, results []optimizeApplyResult) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	want := "applying"
	if action == "undo" {
		want = "undoing"
	}
	itemIDs := make([]int64, 0, len(items))
	kinds := make([]string, 0, len(items))
	for _, item := range items {
		itemIDs = append(itemIDs, item.ID)
		kinds = append(kinds, item.Kind)
	}
	outcomes := make([]string, 0, len(results))
	for _, result := range results {
		outcomes = append(outcomes, result.Status)
	}
	a.finishRun(ctx, "optimize apply", func(ctx context.Context, q runResultExec) error {
		tag, err := q.Exec(ctx, `UPDATE wifi_optimize_runs SET status=$2,detail=$3,finished_at=NOW()
			WHERE id=$1 AND status=$4`, runID, status, detail, want)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errRunNotActive
		}
		return nil
	}, func(ctx context.Context, tx pgx.Tx) error {
		if userID == "" {
			return nil
		}
		return insertAuditEvent(ctx, tx, userID, "wifi.optimize."+action, "wifi_optimize", strconv.FormatInt(runID, 10),
			map[string]any{"run_id": runID, "items": itemIDs, "kinds": kinds, "outcomes": outcomes, "status": status})
	})
}

func (a *app) runWifiOptimizeUndo(runID int64, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), optimizeApplyTimeout)
	defer cancel()
	items, err := a.loadOptimizeApplyItems(ctx, runID)
	if err != nil {
		a.finishWifiOptimizeRun(runID, userID, "undo", "failed", "Could not read the change.", nil, nil)
		return
	}
	applied := []optimizeApplyItem{}
	for _, item := range items {
		if item.Status == "applied" || item.Status == "applying" {
			applied = append(applied, item)
		}
	}
	results := []optimizeApplyResult{}
	failed := false
	done := 0
	if len(applied) == 0 {
		a.finishWifiOptimizeRun(runID, userID, "undo", "failed", "There is nothing left to undo.", applied, results)
		return
	}
	job := a.startOptimizeJob(ctx, "optimize_undo", applied)
	defer job.finish()
	for i := len(applied) - 1; i >= 0; i-- {
		item := applied[i]
		if failed || ctx.Err() != nil {
			result := optimizeApplyResult{ID: item.ID, Kind: item.Kind, Status: "applied",
				Detail: "Undo was not attempted because an earlier undo did not finish; still applied."}
			results = append(results, result)
			a.persistOptimizeItem(result)
			job.done(wifiJobID(item.ID), "skipped", result.Detail)
			continue
		}
		job.step(wifiJobID(item.ID), "Undoing and checking the Wi-Fi")
		outcome, detail := a.undoWifiOptimizeItem(ctx, item, userID)
		result := optimizeApplyResult{ID: item.ID, Kind: item.Kind, Status: outcome, Detail: detail}
		if outcome == "undone" {
			done++
		} else {
			failed = true
			// Keep the item applied so a retry picks it up; the detail says why it did not finish.
			result.Status = "applied"
			if result.Detail == "" {
				result.Detail = "Undo did not finish; still applied."
			}
		}
		results = append(results, result)
		a.persistOptimizeItem(result)
		job.done(wifiJobID(item.ID), jobResult(outcome), detail)
		if outcome == "undone" && i > 0 {
			if err := sleepCtx(ctx, optimizeSettle); err != nil {
				failed = true
			}
		}
	}
	switch {
	case failed && done > 0:
		a.finishWifiOptimizeRun(runID, userID, "undo", "failed", "Some changes were undone; check the access points.", applied, results)
	case failed:
		a.finishWifiOptimizeRun(runID, userID, "undo", "failed", "Nothing was undone; try again.", applied, results)
	default:
		a.finishWifiOptimizeRun(runID, userID, "undo", "undone", "All applied changes were undone.", applied, results)
	}
}

func (a *app) undoWifiOptimizeItem(ctx context.Context, item optimizeApplyItem, userID string) (string, string) {
	switch item.Kind {
	case "roaming":
		if item.RoamingRunID == 0 {
			return "failed", "The roaming run is missing."
		}
		key, err := encryptionKey()
		if err != nil {
			return "failed", "Settings changes are disabled: server encryption key is not configured."
		}
		source, status, msg := a.startRoamingUndo(ctx, item.RoamingRunID, userID)
		if status != 0 {
			return "failed", msg
		}
		a.prepareRoamingUndo(source.undo.ID, key, userID, source.run)
		var undo roamingRun
		if err := scanRoamingRun(a.db.QueryRow(ctx, `SELECT `+roamingRunColumns+` FROM roaming_profile_runs WHERE id=$1`, source.undo.ID), &undo); err != nil {
			return "failed", "Could not read the roaming undo result."
		}
		if undo.Status == "applied" {
			return "undone", undo.Detail
		}
		return "failed", undo.Detail
	case "channel", "power":
		if item.BatchID == 0 {
			return "failed", "The settings record is missing."
		}
		var batchStatus string
		var raw []byte
		err := a.db.QueryRow(ctx, `SELECT status,batch_changes FROM config_changes WHERE id=$1 AND device_id=$2`, item.BatchID, item.DeviceID).Scan(&batchStatus, &raw)
		if errors.Is(err, pgx.ErrNoRows) || batchStatus != "applied" {
			return "failed", "The settings change is no longer applied."
		}
		if err != nil {
			return "failed", "Could not read the settings change."
		}
		var original []configBatchItem
		if err := json.Unmarshal(raw, &original); err != nil {
			return "failed", "Could not read the settings change."
		}
		undo, status, msg := a.previewBatchUndo(ctx, userID, item.DeviceID, item.BatchID, "", original, true, "wifi.optimize.undo_previewed")
		if status != 0 {
			return "failed", msg
		}
		batch, status, msg := a.executeConfigChangeBatch(ctx, item.DeviceID, undo.ID, userID)
		if status != 0 {
			return "failed", msg
		}
		if batch.Status == "applied" {
			return "undone", batch.Detail
		}
		return "failed", batch.Detail
	}
	return "failed", "Unknown change type."
}

// sleepCtx waits for d, or returns early when the run is cancelled.
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// optimizeChangeRunning reports whether an apply or undo is in progress.
func (a *app) optimizeChangeRunning(ctx context.Context) bool {
	var running bool
	if err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM wifi_optimize_runs
		WHERE status IN ('applying','undoing') AND started_at > NOW() - ($1 * INTERVAL '1 second'))`,
		int(optimizeApplyStale.Seconds())).Scan(&running); err != nil {
		return false
	}
	return running
}

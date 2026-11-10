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
	"github.com/jackc/pgx/v5/pgconn"
)

// Shared settings fleet runs (plan.md Section 14, S1). A preview reads every enrolled device
// over verified SSH, stores one ordinary settings-batch preview per changing device and one run
// row holding the plan and the backup of every changed option. Apply and undo then run those
// batches one device at a time, access points first and the router last, through the existing
// batch engine (rpcd session, staged UCI, 60 s device-side rollback, read-back, confirm, audit).
// The first failed or rolled-back device stops the run. S1 keys never touch Wi-Fi, so no client
// is disconnected and no disruption tickbox is needed. The run engine is shared with the
// roaming profile (runRoamingEntries).
//
// Network targets: enrolled devices (SSH, port 22, pinned host key).

type sharedRun struct {
	ID          int64          `json:"id"`
	Kind        string         `json:"kind"`
	Status      string         `json:"status"`
	SourceRunID *int64         `json:"source_run_id,omitempty"`
	Entries     []roamingEntry `json:"entries"`
	Warnings    []string       `json:"warnings"`
	Detail      string         `json:"detail"`
	Summary     string         `json:"summary,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	StartedAt   *time.Time     `json:"started_at"`
	FinishedAt  *time.Time     `json:"finished_at"`
	Undone      bool           `json:"undone"`
	CanUndo     bool           `json:"can_undo"`
	UndoBlocked string         `json:"undo_blocked_reason,omitempty"`
	Disruptive  bool           `json:"disruptive"`
}

func (r sharedRun) hasWifiChanges() bool {
	for _, e := range r.Entries {
		for _, it := range e.Items {
			if strings.HasPrefix(it.Setting, "wireless.") {
				return true
			}
		}
	}
	return false
}

const sharedRunColumns = `id, kind, status, source_run_id, entries, warnings, detail, created_at, started_at, finished_at`

func scanSharedRun(row pgx.Row, r *sharedRun) error {
	var entries, warnings []byte
	if err := row.Scan(&r.ID, &r.Kind, &r.Status, &r.SourceRunID, &entries, &warnings, &r.Detail,
		&r.CreatedAt, &r.StartedAt, &r.FinishedAt); err != nil {
		return err
	}
	if err := json.Unmarshal(entries, &r.Entries); err != nil {
		return err
	}
	if err := json.Unmarshal(warnings, &r.Warnings); err != nil {
		return err
	}
	r.Summary = sharedSummary(r.Entries)
	r.Disruptive = r.hasWifiChanges()
	return nil
}

// sharedSummary is the header line for a preview, e.g. "3 devices change, 1 already matches".
func sharedSummary(entries []roamingEntry) string {
	change, match := 0, 0
	for _, e := range entries {
		switch e.Status {
		case entryReady:
			change++
		case entryUnchanged:
			match++
		}
	}
	if len(entries) == 0 {
		return ""
	}
	return plural(change, "device changes", "devices change") + ", " + plural(match, "already matches", "already match")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func (r sharedRun) readyChangeIDs() []int64 {
	var ids []int64
	for _, e := range r.Entries {
		if e.Status == entryReady && e.ChangeID > 0 {
			ids = append(ids, e.ChangeID)
		}
	}
	return ids
}

func (r sharedRun) deviceIDs() []string {
	ids := []string{}
	for _, e := range r.Entries {
		ids = append(ids, e.DeviceID)
	}
	return ids
}

// reapSharedRuns expires old previews and fails runs interrupted by a restart. The device's
// own rollback timer has already restored any device that was mid-apply.
func reapSharedRuns(ctx context.Context, q interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}) error {
	if _, err := q.Exec(ctx, `UPDATE shared_settings_runs SET status='expired',finished_at=NOW()
		WHERE status='previewed' AND created_at < NOW() - ($1 * INTERVAL '1 second')`, int(changePreviewTTL.Seconds())); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE shared_settings_runs SET status='failed',finished_at=NOW(),
		detail='interrupted while preparing; preview again'
		WHERE status IN ('previewing','preparing') AND created_at < NOW() - ($1 * INTERVAL '1 second')`, int((2 * roamingPrepareTimeout).Seconds())); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `UPDATE shared_settings_runs SET status='failed',finished_at=NOW(),
		detail='interrupted while applying; check each device'
		WHERE status='applying' AND COALESCE(started_at,created_at) < NOW() - ($1 * INTERVAL '1 second')`, int(roamingRunStaleness.Seconds()))
	return err
}

func hasAppliedEntry(r sharedRun) bool {
	for _, e := range r.Entries {
		if e.Status == entryApplied {
			return true
		}
	}
	return false
}

// annotateSharedRuns marks which applied runs were undone and which can be undone now. Runs
// are newest first. Only the newest run still in effect can be undone, because an older
// backup would overwrite the newer values.
func annotateSharedRuns(runs []sharedRun) {
	undone := map[int64]bool{}
	running := false
	for _, r := range runs {
		if r.Kind == "undo" && r.Status == "applied" && r.SourceRunID != nil {
			undone[*r.SourceRunID] = true
		}
		if r.Status == "applying" || r.Status == "preparing" {
			running = true
		}
	}
	newerActive := false
	for i := range runs {
		r := &runs[i]
		// A run marked failed by the restart reaper keeps its applied entries and backups, so it
		// stays undoable.
		if r.Kind != "apply" || (r.Status != "applied" && r.Status != "partial" && r.Status != "failed") || !hasAppliedEntry(*r) {
			continue
		}
		r.Undone = undone[r.ID]
		switch {
		case r.Undone:
			r.UndoBlocked = "These settings were already undone."
		case running:
			r.UndoBlocked = "Another shared settings run is in progress."
		case newerActive:
			r.UndoBlocked = "A newer shared settings run is still in effect; undo that one first."
		default:
			r.CanUndo = true
		}
		if !r.Undone {
			newerActive = true
		}
	}
}

func queryRunList(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) ([]sharedRun, error) {
	rows, err := q.Query(ctx, `SELECT `+sharedRunColumns+` FROM shared_settings_runs ORDER BY created_at DESC, id DESC LIMIT $1`, roamingRunListLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []sharedRun{}
	for rows.Next() {
		var r sharedRun
		if err := scanSharedRun(rows, &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	annotateSharedRuns(out)
	return out, nil
}

func (a *app) loadSharedRuns(ctx context.Context) ([]sharedRun, error) {
	if err := reapSharedRuns(ctx, a.db); err != nil {
		return nil, err
	}
	return queryRunList(ctx, a.db)
}

// listSharedRuns serves GET /api/shared-settings/runs.
func (a *app) listSharedRuns(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	runs, err := a.loadSharedRuns(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load shared settings history")
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

func (a *app) newSharedRun(ctx context.Context, kind, status, userID string, source *int64) (sharedRun, error) {
	var run sharedRun
	err := scanSharedRun(a.db.QueryRow(ctx, `INSERT INTO shared_settings_runs (kind,status,source_run_id,created_by)
		VALUES($1,$2,$3,$4) RETURNING `+sharedRunColumns, kind, status, source, userID), &run)
	return run, err
}

// failSharedRun ends a run that could not be prepared and records the outcome in the audit log.
func (a *app) failSharedRun(runID int64, userID, detail string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	var kind string
	err = tx.QueryRow(ctx, `UPDATE shared_settings_runs SET status='failed',detail=$2,finished_at=NOW()
		WHERE id=$1 AND status IN ('previewing','preparing') RETURNING kind`, runID, detail).Scan(&kind)
	if err != nil {
		return
	}
	if err = insertAuditEvent(ctx, tx, userID, "shared_settings."+kind, "shared_settings", "",
		map[string]any{"run_id": runID, "phase": "finished", "status": "failed"}); err != nil {
		return
	}
	_ = tx.Commit(ctx)
}

// previewSharedSettings serves POST /api/shared-settings/preview. It returns 202 with a run in
// the "previewing" state; every enrolled device is read in the background and the run becomes
// "previewed" (or failed). The browser polls the run list.
type sharedPreviewRequest struct {
	DeviceID  string   `json:"device_id"`
	DeviceIDs []string `json:"device_ids"`
}

func (a *app) previewSharedSettings(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	var in sharedPreviewRequest
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeError(w, http.StatusBadRequest, "invalid preview request")
			return
		}
	}
	if in.DeviceID != "" && !validUUID(in.DeviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	for _, id := range in.DeviceIDs {
		if !validUUID(id) {
			writeError(w, http.StatusBadRequest, "invalid device ID")
			return
		}
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "settings changes are disabled: server encryption key is not configured")
		return
	}
	profile, err := a.loadSharedProfile(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load shared settings")
		return
	}
	if len(profile) == 0 {
		writeError(w, http.StatusBadRequest, "set at least one shared setting first")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	run, err := a.newSharedRun(r.Context(), "apply", "previewing", user.ID, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the shared settings preview")
		return
	}
	go a.buildSharedPreview(run.ID, key, user.ID, profile, in.DeviceID, in.DeviceIDs)
	writeJSON(w, http.StatusAccepted, run)
}

func (a *app) buildSharedPreview(runID int64, key []byte, userID string, profile []sharedSetting, deviceID string, deviceIDs []string) {
	ctx, cancel := context.WithTimeout(context.Background(), roamingPrepareTimeout)
	defer cancel()
	devices, err := a.loadSharedDevices(ctx)
	if err != nil || len(devices) == 0 {
		a.failSharedRun(runID, userID, "no enrolled devices to preview")
		return
	}
	for i := range devices {
		info, _, _ := a.roamingInventoryInfo(ctx, devices[i].ID)
		devices[i].Variant = info.Variant
	}
	if deviceID != "" || len(deviceIDs) > 0 {
		want := map[string]bool{}
		if deviceID != "" {
			want[deviceID] = true
		}
		for _, id := range deviceIDs {
			want[id] = true
		}
		filtered := devices[:0]
		for _, d := range devices {
			if want[d.ID] {
				filtered = append(filtered, d)
			}
		}
		devices = filtered
		if len(devices) == 0 {
			a.failSharedRun(runID, userID, "no selected device is enrolled")
			return
		}
	}
	rd := make([]roamingDevice, len(devices))
	for i, d := range devices {
		rd[i] = roamingDevice{ID: d.ID, Name: d.Name}
	}
	live := a.readRoamingLiveAll(ctx, rd)
	if _, status, msg := a.completeSharedPreview(ctx, key, userID, runID, devices, profile, live); status != 0 {
		a.failSharedRun(runID, userID, msg)
	}
}

// completeSharedPreview plans the profile against the live configurations and, in one
// transaction, stores every per-device batch preview, finishes the run row and writes the audit
// event. When nothing would change the run ends as nothing_to_do and no batch is stored.
func (a *app) completeSharedPreview(ctx context.Context, key []byte, userID string, runID int64, devices []sharedDevice, profile []sharedSetting, live []roamingLive) (sharedRun, int, string) {
	run := sharedRun{ID: runID, Kind: "apply", Status: "previewed", Entries: []roamingEntry{}, Warnings: []string{}, CreatedAt: time.Now().UTC()}
	byID := map[string]roamingLive{}
	for _, l := range live {
		byID[l.ID] = l
	}
	roles := map[string]string{}
	domains := sharedMobilityDomains(byID)
	type staged struct {
		entry    int
		items    []configBatchItem
		versions map[string]string
	}
	var batches []staged
	for _, d := range devices {
		roles[d.ID] = d.Role
		l := byID[d.ID]
		if l.ReadErr != "" {
			run.Entries = append(run.Entries, roamingEntry{DeviceID: d.ID, DeviceName: d.Name, Variant: variantUnknown, Status: entryUnreadable, Reason: l.ReadErr, Sections: []roamingSectionPlan{}})
			continue
		}
		run.Entries = append(run.Entries, planSharedDeviceWithDomains(d, l.Cfg, profile, domains))
	}
	sortSharedEntries(run.Entries, roles)
	for i, e := range run.Entries {
		if e.Status != entryReady {
			continue
		}
		cfg := byID[e.DeviceID].Cfg
		versions := settingsVersionMap(cfg, key)
		inputs := sharedInputs(e.Items)
		// Preview only checks shape and values; the apply step asks for the disruption
		// acknowledgement after the person has seen which radios restart.
		if _, msg := validateConfigBatchLimits(configBatchRequest{BaseVersions: versions, Changes: inputs, AcknowledgeDisruption: true}, configBatchMaxItems, configBatchMaxGroups); msg != "" {
			return run, http.StatusBadRequest, e.DeviceName + ": " + msg
		}
		items, status, msg := buildConfigBatchItems(cfg, inputs)
		if status != 0 {
			return run, status, e.DeviceName + ": " + msg
		}
		batches = append(batches, staged{entry: i, items: items, versions: versions})
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return run, http.StatusInternalServerError, "could not record the shared settings preview"
	}
	defer tx.Rollback(ctx)
	for _, b := range batches {
		rec, err := insertConfigBatchPreview(ctx, tx, userID, run.Entries[b.entry].DeviceID, b.items, b.versions, false)
		if err != nil {
			return run, http.StatusInternalServerError, "could not record the shared settings preview"
		}
		run.Entries[b.entry].ChangeID = rec.ID
	}
	status := "previewed"
	if len(batches) == 0 {
		status = "nothing_to_do"
	}
	entries, _ := json.Marshal(run.Entries)
	warnings, _ := json.Marshal(run.Warnings)
	err = scanSharedRun(tx.QueryRow(ctx, `UPDATE shared_settings_runs SET status=$2,entries=$3,warnings=$4,created_at=NOW()
		WHERE id=$1 AND status='previewing' RETURNING `+sharedRunColumns, runID, status, entries, warnings), &run)
	if err == nil {
		err = insertAuditEvent(ctx, tx, userID, "shared_settings.preview", "shared_settings", "",
			map[string]any{"run_id": run.ID, "devices": run.deviceIDs(), "changes": len(batches)})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return run, http.StatusInternalServerError, "could not record the shared settings preview"
	}
	annotateSharedRuns([]sharedRun{run})
	return run, 0, ""
}

// applySharedSettings serves POST /api/shared-settings/runs/{run}/apply. It claims the run and
// returns 202; the devices are then changed one at a time in the background.
func (a *app) applySharedSettings(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	runID, ok := pathInt64(r, "run")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid shared settings request")
		return
	}
	var in struct {
		AcknowledgeDisruption bool `json:"acknowledge_disruption"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeError(w, http.StatusBadRequest, "invalid shared settings request")
			return
		}
	}
	user := r.Context().Value(userContextKey).(authUser)
	run, status, msg := a.claimSharedRun(r.Context(), runID, user.ID, in.AcknowledgeDisruption)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	go a.runSharedRun(run.ID, user.ID)
	writeJSON(w, http.StatusAccepted, run)
}

func (a *app) claimSharedRun(ctx context.Context, runID int64, userID string, acknowledgeDisruption bool) (sharedRun, int, string) {
	var run sharedRun
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return run, http.StatusInternalServerError, "could not start the shared settings run"
	}
	defer tx.Rollback(ctx)
	// Same lock as startSharedUndo, so an apply cannot be claimed while an undo is preparing
	// (the undo would restore older backups over the newer values).
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('shared_settings_runs'))`); err != nil {
		return run, http.StatusInternalServerError, "could not start the shared settings run"
	}
	if err = reapSharedRuns(ctx, tx); err != nil {
		return run, http.StatusInternalServerError, "could not start the shared settings run"
	}
	var preparing int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM shared_settings_runs WHERE status='preparing'`).Scan(&preparing); err != nil {
		return run, http.StatusInternalServerError, "could not start the shared settings run"
	}
	if preparing > 0 {
		return run, http.StatusConflict, "an undo is being prepared; wait for it to finish"
	}
	err = scanSharedRun(tx.QueryRow(ctx, `UPDATE shared_settings_runs SET status='applying',started_at=NOW(),applied_by=$2
		WHERE id=$1 AND kind='apply' AND status='previewed' RETURNING `+sharedRunColumns, runID, userID), &run)
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		return run, http.StatusConflict, "another shared settings run is in progress"
	case errors.Is(err, pgx.ErrNoRows):
		return run, http.StatusConflict, "this preview was already used or has expired; preview again"
	case err != nil:
		return run, http.StatusInternalServerError, "could not start the shared settings run"
	}
	for _, e := range run.Entries {
		if e.Status == entryUnreadable {
			return run, http.StatusConflict, e.DeviceName + " could not be read, so its settings are unknown. Fix its connection and preview again."
		}
	}
	ids := run.readyChangeIDs()
	var live int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM config_changes WHERE id=ANY($1) AND status='previewed' AND batch_changes IS NOT NULL`, ids).Scan(&live); err != nil {
		return run, http.StatusInternalServerError, "could not start the shared settings run"
	}
	if live != len(ids) {
		return run, http.StatusConflict, "a per-device preview has expired; preview again"
	}
	if run.Disruptive && !acknowledgeDisruption {
		return run, http.StatusBadRequest, "this Wi-Fi change restarts the radios and disconnects clients; tick the confirmation box"
	}
	if acknowledgeDisruption && len(ids) > 0 {
		if _, err = tx.Exec(ctx, `UPDATE config_changes SET disruption_acknowledged=TRUE WHERE id=ANY($1)`, ids); err != nil {
			return run, http.StatusInternalServerError, "could not start the shared settings run"
		}
	}
	if err = insertAuditEvent(ctx, tx, userID, "shared_settings.apply", "shared_settings", "",
		map[string]any{"run_id": run.ID, "phase": "started", "devices": run.deviceIDs()}); err != nil {
		return run, http.StatusInternalServerError, "could not start the shared settings run"
	}
	if err = tx.Commit(ctx); err != nil {
		return run, http.StatusInternalServerError, "could not start the shared settings run"
	}
	return run, 0, ""
}

// runSharedRun executes a claimed run in the background and records the result.
func (a *app) runSharedRun(runID int64, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), roamingRunTimeout)
	defer cancel()
	var run sharedRun
	if err := scanSharedRun(a.db.QueryRow(ctx, `SELECT `+sharedRunColumns+` FROM shared_settings_runs WHERE id=$1`, runID), &run); err != nil {
		return
	}
	apply := func(ctx context.Context, e roamingEntry) (string, string) {
		batch, status, msg := a.executeConfigChangeBatch(ctx, e.DeviceID, e.ChangeID, userID)
		if status != 0 {
			return "failed", msg
		}
		return batch.Status, batch.Detail
	}
	persist := func(entries []roamingEntry) {
		data, _ := json.Marshal(entries)
		sctx, c := context.WithTimeout(context.Background(), 5*time.Second)
		defer c()
		_, _ = a.db.Exec(sctx, `UPDATE shared_settings_runs SET entries=$2 WHERE id=$1 AND status='applying'`, runID, data)
	}
	status, detail := runRoamingEntries(ctx, run.Entries, apply, persist)
	a.finishSharedRun(runID, userID, run, status, detail)
}

func (a *app) finishSharedRun(runID int64, userID string, run sharedRun, status, detail string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	data, _ := json.Marshal(run.Entries)
	if _, err = tx.Exec(ctx, `UPDATE shared_settings_runs SET status=$2,detail=$3,entries=$4,finished_at=NOW() WHERE id=$1`,
		runID, status, detail, data); err != nil {
		return
	}
	results := []map[string]any{}
	for _, e := range run.Entries {
		results = append(results, map[string]any{"device_id": e.DeviceID, "result": e.Status})
	}
	if err = insertAuditEvent(ctx, tx, userID, "shared_settings."+run.Kind, "shared_settings", "",
		map[string]any{"run_id": runID, "phase": "finished", "status": status, "devices": run.deviceIDs(), "results": results}); err != nil {
		return
	}
	_ = tx.Commit(ctx)
}

// undoSharedSettings serves POST /api/shared-settings/runs/{run}/undo. It returns 202 with an
// undo run in the "preparing" state; in the background each changed device is read again,
// batches that put the backed-up values back are stored and the run starts applying them.
func (a *app) undoSharedSettings(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	runID, ok := pathInt64(r, "run")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid shared settings request")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "settings changes are disabled: server encryption key is not configured")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	source, undo, status, msg := a.startSharedUndo(r.Context(), runID, user.ID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	go a.prepareSharedUndo(undo.ID, key, user.ID, source)
	writeJSON(w, http.StatusAccepted, undo)
}

// startSharedUndo checks that the source run can be undone and stores the preparing undo run.
// An advisory lock makes the check and the insert atomic, so a double click cannot start two
// undos of one run.
func (a *app) startSharedUndo(ctx context.Context, runID int64, userID string) (sharedRun, sharedRun, int, string) {
	var source, undo sharedRun
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return source, undo, http.StatusInternalServerError, "could not start the undo"
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('shared_settings_runs'))`); err != nil {
		return source, undo, http.StatusInternalServerError, "could not start the undo"
	}
	if err = reapSharedRuns(ctx, tx); err != nil {
		return source, undo, http.StatusInternalServerError, "could not start the undo"
	}
	runs, err := queryRunList(ctx, tx)
	if err != nil {
		return source, undo, http.StatusInternalServerError, "could not start the undo"
	}
	found := false
	for _, r := range runs {
		if r.ID == runID && r.Kind == "apply" {
			source, found = r, true
		}
	}
	if !found {
		return source, undo, http.StatusNotFound, "shared settings run not found"
	}
	if !source.CanUndo {
		msg := source.UndoBlocked
		if msg == "" {
			msg = "This run changed no device, so there is nothing to undo."
		}
		return source, undo, http.StatusConflict, msg
	}
	err = scanSharedRun(tx.QueryRow(ctx, `INSERT INTO shared_settings_runs (kind,status,source_run_id,created_by,applied_by)
		VALUES('undo','preparing',$1,$2,$2) RETURNING `+sharedRunColumns, source.ID, userID), &undo)
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return source, undo, http.StatusInternalServerError, "could not start the undo"
	}
	return source, undo, 0, ""
}

// prepareSharedUndo reads the changed devices, stores the undo batches and, on success, runs
// them. An unreachable device ends the run before anything changes.
func (a *app) prepareSharedUndo(undoID int64, key []byte, userID string, source sharedRun) {
	ctx, cancel := context.WithTimeout(context.Background(), roamingPrepareTimeout)
	var devices []roamingDevice
	for _, e := range source.Entries {
		if e.Status == entryApplied {
			devices = append(devices, roamingDevice{ID: e.DeviceID, Name: e.DeviceName})
		}
	}
	live := a.readRoamingLiveAll(ctx, devices)
	for _, l := range live {
		if l.ReadErr != "" {
			cancel()
			a.failSharedRun(undoID, userID, l.Name+" could not be reached, so nothing was undone. "+l.ReadErr)
			return
		}
	}
	_, status, msg := a.completeSharedUndo(ctx, key, userID, undoID, source, live)
	cancel()
	if status != 0 {
		a.failSharedRun(undoID, userID, msg)
		return
	}
	a.runSharedRun(undoID, userID)
}

func (a *app) completeSharedUndo(ctx context.Context, key []byte, userID string, undoID int64, source sharedRun, live []roamingLive) (sharedRun, int, string) {
	cfgs := map[string]uciConfig{}
	for _, l := range live {
		cfgs[l.ID] = l.Cfg
	}
	run := sharedRun{ID: undoID, Kind: "undo", Status: "applying", SourceRunID: &source.ID, Entries: []roamingEntry{}, Warnings: []string{}}
	type staged struct {
		entry    int
		items    []configBatchItem
		versions map[string]string
	}
	var batches []staged
	for _, e := range source.Entries {
		if e.Status != entryApplied {
			continue
		}
		cfg := cfgs[e.DeviceID]
		undo := roamingEntry{DeviceID: e.DeviceID, DeviceName: e.DeviceName, Variant: variantUnknown, Sections: []roamingSectionPlan{}}
		items, warns := planSharedUndo(e, cfg)
		run.Warnings = append(run.Warnings, warns...)
		undo.Items = items
		if len(items) == 0 {
			undo.Status = entryUnchanged
			run.Entries = append(run.Entries, undo)
			continue
		}
		undo.Status = entryReady
		versions := settingsVersionMap(cfg, key)
		inputs := sharedInputs(items)
		if _, msg := validateConfigBatchLimits(configBatchRequest{BaseVersions: versions, Changes: inputs}, configBatchMaxItems, configBatchMaxGroups); msg != "" {
			return run, http.StatusConflict, e.DeviceName + ": the original values cannot be restored (" + msg + ")"
		}
		built, status, msg := buildConfigBatchItems(cfg, inputs)
		if status != 0 {
			return run, status, e.DeviceName + ": " + msg
		}
		run.Entries = append(run.Entries, undo)
		batches = append(batches, staged{entry: len(run.Entries) - 1, items: built, versions: versions})
	}
	if len(batches) == 0 {
		return run, http.StatusConflict, "every option is already at its original value; nothing to undo"
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return run, http.StatusInternalServerError, "could not start the undo"
	}
	defer tx.Rollback(ctx)
	if err = reapSharedRuns(ctx, tx); err != nil {
		return run, http.StatusInternalServerError, "could not start the undo"
	}
	for _, b := range batches {
		// The person already asked to undo, so a radio restart is acknowledged here; the
		// apply path for a normal fleet profile still asks separately.
		rec, err := insertConfigBatchPreview(ctx, tx, userID, run.Entries[b.entry].DeviceID, b.items, b.versions, true)
		if err != nil {
			return run, http.StatusInternalServerError, "could not start the undo"
		}
		run.Entries[b.entry].ChangeID = rec.ID
	}
	entries, _ := json.Marshal(run.Entries)
	warnings, _ := json.Marshal(run.Warnings)
	err = scanSharedRun(tx.QueryRow(ctx, `UPDATE shared_settings_runs SET status='applying',entries=$2,warnings=$3,started_at=NOW()
		WHERE id=$1 AND status='preparing' RETURNING `+sharedRunColumns, undoID, entries, warnings), &run)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return run, http.StatusConflict, "another shared settings run is in progress"
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, userID, "shared_settings.undo", "shared_settings", "",
			map[string]any{"run_id": run.ID, "source_run_id": source.ID, "phase": "started", "devices": run.deviceIDs()})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return run, http.StatusInternalServerError, "could not start the undo"
	}
	return run, 0, ""
}

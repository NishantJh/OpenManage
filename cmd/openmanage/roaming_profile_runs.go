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

// Roaming profile runs (plan.md Section 12, R1). Admin-only. A preview reads each access point
// that carries the SSID over verified SSH, stores one ordinary settings-batch preview per access
// point (with its own base-version check) and one run row holding the plan and the backup of
// every option that changes. Apply and undo then run those batches one access point at a time
// through the existing batch engine: rpcd session, staged UCI, apply with the 60 s rollback,
// read-back over a fresh SSH connection, confirm, audit. The first failed or rolled-back access
// point stops the run, so the network never loses all its access points at once.
//
// Network targets: the enrolled devices that carry the SSID (SSH, port 22, pinned host key).
// Package and free-space data come from the stored firmware inventory, not a new device read.

const (
	roamingRunBodyLimit = 4 * 1024
	roamingRunTimeout   = 45 * time.Minute
	roamingRunStaleness = 50 * time.Minute
	roamingReadTimeout  = 45 * time.Second
	roamingRunListLimit = 50
)

type roamingRun struct {
	ID             int64          `json:"id"`
	Kind           string         `json:"kind"`
	SSID           string         `json:"ssid"`
	Status         string         `json:"status"`
	MobilityDomain string         `json:"mobility_domain"`
	SourceRunID    *int64         `json:"source_run_id,omitempty"`
	Entries        []roamingEntry `json:"entries"`
	Warnings       []string       `json:"warnings"`
	Detail         string         `json:"detail"`
	CreatedAt      time.Time      `json:"created_at"`
	StartedAt      *time.Time     `json:"started_at"`
	FinishedAt     *time.Time     `json:"finished_at"`
	Undone         bool           `json:"undone"`
	CanUndo        bool           `json:"can_undo"`
	UndoBlocked    string         `json:"undo_blocked_reason,omitempty"`
}

const roamingRunColumns = `id, kind, ssid, status, mobility_domain, source_run_id, entries, warnings, detail, created_at, started_at, finished_at`

func scanRoamingRun(row pgx.Row, r *roamingRun) error {
	var entries, warnings []byte
	if err := row.Scan(&r.ID, &r.Kind, &r.SSID, &r.Status, &r.MobilityDomain, &r.SourceRunID, &entries, &warnings, &r.Detail,
		&r.CreatedAt, &r.StartedAt, &r.FinishedAt); err != nil {
		return err
	}
	if err := json.Unmarshal(entries, &r.Entries); err != nil {
		return err
	}
	return json.Unmarshal(warnings, &r.Warnings)
}

func validRoamingSSID(ssid string) bool {
	return len(ssid) >= 1 && len(ssid) <= 32 && strings.IndexFunc(ssid, func(r rune) bool { return r < 0x20 || r == 0x7f }) < 0
}

func (r roamingRun) readyChangeIDs() []int64 {
	var ids []int64
	for _, e := range r.Entries {
		if e.Status == entryReady && e.ChangeID > 0 {
			ids = append(ids, e.ChangeID)
		}
	}
	return ids
}

func (r roamingRun) deviceIDs() []string {
	ids := []string{}
	for _, e := range r.Entries {
		ids = append(ids, e.DeviceID)
	}
	return ids
}

// reapRoamingRuns expires old previews and fails runs interrupted by a restart. The device's
// own rollback timer has already restored any access point that was mid-apply.
func reapRoamingRuns(ctx context.Context, q interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}) error {
	if _, err := q.Exec(ctx, `UPDATE roaming_profile_runs SET status='expired',finished_at=NOW()
		WHERE status='previewed' AND created_at < NOW() - ($1 * INTERVAL '1 second')`, int(changePreviewTTL.Seconds())); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `UPDATE roaming_profile_runs SET status='failed',finished_at=NOW(),
		detail='interrupted while applying; check each access point'
		WHERE status='applying' AND COALESCE(started_at,created_at) < NOW() - ($1 * INTERVAL '1 second')`, int(roamingRunStaleness.Seconds()))
	return err
}

// annotateRoamingRuns marks which applied runs have been undone and which can be undone now.
// Runs are newest first. An older run cannot be undone while a newer one for the same network
// is still in effect, because its backup would overwrite the newer values.
func annotateRoamingRuns(runs []roamingRun) {
	undone := map[int64]bool{}
	running := false
	for _, r := range runs {
		if r.Kind == "undo" && r.Status == "applied" && r.SourceRunID != nil {
			undone[*r.SourceRunID] = true
		}
		if r.Status == "applying" {
			running = true
		}
	}
	newerActive := map[string]bool{}
	for i := range runs {
		r := &runs[i]
		if r.Kind != "apply" || (r.Status != "applied" && r.Status != "partial") {
			continue
		}
		hasApplied := false
		for _, e := range r.Entries {
			if e.Status == entryApplied {
				hasApplied = true
			}
		}
		if !hasApplied {
			continue
		}
		r.Undone = undone[r.ID]
		switch {
		case r.Undone:
			r.UndoBlocked = "This profile was already undone."
		case running:
			r.UndoBlocked = "Another roaming profile run is in progress."
		case newerActive[r.SSID]:
			r.UndoBlocked = "A newer roaming profile run for this network is still in effect; undo that one first."
		default:
			r.CanUndo = true
		}
		if !r.Undone {
			newerActive[r.SSID] = true
		}
	}
}

func (a *app) loadRoamingRuns(ctx context.Context) ([]roamingRun, error) {
	if err := reapRoamingRuns(ctx, a.db); err != nil {
		return nil, err
	}
	rows, err := a.db.Query(ctx, `SELECT `+roamingRunColumns+` FROM roaming_profile_runs ORDER BY created_at DESC, id DESC LIMIT $1`, roamingRunListLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []roamingRun{}
	for rows.Next() {
		var r roamingRun
		if err := scanRoamingRun(rows, &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	annotateRoamingRuns(out)
	return out, nil
}

// listRoamingRuns serves GET /api/wifi/roaming-profile/runs.
func (a *app) listRoamingRuns(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	runs, err := a.loadRoamingRuns(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load roaming profile history")
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

// roamingInventoryInfo takes the Wi-Fi package and free space from the newest stored firmware
// inventory. It makes no device read.
func (a *app) roamingInventoryInfo(ctx context.Context, deviceID string) (wifiPackageInfo, *time.Time, *roamingSpace) {
	var inv firmwareInventory
	err := scanFirmwareInventory(a.db.QueryRow(ctx, `SELECT `+firmwareInventoryColumns+`
		FROM firmware_inventories WHERE device_id=$1 ORDER BY captured_at DESC, id DESC LIMIT 1`, deviceID), &inv)
	if err != nil {
		return wifiPackageInfo{Variant: variantUnknown}, nil, nil
	}
	names := make([]string, 0, len(inv.Manifest.Packages))
	for _, p := range inv.Manifest.Packages {
		names = append(names, p.Name)
	}
	var space *roamingSpace
	if inv.Manifest.OverlayTotalKB > 0 || inv.Manifest.MemTotalKB > 0 {
		space = &roamingSpace{FlashFreeKB: inv.Manifest.OverlayFreeKB, FlashTotalKB: inv.Manifest.OverlayTotalKB, TmpFreeKB: inv.Manifest.MemAvailableKB}
	}
	at := inv.CapturedAt
	return classifyHostapd(names), &at, space
}

// readRoamingLive reads one access point's live configuration over verified SSH.
func (a *app) readRoamingLive(ctx context.Context, id, name string) roamingLive {
	l := roamingLive{ID: id, Name: name}
	l.Pkg, l.InventoryAt, l.Space = a.roamingInventoryInfo(ctx, id)
	cctx, cancel := context.WithTimeout(ctx, roamingReadTimeout)
	defer cancel()
	_, cfg, err := readDeviceUCIExport(cctx, a, id)
	if err != nil {
		_, msg := settingsReadError(err)
		l.ReadErr = "It could not be read: " + msg + "."
		return l
	}
	l.Cfg = cfg
	return l
}

// previewRoamingProfile serves POST /api/wifi/roaming-profile/preview.
func (a *app) previewRoamingProfile(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	var in struct {
		SSID string `json:"ssid"`
	}
	if err := decodeJSONBody(w, r, roamingRunBodyLimit, &in); err != nil || !validRoamingSSID(in.SSID) {
		writeError(w, http.StatusBadRequest, "choose a Wi-Fi network name")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "settings changes are disabled: server encryption key is not configured")
		return
	}
	ctx := r.Context()
	devices, status, msg := a.loadRoamingDevices(ctx, key)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	var live []roamingLive
	var extra []string
	for _, d := range devices {
		if d.Cfg == nil {
			extra = append(extra, d.Name+" has no saved snapshot, so it could not be checked. Take a snapshot and preview again if it carries this network.")
			continue
		}
		if len(apSectionsFor(d.Cfg, in.SSID)) == 0 {
			continue
		}
		live = append(live, a.readRoamingLive(ctx, d.ID, d.Name))
	}
	if len(live) == 0 {
		writeError(w, http.StatusBadRequest, "no access point with a saved snapshot offers a network with that name")
		return
	}
	user := ctx.Value(userContextKey).(authUser)
	run, status, msg := a.createRoamingPreview(ctx, key, user.ID, in.SSID, live, extra)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func settingsVersionMap(cfg uciConfig, key []byte) map[string]string {
	out := map[string]string{}
	for pkg, sp := range groupSettings(cfg, key) {
		out[pkg] = sp.Version
	}
	return out
}

// createRoamingPreview plans the profile and, when something would change, stores every
// per-access-point batch preview, the run row and the audit event in one transaction. When
// nothing would change it stores nothing and returns an in-memory run with id 0.
func (a *app) createRoamingPreview(ctx context.Context, key []byte, userID, ssid string, live []roamingLive, extra []string) (roamingRun, int, string) {
	plan := buildRoamingPlan(ssid, live)
	plan.Warnings = append(plan.Warnings, extra...)
	run := roamingRun{Kind: "apply", SSID: ssid, Status: "previewed", MobilityDomain: plan.MobilityDomain,
		Entries: plan.Entries, Warnings: plan.Warnings, CreatedAt: time.Now().UTC()}
	cfgs := map[string]uciConfig{}
	for _, l := range live {
		cfgs[l.ID] = l.Cfg
	}
	type staged struct {
		entry    int
		items    []configBatchItem
		versions map[string]string
	}
	var batches []staged
	for i, e := range run.Entries {
		if e.Status != entryReady {
			continue
		}
		cfg := cfgs[e.DeviceID]
		versions := settingsVersionMap(cfg, key)
		inputs := roamingInputs(e.Sections)
		req := configBatchRequest{BaseVersions: versions, Changes: inputs, AcknowledgeDisruption: true}
		if _, msg := validateConfigBatchLimits(req, roamingBatchMaxItems, roamingBatchMaxGroups); msg != "" {
			return run, http.StatusBadRequest, e.DeviceName + ": " + msg
		}
		items, status, msg := buildConfigBatchItems(cfg, inputs)
		if status != 0 {
			return run, status, e.DeviceName + ": " + msg
		}
		batches = append(batches, staged{entry: i, items: items, versions: versions})
	}
	if len(batches) == 0 {
		run.Status = "nothing_to_do"
		return run, 0, ""
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return run, http.StatusInternalServerError, "could not record the roaming profile preview"
	}
	defer tx.Rollback(ctx)
	for _, b := range batches {
		// The tickbox comes at apply time, so the batch is stored unacknowledged; the
		// engine refuses to run it until the apply step records the acknowledgement.
		rec, err := insertConfigBatchPreview(ctx, tx, userID, run.Entries[b.entry].DeviceID, b.items, b.versions, false)
		if err != nil {
			return run, http.StatusInternalServerError, "could not record the roaming profile preview"
		}
		run.Entries[b.entry].ChangeID = rec.ID
	}
	entries, _ := json.Marshal(run.Entries)
	warnings, _ := json.Marshal(run.Warnings)
	err = scanRoamingRun(tx.QueryRow(ctx, `INSERT INTO roaming_profile_runs (kind,ssid,status,mobility_domain,entries,warnings,created_by)
		VALUES('apply',$1,'previewed',$2,$3,$4,$5) RETURNING `+roamingRunColumns, ssid, run.MobilityDomain, entries, warnings, userID), &run)
	if err == nil {
		err = insertAuditEvent(ctx, tx, userID, "wifi.roaming_profile.preview", "wifi_network", ssid,
			map[string]any{"run_id": run.ID, "ssid": ssid, "mobility_domain": run.MobilityDomain, "devices": run.deviceIDs(), "changes": len(batches)})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return run, http.StatusInternalServerError, "could not record the roaming profile preview"
	}
	annotateRoamingRuns([]roamingRun{run})
	return run, 0, ""
}

type roamingAckRequest struct {
	AcknowledgeReconnect bool `json:"acknowledge_reconnect"`
}

// applyRoamingProfile serves POST /api/wifi/roaming-profile/{run}/apply. It claims the run and
// returns 202; the access points are then changed one at a time in the background and the
// browser polls the run list.
func (a *app) applyRoamingProfile(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	runID, ok := pathInt64(r, "run")
	var in roamingAckRequest
	if !ok || decodeJSONBody(w, r, roamingRunBodyLimit, &in) != nil {
		writeError(w, http.StatusBadRequest, "invalid roaming profile request")
		return
	}
	if !in.AcknowledgeReconnect {
		writeError(w, http.StatusBadRequest, "confirm that each access point's Wi-Fi restarts briefly and devices reconnect")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	run, status, msg := a.claimRoamingRun(r.Context(), runID, user.ID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	go a.runRoamingRun(run.ID, user.ID)
	writeJSON(w, http.StatusAccepted, run)
}

func (a *app) claimRoamingRun(ctx context.Context, runID int64, userID string) (roamingRun, int, string) {
	var run roamingRun
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return run, http.StatusInternalServerError, "could not start the roaming profile"
	}
	defer tx.Rollback(ctx)
	if err = reapRoamingRuns(ctx, tx); err != nil {
		return run, http.StatusInternalServerError, "could not start the roaming profile"
	}
	err = scanRoamingRun(tx.QueryRow(ctx, `UPDATE roaming_profile_runs SET status='applying',started_at=NOW(),applied_by=$2
		WHERE id=$1 AND kind='apply' AND status='previewed' RETURNING `+roamingRunColumns, runID, userID), &run)
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		return run, http.StatusConflict, "another roaming profile run is in progress"
	case errors.Is(err, pgx.ErrNoRows):
		return run, http.StatusConflict, "this preview was already used or has expired; preview the roaming profile again"
	case err != nil:
		return run, http.StatusInternalServerError, "could not start the roaming profile"
	}
	ids := run.readyChangeIDs()
	tag, err := tx.Exec(ctx, `UPDATE config_changes SET disruption_acknowledged=TRUE
		WHERE id=ANY($1) AND status='previewed' AND batch_changes IS NOT NULL`, ids)
	if err != nil {
		return run, http.StatusInternalServerError, "could not start the roaming profile"
	}
	if int(tag.RowsAffected()) != len(ids) {
		return run, http.StatusConflict, "a per-access-point preview has expired; preview the roaming profile again"
	}
	if err = insertAuditEvent(ctx, tx, userID, "wifi.roaming_profile.apply", "wifi_network", run.SSID,
		map[string]any{"run_id": run.ID, "ssid": run.SSID, "phase": "started", "devices": run.deviceIDs(), "reconnect_acknowledged": true}); err != nil {
		return run, http.StatusInternalServerError, "could not start the roaming profile"
	}
	if err = tx.Commit(ctx); err != nil {
		return run, http.StatusInternalServerError, "could not start the roaming profile"
	}
	return run, 0, ""
}

// roamingApplyFunc applies one access point's stored batch and returns the batch outcome
// ("applied", "failed" or "rolled_back") with a short sanitized detail.
type roamingApplyFunc func(ctx context.Context, e roamingEntry) (string, string)

// runRoamingEntries applies the ready entries strictly one after another and stops at the
// first one that does not end as applied. Later entries are marked not attempted.
func runRoamingEntries(ctx context.Context, entries []roamingEntry, apply roamingApplyFunc, persist func([]roamingEntry)) (string, string) {
	applied := 0
	var stoppedAt string
	for i := range entries {
		e := &entries[i]
		if e.Status != entryReady {
			continue
		}
		if stoppedAt != "" || ctx.Err() != nil {
			e.Status = entryNotAttempted
			e.Detail = "Not attempted because an earlier access point did not finish."
			continue
		}
		outcome, detail := apply(ctx, *e)
		e.Detail = detail
		switch outcome {
		case "applied":
			e.Status = entryApplied
			applied++
		case "rolled_back":
			e.Status = entryRolledBack
			stoppedAt = e.DeviceName
		default:
			e.Status = entryFailed
			stoppedAt = e.DeviceName
		}
		persist(entries)
	}
	switch {
	case stoppedAt == "":
		return "applied", "All access points finished."
	case applied > 0:
		return "partial", "Stopped at " + stoppedAt + "; " + countAPs(applied) + " finished before it. Remaining access points were not changed."
	}
	return "failed", "Stopped at " + stoppedAt + "; no access point was changed."
}

func countAPs(n int) string {
	if n == 1 {
		return "1 access point"
	}
	return strconv.Itoa(n) + " access points"
}

// runRoamingRun executes a claimed run in the background and records the result.
func (a *app) runRoamingRun(runID int64, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), roamingRunTimeout)
	defer cancel()
	var run roamingRun
	if err := scanRoamingRun(a.db.QueryRow(ctx, `SELECT `+roamingRunColumns+` FROM roaming_profile_runs WHERE id=$1`, runID), &run); err != nil {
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
		_, _ = a.db.Exec(sctx, `UPDATE roaming_profile_runs SET entries=$2 WHERE id=$1 AND status='applying'`, runID, data)
	}
	status, detail := runRoamingEntries(ctx, run.Entries, apply, persist)
	a.finishRoamingRun(runID, userID, run, status, detail)
}

func (a *app) finishRoamingRun(runID int64, userID string, run roamingRun, status, detail string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	data, _ := json.Marshal(run.Entries)
	if _, err = tx.Exec(ctx, `UPDATE roaming_profile_runs SET status=$2,detail=$3,entries=$4,finished_at=NOW() WHERE id=$1`,
		runID, status, detail, data); err != nil {
		return
	}
	results := []map[string]any{}
	for _, e := range run.Entries {
		results = append(results, map[string]any{"device_id": e.DeviceID, "result": e.Status})
	}
	if err = insertAuditEvent(ctx, tx, userID, "wifi.roaming_profile."+run.Kind, "wifi_network", run.SSID,
		map[string]any{"run_id": runID, "ssid": run.SSID, "phase": "finished", "status": status, "devices": run.deviceIDs(), "results": results}); err != nil {
		return
	}
	_ = tx.Commit(ctx)
}

// undoRoamingProfile serves POST /api/wifi/roaming-profile/{run}/undo. It reads each changed
// access point again, builds batches that put the backed-up values back (deleting options that
// were absent), stores them as an undo run and starts applying them one at a time.
func (a *app) undoRoamingProfile(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	runID, ok := pathInt64(r, "run")
	var in roamingAckRequest
	if !ok || decodeJSONBody(w, r, roamingRunBodyLimit, &in) != nil {
		writeError(w, http.StatusBadRequest, "invalid roaming profile request")
		return
	}
	if !in.AcknowledgeReconnect {
		writeError(w, http.StatusBadRequest, "confirm that each access point's Wi-Fi restarts briefly and devices reconnect")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "settings changes are disabled: server encryption key is not configured")
		return
	}
	ctx := r.Context()
	runs, err := a.loadRoamingRuns(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load roaming profile history")
		return
	}
	var source *roamingRun
	for i := range runs {
		if runs[i].ID == runID {
			source = &runs[i]
		}
	}
	if source == nil || source.Kind != "apply" {
		writeError(w, http.StatusNotFound, "roaming profile run not found")
		return
	}
	if !source.CanUndo {
		msg := source.UndoBlocked
		if msg == "" {
			msg = "This run changed no access point, so there is nothing to undo."
		}
		writeError(w, http.StatusConflict, msg)
		return
	}
	user := ctx.Value(userContextKey).(authUser)
	var live []roamingLive
	for _, e := range source.Entries {
		if e.Status != entryApplied {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, roamingReadTimeout)
		_, cfg, err := readDeviceUCIExport(cctx, a, e.DeviceID)
		cancel()
		if err != nil {
			_, msg := settingsReadError(err)
			writeError(w, http.StatusBadGateway, e.DeviceName+" could not be reached, so nothing was undone: "+msg)
			return
		}
		live = append(live, roamingLive{ID: e.DeviceID, Name: e.DeviceName, Cfg: cfg})
	}
	run, status, msg := a.createRoamingUndo(ctx, key, user.ID, *source, live)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	go a.runRoamingRun(run.ID, user.ID)
	writeJSON(w, http.StatusAccepted, run)
}

// createRoamingUndo builds the undo batches from the source run's backup and the live
// configuration and stores them with a run that starts in the applying state.
func (a *app) createRoamingUndo(ctx context.Context, key []byte, userID string, source roamingRun, live []roamingLive) (roamingRun, int, string) {
	cfgs := map[string]uciConfig{}
	for _, l := range live {
		cfgs[l.ID] = l.Cfg
	}
	run := roamingRun{Kind: "undo", SSID: source.SSID, Status: "applying", MobilityDomain: source.MobilityDomain,
		SourceRunID: &source.ID, Entries: []roamingEntry{}, Warnings: []string{}}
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
		undo := roamingEntry{DeviceID: e.DeviceID, DeviceName: e.DeviceName, Variant: e.Variant, Package: e.Package, Sections: []roamingSectionPlan{}}
		sections, warns := planRoamingUndo(e, cfg)
		run.Warnings = append(run.Warnings, warns...)
		undo.Sections = append(undo.Sections, sections...)
		if len(sections) == 0 {
			undo.Status = entryUnchanged
			run.Entries = append(run.Entries, undo)
			continue
		}
		undo.Status = entryReady
		versions := settingsVersionMap(cfg, key)
		inputs := roamingInputs(sections)
		req := configBatchRequest{BaseVersions: versions, Changes: inputs, AcknowledgeDisruption: true}
		if _, msg := validateConfigBatchLimits(req, roamingBatchMaxItems, roamingBatchMaxGroups); msg != "" {
			return run, http.StatusConflict, e.DeviceName + ": the original values cannot be restored through the typed settings workflow (" + msg + ")"
		}
		items, status, msg := buildConfigBatchItems(cfg, inputs)
		if status != 0 {
			return run, status, e.DeviceName + ": " + msg
		}
		run.Entries = append(run.Entries, undo)
		batches = append(batches, staged{entry: len(run.Entries) - 1, items: items, versions: versions})
	}
	if len(batches) == 0 {
		return run, http.StatusConflict, "every option is already at its original value; nothing to undo"
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return run, http.StatusInternalServerError, "could not start the undo"
	}
	defer tx.Rollback(ctx)
	if err = reapRoamingRuns(ctx, tx); err != nil {
		return run, http.StatusInternalServerError, "could not start the undo"
	}
	for _, b := range batches {
		rec, err := insertConfigBatchPreview(ctx, tx, userID, run.Entries[b.entry].DeviceID, b.items, b.versions, true)
		if err != nil {
			return run, http.StatusInternalServerError, "could not start the undo"
		}
		run.Entries[b.entry].ChangeID = rec.ID
	}
	entries, _ := json.Marshal(run.Entries)
	warnings, _ := json.Marshal(run.Warnings)
	err = scanRoamingRun(tx.QueryRow(ctx, `INSERT INTO roaming_profile_runs
		(kind,ssid,status,mobility_domain,source_run_id,entries,warnings,created_by,applied_by,started_at)
		VALUES('undo',$1,'applying',$2,$3,$4,$5,$6,$6,NOW()) RETURNING `+roamingRunColumns,
		source.SSID, source.MobilityDomain, source.ID, entries, warnings, userID), &run)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return run, http.StatusConflict, "another roaming profile run is in progress"
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, userID, "wifi.roaming_profile.undo", "wifi_network", source.SSID,
			map[string]any{"run_id": run.ID, "source_run_id": source.ID, "ssid": source.SSID, "phase": "started",
				"devices": run.deviceIDs(), "reconnect_acknowledged": true})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return run, http.StatusInternalServerError, "could not start the undo"
	}
	return run, 0, ""
}

func pathInt64(r *http.Request, name string) (int64, bool) {
	v := r.PathValue(name)
	var n int64
	if v == "" || len(v) > 18 {
		return 0, false
	}
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int64(c-'0')
	}
	return n, n > 0
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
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
// The package list and free space are read live in the same SSH session as the configuration, so
// a suggestion never relies on a firmware inventory that may be older than the device.

const (
	roamingRunBodyLimit = 4 * 1024
	roamingRunTimeout   = 45 * time.Minute
	roamingRunStaleness = 50 * time.Minute
	// One device read covers the SSH dial, the UCI export and (for the roaming preview) the
	// read-only package inventory; 45 s was too tight for a slow but healthy AP.
	roamingReadTimeout = 70 * time.Second
	// roamingPrepareTimeout is the aggregate budget for reading every access point in a
	// preview or undo preparation; it is independent of the HTTP request.
	roamingPrepareTimeout  = 5 * time.Minute
	roamingReadConcurrency = 4
	roamingRunListLimit    = 50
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
	if _, err := q.Exec(ctx, `UPDATE roaming_profile_runs SET status='failed',finished_at=NOW(),
		detail='interrupted while preparing; preview again'
		WHERE status IN ('previewing','preparing') AND created_at < NOW() - ($1 * INTERVAL '1 second')`, int((2 * roamingPrepareTimeout).Seconds())); err != nil {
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
		if r.Status == "applying" || r.Status == "preparing" {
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

// readRoamingLive reads one access point's live configuration and, in the same verified SSH
// session, its installed package list and free space. The package data decides whether 802.11v is
// offered, so it must come from the device itself; a stored inventory can be older than a package
// swap and would produce a wrong suggestion. The extra command is read-only.
func (a *app) readRoamingLive(ctx context.Context, id, name string, withPackages bool) roamingLive {
	l := roamingLive{ID: id, Name: name, Pkg: wifiPackageInfo{Variant: variantUnknown}}
	cctx, cancel := context.WithTimeout(ctx, roamingReadTimeout)
	defer cancel()
	target, err := a.loadDeviceTarget(cctx, id)
	if err != nil {
		_, msg := settingsReadError(err)
		l.ReadErr = "It could not be read: " + msg + "."
		return l
	}
	session, err := openDeviceSession(cctx, target, changeStepTimeout)
	if err != nil {
		l.ReadErr = "It could not be read: could not open a verified SSH session to the device."
		return l
	}
	defer session.Close()
	cfg, err := exportDeviceConfig(session)
	if err != nil {
		_, msg := settingsReadError(err)
		l.ReadErr = "It could not be read: " + msg + "."
		return l
	}
	l.Cfg = cfg
	if withPackages {
		inv := session.run(firmwareInventoryOperation)
		if inv.Status != "ok" {
			if cctx.Err() != nil {
				l.PkgReadErr = "The Wi-Fi package read ran out of time, so fast-roaming support cannot be confirmed."
			} else {
				l.PkgReadErr = "The Wi-Fi package could not be read from this access point, so fast-roaming support cannot be confirmed."
			}
		} else {
			pkg, space, msg := roamingPackageFromInventory(inv.Output)
			l.Pkg, l.Space, l.PkgReadErr = pkg, space, msg
			at := time.Now().UTC()
			l.InventoryAt = &at
		}
	}
	l.NrsyncdInstalled = a.readNrsyncdStatus(cctx, id)
	return l
}

// roamingPackageFromInventory turns a live firmware-inventory output into the package variant and
// free-space numbers the roaming plan uses. A parse problem is returned as the user-facing reason
// for a skipped entry, never as a package suggestion.
func roamingPackageFromInventory(output string) (wifiPackageInfo, *roamingSpace, string) {
	manifest, err := parseFirmwareInventory(output)
	if err != nil {
		return wifiPackageInfo{Variant: variantUnknown}, nil, "The Wi-Fi package list from this access point could not be understood, so fast-roaming support cannot be confirmed."
	}
	names := make([]string, 0, len(manifest.Packages))
	for _, p := range manifest.Packages {
		names = append(names, p.Name)
	}
	var space *roamingSpace
	if manifest.OverlayTotalKB > 0 || manifest.MemTotalKB > 0 {
		space = &roamingSpace{FlashFreeKB: manifest.OverlayFreeKB, FlashTotalKB: manifest.OverlayTotalKB, TmpFreeKB: manifest.MemAvailableKB}
	}
	return classifyHostapd(names), space, ""
}

// newRoamingRun stores a run row in a transient state (previewing or preparing) so the
// browser has something to poll while the access points are read in the background.
func (a *app) newRoamingRun(ctx context.Context, kind, ssid, status, userID string, source *int64) (roamingRun, error) {
	var run roamingRun
	err := scanRoamingRun(a.db.QueryRow(ctx, `INSERT INTO roaming_profile_runs (kind,ssid,status,source_run_id,created_by)
		VALUES($1,$2,$3,$4,$5) RETURNING `+roamingRunColumns, kind, ssid, status, source, userID), &run)
	return run, err
}

// failRoamingRun ends a run that could not be prepared.
func (a *app) failRoamingRun(runID int64, detail string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = a.db.Exec(ctx, `UPDATE roaming_profile_runs SET status='failed',detail=$2,finished_at=NOW()
		WHERE id=$1 AND status IN ('previewing','preparing')`, runID, detail)
}

// readRoamingLiveAll reads the given devices over verified SSH with bounded concurrency. The
// caller's context carries the aggregate budget; each read also has its own timeout.
func (a *app) readRoamingLiveAll(ctx context.Context, devices []roamingDevice, withPackages bool) []roamingLive {
	out := make([]roamingLive, len(devices))
	sem := make(chan struct{}, roamingReadConcurrency)
	var wg sync.WaitGroup
	for i, d := range devices {
		wg.Add(1)
		go func(i int, d roamingDevice) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
				out[i] = a.readRoamingLive(ctx, d.ID, d.Name, withPackages)
			case <-ctx.Done():
				out[i] = roamingLive{ID: d.ID, Name: d.Name, ReadErr: "It could not be read: the time limit for reading access points ended."}
			}
		}(i, d)
	}
	wg.Wait()
	return out
}

// previewRoamingProfile serves POST /api/wifi/roaming-profile/preview. It returns 202 with a
// run in the "previewing" state; the live configuration of every enrolled device is read in
// the background (membership is decided from the live configuration, never from snapshots)
// and the run becomes "previewed" (or failed). The browser polls the run list.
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
	user := r.Context().Value(userContextKey).(authUser)
	run, err := a.newRoamingRun(r.Context(), "apply", in.SSID, "previewing", user.ID, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the roaming profile preview")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), roamingPrepareTimeout)
		defer cancel()
		a.buildRoamingPreview(ctx, run.ID, key, user.ID, in.SSID)
	}()
	writeJSON(w, http.StatusAccepted, run)
}

// buildRoamingPreview reads every enrolled device, plans, and completes the run. The caller
// owns the time budget so the same work can run inside a larger server-side preview.
func (a *app) buildRoamingPreview(ctx context.Context, runID int64, key []byte, userID, ssid string) {
	devices, status, msg := a.loadRoamingDevices(ctx, key)
	if status != 0 {
		a.failRoamingRun(runID, msg)
		return
	}
	live := a.readRoamingLiveAll(ctx, devices, true)
	if _, status, msg := a.completeRoamingPreview(ctx, key, userID, runID, ssid, live); status != 0 {
		a.failRoamingRun(runID, msg)
	}
}

func settingsVersionMap(cfg uciConfig, key []byte) map[string]string {
	out := map[string]string{}
	for pkg, sp := range groupSettings(cfg, key) {
		out[pkg] = sp.Version
	}
	return out
}

// completeRoamingPreview plans the profile from the live configurations and, in one
// transaction, stores every per-access-point batch preview, finishes the run row and writes
// the audit event. When no access point carries the SSID the run fails with a message; when
// nothing would change it ends as nothing_to_do and no batch is stored.
func (a *app) completeRoamingPreview(ctx context.Context, key []byte, userID string, runID int64, ssid string, live []roamingLive) (roamingRun, int, string) {
	plan := buildRoamingPlan(ssid, live)
	run := roamingRun{ID: runID, Kind: "apply", SSID: ssid, Status: "previewed", MobilityDomain: plan.MobilityDomain,
		Entries: plan.Entries, Warnings: plan.Warnings, CreatedAt: time.Now().UTC()}
	if len(run.Entries) == 0 {
		return run, http.StatusBadRequest, "no access point offers a network with that name"
	}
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
	status := "previewed"
	if len(batches) == 0 {
		status = "nothing_to_do"
	}
	entries, _ := json.Marshal(run.Entries)
	warnings, _ := json.Marshal(run.Warnings)
	err = scanRoamingRun(tx.QueryRow(ctx, `UPDATE roaming_profile_runs SET status=$2,mobility_domain=$3,entries=$4,warnings=$5,created_at=NOW()
		WHERE id=$1 AND status='previewing' RETURNING `+roamingRunColumns, runID, status, run.MobilityDomain, entries, warnings), &run)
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
	for _, e := range run.Entries {
		if e.Status == entryUnreadable {
			return run, http.StatusConflict, e.DeviceName + " could not be read, so it is unknown whether it carries this network. Fix its connection and preview the roaming profile again."
		}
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
	return runRoamingEntriesSettle(ctx, entries, apply, persist, nil)
}

// runRoamingEntriesSettle is the same with an optional wait after each applied access point,
// used by the optimize apply so every AP gets the same 90 second settle as a radio change.
func runRoamingEntriesSettle(ctx context.Context, entries []roamingEntry, apply roamingApplyFunc, persist func([]roamingEntry), settle func(context.Context) error) (string, string) {
	applied := 0
	var stoppedAt string
	interrupted := false
	moreReady := func(from int) bool {
		for _, e := range entries[from:] {
			if e.Status == entryReady {
				return true
			}
		}
		return false
	}
	for i := range entries {
		e := &entries[i]
		if e.Status != entryReady {
			continue
		}
		if stoppedAt != "" || ctx.Err() != nil {
			if stoppedAt == "" {
				interrupted = true
			}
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
		if outcome == "applied" && settle != nil && moreReady(i+1) {
			if err := settle(ctx); err != nil {
				interrupted = true
				break
			}
		}
	}
	switch {
	case interrupted && applied > 0:
		return "partial", "The run's time limit ended after " + countAPs(applied) + ". The remaining access points were not changed."
	case interrupted:
		return "failed", "The run's time limit ended before any access point was changed."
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
	a.runRoamingRunCtx(ctx, runID, userID)
}

// runRoamingRunCtx is the same work under a caller-owned context, used by the optimize apply
// so one overall budget covers every access point in the run.
func (a *app) runRoamingRunCtx(ctx context.Context, runID int64, userID string) {
	a.runRoamingRunCtxSettle(ctx, runID, userID, nil)
}

// runRoamingRunCtxSettle also waits between access points when driven by an optimize run.
func (a *app) runRoamingRunCtxSettle(ctx context.Context, runID int64, userID string, settle func(context.Context) error) {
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
	status, detail := runRoamingEntriesSettle(ctx, run.Entries, apply, persist, settle)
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

// undoRoamingProfile serves POST /api/wifi/roaming-profile/{run}/undo. It returns 202 with an
// undo run in the "preparing" state; in the background each changed access point is read
// again, batches that put the backed-up values back are stored (options that were absent are
// deleted), and the run starts applying them one at a time.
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
	user := ctx.Value(userContextKey).(authUser)
	source, status, msg := a.startRoamingUndo(ctx, runID, user.ID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	go a.prepareRoamingUndo(source.undo.ID, key, user.ID, source.run)
	writeJSON(w, http.StatusAccepted, source.undo)
}

type roamingUndoStart struct {
	run  roamingRun
	undo roamingRun
}

// startRoamingUndo checks that the source run can be undone and stores the preparing undo
// run. An advisory lock makes the check and the insert atomic, so a double click cannot
// start two undos of one run.
func (a *app) startRoamingUndo(ctx context.Context, runID int64, userID string) (roamingUndoStart, int, string) {
	var out roamingUndoStart
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return out, http.StatusInternalServerError, "could not start the undo"
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('roaming_profile_runs'))`); err != nil {
		return out, http.StatusInternalServerError, "could not start the undo"
	}
	if err = reapRoamingRuns(ctx, tx); err != nil {
		return out, http.StatusInternalServerError, "could not start the undo"
	}
	rows, err := tx.Query(ctx, `SELECT `+roamingRunColumns+` FROM roaming_profile_runs ORDER BY created_at DESC, id DESC LIMIT $1`, roamingRunListLimit)
	if err != nil {
		return out, http.StatusInternalServerError, "could not start the undo"
	}
	var runs []roamingRun
	for rows.Next() {
		var r roamingRun
		if err := scanRoamingRun(rows, &r); err != nil {
			rows.Close()
			return out, http.StatusInternalServerError, "could not start the undo"
		}
		runs = append(runs, r)
	}
	rows.Close()
	if rows.Err() != nil {
		return out, http.StatusInternalServerError, "could not start the undo"
	}
	annotateRoamingRuns(runs)
	var source *roamingRun
	for i := range runs {
		if runs[i].ID == runID {
			source = &runs[i]
		}
	}
	if source == nil || source.Kind != "apply" {
		return out, http.StatusNotFound, "roaming profile run not found"
	}
	if !source.CanUndo {
		msg := source.UndoBlocked
		if msg == "" {
			msg = "This run changed no access point, so there is nothing to undo."
		}
		return out, http.StatusConflict, msg
	}
	err = scanRoamingRun(tx.QueryRow(ctx, `INSERT INTO roaming_profile_runs (kind,ssid,status,source_run_id,created_by,applied_by)
		VALUES('undo',$1,'preparing',$2,$3,$3) RETURNING `+roamingRunColumns, source.SSID, source.ID, userID), &out.undo)
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return out, http.StatusInternalServerError, "could not start the undo"
	}
	out.run = *source
	return out, 0, ""
}

// prepareRoamingUndo reads the changed access points, stores the undo batches and, on
// success, runs them. An unreachable access point ends the run before anything changes.
func (a *app) prepareRoamingUndo(undoID int64, key []byte, userID string, source roamingRun) {
	ctx, cancel := context.WithTimeout(context.Background(), roamingPrepareTimeout)
	var devices []roamingDevice
	for _, e := range source.Entries {
		if e.Status == entryApplied {
			devices = append(devices, roamingDevice{ID: e.DeviceID, Name: e.DeviceName})
		}
	}
	live := a.readRoamingLiveAll(ctx, devices, false)
	for _, l := range live {
		if l.ReadErr != "" {
			cancel()
			a.failRoamingRun(undoID, l.Name+" could not be reached, so nothing was undone. "+l.ReadErr)
			return
		}
	}
	_, status, msg := a.completeRoamingUndo(ctx, key, userID, undoID, source, live)
	cancel()
	if status != 0 {
		a.failRoamingRun(undoID, msg)
		return
	}
	a.runRoamingRun(undoID, userID)
}

// completeRoamingUndo builds the undo batches from the source run's backup and the live
// configuration, stores them, and moves the undo run from preparing to applying.
func (a *app) completeRoamingUndo(ctx context.Context, key []byte, userID string, undoID int64, source roamingRun, live []roamingLive) (roamingRun, int, string) {
	cfgs := map[string]uciConfig{}
	for _, l := range live {
		cfgs[l.ID] = l.Cfg
	}
	run := roamingRun{ID: undoID, Kind: "undo", SSID: source.SSID, Status: "applying", MobilityDomain: source.MobilityDomain,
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
	err = scanRoamingRun(tx.QueryRow(ctx, `UPDATE roaming_profile_runs SET status='applying',mobility_domain=$2,entries=$3,warnings=$4,started_at=NOW()
		WHERE id=$1 AND status='preparing' RETURNING `+roamingRunColumns, undoID, source.MobilityDomain, entries, warnings), &run)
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

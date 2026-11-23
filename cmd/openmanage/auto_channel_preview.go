package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// G2: the manual auto channel check scans every radio and can take minutes, so POST starts a
// background run and returns at once; the page polls GET for the status and report. This is the
// same run shape the other fleet previews use. A run stores only the report: it is a dry run and
// never changes a device.

const (
	acPreviewTTL     = acRequestTimeout + time.Minute
	acPreviewLockKey = 0x4f4d4143 // "OMAC"
)

var errACPreviewBusy = errors.New("a check is already running")

type acRunView struct {
	ID         int64      `json:"id"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Detail     string     `json:"detail,omitempty"`
	Result     *acReport  `json:"result,omitempty"`
}

// newAutoChannelRun refuses a second check while one is still running. The advisory lock
// serialises the check with the insert, so a double click cannot start two device-wide scans.
func (a *app) newAutoChannelRun(ctx context.Context, userID string) (acRunView, error) {
	view := acRunView{Status: "running"}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return view, err
	}
	defer tx.Rollback(ctx)
	var locked bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, acPreviewLockKey).Scan(&locked); err != nil {
		return view, err
	}
	if !locked {
		return view, errACPreviewBusy
	}
	var active bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM wifi_auto_channel_runs
		WHERE status='running' AND created_at > NOW() - ($1 * INTERVAL '1 second'))`,
		int(acPreviewTTL.Seconds())).Scan(&active); err != nil {
		return view, err
	}
	if active {
		return view, errACPreviewBusy
	}
	// Keep the table small: a manual check is cheap to repeat, and a week is long enough for a
	// reloaded page to find its run.
	if _, err := tx.Exec(ctx, `DELETE FROM wifi_auto_channel_runs WHERE created_at < NOW() - INTERVAL '7 days'`); err != nil {
		return view, err
	}
	if err := tx.QueryRow(ctx, `INSERT INTO wifi_auto_channel_runs (user_id,status) VALUES($1,'running')
		RETURNING id, created_at`, userID).Scan(&view.ID, &view.CreatedAt); err != nil {
		return view, err
	}
	return view, tx.Commit(ctx)
}

// loadAutoChannelRun reads one run. A run that outlived its budget is marked failed on read, so
// a crashed server cannot leave the page polling forever.
func (a *app) loadAutoChannelRun(ctx context.Context, id int64) (acRunView, error) {
	var v acRunView
	var result []byte
	var stale bool
	err := a.db.QueryRow(ctx, `SELECT id, status, created_at, finished_at, detail, result,
		(status='running' AND created_at < NOW() - ($2 * INTERVAL '1 second'))
		FROM wifi_auto_channel_runs WHERE id=$1`, id, int(acPreviewTTL.Seconds())).
		Scan(&v.ID, &v.Status, &v.CreatedAt, &v.FinishedAt, &v.Detail, &result, &stale)
	if err != nil {
		return v, err
	}
	if stale {
		v.Status, v.Detail = "failed", "the check ran out of time; check again"
		if _, err := a.db.Exec(ctx, `UPDATE wifi_auto_channel_runs SET status='failed', detail=$2, finished_at=NOW()
			WHERE id=$1 AND status='running'`, id, v.Detail); err != nil {
			return v, err
		}
	}
	if len(result) > 0 {
		var rep acReport
		if err := json.Unmarshal(result, &rep); err == nil {
			v.Result = &rep
		}
	}
	return v, nil
}

func (a *app) finishAutoChannelRun(runID int64, rep acReport) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	data, err := json.Marshal(rep)
	if err != nil {
		a.failAutoChannelRun(runID, "could not store the check result")
		return
	}
	if _, err := a.db.Exec(ctx, `UPDATE wifi_auto_channel_runs SET status='done', result=$2, finished_at=NOW()
		WHERE id=$1`, runID, data); err != nil {
		log.Printf("auto channel preview %d: finish: %v", runID, err)
	}
}

func (a *app) failAutoChannelRun(runID int64, detail string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if len(detail) > 2000 {
		detail = detail[:2000]
	}
	if _, err := a.db.Exec(ctx, `UPDATE wifi_auto_channel_runs SET status='failed', detail=$2, finished_at=NOW()
		WHERE id=$1`, runID, detail); err != nil {
		log.Printf("auto channel preview %d: fail: %v", runID, err)
	}
}

// buildAutoChannelPreview runs the dry cycle with its own budget, independent of the request
// that started it, and stores the report. It never applies a change.
func (a *app) buildAutoChannelPreview(runID int64, set acSettingsRow, userID string) {
	if !acRunning.CompareAndSwap(false, true) {
		a.failAutoChannelRun(runID, "a check is already running")
		return
	}
	defer acRunning.Store(false)
	ctx, cancel := context.WithTimeout(context.Background(), acRequestTimeout)
	defer cancel()
	rep, err := a.runAutoChannelCycle(ctx, set, userID, true)
	if err != nil {
		a.failAutoChannelRun(runID, err.Error())
		return
	}
	sort.SliceStable(rep.Radios, func(i, j int) bool { return rep.Radios[i].DeviceName < rep.Radios[j].DeviceName })
	a.finishAutoChannelRun(runID, rep)
}

// acRunUser is the administrator who acknowledged the feature, so the cycle's audit and batch
// engine attribute a manual check the same way the old synchronous handler did.
func acRunUser(set acSettingsRow, fallback string) string {
	if set.AcknowledgedBy != nil && *set.AcknowledgedBy != "" {
		return *set.AcknowledgedBy
	}
	return fallback
}

// previewAutoChannel serves POST /api/wifi/auto-channel/preview: it starts the dry run in the
// background and returns the run at once, so a slow scan cannot hold the request open.
func (a *app) previewAutoChannel(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_auto_channel") {
		return
	}
	set, err := a.loadACSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load auto channel settings")
		return
	}
	if msg := acPreflight(set, time.Now(), false); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if a.optimizeChangeRunning(r.Context()) {
		writeError(w, http.StatusConflict, "a Wi-Fi change is running; try again when it finishes")
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	view, err := a.newAutoChannelRun(r.Context(), user.ID)
	if errors.Is(err, errACPreviewBusy) {
		writeError(w, http.StatusConflict, "a check is already running")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the check")
		return
	}
	go a.buildAutoChannelPreview(view.ID, set, acRunUser(set, user.ID))
	writeJSON(w, http.StatusAccepted, view)
}

// getAutoChannelPreview serves GET /api/wifi/auto-channel/preview/{id}: the status, then the
// stored report when the run finishes. Admin-only, like the check itself.
func (a *app) getAutoChannelPreview(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_auto_channel") {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid check")
		return
	}
	view, err := a.loadAutoChannelRun(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "check not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the check")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

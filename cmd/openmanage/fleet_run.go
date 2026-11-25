package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Shared parts of the fleet run engines (roaming profile, shared settings, shared Wi-Fi, the
// device template and optimize). Each feature keeps its own table, its own order rules and its
// own request handlers; the lifecycle steps that are the same everywhere live here, with the
// differences passed in. Code review C4.

// readyEntryChangeIDs lists the stored change of every entry that is ready to apply.
func readyEntryChangeIDs(entries []roamingEntry) []int64 {
	var ids []int64
	for _, e := range entries {
		if e.Status == entryReady && e.ChangeID > 0 {
			ids = append(ids, e.ChangeID)
		}
	}
	return ids
}

// entryDeviceIDs lists every device in a run, in entry order.
func entryDeviceIDs(entries []roamingEntry) []string {
	ids := []string{}
	for _, e := range entries {
		ids = append(ids, e.DeviceID)
	}
	return ids
}

// hasAppliedEntries reports whether any entry was applied.
func hasAppliedEntries(entries []roamingEntry) bool {
	for _, e := range entries {
		if e.Status == entryApplied {
			return true
		}
	}
	return false
}

// decodeRunJSON reads the entries and warnings columns of a run row.
func decodeRunJSON[T any](entries, warnings []byte, outEntries *[]T, outWarnings *[]string) error {
	if err := json.Unmarshal(entries, outEntries); err != nil {
		return err
	}
	return json.Unmarshal(warnings, outWarnings)
}

// reapFleetRuns expires old previews and fails runs interrupted by a restart. The device's own
// rollback timer has already restored anything that was mid-apply. applyingDetail is the
// feature's wording for a run that was applying.
func reapFleetRuns(ctx context.Context, q runResultExec, table, applyingDetail string) error {
	if _, err := q.Exec(ctx, `UPDATE `+table+` SET status='expired',finished_at=NOW()
		WHERE status='previewed' AND created_at < NOW() - ($1 * INTERVAL '1 second')`, int(changePreviewTTL.Seconds())); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE `+table+` SET status='failed',finished_at=NOW(),
		detail='interrupted while preparing; preview again'
		WHERE status IN ('previewing','preparing') AND created_at < NOW() - ($1 * INTERVAL '1 second')`, int((2 * roamingPrepareTimeout).Seconds())); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `UPDATE `+table+` SET status='failed',finished_at=NOW(),
		detail=$2
		WHERE status='applying' AND COALESCE(started_at,created_at) < NOW() - ($1 * INTERVAL '1 second')`, int(roamingRunStaleness.Seconds()), applyingDetail)
	return err
}

// reapTemplateRuns fails template copy runs interrupted past the one-hour budget. When
// targetID is non-empty only that device's runs are reaped.
func reapTemplateRuns(ctx context.Context, q runResultExec, targetID string) error {
	if targetID != "" {
		_, err := q.Exec(ctx, `UPDATE template_runs SET status='failed', detail='interrupted before it finished', finished_at=NOW()
			WHERE target_id=$1 AND status='applying' AND started_at < NOW() - INTERVAL '1 hour'`, targetID)
		return err
	}
	_, err := q.Exec(ctx, `UPDATE template_runs SET status='failed', detail='interrupted before it finished', finished_at=NOW()
		WHERE status='applying' AND started_at < NOW() - INTERVAL '1 hour'`)
	return err
}

// fleetRunRef is the part of a run that undo annotation reads and writes.
type fleetRunRef struct {
	ID      int64
	Kind    string
	Status  string
	Source  *int64
	Entries []roamingEntry
	Network string // runs for the same network block each other; "" for one global chain
	Undone  *bool
	CanUndo *bool
	Blocked *string
}

// fleetUndoRules is how one feature words and limits its undo annotation.
type fleetUndoRules struct {
	// UndoableStatuses are the final statuses of an apply run that can still be undone.
	UndoableStatuses []string
	AlreadyUndone    string
	InProgress       string
	NewerActive      string
}

// annotateFleetRuns marks which applied runs were undone and which can be undone now. Runs are
// newest first. An older run cannot be undone while a newer one for the same network is still
// in effect, because its backup would overwrite the newer values.
func annotateFleetRuns(runs []fleetRunRef, rules fleetUndoRules) {
	undone := map[int64]bool{}
	running := false
	for _, r := range runs {
		if r.Kind == "undo" && r.Status == "applied" && r.Source != nil {
			undone[*r.Source] = true
		}
		if r.Status == "applying" || r.Status == "preparing" {
			running = true
		}
	}
	newerActive := map[string]bool{}
	for _, r := range runs {
		if r.Kind != "apply" || !hasAppliedEntries(r.Entries) {
			continue
		}
		ok := false
		for _, s := range rules.UndoableStatuses {
			if r.Status == s {
				ok = true
			}
		}
		if !ok {
			continue
		}
		*r.Undone = undone[r.ID]
		switch {
		case *r.Undone:
			*r.Blocked = rules.AlreadyUndone
		case running:
			*r.Blocked = rules.InProgress
		case newerActive[r.Network]:
			*r.Blocked = rules.NewerActive
		default:
			*r.CanUndo = true
		}
		if !*r.Undone {
			newerActive[r.Network] = true
		}
	}
}

// finishFleetRunEntries stores a run's final status, JSON entries and audit event in one
// transaction. Features whose entries are not []roamingEntry call this directly so they keep
// their own entry type and audit details.
func (a *app) finishFleetRunEntries(table, label string, runID int64, status, detail string, entries any,
	userID, action, entity, target string, details map[string]any) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	data, _ := json.Marshal(entries)
	a.finishRun(ctx, label, func(ctx context.Context, q runResultExec) error {
		_, err := q.Exec(ctx, `UPDATE `+table+` SET status=$2,detail=$3,entries=$4,finished_at=NOW() WHERE id=$1`,
			runID, status, detail, data)
		return err
	}, func(ctx context.Context, tx pgx.Tx) error {
		return insertAuditEvent(ctx, tx, userID, action, entity, target, details)
	})
}

// finishFleetRun stores a run's final status and entries and writes the audit event in one
// transaction. The caller supplies the audit event; results are added to its details.
func (a *app) finishFleetRun(table, label string, runID int64, status, detail string, entries []roamingEntry,
	userID, action, entity, target string, details map[string]any) {
	results := []map[string]any{}
	for _, e := range entries {
		results = append(results, map[string]any{"device_id": e.DeviceID, "result": e.Status})
	}
	details["results"] = results
	a.finishFleetRunEntries(table, label, runID, status, detail, entries, userID, action, entity, target, details)
}

// failFleetRunRow ends a run that could not be prepared or claimed. from lists the transient
// statuses that may still be failed; a run in any other state is left alone.
func failFleetRunRow(ctx context.Context, q runResultExec, table string, runID int64, from []string, detail string) error {
	_, err := q.Exec(ctx, `UPDATE `+table+` SET status='failed',detail=$2,finished_at=NOW()
		WHERE id=$1 AND status=ANY($3)`, runID, detail, from)
	return err
}

// fleetClaimRules words the three ways claiming a preview can go wrong.
type fleetClaimRules struct {
	ConflictRunning string
	ConflictUsed    string
	NotFound        string // when set, a missing row reads as 404 instead of a used preview
	Internal        string
}

// claimFleetPreview moves a previewed run to applying and returns its row. extraWhere and
// extraSet are trusted SQL fragments supplied by the feature; args follow the run id. The
// update is the only writer, so two clicks cannot both claim one preview.
func claimFleetPreview[T any](ctx context.Context, tx pgx.Tx, table, columns, extraWhere, extraSet string,
	args []any, runID int64, rules fleetClaimRules, scan func(pgx.Row, *T) error) (T, int, string) {
	var out T
	query := `UPDATE ` + table + ` SET status='applying',started_at=NOW()` + extraSet + ` WHERE id=$1` + extraWhere +
		` RETURNING ` + columns
	all := append([]any{runID}, args...)
	err := scan(tx.QueryRow(ctx, query, all...), &out)
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		return out, http.StatusConflict, rules.ConflictRunning
	case errors.Is(err, pgx.ErrNoRows):
		if rules.NotFound != "" {
			var exists bool
			if qerr := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM `+table+` WHERE id=$1)`, runID).Scan(&exists); qerr != nil {
				return out, http.StatusInternalServerError, rules.Internal
			}
			if !exists {
				return out, http.StatusNotFound, rules.NotFound
			}
		}
		return out, http.StatusConflict, rules.ConflictUsed
	case err != nil:
		return out, http.StatusInternalServerError, rules.Internal
	}
	return out, 0, ""
}

// findFleetUndoSource returns the apply run with runID when it can be undone now. The runs must
// already be annotated; notFound and nothing word the two ways the source is not usable.
func findFleetUndoSource[T any](runs []T, runID int64, ref func(T) fleetRunRef, notFound, nothing string) (T, int, string) {
	var zero T
	for _, r := range runs {
		f := ref(r)
		if f.ID != runID {
			continue
		}
		if f.Kind != "apply" {
			return zero, http.StatusNotFound, notFound
		}
		if f.CanUndo != nil && *f.CanUndo {
			return r, 0, ""
		}
		msg := ""
		if f.Blocked != nil {
			msg = *f.Blocked
		}
		if msg == "" {
			msg = nothing
		}
		return zero, http.StatusConflict, msg
	}
	return zero, http.StatusNotFound, notFound
}

// loadFleetRunsWhere reads the newest runs matching an optional WHERE clause up to limit.
// table, columns and where must be trusted SQL fragments; placeholders in where must match
// args starting at $1 (limit is appended as the final parameter).
func loadFleetRunsWhere[T any](ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, table, columns, where string, args []any, limit int, scan func(pgx.Row, *T) error) ([]T, error) {
	query := `SELECT ` + columns + ` FROM ` + table
	if where != "" {
		query += ` WHERE ` + where
	}
	query += fmt.Sprintf(` ORDER BY created_at DESC, id DESC LIMIT $%d`, len(args)+1)
	all := append(append([]any{}, args...), limit)
	return queryAll(ctx, q, func(rows pgx.Rows) (T, error) {
		var r T
		err := scan(rows, &r)
		return r, err
	}, query, all...)
}

// loadFleetRuns reads the newest runs of one table, newest first.
func loadFleetRuns[T any](ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, table, columns string, scan func(pgx.Row, *T) error) ([]T, error) {
	return loadFleetRunsWhere(ctx, q, table, columns, "", nil, roamingRunListLimit, scan)
}

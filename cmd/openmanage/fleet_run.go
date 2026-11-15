package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Shared parts of the fleet run engines (roaming profile and shared settings). Each feature
// keeps its own table and its own request handlers; what both did the same way lives here,
// with the differences passed in. Shared Wi-Fi, the device template and optimize still have
// their own copies (code review C4 steps 2 and 3).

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
func decodeRunJSON(entries, warnings []byte, outEntries *[]roamingEntry, outWarnings *[]string) error {
	if err := json.Unmarshal(entries, outEntries); err != nil {
		return err
	}
	return json.Unmarshal(warnings, outWarnings)
}

// reapFleetRuns expires old previews and fails runs interrupted by a restart. The device's own
// rollback timer has already restored anything that was mid-apply. applyingDetail is the
// feature's wording for a run that was applying.
func reapFleetRuns(ctx context.Context, q interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, table, applyingDetail string) error {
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

// finishFleetRun stores a run's final status and entries and writes the audit event in one
// transaction. The caller supplies the audit event; results are added to its details.
func (a *app) finishFleetRun(table, label string, runID int64, status, detail string, entries []roamingEntry,
	userID, action, entity, target string, details map[string]any) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	data, _ := json.Marshal(entries)
	if _, err = tx.Exec(ctx, `UPDATE `+table+` SET status=$2,detail=$3,entries=$4,finished_at=NOW() WHERE id=$1`,
		runID, status, detail, data); err != nil {
		return
	}
	results := []map[string]any{}
	for _, e := range entries {
		results = append(results, map[string]any{"device_id": e.DeviceID, "result": e.Status})
	}
	details["results"] = results
	if err = insertAuditEvent(ctx, tx, userID, action, entity, target, details); err != nil {
		return
	}
	commitRunFinish(ctx, tx, label)
}

// loadFleetRuns reads the newest runs of one table, newest first.
func loadFleetRuns[T any](ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, table, columns string, scan func(pgx.Row, *T) error) ([]T, error) {
	return queryAll(ctx, q, func(rows pgx.Rows) (T, error) {
		var r T
		err := scan(rows, &r)
		return r, err
	}, `SELECT `+columns+` FROM `+table+` ORDER BY created_at DESC, id DESC LIMIT $1`, roamingRunListLimit)
}

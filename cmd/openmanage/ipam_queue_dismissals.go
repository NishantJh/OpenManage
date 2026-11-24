package main

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// Per-user Skip and Later for the one "Check my addresses" queue (docs/addresses.md Part 0,
// P3). These are personal choices stored in PostgreSQL, not device changes: nothing is written
// to a router and no network fact depends on them. Skip hides one item forever; Later hides it
// for seven days. A missing or expired row means the item is visible again.

const ipamQueueLaterDays = 7

type ipamQueueDismissal struct {
	ItemID      string
	Mode        string // skip or later
	HiddenUntil *time.Time
}

func (a *app) loadIPAMQueueDismissals(ctx context.Context, userID string) (map[string]ipamQueueDismissal, error) {
	rows, err := a.db.Query(ctx, `SELECT item_id, mode, hidden_until
		FROM ipam_queue_dismissals WHERE user_id=$1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]ipamQueueDismissal{}
	for rows.Next() {
		var d ipamQueueDismissal
		if err := rows.Scan(&d.ItemID, &d.Mode, &d.HiddenUntil); err != nil {
			return nil, err
		}
		out[d.ItemID] = d
	}
	return out, rows.Err()
}

// filterIPAMQueue returns the visible and hidden items in their existing order. A Later row
// whose time has passed is visible again. now is passed in so tests can move the clock.
func filterIPAMQueue(items []queueItem, dismissed map[string]ipamQueueDismissal, now time.Time) (visible, hidden []queueItem) {
	visible, hidden = []queueItem{}, []queueItem{}
	for _, item := range items {
		d, ok := dismissed[item.ID]
		if ok {
			if d.Mode == "skip" {
				item.Skipped = true
				hidden = append(hidden, item)
				continue
			}
			if d.HiddenUntil != nil && d.HiddenUntil.After(now) {
				item.Skipped = true
				until := *d.HiddenUntil
				item.DismissedUntil = &until
				hidden = append(hidden, item)
				continue
			}
		}
		visible = append(visible, item)
	}
	return visible, hidden
}

// dismissIPAMQueueItem serves POST /api/ipam/queue/dismiss with {"id": "...", "mode": "skip"} or
// {"id": "...", "mode": "later"}. It only remembers the caller's choice.
func (a *app) dismissIPAMQueueItem(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "dismiss_ipam_queue") {
		return
	}
	var in struct {
		ID   string `json:"id"`
		Mode string `json:"mode"`
	}
	if err := decodeJSONBody(w, r, attentionDismissBodyMax, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if len(in.ID) < 1 || len(in.ID) > 300 || strings.ContainsAny(in.ID, "\r\n\x00") {
		writeError(w, http.StatusBadRequest, "invalid queue item")
		return
	}
	if in.Mode != "skip" && in.Mode != "later" {
		writeError(w, http.StatusBadRequest, "mode must be skip or later")
		return
	}
	user, ok := r.Context().Value(userContextKey).(authUser)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the choice")
		return
	}
	defer tx.Rollback(ctx)
	// Expired Later rows are ignored by the read path; clean them when a choice is written so
	// the table cannot grow without bound.
	if _, err = tx.Exec(ctx, `DELETE FROM ipam_queue_dismissals WHERE hidden_until IS NOT NULL AND hidden_until <= NOW()`); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the choice")
		return
	}
	var until *time.Time
	if in.Mode == "skip" {
		_, err = tx.Exec(ctx, `INSERT INTO ipam_queue_dismissals (user_id, item_id, mode, hidden_until)
			VALUES ($1, $2, 'skip', NULL)
			ON CONFLICT (user_id, item_id) DO UPDATE
			SET mode='skip', hidden_until=NULL, updated_at=NOW()`, user.ID, in.ID)
	} else {
		err = tx.QueryRow(ctx, `INSERT INTO ipam_queue_dismissals (user_id, item_id, mode, hidden_until)
			VALUES ($1, $2, 'later', NOW() + make_interval(days => $3))
			ON CONFLICT (user_id, item_id) DO UPDATE
			SET mode='later', hidden_until=EXCLUDED.hidden_until, updated_at=NOW()
			RETURNING hidden_until`, user.ID, in.ID, ipamQueueLaterDays).Scan(&until)
	}
	if err == nil {
		err = setUserFact(ctx, tx, ufDismissal, "ipam_queue:"+user.ID+":"+in.ID, user.ID, false)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the choice")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dismissed": true, "mode": in.Mode, "hidden_until": until})
}

// restoreIPAMQueueItem serves POST /api/ipam/queue/restore with {"id": "..."} and makes the item
// visible again for the caller only.
func (a *app) restoreIPAMQueueItem(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "restore_ipam_queue") {
		return
	}
	var in struct {
		ID string `json:"id"`
	}
	if err := decodeJSONBody(w, r, attentionDismissBodyMax, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if len(in.ID) < 1 || len(in.ID) > 300 || strings.ContainsAny(in.ID, "\r\n\x00") {
		writeError(w, http.StatusBadRequest, "invalid queue item")
		return
	}
	user, ok := r.Context().Value(userContextKey).(authUser)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not restore the item")
		return
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `DELETE FROM ipam_queue_dismissals WHERE user_id=$1 AND item_id=$2`, user.ID, in.ID); err == nil {
		err = setUserFact(ctx, tx, ufDismissal, "ipam_queue:"+user.ID+":"+in.ID, user.ID, true)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not restore the item")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"dismissed": false})
}

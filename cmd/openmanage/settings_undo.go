package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Undo for any applied settings-editor batch, except best-practice fixes (they keep the
// latest-per-check rule and have their own list on the checks page). Same engine as the best-practice undo
// (previewBatchUndo): it previews a normal batch that puts each option back, applied
// through the existing apply endpoint with the same backup, timed rollback and read-back.
// It is refused when a value was changed again after the batch.

// batchUndoableSQL is the condition (on config_changes aliased c, with $2 = window seconds
// in the list query) for a settings-editor batch that may still be undone: applied, made in
// the editor, not itself an undo, inside the window, not already undone, not one that unlocked an existing locked value (SSID, encryption), and
// not superseded by a later applied batch or standalone change to one of the same settings.
// A later change that was itself undone (or is the undo of a later change) does not supersede:
// its net effect is nothing, so a setup batch can be undone after roaming was undone.
const batchUndoableSQL = `c.status='applied' AND c.editor_batch AND c.undo_of IS NULL AND c.fix_code IS NULL
	AND c.finished_at > NOW() - make_interval(secs => $2)
	AND NOT EXISTS (SELECT 1 FROM config_changes u WHERE u.undo_of=c.id AND u.status IN ('applying','applied'))
	AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(c.batch_changes) i WHERE i->>'unlock_existing'='true')
	AND NOT EXISTS (SELECT 1 FROM config_changes n WHERE n.device_id=c.device_id AND n.id>c.id AND n.status='applied'
		AND NOT (n.undo_of IS NOT NULL AND n.undo_of>c.id)
		AND NOT EXISTS (SELECT 1 FROM config_changes nu WHERE nu.undo_of=n.id AND nu.status IN ('applying','applied'))
		AND ((n.batch_changes IS NOT NULL AND EXISTS (SELECT 1 FROM jsonb_array_elements(n.batch_changes) ne, jsonb_array_elements(c.batch_changes) ce WHERE ne->>'setting'=ce->>'setting'))
		  OR (n.batch_changes IS NULL AND EXISTS (SELECT 1 FROM jsonb_array_elements(c.batch_changes) ce WHERE ce->>'setting'=n.setting))))`

// batchItemsRestorable reports whether every item could be put back: the setting is still
// editable and an originally unset option is one that may be removed, or a section op has
// the saved target ID/values/order needed to invert it.
func batchItemsRestorable(items []configBatchItem) bool {
	real := 0
	for _, item := range items {
		if isNoOpBatchItem(item) {
			continue
		}
		real++
		if isSectionOpItem(item) {
			if _, err := invertSectionBatchItem(item); err != nil {
				return false
			}
			continue
		}
		f, ok := settingsField(item.Setting)
		if !ok || !batchEditableField(f) || (item.OldValue == "" && !f.Removable) || (item.OldValue != "" && f.Validate(item.OldValue) != "") {
			return false
		}
	}
	return real > 0
}

type batchUndoRequest struct {
	AcknowledgeDisruption bool `json:"acknowledge_disruption"`
	// SetupRun is the AP setup run this batch belongs to. It allows putting back what setup
	// unlocked (SSID, encryption) and is refused unless the run really applied this batch.
	SetupRun int64 `json:"setup_run,omitempty"`
}

// setupUndoableSQL is batchUndoableSQL without the "unlocked an existing locked value" refusal:
// setup rewrites the fresh device's SSID and encryption, and undoing the whole run restores them.
var setupUndoableSQL = strings.Replace(batchUndoableSQL,
	"\n\tAND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(c.batch_changes) i WHERE i->>'unlock_existing'='true')", "", 1)

// setupRunOwnsChange reports whether the run belongs to the device and applied this change.
func (a *app) setupRunOwnsChange(ctx context.Context, deviceID string, runID, changeID int64) bool {
	var raw []byte
	if err := a.db.QueryRow(ctx, `SELECT stages FROM setup_runs WHERE id=$1 AND device_id=$2`, runID, deviceID).Scan(&raw); err != nil {
		return false
	}
	var stages []setupStage
	if json.Unmarshal(raw, &stages) != nil {
		return false
	}
	for _, st := range stages {
		if st.ChangeID == changeID {
			return true
		}
		for _, id := range st.ChangeIDs {
			if id == changeID {
				return true
			}
		}
	}
	return false
}

// undoBatchPreview serves POST /api/devices/{id}/config-change-batches/{change}/undo.
func (a *app) undoBatchPreview(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	changeID, err := strconv.ParseInt(r.PathValue("change"), 10, 64)
	if !validUUID(deviceID) || err != nil || changeID < 1 {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if !require(w, r, "undo_batch_preview") {
		return
	}
	var req batchUndoRequest
	if err := decodeJSONBody(w, r, 4096, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()
	undoable := batchUndoableSQL
	var opts []undoOptions
	if req.SetupRun != 0 {
		if !a.setupRunOwnsChange(ctx, deviceID, req.SetupRun, changeID) {
			writeError(w, http.StatusConflict, "this change is not part of that setup")
			return
		}
		undoable = setupUndoableSQL
		opts = append(opts, undoOptions{RestoreLocked: true})
	}
	var raw []byte
	err = a.db.QueryRow(ctx, `SELECT batch_changes FROM config_changes c
		WHERE c.id=$1 AND c.device_id=$3 AND c.batch_changes IS NOT NULL AND `+undoable,
		changeID, practiceUndoWindow.Seconds(), deviceID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusConflict, "this change cannot be undone (not applied, not made in the editor, already undone, replaced by a later change, or too old)")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the change")
		return
	}
	var items []configBatchItem
	if jsonErr := json.Unmarshal(raw, &items); jsonErr != nil {
		writeError(w, http.StatusInternalServerError, "could not read the change")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	batch, status, msg := a.previewBatchUndo(ctx, user.ID, deviceID, changeID, "", items, req.AcknowledgeDisruption, "device.config_batch.undo_previewed", opts...)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusCreated, batch)
}

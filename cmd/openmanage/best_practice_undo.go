package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// Undo for applied best-practice fixes (plan pillar 7, C1d). A fix is a normal settings
// batch tagged with fix_code. Undo is another normal batch that sets each option back to
// the value the fix replaced, so it gets the same preview, baseline snapshot, timed
// rollback, read-back and confirm. It is refused when the live value is no longer the
// value the fix wrote (someone changed it since); nothing is guessed.

const practiceUndoWindow = 30 * 24 * time.Hour

type appliedFix struct {
	ChangeID   int64             `json:"change_id"`
	DeviceID   string            `json:"device_id"`
	DeviceName string            `json:"device_name"`
	Code       string            `json:"code"`
	AppliedAt  time.Time         `json:"applied_at"`
	Changes    []configBatchItem `json:"changes"`
}

// loadAppliedFixes lists fixes applied in the window that have not been undone, newest
// first, at most one per device and check code.
func (a *app) loadAppliedFixes(ctx context.Context) ([]appliedFix, error) {
	// Pick the latest fix per device and check first, then drop it if it was undone, so an
	// older fix never reappears behind a newer one that was undone.
	rows, err := a.db.Query(ctx, `SELECT l.id, l.device_id::text, l.name, l.fix_code, l.finished_at, l.batch_changes FROM (
			SELECT DISTINCT ON (c.device_id, c.fix_code) c.id, c.device_id, d.name, c.fix_code, c.finished_at, c.batch_changes
			FROM config_changes c JOIN devices d ON d.id=c.device_id
			WHERE c.fix_code IS NOT NULL AND c.undo_of IS NULL AND c.status='applied'
			ORDER BY c.device_id, c.fix_code, c.finished_at DESC, c.id DESC) l
		WHERE l.finished_at > NOW() - make_interval(secs => $1)
		  AND NOT EXISTS (SELECT 1 FROM config_changes u WHERE u.undo_of=l.id AND u.status IN ('applying','applied'))
		ORDER BY l.finished_at DESC`, practiceUndoWindow.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []appliedFix{}
	for rows.Next() {
		var f appliedFix
		var raw []byte
		if err := rows.Scan(&f.ChangeID, &f.DeviceID, &f.DeviceName, &f.Code, &f.AppliedAt, &raw); err != nil {
			return nil, err
		}
		if json.Unmarshal(raw, &f.Changes) != nil {
			continue
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// undoInputs builds the restoring changes for a fix against the live configuration. The
// string result is a refusal reason, empty when the undo is possible.
func undoInputs(cfg uciConfig, fix []configBatchItem) ([]configBatchInput, bool, string) {
	var inputs []configBatchInput
	disruptive := false
	for _, item := range fix {
		f, ok := settingsField(item.Setting)
		if !ok || !batchEditableField(f) {
			return nil, false, "this setting can no longer be edited here; use the settings editor"
		}
		current, exists := readSettingFromConfig(cfg, f)
		if !exists {
			return nil, false, "the setting is no longer on the device"
		}
		if current != item.NewValue {
			return nil, false, "the setting was changed again after the fix, so it was not touched"
		}
		in := configBatchInput{Setting: item.Setting, Value: item.OldValue}
		if item.OldValue == "" {
			if !f.Removable {
				return nil, false, "the original value cannot be restored here; use the settings editor"
			}
			in.Remove = true
		} else if f.validate(item.OldValue) != "" {
			return nil, false, "the original value is not accepted by the settings editor"
		}
		if requiresExistingValueUnlock(f, current) {
			return nil, false, "the setting is locked; use the settings editor"
		}
		if f.Risk == riskDisruptive {
			disruptive = true
		}
		inputs = append(inputs, in)
	}
	if len(inputs) == 0 {
		return nil, false, "nothing to undo"
	}
	return inputs, disruptive, ""
}

type practiceUndoRequest struct {
	ChangeID              int64 `json:"change_id"`
	AcknowledgeDisruption bool  `json:"acknowledge_disruption"`
}

// practiceUndoPreview serves POST /api/settings/best-practice/undo. Like the fix preview
// it changes nothing on the device; the client applies the returned batch through the
// existing config-change-batches apply endpoint.
func (a *app) practiceUndoPreview(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	var req practiceUndoRequest
	if err := decodeJSONBody(w, r, 4096, &req); err != nil || req.ChangeID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "settings changes are disabled: server encryption key is not configured")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()
	fixes, err := a.loadAppliedFixes(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load applied fixes")
		return
	}
	var fix *appliedFix
	for i := range fixes {
		if fixes[i].ChangeID == req.ChangeID {
			fix = &fixes[i]
		}
	}
	if fix == nil {
		writeError(w, http.StatusConflict, "this fix cannot be undone (already undone, replaced by a newer fix, or too old)")
		return
	}
	_, cfg, err := readDeviceUCIExport(ctx, a, fix.DeviceID)
	if err != nil {
		status, msg := settingsReadError(err)
		writeError(w, status, msg)
		return
	}
	changes, disruptive, why := undoInputs(cfg, fix.Changes)
	if why != "" {
		writeError(w, http.StatusConflict, why)
		return
	}
	if disruptive && !req.AcknowledgeDisruption {
		writeError(w, http.StatusBadRequest, "acknowledge that this change may make Wi-Fi clients reconnect")
		return
	}
	versions := settingsVersionMap(cfg, key)
	in := configBatchRequest{BaseVersions: versions, Changes: changes, AcknowledgeDisruption: req.AcknowledgeDisruption}
	needsAck, msg := validateConfigBatch(in)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	items, status, msg := buildConfigBatchItems(cfg, changes)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	if status, msg := a.meshGateLive(ctx, fix.DeviceID, cfg, items); status != 0 {
		writeError(w, status, msg)
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the undo preview")
		return
	}
	defer tx.Rollback(ctx)
	record, err := insertConfigBatchPreview(ctx, tx, user.ID, fix.DeviceID, items, versions, needsAck)
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE config_changes SET fix_code=$2, undo_of=$3 WHERE id=$1`, record.ID, fix.Code, fix.ChangeID)
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "best_practice.fix_undo_previewed", "device", fix.DeviceID,
			map[string]any{"code": fix.Code, "fix_change_id": fix.ChangeID, "change_id": record.ID})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the undo preview")
		return
	}
	writeJSON(w, http.StatusCreated, configChangeBatch{configChangeRecord: record, Changes: items, DisruptionAcknowledged: needsAck})
}

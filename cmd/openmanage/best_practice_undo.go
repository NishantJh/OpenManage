package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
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
func undoInputsWithSections(cfg uciConfig, live map[string][]uciConfigSection, fix []configBatchItem, opts ...undoOptions) ([]configBatchInput, bool, string) {
	var opt undoOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	var inputs []configBatchInput
	disruptive := false
	start := len(fix) - 1
	step := -1
	if !batchItemsHaveSectionOps(fix) {
		start = 0
		step = 1
	}
	for i := start; i >= 0 && i < len(fix); i += step {
		item := fix[i]
		if isSectionOpItem(item) {
			secs := live[item.Config]
			switch item.Op {
			case "add_section":
				targetID := item.CreatedSection
				if targetID == "" {
					targetID = item.Section
				}
				if _, ok := findUCISection(secs, targetID); !ok {
					return nil, false, "the added section is no longer on the device"
				}
			case "delete_section":
				if _, ok := findUCISection(secs, item.Section); ok {
					return nil, false, "a section with the deleted ID is already on the device"
				}
			case "edit_section":
				sec, ok := findUCISection(secs, item.Section)
				if !ok {
					return nil, false, "the edited section is no longer on the device"
				}
				cur, err := sectionValuesForStorage(sec.Values)
				if err != nil {
					return nil, false, "the edited section cannot be read back safely"
				}
				for k, want := range item.Values {
					if want == "" {
						if _, still := cur[k]; still {
							return nil, false, "the section changed again after the fix, so it was not touched"
						}
						continue
					}
					if !sameSectionValue(k, want, cur[k]) {
						return nil, false, "the section changed again after the fix, so it was not touched"
					}
				}
			case "reorder":
				if got := sectionIDsForType(secs, item.SectionType); len(got) > 0 && len(item.Order) == len(got) {
					for j := range got {
						if got[j] != item.Order[j] {
							return nil, false, "the section order changed after applying, so it was not touched"
						}
					}
				}
			}
			inv, err := invertSectionBatchItem(item)
			if err != nil {
				return nil, false, err.Error()
			}
			inputs = append(inputs, inv)
			continue
		}
		if isNoOpBatchItem(item) {
			continue // the batch left this value as it was: nothing to put back
		}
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
		} else if validateBatchValue(f, item.OldValue, opt.RestoreLocked) != "" {
			return nil, false, "the original value is not accepted by the settings editor"
		} else if f.Validate(item.OldValue) != "" {
			in.Restore = true
		}
		if requiresExistingValueUnlock(f, current) {
			if !opt.RestoreLocked {
				return nil, false, "the setting is locked; use the settings editor"
			}
			in.UnlockExisting = true
		}
		if undoDisturbsClients(f) {
			disruptive = true
		}
		inputs = append(inputs, in)
	}
	if len(inputs) == 0 {
		return nil, false, "nothing to undo"
	}
	return inputs, disruptive, ""
}

// isNoOpBatchItem is a plain setting row whose new value equals the old one (for example
// qdisc cake->cake). Undo skips it: it changed nothing, and re-setting it is a 409.
func isNoOpBatchItem(item configBatchItem) bool {
	return !isSectionOpItem(item) && item.OldValue == item.NewValue
}

// undoDisturbsClients says whether putting this field back can make Wi-Fi clients
// reconnect. SQM and flow offloading are marked disruptive for the forward change
// (brief traffic blip) but never touch Wi-Fi, so their undo asks for no reconnect ack.
func undoDisturbsClients(f settingField) bool {
	if f.Risk != riskDisruptive {
		return false
	}
	return !strings.HasPrefix(f.Key, "sqm.") && !strings.HasPrefix(f.Key, "firewall.@defaults[0].flow_offloading")
}

type practiceUndoRequest struct {
	ChangeID              int64 `json:"change_id"`
	AcknowledgeDisruption bool  `json:"acknowledge_disruption"`
}

// practiceUndoPreview serves POST /api/settings/best-practice/undo. Like the fix preview
// it changes nothing on the device; the client applies the returned batch through the
// existing config-change-batches apply endpoint.
func (a *app) practiceUndoPreview(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "practice_undo_preview") {
		return
	}
	var req practiceUndoRequest
	if err := decodeJSONBody(w, r, 4096, &req); err != nil || req.ChangeID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid request")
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
	user := r.Context().Value(userContextKey).(authUser)
	batch, status, msg := a.previewBatchUndo(ctx, user.ID, fix.DeviceID, fix.ChangeID, fix.Code, fix.Changes, req.AcknowledgeDisruption, "best_practice.fix_undo_previewed")
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusCreated, batch)
}

// previewBatchUndo reads the live device and records a preview that restores the old values
// of an applied settings batch. It changes nothing on the device. A non-zero status is the
// refusal. fixCode is empty for a plain settings-editor batch.
func (a *app) previewBatchUndo(ctx context.Context, userID, deviceID string, origID int64, fixCode string, orig []configBatchItem, ack bool, auditAction string, opts ...undoOptions) (configChangeBatch, int, string) {
	var none configChangeBatch
	key, err := encryptionKey()
	if err != nil {
		return none, http.StatusServiceUnavailable, "settings changes are disabled: server encryption key is not configured"
	}
	target, cfg, err := readDeviceUCIExport(ctx, a, deviceID)
	if err != nil {
		status, msg := settingsReadError(err)
		return none, status, msg
	}
	var liveSections map[string][]uciConfigSection
	if pkgs := sectionOpPackagesFromItems(orig); len(pkgs) > 0 {
		liveSections, err = readUCIConfigPackages(ctx, target, pkgs)
		if err != nil {
			return none, http.StatusBadGateway, "could not read section IDs from the device"
		}
	}
	changes, disruptive, why := undoInputsWithSections(cfg, liveSections, orig, opts...)
	if why != "" {
		return none, http.StatusConflict, why
	}
	if disruptive && !ack {
		return none, http.StatusBadRequest, "acknowledge that this change may make Wi-Fi clients reconnect"
	}
	versions := settingsVersionMap(cfg, key)
	// Past the gate above the client-impact question is settled (or never applied: SQM and
	// offloading do not touch Wi-Fi), so the stored batch is marked acknowledged.
	in := configBatchRequest{BaseVersions: versions, Changes: changes, AcknowledgeDisruption: true}
	needsAck, msg := validateConfigBatch(in)
	if msg != "" {
		return none, http.StatusBadRequest, msg
	}
	items, status, msg := buildConfigBatchItemsWithSections(cfg, liveSections, changes)
	if status != 0 {
		return none, status, msg
	}
	if status, msg := a.meshGateLive(ctx, deviceID, cfg, items); status != 0 {
		return none, status, msg
	}
	const failMsg = "could not record the undo preview"
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return none, http.StatusInternalServerError, failMsg
	}
	defer tx.Rollback(ctx)
	record, err := insertConfigBatchPreview(ctx, tx, userID, deviceID, items, versions, needsAck)
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE config_changes SET fix_code=NULLIF($2,''), undo_of=$3 WHERE id=$1`, record.ID, fixCode, origID)
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, userID, auditAction, "device", deviceID,
			map[string]any{"code": fixCode, "fix_change_id": origID, "change_id": record.ID})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return none, http.StatusInternalServerError, failMsg
	}
	return configChangeBatch{configChangeRecord: record, Changes: items, DisruptionAcknowledged: needsAck}, 0, ""
}

// undoOptions relax the undo of a whole setup run. RestoreLocked lets an undo put back a value the
// editor locks (SSID, encryption) and an open network's "none": the person confirmed the undo of
// the setup that changed them, so the original is what they asked for.
type undoOptions struct {
	RestoreLocked bool
}

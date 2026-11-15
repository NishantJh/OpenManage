package main

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// firmwareRolloutRecoveryGuidance tells the operator what to do about one
// device after a rollout stopped. It is advice only and never changes state.
func firmwareRolloutRecoveryGuidance(m firmwareRolloutMember) string {
	switch m.Status {
	case "needs_attention":
		return "The result on this device is unclear. Open its update job and check that it is reachable, on the new release and working. If it is not, recover it by hand (failsafe mode, factory reset, serial console or TFTP, see docs/firmware.md) and restore its backup. Do not send the flash again. Then acknowledge the job. This plan cannot go on: make a new plan for the devices not yet updated."
	case "stopped":
		if m.FlashSent {
			return "The flash command may have been sent, so the device may be restarting or changed. Check it by hand before doing anything else. This plan cannot go on: make a new plan for the devices not yet updated."
		}
		return "The device was not flashed. Fix the cause shown in its update job, then resume the plan. This device goes back to the queue and must be made ready again."
	case "done_with_warnings":
		return "This device finished with warnings. A staged plan stops on warnings and cannot go on. Review the warnings in its update job and acknowledge them, then make a new plan for the devices not yet updated."
	}
	return ""
}

// planFirmwareRolloutResume decides what a resume would do. Devices whose job
// stopped before any flash command was sent go back to the queue; anything
// that may have touched a device blocks the resume.
func planFirmwareRolloutResume(devices []firmwareRolloutMember) (requeue []string, blockers []string) {
	for _, m := range devices {
		switch m.Status {
		case "preparing", "flashing", "verifying":
			blockers = append(blockers, m.DeviceName+": its update job is still running. Wait for it to finish.")
		case "done_with_warnings":
			blockers = append(blockers, m.DeviceName+": finished with warnings. "+firmwareRolloutRecoveryGuidance(m))
		case "needs_attention":
			blockers = append(blockers, m.DeviceName+": needs attention. "+firmwareRolloutRecoveryGuidance(m))
		case "stopped":
			if m.FlashSent {
				blockers = append(blockers, m.DeviceName+": the flash may have been sent. "+firmwareRolloutRecoveryGuidance(m))
			} else {
				requeue = append(requeue, m.DeviceID)
			}
		}
	}
	return requeue, blockers
}

// firmwareRolloutResumeStatus picks the state a paused plan returns to.
// batchStarted: some device in the current group already has an update job.
// batchAcked: every device in the current group is done and acknowledged.
func firmwareRolloutResumeStatus(currentBatch int, batchStarted, batchAcked bool) string {
	switch {
	case batchAcked:
		return "awaiting_batch"
	case currentBatch == 0 && !batchStarted:
		return "awaiting_canary"
	case currentBatch == 0:
		return "canary_running"
	}
	return "batch_running"
}

func (a *app) resumeFirmwareRollout(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "resume_firmware_rollout") {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("rollout"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid rollout ID")
		return
	}
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not resume the rollout")
		return
	}
	defer tx.Rollback(ctx)
	var status string
	var currentBatch int
	var started bool
	err = tx.QueryRow(ctx, `SELECT status,current_batch,started_at IS NOT NULL FROM firmware_rollouts WHERE id=$1 FOR UPDATE`, id).Scan(&status, &currentBatch, &started)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "rollout not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load rollout state")
		return
	}
	if status != "paused" {
		writeError(w, http.StatusConflict, "only a paused rollout can be resumed")
		return
	}
	if !started {
		writeError(w, http.StatusConflict, "this plan was never started; check and start it instead")
		return
	}
	// Read the members inside the transaction so job outcomes cannot change under us.
	rows, err := tx.Query(ctx, `SELECT rd.device_id_snapshot::text,rd.device_name,rd.batch_number,rd.status,rd.upgrade_id,
		COALESCE(u.flash_sent_at IS NOT NULL,false),
		(rd.status='done' AND u.status='done' AND u.acknowledged_at IS NOT NULL)
		FROM firmware_rollout_devices rd LEFT JOIN firmware_upgrades u ON u.id=rd.upgrade_id
		WHERE rd.rollout_id=$1 ORDER BY rd.batch_number,rd.position FOR UPDATE OF rd`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load rollout devices")
		return
	}
	var members []firmwareRolloutMember
	batchTotal, batchAcked := 0, 0
	acked := map[string]bool{}
	for rows.Next() {
		var m firmwareRolloutMember
		var ok bool
		if err := rows.Scan(&m.DeviceID, &m.DeviceName, &m.BatchNumber, &m.Status, &m.UpgradeID, &m.FlashSent, &ok); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not read rollout devices")
			return
		}
		acked[m.DeviceID] = ok
		members = append(members, m)
	}
	rows.Close()
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read rollout devices")
		return
	}
	requeue, blockers := planFirmwareRolloutResume(members)
	if len(blockers) > 0 {
		writeError(w, http.StatusConflict, "cannot resume yet. "+strings.Join(blockers, " "))
		return
	}
	requeued := map[string]bool{}
	for _, d := range requeue {
		requeued[d] = true
	}
	batchStarted := false
	for _, m := range members {
		if m.BatchNumber != currentBatch {
			continue
		}
		batchTotal++
		if acked[m.DeviceID] {
			batchAcked++
		}
		if m.UpgradeID != nil && !requeued[m.DeviceID] {
			batchStarted = true
		}
	}
	next := firmwareRolloutResumeStatus(currentBatch, batchStarted, batchTotal > 0 && batchAcked == batchTotal)
	for _, d := range requeue {
		if _, err = tx.Exec(ctx, `UPDATE firmware_rollout_devices SET status='queued',upgrade_id=NULL,requeued_count=requeued_count+1,updated_at=NOW()
			WHERE rollout_id=$1 AND device_id_snapshot=$2::uuid`, id, d); err != nil {
			writeError(w, http.StatusInternalServerError, "could not requeue a stopped device")
			return
		}
	}
	user := r.Context().Value(userContextKey).(authUser)
	if _, err = tx.Exec(ctx, `UPDATE firmware_rollouts SET status=$2,pause_reason='',updated_at=NOW() WHERE id=$1`, id, next); err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "firmware.rollout_resume", "firmware_rollout", strconv.FormatInt(id, 10), map[string]any{
			"status": next, "current_batch": currentBatch, "requeued": len(requeue),
		})
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not audit the resume; the plan stays paused")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not resume the rollout")
		return
	}
	out, err := loadFirmwareRollout(ctx, a.db, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "rollout resumed but could not be reloaded")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

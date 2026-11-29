package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// Undo for an applied DHCP reservation change (plan.md Section 11). The undo is a normal
// reservation preview that restores what the change replaced: an add is removed, a remove is
// an edit gets its old values; a removal is not undoable (unread host options would be lost). It goes through the same preview, client-impact
// tickbox and apply as any reservation change (backup-free UCI stage, 60 second rollback,
// read-back). It is refused when the reservation was changed again since. A manually applied
// pool change is undone the same way: the stored old start and limit are written back, and the
// undo is refused when the live pool is no longer the one that change wrote. Automatic-rule
// changes are not undoable here (they have their own Undo).

// reservationSupersededSQL is true when a later applied reservation change on the same
// router touched the same section, so the older change must not be undone (c = the change).
const reservationSupersededSQL = `EXISTS (SELECT 1 FROM config_changes n WHERE n.device_id=c.device_id AND n.id>c.id AND n.status='applied'
	AND n.reservation_change IS NOT NULL AND n.reservation_change->>'section' = c.reservation_change->>'section')`

type reservationUndoRequest struct {
	AcknowledgeClientImpact bool `json:"acknowledge_client_impact"`
}

// reservationUndoRequestFor builds the restoring request and the live-state check for an
// applied change. The string is a refusal reason.
func reservationUndoRequestFor(st reservationStored, sec reservationSecret) (dhcpReservationRequest, func([]dhcpHost) string, string) {
	req, verify, why := reservationUndoRequestRaw(st, sec)
	if why != "" {
		return req, verify, why
	}
	// Same validation the preview applies, so the history flag and the endpoint agree.
	req, msg := validateReservationRequest(req)
	if msg != "" {
		return req, nil, "the original values can no longer be restored: " + msg
	}
	return req, verify, ""
}

func reservationUndoRequestRaw(st reservationStored, sec reservationSecret) (dhcpReservationRequest, func([]dhcpHost) string, string) {
	matchesNew := func(hosts []dhcpHost) string {
		if sec.New == nil {
			return "nothing to undo"
		}
		for _, h := range hosts {
			if h.Section == st.Section {
				if sameHostValues(h.dhcpHostValues, *sec.New) {
					return ""
				}
				break
			}
		}
		return "the reservation was changed again after this change, so it was not touched"
	}
	switch st.Op {
	case reservationOpAdd:
		return dhcpReservationRequest{Op: reservationOpRemove, Section: st.Section}, matchesNew, ""
	case reservationOpEdit:
		if sec.Old == nil {
			return dhcpReservationRequest{}, nil, "nothing to undo"
		}
		if len(sec.Old.MACs) == 0 {
			// An empty list means "keep current" to the edit workflow, so it cannot clear a MAC.
			return dhcpReservationRequest{}, nil, "the original reservation had no MAC address; it cannot be restored here"
		}
		return dhcpReservationRequest{Op: reservationOpEdit, Section: st.Section, IP: sec.Old.IP, Name: sec.Old.Name, MACs: sec.Old.MACs}, matchesNew, ""
	case reservationOpPool:
		if st.Pool == nil {
			return dhcpReservationRequest{}, nil, "nothing to undo"
		}
		// The live-pool check (poolUndoVerify) runs at preview, where the pools are read.
		return dhcpReservationRequest{Op: reservationOpPool, Interface: st.Pool.Interface, PoolStart: st.Pool.Old.Start, PoolLimit: st.Pool.Old.Limit}, nil, ""
	case reservationOpRemove:
		// The removed section may have had options OpenManage does not read; they cannot be
		// restored, so a removal is re-added by hand (Add reservation) instead.
		return dhcpReservationRequest{}, nil, "a removed reservation cannot be restored here; add it again"
	}
	return dhcpReservationRequest{}, nil, "this kind of change cannot be undone here"
}

// poolUndoVerify checks that the live pool section still holds what the change wrote, so an
// undo never overwrites a pool someone edited by hand since.
func poolUndoVerify(p dhcpPoolChange) func([]dhcpPoolSection) string {
	return func(pools []dhcpPoolSection) string {
		if !poolVerified(pools, p) || !poolServes(pools, p.Interface, p.Section) {
			return "the DHCP pool was changed again after this change, so it was not touched"
		}
		return ""
	}
}

// undoDHCPReservation serves POST /api/devices/{id}/dhcp-reservation-changes/{change}/undo.
func (a *app) undoDHCPReservation(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	changeID, err := strconv.ParseInt(r.PathValue("change"), 10, 64)
	if !validUUID(deviceID) || err != nil || changeID < 1 {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if !requireOperationRoles(w, r, changeOperations) {
		return
	}
	var in reservationUndoRequest
	if err := decodeJSONBody(w, r, reservationBodyLimit, &in, allowEmpty); err != nil {
		writeError(w, http.StatusBadRequest, "this endpoint takes no body; send only acknowledge_client_impact when the preview asks for it")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "reservation changes are disabled: server encryption key is not configured")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()
	var rec dhcpReservationRecord
	st, sec, err := scanReservationRecord(a.db.QueryRow(ctx, `SELECT `+reservationColumns+` FROM config_changes c
		WHERE c.id=$1 AND c.device_id=$2 AND c.reservation_change IS NOT NULL AND c.status='applied' AND c.undo_of IS NULL
		  AND NOT `+reservationSupersededSQL+`
		  AND NOT EXISTS (SELECT 1 FROM ipam_auto_changes x WHERE x.change_id=c.id OR x.undo_change_id=c.id)
		  AND c.finished_at > NOW() - make_interval(secs => $3)
		  AND NOT EXISTS (SELECT 1 FROM config_changes u WHERE u.undo_of=c.id AND u.status IN ('applying','applied'))`,
		changeID, deviceID, practiceUndoWindow.Seconds()), key, &rec)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusConflict, "this change cannot be undone (not applied, already undone, itself an undo, replaced by a later change, or too old)")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the change")
		return
	}
	req, verify, why := reservationUndoRequestFor(st, sec)
	if why != "" {
		writeError(w, http.StatusConflict, why)
		return
	}
	req.AcknowledgeClientImpact = in.AcknowledgeClientImpact
	req.AcknowledgeDuplicateName = true // an undo restores what was there
	u := &reservationUndo{OfID: changeID, verify: verify}
	if st.Op == reservationOpPool {
		u.verifyPool = poolUndoVerify(*st.Pool)
	}
	a.previewReservation(w, r, deviceID, req, u)
}

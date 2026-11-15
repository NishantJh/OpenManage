package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// IPAM address plan, Auto mode (plan.md Section 11, phase I5). Ask mode is the default: a
// proposal waits for a person. Auto mode is a per-router opt-in that may create the
// reservation for a tagged client without a click, but only when the proposal is the client's
// current address and that address is already inside its role range. A proposal that would
// move a connected device is never acted on automatically; it stays in the Ask list.
//
// The full MAC is needed for the reservation but is never serialised, logged or audited; the
// change log stores a keyed digest and a masked hint. See docs/addresses.md.

const (
	planAutoMACLabel  = "openmanage:ipam-plan-auto-mac:v1"
	planAutoBodyLimit = 1024
)

type planAutoRule struct {
	DeviceID            string
	Enabled             bool
	NotifyDestinationID string
}

// loadPlanAutoRule reads one router's setting. No row means off.
func (a *app) loadPlanAutoRule(ctx context.Context, deviceID string) (planAutoRule, bool, error) {
	r := planAutoRule{DeviceID: deviceID}
	var dest *string
	err := a.db.QueryRow(ctx, `SELECT enabled, notify_destination_id::text FROM ipam_plan_auto WHERE device_id=$1`, deviceID).
		Scan(&r.Enabled, &dest)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false, nil
	}
	if dest != nil {
		r.NotifyDestinationID = *dest
	}
	return r, err == nil, err
}

// planAutoReservable reports whether a proposal only confirms the address the client already
// uses. Anything that would move a connected device is left to the Ask flow.
func planAutoReservable(p planProposal) bool {
	return p.IP != "" && p.Reason == "" && !p.Moves
}

// planAutoCandidate is one safe proposal with the full MAC the reservation needs.
type planAutoCandidate struct {
	planProposal
	MAC string // never serialised, logged or audited
}

// planAutoCandidates keeps the proposals Auto mode may act on and joins them back to the
// client MAC. The role and current address identify the client without exposing its MAC.
func planAutoCandidates(proposals []planProposal, clients []planClient) []planAutoCandidate {
	macByRoleIP := make(map[string]string, len(clients))
	for _, c := range clients {
		macByRoleIP[c.Role+"\x00"+c.IP] = c.MAC
	}
	out := []planAutoCandidate{}
	for _, p := range proposals {
		if !planAutoReservable(p) {
			continue
		}
		if mac := macByRoleIP[p.Role+"\x00"+p.CurrentIP]; mac != "" {
			out = append(out, planAutoCandidate{planProposal: p, MAC: mac})
		}
	}
	return out
}

// claimPlanAutoChange reserves the right to act once on (router, address, device). A row that
// already exists means the rule already handled it and must not try again.
func (a *app) claimPlanAutoChange(ctx context.Context, deviceID string, c planAutoCandidate, macKey string) (int64, bool) {
	var id int64
	err := a.db.QueryRow(ctx, `INSERT INTO ipam_plan_auto_changes(device_id,ip,mac_key,mac_hint,role,status)
		VALUES($1,$2,$3,$4,$5,'applying')
		ON CONFLICT (device_id,ip,mac_key) DO NOTHING
		RETURNING id`, deviceID, c.IP, macKey, c.MACHint, c.Role).Scan(&id)
	if err != nil {
		return 0, false
	}
	return id, true
}

// finishPlanAutoChange records the outcome. Only an item still in flight is changed, so a
// duplicate evaluation cannot overwrite a settled result.
func (a *app) finishPlanAutoChange(ctx context.Context, id int64, status, detail string, changeID int64) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_, _ = a.db.Exec(ctx, `UPDATE ipam_plan_auto_changes SET status=$2, detail=$3, change_id=NULLIF($4,0), updated_at=NOW()
		WHERE id=$1 AND status='applying'`, id, status, detail, changeID)
}

// dropPlanAutoClaim releases an item that was claimed but never reached the device, so the
// next pass may try again. Nothing was staged on the router at that point.
func (a *app) dropPlanAutoClaim(ctx context.Context, id int64) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = a.db.Exec(ctx, `DELETE FROM ipam_plan_auto_changes WHERE id=$1 AND status='applying'`, id)
}

package main

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Opt-in automatic removal of stale DHCP reservations (plan.md Section 11). Off by default,
// per DHCP host, with a day count the administrator chooses. It is the automatic twin of the
// "has not been seen" card in Check my DHCP and reuses the I3b machinery: items in
// ipam_auto_changes (rule 'stale_removal'), the I3 reservation workflow (preview, apply with
// 60 s rollback, read-back, confirm), the shared daily cap, notifications and Undo.
//
// Safety order: rule off => nothing; stale or missing polls or tracking => nothing; a device
// seen live, a lease or neighbour on the address, any client impact => nothing; the same
// reservation must stay unseen across several polls and for staleGrace before it is touched,
// so a gap in tracking (an outage) can never remove a reservation; one removal per router per
// pass and autoDailyCap per day; a failed, rolled back or undone item is never retried until
// an administrator re-enables it. Removing a reservation never disconnects anyone.

const (
	autoRuleStaleRemoval = "stale_removal"
	staleGrace           = 24 * time.Hour
	staleTrackingMaxIdle = time.Hour
	staleBodyLimit       = 2 * 1024
	staleLabel           = "openmanage:ipam-stale-key:v1"
)

type staleRule struct {
	DeviceID            string
	Enabled             bool
	Days                int
	NotifyDestinationID string
}

func staleDaysValid(n int) bool { return n >= checkMinStaleDays && n <= checkMaxStaleDays }

func (a *app) loadStaleRule(ctx context.Context, deviceID string) (staleRule, bool, error) {
	r := staleRule{DeviceID: deviceID}
	var dest *string
	err := a.db.QueryRow(ctx, `SELECT enabled, days, notify_destination_id::text FROM ipam_stale_rules WHERE device_id=$1`, deviceID).
		Scan(&r.Enabled, &r.Days, &dest)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false, nil
	}
	if dest != nil {
		r.NotifyDestinationID = *dest
	}
	return r, err == nil, err
}

// wakeStaleRule is called after a DHCP host's client poll. It costs one small query when off.
func (a *app) wakeStaleRule(deviceID string) {
	if !a.staleRuns.begin(deviceID) {
		return
	}
	go func() {
		defer a.staleRuns.end(deviceID)
		ctx, cancel := context.WithTimeout(context.Background(), autoEvalTimeout)
		defer cancel()
		a.evaluateStaleRule(ctx, deviceID, time.Now())
	}()
}

// staleCandidate is a reservation that looks gone for good. The digest identifies it across
// polls; it covers the address and all MACs, so a changed reservation is a new candidate.
type staleCandidate struct {
	Res    ipamReservation
	Digest string
}

// findStaleCandidates is pure: it lists reservations whose devices have not been seen for days
// days, excluding any whose address is in use right now.
func findStaleCandidates(rt ipamRouterInput, obs []ipamObsInput, key []byte, seen map[string]time.Time, tracked *time.Time, days int, now time.Time) []staleCandidate {
	if rt.Cfg == nil || tracked == nil {
		return nil
	}
	live, usedIP := map[string]bool{}, map[string]bool{}
	for _, o := range obs {
		for _, l := range o.Obs.Leases {
			live[l.MAC], usedIP[l.IP] = true, true
		}
		for _, n := range o.Obs.Neigh {
			live[n.MAC], usedIP[n.IP] = true, true
		}
	}
	var out []staleCandidate
	for _, r := range ipamReservations(rt.Cfg) {
		if r.IP == "" || usedIP[r.IP] || !reservationUnseen(r, key, seen, live, tracked, days, now) {
			continue
		}
		macs := append([]string(nil), r.MACs...)
		sort.Strings(macs)
		r.MACs = macs // sorted, so the live comparison later is order-insensitive
		out = append(out, staleCandidate{Res: r, Digest: keyedDigest(key, staleLabel, r.IP+"|"+strings.Join(macs, ","))})
	}
	return out
}

// observationsTruncated reports whether any cached poll hit a table cap. A device beyond the
// cap is missing from the data, so "unseen" would be a guess and the stale rule must not act.
func observationsTruncated(obs []ipamObsInput) bool {
	for _, o := range obs {
		if len(o.Obs.Leases) >= ipamObsMax || len(o.Obs.Neigh) >= ipamObsMax {
			return true
		}
	}
	return false
}

// sideTablesTruncated reports whether any lease or neighbour list of the client-poll output
// reached the per-list line cap (wifiClientsOperation prints at most ipamObsMax lines of each),
// so a live device may be missing from the fresh check.
func sideTablesTruncated(preamble string) bool {
	section, n := "", 0
	check := func() bool {
		return (section == "##leases" || section == "##leaseips" || section == "##neigh") && n >= ipamObsMax
	}
	for _, line := range strings.Split(preamble, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "##") {
			if check() {
				return true
			}
			section, n = line, 0
			continue
		}
		if line != "" {
			n++
		}
	}
	return check()
}

// staleTrackingAlive reports whether last-seen tracking recorded something recently, so that
// an unseen device means "gone" and not "OpenManage was not watching".
func (a *app) staleTrackingAlive(ctx context.Context, now time.Time) bool {
	var latest *time.Time
	if err := a.db.QueryRow(ctx, `SELECT MAX(last_seen) FROM ipam_mac_seen`).Scan(&latest); err != nil || latest == nil {
		return false
	}
	return now.Sub(*latest) <= staleTrackingMaxIdle
}

func (a *app) evaluateStaleRule(ctx context.Context, deviceID string, now time.Time) {
	rule, found, err := a.loadStaleRule(ctx, deviceID)
	if err != nil || !found || !rule.Enabled || !staleDaysValid(rule.Days) {
		return // off by default
	}
	key, err := encryptionKey()
	if err != nil {
		return
	}
	in, status, _ := a.loadIPAMInputs(ctx)
	if status != 0 {
		return
	}
	var rt *ipamRouterInput
	for i := range in.Routers {
		if in.Routers[i].DeviceID == deviceID {
			rt = &in.Routers[i]
		}
	}
	if rt == nil || rt.Cfg == nil || rt.Obs == nil || !otherDHCPHostsFresh(in.Routers, deviceID, now) {
		return
	}
	if now.Sub(rt.Obs.ObservedAt) > autoObsMaxAge || rt.Obs.ObservedAt.After(now.Add(time.Minute)) || observationsTruncated(in.Observations) {
		return // unknown, so do nothing
	}
	if !a.staleTrackingAlive(ctx, now) {
		return
	}
	seen, tracked, err := a.loadMACsSeen(ctx)
	if err != nil {
		return
	}
	a.recoverStaleAuto(ctx, deviceID)
	cands := findStaleCandidates(*rt, in.Observations, key, seen, tracked, rule.Days, now)
	keep := map[int64]bool{}
	acted := false
	for _, c := range cands {
		if len(c.Res.MACs) == 0 {
			continue
		}
		it, err := a.touchAutoItem(ctx, deviceID, autoCandidate{IP: c.Res.IP, MAC: c.Res.MACs[0]}, c.Digest, autoRuleStaleRemoval, rt.Obs.ObservedAt)
		if err != nil {
			continue
		}
		keep[it.ID] = true
		if it.Status != autoStatusConfirming || it.SeenCount < autoConfirmSightings || now.Sub(it.CreatedAt) < staleGrace || acted || a.autoCapReached(ctx, deviceID) {
			continue
		}
		acted = a.removeStaleReservation(ctx, key, rule, it, c, now)
	}
	// Items whose reservation is no longer stale (the device came back, or it was changed by
	// hand) are dropped; settled items stay as history.
	rows, err := a.db.Query(ctx, `SELECT id FROM ipam_auto_changes WHERE device_id=$1 AND rule=$2 AND status IN ('confirming','waiting')`, deviceID, autoRuleStaleRemoval)
	if err != nil {
		return
	}
	var gone []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil && !keep[id] {
			gone = append(gone, id)
		}
	}
	if rows.Err() != nil {
		rows.Close()
		return
	}
	rows.Close()
	for _, id := range gone {
		_, _ = a.db.Exec(ctx, `DELETE FROM ipam_auto_changes WHERE id=$1 AND status IN ('confirming','waiting')`, id)
	}
}

// removeStaleReservation removes one reservation through the I3 workflow. It returns true when
// the router was contacted (the pass's one change is used up).
func (a *app) removeStaleReservation(ctx context.Context, key []byte, rule staleRule, it autoItem, c staleCandidate, now time.Time) bool {
	claimed, ok := a.autoUpdate(ctx, it.ID, []string{autoStatusConfirming}, autoStatusApplying, "", "", "", "attempted_at=NOW()")
	if !ok {
		return false
	}
	deviceID := claimed.DeviceID
	deps, msg := a.reservationDepsFor(ctx, deviceID, "")
	if msg != "" {
		a.autoRetryLater(ctx, claimed)
		return false
	}
	session, err := deps.open()
	if err != nil {
		a.autoRetryLater(ctx, claimed)
		return false
	}
	// A fresh read of the lease table and reservations, so a device that came back is seen.
	poll := session.run(wifiClientsOperation)
	hosts, herr := readDHCPHosts(session)
	session.Close()
	if poll.Status != "ok" || herr != nil || sideTablesTruncated(leaseSection(poll.Output)) {
		a.autoRetryLater(ctx, claimed)
		return false
	}
	fresh := buildObservation(parseSideTables(leaseSection(poll.Output)), true, now)
	a.ingestObservationsAs(ctx, ingestSourcePoll, deviceID, fresh)
	for _, m := range c.Res.MACs {
		for _, l := range fresh.Leases {
			if l.MAC == m || l.IP == c.Res.IP {
				a.autoRetryLater(ctx, claimed) // back on the network, or the address is in use
				return false
			}
		}
		for _, n := range fresh.Neigh {
			if n.MAC == m || n.IP == c.Res.IP {
				a.autoRetryLater(ctx, claimed)
				return false
			}
		}
	}
	// The reservation on the router must still be exactly the one that was judged stale.
	var cur *dhcpHost
	for i := range hosts {
		if hosts[i].IP == c.Res.IP && sameStrings(hosts[i].MACs, c.Res.MACs) {
			cur = &hosts[i]
			break
		}
	}
	if cur == nil {
		// The snapshot still lists a reservation the live router no longer has. Settle the item
		// so every poll does not open a session for a change that cannot happen; a later
		// snapshot will either drop it or propose a fresh candidate.
		_, _ = a.autoUpdate(ctx, claimed.ID, []string{autoStatusApplying}, autoStatusFailed,
			"the reservation is no longer on the router, so nothing was removed", "ipam.auto.failed", "", "")
		return false
	}
	plan, perr := planReservation(dhcpReservationRequest{Op: reservationOpRemove, Section: cur.Section}, hosts, nil, &fresh, "")
	if perr != nil || len(plan.ClientImpact) > 0 {
		a.autoRetryLater(ctx, claimed)
		return false
	}
	extra := map[string]any{"automatic": true, "auto_item": claimed.ID, "rule": autoRuleStaleRemoval, "stale_days": rule.Days}
	rec, outcome, detail, _, _ := a.execReservationPlan(ctx, key, deviceID, "", plan, dhcpHostListDigest(key, hosts), false, extra)
	if outcome == "" {
		a.autoRetryLater(ctx, claimed) // never started: nothing was staged
		return false
	}
	_, _ = a.db.Exec(context.WithoutCancel(ctx), `INSERT INTO ipam_auto_attempts(device_id) VALUES($1)`, deviceID)
	newStatus, auditAction := autoStatusFailed, "ipam.auto.failed"
	switch outcome {
	case "applied":
		newStatus, auditAction = autoStatusApplied, "ipam.auto.applied"
	case "rolled_back":
		newStatus, auditAction = autoStatusRolledBack, "ipam.auto.rolled_back"
	}
	sets := "change_id=$5, notified_for=$6"
	if newStatus == autoStatusApplied {
		sets += ", applied_at=NOW()"
	}
	done, ok := a.autoUpdate(ctx, claimed.ID, []string{autoStatusApplying}, newStatus, detail, auditAction, "", sets, rec.ID, newStatus)
	if !ok {
		return true
	}
	text := "OpenManage removed the DHCP reservation at " + done.IP + " because the device was not seen for " + strconv.Itoa(rule.Days) + " days (automatic rule). Undo it on the Addresses page if it is not wanted."
	if newStatus != autoStatusApplied {
		text = "OpenManage tried to remove the stale reservation at " + done.IP + " automatically, but the change was not kept (" + newStatus + "). Nothing is left half-applied. See the Addresses page."
	}
	a.autoNotify(ctx, autoRule{NotifyDestinationID: rule.NotifyDestinationID}, done, text)
	return true
}

type staleRuleJSON struct {
	DeviceID            string  `json:"device_id"`
	Name                string  `json:"name"`
	Enabled             bool    `json:"enabled"`
	Days                int     `json:"days"`
	NotifyDestinationID *string `json:"notify_destination_id"`
}

// listStaleRules serves GET /api/ipam/stale-rules (administrators and operators).
func (a *app) listStaleRules(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_stale_rules") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT d.id::text, d.name, COALESCE(s.enabled,FALSE), COALESCE(s.days,$1), s.notify_destination_id::text
		FROM devices d LEFT JOIN ipam_stale_rules s ON s.device_id=d.id WHERE d.dhcp_host ORDER BY d.name, d.id`, checkDefaultStaleDays)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the stale-device rules")
		return
	}
	defer rows.Close()
	out := []staleRuleJSON{}
	for rows.Next() {
		var x staleRuleJSON
		if err := rows.Scan(&x.DeviceID, &x.Name, &x.Enabled, &x.Days, &x.NotifyDestinationID); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read the stale-device rules")
			return
		}
		out = append(out, x)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read stale reservation rules")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": out, "daily_cap": autoDailyCap, "grace_hours": int(staleGrace / time.Hour)})
}

type staleRuleRequest struct {
	Enabled             bool    `json:"enabled"`
	Days                int     `json:"days"`
	NotifyDestinationID *string `json:"notify_destination_id"`
}

// putStaleRule serves PUT /api/devices/{id}/ipam-stale-rule (administrators). Off until saved
// enabled, and only on the router marked as the DHCP host.
func (a *app) putStaleRule(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_stale_rule") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in staleRuleRequest
	if err := decodeJSONBody(w, r, staleBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid rule")
		return
	}
	if !staleDaysValid(in.Days) {
		writeError(w, http.StatusBadRequest, "days must be between "+strconv.Itoa(checkMinStaleDays)+" and "+strconv.Itoa(checkMaxStaleDays))
		return
	}
	dest := ""
	if in.NotifyDestinationID != nil && *in.NotifyDestinationID != "" {
		dest = strings.ToLower(*in.NotifyDestinationID)
		if !validUUID(dest) {
			writeError(w, http.StatusBadRequest, "invalid notification destination")
			return
		}
	}
	if in.Enabled {
		if _, err := encryptionKey(); err != nil {
			writeError(w, http.StatusServiceUnavailable, "the automatic rule needs the server encryption key to be configured")
			return
		}
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	isHost, err := a.deviceIsDHCPHost(ctx, deviceID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load device")
		return
	}
	if !isHost {
		writeError(w, http.StatusUnprocessableEntity, "the automatic rule can only be set on the router marked as the DHCP host")
		return
	}
	if dest != "" {
		var disabled bool
		err := a.db.QueryRow(ctx, `SELECT disabled FROM chat_destinations WHERE id=$1`, dest).Scan(&disabled)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "chat destination not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load the chat destination")
			return
		}
		if disabled {
			writeError(w, http.StatusConflict, "this chat destination is turned off")
			return
		}
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the rule")
		return
	}
	defer tx.Rollback(ctx)
	var was bool
	err = tx.QueryRow(ctx, `SELECT COALESCE((SELECT enabled FROM ipam_stale_rules WHERE device_id=$1), FALSE)`, deviceID).Scan(&was)
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO ipam_stale_rules(device_id,enabled,days,notify_destination_id,updated_by,updated_at)
			VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5::uuid,NOW())
			ON CONFLICT (device_id) DO UPDATE SET enabled=EXCLUDED.enabled, days=EXCLUDED.days,
				notify_destination_id=EXCLUDED.notify_destination_id, updated_by=EXCLUDED.updated_by, updated_at=NOW()`,
			deviceID, in.Enabled, in.Days, dest, user.ID)
	}
	if err == nil {
		err = setUserFact(ctx, tx, ufIPAMRule, "stale:"+deviceID, user.ID, false)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "ipam.stale_rule.update", "device", deviceID, map[string]any{
			"enabled": in.Enabled, "was_enabled": was, "days": in.Days, "notify_destination_id": nilIfEmpty(dest)})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the rule")
		return
	}
	var dp *string
	if dest != "" {
		dp = &dest
	}
	writeJSON(w, http.StatusOK, staleRuleJSON{DeviceID: deviceID, Enabled: in.Enabled, Days: in.Days, NotifyDestinationID: dp})
}

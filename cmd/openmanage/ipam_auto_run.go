package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// The automatic conflict rule at work (plan.md Section 11, phase I3b). One evaluation per
// DHCP-host poll: find fixed-address devices inside the pool (ipam_auto.go), keep a row per
// device in ipam_auto_changes, and when a candidate has been seen on separate polls, holds no
// live lease, and the change has no client impact, run it through the I3 reservation
// workflow (preview, uci apply with 60 s rollback, read-back over a fresh connection,
// confirm). Nothing here talks to a device except through that workflow and one fresh
// read-only poll of the router's lease table.
//
// Safety order: rule off => nothing; stale or missing polls => nothing; lease on the address,
// several claimants, any client impact or any refusal => notify and wait; at most one change
// per router per evaluation and autoDailyCap per rolling day; an undone, failed or rolled
// back item is never retried until an administrator re-enables it.

const (
	autoMACLabel     = "openmanage:ipam-auto-mac:v1"
	autoStaleApply   = 10 * time.Minute
	autoEvalTimeout  = 4 * time.Minute
	autoItemListSize = 100
)

func autoObservationsComplete(observations []ipamObsInput) bool {
	return !observationsTruncated(observations)
}

func autoPollComplete(preamble string) bool {
	return !sideTablesTruncated(preamble)
}

// autoRule is the per-router setting. No row means off.
type autoRule struct {
	DeviceID            string
	Enabled             bool
	Action              string
	NotifyDestinationID string
}

type autoItem struct {
	ID           int64
	DeviceID     string
	IP           string
	MACHint      string
	Rule         string
	Status       string
	Detail       string
	SeenCount    int
	LastSeenAt   *time.Time
	ChangeID     *int64
	UndoChangeID *int64
	NotifiedFor  string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	AppliedAt    *time.Time
	UndoneAt     *time.Time
}

const autoItemColumns = `id, device_id::text, ip, mac_hint, rule, status, detail, seen_count, last_seen_at, change_id,
	undo_change_id, notified_for, created_at, updated_at, applied_at, undone_at`

func scanAutoItem(row pgx.Row, it *autoItem) error {
	return row.Scan(&it.ID, &it.DeviceID, &it.IP, &it.MACHint, &it.Rule, &it.Status, &it.Detail, &it.SeenCount, &it.LastSeenAt,
		&it.ChangeID, &it.UndoChangeID, &it.NotifiedFor, &it.CreatedAt, &it.UpdatedAt, &it.AppliedAt, &it.UndoneAt)
}

// autoRunTracker keeps one evaluation per router in flight.
type autoRunTracker struct {
	mu      sync.Mutex
	running map[string]bool
}

func (t *autoRunTracker) begin(id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.running[id] {
		return false
	}
	if t.running == nil {
		t.running = map[string]bool{}
	}
	t.running[id] = true
	return true
}

func (t *autoRunTracker) end(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.running, id)
}

// wakeAutoRule is called after a DHCP host's client poll. It costs one small query when the
// rule is off.
func (a *app) wakeAutoRule(deviceID string) {
	if !a.autoRuns.begin(deviceID) {
		return
	}
	go func() {
		defer a.autoRuns.end(deviceID)
		ctx, cancel := context.WithTimeout(context.Background(), autoEvalTimeout)
		defer cancel()
		a.evaluateAutoRule(ctx, deviceID, time.Now())
	}()
}

func (a *app) loadAutoRule(ctx context.Context, deviceID string) (autoRule, bool, error) {
	r := autoRule{DeviceID: deviceID}
	var dest *string
	err := a.db.QueryRow(ctx, `SELECT enabled, action, notify_destination_id::text FROM ipam_auto_rules WHERE device_id=$1`, deviceID).
		Scan(&r.Enabled, &r.Action, &dest)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false, nil
	}
	if dest != nil {
		r.NotifyDestinationID = *dest
	}
	return r, err == nil, err
}

// touchAutoItem records one sighting of a candidate. A sighting counts once per poll: the
// router's observation time must be newer than the last counted one.
func (a *app) touchAutoItem(ctx context.Context, deviceID string, c autoCandidate, macKey, rule string, seenAt time.Time) (autoItem, error) {
	var it autoItem
	err := scanAutoItem(a.db.QueryRow(ctx, `INSERT INTO ipam_auto_changes(device_id,ip,mac_key,mac_hint,rule,status,seen_count,last_seen_at)
		VALUES($1,$2,$3,$4,$5,'confirming',1,$6)
		ON CONFLICT (device_id,ip,mac_key) DO UPDATE SET
			seen_count = CASE WHEN ipam_auto_changes.status IN ('confirming','waiting')
				AND (ipam_auto_changes.last_seen_at IS NULL OR ipam_auto_changes.last_seen_at < EXCLUDED.last_seen_at)
				THEN ipam_auto_changes.seen_count+1 ELSE ipam_auto_changes.seen_count END,
			last_seen_at = CASE WHEN ipam_auto_changes.status IN ('confirming','waiting')
				THEN GREATEST(COALESCE(ipam_auto_changes.last_seen_at, EXCLUDED.last_seen_at), EXCLUDED.last_seen_at)
				ELSE ipam_auto_changes.last_seen_at END,
			rule = CASE WHEN ipam_auto_changes.status IN ('confirming','waiting') THEN EXCLUDED.rule ELSE ipam_auto_changes.rule END,
			updated_at = NOW()
		RETURNING `+autoItemColumns, deviceID, c.IP, macKey, maskMAC(c.MAC), rule, seenAt), &it)
	return it, err
}

// autoUpdate moves an item between statuses in one transaction with its audit event. It only
// acts on an item currently in one of the from statuses and reports whether it did. extraSQL
// may set more columns and refers to extraArgs as $5 and up. An empty auditAction skips the
// audit event (used for silent retries). No audit detail carries a full MAC or a name.
func (a *app) autoUpdate(ctx context.Context, id int64, from []string, status, detail, auditAction, actor, extraSQL string, extraArgs ...any) (autoItem, bool) {
	var it autoItem
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return it, false
	}
	defer tx.Rollback(ctx)
	sql := `UPDATE ipam_auto_changes SET status=$3, detail=$4, updated_at=NOW()`
	if extraSQL != "" {
		sql += ", " + extraSQL
	}
	args := append([]any{id, from, status, detail}, extraArgs...)
	err = scanAutoItem(tx.QueryRow(ctx, sql+` WHERE id=$1 AND status=ANY($2) RETURNING `+autoItemColumns, args...), &it)
	if err != nil {
		return it, false
	}
	if auditAction != "" {
		d := map[string]any{"item_id": it.ID, "ip": it.IP, "mac_hint": it.MACHint, "rule": it.Rule, "status": it.Status,
			"change_id": it.ChangeID, "undo_change_id": it.UndoChangeID, "detail": it.Detail, "automatic": actor == ""}
		if err = insertAuditEvent(ctx, tx, actor, auditAction, "device", it.DeviceID, d); err != nil {
			return autoItem{}, false
		}
	}
	if tx.Commit(ctx) != nil {
		return autoItem{}, false
	}
	return it, true
}

// recoverStaleAuto settles items a restart or crash left in flight. An item stuck applying
// is failed (and so is not retried); one stuck undoing goes back to applied so the
// administrator can try the undo again.
func (a *app) recoverStaleAuto(ctx context.Context, deviceID string) {
	_, _ = a.db.Exec(ctx, `UPDATE ipam_auto_changes SET status='failed', updated_at=NOW(),
		detail='interrupted while applying; check the reservations on the router, then re-enable if needed'
		WHERE device_id=$1 AND status='applying' AND updated_at < NOW() - ($2 * INTERVAL '1 second')`, deviceID, int(autoStaleApply.Seconds()))
	_, _ = a.db.Exec(ctx, `UPDATE ipam_auto_changes SET status='applied', updated_at=NOW(),
		detail='an undo was interrupted; try it again'
		WHERE device_id=$1 AND status='undoing' AND updated_at < NOW() - ($2 * INTERVAL '1 second')`, deviceID, int(autoStaleApply.Seconds()))
}

// evaluateAutoRule is one pass of the rule for one DHCP host. It never returns an error: every
// refusal is a silent no-op or a waiting item.
func (a *app) evaluateAutoRule(ctx context.Context, deviceID string, now time.Time) {
	rule, found, err := a.loadAutoRule(ctx, deviceID)
	if err != nil || !found || !rule.Enabled || !autoActionValid(rule.Action) {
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
	if rt == nil {
		return
	}
	if !otherDHCPHostsFresh(in.Routers, deviceID, now) {
		a.autoNotes.set(deviceID, now, autoNoteOtherHosts)
		return
	}
	a.recoverStaleAuto(ctx, deviceID)
	_, _ = a.db.Exec(ctx, `DELETE FROM ipam_auto_attempts WHERE attempted_at < NOW() - INTERVAL '3 days'`)
	cands, skips, fresh := findAutoCandidates(*rt, in.Observations, in.Managed, now)
	if !fresh {
		// no recent poll or snapshot: unknown, so do nothing
		if rt.Cfg == nil {
			a.autoNotes.set(deviceID, now, autoNoteNoConfig)
		} else {
			a.autoNotes.set(deviceID, now, autoNoteNoPoll)
		}
		return
	}
	if !autoObservationsComplete(in.Observations) {
		a.autoNotes.set(deviceID, now, autoNoteTruncated)
		return // a cached lease or neighbour list hit its cap and may be incomplete: unknown, do nothing
	}
	if len(cands) == 0 {
		a.autoNotes.set(deviceID, now, autoNoteNone+autoSkipText(skips))
	}
	keep := map[int64]bool{}
	acted, early, pending := false, 0, 0
	for _, c := range cands {
		it, err := a.touchAutoItem(ctx, deviceID, c, keyedDigest(key, autoMACLabel, c.MAC), rule.Action, rt.Obs.ObservedAt)
		if err != nil {
			continue
		}
		keep[it.ID] = true
		if (it.Status != autoStatusConfirming && it.Status != autoStatusWaiting) || it.SeenCount < autoConfirmSightings {
			if it.Status == autoStatusConfirming && it.SeenCount < autoConfirmSightings {
				early++
			}
			continue // done, in flight, or not yet seen on enough polls
		}
		switch {
		case c.Ambiguous:
			a.autoWait(ctx, rule, it, autoWaitAmbiguous)
		case c.LeaseHeld:
			a.autoWait(ctx, rule, it, autoWaitLease)
		case acted:
			// One automatic change per router per pass; the rest wait for the next poll.
			pending++
		case a.autoCapReached(ctx, deviceID):
			a.autoWait(ctx, rule, it, autoWaitDailyLimit)
		default:
			acted = a.actOnAutoCandidate(ctx, key, rule, it, c, now)
			if !acted {
				pending++ // backed off or waiting; tried again next poll
			}
		}
	}
	if early > 0 {
		a.autoNotes.set(deviceID, now, autoNoteSightings(early, autoConfirmSightings, a.clientPollEvery(ctx))+autoSkipText(skips))
	} else if pending > 0 {
		a.autoNotes.set(deviceID, now, autoNotePending+autoSkipText(skips))
	} else if len(cands) > 0 {
		a.autoNotes.set(deviceID, now, "Checked: every fixed-address device found is already handled or waiting for you (see the list below)."+autoSkipText(skips))
	}
	// Waiting items whose condition cleared (the lease expired, the device went away, someone
	// fixed it by hand) are dropped; settled items stay as history.
	rows, err := a.db.Query(ctx, `SELECT id FROM ipam_auto_changes WHERE device_id=$1 AND rule IN ('reservation','pool_exclusion') AND status IN ('confirming','waiting')`, deviceID)
	if err != nil {
		return
	}
	var stale []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil && !keep[id] {
			stale = append(stale, id)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("ipam auto cleanup: %v", err)
	}
	rows.Close()
	for _, id := range stale {
		_, _ = a.db.Exec(ctx, `DELETE FROM ipam_auto_changes WHERE id=$1 AND status IN ('confirming','waiting')`, id)
	}
}

// addressInLivePool reports whether ip lies in a usable DHCP pool of a config built from live data.
func addressInLivePool(cfg uciConfig, ip net.IP) bool {
	v, ok := ip4Uint(ip)
	if !ok {
		return false
	}
	for _, s := range ipamSubnets(cfg) {
		if s.hasPool && s.network.Contains(ip) && v >= s.poolLo && v <= s.poolHi {
			return true
		}
	}
	return false
}

func (a *app) autoCapReached(ctx context.Context, deviceID string) bool {
	var n int
	err := a.db.QueryRow(ctx, `SELECT count(*) FROM ipam_auto_attempts WHERE device_id=$1 AND attempted_at > NOW() - INTERVAL '24 hours'`, deviceID).Scan(&n)
	return err != nil || n >= autoDailyCap
}

// autoWait records that the rule is waiting for the user, notifying once per item.
func (a *app) autoWait(ctx context.Context, rule autoRule, it autoItem, detail string) {
	if it.Status == autoStatusWaiting && it.Detail == detail && it.NotifiedFor == autoStatusWaiting {
		return
	}
	action := ""
	if it.NotifiedFor != autoStatusWaiting {
		action = "ipam.auto.waiting"
	}
	sets := ""
	if action != "" {
		sets = "notified_for='waiting', attempted_at=NULL"
	} else {
		sets = "attempted_at=NULL"
	}
	updated, ok := a.autoUpdate(ctx, it.ID, []string{autoStatusConfirming, autoStatusWaiting, autoStatusApplying}, autoStatusWaiting, detail, action, "", sets)
	if ok && action != "" {
		a.autoNotify(ctx, rule, updated, "OpenManage found a device using the fixed address "+updated.IP+" inside the DHCP pool, but did not change anything: "+detail+" See the Addresses page.")
	}
}

// autoRetryLater puts an item that was claimed for an attempt back, without counting it.
func (a *app) autoRetryLater(ctx context.Context, it autoItem) {
	_, _ = a.autoUpdate(ctx, it.ID, []string{autoStatusApplying}, autoStatusConfirming, autoRetryBusy, "", "", "attempted_at=NULL")
}

// actOnAutoCandidate makes one automatic change. It returns true when an attempt was made
// (the pass's one change is used up), false when it backed off without touching the router.
func (a *app) actOnAutoCandidate(ctx context.Context, key []byte, rule autoRule, it autoItem, c autoCandidate, now time.Time) bool {
	claimed, ok := a.autoUpdate(ctx, it.ID, []string{autoStatusConfirming, autoStatusWaiting}, autoStatusApplying, "", "", "", "attempted_at=NOW()")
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
	// A fresh read of the lease table, so a lease granted since the last poll is seen.
	poll := session.run(wifiClientsOperation)
	hosts, herr := readDHCPHosts(session)
	ires := session.runWrite(opUCIGetInterfaces, map[string]string{"config": "network", "type": "interface"})
	pools, perr := readDHCPPools(session)
	session.Close()
	cfg, nerr := parseNetworkInterfaces(ires.Output)
	if poll.Status != "ok" || herr != nil || ires.Status != "ok" || nerr != nil || perr != nil {
		a.autoRetryLater(ctx, claimed)
		return false
	}
	if !autoPollComplete(leaseSection(poll.Output)) {
		a.autoWait(ctx, rule, claimed, autoWaitLeasesIncomplete)
		return false
	}
	tables := parseSideTables(leaseSection(poll.Output))
	fresh := buildObservation(tables, true, now)
	a.ingestObservationsAs(ctx, ingestSourcePoll, deviceID, fresh)
	for _, l := range fresh.Leases {
		if l.MAC == c.MAC {
			a.autoRetryLater(ctx, claimed) // it now holds a lease: not a fixed address any more
			return false
		}
		if l.IP == c.IP {
			a.autoWait(ctx, rule, claimed, autoWaitLease)
			return false
		}
	}

	var plan reservationPlan
	digest := ""
	switch rule.Action {
	case autoRulePoolExclusion:
		addDHCPPoolsToConfig(cfg, pools)
		var reason string
		if plan, reason = planPoolExclusion(cfg, pools, net.ParseIP(c.IP)); reason != "" {
			a.autoWait(ctx, rule, claimed, "Excluding the address from the DHCP pool was not possible: "+reason+".")
			return false
		}
	default:
		// The address must still be inside a live DHCP pool; the snapshot may be stale.
		addDHCPPoolsToConfig(cfg, pools)
		if !addressInLivePool(cfg, net.ParseIP(c.IP)) {
			a.autoWait(ctx, rule, claimed, autoWaitNotInPool)
			return false
		}
		section, err := newReservationSection(hosts)
		if err != nil {
			a.autoRetryLater(ctx, claimed)
			return false
		}
		req := dhcpReservationRequest{Op: reservationOpAdd, IP: c.IP, MACs: []string{c.MAC}}
		var perr *reservationPlanError
		if plan, perr = planReservation(req, hosts, ipamSubnets(cfg), &fresh, section, a.ipamObs.others(deviceID)...); perr != nil {
			a.autoWait(ctx, rule, claimed, autoWaitRefused)
			return false
		}
		digest = dhcpHostListDigest(key, hosts)
	}
	if len(plan.ClientImpact) > 0 {
		a.autoWait(ctx, rule, claimed, autoWaitImpact)
		return false
	}

	extra := map[string]any{"automatic": true, "auto_item": claimed.ID, "rule": rule.Action}
	rec, outcome, detail, _, _ := a.execReservationPlan(ctx, key, deviceID, "", plan, digest, false, extra)
	if outcome == "" {
		// Never started: nothing was staged on the router, so it may be tried again.
		a.autoRetryLater(ctx, claimed)
		return false
	}
	_, _ = a.db.Exec(context.WithoutCancel(ctx), `INSERT INTO ipam_auto_attempts(device_id) VALUES($1)`, deviceID)
	// From here the router was contacted. Even when the config_changes row could not be
	// finished, the item records the outcome so a failed or rolled back change is never retried.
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
		log.Printf("ipam auto: could not record the result of change %d", rec.ID)
		return true
	}
	text := "OpenManage added a DHCP reservation for the fixed-address device at " + done.IP + " (automatic rule). Undo it on the Addresses page if it is not wanted."
	if rule.Action == autoRulePoolExclusion {
		text = "OpenManage excluded " + done.IP + " from the DHCP pool (automatic rule). Undo it on the Addresses page if it is not wanted."
	}
	if newStatus != autoStatusApplied {
		text = "OpenManage tried to resolve a fixed-address clash at " + done.IP + " automatically, but the change was not kept (" + newStatus + "). Nothing is left half-applied. See the Addresses page."
	}
	a.autoNotify(ctx, rule, done, text)
	return true
}

// execReservationPlan stores a preview, claims it, runs it on the device and records the
// outcome, all through the I3 workflow. userID is empty for an automatic change. An empty
// outcome means the change never started (nothing was staged on the device); a non-empty
// outcome with a non-zero status means it ran but its record could not be finished.
func (a *app) execReservationPlan(ctx context.Context, key []byte, deviceID, userID string, plan reservationPlan, listDigest string, acknowledged bool, extra map[string]any) (dhcpReservationRecord, string, string, int, string) {
	rec, err := a.storeReservationPreview(ctx, key, deviceID, userID, plan, listDigest, acknowledged)
	if err != nil {
		return rec, "", "", http.StatusInternalServerError, "could not record the change"
	}
	claimed, st, sec, status, _, msg := a.claimDHCPReservation(ctx, key, rec.ID, userID)
	if status != 0 {
		// Do not leave a previewed row that could be applied by hand later.
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = a.db.Exec(saveCtx, `UPDATE config_changes SET status='failed', detail='not started', finished_at=NOW() WHERE id=$1 AND status='previewed'`, rec.ID)
		return rec, "", "", status, msg
	}
	outcome, detail := a.runDHCPReservation(ctx, key, deviceID, st, sec, userID)
	if extra == nil {
		extra = map[string]any{}
	}
	extra["detail"] = detail
	if err := a.finishReservation(&claimed, st, outcome, detail, userID, extra); err != nil {
		return claimed, outcome, detail, http.StatusInternalServerError, "the change finished as " + outcome + " but could not be recorded"
	}
	return claimed, outcome, detail, 0, ""
}

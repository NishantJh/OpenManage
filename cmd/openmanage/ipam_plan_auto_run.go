package main

import (
	"context"
	"log"
	"time"
)

// Address-plan Auto mode at work (plan.md Section 11, phase I5). One evaluation per DHCP-host
// poll, off unless an administrator turned it on for that router.
//
// Safety order: rule off => nothing; stale poll or missing data => nothing; only a tagged
// client already inside its role range and without a reservation is considered, so no
// connected device is moved; one change per router per pass; the automatic-change daily cap
// (shared with the I3b rule) applies; a failed, rolled-back or applied item is never retried.
// The change itself goes through the I3 reservation workflow (preview, uci apply with the
// 60 second rollback, read-back over a fresh connection, confirm), so it keeps the backup,
// audit and Undo of a hand-made change.

// wakePlanAuto is called after a DHCP host's client poll. It costs one small query when the
// rule is off.
func (a *app) wakePlanAuto(deviceID string) {
	if !a.planAutoRuns.begin(deviceID) {
		return
	}
	go func() {
		defer a.planAutoRuns.end(deviceID)
		ctx, cancel := context.WithTimeout(context.Background(), autoEvalTimeout)
		defer cancel()
		a.evaluatePlanAuto(ctx, deviceID, time.Now())
	}()
}

// evaluatePlanAuto is one pass of the rule for one DHCP host. It never returns an error: every
// refusal is a silent no-op or a recorded failure.
func (a *app) evaluatePlanAuto(ctx context.Context, deviceID string, now time.Time) {
	rule, found, err := a.loadPlanAutoRule(ctx, deviceID)
	if err != nil || !found || !rule.Enabled {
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
	if rt == nil || rt.Obs == nil || now.Sub(rt.Obs.ObservedAt) > autoObsMaxAge || rt.Obs.ObservedAt.After(now.Add(time.Minute)) {
		return // no recent poll: unknown, so do nothing
	}
	if !otherDHCPHostsFresh(in.Routers, deviceID, now) {
		return // another DHCP host may know a client we cannot see
	}
	if !autoObservationsComplete(in.Observations) {
		return // a cached lease or neighbour list hit its cap: unknown, so do nothing
	}
	// A restart or crash can leave a claim in flight; fail it rather than block the device
	// forever. The change itself is never retried automatically.
	_, _ = a.db.Exec(ctx, `UPDATE ipam_plan_auto_changes SET status='failed', updated_at=NOW(),
		detail='interrupted while applying; check the reservation on the router, then remove this row to retry'
		WHERE device_id=$1 AND status='applying' AND updated_at < NOW() - ($2 * INTERVAL '1 second')`, deviceID, int(autoStaleApply.Seconds()))
	roles, err := loadPlanRoles(ctx, a.db, deviceID)
	if err != nil {
		return
	}
	tags, err := a.loadPlanTags(ctx, deviceID)
	if err != nil {
		return
	}
	v := buildIPAMView(in)
	subnets := routerSubnets(v, deviceID)
	clients := planLiveClients(append([]*ipamObservation{rt.Obs}, a.ipamObs.others(deviceID)...), subnets, tags, key, deviceID)
	reserved := map[string]bool{}
	for _, res := range ipamReservations(rt.Cfg) {
		for _, m := range res.MACs {
			reserved[m] = true
		}
	}
	cands := planAutoCandidates(planProposals(v, deviceID, roles, clients, reserved), clients)
	if len(cands) == 0 {
		return
	}
	if a.autoCapReached(ctx, deviceID) {
		return // the shared daily cap is reached; Ask mode still offers the proposal
	}
	// One change per pass; the rest wait for the next poll.
	a.actOnPlanAutoCandidate(ctx, key, rule, cands[0], now)
}

// actOnPlanAutoCandidate claims one candidate and runs it through the I3 workflow. It never
// touches a device when the data is stale or the plan would move the client.
func (a *app) actOnPlanAutoCandidate(ctx context.Context, key []byte, rule planAutoRule, c planAutoCandidate, now time.Time) {
	itemID, ok := a.claimPlanAutoChange(ctx, c.DeviceID, c, keyedDigest(key, planAutoMACLabel, c.MAC))
	if !ok {
		return // already handled, or another pass claimed it
	}
	deps, msg := a.reservationDepsFor(ctx, c.DeviceID, "")
	if msg != "" {
		a.dropPlanAutoClaim(ctx, itemID)
		return
	}
	session, err := deps.open()
	if err != nil {
		a.dropPlanAutoClaim(ctx, itemID)
		return
	}
	// A fresh read, so a lease or reservation granted since the last poll is seen.
	poll := session.run(wifiClientsOperation)
	hosts, herr := readDHCPHosts(session)
	ires := session.runWrite(opUCIGetInterfaces, map[string]string{"config": "network", "type": "interface"})
	pools, perr := readDHCPPools(session)
	session.Close()
	cfg, nerr := parseNetworkInterfaces(ires.Output)
	if poll.Status != "ok" || herr != nil || ires.Status != "ok" || nerr != nil || perr != nil {
		a.dropPlanAutoClaim(ctx, itemID)
		return
	}
	if !autoPollComplete(leaseSection(poll.Output)) {
		a.dropPlanAutoClaim(ctx, itemID)
		return
	}
	fresh := buildObservation(parseSideTables(leaseSection(poll.Output)), true, now)
	a.ingestObservationsAs(ctx, ingestSourcePoll, c.DeviceID, fresh)
	still := false
	for _, l := range fresh.Leases {
		still = still || (l.MAC == c.MAC && l.IP == c.IP)
	}
	for _, n := range fresh.Neigh {
		still = still || (n.MAC == c.MAC && n.IP == c.IP)
	}
	if !still {
		a.finishPlanAutoChange(ctx, itemID, "failed", "the device no longer uses this address", 0)
		return
	}
	addDHCPPoolsToConfig(cfg, pools)
	section, err := newReservationSection(hosts)
	if err != nil {
		a.dropPlanAutoClaim(ctx, itemID)
		return
	}
	req := dhcpReservationRequest{Op: reservationOpAdd, IP: c.IP, MACs: []string{c.MAC}, Name: autoReservationName(hosts, &fresh, c.MAC)}
	plan, perr2 := planReservation(req, hosts, ipamSubnets(cfg), &fresh, section, a.ipamObs.others(c.DeviceID)...)
	if perr2 != nil {
		a.finishPlanAutoChange(ctx, itemID, "failed", perr2.Message, 0)
		return
	}
	if len(plan.ClientImpact) > 0 {
		// Should be impossible for a current-address proposal; never move a client.
		a.finishPlanAutoChange(ctx, itemID, "failed", "the change could move a connected device", 0)
		return
	}
	digest := dhcpHostListDigest(key, hosts)
	rec, outcome, detail, _, _ := a.execReservationPlan(ctx, key, c.DeviceID, "", plan, digest, false,
		map[string]any{"automatic": true, "plan_auto": true, "role": c.Role})
	if outcome == "" {
		// Never started: nothing was staged on the router, so it may be tried again.
		a.dropPlanAutoClaim(ctx, itemID)
		return
	}
	_, _ = a.db.Exec(context.WithoutCancel(ctx), `INSERT INTO ipam_auto_attempts(device_id) VALUES($1)`, c.DeviceID)
	newStatus := "failed"
	switch outcome {
	case "applied":
		newStatus = "applied"
	case "rolled_back":
		newStatus = "rolled_back"
	}
	a.finishPlanAutoChange(ctx, itemID, newStatus, detail, rec.ID)
	text := "OpenManage reserved " + c.IP + " for a tagged device in the " + c.Role + " range (automatic address plan). Undo it from the reservation history if it is not wanted."
	if newStatus != "applied" {
		text = "OpenManage tried to reserve " + c.IP + " for the " + c.Role + " range automatically, but the change was not kept (" + newStatus + "). Nothing is left half-applied. See the Addresses page."
	}
	a.planAutoNotify(ctx, c.DeviceID, rule.NotifyDestinationID, text)
	if newStatus != "applied" {
		log.Printf("ipam plan auto: change %d for %s ended %s", rec.ID, c.DeviceID, newStatus)
	}
}

// planAutoNotify sends the same fixed, secret-free message the I3b rule uses, through the
// router's chosen chat destination.
func (a *app) planAutoNotify(ctx context.Context, deviceID, destinationID, text string) {
	if destinationID == "" {
		return
	}
	if ok, _ := autoChatSends.allow(deviceID, time.Now()); !ok {
		return
	}
	a.notifyChatDestination(ctx, destinationID, text)
}

package main

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"
)

// MC1: no-cable mesh apply, for access points the app reaches over Wi-Fi only (design:
// docs/dev/design/one-button-setup.md 8.5). The cable path applies and confirms one node at a
// time and relies on the cable to reach a node again. Here every node is armed with its own
// rpcd rollback timer first, so a node the app cannot reach again reverts on the device
// itself, with no cable and no app action:
//  1. STP step on cabled nodes, as in the cable path. No-cable nodes stage stp inside their
//     armed apply instead, so the device timer reverts it with everything else.
//  2. Arm: no-cable nodes first (their old Wi-Fi path may vanish once a cabled node changes
//     channel), cabled nodes last. Nothing is confirmed yet.
//  3. Settle: read back every node over a fresh connection (a no-cable node can only answer
//     across the new mesh), then require a mesh peer with frames on every node.
//  4. Confirm cabled nodes first, then no-cable nodes. Any failure before the first confirm
//     rolls everything back (actively where reachable, by the device timer otherwise).

var (
	// meshNoCableOpenRetry keeps retrying the fresh connection while the mesh peers up.
	meshNoCableOpenRetry = 120 * time.Second
	meshNoCablePeerTries = 6
	meshNoCablePeerGap   = 5 * time.Second
)

// meshNoCableCheck validates the no-cable mode. It reports whether the mode is selected and
// why it is refused. It is stricter than the cable path: one node keeps its cable (the way
// back to the LAN), the stored signal must be known, and the admin types the mesh ID.
func meshNoCableCheck(req meshApplyRequest, meshID string, minSignal *int, cfgs map[string]uciConfig) (bool, string) {
	if len(req.NoCableIDs) == 0 {
		return false, ""
	}
	in := map[string]bool{}
	for _, id := range req.DeviceIDs {
		in[id] = true
	}
	seen := map[string]bool{}
	for _, id := range req.NoCableIDs {
		if !in[id] {
			return true, "an access point marked as having no cable is not in the selection"
		}
		seen[id] = true
	}
	if len(seen) >= len(req.DeviceIDs) {
		return true, "keep at least one access point cabled to the network; it is the way back for the others"
	}
	if minSignal == nil {
		return true, meshNoSignalReason(req.DeviceIDs, cfgs)
	}
	if strings.TrimSpace(req.ConfirmNoCable) != meshID {
		return true, "type the mesh link ID to confirm the no-cable warning"
	}
	return true, ""
}

// meshNoCableOrder returns the arm order (no-cable nodes first) and the confirm order
// (cabled nodes first), each keeping the request order inside its group.
func meshNoCableOrder(ids, noCable []string) (arm, confirm []string) {
	nc := map[string]bool{}
	for _, id := range noCable {
		nc[id] = true
	}
	var wired []string
	for _, id := range ids {
		if nc[id] {
			arm = append(arm, id)
		} else {
			wired = append(wired, id)
		}
	}
	confirm = append(append([]string{}, wired...), arm...)
	arm = append(arm, wired...)
	return arm, confirm
}

// meshPeerUp is the stricter no-cable rule: a peer and frames on the link.
func meshPeerUp(p meshPeerProbe) bool { return p.Peers > 0 && p.FramesSeen > 0 }

type meshArmedNode struct {
	plan      meshNodePlan
	spec      stagedApplySpec
	session   *deviceSession
	h         *stagedApplyHandle
	restore   func(*deviceSession)
	appliedAt time.Time
	verify    *deviceSession
	probe     meshPeerProbe
	noCable   bool
	result    meshApplyNodeResult
}

func (n *meshArmedNode) close() {
	if n.verify != nil {
		n.verify.Close()
		n.verify = nil
	}
	if n.session != nil {
		n.session.runWrite(opSessionDestroy, map[string]string{"ubus_rpc_session": n.h.rpcID})
		n.session.Close()
		n.session = nil
	}
}

// rollBack undoes an armed, unconfirmed node. An unreachable node reverts by its own timer.
func (n *meshArmedNode) rollBack(reason string) {
	n.result.Status = "rolled_back"
	if n.h.rollBack() {
		if n.restore != nil {
			if fresh, err := n.h.open(); err == nil {
				n.restore(fresh)
				fresh.Close()
			}
		}
		n.result.Detail = reason + "; the previous configuration was restored"
		return
	}
	n.result.Detail = reason + "; the access point's own rollback timer restores the previous configuration within 5 minutes"
}

func (a *app) applyNetworkMeshNoCable(w http.ResponseWriter, r *http.Request, req meshApplyRequest, names map[string]string, userID, band, ch, meshID, passphrase, generatedPassphrase string) {
	ctx := context.WithoutCancel(r.Context())
	results, status := a.applyMeshNoCable(ctx, req, names, userID, band, ch, meshID, passphrase)
	sort.Slice(results, func(i, j int) bool { return results[i].Name < results[j].Name })
	if tx, err := a.db.Begin(ctx); err == nil {
		_ = insertAuditEvent(ctx, tx, userID, "network.mesh.apply", "network_mesh", meshID, map[string]any{
			"devices": len(req.DeviceIDs), "band": band, "channel": ch, "status": status, "no_cable": len(req.NoCableIDs),
		})
		_ = tx.Commit(ctx)
	}
	resp := meshApplyResponse{Status: status, MeshID: meshID, Channel: ch, Band: band, NoCable: true, Nodes: results}
	if status == "applied" {
		resp.Passphrase = generatedPassphrase
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}

func (a *app) applyMeshNoCable(ctx context.Context, req meshApplyRequest, names map[string]string, userID, band, ch, meshID, passphrase string) ([]meshApplyNodeResult, string) {
	armOrder, confirmOrder := meshNoCableOrder(req.DeviceIDs, req.NoCableIDs)
	noCable := map[string]bool{}
	for _, id := range req.NoCableIDs {
		noCable[id] = true
	}
	nodes := map[string]*meshArmedNode{}
	results := func() []meshApplyNodeResult {
		out := make([]meshApplyNodeResult, 0, len(armOrder))
		for _, id := range armOrder {
			if n, ok := nodes[id]; ok {
				out = append(out, n.result)
			} else {
				out = append(out, meshApplyNodeResult{DeviceID: id, Name: names[id], Status: "skipped", Detail: "Not changed because an earlier step failed."})
			}
		}
		return out
	}
	// restoreSTP puts the bridge back on nodes whose STP step ran, after a failed apply.
	restoreSTP := func() {
		for _, n := range nodes {
			if n.plan.undo.STPChanged && n.result.Status != "applied" {
				if st, d := a.restoreMeshSTP(ctx, n.plan.undo, userID); st != "applied" {
					n.result.Detail += "; bridge spanning-tree setting not restored: " + d
				}
			}
		}
	}

	// 1. Read and STP step on every node.
	for _, id := range armOrder {
		n := &meshArmedNode{noCable: noCable[id], result: meshApplyNodeResult{DeviceID: id, Name: names[id], Status: "failed"}}
		nodes[id] = n
		plan, msg := readMeshNodePlan(ctx, a, id, names[id], band)
		n.plan = plan
		if msg == "" {
			if n.noCable {
				// No way back but the device timer: stp is staged inside the armed apply so one
				// timer reverts everything. A separate committed bridge rebuild is not used.
				n.plan.foldSTP = !n.plan.stpOn && n.plan.undo.STPSection != ""
			} else {
				var st string
				if st, msg = a.meshSTPStep(ctx, &n.plan, userID); st != "applied" {
					n.result.Status = st
				}
			}
		}
		if msg != "" {
			n.result.Detail = msg
			restoreSTP()
			return results(), "failed"
		}
		n.result.Status = "pending"
	}

	// 2. Arm every node; nothing is confirmed.
	var armed []*meshArmedNode
	abort := func(reason string) ([]meshApplyNodeResult, string) {
		for i := len(armed) - 1; i >= 0; i-- {
			armed[i].rollBack(reason)
			armed[i].close()
		}
		for _, n := range nodes {
			if n.result.Status == "pending" {
				n.result.Status, n.result.Detail = "skipped", "Not changed because another access point failed."
			}
		}
		restoreSTP()
		return results(), "failed"
	}
	for _, id := range armOrder {
		n := nodes[id]
		if _, fail := a.captureSnapshot(ctx, id, userID, false); fail != nil {
			n.result.Status, n.result.Detail = "failed", "could not take a baseline configuration snapshot"
			return abort("another access point failed")
		}
		session, err := openDeviceSession(ctx, n.plan.target, changeStepTimeout)
		if err != nil {
			n.result.Status, n.result.Detail = "failed", "could not open a verified SSH session to "+n.result.Name
			return abort("another access point failed")
		}
		n.spec = a.meshApplySpec(ctx, n.plan, session, ch, meshID, passphrase, &n.probe)
		n.spec.OpenRetryFor = meshNoCableOpenRetry
		n.spec.RecoverLostApply = true // the reply may be lost when the node's own Wi-Fi path moves
		n.spec.NoDestroy = true        // the rpcd session is destroyed in close()
		health, restore, refuse := engineHealth(&n.spec)
		if refuse != "" {
			session.Close()
			n.result.Status, n.result.Detail = "failed", refuse
			return abort("another access point failed")
		}
		n.spec.Health, n.restore = health, restore
		h, outcome, detail, appliedAt := beginStagedApply(&n.spec)
		if h == nil {
			session.Close()
			n.result.Status, n.result.Detail = "failed", detail
			return abort("another access point failed")
		}
		n.session, n.h, n.appliedAt = session, h, appliedAt
		_ = outcome // "unconfirmed" is settled by read-back like "ok"
		armed = append(armed, n)
	}

	// 3. Settle: fresh read-back on every node, then a peer with frames everywhere.
	for _, n := range armed {
		verify, reason := settleAfterApply(&n.spec, n.h, n.appliedAt)
		if reason != "" {
			n.result.Detail = reason
			return abort(n.result.Name + ": " + reason)
		}
		n.verify = verify
	}
	deadline := armed[0].appliedAt.Add(time.Duration(meshRollbackSeconds)*time.Second - applyConfirmMargin)
	for try := 0; ; try++ {
		pending := ""
		for _, n := range armed {
			if meshPeerUp(n.probe) {
				continue
			}
			if res := n.verify.run(meshPeerProbeOperation); res.Status == "ok" {
				n.probe = parseMeshPeerProbe(res.Output)
				a.ingestMeshPeerProbe(ctx, ingestSourceApply, n.result.DeviceID, n.probe)
			}
			if !meshPeerUp(n.probe) && pending == "" {
				pending = n.result.Name
			}
		}
		if pending == "" {
			break
		}
		if try+1 >= meshNoCablePeerTries || !time.Now().Add(meshNoCablePeerGap).Before(deadline) {
			return abort(pending + " shows no mesh peer with traffic")
		}
		time.Sleep(meshNoCablePeerGap)
	}
	if time.Now().After(deadline) {
		return abort("the checks finished too close to the end of the rollback window")
	}

	// 4. Confirm cabled nodes first, then no-cable nodes.
	var confirmed []*meshArmedNode
	for _, id := range confirmOrder {
		n := nodes[id]
		if !n.h.confirm(n.verify) {
			n.result.Detail = "the access point did not accept the confirmation"
			a.meshNoCableConfirmFailed(ctx, n, nodes, confirmOrder, confirmed, userID)
			return results(), "failed"
		}
		confirmed = append(confirmed, n)
		if n.plan.foldSTP {
			n.plan.undo.STPChanged = true // committed with the confirm; Undo restores it
		}
		n.result.Status = "applied"
		n.result.Detail = ""
		n.result.MeshPeers, n.result.FramesSeen = n.probe.Peers, n.probe.FramesSeen
		if exp := n.verify.run(withTimeout(10*time.Second, settingsExportOperation)); exp.Status == "ok" {
			a.ingestLiveExport(ctx, ingestSourceApply, id, userID, true, exp.Output)
		}
		_, _ = a.captureSnapshot(ctx, id, userID, true)
		if err := a.storeMeshUndo(ctx, userID, n.plan.undo); err != nil {
			n.result.Detail = "the old state could not be saved, so the app cannot undo this node"
		}
	}
	for _, n := range armed {
		n.close()
	}
	return results(), "applied"
}

// meshNoCableConfirmFailed handles a confirm that failed after every node passed. The nodes
// not yet confirmed are rolled back. Cabled nodes already confirmed are undone so a
// rolled-back no-cable node finds its old path again; a no-cable node already confirmed keeps
// the new link (it is reachable only through it) and is reported so.
func (a *app) meshNoCableConfirmFailed(ctx context.Context, failed *meshArmedNode, nodes map[string]*meshArmedNode, order []string, confirmed []*meshArmedNode, userID string) {
	done := map[*meshArmedNode]bool{}
	for _, n := range confirmed {
		done[n] = true
	}
	for i := len(order) - 1; i >= 0; i-- {
		n := nodes[order[i]]
		if !done[n] {
			reason := "another access point did not accept the confirmation"
			if n == failed {
				reason = "the access point did not accept the confirmation"
			}
			n.rollBack(reason)
			// The STP step was confirmed on its own; put the old bridge setting back too.
			if n.plan.undo.STPChanged {
				if st, d := a.restoreMeshSTP(ctx, n.plan.undo, userID); st != "applied" {
					n.result.Detail += "; bridge spanning-tree setting not restored: " + d
				}
			}
		}
	}
	for i := len(confirmed) - 1; i >= 0; i-- {
		n := confirmed[i]
		if n.noCable {
			n.result.Detail = "kept the new Wi-Fi link (it is reachable only through it); plug in a cable and use Undo Wi-Fi link"
			continue
		}
		st, d := a.undoMeshSAEOneDevice(ctx, n.plan.undo, userID)
		if st == "applied" {
			n.result.Status, n.result.Detail = "rolled_back", "Rolled back because another access point did not confirm."
			a.markMeshUndone(ctx, n.result.DeviceID)
		} else {
			n.result.Status, n.result.Detail = "failed", "could not be rolled back: "+d
		}
	}
	for _, n := range nodes {
		if n.h != nil {
			n.close()
		}
	}
}

// meshRadiosOffNames lists the selected access points whose Wi-Fi radios are all switched off
// (every radio disabled in the stored config). Such a device cannot hear its neighbours, so
// no signal is ever stored for it, whatever Refresh does.
func meshRadiosOffNames(ids []string, cfgs map[string]uciConfig) []string {
	var off []string
	for _, id := range ids {
		cfg, ok := cfgs[id]
		if !ok {
			continue
		}
		radios := wirelessRadios(cfg)
		if len(radios) == 0 {
			continue
		}
		allOff := true
		for _, r := range radios {
			if cfg["wireless."+r+".disabled"] != "1" {
				allOff = false
				break
			}
		}
		if allOff {
			name := strings.TrimSpace(cfg["system.@system[0].hostname"])
			if name == "" {
				name = id
			}
			off = append(off, name)
		}
	}
	sort.Strings(off)
	return off
}

// meshNoSignalReason explains why the no-cable mode has no signal reading and what to do.
func meshNoSignalReason(ids []string, cfgs map[string]uciConfig) string {
	if off := meshRadiosOffNames(ids, cfgs); len(off) > 0 {
		return "no signal reading between the access points: Wi-Fi radios are off on " + strings.Join(off, ", ") +
			". Turn the radios on in Wi-Fi settings and press Check signal, or link them with a setup cable (cable mode)."
	}
	return "no signal reading between the access points yet. Press Check signal in the No cable section of Link by Wi-Fi; if there is still none, they cannot hear each other, so link them with a setup cable (cable mode)."
}

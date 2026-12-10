package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Access-point apply, phase V5 (plan.md Section 10, docs/vlans.md). One AP at a
// time: tag the VLAN on its uplink/trunk ports and add the address-less interface an
// SSID will attach to. Uses the same apply engine, 60 second rollback, fresh read-back
// and inverse undo as V4. SSID mapping and passphrases are a later slice.
//
// The router must already carry the VLAN (V4) for clients to reach anything; this phase
// never touches the router or another AP.

const (
	vlanAPApplyBodyLimit  = 4 << 10
	vlanAPApplyPreviewTTL = 10 * time.Minute
	vlanAPApplyRunBudget  = 2 * time.Minute
)

type vlanAPApplyRun struct {
	ID           int64             `json:"id"`
	VLANID       int               `json:"vlan_id"`
	Name         string            `json:"name"`
	Preset       string            `json:"preset"`
	APDeviceID   string            `json:"ap_device_id"`
	APName       string            `json:"ap_name"`
	Status       string            `json:"status"`
	Detail       string            `json:"detail,omitempty"`
	Ops          []vlanApplyOp     `json:"ops"`
	UndoOps      []vlanApplyOp     `json:"undo_ops,omitempty"`
	Changes      []configChange    `json:"changes"`
	Findings     []vlanPlanFinding `json:"findings"`
	CreatedAt    time.Time         `json:"created_at"`
	ExpiresAt    time.Time         `json:"expires_at"`
	StartedAt    *time.Time        `json:"started_at,omitempty"`
	FinishedAt   *time.Time        `json:"finished_at,omitempty"`
	UndoneAt     *time.Time        `json:"undone_at,omitempty"`
	guards       map[string]string
	appliedGuard map[string]string
}

const vlanAPApplyColumns = `id,vlan_id,name,preset,ap_device_id::text,ap_name,status,detail,
	guards,applied_guards,ops,undo_ops,changes,findings,created_at,expires_at,started_at,finished_at,undone_at`

func scanVLANAPApplyRun(row pgx.Row) (vlanAPApplyRun, error) {
	var r vlanAPApplyRun
	var guards, appliedGuards, ops, undoOps, changes, findings []byte
	err := row.Scan(&r.ID, &r.VLANID, &r.Name, &r.Preset, &r.APDeviceID, &r.APName, &r.Status, &r.Detail,
		&guards, &appliedGuards, &ops, &undoOps, &changes, &findings, &r.CreatedAt, &r.ExpiresAt, &r.StartedAt, &r.FinishedAt, &r.UndoneAt)
	if err != nil {
		return r, err
	}
	_ = json.Unmarshal(guards, &r.guards)
	_ = json.Unmarshal(appliedGuards, &r.appliedGuard)
	if json.Unmarshal(ops, &r.Ops) != nil {
		log.Printf("vlan AP apply %d: could not read the stored operations", r.ID)
		r.Ops = []vlanApplyOp{}
	}
	if json.Unmarshal(undoOps, &r.UndoOps) != nil {
		r.UndoOps = []vlanApplyOp{}
	}
	if json.Unmarshal(changes, &r.Changes) != nil {
		r.Changes = []configChange{}
	}
	if json.Unmarshal(findings, &r.Findings) != nil {
		r.Findings = []vlanPlanFinding{}
	}
	return r, nil
}

type vlanAPApplyRequest struct {
	RouterRunID int64  `json:"router_run_id"`
	APDeviceID  string `json:"ap_device_id"`
}

// taggedPortsForAP returns the AP trunk ports toward the router and any downstream AP.
func taggedPortsForAP(devices []vlanPlanInput, ap *vlanPlanInput, router *vlanPlanInput) map[string]bool {
	macs := vlanAddressMACs(devices)
	ports := map[string]bool{}
	targets := []string{router.Address}
	for i := range devices {
		if devices[i].Role == "access_point" && devices[i].ID != ap.ID {
			targets = append(targets, devices[i].Address)
		}
	}
	for _, address := range targets {
		mac := macs[address]
		if mac == "" {
			continue
		}
		if port, ok := ap.Obs.FDB[mac]; ok && ap.Obs.Kinds[port] != "wifi" {
			ports[port] = true
		}
	}
	return ports
}

// previewVLANAPApply serves POST /api/network/vlan-ap-applies/preview. It extends a
// router apply that is already applied, so a VLAN that exists on the router is expected
// and never treated as a clash.
func (a *app) previewVLANAPApply(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation}) {
		return
	}
	var in vlanAPApplyRequest
	if err := decodeJSONBody(w, r, vlanAPApplyBodyLimit, &in); err != nil || in.RouterRunID <= 0 || in.APDeviceID == "" {
		writeError(w, http.StatusBadRequest, "router_run_id and ap_device_id are required")
		return
	}
	routerRun, err := scanVLANApplyRun(a.db.QueryRow(r.Context(), `SELECT `+vlanApplyRunColumns+` FROM vlan_apply_runs WHERE id=$1`, in.RouterRunID))
	if err == pgx.ErrNoRows {
		writeError(w, http.StatusNotFound, "router apply not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the router apply")
		return
	}
	if routerRun.Status != "applied" {
		writeError(w, http.StatusConflict, "apply the router first; this router run is not applied")
		return
	}
	devices, status, msg := a.loadVLANPlanInputs(r.Context())
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), vlanPlanTimeout)
	defer cancel()
	devices = a.readVLANPlanDevices(ctx, devices)
	var router, ap *vlanPlanInput
	for i := range devices {
		switch {
		case devices[i].ID == routerRun.RouterDeviceID:
			router = &devices[i]
		case devices[i].ID == in.APDeviceID:
			ap = &devices[i]
		}
	}
	if router == nil || ap == nil {
		writeError(w, http.StatusNotFound, "router or access point not found")
		return
	}
	if router.Net.Bridge == "" || !deviceHasVLAN(router.Net, routerRun.VLANID) {
		writeError(w, http.StatusConflict, "the router does not carry this VLAN; apply the router first")
		return
	}
	iface, ok := findInterface(router.Cfg, routerRun.Name)
	wantDevice := router.Net.Bridge + "." + strconv.Itoa(routerRun.VLANID)
	if !ok || router.Cfg["network."+iface+".device"] != wantDevice {
		writeError(w, http.StatusConflict, "the router does not carry this VLAN interface; apply the router first")
		return
	}
	if ap.Net.Bridge == "" {
		writeError(w, http.StatusBadRequest, "the access point has no LAN bridge")
		return
	}
	if deviceHasVLAN(ap.Net, routerRun.VLANID) {
		writeError(w, http.StatusConflict, "the access point already carries this VLAN; undo that AP run first or choose another VLAN")
		return
	}
	ports := taggedPortsForAP(devices, ap, router)
	if len(ports) == 0 {
		writeError(w, http.StatusBadRequest, "no wired trunk port was found on this access point")
		return
	}
	findings := []vlanPlanFinding{{Severity: "note", Code: "router_applied", DeviceID: ap.ID, DeviceName: ap.Name,
		Text: "Extends the router's existing " + routerRun.Name + " network; the router is not changed."}}
	apPlan := planAPVLAN(ap, routerRun.Name, routerRun.VLANID, ports, &findings)
	if apPlan.Status == "blocked" {
		writeError(w, http.StatusBadRequest, apPlan.Reason)
		return
	}
	if len(apPlan.Changes) == 0 {
		writeError(w, http.StatusConflict, "this access point already carries the VLAN")
		return
	}
	ops, undo, msg := buildVLANApplyOps(apPlan.Changes)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	for _, op := range ops {
		if op.Config != "network" {
			writeError(w, http.StatusBadRequest, "the access-point plan contains a non-network operation")
			return
		}
	}
	guards := vlanApplyGuards(ap.Cfg, ops)
	user := r.Context().Value(userContextKey).(authUser)
	now := time.Now().UTC()
	findingsJSON, _ := json.Marshal(findings)
	changes, _ := json.Marshal(apPlan.Changes)
	opsJSON, _ := json.Marshal(ops)
	undoJSON, _ := json.Marshal(undo)
	guardsJSON, _ := json.Marshal(guards)
	var id int64
	err = a.db.QueryRow(r.Context(), `INSERT INTO vlan_ap_apply_runs
		(vlan_id,name,preset,ap_device_id,ap_name,status,guards,ops,undo_ops,changes,findings,created_by,expires_at)
		VALUES ($1,$2,$3,$4,$5,'previewed',$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
		routerRun.VLANID, routerRun.Name, routerRun.Preset, ap.ID, ap.Name,
		string(guardsJSON), string(opsJSON), string(undoJSON), string(changes), string(findingsJSON), user.ID, now.Add(vlanAPApplyPreviewTTL)).Scan(&id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the AP apply preview")
		return
	}
	run := vlanAPApplyRun{ID: id, VLANID: routerRun.VLANID, Name: routerRun.Name, Preset: routerRun.Preset,
		APDeviceID: ap.ID, APName: ap.Name, Status: "previewed",
		Ops: ops, UndoOps: undo, Changes: apPlan.Changes, Findings: findings,
		CreatedAt: now, ExpiresAt: now.Add(vlanAPApplyPreviewTTL), guards: guards}
	writeJSON(w, http.StatusOK, run)
}

func (a *app) applyVLANAPApply(w http.ResponseWriter, r *http.Request) {
	a.startVLANAPApply(w, r, false)
}

func (a *app) undoVLANAPApply(w http.ResponseWriter, r *http.Request) {
	a.startVLANAPApply(w, r, true)
}

func (a *app) startVLANAPApply(w http.ResponseWriter, r *http.Request, undo bool) {
	if !require(w, r, "start_v_l_a_n_a_p_apply") {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid AP apply id")
		return
	}
	run, err := scanVLANAPApplyRun(a.db.QueryRow(r.Context(), `SELECT `+vlanAPApplyColumns+` FROM vlan_ap_apply_runs WHERE id=$1`, id))
	if err == pgx.ErrNoRows {
		writeError(w, http.StatusNotFound, "AP apply preview not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the AP apply preview")
		return
	}
	if undo {
		if run.Status != "applied" {
			writeError(w, http.StatusConflict, "this AP change is not applied")
			return
		}
		if ssid := a.liveVLANSSIDOnAPRun(r.Context(), id); ssid != "" {
			writeError(w, http.StatusConflict, "Wi-Fi network \""+ssid+"\" still uses this VLAN; remove that Wi-Fi network first, then undo the VLAN")
			return
		}
	} else {
		if run.Status != "previewed" {
			writeError(w, http.StatusConflict, "this AP preview is no longer runnable")
			return
		}
		if time.Now().After(run.ExpiresAt) {
			writeError(w, http.StatusConflict, "this AP preview expired; preview again")
			return
		}
	}
	cfg, msg := a.readVLANApplyConfig(r.Context(), run.APDeviceID)
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	want := run.guards
	if undo {
		want = run.appliedGuard
	}
	if !vlanApplyGuardsMatch(cfg, want) {
		writeError(w, http.StatusConflict, "the access point configuration changed since this preview; preview again")
		return
	}
	ops := run.Ops
	if undo {
		ops = run.UndoOps
	}
	if len(ops) == 0 {
		writeError(w, http.StatusConflict, "this change has no recorded operations to run")
		return
	}
	status := "applying"
	if undo {
		status = "undoing"
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the AP change")
		return
	}
	defer tx.Rollback(r.Context())
	if msg, err := claimDevice(r.Context(), tx, run.APDeviceID, nil); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the AP change")
		return
	} else if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	var live int
	if err := tx.QueryRow(r.Context(), `SELECT COUNT(*) FROM vlan_ap_apply_runs WHERE status IN ('applying','undoing')`).Scan(&live); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the AP change")
		return
	}
	if live > 0 {
		writeError(w, http.StatusConflict, "another access-point apply is running")
		return
	}
	expectedStatus := "previewed"
	if undo {
		expectedStatus = "applied"
	}
	tag, err := tx.Exec(r.Context(), `UPDATE vlan_ap_apply_runs SET status=$2, started_at=NOW(), finished_at=NULL, detail='' WHERE id=$1 AND status=$3`, id, status, expectedStatus)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "another access-point apply is running")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not start the AP change")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusConflict, "this AP change is no longer in a runnable state")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if err := insertAuditEvent(r.Context(), tx, user.ID, "vlan.ap_apply", "device", run.APDeviceID,
		map[string]any{"run_id": id, "vlan_id": run.VLANID, "phase": "start", "undo": undo}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the AP change")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the AP change")
		return
	}
	started := time.Now().UTC()
	run.Status, run.StartedAt = status, &started
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), vlanAPApplyRunBudget)
		defer cancel()
		unlock := a.vlanAPApplyLocks.lock(run.APDeviceID)
		defer unlock()
		detail, guards := a.applyVLANOps(ctx, run.APDeviceID, ops, user.ID, "")
		final := "applied"
		if undo {
			final = "undone"
		}
		if guards == nil {
			final = "failed"
		}
		a.finishVLANAPApply(id, run.VLANID, run.APDeviceID, final, detail, guards, undo, user.ID)
	}()
	writeJSON(w, http.StatusAccepted, run)
}

func (a *app) finishVLANAPApply(id int64, vlanID int, deviceID, status, detail string, guards map[string]string, undo bool, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	guardsJSON, _ := json.Marshal(guards)
	a.finishRun(ctx, fmt.Sprintf("vlan AP apply %d", id), func(ctx context.Context, q runResultExec) error {
		var err error
		if undo {
			_, err = q.Exec(ctx, `UPDATE vlan_ap_apply_runs SET status=$2, detail=$3, undone_at=CASE WHEN $2='undone' THEN NOW() ELSE undone_at END, finished_at=NOW() WHERE id=$1 AND status='undoing'`, id, status, detail)
		} else {
			_, err = q.Exec(ctx, `UPDATE vlan_ap_apply_runs SET status=$2, detail=$3, applied_guards=$4, finished_at=NOW() WHERE id=$1 AND status='applying'`, id, status, detail, string(guardsJSON))
		}
		return err
	}, func(ctx context.Context, tx pgx.Tx) error {
		return insertAuditEvent(ctx, tx, userID, "vlan.ap_apply", "device", deviceID,
			map[string]any{"run_id": id, "vlan_id": vlanID, "phase": "finish", "result": status, "undo": undo})
	})
}

// listVLANAPApplies serves GET /api/network/vlan-ap-applies.
func (a *app) listVLANAPApplies(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_v_l_a_n_a_p_applies") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+vlanAPApplyColumns+` FROM vlan_ap_apply_runs ORDER BY id DESC LIMIT 20`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load AP applies")
		return
	}
	defer rows.Close()
	out := []vlanAPApplyRun{}
	for rows.Next() {
		run, err := scanVLANAPApplyRun(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read AP applies")
			return
		}
		out = append(out, run)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read AP applies")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// liveVLANSSIDOnAPRun returns the SSID of a Wi-Fi mapping still bound to this AP VLAN run
// (applied, or in a state that may have left the SSID on the device), or "". Undoing the
// VLAN first would leave that SSID broadcasting on a network that no longer exists.
func (a *app) liveVLANSSIDOnAPRun(ctx context.Context, apApplyID int64) string {
	var ssid string
	err := a.db.QueryRow(ctx, `SELECT ssid FROM vlan_ssid_runs
		WHERE ap_apply_id=$1 AND status IN ('applied','applying','undoing','failed') ORDER BY id DESC LIMIT 1`, apApplyID).Scan(&ssid)
	if err != nil {
		return ""
	}
	return ssid
}

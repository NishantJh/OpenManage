package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Router apply and undo for a VLAN plan, phase V4 (plan.md Section 10,
// docs/vlans.md). The preview stores the exact UCI operations for the router that
// V2 would propose. Applying them uses the normal Section 3 flow: a baseline snapshot,
// a 60 second rpcd rollback, a fresh read-back and confirmation. Undo replays the stored
// inverse. Access-point changes wait for V5; this phase never touches an AP.
//
// Only sections and options from the previewed diff are written. Existing values are
// only restored by undo, never moved by the forward apply.

const (
	vlanApplyBodyLimit  = 4 << 10
	vlanApplyPreviewTTL = 10 * time.Minute
	vlanApplyRunBudget  = 2 * time.Minute
	vlanApplyMaxOps     = 128
)

type vlanApplyOp struct {
	Kind    string `json:"kind"` // add_section, set_option, delete_section, delete_option
	Config  string `json:"config"`
	Section string `json:"section"`
	Type    string `json:"type,omitempty"`
	Option  string `json:"option,omitempty"`
	Value   string `json:"value,omitempty"`
	List    bool   `json:"list,omitempty"`
	// Secret means Value is a placeholder; the real value is supplied only while staging.
	Secret bool `json:"secret,omitempty"`
}

// vlanApplySectionDigest is a stable, secret-free hash of one section's paths and values.
// Stale checks use per-section digests, so an unrelated DHCP reservation or firewall rule
// does not block an apply or undo.
func vlanApplySectionDigest(cfg uciConfig, pkg, section string) string {
	base := pkg + "." + section
	h := sha256.New()
	var keys []string
	for path := range cfg {
		if path == base || strings.HasPrefix(path, base+".") {
			parts := strings.Split(path, ".")
			if len(parts) == 3 && secretOptionName(parts[2]) {
				continue
			}
			keys = append(keys, path)
		}
	}
	sort.Strings(keys)
	for _, path := range keys {
		h.Write([]byte(path))
		h.Write([]byte{0})
		h.Write([]byte(cfg[path]))
		h.Write([]byte{1})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// vlanApplyGuards hashes every section an operation touches, before or after the apply.
func vlanApplyGuards(cfg uciConfig, ops []vlanApplyOp) map[string]string {
	out := map[string]string{}
	for _, op := range ops {
		key := op.Config + "." + op.Section
		if _, seen := out[key]; seen {
			continue
		}
		out[key] = vlanApplySectionDigest(cfg, op.Config, op.Section)
	}
	return out
}

func vlanApplyGuardsMatch(cfg uciConfig, want map[string]string) bool {
	if len(want) == 0 {
		return false
	}
	for section, digest := range want {
		parts := strings.SplitN(section, ".", 2)
		if len(parts) != 2 || vlanApplySectionDigest(cfg, parts[0], parts[1]) != digest {
			return false
		}
	}
	return true
}

type vlanApplyRun struct {
	ID             int64             `json:"id"`
	VLANID         int               `json:"vlan_id"`
	Name           string            `json:"name"`
	Preset         string            `json:"preset"`
	RouterDeviceID string            `json:"router_device_id"`
	RouterName     string            `json:"router_name"`
	Status         string            `json:"status"` // previewed, applying, applied, failed, undoing, undone, rolled_back
	Detail         string            `json:"detail,omitempty"`
	Ops            []vlanApplyOp     `json:"ops"`
	UndoOps        []vlanApplyOp     `json:"undo_ops,omitempty"`
	Changes        []configChange    `json:"changes"`
	Findings       []vlanPlanFinding `json:"findings"`
	CreatedAt      time.Time         `json:"created_at"`
	ExpiresAt      time.Time         `json:"expires_at"`
	StartedAt      *time.Time        `json:"started_at,omitempty"`
	FinishedAt     *time.Time        `json:"finished_at,omitempty"`
	UndoneAt       *time.Time        `json:"undone_at,omitempty"`
	digests        map[string]string
	appliedDigests map[string]string
}

const vlanApplyRunColumns = `id,vlan_id,name,preset,router_device_id::text,router_name,status,detail,
	digests,applied_digests,ops,undo_ops,changes,findings,created_at,expires_at,started_at,finished_at,undone_at`

func scanVLANApplyRun(row pgx.Row) (vlanApplyRun, error) {
	var r vlanApplyRun
	var digests, appliedDigests, ops, undoOps, changes, findings []byte
	err := row.Scan(&r.ID, &r.VLANID, &r.Name, &r.Preset, &r.RouterDeviceID, &r.RouterName, &r.Status, &r.Detail,
		&digests, &appliedDigests, &ops, &undoOps, &changes, &findings, &r.CreatedAt, &r.ExpiresAt, &r.StartedAt, &r.FinishedAt, &r.UndoneAt)
	if err != nil {
		return r, err
	}
	_ = json.Unmarshal(digests, &r.digests)
	_ = json.Unmarshal(appliedDigests, &r.appliedDigests)
	if json.Unmarshal(ops, &r.Ops) != nil {
		log.Printf("vlan apply %d: could not read the stored operations", r.ID)
		r.Ops = []vlanApplyOp{}
	}
	if json.Unmarshal(undoOps, &r.UndoOps) != nil {
		log.Printf("vlan apply %d: could not read the stored undo operations", r.ID)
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

// buildVLANApplyOps turns a previewed diff into ordered UCI operations and its inverse.
func buildVLANApplyOps(changes []configChange) ([]vlanApplyOp, []vlanApplyOp, string) {
	addedSections := map[string]string{} // "pkg.section" -> type
	var forward, inverse []vlanApplyOp
	for _, c := range changes {
		parts := strings.Split(c.Path, ".")
		if len(parts) != 2 && len(parts) != 3 {
			return nil, nil, "the plan contains a configuration path this apply does not support"
		}
		if len(parts) == 3 && secretOptionName(parts[2]) {
			return nil, nil, "the plan contains a secret option and cannot be applied"
		}
		if len(parts) == 2 {
			if c.Kind != "added" {
				return nil, nil, "the plan contains a change shape this apply does not support"
			}
			addedSections[c.Path] = c.New
			forward = append(forward, vlanApplyOp{Kind: "add_section", Config: parts[0], Section: parts[1], Type: c.New})
			inverse = append([]vlanApplyOp{{Kind: "delete_section", Config: parts[0], Section: parts[1]}}, inverse...)
		}
	}
	// Stable order: sections first (sorted), then options.
	sort.SliceStable(forward, func(i, j int) bool {
		if forward[i].Kind != forward[j].Kind {
			return forward[i].Kind == "add_section"
		}
		return forward[i].Config+"."+forward[i].Section < forward[j].Config+"."+forward[j].Section
	})
	for _, c := range changes {
		parts := strings.Split(c.Path, ".")
		if len(parts) != 3 {
			continue
		}
		pkg, section, option := parts[0], parts[1], parts[2]
		if _, isSection := addedSections[pkg+"."+section]; isSection && c.Kind == "added" {
			forward = append(forward, vlanApplyOp{Kind: "set_option", Config: pkg, Section: section,
				Option: option, Value: c.New, List: vlanListOption(option)})
			continue
		}
		switch c.Kind {
		case "added", "changed":
			forward = append(forward, vlanApplyOp{Kind: "set_option", Config: pkg, Section: section,
				Option: option, Value: c.New, List: vlanListOption(option)})
			if c.Old == "" {
				inverse = append([]vlanApplyOp{{Kind: "delete_option", Config: pkg, Section: section, Option: option}}, inverse...)
			} else {
				inverse = append([]vlanApplyOp{{Kind: "set_option", Config: pkg, Section: section,
					Option: option, Value: c.Old, List: vlanListOption(option)}}, inverse...)
			}
		case "removed":
			forward = append(forward, vlanApplyOp{Kind: "delete_option", Config: pkg, Section: section, Option: option})
			inverse = append([]vlanApplyOp{{Kind: "set_option", Config: pkg, Section: section,
				Option: option, Value: c.Old, List: vlanListOption(option)}}, inverse...)
		default:
			return nil, nil, "the plan contains a change shape this apply does not support"
		}
	}
	if len(forward) == 0 || len(inverse) == 0 {
		return nil, nil, "the plan has no router changes to apply"
	}
	if len(forward) > vlanApplyMaxOps || len(inverse) > vlanApplyMaxOps {
		return nil, nil, "the plan has too many operations"
	}
	return forward, inverse, ""
}

func vlanListOption(option string) bool {
	return option == "ports" || option == "network" || option == "addresses" || option == "allow_interfaces"
}

// vlanUndoReverseMove reports why an undo must not run: its stored inverse moves an
// addressed interface from <bridge>.1 back to the bare bridge while another bridge-vlan
// section on that bridge (not one this undo removes) keeps VLAN filtering on. That is the
// exact lockout shape this feature exists to prevent, so the undo is refused and the
// administrator is asked to undo the newer change first.
func vlanUndoReverseMove(cfg uciConfig, undo []vlanApplyOp) string {
	removed := map[string]bool{}
	for _, op := range undo {
		if op.Kind == "delete_section" && op.Config == "network" {
			removed[op.Section] = true
		}
	}
	for _, op := range undo {
		if op.Kind != "set_option" || op.Config != "network" || op.Option != "device" {
			continue
		}
		bridge := op.Value
		if bridge == "" || cfg["network."+op.Section+".device"] != bridge+".1" {
			continue
		}
		for path, typ := range cfg {
			parts := strings.Split(path, ".")
			if len(parts) != 2 || parts[0] != "network" || typ != "bridge-vlan" || removed[parts[1]] {
				continue
			}
			if cfg[path+".device"] == bridge {
				return "another VLAN still uses " + bridge + "; undo that change first"
			}
		}
	}
	return ""
}

func vlanApplyGrantObjects(ops []vlanApplyOp) [][]string {
	configs := map[string]bool{}
	for _, op := range ops {
		configs[op.Config] = true
	}
	names := make([]string, 0, len(configs))
	for name := range configs {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([][]string, 0, len(names)*2)
	for _, name := range names {
		out = append(out, []string{name, "read"}, []string{name, "write"})
	}
	return out
}

func vlanApplyValues(op vlanApplyOp, secret string) map[string]any {
	value := op.Value
	if op.Secret {
		value = secret
	}
	if op.List {
		return map[string]any{op.Option: uciTokens(value)}
	}
	return map[string]any{op.Option: value}
}

// stageVLANApply stages every operation in order. No apply happens here. A secret
// placeholder is replaced in memory with the sealed value for this run.
func stageVLANApply(session *deviceSession, rpcID string, ops []vlanApplyOp, secret string) string {
	for _, op := range ops {
		if op.Secret && secret == "" {
			return "a secret value is missing"
		}
		var res operationResult
		switch op.Kind {
		case "add_section":
			res = session.runWrite(opUCIAdd, map[string]any{"ubus_rpc_session": rpcID, "config": op.Config,
				"type": op.Type, "name": op.Section})
		case "set_option":
			res = session.runWrite(opUCISet, map[string]any{"ubus_rpc_session": rpcID, "config": op.Config,
				"section": op.Section, "values": vlanApplyValues(op, secret)})
		case "delete_section":
			res = session.runWrite(opUCIDelete, map[string]any{"ubus_rpc_session": rpcID, "config": op.Config, "section": op.Section})
		case "delete_option":
			res = session.runWrite(opUCIDelete, map[string]any{"ubus_rpc_session": rpcID, "config": op.Config,
				"section": op.Section, "option": op.Option})
		default:
			return "unknown operation"
		}
		if res.Status != "ok" {
			return "could not stage a configuration change"
		}
	}
	return ""
}

// verifyVLANApply checks the exact operations over a fresh export.
func verifyVLANApply(cfg uciConfig, ops []vlanApplyOp, secret string) bool {
	for _, op := range ops {
		base := op.Config + "." + op.Section
		switch op.Kind {
		case "add_section":
			if cfg[base] != op.Type {
				return false
			}
		case "set_option":
			if op.Secret {
				if secret == "" || cfg[base+"."+op.Option] != secret {
					return false
				}
				continue
			}
			got := cfg[base+"."+op.Option]
			if op.List {
				if strings.Join(uciTokens(got), "\n") != strings.Join(uciTokens(op.Value), "\n") {
					return false
				}
			} else if got != op.Value {
				return false
			}
		case "delete_section":
			if _, ok := cfg[base]; ok {
				return false
			}
		case "delete_option":
			if _, ok := cfg[base+"."+op.Option]; ok {
				return false
			}
		}
	}
	return true
}

type vlanAPTarget struct {
	ID   string
	Name string
}

const (
	// apReachWindow covers the AP's bridge STP listening/learning delay (about 16 s on the lab
	// AX23) after the router reloads, so a briefly silent port is not read as a cut AP.
	apReachWindow = 45 * time.Second
	apReachEvery  = 3 * time.Second
	apReachTry    = 5 * time.Second
	// apReachRollbackMargin keeps the poll inside the 60 s rollback window.
	apReachRollbackMargin = 10 * time.Second
)

// verifyAPsReachable implements Safety Rule 3 before router uci confirm: every AP that
// answered SSH before the router change must still answer after the router reloads, or
// router confirm is refused so the 60 second rollback restores the previous config. Each AP
// is polled until apReachWindow so the STP forward delay is not mistaken for a cut.
func verifyAPsReachable(ctx context.Context, aps []vlanAPTarget, dial func(context.Context, string) error) string {
	return verifyAPsReachableWindow(ctx, aps, dial, apReachWindow, apReachEvery, apReachTry)
}

func verifyAPsReachableWindow(ctx context.Context, aps []vlanAPTarget, dial func(context.Context, string) error, window, every, try time.Duration) string {
	for _, ap := range aps {
		if !pollReachable(ctx, ap.ID, dial, window, every, try) {
			return "safety rule 3: access point " + ap.Name + " stopped answering after the router change; rolling back"
		}
	}
	return ""
}

// pollReachable dials until one try succeeds, the window ends, or ctx ends. One try always
// runs, even with an expired window.
func pollReachable(ctx context.Context, id string, dial func(context.Context, string) error, window, every, try time.Duration) bool {
	end := time.Now().Add(window)
	for {
		cctx, cancel := context.WithTimeout(ctx, try)
		err := dial(cctx, id)
		cancel()
		if err == nil {
			return true
		}
		if ctx.Err() != nil || time.Now().Add(every).After(end) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(every):
		}
	}
}

func (a *app) dialAPReachable(ctx context.Context, deviceID string) error {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return err
	}
	session, err := openDeviceSession(ctx, target, 5*time.Second)
	if err != nil {
		return err
	}
	session.Close()
	return nil
}

func (a *app) baselineReachableAPs(ctx context.Context) []vlanAPTarget {
	if a == nil || a.db == nil {
		return nil
	}
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name FROM devices d
		JOIN device_credentials c ON c.device_id=d.id
		WHERE d.role='access_point' ORDER BY d.name`)
	if err != nil {
		return nil
	}
	var all []vlanAPTarget
	for rows.Next() {
		var ap vlanAPTarget
		if rows.Scan(&ap.ID, &ap.Name) == nil {
			all = append(all, ap)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("vlan apply AP query: %v", err)
	}
	rows.Close()
	var reachable []vlanAPTarget
	for _, ap := range all {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := a.dialAPReachable(cctx, ap.ID)
		cancel()
		if err == nil {
			reachable = append(reachable, ap)
		}
	}
	return reachable
}

// applyVLANOps stages, applies with rollback, verifies over a fresh connection, confirms
// and returns the applied package digests. On any failure it rolls back or leaves the
// 60 second timer to do it.
func (a *app) applyVLANOps(ctx context.Context, deviceID string, ops []vlanApplyOp, userID, secret string) (string, map[string]string) {
	return a.applyVLANOpsWithCheck(ctx, deviceID, ops, userID, secret, nil)
}

func (a *app) applyVLANOpsWithCheck(ctx context.Context, deviceID string, ops []vlanApplyOp, userID, secret string, beforeConfirm func(context.Context) string) (string, map[string]string) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return "could not load the device credential", nil
	}
	session, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		return "could not open a verified SSH session to the device", nil
	}
	defer session.Close()
	if _, fail := a.captureSnapshot(ctx, deviceID, userID, false); fail != nil {
		return "could not take a baseline snapshot", nil
	}
	var cfg uciConfig
	removesWifi, removesDnsmasq := false, false
	for _, op := range ops {
		if op.Kind == "delete_section" && op.Config == "wireless" {
			removesWifi = true
		}
	}
	removesDnsmasq = a.removesAllDnsmasq(ctx, deviceID, session, ops)
	status, detail := runStagedApply(stagedApplySpec{
		Target: target, Session: session,
		RemovesWifi:    removesWifi,
		RemovesDnsmasq: removesDnsmasq,
		Grants:         vlanApplyGrantObjects(ops),
		GrantFailMsg:   "could not grant access to the selected settings",
		// The apply restarts the network, so a dropped reply is common: check the device.
		RecoverLostApply: true,
		AppliedDetail:    "applied, verified over a fresh connection, and confirmed",
		ApplyFailMsg:     "the device did not confirm the apply; its 60 second rollback timer will restore the old configuration if it was applied",
		Stage: func(rpcID string) string {
			if msg := stageVLANApply(session, rpcID, ops, secret); msg != "" {
				return msg + "; nothing was applied"
			}
			return ""
		},
		Verify: func(verify *deviceSession, appliedAt time.Time) string {
			export := verify.run(withTimeout(10*time.Second, settingsExportOperation))
			if export.Status != "ok" {
				return "OpenManage could not read the settings after applying"
			}
			parsed, err := parseUCIExport(export.Output)
			if err != nil || !verifyVLANApply(parsed, ops, secret) {
				return "the new settings did not read back"
			}
			if beforeConfirm != nil {
				// Poll inside the rollback window: stop before the device reverts on its own.
				cctx, cancel := context.WithDeadline(ctx, appliedAt.Add(changeRollbackSeconds*time.Second-apReachRollbackMargin))
				msg := beforeConfirm(cctx)
				cancel()
				if msg != "" {
					return msg
				}
			}
			cfg = parsed
			return ""
		},
	})
	if status != "applied" {
		return detail, nil
	}
	digests := vlanApplyGuards(cfg, ops)
	if _, fail := a.captureSnapshot(ctx, deviceID, userID, true); fail != nil {
		return "applied, verified and confirmed; the follow-up snapshot failed", digests
	}
	return detail, digests
}

// removesAllDnsmasq says the ops delete every dnsmasq section on the device, so dnsmasq
// stopping is expected (undo of an added om_dnsmasq). With another section left, or when the
// live config cannot be read, it is false and the health check keeps watching dnsmasq.
func (a *app) removesAllDnsmasq(ctx context.Context, deviceID string, session *deviceSession, ops []vlanApplyOp) bool {
	deleted := map[string]bool{}
	for _, op := range ops {
		if op.Kind == "delete_section" && op.Config == "dhcp" {
			deleted[op.Section] = true
		}
	}
	if len(deleted) == 0 {
		return false
	}
	res := session.run(withTimeout(10*time.Second, settingsExportOperation))
	if res.Status != "ok" {
		return false
	}
	a.ingestLiveExport(ctx, ingestSourceRefresh, deviceID, "", false, res.Output)
	cfg, err := parseUCIExport(res.Output)
	if err != nil {
		return false
	}
	return allDnsmasqDeleted(cfg, deleted)
}

func allDnsmasqDeleted(cfg uciConfig, deleted map[string]bool) bool {
	secs := uciSections(cfg, "dhcp", "dnsmasq")
	for _, sec := range secs {
		if !deleted[sec] {
			return false
		}
	}
	return len(secs) > 0
}

// readVLANApplyConfig reads one device's live UCI export for stale checks.
func (a *app) readVLANApplyConfig(ctx context.Context, deviceID string) (uciConfig, string) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return nil, "could not load the device credential"
	}
	session, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		return nil, "could not open a verified SSH session to the device"
	}
	defer session.Close()
	res := session.run(withTimeout(10*time.Second, settingsExportOperation))
	if res.Status != "ok" {
		return nil, "could not read the device settings"
	}
	a.ingestLiveExport(ctx, ingestSourceRefresh, deviceID, "", false, res.Output)
	cfg, err := parseUCIExport(res.Output)
	if err != nil {
		return nil, "the device did not return a UCI configuration export"
	}
	return cfg, ""
}

// previewVLANApply serves POST /api/network/vlan-applies/preview.
func (a *app) previewVLANApply(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation}) {
		return
	}
	if !a.requireRouter(w, r, "preview_vlan_apply") {
		return
	}
	var in vlanPlanRequest
	if err := decodeJSONBody(w, r, vlanApplyBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid apply preview request")
		return
	}
	devices, status, msg := a.loadVLANPlanInputs(r.Context())
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	if _, extraSubnets, manualSwitches, st, _ := a.loadVLANPlanInputsFromStore(r.Context()); st == 0 {
		in.ExtraSubnets = append(in.ExtraSubnets, extraSubnets...)
		in.ManualSwitches = append(in.ManualSwitches, manualSwitches...)
	}
	ctx, cancel := context.WithTimeout(r.Context(), vlanPlanTimeout)
	defer cancel()
	devices = a.readVLANPlanDevices(ctx, devices)
	plan, msg := buildVLANPlan(devices, in, time.Now().UTC())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if hasBlocker(plan.Findings) {
		writeError(w, http.StatusBadRequest, "the plan has blockers; fix them before applying")
		return
	}
	var routerPlan *vlanPlanDevice
	for i := range plan.Devices {
		if plan.Devices[i].Role == "router" {
			routerPlan = &plan.Devices[i]
		}
	}
	if routerPlan == nil || len(routerPlan.Changes) == 0 {
		writeError(w, http.StatusBadRequest, "the plan has no router changes to apply")
		return
	}
	if routerPlan.Status != "ready" {
		writeError(w, http.StatusBadRequest, "the router part of this plan is blocked; fix it before applying")
		return
	}
	for _, f := range plan.Findings {
		if f.Severity == "blocker" && (f.DeviceID == "" || f.DeviceID == routerPlan.DeviceID) {
			writeError(w, http.StatusBadRequest, "the router part of this plan is blocked: "+f.Text)
			return
		}
	}
	ops, undo, msg := buildVLANApplyOps(routerPlan.Changes)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	var cfg uciConfig
	for i := range devices {
		if devices[i].ID == routerPlan.DeviceID {
			cfg = devices[i].Cfg
		}
	}
	if cfg == nil {
		writeError(w, http.StatusInternalServerError, "could not read the router configuration")
		return
	}
	digests := vlanApplyGuards(cfg, ops)
	user := r.Context().Value(userContextKey).(authUser)
	now := time.Now().UTC()
	findings, _ := json.Marshal(plan.Findings)
	changes, _ := json.Marshal(routerPlan.Changes)
	opsJSON, _ := json.Marshal(ops)
	undoJSON, _ := json.Marshal(undo)
	digestsJSON, _ := json.Marshal(digests)
	var id int64
	err := a.db.QueryRow(r.Context(), `INSERT INTO vlan_apply_runs
		(vlan_id,name,preset,router_device_id,router_name,status,digests,ops,undo_ops,changes,findings,created_by,expires_at)
		VALUES ($1,$2,$3,$4,$5,'previewed',$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
		plan.VLANID, plan.Name, plan.Preset, routerPlan.DeviceID, routerPlan.DeviceName,
		string(digestsJSON), string(opsJSON), string(undoJSON), string(changes), string(findings), user.ID, now.Add(vlanApplyPreviewTTL)).Scan(&id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the apply preview")
		return
	}
	run := vlanApplyRun{ID: id, VLANID: plan.VLANID, Name: plan.Name, Preset: plan.Preset,
		RouterDeviceID: routerPlan.DeviceID, RouterName: routerPlan.DeviceName, Status: "previewed",
		Ops: ops, UndoOps: undo, Changes: routerPlan.Changes, Findings: plan.Findings,
		CreatedAt: now, ExpiresAt: now.Add(vlanApplyPreviewTTL), digests: digests}
	writeJSON(w, http.StatusOK, run)
}

// applyVLANApply serves POST /api/network/vlan-applies/{id}/apply.
func (a *app) applyVLANApply(w http.ResponseWriter, r *http.Request) {
	a.startVLANApply(w, r, false)
}

// undoVLANApply serves POST /api/network/vlan-applies/{id}/undo.
func (a *app) undoVLANApply(w http.ResponseWriter, r *http.Request) {
	a.startVLANApply(w, r, true)
}

func (a *app) startVLANApply(w http.ResponseWriter, r *http.Request, undo bool) {
	if !require(w, r, "start_v_l_a_n_apply") {
		return
	}
	if !a.requireRouter(w, r, "start_vlan_apply") {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid apply id")
		return
	}
	run, err := scanVLANApplyRun(a.db.QueryRow(r.Context(), `SELECT `+vlanApplyRunColumns+` FROM vlan_apply_runs WHERE id=$1`, id))
	if err == pgx.ErrNoRows {
		writeError(w, http.StatusNotFound, "apply preview not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the apply preview")
		return
	}
	if undo {
		if run.Status != "applied" {
			writeError(w, http.StatusConflict, "this change is not applied")
			return
		}
	} else {
		if run.Status != "previewed" {
			writeError(w, http.StatusConflict, "this preview is no longer runnable")
			return
		}
		if time.Now().After(run.ExpiresAt) {
			writeError(w, http.StatusConflict, "this preview expired; preview again")
			return
		}
	}
	cfg, msg := a.readVLANApplyConfig(r.Context(), run.RouterDeviceID)
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	want := run.digests
	if undo {
		want = run.appliedDigests
	}
	if !vlanApplyGuardsMatch(cfg, want) {
		if undo {
			var newer string
			if err := a.db.QueryRow(r.Context(), `SELECT name FROM vlan_apply_runs WHERE router_device_id=$1 AND status='applied' AND id>$2 ORDER BY id DESC LIMIT 1`,
				run.RouterDeviceID, run.ID).Scan(&newer); err == nil {
				writeError(w, http.StatusConflict, "a newer VLAN change ("+newer+") shares this router's settings; undo that one first")
				return
			}
		}
		writeError(w, http.StatusConflict, "the router configuration changed since this preview; preview again")
		return
	}
	status := "applying"
	if undo {
		status = "undoing"
	}
	ops := run.Ops
	if undo {
		ops = run.UndoOps
	}
	if len(ops) == 0 {
		writeError(w, http.StatusConflict, "this change has no recorded operations to run")
		return
	}
	if undo {
		if msg := vlanUndoReverseMove(cfg, ops); msg != "" {
			writeError(w, http.StatusConflict, msg)
			return
		}
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	defer tx.Rollback(r.Context())
	if msg, err := claimDevice(r.Context(), tx, run.RouterDeviceID, nil); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	} else if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	var live int
	if err := tx.QueryRow(r.Context(), `SELECT COUNT(*) FROM vlan_apply_runs WHERE status IN ('applying','undoing')`).Scan(&live); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	if live > 0 {
		writeError(w, http.StatusConflict, "another router apply is running")
		return
	}
	expectedStatus := "previewed"
	if undo {
		expectedStatus = "applied"
	}
	tag, err := tx.Exec(r.Context(), `UPDATE vlan_apply_runs SET status=$2, started_at=NOW(), finished_at=NULL, detail='' WHERE id=$1 AND status=$3`, id, status, expectedStatus)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "another router apply is running")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusConflict, "this change is no longer in a runnable state")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if err := insertAuditEvent(r.Context(), tx, user.ID, "vlan.router_apply", "device", run.RouterDeviceID,
		map[string]any{"run_id": id, "vlan_id": run.VLANID, "phase": "start", "undo": undo}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the change")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	started := time.Now().UTC()
	run.Status, run.StartedAt = status, &started
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), vlanApplyRunBudget)
		defer cancel()
		unlock := a.vlanApplyLocks.lock(run.RouterDeviceID)
		defer unlock()
		var beforeConfirm func(context.Context) string
		if !undo {
			baseline := a.baselineReachableAPs(ctx)
			if len(baseline) > 0 {
				beforeConfirm = func(c context.Context) string {
					return verifyAPsReachable(c, baseline, a.dialAPReachable)
				}
			}
		}
		detail, digests := a.applyVLANOpsWithCheck(ctx, run.RouterDeviceID, ops, user.ID, "", beforeConfirm)
		final := "applied"
		if undo {
			final = "undone"
		}
		if digests == nil {
			final = "failed"
		}
		a.finishVLANApply(id, run.VLANID, run.RouterDeviceID, final, detail, digests, undo, user.ID)
	}()
	writeJSON(w, http.StatusAccepted, run)
}

func (a *app) finishVLANApply(id int64, vlanID int, routerID, status, detail string, digests map[string]string, undo bool, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	digestsJSON, _ := json.Marshal(digests)
	a.finishRun(ctx, fmt.Sprintf("vlan apply %d", id), func(ctx context.Context, q runResultExec) error {
		var err error
		if undo {
			_, err = q.Exec(ctx, `UPDATE vlan_apply_runs SET status=$2, detail=$3, undone_at=CASE WHEN $2='undone' THEN NOW() ELSE undone_at END, finished_at=NOW() WHERE id=$1`, id, status, detail)
		} else {
			_, err = q.Exec(ctx, `UPDATE vlan_apply_runs SET status=$2, detail=$3, applied_digests=$4, finished_at=NOW() WHERE id=$1`, id, status, detail, string(digestsJSON))
		}
		return err
	}, func(ctx context.Context, tx pgx.Tx) error {
		return insertAuditEvent(ctx, tx, userID, "vlan.router_apply", "device", routerID,
			map[string]any{"run_id": id, "vlan_id": vlanID, "phase": "finish", "result": status, "undo": undo})
	})
}

// listVLANApplies serves GET /api/network/vlan-applies.
func (a *app) listVLANApplies(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_v_l_a_n_applies") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+vlanApplyRunColumns+` FROM vlan_apply_runs ORDER BY id DESC LIMIT 20`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load applies")
		return
	}
	defer rows.Close()
	out := []vlanApplyRun{}
	for rows.Next() {
		run, err := scanVLANApplyRun(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read applies")
			return
		}
		out = append(out, run)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read applies")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

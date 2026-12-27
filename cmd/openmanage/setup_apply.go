package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// One-button setup apply (OB1, OB2; docs/one-button-setup.md sections 5 and 7). The plan is
// rebuilt on the server from the live device and the typed answers; the browser sends answers,
// the keys it unticked and a confirmation, never plan items. The plan is applied in stages, each
// through the settings batch engine (staging, rollback timer, hold-off, double verify, health):
//
//  1. device and radios (name, time zone, country, channels, roaming, AP-mode DHCP)
//  2. Wi-Fi networks, with the password staged in the same apply so a network never comes up open
//  3. the management address, last, because afterwards the device is reached at the new address
//
// then a check that rebuilds the plan from the device and expects it to be empty. The Wi-Fi
// password lives in server memory for the run: it is not in the run row, the batch rows, the
// audit log or any log line. A stage that does not apply stops the run; what was applied stays.

type setupApplyRequest struct {
	setupAnswers
	Skip                  []string `json:"skip"`         // plan keys the person unticked
	Passphrase            string   `json:"passphrase"`   // optional; empty means generate one
	WANPassword           string   `json:"wan_password"` // router PPPoE login; sealed, never stored
	ConfirmName           string   `json:"confirm_name"`
	AcknowledgeDisruption bool     `json:"acknowledge_disruption"`
}

type setupStage struct {
	Name     string `json:"name"`
	Status   string `json:"status"` // waiting, applying, applied, failed, skipped
	Detail   string `json:"detail"`
	ChangeID int64  `json:"change_id,omitempty"`
	// ChangeIDs holds every settings batch the stage applied (a stage may run in chunks), oldest first.
	ChangeIDs []int64 `json:"change_ids,omitempty"`
}

type setupRun struct {
	ID       int64        `json:"id"`
	DeviceID string       `json:"device_id"`
	Status   string       `json:"status"`
	Detail   string       `json:"detail"`
	Stages   []setupStage `json:"stages"`
	// UndoIDs are the applied batches of this run not yet undone, newest first (the order to undo them in).
	UndoIDs []int64 `json:"undo_ids"`
	// CanUndo is true when the newest of them can be undone now (nothing later changed the same settings).
	CanUndo    bool       `json:"can_undo"`
	Undone     bool       `json:"undone"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

const setupChunkItems = 40

// setupSettingKey maps a plan key (a UCI path) to the settings catalog key.
func setupSettingKey(planKey string) string {
	if rest, ok := strings.CutPrefix(planKey, "system.@system[0]."); ok {
		return "system." + rest
	}
	return planKey
}

func splitPlanKey(key string) (config, section, option string) {
	parts := strings.SplitN(key, ".", 3)
	if len(parts) != 3 {
		return "", "", ""
	}
	return parts[0], parts[1], parts[2]
}

// setupStages is the plan split into what each stage writes.
type setupStages struct {
	Device         []setupItem       // stage 1
	Networks       []setupItem       // stage 2, non-secret options
	Secrets        map[string]string // stage 2, wifi-iface section -> "set" (the value is added at run time)
	NetworkSecrets map[string]string // stage 3, network interface section -> "set" (PPPoE login)
	Address        []setupItem       // stage 3
	Dropped        []string          // networks left alone because their password was unticked
}

// splitSetupPlan sorts the ticked plan items into stages. A network is written only with its
// password: when the password item is unticked, the network's other items are dropped too, so
// nothing is ever switched on open.
func splitSetupPlan(cfg uciConfig, items []setupItem, skip map[string]bool) setupStages {
	out := setupStages{Secrets: map[string]string{}, NetworkSecrets: map[string]string{}}
	skippedKey := map[string]bool{}
	for _, it := range items {
		if config, section, option := splitPlanKey(it.Key); config == "wireless" && option == "key" && cfg["wireless."+section] == "wifi-iface" && skip[it.Key] {
			skippedKey[section] = true
		}
	}
	for _, it := range items {
		if skip[it.Key] {
			continue
		}
		config, section, option := splitPlanKey(it.Key)
		switch {
		case config == "wireless" && cfg["wireless."+section] == "wifi-iface" && option == "key":
			out.Secrets[section] = "set"
		case config == "wireless" && cfg["wireless."+section] == "wifi-iface" && (option == "ssid" || option == "encryption" || option == "disabled"):
			if skippedKey[section] {
				out.Dropped = append(out.Dropped, section)
				continue
			}
			out.Networks = append(out.Networks, it)
		case config == "network" && option == "password" && cfg["network."+section] == "interface":
			out.NetworkSecrets[section] = "set"
		case config == "network":
			out.Address = append(out.Address, it)
		default:
			out.Device = append(out.Device, it)
		}
	}
	return out
}

// setupBatchItems turns plan items into batch items against the live configuration. Items that
// already hold their value are dropped. Anything the engine would not accept is an error.
func setupBatchItems(cfg uciConfig, items []setupItem, role string) ([]configBatchItem, string) {
	var out []configBatchItem
	for _, it := range items {
		f, ok := settingsField(setupSettingKey(it.Key))
		if !ok || (!batchEditableField(f) && !addressEditableField(f) && !(role == setupRoleRouter && setupRouterField(f))) {
			return nil, "setup cannot change " + it.Label + " on this device"
		}
		current, exists := readSettingFromConfig(cfg, f)
		if !exists {
			return nil, it.Label + " is not available on this device"
		}
		if current == it.After {
			continue
		}
		values := []string{it.After}
		if f.Kind == kindList {
			values = strings.Split(it.After, "\n")
		}
		for _, v := range values {
			if msg := f.Validate(v); msg != "" {
				return nil, it.Label + ": " + msg
			}
		}
		out = append(out, configBatchItem{Setting: f.Key, Label: f.Label, OldValue: current, NewValue: it.After,
			UnlockExisting: requiresExistingValueUnlock(f, current), Setup: role == setupRoleRouter && setupRouterField(f)})
	}
	return out, ""
}

func (a *app) startSetupApply(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_setup_plan") {
		return
	}
	id := strings.ToLower(r.PathValue("id"))
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in setupApplyRequest
	if err := decodeJSONBody(w, r, 16*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid setup request")
		return
	}
	if !in.AcknowledgeDisruption {
		writeError(w, http.StatusBadRequest, "tick the confirmation: the Wi-Fi restarts and devices on it reconnect")
		return
	}
	var deviceRole, name string
	if err := a.db.QueryRow(r.Context(), `SELECT role,name FROM devices WHERE id=$1`, id).Scan(&deviceRole, &name); err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	role := setupRoleOf(deviceRole)
	if role == "" {
		writeError(w, http.StatusConflict, "give this device the role access point or router first")
		return
	}
	if role == setupRoleRouter && !routerSetupUnlocked {
		writeError(w, http.StatusConflict, "applying setup works for access points; routers come in a later step")
		return
	}
	if _, err := encryptionKey(); err != nil {
		writeError(w, http.StatusServiceUnavailable, "setup is disabled: server encryption key is not configured")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()
	if in.Mesh {
		nodes, err := a.meshNodes(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read the stored mesh packages")
			return
		}
		if reason := meshBlockReason(meshWpadCheck(nodes)); reason != "" {
			writeError(w, http.StatusConflict, reason)
			return
		}
	}
	target, cfg, err := readDeviceUCIExport(ctx, a, id)
	if err != nil {
		status, msg := settingsReadError(err)
		writeError(w, status, msg)
		return
	}
	users, fullWpad, err := a.storedPackageFacts(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the stored packages")
		return
	}
	in.FullWpad = in.FullWpad || fullWpad
	in.WifiAbsent = a.deviceWifiAbsent(ctx, id)
	excluded, err := a.loadRoamingExcluded(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the excluded networks")
		return
	}
	in.NoRoam = excluded
	if in.GatewayDNS == "" {
		in.GatewayDNS = a.routerAddress(ctx, cfg, in.Address)
	}
	plan := buildSetupPlan(role, cfg, users, in.setupAnswers)
	if len(plan.Blocked) > 0 {
		writeError(w, http.StatusConflict, plan.Blocked[0])
		return
	}
	if len(plan.Needs) > 0 {
		writeError(w, http.StatusBadRequest, "still needed: "+strings.Join(plan.Needs, ", "))
		return
	}
	if role == setupRoleRouter {
		if blockers := routerSetupBlockers(role, plan.Mode == setupFresh, a.hasVerifiedBackup(ctx, id), in.ConfirmName, name); len(blockers) > 0 {
			writeError(w, http.StatusConflict, blockers[0])
			return
		}
	}
	skip := map[string]bool{}
	for _, k := range in.Skip {
		skip[k] = true
	}
	stages := splitSetupPlan(cfg, plan.Items, skip)
	changes := len(stages.Device) + len(stages.Networks) + len(stages.Address) + len(stages.Secrets) + len(stages.NetworkSecrets)
	devicePassword := ""
	if role == setupRoleRouter && plan.Mode == setupFresh {
		if devicePassword, err = generateDevicePassword(); err != nil {
			writeError(w, http.StatusInternalServerError, "could not generate a device password")
			return
		}
	}
	if changes == 0 && devicePassword == "" {
		writeError(w, http.StatusConflict, "nothing to change: the device already matches the plan")
		return
	}
	for _, list := range [][]setupItem{stages.Device, stages.Networks, stages.Address} {
		if _, msg := setupBatchItems(cfg, list, role); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	if role == setupRoleAP && len(stages.Address) > 0 && in.ConfirmName != target.Name {
		writeError(w, http.StatusBadRequest, "type the device name to confirm the address change")
		return
	}
	passphrase := in.Passphrase
	generated := false
	if len(stages.Secrets) > 0 {
		if passphrase == "" {
			if passphrase, err = generateWifiPassphrase(); err != nil {
				writeError(w, http.StatusInternalServerError, "could not generate a password")
				return
			}
			generated = true
		} else if !validWifiPassphrase(passphrase) {
			writeError(w, http.StatusBadRequest, "the password must be 8 to 63 printable characters")
			return
		}
	}
	if len(stages.NetworkSecrets) > 0 && !validSecretValue("network", "password", in.WANPassword) {
		writeError(w, http.StatusBadRequest, "enter the internet login password your provider gave you")
		return
	}
	names := []string{"Device and radios", "Wi-Fi networks", "Network address", "Check"}
	if role == setupRoleRouter {
		names = []string{"Device and radios", "Wi-Fi networks", "Internet and home network", "Check"}
		if devicePassword != "" {
			names = append(names, "Device password")
		}
	}
	run := make([]setupStage, len(names))
	for i, n := range names {
		run[i] = setupStage{Name: n, Status: "waiting"}
	}
	user := r.Context().Value(userContextKey).(authUser)
	rec, busyMsg, err := a.insertSetupRun(r.Context(), id, user.ID, run, changes)
	if busyMsg != "" {
		writeError(w, http.StatusConflict, busyMsg)
		return
	}
	if err != nil {
		if pgErr := (*pgconn.PgError)(nil); errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "a setup is already running on this device")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not start the setup")
		return
	}
	secrets := batchSecrets{Wifi: map[string]string{}, Network: map[string]string{}}
	for section := range stages.Secrets {
		secrets.Wifi[section] = passphrase
	}
	for section := range stages.NetworkSecrets {
		secrets.Network[section] = in.WANPassword
	}
	go a.runSetupApply(context.WithoutCancel(r.Context()), rec.ID, user.ID, id, role, in, stages, secrets, skip, devicePassword)
	resp := map[string]any{"run": rec}
	if generated {
		resp["passphrase"] = passphrase
	}
	if devicePassword != "" {
		resp["device_password"] = devicePassword
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusAccepted, resp)
}

func (a *app) insertSetupRun(ctx context.Context, deviceID, userID string, stages []setupStage, count int) (setupRun, string, error) {
	raw, _ := json.Marshal(stages)
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return setupRun{}, "", err
	}
	defer tx.Rollback(ctx)
	if busyMsg, bErr := claimDevice(ctx, tx, deviceID, nil); bErr != nil {
		return setupRun{}, "", bErr
	} else if busyMsg != "" {
		return setupRun{}, busyMsg, nil
	}
	rec := setupRun{DeviceID: deviceID, Stages: stages, Status: "applying"}
	if err = tx.QueryRow(ctx, `INSERT INTO setup_runs (device_id,created_by,stages) VALUES($1,$2,$3) RETURNING id,created_at`,
		deviceID, userID, raw).Scan(&rec.ID, &rec.CreatedAt); err != nil {
		return rec, "", err
	}
	if err = insertAuditEvent(ctx, tx, userID, "device.setup.start", "device", deviceID, map[string]any{"run_id": rec.ID, "items": count}); err != nil {
		return rec, "", err
	}
	return rec, "", tx.Commit(ctx)
}

func (a *app) saveSetupRun(runID int64, status, detail string, stages []setupStage, finished bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, _ := json.Marshal(stages)
	if finished {
		_, _ = a.db.Exec(ctx, `UPDATE setup_runs SET status=$2,detail=$3,stages=$4,finished_at=NOW() WHERE id=$1`, runID, status, detail, raw)
		return
	}
	_, _ = a.db.Exec(ctx, `UPDATE setup_runs SET stages=$2 WHERE id=$1`, runID, raw)
}

// runSetupApply runs the stages in order. The passwords never leave this function except
// through executeConfigChangeBatchWithSecrets.
func (a *app) runSetupApply(ctx context.Context, runID int64, userID, deviceID, role string, in setupApplyRequest, stages setupStages, secrets batchSecrets, skip map[string]bool, devicePassword string) {
	names := []string{"Device and radios", "Wi-Fi networks", "Network address", "Check"}
	if role == setupRoleRouter {
		names = []string{"Device and radios", "Wi-Fi networks", "Internet and home network", "Check"}
	}
	if devicePassword != "" {
		names = append(names, "Device password")
	}
	run := make([]setupStage, len(names))
	for i, n := range names {
		run[i] = setupStage{Name: n, Status: "waiting"}
	}
	failed := false
	finish := func(status, detail string) {
		for i := range run {
			if run[i].Status == "waiting" {
				run[i].Status, run[i].Detail = "skipped", "not run"
			}
		}
		a.saveSetupRun(runID, status, detail, run, true)
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if tx, err := a.db.Begin(sctx); err == nil {
			_ = insertAuditEvent(sctx, tx, userID, "device.setup."+status, "device", deviceID, map[string]any{"run_id": runID, "detail": detail})
			_ = tx.Commit(sctx)
		}
	}
	// runBatch applies items as one or more batches. It returns "" when everything applied.
	runBatch := func(i int, items []setupItem, extra batchSecrets) string {
		run[i].Status = "applying"
		a.saveSetupRun(runID, "applying", "", run, false)
		hasSecrets := len(extra.Wifi) > 0 || len(extra.Network) > 0
		for len(items) > 0 || hasSecrets {
			chunk := items
			if len(chunk) > setupChunkItems {
				chunk = items[:setupChunkItems]
			}
			items = items[len(chunk):]
			status, detail, changeID := a.runSetupBatch(ctx, userID, deviceID, chunk, extra, role)
			extra, hasSecrets = batchSecrets{}, false
			if changeID != 0 {
				run[i].ChangeID = changeID
				run[i].ChangeIDs = append(run[i].ChangeIDs, changeID)
			}
			if status != "applied" {
				run[i].Status, run[i].Detail = "failed", detail
				return detail
			}
			run[i].Detail = detail
		}
		run[i].Status = "applied"
		return ""
	}
	if len(stages.Device) > 0 {
		if msg := runBatch(0, stages.Device, batchSecrets{}); msg != "" {
			failed = true
		}
	} else {
		run[0].Status, run[0].Detail = "skipped", "nothing to change"
	}
	if !failed {
		if len(stages.Networks) > 0 || len(secrets.Wifi) > 0 {
			if msg := runBatch(1, stages.Networks, batchSecrets{Wifi: secrets.Wifi}); msg != "" {
				failed = true
			}
		} else {
			run[1].Status, run[1].Detail = "skipped", "nothing to change"
		}
	}
	if !failed {
		if len(stages.Address) > 0 || len(secrets.Network) > 0 {
			if msg := runBatch(2, stages.Address, batchSecrets{Network: secrets.Network}); msg != "" {
				failed = true
			}
		} else {
			run[2].Status, run[2].Detail = "skipped", "nothing to change"
		}
	}
	if failed {
		finish("failed", "Setup stopped at the first step that did not apply. Steps before it stay applied; the device was put back for the failed step.")
		return
	}
	run[3].Status = "applying"
	a.saveSetupRun(runID, "applying", "", run, false)
	left, msg := a.setupLeftovers(ctx, deviceID, role, in, skip)
	switch {
	case msg != "":
		run[3].Status, run[3].Detail = "failed", msg
		finish("partial", "Applied, but the final check could not read the device: "+msg)
	case len(left) > 0:
		run[3].Status, run[3].Detail = "failed", "Still different on the device: "+strings.Join(left, ", ")
		finish("partial", "Applied, but the device does not match the plan yet: "+strings.Join(left, ", "))
	default:
		run[3].Status, run[3].Detail = "applied", "The device matches the plan."
		if devicePassword == "" {
			finish("done", "The access point is set up.")
			return
		}
	}
	if devicePassword != "" {
		run[len(run)-1].Status = "applying"
		a.saveSetupRun(runID, "applying", "", run, false)
		detail, err := a.setRouterDevicePassword(ctx, deviceID, devicePassword)
		if err != nil {
			run[len(run)-1].Status, run[len(run)-1].Detail = "failed", "The device password was not set; set one in LuCI."
			finish("partial", "The router is set up, but the device password was not set. Set one in LuCI.")
			return
		}
		run[len(run)-1].Status, run[len(run)-1].Detail = "applied", detail
		finish("done", "The router is set up. The device password was shown once.")
	}
}

// runSetupBatch records and applies one batch of plan items (plus Wi-Fi passwords when given)
// through the settings engine. It re-reads the device first, so every old value is current.
func (a *app) runSetupBatch(ctx context.Context, userID, deviceID string, plan []setupItem, secrets batchSecrets, role string) (status, detail string, changeID int64) {
	key, err := encryptionKey()
	if err != nil {
		return "failed", "server encryption key is not configured", 0
	}
	target, cfg, err := readDeviceUCIExport(ctx, a, deviceID)
	if err != nil {
		return "failed", "could not read the device before applying", 0
	}
	items, msg := setupBatchItems(cfg, plan, role)
	if msg != "" {
		return "failed", msg, 0
	}
	if len(items) == 0 && len(secrets.Wifi) == 0 && len(secrets.Network) == 0 {
		return "applied", "already as planned", 0
	}
	if len(items) == 0 {
		return "failed", "the network is already set up; its password is not changed by setup", 0
	}
	for i, it := range items {
		f, _ := settingsField(it.Setting)
		if addressEditableField(f) {
			if !interfaceIsManagement(cfg, f.Section, target.Address) {
				return "failed", "the address can only change on the interface that carries the management address", 0
			}
			if cfg["network."+f.Section+".proto"] != "static" {
				return "failed", "the management interface is not static; make it static on the device first", 0
			}
			if f.Option == "ipaddr" {
				plain, _ := splitCIDR(it.NewValue)
				if !strings.Contains(it.NewValue, "/") {
					plain = strings.TrimSpace(it.NewValue)
				}
				if !isPrivateDeviceIP(plain) {
					return "failed", "the management address must be a private IPv4 address", 0
				}
				merged, msg := withOldPrefix(it.OldValue, it.NewValue)
				if msg != "" {
					return "failed", msg, 0
				}
				items[i].NewValue = merged
			}
			items[i].AddressChange, items[i].Management = true, true
		}
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "failed", "could not record the settings preview", 0
	}
	defer tx.Rollback(ctx)
	rec, err := insertConfigBatchPreview(ctx, tx, userID, deviceID, items, settingsVersionMap(cfg, key), true)
	if err == nil && role != setupRoleRouter && !hasManagementChanges(items) {
		// Same rule as the settings editor: an access point setup batch can be undone from Settings
		// history, except the management-address one (lockout risk) and router setup (WAN).
		_, err = tx.Exec(ctx, `UPDATE config_changes SET editor_batch=TRUE WHERE id=$1`, rec.ID)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return "failed", "could not record the settings preview", 0
	}
	batch, code, errMsg := a.executeConfigChangeBatchWithSecrets(ctx, deviceID, rec.ID, userID, secrets)
	if code != 0 {
		return "failed", errMsg, rec.ID
	}
	if batch.Status == "applied" {
		return "applied", batch.Detail, rec.ID
	}
	if batch.Detail == "" {
		batch.Detail = "the device did not confirm the change"
	}
	return "failed", batch.Detail, rec.ID
}

// setupLeftovers rebuilds the plan from a fresh read and lists what is still different, ignoring
// what the person unticked and the sealed password items (the engine already read those back).
func (a *app) setupLeftovers(ctx context.Context, deviceID, role string, in setupApplyRequest, skip map[string]bool) ([]string, string) {
	_, cfg, err := readDeviceUCIExport(ctx, a, deviceID)
	if err != nil {
		return nil, "could not read the device"
	}
	users, fullWpad, err := a.storedPackageFacts(ctx, deviceID)
	if err != nil {
		return nil, "could not read the stored packages"
	}
	in.FullWpad = in.FullWpad || fullWpad
	in.WifiAbsent = a.deviceWifiAbsent(ctx, deviceID)
	excluded, err := a.loadRoamingExcluded(ctx)
	if err != nil {
		return nil, "could not read the excluded networks"
	}
	in.NoRoam = excluded
	if in.GatewayDNS == "" {
		in.GatewayDNS = a.routerAddress(ctx, cfg, in.Address)
	}
	// After a successful run the device is no longer "fresh"; judge the same items, not a new mode.
	plan := buildSetupPlan(role, cfg, users, in.setupAnswers)
	var left []string
	for _, it := range plan.Items {
		if it.Sealed || skip[it.Key] {
			continue
		}
		left = append(left, it.Label)
	}
	return left, ""
}

func (a *app) listSetupRuns(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_setup_runs") {
		return
	}
	id := strings.ToLower(r.PathValue("id"))
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id,device_id::text,status,detail,stages,created_at,finished_at
		FROM setup_runs WHERE device_id=$1 ORDER BY id DESC LIMIT 5`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list setup runs")
		return
	}
	defer rows.Close()
	out := []setupRun{}
	for rows.Next() {
		var s setupRun
		var raw []byte
		if err := rows.Scan(&s.ID, &s.DeviceID, &s.Status, &s.Detail, &raw, &s.CreatedAt, &s.FinishedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "could not list setup runs")
			return
		}
		if json.Unmarshal(raw, &s.Stages) != nil {
			s.Stages = []setupStage{}
		}
		out = append(out, s)
	}
	if rows.Err() != nil && !errors.Is(rows.Err(), pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "could not list setup runs")
		return
	}
	rows.Close()
	for i := range out {
		a.fillSetupRunUndo(r.Context(), id, &out[i])
	}
	writeJSON(w, http.StatusOK, out)
}

// fillSetupRunUndo marks which of a finished run's batches can still be undone. It reuses the
// settings-editor rule (batchUndoableSQL), so a run is only offered for undo when that engine
// would accept it. A read error just leaves the run without an Undo.
func (a *app) fillSetupRunUndo(ctx context.Context, deviceID string, run *setupRun) {
	run.UndoIDs = []int64{}
	if run.Status == "applying" {
		return
	}
	var ids []int64
	for _, st := range run.Stages {
		if len(st.ChangeIDs) > 0 {
			ids = append(ids, st.ChangeIDs...)
		} else if st.ChangeID != 0 && st.Status == "applied" {
			ids = append(ids, st.ChangeID)
		}
	}
	if len(ids) == 0 {
		return
	}
	rows, err := a.db.Query(ctx, `SELECT c.id,
		EXISTS (SELECT 1 FROM config_changes u WHERE u.undo_of=c.id AND u.status IN ('applying','applied')),
		(`+setupUndoableSQL+`)
		FROM config_changes c WHERE c.id = ANY($1) AND c.device_id=$3 AND c.status='applied' ORDER BY c.id DESC`,
		ids, practiceUndoWindow.Seconds(), deviceID)
	if err != nil {
		return
	}
	defer rows.Close()
	applied, undone := 0, 0
	for rows.Next() {
		var cid int64
		var done, ok bool
		if rows.Scan(&cid, &done, &ok) != nil {
			return
		}
		applied++
		if done {
			undone++
			continue
		}
		if len(run.UndoIDs) == 0 {
			run.CanUndo = ok
		}
		run.UndoIDs = append(run.UndoIDs, cid)
	}
	if rows.Err() != nil {
		return
	}
	run.Undone = applied > 0 && undone == applied
}

// recordSetupUndone writes one "setup undone" audit row when the applied batch is the last
// (oldest) batch of a setup run to be put back. Best effort and separate from the batch's own
// transaction: a failure here never touches the apply result.
func (a *app) recordSetupUndone(ctx context.Context, userID, deviceID string, undoBatchID int64) {
	var orig *int64
	if err := a.db.QueryRow(ctx, `SELECT undo_of FROM config_changes WHERE id=$1`, undoBatchID).Scan(&orig); err != nil || orig == nil {
		return
	}
	var runID int64
	err := a.db.QueryRow(ctx, `SELECT r.id FROM setup_runs r WHERE r.device_id=$2 AND EXISTS (
		SELECT 1 FROM jsonb_array_elements(r.stages) s
		WHERE s->>'change_id' = ($1::bigint)::text OR COALESCE(s->'change_ids','[]'::jsonb) @> to_jsonb($1::bigint))
		ORDER BY r.id DESC LIMIT 1`, *orig, deviceID).Scan(&runID)
	if err != nil {
		return // not a setup batch
	}
	var oldest int64
	if err := a.db.QueryRow(ctx, `SELECT COALESCE(MIN(c.id),0) FROM config_changes c
		WHERE c.device_id=$2 AND c.status='applied' AND c.undo_of IS NULL AND c.id IN (
			SELECT (s->>'change_id')::bigint FROM setup_runs r, jsonb_array_elements(r.stages) s WHERE r.id=$1 AND s->>'change_id' IS NOT NULL
			UNION SELECT x::bigint FROM setup_runs r, jsonb_array_elements(r.stages) s, jsonb_array_elements_text(COALESCE(s->'change_ids','[]'::jsonb)) x WHERE r.id=$1)`,
		runID, deviceID).Scan(&oldest); err != nil || oldest != *orig {
		return
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	if insertAuditEvent(ctx, tx, userID, "device.setup.undone", "device", deviceID, map[string]any{"run_id": runID}) == nil {
		_ = tx.Commit(ctx)
	}
}

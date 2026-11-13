package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// VLAN Wi-Fi mapping, phase V5b (plan.md Section 10, docs/vlan-design.md). One AP at a
// time: add a new SSID as one wifi-iface section per radio, mapped to the VLAN interface
// that V5a created. The passphrase is sealed at rest and never stored in ops or changes;
// a placeholder in the operations is replaced only while staging on the device. Apply and
// undo use the V4 engine's 60 second rollback, fresh read-back and inverse.

const (
	vlanSSIDBodyLimit      = 4 << 10
	vlanSSIDPreviewTTL     = 10 * time.Minute
	vlanSSIDRunBudget      = 2 * time.Minute
	vlanSSIDStaleAfter     = 5 * time.Minute
	vlanSSIDKeyPlaceholder = "omv"
	vlanSSIDEncryption     = "sae-mixed"
)

type vlanSSIDRun struct {
	ID           int64          `json:"id"`
	APApplyID    int64          `json:"ap_apply_id"`
	APDeviceID   string         `json:"ap_device_id"`
	APName       string         `json:"ap_name"`
	VLANID       int            `json:"vlan_id"`
	Name         string         `json:"name"`
	SSID         string         `json:"ssid"`
	Generated    bool           `json:"generated"`
	Status       string         `json:"status"`
	Detail       string         `json:"detail,omitempty"`
	Ops          []vlanApplyOp  `json:"ops"`
	UndoOps      []vlanApplyOp  `json:"undo_ops,omitempty"`
	Changes      []configChange `json:"changes"`
	CreatedAt    time.Time      `json:"created_at"`
	ExpiresAt    time.Time      `json:"expires_at"`
	StartedAt    *time.Time     `json:"started_at,omitempty"`
	FinishedAt   *time.Time     `json:"finished_at,omitempty"`
	UndoneAt     *time.Time     `json:"undone_at,omitempty"`
	guards       map[string]string
	appliedGuard map[string]string
}

const vlanSSIDColumns = `id,ap_apply_id,ap_device_id::text,ap_name,vlan_id,name,ssid,generated,status,detail,
	guards,applied_guards,ops,undo_ops,changes,created_at,expires_at,started_at,finished_at,undone_at`

func scanVLANSSIDRun(row pgx.Row) (vlanSSIDRun, error) {
	var r vlanSSIDRun
	var guards, appliedGuards, ops, undoOps, changes []byte
	err := row.Scan(&r.ID, &r.APApplyID, &r.APDeviceID, &r.APName, &r.VLANID, &r.Name, &r.SSID, &r.Generated,
		&r.Status, &r.Detail, &guards, &appliedGuards, &ops, &undoOps, &changes,
		&r.CreatedAt, &r.ExpiresAt, &r.StartedAt, &r.FinishedAt, &r.UndoneAt)
	if err != nil {
		return r, err
	}
	_ = json.Unmarshal(guards, &r.guards)
	_ = json.Unmarshal(appliedGuards, &r.appliedGuard)
	if json.Unmarshal(ops, &r.Ops) != nil {
		log.Printf("vlan SSID run %d: could not read the stored operations", r.ID)
		r.Ops = []vlanApplyOp{}
	}
	if json.Unmarshal(undoOps, &r.UndoOps) != nil {
		r.UndoOps = []vlanApplyOp{}
	}
	if json.Unmarshal(changes, &r.Changes) != nil {
		r.Changes = []configChange{}
	}
	return r, nil
}

func vlanSSIDAAD(id int64, deviceID string) string {
	return fmt.Sprintf("openmanage:vlan-ssid:%d:%s", id, deviceID)
}

func validVLANSSID(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func vlanSSIDSlug(ssid string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(ssid) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
		if b.Len() >= 8 {
			break
		}
	}
	if b.Len() == 0 {
		return "ssid"
	}
	return b.String()
}

// vlanSSIDPlan builds the sections and operations. The key is a placeholder; the real
// passphrase is supplied only when staging.
func vlanSSIDPlan(cfg uciConfig, name, ssid, slug string, isolate bool) ([]vlanApplyOp, []vlanApplyOp, []configChange, string) {
	radios := uciSections(cfg, "wireless", "wifi-device")
	if len(radios) == 0 {
		return nil, nil, nil, "the access point reports no radios"
	}
	if len(radios) > 8 {
		return nil, nil, nil, "the access point reports too many radios"
	}
	for _, sec := range uciSections(cfg, "wireless", "wifi-iface") {
		if cfg["wireless."+sec+".ssid"] == ssid {
			return nil, nil, nil, "this SSID already exists on the access point"
		}
	}
	var ops, undo []vlanApplyOp
	var changes []configChange
	for _, radio := range radios {
		if !uciSectionPattern.MatchString(radio) {
			return nil, nil, nil, "an unexpected radio name was returned by the access point"
		}
		section := freeSectionName(cfg, "wireless", "omv_"+slug+"_"+radio)
		if sectionExists(cfg, "wireless", section) {
			return nil, nil, nil, "a Wi-Fi section named " + section + " already exists on the access point"
		}
		ops = append(ops, vlanApplyOp{Kind: "add_section", Config: "wireless", Section: section, Type: "wifi-iface"})
		changes = append(changes, configChange{Path: "wireless." + section, Kind: "added", New: "wifi-iface"})
		options := []struct{ key, value string }{
			{"device", radio},
			{"mode", "ap"},
			{"ssid", ssid},
			{"network", name},
			{"encryption", vlanSSIDEncryption},
		}
		if isolate {
			options = append(options, struct{ key, value string }{"isolate", "1"})
		}
		for _, o := range options {
			ops = append(ops, vlanApplyOp{Kind: "set_option", Config: "wireless", Section: section, Option: o.key, Value: o.value})
			changes = append(changes, configChange{Path: "wireless." + section + "." + o.key, Kind: "added", New: o.value})
		}
		ops = append(ops, vlanApplyOp{Kind: "set_option", Config: "wireless", Section: section, Option: "key",
			Value: vlanSSIDKeyPlaceholder, Secret: true})
		changes = append(changes, configChange{Path: "wireless." + section + ".key", Kind: "added", Redacted: true})
		undo = append([]vlanApplyOp{{Kind: "delete_section", Config: "wireless", Section: section}}, undo...)
	}
	return ops, undo, changes, ""
}

type vlanSSIDPreviewRequest struct {
	APApplyID  int64  `json:"ap_apply_id"`
	SSID       string `json:"ssid"`
	Passphrase string `json:"passphrase,omitempty"`
}

type vlanSSIDPreview struct {
	vlanSSIDRun
	Passphrase string `json:"passphrase,omitempty"`
}

// previewVLANSSID serves POST /api/network/vlan-ssid-applies/preview.
func (a *app) previewVLANSSID(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation}) {
		return
	}
	var in vlanSSIDPreviewRequest
	if err := decodeJSONBody(w, r, vlanSSIDBodyLimit, &in); err != nil || in.APApplyID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid Wi-Fi mapping request")
		return
	}
	if !validVLANSSID(strings.TrimSpace(in.SSID)) {
		writeError(w, http.StatusBadRequest, "the SSID must be 1 to 32 printable characters")
		return
	}
	ssid := strings.TrimSpace(in.SSID)
	apRun, err := scanVLANAPApplyRun(a.db.QueryRow(r.Context(), `SELECT `+vlanAPApplyColumns+` FROM vlan_ap_apply_runs WHERE id=$1`, in.APApplyID))
	if err == pgx.ErrNoRows {
		writeError(w, http.StatusNotFound, "AP apply not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the AP apply")
		return
	}
	if apRun.Status != "applied" {
		writeError(w, http.StatusConflict, "apply the VLAN on this access point first")
		return
	}
	cfg, msg := a.readVLANApplyConfig(r.Context(), apRun.APDeviceID)
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	netInfo := parseNetworkConfig(cfg)
	iface, ok := findInterface(cfg, apRun.Name)
	wantDevice := netInfo.Bridge + "." + strconv.Itoa(apRun.VLANID)
	if !ok || cfg["network."+iface+".device"] != wantDevice {
		writeError(w, http.StatusConflict, "the access point does not carry this VLAN interface; apply V5a first")
		return
	}
	generated := in.Passphrase == ""
	passphrase := in.Passphrase
	if generated {
		if passphrase, err = generateWifiPassphrase(); err != nil {
			writeError(w, http.StatusInternalServerError, "could not generate a passphrase")
			return
		}
	} else if !validWifiPassphrase(passphrase) {
		writeError(w, http.StatusBadRequest, "the passphrase must be 8 to 63 printable characters")
		return
	}
	isolate := apRun.Preset == "guest"
	ops, undo, changes, msg := vlanSSIDPlan(cfg, apRun.Name, ssid, vlanSSIDSlug(ssid), isolate)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	guards := vlanApplyGuards(cfg, ops)
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Wi-Fi passphrases are disabled: server encryption key is not configured")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	now := time.Now().UTC()
	changesJSON, _ := json.Marshal(changes)
	opsJSON, _ := json.Marshal(ops)
	undoJSON, _ := json.Marshal(undo)
	guardsJSON, _ := json.Marshal(guards)
	// A newer preview for this AP replaces older unused previews and wipes their secret.
	if _, err := a.db.Exec(r.Context(), `UPDATE vlan_ssid_runs SET status='expired', detail='replaced by a newer preview',
		secret_ciphertext=NULL, finished_at=NOW() WHERE ap_device_id=$1 AND status='previewed'`, apRun.APDeviceID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Wi-Fi mapping preview")
		return
	}
	var id int64
	err = a.db.QueryRow(r.Context(), `INSERT INTO vlan_ssid_runs
		(ap_apply_id,ap_device_id,ap_name,vlan_id,name,ssid,generated,status,guards,ops,undo_ops,changes,created_by,expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'previewed',$8,$9,$10,$11,$12,$13) RETURNING id`,
		apRun.ID, apRun.APDeviceID, apRun.APName, apRun.VLANID, apRun.Name, ssid, generated,
		string(guardsJSON), string(opsJSON), string(undoJSON), string(changesJSON), user.ID, now.Add(vlanSSIDPreviewTTL)).Scan(&id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Wi-Fi mapping preview")
		return
	}
	ciphertext, err := sealSecret(key, []byte(passphrase), vlanSSIDAAD(id, apRun.APDeviceID))
	if err != nil {
		_, _ = a.db.Exec(r.Context(), `DELETE FROM vlan_ssid_runs WHERE id=$1`, id)
		writeError(w, http.StatusInternalServerError, "could not seal the passphrase")
		return
	}
	if _, err := a.db.Exec(r.Context(), `UPDATE vlan_ssid_runs SET secret_ciphertext=$2 WHERE id=$1`, id, ciphertext); err != nil {
		_, _ = a.db.Exec(r.Context(), `DELETE FROM vlan_ssid_runs WHERE id=$1`, id)
		writeError(w, http.StatusInternalServerError, "could not save the Wi-Fi mapping preview")
		return
	}
	run := vlanSSIDRun{ID: id, APApplyID: apRun.ID, APDeviceID: apRun.APDeviceID, APName: apRun.APName,
		VLANID: apRun.VLANID, Name: apRun.Name, SSID: ssid, Generated: generated, Status: "previewed",
		Ops: ops, UndoOps: undo, Changes: changes, CreatedAt: now, ExpiresAt: now.Add(vlanSSIDPreviewTTL), guards: guards}
	out := vlanSSIDPreview{vlanSSIDRun: run}
	if generated {
		out.Passphrase = passphrase
	}
	writeJSON(w, http.StatusOK, out)
}

type vlanSSIDAck struct {
	AcknowledgeReconnect bool `json:"acknowledge_reconnect"`
}

func (a *app) applyVLANSSID(w http.ResponseWriter, r *http.Request) {
	a.startVLANSSID(w, r, false)
}

func (a *app) undoVLANSSID(w http.ResponseWriter, r *http.Request) {
	a.startVLANSSID(w, r, true)
}

// vlanSSIDAPReady re-checks the V5a precondition at apply time: the AP run is still
// applied and the AP still carries the VLAN interface.
func (a *app) vlanSSIDAPReady(ctx context.Context, run vlanSSIDRun) string {
	apRun, err := scanVLANAPApplyRun(a.db.QueryRow(ctx, `SELECT `+vlanAPApplyColumns+` FROM vlan_ap_apply_runs WHERE id=$1`, run.APApplyID))
	if err != nil || apRun.Status != "applied" {
		return "the access point VLAN run is no longer applied; apply V5a again"
	}
	cfg, msg := a.readVLANApplyConfig(ctx, run.APDeviceID)
	if msg != "" {
		return msg
	}
	netInfo := parseNetworkConfig(cfg)
	iface, ok := findInterface(cfg, run.Name)
	want := netInfo.Bridge + "." + strconv.Itoa(run.VLANID)
	if !ok || cfg["network."+iface+".device"] != want {
		return "the access point no longer carries the VLAN interface; apply V5a again"
	}
	return ""
}

// vlanChangeBusySQL reports any in-flight VLAN write on a device. It is also checked by
// the shared configuration-change paths, so a settings batch cannot start under an
// apply or a tagged-path test.
const vlanChangeBusySQL = `SELECT
	EXISTS(SELECT 1 FROM vlan_apply_runs WHERE router_device_id=$1 AND status IN ('applying','undoing'))
	OR EXISTS(SELECT 1 FROM vlan_ap_apply_runs WHERE ap_device_id=$1 AND status IN ('applying','undoing'))
	OR EXISTS(SELECT 1 FROM vlan_ssid_runs WHERE ap_device_id=$1 AND status IN ('applying','undoing'))
	OR EXISTS(SELECT 1 FROM vlan_path_tests WHERE status='running' AND (router_device_id=$1 OR ap_device_id=$1))`

const vlanChangeBusyMessage = "a VLAN change is running on this device"

// vlanDeviceBusy reports another write that must not overlap with a VLAN change on this
// device. It covers the shared Section 3 writes, Wi-Fi changes and both VLAN scopes.
func vlanDeviceBusy(ctx context.Context, tx pgx.Tx, deviceID string) (string, error) {
	return deviceBusy(ctx, tx, deviceID, false)
}

// deviceBusy is the one list of jobs that must not overlap on a device. Call it after
// lockDeviceSQL. The firmware flash passes skipUpgrade because its own upgrade row is open
// by then; every other claim (and device delete) passes false.
func deviceBusy(ctx context.Context, tx pgx.Tx, deviceID string, skipUpgrade bool) (string, error) {
	queries := []struct {
		sql string
		msg string
	}{
		{`SELECT EXISTS(SELECT 1 FROM device_restores WHERE device_id=$1 AND status='running')`, "a backup restore is running on this device"},
		{openUpgradeSQL, openUpgradeMessage},
		{`SELECT ` + packageInstallRunningSQL, packageInstallBusyMessage},
		{wifiChangeBusySQL, wifiChangeBusyMessage},
		{`SELECT EXISTS(SELECT 1 FROM config_changes WHERE device_id=$1 AND status='applying')`, "another configuration change is running on this device"},
		{`SELECT EXISTS(SELECT 1 FROM vlan_apply_runs WHERE router_device_id=$1 AND status IN ('applying','undoing'))`, "a router VLAN apply is running on this device"},
		{`SELECT EXISTS(SELECT 1 FROM vlan_ap_apply_runs WHERE ap_device_id=$1 AND status IN ('applying','undoing'))`, "an access-point VLAN apply is running on this device"},
		{`SELECT EXISTS(SELECT 1 FROM vlan_ssid_runs WHERE ap_device_id=$1 AND status IN ('applying','undoing'))`, "a Wi-Fi mapping change is running on this device"},
		{`SELECT EXISTS(SELECT 1 FROM vlan_path_tests WHERE status='running' AND (router_device_id=$1 OR ap_device_id=$1))`, "a tagged-path test is running on this device"},
	}
	for _, q := range queries {
		if skipUpgrade && q.sql == openUpgradeSQL {
			continue
		}
		var busy bool
		if err := tx.QueryRow(ctx, q.sql, deviceID).Scan(&busy); err != nil {
			return "", err
		}
		if busy {
			return q.msg, nil
		}
	}
	return "", nil
}

func (a *app) startVLANSSID(w http.ResponseWriter, r *http.Request, undo bool) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	var ack vlanSSIDAck
	if err := decodeJSONBody(w, r, 512, &ack); err != nil || !ack.AcknowledgeReconnect {
		writeError(w, http.StatusBadRequest, "acknowledge that Wi-Fi clients may briefly reconnect")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid Wi-Fi mapping id")
		return
	}
	run, err := scanVLANSSIDRun(a.db.QueryRow(r.Context(), `SELECT `+vlanSSIDColumns+` FROM vlan_ssid_runs WHERE id=$1`, id))
	if err == pgx.ErrNoRows {
		writeError(w, http.StatusNotFound, "Wi-Fi mapping preview not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the Wi-Fi mapping")
		return
	}
	if undo {
		if run.Status != "applied" && run.Status != "failed" {
			writeError(w, http.StatusConflict, "this SSID is not applied")
			return
		}
	} else {
		if run.Status != "previewed" {
			writeError(w, http.StatusConflict, "this preview is no longer runnable")
			return
		}
		if time.Now().After(run.ExpiresAt) {
			a.wipeVLANSSIDSecret(r.Context(), id)
			writeError(w, http.StatusConflict, "this preview expired; preview again")
			return
		}
		if msg := a.vlanSSIDAPReady(r.Context(), run); msg != "" {
			// Transient: the AP may be unreachable now. Keep the sealed passphrase so a
			// retry does not generate a different one that was already shared.
			writeError(w, http.StatusConflict, msg)
			return
		}
	}
	cfg, msg := a.readVLANApplyConfig(r.Context(), run.APDeviceID)
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if undo && len(run.appliedGuard) > 0 && !vlanApplyGuardsMatch(cfg, run.appliedGuard) {
		writeError(w, http.StatusConflict, "the access point configuration changed since the SSID was applied; remove it by hand or preview again")
		return
	}
	if !undo && !vlanApplyGuardsMatch(cfg, run.guards) {
		a.wipeVLANSSIDSecret(r.Context(), id)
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
	var passphrase string
	if !undo {
		key, err := encryptionKey()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "Wi-Fi passphrases are disabled: server encryption key is not configured")
			return
		}
		var ciphertext []byte
		if err := a.db.QueryRow(r.Context(), `SELECT secret_ciphertext FROM vlan_ssid_runs WHERE id=$1`, id).Scan(&ciphertext); err != nil || len(ciphertext) == 0 {
			writeError(w, http.StatusConflict, "the sealed passphrase is missing; preview again")
			return
		}
		plain, err := openSecret(key, ciphertext, vlanSSIDAAD(id, run.APDeviceID))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not open the sealed passphrase")
			return
		}
		passphrase = string(plain)
	}
	status := "applying"
	if undo {
		status = "undoing"
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi change")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), lockDeviceSQL, run.APDeviceID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi change")
		return
	}
	if msg, err := vlanDeviceBusy(r.Context(), tx, run.APDeviceID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi change")
		return
	} else if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	var live int
	if err := tx.QueryRow(r.Context(), `SELECT COUNT(*) FROM vlan_ssid_runs WHERE status IN ('applying','undoing')`).Scan(&live); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi change")
		return
	}
	if live > 0 {
		writeError(w, http.StatusConflict, "another Wi-Fi mapping change is running")
		return
	}
	before := "previewed"
	if undo {
		before = run.Status
	}
	tag, err := tx.Exec(r.Context(), `UPDATE vlan_ssid_runs SET status=$2, started_at=NOW(), finished_at=NULL, detail='' WHERE id=$1 AND status=$3`, id, status, before)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "another Wi-Fi mapping change is running")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi change")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusConflict, "this Wi-Fi mapping changed; preview again")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if err := insertAuditEvent(r.Context(), tx, user.ID, "vlan.ssid_apply", "device", run.APDeviceID,
		map[string]any{"run_id": id, "vlan_id": run.VLANID, "ssid": run.SSID, "phase": "start", "undo": undo}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the Wi-Fi change")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi change")
		return
	}
	started := time.Now().UTC()
	run.Status, run.StartedAt = status, &started
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), vlanSSIDRunBudget)
		defer cancel()
		unlock := a.vlanAPApplyLocks.lock(run.APDeviceID)
		defer unlock()
		detail, guards := a.applyVLANOps(ctx, run.APDeviceID, ops, user.ID, passphrase)
		final := "applied"
		if undo {
			final = "undone"
		}
		if guards == nil {
			final = "failed"
		}
		a.finishVLANSSID(id, run.VLANID, run.APDeviceID, final, detail, guards, undo, user.ID)
	}()
	writeJSON(w, http.StatusAccepted, run)
}

// wipeVLANSSIDSecret clears the sealed passphrase when a preview can no longer be
// applied. It is best effort: the preview row stays for history, and the next list call
// also clears expired previews.
func (a *app) wipeVLANSSIDSecret(ctx context.Context, id int64) {
	if _, err := a.db.Exec(ctx, `UPDATE vlan_ssid_runs SET secret_ciphertext=NULL WHERE id=$1 AND status='previewed'`, id); err != nil {
		log.Printf("vlan SSID run %d: could not clear the sealed passphrase: %v", id, err)
	}
}

func (a *app) finishVLANSSID(id int64, vlanID int, deviceID, status, detail string, guards map[string]string, undo bool, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		log.Printf("vlan SSID run %d: could not record result: %v", id, err)
		return
	}
	defer tx.Rollback(ctx)
	guardsJSON, _ := json.Marshal(guards)
	if undo {
		_, err = tx.Exec(ctx, `UPDATE vlan_ssid_runs SET status=$2, detail=$3, secret_ciphertext=NULL,
			undone_at=CASE WHEN $2='undone' THEN NOW() ELSE undone_at END, finished_at=NOW() WHERE id=$1`, id, status, detail)
	} else {
		_, err = tx.Exec(ctx, `UPDATE vlan_ssid_runs SET status=$2, detail=$3, applied_guards=$4, secret_ciphertext=NULL,
			finished_at=NOW() WHERE id=$1`, id, status, detail, string(guardsJSON))
	}
	if err != nil {
		log.Printf("vlan SSID run %d: could not save result: %v", id, err)
		return
	}
	if err := insertAuditEvent(ctx, tx, userID, "vlan.ssid_apply", "device", deviceID,
		map[string]any{"run_id": id, "vlan_id": vlanID, "phase": "finish", "result": status, "undo": undo}); err != nil {
		log.Printf("vlan SSID run %d: could not record audit event: %v", id, err)
	}
	_ = tx.Commit(ctx)
}

// listVLANSSID serves GET /api/network/vlan-ssid-applies.
func (a *app) listVLANSSID(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	if _, err := a.db.Exec(r.Context(), `UPDATE vlan_ssid_runs SET status='expired', detail='preview expired before it was applied',
		secret_ciphertext=NULL, finished_at=NOW() WHERE status='previewed' AND expires_at < NOW()`); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load SSID applies")
		return
	}
	if _, err := a.db.Exec(r.Context(), `UPDATE vlan_ssid_runs SET status='failed',
		detail=CASE WHEN status='undoing' THEN 'interrupted; the applied SSID may still be live'
			ELSE 'interrupted; the access point rollback timer may have restored the old configuration' END,
		secret_ciphertext=NULL, finished_at=NOW()
		WHERE status IN ('applying','undoing') AND started_at < NOW() - ($1 * INTERVAL '1 second')`,
		int(vlanSSIDStaleAfter.Seconds())); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load SSID applies")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+vlanSSIDColumns+` FROM vlan_ssid_runs ORDER BY id DESC LIMIT 20`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load SSID applies")
		return
	}
	defer rows.Close()
	out := []vlanSSIDRun{}
	for rows.Next() {
		run, err := scanVLANSSIDRun(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read SSID applies")
			return
		}
		out = append(out, run)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read SSID applies")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

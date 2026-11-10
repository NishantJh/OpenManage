package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Wi-Fi passphrase writes (pillar 7, S4). A passphrase never enters config_changes: both
// the previewed value and the old value are sealed, bound to the change and the device, and
// both are cleared when the change finishes or expires. The apply sequence copies the batch
// engine step for step: live read, stale check, baseline snapshot, rpcd session, staged uci
// set, apply with the 60 s rollback, read-back over a fresh connection, confirm, snapshot.

const wifiSecretPassphraseAlphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

const wifiSecretBusySQL = `SELECT EXISTS(SELECT 1 FROM wifi_secret_changes WHERE device_id=$1 AND status='applying')`

const wifiSecretBusyMessage = "a Wi-Fi passphrase change is running on this device"

type wifiSecretChange struct {
	ID        int64      `json:"id"`
	DeviceID  string     `json:"device_id"`
	Section   string     `json:"section"`
	SSID      string     `json:"ssid"`
	Options   []string   `json:"options"`
	Generated bool       `json:"generated"`
	Status    string     `json:"status"`
	Detail    string     `json:"detail"`
	CreatedAt time.Time  `json:"created_at"`
	Finished  *time.Time `json:"finished_at,omitempty"`
}

type wifiSecretPreviewRequest struct {
	Section    string `json:"section"`
	Passphrase string `json:"passphrase"`
}

type wifiSecretApplyRequest struct {
	AcknowledgeDisconnect bool `json:"acknowledge_disconnect"`
}

func validWifiPassphrase(s string) bool {
	if len(s) < 8 || len(s) > 63 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

func generateWifiPassphrase() (string, error) {
	out := make([]byte, 20)
	buf := make([]byte, len(out))
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	for i, b := range buf {
		out[i] = wifiSecretPassphraseAlphabet[int(b)%len(wifiSecretPassphraseAlphabet)]
	}
	return string(out), nil
}

func wifiSecretAAD(side, deviceID string, id int64) string {
	return "openmanage:wifi-secret:" + side + ":" + strconv.FormatInt(id, 10) + ":" + deviceID
}

// wifiSecretOptions resolves which option(s) hold the passphrase for one live wifi-iface.
// sae-mixed is the only mode with two possible options.
func wifiSecretOptions(cfg uciConfig, section string) (ssid string, options []string, current map[string]string, reason string) {
	path := "wireless." + section
	if cfg[path] != "wifi-iface" {
		return "", nil, nil, "the section is not a Wi-Fi interface"
	}
	if mode := cfg[path+".mode"]; mode != "" && mode != "ap" {
		return "", nil, nil, "only an access-point network can be changed"
	}
	if cfg[path+".wpa_psk_file"] != "" {
		return "", nil, nil, "this network uses a key file; manage its keys through the guest pass flow"
	}
	ssid = cfg[path+".ssid"]
	if ssid == "" {
		return "", nil, nil, "the network has no SSID"
	}
	base := strings.SplitN(cfg[path+".encryption"], "+", 2)[0]
	current = map[string]string{}
	switch base {
	case "psk", "psk2", "psk-mixed":
		options = []string{"key"}
	case "sae":
		options = []string{"sae_password"}
	case "sae-mixed":
		options = []string{"key"}
		if _, ok := cfg[path+".sae_password"]; ok {
			options = append(options, "sae_password")
		}
		if cfg[path+".key"] != "" && cfg[path+".sae_password"] != "" && cfg[path+".key"] != cfg[path+".sae_password"] {
			return "", nil, nil, "the two passwords differ on the device; change them in LuCI first"
		}
	default:
		return "", nil, nil, "this network has no personal passphrase OpenManage can change"
	}
	for _, option := range options {
		v := cfg[path+"."+option]
		if v == "" {
			return "", nil, nil, "the current passphrase is empty; set one in LuCI first"
		}
		current[option] = v
	}
	return ssid, options, current, ""
}

func (a *app) readWifiConfig(ctx context.Context, deviceID string) (uciConfig, int, string) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		status, msg := targetError(err)
		return nil, status, msg
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		return nil, http.StatusBadGateway, "could not open a verified SSH session to the device"
	}
	defer session.Close()
	res := session.run(settingsExportOperation)
	if res.Status != "ok" {
		return nil, http.StatusBadGateway, "configuration export failed: " + res.Error
	}
	cfg, err := parseUCIExport(res.Output)
	if err != nil {
		return nil, http.StatusBadGateway, "the device did not return a UCI configuration export"
	}
	return cfg, 0, ""
}

func (a *app) previewWifiSecret(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in wifiSecretPreviewRequest
	if err := decodeJSONBody(w, r, 8*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid passphrase request")
		return
	}
	if !uciSectionPattern.MatchString(in.Section) {
		writeError(w, http.StatusBadRequest, "invalid section")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()
	cfg, status, msg := a.readWifiConfig(ctx, deviceID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	ssid, options, current, reason := wifiSecretOptions(cfg, in.Section)
	if reason != "" {
		writeError(w, http.StatusBadRequest, reason)
		return
	}
	generated := in.Passphrase == ""
	passphrase := in.Passphrase
	if generated {
		var err error
		if passphrase, err = generateWifiPassphrase(); err != nil {
			writeError(w, http.StatusInternalServerError, "could not generate a passphrase")
			return
		}
	} else if !validWifiPassphrase(passphrase) {
		writeError(w, http.StatusBadRequest, "the passphrase must be 8 to 63 printable characters")
		return
	}
	same := true
	for _, option := range options {
		if subtle.ConstantTimeCompare([]byte(current[option]), []byte(passphrase)) != 1 {
			same = false
		}
	}
	if same {
		writeError(w, http.StatusBadRequest, "the new passphrase is the same as the current one")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "passphrase changes are disabled: server encryption key is not configured")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not prepare the change")
		return
	}
	defer tx.Rollback(ctx)
	// A newer preview for the same network replaces the older one, so only one value is live.
	if _, err = tx.Exec(ctx, `UPDATE wifi_secret_changes SET status='expired',finished_at=NOW(),new_ciphertext=NULL,old_ciphertext=NULL
		WHERE device_id=$1 AND section=$2 AND status='previewed'`, deviceID, in.Section); err != nil {
		writeError(w, http.StatusInternalServerError, "could not prepare the change")
		return
	}
	var id int64
	var created time.Time
	if err = tx.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,section,ssid,options,generated,status,created_by)
		VALUES($1,$2,$3,$4,$5,'previewed',$6) RETURNING id,created_at`, deviceID, in.Section, ssid, options, generated, user.ID).Scan(&id, &created); err != nil {
		writeError(w, http.StatusInternalServerError, "could not prepare the change")
		return
	}
	oldPlain := current[options[0]]
	newCT, err := sealSecret(key, []byte(passphrase), wifiSecretAAD("new", deviceID, id))
	if err == nil {
		var oldCT []byte
		oldCT, err = sealSecret(key, []byte(oldPlain), wifiSecretAAD("old", deviceID, id))
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE wifi_secret_changes SET new_ciphertext=$2,old_ciphertext=$3 WHERE id=$1`, id, newCT, oldCT)
		}
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "device.wifi_secret.preview", "device", deviceID,
			map[string]any{"change_id": id, "section": in.Section, "ssid": ssid, "options": options, "generated": generated})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not prepare the change")
		return
	}
	out := wifiSecretChange{ID: id, DeviceID: deviceID, Section: in.Section, SSID: ssid, Options: options,
		Generated: generated, Status: "previewed", CreatedAt: created}
	resp := map[string]any{"change": out, "warning": "The network's Wi-Fi restarts briefly and its clients disconnect until they use the new passphrase."}
	if generated {
		resp["passphrase"] = passphrase
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, resp)
}

func (a *app) applyWifiSecret(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	changeID, ok := pathInt64(r, "change")
	if !validUUID(deviceID) || !ok {
		writeError(w, http.StatusBadRequest, "invalid passphrase change")
		return
	}
	var in wifiSecretApplyRequest
	if err := decodeJSONBody(w, r, 8*1024, &in); err != nil || !in.AcknowledgeDisconnect {
		writeError(w, http.StatusBadRequest, "tick the confirmation: the network's clients will disconnect")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	defer tx.Rollback(ctx)
	// Serialised with restores, firmware upgrades, package installs and other writes on
	// this device, exactly like the batch engine.
	if _, err = tx.Exec(ctx, lockDeviceSQL, deviceID); err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if _, err = tx.Exec(ctx, `UPDATE wifi_secret_changes SET status='failed', finished_at=NOW(),
		detail='interrupted while applying; the device rolled back on its own timer', new_ciphertext=NULL, old_ciphertext=NULL
		WHERE device_id=$1 AND status='applying' AND COALESCE(applied_at,created_at) < NOW() - ($2 * INTERVAL '1 second')`,
		deviceID, int(staleApplyAfter.Seconds())); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	if _, err = tx.Exec(ctx, `UPDATE wifi_secret_changes SET status='expired', finished_at=NOW(), new_ciphertext=NULL, old_ciphertext=NULL
		WHERE device_id=$1 AND status='previewed' AND created_at < NOW() - ($2 * INTERVAL '1 second')`,
		deviceID, int(changePreviewTTL.Seconds())); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	var busy bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM device_restores WHERE device_id=$1 AND status='running')`, deviceID).Scan(&busy); err == nil && busy {
		writeError(w, http.StatusConflict, "a backup restore is running on this device")
		return
	}
	if err = tx.QueryRow(ctx, openUpgradeSQL, deviceID).Scan(&busy); err == nil && busy {
		writeError(w, http.StatusConflict, openUpgradeMessage)
		return
	}
	if err = tx.QueryRow(ctx, `SELECT `+packageInstallRunningSQL, deviceID).Scan(&busy); err == nil && busy {
		writeError(w, http.StatusConflict, packageInstallBusyMessage)
		return
	}
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM config_changes WHERE device_id=$1 AND status='applying')`, deviceID).Scan(&busy); err == nil && busy {
		writeError(w, http.StatusConflict, "another settings change is being applied to this device")
		return
	}
	var status string
	if err = tx.QueryRow(ctx, `SELECT status FROM wifi_secret_changes
		WHERE id=$1 AND device_id=$2 AND status='previewed' AND created_at > NOW() - ($3 * INTERVAL '1 second') FOR UPDATE`,
		changeID, deviceID, int(changePreviewTTL.Seconds())).Scan(&status); err != nil {
		if err == pgx.ErrNoRows {
			writeError(w, http.StatusNotFound, "passphrase change not found or expired; preview again")
		} else {
			writeError(w, http.StatusInternalServerError, "could not start the change")
		}
		return
	}
	if _, err = tx.Exec(ctx, `UPDATE wifi_secret_changes SET status='applying', applied_at=NOW() WHERE id=$1`, changeID); err != nil {
		writeError(w, http.StatusConflict, "another passphrase change is in progress on this device")
		return
	}
	if err = insertAuditEvent(ctx, tx, user.ID, "device.wifi_secret.apply", "device", deviceID,
		map[string]any{"change_id": changeID, "phase": "started"}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	go a.runWifiSecretChange(changeID, user.ID)
	writeJSON(w, http.StatusAccepted, map[string]any{"id": changeID, "status": "applying"})
}

func (a *app) listWifiSecrets(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if _, err := a.db.Exec(r.Context(), `UPDATE wifi_secret_changes SET status='expired',finished_at=NOW(),new_ciphertext=NULL,old_ciphertext=NULL
		WHERE status='previewed' AND created_at < NOW() - ($1 * INTERVAL '1 second')`, int(changePreviewTTL.Seconds())); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load passphrase changes")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id,device_id::text,section,ssid,options,generated,status,detail,created_at,finished_at
		FROM wifi_secret_changes WHERE device_id=$1 ORDER BY created_at DESC, id DESC LIMIT 50`, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load passphrase changes")
		return
	}
	defer rows.Close()
	out := []wifiSecretChange{}
	for rows.Next() {
		var c wifiSecretChange
		if err := rows.Scan(&c.ID, &c.DeviceID, &c.Section, &c.SSID, &c.Options, &c.Generated, &c.Status, &c.Detail, &c.CreatedAt, &c.Finished); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load passphrase changes")
			return
		}
		out = append(out, c)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *app) finishWifiSecret(ctx context.Context, id int64, status, detail string) {
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var deviceID string
	var userID *string
	if err := a.db.QueryRow(sctx, `SELECT device_id::text, created_by::text FROM wifi_secret_changes WHERE id=$1`, id).Scan(&deviceID, &userID); err != nil {
		return
	}
	if _, err := a.db.Exec(sctx, `UPDATE wifi_secret_changes SET status=$2,detail=$3,finished_at=NOW(),new_ciphertext=NULL,old_ciphertext=NULL
		WHERE id=$1`, id, status, detail); err != nil {
		return
	}
	if tx, err := a.db.Begin(sctx); err == nil {
		uid := ""
		if userID != nil {
			uid = *userID
		}
		_ = insertAuditEvent(sctx, tx, uid, "device.wifi_secret."+status, "device", deviceID,
			map[string]any{"change_id": id, "status": status})
		_ = tx.Commit(sctx)
	}
}

func (a *app) runWifiSecretChange(changeID int64, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var deviceID, section, ssid string
	var options []string
	var newCT, oldCT []byte
	err := a.db.QueryRow(ctx, `SELECT device_id::text,section,ssid,options,new_ciphertext,old_ciphertext
		FROM wifi_secret_changes WHERE id=$1`, changeID).Scan(&deviceID, &section, &ssid, &options, &newCT, &oldCT)
	if err != nil || len(newCT) == 0 || len(oldCT) == 0 {
		a.finishWifiSecret(ctx, changeID, "failed", "the preview expired")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		a.finishWifiSecret(ctx, changeID, "failed", "server encryption key is not configured")
		return
	}
	newPass, err := openSecret(key, newCT, wifiSecretAAD("new", deviceID, changeID))
	if err != nil {
		a.finishWifiSecret(ctx, changeID, "failed", "could not open the prepared passphrase")
		return
	}
	oldPass, err := openSecret(key, oldCT, wifiSecretAAD("old", deviceID, changeID))
	if err != nil {
		a.finishWifiSecret(ctx, changeID, "failed", "could not open the original passphrase")
		return
	}
	cfg, status, msg := a.readWifiConfig(ctx, deviceID)
	if status != 0 {
		a.finishWifiSecret(ctx, changeID, "failed", msg)
		return
	}
	liveSSID, liveOptions, current, reason := wifiSecretOptions(cfg, section)
	if reason != "" || liveSSID != ssid || strings.Join(liveOptions, ",") != strings.Join(options, ",") {
		a.finishWifiSecret(ctx, changeID, "failed", "the network changed after the preview; nothing was applied")
		return
	}
	for _, option := range options {
		if subtle.ConstantTimeCompare([]byte(current[option]), oldPass) != 1 {
			a.finishWifiSecret(ctx, changeID, "failed", "the passphrase changed on the device after the preview; nothing was applied")
			return
		}
	}
	if _, fail := a.captureSnapshot(ctx, deviceID, userID, false); fail != nil {
		a.finishWifiSecret(ctx, changeID, "failed", "could not take a baseline snapshot: "+fail.msg)
		return
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		a.finishWifiSecret(ctx, changeID, "failed", "the device is not available")
		return
	}
	session, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		a.finishWifiSecret(ctx, changeID, "failed", "could not open a verified SSH session to the device")
		return
	}
	defer session.Close()
	res := session.runWrite(opSessionCreate, map[string]int{"timeout": changeRollbackSeconds * 2})
	var sess struct {
		ID string `json:"ubus_rpc_session"`
	}
	if res.Status != "ok" || json.Unmarshal([]byte(res.Output), &sess) != nil || sess.ID == "" {
		a.finishWifiSecret(ctx, changeID, "failed", "could not open an rpcd session on the device")
		return
	}
	defer session.runWrite(opSessionDestroy, map[string]string{"ubus_rpc_session": sess.ID})
	values := map[string]string{}
	for _, option := range options {
		values[option] = string(newPass)
	}
	for _, step := range []struct {
		op    operation
		input any
	}{
		{opSessionGrant, map[string]any{"ubus_rpc_session": sess.ID, "scope": "uci", "objects": [][]string{{"wireless", "read"}, {"wireless", "write"}}}},
		{opUCISet, map[string]any{"ubus_rpc_session": sess.ID, "config": "wireless", "section": section, "values": values}},
	} {
		if res := session.runWrite(step.op, step.input); res.Status != "ok" {
			a.finishWifiSecret(ctx, changeID, "failed", step.op.Label+" failed; nothing was applied")
			return
		}
	}
	// A fresh connection still sees the old running configuration: staged changes live in
	// the rpcd session. Recheck there before applying, so a LuCI write in the meantime is
	// not overwritten.
	preapply, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		a.finishWifiSecret(ctx, changeID, "failed", "could not recheck the network before applying; nothing was applied")
		return
	}
	preCfg, err := exportDeviceConfig(preapply)
	preapply.Close()
	if err != nil {
		a.finishWifiSecret(ctx, changeID, "failed", "could not recheck the network before applying; nothing was applied")
		return
	}
	preSSID, preOptions, preValues, preReason := wifiSecretOptions(preCfg, section)
	changed := preReason != "" || preSSID != ssid || strings.Join(preOptions, ",") != strings.Join(options, ",")
	if !changed {
		for _, option := range options {
			if subtle.ConstantTimeCompare([]byte(preValues[option]), oldPass) != 1 {
				changed = true
			}
		}
	}
	if changed {
		a.finishWifiSecret(ctx, changeID, "failed", "the network changed while preparing; nothing was applied")
		return
	}
	if res := session.runWrite(opUCIApply, map[string]any{"ubus_rpc_session": sess.ID, "rollback": true, "timeout": changeRollbackSeconds}); res.Status != "ok" {
		a.finishWifiSecret(ctx, changeID, "failed", "the device refused to apply; nothing was applied")
		return
	}
	rollback := func(reason string) {
		if res := session.runWrite(opUCIRollback, map[string]string{"ubus_rpc_session": sess.ID}); res.Status != "ok" {
			a.finishWifiSecret(ctx, changeID, "rolled_back", reason+"; the device's rollback timer will restore the previous configuration")
		} else {
			a.finishWifiSecret(ctx, changeID, "rolled_back", reason+"; the previous configuration was restored")
		}
	}
	verify, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		rollback("OpenManage could not reconnect after applying")
		return
	}
	gotCfg, vstatus, vmsg := func() (uciConfig, int, string) {
		defer verify.Close()
		res := verify.run(settingsExportOperation)
		if res.Status != "ok" {
			return nil, http.StatusBadGateway, "the device did not return a configuration export"
		}
		cfg, err := parseUCIExport(res.Output)
		if err != nil {
			return nil, http.StatusBadGateway, "the device did not return a configuration export"
		}
		return cfg, 0, ""
	}()
	if vstatus != 0 {
		rollback(vmsg)
		return
	}
	gotSSID, gotOptions, gotValues, reason := wifiSecretOptions(gotCfg, section)
	if reason != "" || gotSSID != ssid || strings.Join(gotOptions, ",") != strings.Join(options, ",") {
		rollback("the network did not read back as expected")
		return
	}
	for _, option := range options {
		if subtle.ConstantTimeCompare([]byte(gotValues[option]), newPass) != 1 {
			rollback("the new passphrase did not read back")
			return
		}
	}
	if res := session.runWrite(opUCIConfirm, map[string]string{"ubus_rpc_session": sess.ID}); res.Status != "ok" {
		rollback("the device did not accept the confirmation")
		return
	}
	detail := "applied, verified over a new connection, and confirmed"
	if _, fail := a.captureSnapshot(ctx, deviceID, userID, true); fail != nil {
		detail += "; the follow-up snapshot failed, so the next snapshot will show this change as drift"
	}
	a.finishWifiSecret(ctx, changeID, "applied", detail)
}

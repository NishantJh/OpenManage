package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Wi-Fi passphrase writes (pillar 7, S4). A passphrase never enters config_changes: both
// the previewed value and the old value are sealed, bound to the change and the device, and
// both are cleared when the change finishes or expires. The apply sequence copies the batch
// engine step for step: live read, stale check, baseline snapshot, rpcd session, staged uci
// set, apply with the 60 s rollback, read-back over a fresh connection, confirm, snapshot.

const wifiSecretPassphraseAlphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

const wifiChangeBusyMessage = "a Wi-Fi passphrase change is running on this device"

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
	a.ingestLiveExport(ctx, ingestSourceRefresh, deviceID, "", false, res.Output)
	cfg, err := parseUCIExport(res.Output)
	if err != nil {
		return nil, http.StatusBadGateway, "the device did not return a UCI configuration export"
	}
	return cfg, 0, ""
}

func (a *app) previewWifiSecret(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_wifi_secret") {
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
		WHERE device_id=$1 AND section=$2 AND option_name='' AND status='previewed'`, deviceID, in.Section); err != nil {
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
	if !require(w, r, "apply_wifi_secret") {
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
		detail='interrupted while applying; check the device', new_ciphertext=NULL, old_ciphertext=NULL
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
	busy, err := deviceBusy(ctx, tx, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	if busy != "" {
		writeError(w, http.StatusConflict, busy)
		return
	}
	var status string
	if err = tx.QueryRow(ctx, `SELECT status FROM wifi_secret_changes
		WHERE id=$1 AND device_id=$2 AND option_name='' AND status='previewed' AND created_at > NOW() - ($3 * INTERVAL '1 second') FOR UPDATE`,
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
	if !require(w, r, "list_wifi_secrets") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id,device_id::text,section,ssid,options,generated,status,detail,created_at,finished_at
		FROM wifi_secret_changes WHERE device_id=$1 AND option_name='' ORDER BY created_at DESC, id DESC LIMIT 50`, deviceID)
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
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read Wi-Fi secret changes")
		return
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
	values := map[string]string{}
	for _, option := range options {
		values[option] = string(newPass)
	}
	outcome, detail := runStagedApply(stagedApplySpec{
		Target: target, Session: session,
		Grants:  [][]string{{"wireless", "read"}, {"wireless", "write"}},
		Touched: []string{"wireless"},
		Stage: func(rpcID string) string {
			if res := session.runWrite(opUCISet, map[string]any{"ubus_rpc_session": rpcID, "config": "wireless", "section": section, "values": values}); res.Status != "ok" {
				return opUCISet.Label + " failed; nothing was applied"
			}
			return ""
		},
		// A fresh connection still sees the old running configuration: staged changes live
		// in the rpcd session. Recheck there before applying, so a LuCI write in the
		// meantime is not overwritten.
		BeforeApply: func() string {
			const recheckFailed = "could not recheck the network before applying; nothing was applied"
			preapply, err := openDeviceSession(ctx, target, changeStepTimeout)
			if err != nil {
				return recheckFailed
			}
			preCfg, preText, err := exportDeviceConfigText(preapply)
			preapply.Close()
			if err != nil {
				return recheckFailed
			}
			a.ingestLiveExport(ctx, ingestSourceRefresh, deviceID, "", false, preText)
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
				return "the network changed while preparing; nothing was applied"
			}
			return ""
		},
		Verify: func(verify *deviceSession, _ time.Time) string {
			res := verify.run(settingsExportOperation)
			if res.Status != "ok" {
				return "the device did not return a configuration export"
			}
			gotCfg, err := parseUCIExport(res.Output)
			if err != nil {
				return "the device did not return a configuration export"
			}
			gotSSID, gotOptions, gotValues, reason := wifiSecretOptions(gotCfg, section)
			if reason != "" || gotSSID != ssid || strings.Join(gotOptions, ",") != strings.Join(options, ",") {
				return "the network did not read back as expected"
			}
			for _, option := range options {
				if subtle.ConstantTimeCompare([]byte(gotValues[option]), newPass) != 1 {
					return "the new passphrase did not read back"
				}
			}
			return ""
		},
	})
	if outcome != "applied" {
		a.finishWifiSecret(ctx, changeID, outcome, detail)
		return
	}
	if _, fail := a.captureSnapshot(ctx, deviceID, userID, true); fail != nil {
		detail += "; the follow-up snapshot failed, so the next snapshot will show this change as drift"
	}
	a.finishWifiSecret(ctx, changeID, "applied", detail)
}

// General sealed secret path (settings L5): extends wifi_secret_changes to any allow-listed
// UCI secret option across wireless, network, ddns, uhttpd and snmpd while keeping the Wi-Fi
// passphrase flow and existing rows untouched. Plaintext secrets stay sealed at rest, never
// appear in responses/audit/logs, and ciphertexts are wiped on every end state.

type secretChangeView struct {
	ID        int64      `json:"id"`
	DeviceID  string     `json:"device_id"`
	Config    string     `json:"config"`
	Section   string     `json:"section"`
	Option    string     `json:"option"`
	Digest    string     `json:"secret_digest"`
	Status    string     `json:"status"`
	Detail    string     `json:"detail"`
	CreatedAt time.Time  `json:"created_at"`
	Finished  *time.Time `json:"finished_at,omitempty"`
}

type secretChangePreviewRequest struct {
	Config  string `json:"config"`
	Section string `json:"section"`
	Option  string `json:"option"`
	Value   string `json:"value"`
}

type secretChangeApplyRequest struct {
	AcknowledgeDisconnect bool   `json:"acknowledge_disconnect"`
	ConfirmName           string `json:"confirm_name"`
	AdminPassword         string `json:"admin_password"` // keys only: see secretOptionNeedsPassword
}

func secretChangeAAD(cfgName, side, deviceID string, id int64) string {
	return "openmanage:secret-change:" + cfgName + ":" + side + ":" + strconv.FormatInt(id, 10) + ":" + deviceID
}

func secretDigest(key []byte, val string) string {
	return keyedDigest(key, "openmanage:secret-change-digest:v1", val)
}

func validSecretValue(cfgName, option, val string) bool {
	if cfgName == "wireless" && (option == "key" || option == "sae_password") {
		return validWifiPassphrase(val)
	}
	if val == "" || len(val) > 512 {
		return false
	}
	for i := 0; i < len(val); i++ {
		if val[i] < 0x20 || val[i] > 0x7e {
			return false
		}
	}
	return true
}

// secretOptionNeedsPassword is true for TLS, roaming and VPN keys: the signed-in user's own
// password is checked again before one of them is replaced (settings-full L5).
func secretOptionNeedsPassword(cfgName, option string) bool {
	switch option {
	case "r0kh", "r1kh", "private_key", "preshared_key":
		return true
	}
	return cfgName == "uhttpd" && option == "key"
}

// secretOptionIsList is true for options UCI stores as lists; they are written back as a
// one-entry list, and a live list with several entries is refused rather than flattened.
func secretOptionIsList(option string) bool { return option == "r0kh" || option == "r1kh" }

func secretOptionRequiresDisconnect(cfgName string) bool {
	return cfgName == "wireless" || cfgName == "network"
}

// secretOptionPolicy validates one {config, section, option} tuple against live UCI and
// returns its current value, whether applying it can disconnect clients, or a plain reason
// why the option is refused. RADIUS secrets are always refused while RADIUS stays off.
func secretOptionPolicy(cfg uciConfig, cfgName, section, option string) (current string, disconnect bool, reason string) {
	if !uciSectionPattern.MatchString(section) || strings.HasPrefix(section, "@") {
		return "", false, "invalid section name"
	}
	path := cfgName + "." + section
	secType := cfg[path]
	switch option {
	case "auth_secret", "acct_secret":
		return "", false, "RADIUS secrets are disabled and cannot be edited here"
	}
	switch cfgName {
	case "wireless":
		if secType != "wifi-iface" {
			return "", false, "the section is not a Wi-Fi interface"
		}
		switch option {
		case "key", "sae_password":
			if cfg[path+".wpa_psk_file"] != "" {
				return "", false, "this network uses a key file; manage its keys through the guest pass flow"
			}
			return cfg[path+"."+option], true, ""
		case "r0kh", "r1kh":
			if strings.Contains(cfg[path+"."+option], "\n") {
				return "", false, "this list has several entries; edit it in LuCI so none is lost"
			}
			return cfg[path+"."+option], true, ""
		default:
			return "", false, "unsupported wireless secret option"
		}
	case "network":
		switch option {
		case "password":
			if secType != "interface" || cfg[path+".proto"] != "pppoe" {
				return "", false, "network password is only supported for PPPoE interfaces"
			}
			return cfg[path+".password"], true, ""
		case "private_key":
			if secType != "interface" || cfg[path+".proto"] != "wireguard" {
				return "", false, "private_key is only supported on a WireGuard interface"
			}
			return cfg[path+".private_key"], true, ""
		case "preshared_key":
			if !strings.HasPrefix(secType, "wireguard_") {
				return "", false, "preshared_key is only supported on a WireGuard peer section"
			}
			return cfg[path+".preshared_key"], true, ""
		default:
			return "", false, "unsupported network secret option"
		}
	case "ddns":
		if secType != "service" || option != "password" {
			return "", false, "only service password is supported in ddns"
		}
		return cfg[path+".password"], false, ""
	case "uhttpd":
		if secType != "uhttpd" || option != "key" {
			return "", false, "only certificate key is supported in uhttpd"
		}
		return cfg[path+".key"], false, ""
	case "snmpd":
		if secType == "" || option != "community" {
			return "", false, "only community is supported in existing snmpd sections"
		}
		return cfg[path+".community"], false, ""
	default:
		return "", false, "config is not allow-listed for secret changes"
	}
}

func (a *app) previewSecretChange(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_secret_change") {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in secretChangePreviewRequest
	if err := decodeJSONBody(w, r, 16*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid secret change request")
		return
	}
	a.createSecretPreview(w, r, deviceID, in, nil)
}

// createSecretPreview seals one secret change for preview and writes the response. extra is
// merged into the response (the WireGuard key route adds the public key). The value is never
// returned.
func (a *app) createSecretPreview(w http.ResponseWriter, r *http.Request, deviceID string, in secretChangePreviewRequest, extra map[string]any) {
	in.Config = strings.TrimSpace(in.Config)
	in.Section = strings.TrimSpace(in.Section)
	in.Option = strings.TrimSpace(in.Option)
	if !validSecretValue(in.Config, in.Option, in.Value) {
		writeError(w, http.StatusBadRequest, "invalid secret value")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "secret changes are disabled: server encryption key is not configured")
		return
	}
	ctx := r.Context()
	cfg, status, msg := a.readWifiConfig(ctx, deviceID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	oldVal, disconnect, reason := secretOptionPolicy(cfg, in.Config, in.Section, in.Option)
	if reason != "" {
		writeError(w, http.StatusBadRequest, reason)
		return
	}
	if oldVal != "" && subtle.ConstantTimeCompare([]byte(oldVal), []byte(in.Value)) == 1 {
		writeError(w, http.StatusBadRequest, "the new secret is the same as the current one")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	digest := secretDigest(key, in.Value)
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not prepare the change")
		return
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `UPDATE wifi_secret_changes SET status='expired',finished_at=NOW(),new_ciphertext=NULL,old_ciphertext=NULL
		WHERE device_id=$1 AND option_name <> '' AND status='previewed'`, deviceID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not prepare the change")
		return
	}
	var id int64
	var created time.Time
	if err = tx.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,config,section,ssid,options,option_name,secret_digest,generated,status,created_by)
		VALUES($1,$2,$3,'',$4,$5,$6,false,'previewed',$7) RETURNING id,created_at`,
		deviceID, in.Config, in.Section, []string{in.Option}, in.Option, digest, user.ID).Scan(&id, &created); err != nil {
		writeError(w, http.StatusInternalServerError, "could not prepare the change")
		return
	}
	newCT, err := sealSecret(key, []byte(in.Value), secretChangeAAD(in.Config, "new", deviceID, id))
	if err == nil {
		oldCT, oerr := sealSecret(key, []byte(oldVal), secretChangeAAD(in.Config, "old", deviceID, id))
		if oerr == nil {
			_, err = tx.Exec(ctx, `UPDATE wifi_secret_changes SET new_ciphertext=$2,old_ciphertext=$3 WHERE id=$1`, id, newCT, oldCT)
		} else {
			err = oerr
		}
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "device.secret_change.preview", "device", deviceID,
			map[string]any{"change_id": id, "config": in.Config, "section": in.Section, "option": in.Option, "secret_digest": digest})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not prepare the change")
		return
	}
	resp := map[string]any{
		"change": secretChangeView{
			ID:        id,
			DeviceID:  deviceID,
			Config:    in.Config,
			Section:   in.Section,
			Option:    in.Option,
			Digest:    digest,
			Status:    "previewed",
			CreatedAt: created,
		},
		"acknowledge_disconnect_required": disconnect,
	}
	for k, v := range extra {
		resp[k] = v
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (a *app) applySecretChange(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_secret_change") {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	deviceID := strings.ToLower(r.PathValue("id"))
	changeID, err := strconv.ParseInt(r.PathValue("change"), 10, 64)
	if !validUUID(deviceID) || err != nil || changeID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid secret change")
		return
	}
	var in secretChangeApplyRequest
	if err := decodeJSONBody(w, r, 8*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid secret change request")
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
	var deviceName string
	if err = tx.QueryRow(ctx, `SELECT name FROM devices WHERE id=$1 FOR NO KEY UPDATE`, deviceID).Scan(&deviceName); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "device not found")
		} else {
			writeError(w, http.StatusInternalServerError, "could not start the change")
		}
		return
	}
	if _, err = tx.Exec(ctx, `UPDATE wifi_secret_changes SET status='failed', finished_at=NOW(),
		detail='did not finish within 5 minutes; check the device', new_ciphertext=NULL, old_ciphertext=NULL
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
	busy, err := deviceBusy(ctx, tx, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	if busy != "" {
		writeError(w, http.StatusConflict, busy)
		return
	}
	var status, cfgName, optionName string
	if err = tx.QueryRow(ctx, `SELECT status, config, option_name FROM wifi_secret_changes
		WHERE id=$1 AND device_id=$2 AND option_name <> '' AND created_at >= NOW() - ($3 * INTERVAL '1 second') FOR UPDATE`,
		changeID, deviceID, int(changePreviewTTL.Seconds())).Scan(&status, &cfgName, &optionName); err != nil {
		if err == pgx.ErrNoRows {
			writeError(w, http.StatusNotFound, "secret change not found or expired; preview again")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	if status != "previewed" {
		writeError(w, http.StatusConflict, "this secret change has already been "+status)
		return
	}
	if in.ConfirmName != deviceName {
		writeError(w, http.StatusBadRequest, "type the device name exactly to confirm the secret change")
		return
	}
	if secretOptionNeedsPassword(cfgName, optionName) &&
		!a.verifyUserPassword(w, r, user.ID, in.AdminPassword, "your password is incorrect") {
		return
	}
	if secretOptionRequiresDisconnect(cfgName) && !in.AcknowledgeDisconnect {
		writeError(w, http.StatusBadRequest, "tick the confirmation: changing this secret may disconnect clients")
		return
	}
	ct, err := tx.Exec(ctx, `UPDATE wifi_secret_changes SET status='applying', applied_at=NOW()
		WHERE id=$1 AND device_id=$2 AND option_name <> '' AND status='previewed'`, changeID, deviceID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "another secret change is in progress on this device")
		} else {
			writeError(w, http.StatusInternalServerError, "could not start the change")
		}
		return
	}
	if ct.RowsAffected() == 0 {
		writeError(w, http.StatusConflict, "this preview was already used or expired; preview again")
		return
	}
	if err = insertAuditEvent(ctx, tx, user.ID, "device.secret_change.apply", "device", deviceID,
		map[string]any{"change_id": changeID, "config": cfgName}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	go a.runSecretChange(changeID, user.ID)
	writeJSON(w, http.StatusAccepted, map[string]any{"id": changeID, "status": "applying"})
}

func (a *app) listSecretChanges(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_secret_changes") {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id,device_id::text,config,section,option_name,secret_digest,status,detail,created_at,finished_at
		FROM wifi_secret_changes WHERE device_id=$1 AND option_name <> '' ORDER BY created_at DESC, id DESC LIMIT 50`, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load secret changes")
		return
	}
	defer rows.Close()
	out := []secretChangeView{}
	for rows.Next() {
		var c secretChangeView
		if err := rows.Scan(&c.ID, &c.DeviceID, &c.Config, &c.Section, &c.Option, &c.Digest, &c.Status, &c.Detail, &c.CreatedAt, &c.Finished); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load secret changes")
			return
		}
		out = append(out, c)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read secret changes")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *app) finishSecretChange(ctx context.Context, id int64, status, detail string) {
	sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var deviceID, cfgName, section, option, digest string
	var userID *string
	if err := a.db.QueryRow(sctx, `SELECT device_id::text, config, section, option_name, secret_digest, created_by::text
		FROM wifi_secret_changes WHERE id=$1`, id).Scan(&deviceID, &cfgName, &section, &option, &digest, &userID); err != nil {
		return
	}
	if _, err := a.db.Exec(sctx, `UPDATE wifi_secret_changes SET status=$2,detail=$3,finished_at=NOW(),new_ciphertext=NULL,old_ciphertext=NULL
		WHERE id=$1`, id, status, detail); err != nil {
		return
	}
	tx, err := a.db.Begin(sctx)
	if err == nil {
		defer tx.Rollback(sctx)
		uid := ""
		if userID != nil {
			uid = *userID
		}
		_ = insertAuditEvent(sctx, tx, uid, "device.secret_change."+status, "device", deviceID,
			map[string]any{"change_id": id, "config": cfgName, "section": section, "option": option, "secret_digest": digest, "detail": detail})
		_ = tx.Commit(sctx)
	}
}

func (a *app) runSecretChange(changeID int64, userID string) {
	ctx := context.Background()
	var deviceID, cfgName, section, option string
	var newCT, oldCT []byte
	if err := a.db.QueryRow(ctx, `SELECT device_id::text,config,section,option_name,new_ciphertext,old_ciphertext
		FROM wifi_secret_changes WHERE id=$1`, changeID).Scan(&deviceID, &cfgName, &section, &option, &newCT, &oldCT); err != nil {
		a.finishSecretChange(ctx, changeID, "failed", "secret change not found")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		a.finishSecretChange(ctx, changeID, "failed", "server encryption key is not available")
		return
	}
	newVal, err := openSecret(key, newCT, secretChangeAAD(cfgName, "new", deviceID, changeID))
	if err != nil {
		a.finishSecretChange(ctx, changeID, "failed", "could not unseal the new secret")
		return
	}
	oldVal, err := openSecret(key, oldCT, secretChangeAAD(cfgName, "old", deviceID, changeID))
	if err != nil {
		a.finishSecretChange(ctx, changeID, "failed", "could not verify the previous secret")
		return
	}
	cfg, _, msg := a.readWifiConfig(ctx, deviceID)
	if msg != "" {
		a.finishSecretChange(ctx, changeID, "failed", msg)
		return
	}
	liveVal, _, reason := secretOptionPolicy(cfg, cfgName, section, option)
	if reason != "" {
		a.finishSecretChange(ctx, changeID, "failed", reason)
		return
	}
	if subtle.ConstantTimeCompare([]byte(liveVal), oldVal) != 1 {
		a.finishSecretChange(ctx, changeID, "failed", "the secret on the device changed since this change was previewed; preview again")
		return
	}
	if _, fail := a.captureSnapshot(ctx, deviceID, userID, false); fail != nil {
		a.finishSecretChange(ctx, changeID, "failed", "could not save the before-change backup")
		return
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		a.finishSecretChange(ctx, changeID, "failed", "could not reach the device")
		return
	}
	session, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		a.finishSecretChange(ctx, changeID, "failed", "could not open SSH connection to the device")
		return
	}
	defer session.Close()

	values := map[string]any{option: string(newVal)}
	if secretOptionIsList(option) {
		values[option] = []string{string(newVal)}
	}
	outcome, detail := runStagedApply(stagedApplySpec{
		Target:  target,
		Session: session,
		Grants:  [][]string{{cfgName, "read"}, {cfgName, "write"}},
		Touched: []string{cfgName},
		// Staging is invisible to LuCI; recheck the live value just before the apply so a change made
		// meanwhile (including a second r0kh/r1kh entry) is not overwritten.
		BeforeApply: func() string {
			const recheckFailed = "could not recheck the device before applying; nothing was applied"
			pre, err := openDeviceSession(ctx, target, changeStepTimeout)
			if err != nil {
				return recheckFailed
			}
			preCfg, preText, err := exportDeviceConfigText(pre)
			pre.Close()
			if err != nil {
				return recheckFailed
			}
			a.ingestLiveExport(ctx, ingestSourceRefresh, deviceID, "", false, preText)
			cur, _, reason := secretOptionPolicy(preCfg, cfgName, section, option)
			if reason != "" || subtle.ConstantTimeCompare([]byte(cur), oldVal) != 1 {
				return "the device changed while preparing; nothing was applied"
			}
			return ""
		},
		Stage: func(rpcID string) string {
			if res := session.runWrite(opUCISet, map[string]any{"ubus_rpc_session": rpcID, "config": cfgName, "section": section, "values": values}); res.Status != "ok" {
				return opUCISet.Label + " failed; nothing was applied"
			}
			return ""
		},
		Verify: func(verify *deviceSession, _ time.Time) string {
			after, err := readInsideRollbackWindow(verify)
			if err != nil {
				return "configuration export failed after applying"
			}
			if subtle.ConstantTimeCompare([]byte(after[cfgName+"."+section+"."+option]), newVal) != 1 {
				return "the secret on the device did not match the previewed value"
			}
			return ""
		},
	})
	if outcome != "applied" {
		a.finishSecretChange(ctx, changeID, outcome, detail)
		return
	}
	if _, fail := a.captureSnapshot(ctx, deviceID, userID, true); fail != nil {
		detail += "; the follow-up snapshot failed, so the next snapshot will show this change as drift"
	}
	a.finishSecretChange(ctx, changeID, "applied", detail)
}

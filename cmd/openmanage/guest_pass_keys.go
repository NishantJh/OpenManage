package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Guest pass keys, step E3c (docs/guest-wifi.md section 3). A temporary WPA2 passphrase
// is added to an existing guest network's wpa_psk_file through the typed psk_file.update
// operation (E3a), with an expiry time, and removed by a background job. Nothing here runs unless
// OPENMANAGE_GUEST_PASS_KEYS is set: E3c stays behind a flag until the hostapd reload is
// confirmed on the lab device (design decision, 2026-11-05).
//
// A key is 16 characters from a 32-character unambiguous alphabet (no I, O, 0 or 1) and is
// sealed with the instance key so the QR can be shown again before expiry. It is never logged,
// audited or returned in a list.

const (
	guestPassMaxKeys     = 10
	guestPassMinLifetime = 10 * time.Minute
	guestPassMaxLifetime = 30 * 24 * time.Hour
	guestPassKeyLen      = 16
	guestPassAlphabet    = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	guestPassBodyLimit   = 1024
)

// guestPassKeysEnabled is enabled by default; set OPENMANAGE_GUEST_PASS_KEYS=0/false/no/off to disable.
func guestPassKeysEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("OPENMANAGE_GUEST_PASS_KEYS"))) {
	case "0", "false", "no", "off":
		return false
	}
	return true
}

// opGuestIfaceMap maps a UCI wifi-iface section to its running netdev name. Read-only and
// bounded; neighbouring SSIDs and client data are never decoded.
var opGuestIfaceMap = operation{
	Name: "guest_iface_map", Label: "Guest radio interfaces", Class: operationRead, Roles: rolesOperate,
	Timeout: 20 * time.Second, OutputLimit: 64 * 1024, Audit: auditBestEffort,
	command: `ubus call network.wireless status 2>/dev/null | head -c 65536`,
}

// opGuestHostapdCli succeeds when hostapd_cli (package hostapd-utils) is installed. Key
// reload needs it, so create checks before touching any file.
var opGuestHostapdCli = operation{
	Name: "guest_hostapd_cli", Label: "Check hostapd-utils", Class: operationRead, Roles: rolesOperate,
	Timeout: 10 * time.Second, OutputLimit: 1024, Audit: auditBestEffort,
	command: `command -v hostapd_cli >/dev/null 2>&1`,
}

const guestInstallHostapdUtils = "Install hostapd-utils on the router first (System > Software, or run: apk add hostapd-utils), then create the guest pass again. OpenManage needs it to load new keys."

func guestHostapdCLIPresent(session *deviceSession) bool {
	return session.run(opGuestHostapdCli).Status == "ok"
}

// Wi-Fi can take a while to come back after the restart that follows a key change, and the
// radio interface is missing from ubus until then. Tests shorten these.
var (
	guestIfaceAttempts = 12
	guestIfaceWait     = 5 * time.Second
)

func parseGuestIfaceMap(out string) map[string]string {
	var doc map[string]struct {
		Interfaces []struct {
			Section string `json:"section"`
			Ifname  string `json:"ifname"`
		} `json:"interfaces"`
	}
	if json.Unmarshal([]byte(out), &doc) != nil {
		return nil
	}
	m := map[string]string{}
	for _, radio := range doc {
		for _, i := range radio.Interfaces {
			if i.Section != "" && acIfaceName.MatchString(i.Ifname) {
				m[i.Section] = i.Ifname
			}
		}
	}
	return m
}

func newGuestKey() (string, error) {
	buf := make([]byte, guestPassKeyLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	for i := range buf {
		buf[i] = guestPassAlphabet[int(buf[i])%len(guestPassAlphabet)]
	}
	return string(buf), nil
}

func guestPassKeyAAD(id string) string { return "openmanage:guest-pass-key:v1:" + id }

func sealGuestPassKey(id, key string) ([]byte, error) {
	k, err := encryptionKey()
	if err != nil {
		return nil, err
	}
	return sealSecret(k, []byte(key), guestPassKeyAAD(id))
}

func openGuestPassKey(id string, ciphertext []byte) (string, error) {
	k, err := encryptionKey()
	if err != nil {
		return "", err
	}
	blob, err := openSecret(k, ciphertext, guestPassKeyAAD(id))
	if err != nil {
		return "", err
	}
	return string(blob), nil
}

func parseGuestLifetime(v string) (time.Duration, string) {
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil || d < guestPassMinLifetime || d > guestPassMaxLifetime {
		return 0, "lifetime must be between 10 minutes and 30 days"
	}
	return d, ""
}

func guestPassKeyStatus(expires time.Time, removedAt *time.Time, now time.Time) string {
	switch {
	case removedAt != nil:
		return "removed"
	case !expires.After(now):
		return "expired"
	}
	return "active"
}

type guestPassKeyJSON struct {
	ID        string     `json:"id"`
	DeviceID  string     `json:"device_id"`
	Section   string     `json:"section"`
	SSID      string     `json:"ssid"`
	Source    string     `json:"source"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RemovedAt *time.Time `json:"removed_at"`
}

// guestPassDepsFor builds the device-side effects. Tests replace app.guestPassDeps.
func (a *app) guestPassDepsFor(ctx context.Context, deviceID string) (pskDeps, string) {
	if a.guestPassDeps != nil {
		return a.guestPassDeps(ctx, deviceID)
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		_, msg := targetError(err)
		return pskDeps{}, msg
	}
	return pskDeps{
		open:     func() (*deviceSession, error) { return openDeviceSession(ctx, target, changeStepTimeout) },
		rollback: pskRollbackDefault,
	}, ""
}

func findGuestPassNetwork(nets []guestPassNetwork, section string) (guestPassNetwork, bool) {
	for _, n := range nets {
		if n.Section == section {
			return n, true
		}
	}
	return guestPassNetwork{}, false
}

// reloadGuestKeys asks hostapd to re-read one guest key file. It uses hostapd_cli
// reload_wpa_psk (hostapd-utils): only the guest key list changes, so the main SSID and
// connected guests keep their link. A full Wi-Fi restart is never used for guest keys.
func reloadGuestKeys(deps pskDeps, path, iface string) bool {
	session, err := deps.open()
	if err != nil {
		return false
	}
	defer session.Close()
	return session.execute(opPSKReload, pskInput(path, iface)).Status == "ok"
}

// guestPassTarget returns the key file path and hostapd interface for a guest network. The
// path comes from the validated snapshot; the interface from UCI ifname, else the live ubus map.
func guestPassTarget(cfg uciConfig, n guestPassNetwork, session *deviceSession) (path, iface, msg string) {
	path = n.File
	if path == "" {
		path = guestPassFile(n.Network)
	}
	iface = strings.TrimSpace(cfg["wireless."+n.Section+".ifname"])
	for try := 0; iface == "" && session != nil && try < guestIfaceAttempts; try++ {
		if try > 0 {
			time.Sleep(guestIfaceWait)
		}
		if res := session.run(opGuestIfaceMap); res.Status == "ok" {
			iface = parseGuestIfaceMap(res.Output)[n.Section]
		}
	}
	if !pskIfacePattern.MatchString(iface) {
		return "", "", "could not determine the guest radio interface; Wi-Fi may still be restarting, wait a minute and try again"
	}
	return path, iface, ""
}

// listGuestPassKeys serves GET /api/devices/{id}/guest-pass-keys. Keys are not included.
func (a *app) listGuestPassKeys(w http.ResponseWriter, r *http.Request) {
	if !guestPassKeysEnabled() {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if !require(w, r, "list_guest_pass_keys") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id::text, device_id::text, section, ssid, source, created_at, expires_at, removed_at
		FROM guest_pass_keys WHERE device_id=$1 ORDER BY created_at DESC, id DESC LIMIT 50`, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list guest passes")
		return
	}
	defer rows.Close()
	now := time.Now()
	out := []guestPassKeyJSON{}
	for rows.Next() {
		var k guestPassKeyJSON
		if err := rows.Scan(&k.ID, &k.DeviceID, &k.Section, &k.SSID, &k.Source, &k.CreatedAt, &k.ExpiresAt, &k.RemovedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read guest passes")
			return
		}
		k.Status = guestPassKeyStatus(k.ExpiresAt, k.RemovedAt, now)
		out = append(out, k)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read guest passes")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"keys": out, "max_lifetime": "720h"})
}

type guestPassCreateRequest struct {
	Section  string `json:"section"`
	Lifetime string `json:"lifetime"`
}

// guestPassCreated is the result shared by the UI handler and the bot command.
type guestPassCreated struct {
	ID        string
	DeviceID  string
	Section   string
	SSID      string
	Key       string
	ExpiresAt time.Time
	Reload    string
}

// guestLookupStatus maps a snapshot error to the status and fixed message used by the API.
func guestLookupStatus(err error) (int, string) {
	switch {
	case errors.Is(err, errGuestNoDevice):
		return http.StatusNotFound, "device not found"
	case errors.Is(err, errEncryptionKeyMissing):
		return http.StatusServiceUnavailable, "server encryption key is not configured"
	case errors.Is(err, errSnapshotDecrypt):
		return http.StatusInternalServerError, "a stored snapshot could not be decrypted; verify the configured encryption key"
	case errors.Is(err, errSnapshotParse):
		return http.StatusInternalServerError, "the stored snapshot could not be read"
	}
	return http.StatusInternalServerError, "could not load the stored configuration"
}

// createGuestPass is the E3c create path shared by the UI and the E3d bot. It validates the
// saved guest network, writes one temporary key through psk_file.update, restarts Wi-Fi,
// and audits the result. The key is never logged or audited.
func (a *app) createGuestPass(ctx context.Context, deviceID, section string, lifetime time.Duration, source, chatID, userID string) (guestPassCreated, int, string) {
	cfg, _, found, err := a.latestSnapshotConfig(ctx, deviceID)
	if err != nil {
		status, msg := guestLookupStatus(err)
		return guestPassCreated{}, status, msg
	}
	if !found {
		return guestPassCreated{}, http.StatusConflict, "no saved configuration for this device yet; capture a snapshot first"
	}
	n, ok := findGuestPassNetwork(guestPassNetworks(cfg, deviceID, a.guestLabelsFor(ctx, deviceID)), section)
	if !ok {
		return guestPassCreated{}, http.StatusNotFound, "guest network not found"
	}
	if !n.Available || !n.Enabled {
		reason := n.Reason
		if reason == "" {
			reason = "the guest network must already use WPA2-PSK with protected management frames off and a key file; apply the previewed change first"
		}
		return guestPassCreated{}, http.StatusConflict, reason
	}
	var live int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM guest_pass_keys WHERE device_id=$1 AND removed_at IS NULL AND expires_at > NOW()`, deviceID).Scan(&live); err != nil {
		return guestPassCreated{}, http.StatusInternalServerError, "could not count guest passes"
	}
	if live >= guestPassMaxKeys {
		return guestPassCreated{}, http.StatusConflict, "this device already has 10 live guest passes; remove one first"
	}
	unlock := a.guestPassLocks.lock(deviceID)
	defer unlock()
	deps, msg := a.guestPassDepsFor(ctx, deviceID)
	if msg != "" {
		return guestPassCreated{}, http.StatusBadGateway, msg
	}
	session, err := deps.open()
	if err != nil {
		return guestPassCreated{}, http.StatusBadGateway, "could not connect to the device"
	}
	if !guestHostapdCLIPresent(session) {
		session.Close()
		return guestPassCreated{}, http.StatusConflict, guestInstallHostapdUtils
	}
	path, iface, msg := guestPassTarget(cfg, n, session)
	var current []byte
	if msg == "" {
		if err := keepPSKFile(session, path); err != nil {
			msg = "could not add the guest key file to the sysupgrade keep list"
		} else {
			current, err = readPSKFile(session, path)
			if err != nil {
				msg = "could not read the guest key file"
			}
		}
	}
	session.Close()
	if msg != "" {
		return guestPassCreated{}, http.StatusBadGateway, msg
	}
	entries, err := parsePSKFile(current)
	if err != nil {
		return guestPassCreated{}, http.StatusConflict, "the guest key file contains lines OpenManage cannot preserve; edit it on the device first"
	}
	if len(entries) >= pskMaxEntries {
		return guestPassCreated{}, http.StatusConflict, "the guest key file is full"
	}
	key, err := newGuestKey()
	if err != nil {
		return guestPassCreated{}, http.StatusInternalServerError, "could not create the guest pass"
	}
	var id string
	if err := a.db.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
		return guestPassCreated{}, http.StatusInternalServerError, "could not create the guest pass"
	}
	ciphertext, err := sealGuestPassKey(id, key)
	if err != nil {
		if errors.Is(err, errEncryptionKeyMissing) || errors.Is(err, errEncryptionKeyInvalid) {
			return guestPassCreated{}, http.StatusServiceUnavailable, "server encryption key is not configured"
		}
		return guestPassCreated{}, http.StatusInternalServerError, "could not protect the guest pass"
	}
	var chatHash []byte
	if strings.TrimSpace(chatID) != "" {
		encKey, err := encryptionKey()
		if err != nil {
			if errors.Is(err, errEncryptionKeyMissing) || errors.Is(err, errEncryptionKeyInvalid) {
				return guestPassCreated{}, http.StatusServiceUnavailable, "server encryption key is not configured"
			}
			return guestPassCreated{}, http.StatusInternalServerError, "could not protect the guest pass"
		}
		chatHash = guestPassChatIDHash(encKey, chatID)
	}
	expires := time.Now().Add(lifetime).UTC()
	if _, err := a.db.Exec(ctx, `INSERT INTO guest_pass_keys(id,device_id,section,network,ssid,path,iface,key_ciphertext,created_by,source,chat_id,chat_id_hash,expires_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,'')::uuid,$10,'',$11,$12)`,
		id, deviceID, n.Section, n.Network, n.SSID, path, iface, ciphertext, userID, source, chatHash, expires); err != nil {
		return guestPassCreated{}, http.StatusInternalServerError, "could not save the guest pass"
	}
	entries = append(entries, pskEntry{Key: key, MAC: "00:00:00:00:00:00", Expires: expires})
	res := updatePSKFile(deps, pskUpdate{Path: path, Iface: iface, ExpectedHash: pskHash(current), Entries: entries})
	if res.Status != pskApplied {
		// Nothing is left on the device for a refusal or a rollback; an unverified change is
		// restored by the device-side timer. Drop the row so list/expiry never see it.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_, _ = a.db.Exec(cleanup, `DELETE FROM guest_pass_keys WHERE id=$1`, id)
		cancel()
		return guestPassCreated{}, http.StatusBadGateway, "the device did not keep the guest pass: " + res.Detail
	}
	// updatePSKFile already reloaded hostapd and read the file back; no Wi-Fi restart.
	reloadStatus := "ok"
	details := map[string]any{
		"section": n.Section, "ssid": n.SSID, "lifetime_seconds": int(lifetime.Seconds()), "source": source}
	if chatID != "" {
		details["chat_id"] = maskChatID(chatID)
	}
	tx, err := a.db.Begin(ctx)
	if err == nil {
		defer tx.Rollback(ctx)
		err = insertAuditEvent(ctx, tx, userID, "guest_pass.create", "device", deviceID, details)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		log.Printf("guest pass: could not record the audit event for %s", id)
	}
	return guestPassCreated{ID: id, DeviceID: deviceID, Section: n.Section, SSID: n.SSID,
		Key: key, ExpiresAt: expires, Reload: reloadStatus}, 0, ""
}

// createGuestPassKey serves POST /api/devices/{id}/guest-pass-keys.
func (a *app) createGuestPassKey(w http.ResponseWriter, r *http.Request) {
	if !guestPassKeysEnabled() {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if !require(w, r, "create_guest_pass_key") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in guestPassCreateRequest
	if err := decodeJSONBody(w, r, guestPassBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	lifetime, msg := parseGuestLifetime(in.Lifetime)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	created, status, msg := a.createGuestPass(r.Context(), deviceID, strings.ToLower(in.Section), lifetime, "ui", "", user.ID)
	if msg != "" {
		writeError(w, status, msg)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{"id": created.ID, "device_id": created.DeviceID,
		"section": created.Section, "ssid": created.SSID, "key": created.Key,
		"expires_at": created.ExpiresAt, "reload": created.Reload})
}

// getGuestPassKey serves GET /api/devices/{id}/guest-pass-keys/{key}: the QR can be shown again
// until the key is removed or expires.
func (a *app) getGuestPassKey(w http.ResponseWriter, r *http.Request) {
	if !guestPassKeysEnabled() {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if !require(w, r, "get_guest_pass_key") {
		return
	}
	deviceID, keyID := strings.ToLower(r.PathValue("id")), strings.ToLower(r.PathValue("key"))
	if !validUUID(deviceID) || !validUUID(keyID) {
		writeError(w, http.StatusBadRequest, "invalid ID")
		return
	}
	var ssid, section string
	var ciphertext []byte
	var expires time.Time
	var removed *time.Time
	err := a.db.QueryRow(r.Context(), `SELECT ssid, section, key_ciphertext, expires_at, removed_at FROM guest_pass_keys
		WHERE id=$1 AND device_id=$2`, keyID, deviceID).Scan(&ssid, &section, &ciphertext, &expires, &removed)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "guest pass not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the guest pass")
		return
	}
	if guestPassKeyStatus(expires, removed, time.Now()) != "active" {
		writeError(w, http.StatusGone, "this guest pass is no longer active")
		return
	}
	key, err := openGuestPassKey(keyID, ciphertext)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not open the guest pass")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"id": keyID, "device_id": deviceID, "section": section, "ssid": ssid,
		"key": key, "expires_at": expires})
}

// removeGuestPassKey serves DELETE /api/devices/{id}/guest-pass-keys/{key}: remove it now.
func (a *app) removeGuestPassKey(w http.ResponseWriter, r *http.Request) {
	if !guestPassKeysEnabled() {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if !require(w, r, "remove_guest_pass_key") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	deviceID, keyID := strings.ToLower(r.PathValue("id")), strings.ToLower(r.PathValue("key"))
	if !validUUID(deviceID) || !validUUID(keyID) {
		writeError(w, http.StatusBadRequest, "invalid ID")
		return
	}
	ctx := r.Context()
	var ciphertext []byte
	var removed *time.Time
	err := a.db.QueryRow(ctx, `SELECT key_ciphertext, removed_at FROM guest_pass_keys WHERE id=$1 AND device_id=$2`, keyID, deviceID).
		Scan(&ciphertext, &removed)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "guest pass not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the guest pass")
		return
	}
	if removed != nil {
		writeError(w, http.StatusConflict, "this guest pass is already removed")
		return
	}
	key, err := openGuestPassKey(keyID, ciphertext)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not open the guest pass")
		return
	}
	unlock := a.guestPassLocks.lock(deviceID)
	defer unlock()
	status, detail := a.dropGuestKeys(ctx, deviceID, map[string]bool{key: true})
	if status != pskApplied {
		writeError(w, http.StatusBadGateway, "the device did not remove the guest pass: "+detail)
		return
	}
	tx, err := a.db.Begin(ctx)
	if err == nil {
		defer tx.Rollback(ctx)
		_, err = tx.Exec(ctx, `UPDATE guest_pass_keys SET removed_at=NOW() WHERE id=$1`, keyID)
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "guest_pass.remove", "device", deviceID, map[string]any{"key_id": keyID})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		log.Printf("guest pass: could not record the removal of %s", keyID)
	}
	w.WriteHeader(http.StatusNoContent)
}

// dropGuestKeys removes the given key values from every guest key file the device's rows know
// about. It is shared by the manual removal and the expiry job. Nothing is removed from memory
// unless the device write is applied; a partial failure is reported and retried.
func (a *app) dropGuestKeys(ctx context.Context, deviceID string, keys map[string]bool) (string, string) {
	deps, msg := a.guestPassDepsFor(ctx, deviceID)
	if msg != "" {
		return pskUnverified, msg
	}
	rows, err := a.db.Query(ctx, `SELECT DISTINCT path, iface FROM guest_pass_keys WHERE device_id=$1`, deviceID)
	if err != nil {
		return pskUnverified, "could not find the guest key file"
	}
	type file struct{ path, iface string }
	var files []file
	for rows.Next() {
		var f file
		if rows.Scan(&f.path, &f.iface) == nil {
			files = append(files, f)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		log.Printf("guest pass files: %v", err)
		return pskUnverified, "could not find the guest key file"
	}
	rows.Close()
	if len(files) == 0 {
		return pskUnverified, "could not find the guest key file"
	}
	for _, f := range files {
		session, err := deps.open()
		if err != nil {
			return pskUnverified, "could not connect to the device"
		}
		current, err := readPSKFile(session, f.path)
		session.Close()
		if err != nil {
			return pskUnverified, "could not read the guest key file"
		}
		entries, err := parsePSKFile(current)
		if err != nil {
			return pskRefused, "the guest key file contains lines OpenManage cannot preserve"
		}
		kept := entries[:0]
		for _, e := range entries {
			if !keys[e.Key] {
				kept = append(kept, e)
			}
		}
		if len(kept) == len(entries) {
			// Already absent from the file; hostapd may still hold it, so reload (no restart).
			if !reloadGuestKeys(deps, f.path, f.iface) {
				return pskUnverified, "the key file is clean but hostapd did not reload it; the key may still be accepted until the next reload"
			}
			continue
		}
		res := updatePSKFile(deps, pskUpdate{Path: f.path, Iface: f.iface, ExpectedHash: pskHash(current), Entries: kept})
		if res.Status != pskApplied {
			return res.Status, res.Detail
		}
	}
	return pskApplied, ""
}

// guestPassExpiryLoop removes due keys once a minute, and sweeps on start. It runs even when
// the E3c flag is off so keys written before the flag was turned off, or by the bot, still
// disappear. When the bot kill switch is on, every bot-created key is selected too.
func (a *app) guestPassExpiryLoop(ctx context.Context) {
	a.expireGuestPassKeys(ctx)
	if guestBotCreateUnlocked {
		a.expireBotGuestNetworks(ctx, false)
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.expireGuestPassKeys(ctx)
			if guestBotCreateUnlocked {
				a.expireBotGuestNetworks(ctx, false)
			}
		}
	}
}

func (a *app) expireGuestPassKeys(ctx context.Context) {
	where := "expires_at <= NOW()"
	var killed bool
	if err := a.db.QueryRow(ctx, `SELECT killed FROM guest_bot_settings WHERE id=TRUE`).Scan(&killed); err == nil && killed {
		where = "(expires_at <= NOW() OR source='bot')"
	}
	a.expireGuestPassKeysWhere(ctx, where, "")
}

// expireBotGuestKeys removes every live bot-created key now. It is called by the kill switch
// and is safe to run again: rows already removed are skipped.
func (a *app) expireBotGuestKeys(ctx context.Context) int {
	return a.expireGuestPassKeysWhere(ctx, "source='bot'", "kill_switch")
}

// expireGuestPassKeysWhere removes every due key selected by where, one device at a time. Each
// device is queried on its own, so a device that cannot be reached (and keeps its rows for the
// next pass) never fills a shared window and starves keys on reachable devices.
func (a *app) expireGuestPassKeysWhere(ctx context.Context, where, reason string) int {
	rows, err := a.db.Query(ctx, `SELECT DISTINCT device_id::text FROM guest_pass_keys
		WHERE removed_at IS NULL AND `+where+` ORDER BY 1`)
	if err != nil {
		return 0
	}
	var deviceIDs []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			deviceIDs = append(deviceIDs, id)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("guest pass expiry devices: %v", err)
	}
	rows.Close()
	removed := 0
	for _, deviceID := range deviceIDs {
		if ctx.Err() != nil {
			break
		}
		removed += a.expireDeviceGuestKeys(ctx, deviceID, where, reason)
	}
	return removed
}

// expireDeviceGuestKeys removes up to 40 due keys from one device.
func (a *app) expireDeviceGuestKeys(ctx context.Context, deviceID, where, reason string) int {
	rows, err := a.db.Query(ctx, `SELECT id::text, key_ciphertext
		FROM guest_pass_keys WHERE removed_at IS NULL AND device_id=$1 AND `+where+` ORDER BY expires_at LIMIT 40`, deviceID)
	if err != nil {
		return 0
	}
	byDevice := map[string]map[string][]string{} // device -> key value -> ids
	for rows.Next() {
		var id string
		var ciphertext []byte
		if err := rows.Scan(&id, &ciphertext); err != nil {
			continue
		}
		key, err := openGuestPassKey(id, ciphertext)
		if err != nil {
			// Logged once per key, not on every pass. The attention feed also lists keys
			// that stay past their expiry.
			if _, seen := a.guestKeyUndecryptable.LoadOrStore(id, true); !seen {
				log.Printf("guest pass expiry: key %s on device %s cannot be decrypted and stays on the device", id, deviceID)
			}
			continue
		}
		if byDevice[deviceID] == nil {
			byDevice[deviceID] = map[string][]string{}
		}
		byDevice[deviceID][key] = append(byDevice[deviceID][key], id)
	}
	if err := rows.Err(); err != nil {
		log.Printf("guest pass expiry rows: %v", err)
	}
	rows.Close()
	removed := 0
	for deviceID, byKey := range byDevice {
		if reason == "" && !guestExpiryDue(&a.guestExpiryBackoff, deviceID, time.Now()) {
			continue
		}
		unlock := a.guestPassLocks.lock(deviceID)
		keys := map[string]bool{}
		for k := range byKey {
			keys[k] = true
		}
		status, detail := a.dropGuestKeys(ctx, deviceID, keys)
		if status != pskApplied {
			log.Printf("guest pass expiry: device %s not updated (%s): %s", deviceID, status, detail)
			guestExpiryFailed(&a.guestExpiryBackoff, deviceID, time.Now())
			unlock()
			continue
		}
		a.guestExpiryBackoff.Delete(deviceID)
		for _, ids := range byKey {
			for _, id := range ids {
				tx, err := a.db.Begin(ctx)
				if err == nil {
					var tag pgconn.CommandTag
					tag, err = tx.Exec(ctx, `UPDATE guest_pass_keys SET removed_at=NOW() WHERE id=$1 AND removed_at IS NULL`, id)
					if err == nil && tag.RowsAffected() == 0 {
						_ = tx.Rollback(ctx)
						continue
					}
				}
				if err == nil {
					details := map[string]any{"key_id": id}
					if reason != "" {
						details["reason"] = reason
					}
					err = insertAuditEvent(ctx, tx, "", "guest_pass.expire", "device", deviceID, details)
				}
				if err == nil {
					err = tx.Commit(ctx)
				}
				if err != nil {
					if tx != nil {
						_ = tx.Rollback(ctx)
					}
					log.Printf("guest pass expiry: could not mark %s removed", id)
					continue
				}
				removed++
			}
		}
		unlock()
	}
	return removed
}

// guestPassChatIDHash computes a domain-separated keyed HMAC-SHA256 of a bot chat ID,
// matching the wifi_clients.client_key pattern so chat IDs are never stored in clear.
func guestPassChatIDHash(key []byte, chatID string) []byte {
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return nil
	}
	sub := hmac.New(sha256.New, key)
	sub.Write([]byte("openmanage:guest-pass-chat-id:v1"))
	m := hmac.New(sha256.New, sub.Sum(nil))
	m.Write([]byte(chatID))
	return m.Sum(nil)
}

// backfillGuestPassChatIDHashes idempotently migrates legacy non-empty guest_pass_keys.chat_id
// values to chat_id_hash and clears the legacy column to ”.
func backfillGuestPassChatIDHashes(ctx context.Context, db *pgxpool.Pool) error {
	if db == nil {
		return nil
	}
	rows, err := db.Query(ctx, `SELECT id::text, chat_id FROM guest_pass_keys WHERE chat_id <> ''`)
	if err != nil {
		return err
	}
	type legacyRow struct {
		id     string
		chatID string
	}
	var todo []legacyRow
	for rows.Next() {
		var r legacyRow
		if err := rows.Scan(&r.id, &r.chatID); err != nil {
			rows.Close()
			return err
		}
		todo = append(todo, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(todo) == 0 {
		return nil
	}
	key, err := encryptionKey()
	if err != nil {
		log.Printf("guest pass chat_id backfill skipped: %v", err)
		return nil
	}
	for _, r := range todo {
		hash := guestPassChatIDHash(key, r.chatID)
		if _, err := db.Exec(ctx,
			`UPDATE guest_pass_keys SET chat_id_hash = COALESCE(chat_id_hash, $2), chat_id = '' WHERE id=$1`,
			r.id, hash); err != nil {
			return err
		}
	}
	return nil
}

// Failed expiry is not retried every minute (AGENTS: a failed automatic change is not
// retried). One retry after guestExpiryRetryAfter, then the keys stay listed as past expiry
// (attention feed) until the admin removes them or the app restarts.
const guestExpiryRetryAfter = 30 * time.Minute

type guestExpiryState struct {
	fails int
	next  time.Time
}

func guestExpiryDue(m *sync.Map, deviceID string, now time.Time) bool {
	v, ok := m.Load(deviceID)
	if !ok {
		return true
	}
	st := v.(guestExpiryState)
	return st.fails < 2 && !now.Before(st.next)
}

func guestExpiryFailed(m *sync.Map, deviceID string, now time.Time) {
	st := guestExpiryState{}
	if v, ok := m.Load(deviceID); ok {
		st = v.(guestExpiryState)
	}
	st.fails++
	st.next = now.Add(guestExpiryRetryAfter)
	m.Store(deviceID, st)
}

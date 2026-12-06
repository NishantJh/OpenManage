package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// E4: the Telegram bot creates a guest network (docs/guest-wifi.md). The command is
// create-only, per-device opt-in (off by default), capped at two live networks per
// device, and expires after 4 hours unused or 24 hours at most. It uses the existing
// shared guest network path (E5): the passphrase is sealed in shared_wifi_secrets and
// never reaches a run row, the audit log or a log line. A separate guest zone needs the
// VLAN guest wizard, which is read-only; the reply says so plainly.

const (
	guestBotCreateMaxPerDevice = 2
	guestBotCreateUnused       = 4 * time.Hour
	guestBotCreateMaxLife      = 24 * time.Hour
	guestBotCreateDefaultSSID  = "Guest"
	guestBotCreateSweepLimit   = 20
)

// parseGuestBotCreateCommand accepts /guestnetwork and /guestnet, with an optional
// @BotName suffix. Anything else is not this command.
func parseGuestBotCreateCommand(text string) ([]string, bool) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return nil, false
	}
	cmd := fields[0]
	if i := strings.IndexByte(cmd, '@'); i >= 0 {
		cmd = cmd[:i]
	}
	switch strings.ToLower(cmd) {
	case "/guestnetwork", "/guestnet":
		return fields[1:], true
	}
	return nil, false
}

type guestBotDevice struct {
	ID   string
	Name string
	Role string
}

// guestBotOptedInDevices lists the devices an administrator allowed the bot to create a
// guest network on. The router is preferred so the network is reachable from the LAN.
func (a *app) guestBotOptedInDevices(ctx context.Context) ([]guestBotDevice, error) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, d.role FROM devices d
		JOIN guest_bot_device_settings s ON s.device_id=d.id
		WHERE s.allow_create ORDER BY (d.role='router') DESC, d.name, d.id LIMIT 2`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []guestBotDevice
	for rows.Next() {
		var d guestBotDevice
		if err := rows.Scan(&d.ID, &d.Name, &d.Role); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (a *app) guestBotLiveNetworks(ctx context.Context, deviceID string) (int, error) {
	var n int
	err := a.db.QueryRow(ctx, `SELECT count(*) FROM guest_bot_networks WHERE device_id=$1 AND removed_at IS NULL`, deviceID).Scan(&n)
	return n, err
}

// guestBotPickSSID keeps a requested name, or finds a free default name on the device.
func guestBotPickSSID(devices []guestDeviceInput, requested string) (string, string) {
	if requested != "" {
		return requested, ""
	}
	for i := 0; i < 5; i++ {
		name := guestBotCreateDefaultSSID
		if i > 0 {
			name += strconv.Itoa(i + 1)
		}
		entries := planGuestNetwork(devices, name)
		if len(entries) > 0 && entries[0].Status == "ready" {
			return name, ""
		}
	}
	return "", "no free guest network name was found on this device"
}

// runGuestBotCreate performs one create command and returns the audit result plus the
// lifetime in seconds. The passphrase is generated here, sealed by the E5 preview, and
// sent only in the QR (and as text when the destination opted in).
func (a *app) runGuestBotCreate(ctx context.Context, destinationID, token string, chatID int64, role string, keyText bool, client *http.Client, args []string) (string, int) {
	reply := func(text string) {
		_ = sendTelegramMessage(ctx, client, telegramAPIBase, token, chatID, text)
	}
	if role != "qr_and_create" {
		reply("This chat can ask for the guest Wi-Fi QR, but not create a guest network.")
		return "rejected", 0
	}
	var killed bool
	if err := a.db.QueryRow(ctx, `SELECT killed FROM guest_bot_settings WHERE id=TRUE`).Scan(&killed); err != nil || killed {
		reply("The guest bot is turned off on this server.")
		return "unavailable", 0
	}
	devices, err := a.guestBotOptedInDevices(ctx)
	if err != nil {
		reply("Could not read the guest network settings. Try again later.")
		return "error", 0
	}
	if len(devices) == 0 {
		reply("No device allows the bot to create a guest network. Turn it on in Chat destinations first.")
		return "rejected", 0
	}
	device := devices[0]
	live, err := a.guestBotLiveNetworks(ctx, device.ID)
	if err != nil {
		reply("Could not read the guest network settings. Try again later.")
		return "error", 0
	}
	if live >= guestBotCreateMaxPerDevice {
		reply("This device already has two bot-created guest networks. Remove one first.")
		return "rejected", 0
	}
	if _, _, code := a.guestNetworkInEffect(ctx); code != 0 {
		reply("A shared guest network already exists. Remove it first.")
		return "rejected", 0
	}
	requested := strings.TrimSpace(strings.Join(args, " "))
	if requested != "" {
		if msg := validateGuestSSID(requested); msg != "" {
			reply(msg)
			return "rejected", 0
		}
	}
	inputs, missing := a.guestDeviceInputs(ctx, []string{device.ID})
	if missing != "" {
		reply("That device is no longer enrolled.")
		return "rejected", 0
	}
	ssid, msg := guestBotPickSSID(inputs, requested)
	if msg != "" {
		reply(msg)
		return "rejected", 0
	}
	passphrase, err := generateWifiPassphrase()
	if err != nil {
		reply("Could not generate a guest password. Try again later.")
		return "error", 0
	}
	entries := planGuestNetwork(inputs, ssid)
	sortGuestDevices(entries)
	ready := 0
	for _, e := range entries {
		if e.Status == "ready" {
			ready++
		}
	}
	if ready == 0 {
		reply("This device cannot take a guest network right now.")
		return "rejected", 0
	}
	key, err := encryptionKey()
	if err != nil {
		reply("Guest Wi-Fi is turned off on this server.")
		return "unavailable", 0
	}
	run, err := a.storeGuestNetworkPreview(ctx, key, "", ssid, entries, passphrase)
	if err != nil {
		reply("Could not save the guest network. Try again later.")
		return "error", 0
	}
	applyCtx, cancel := detachedApplyContext(ctx)
	defer cancel()
	run, status, msg := a.claimGuestNetworkRun(applyCtx, run.ID, "")
	if status != 0 {
		reply(msg)
		return "failed", 0
	}
	pass, perr := a.guestNetworkSecret(applyCtx, run.ID)
	for i := range run.Entries {
		if run.Entries[i].Status != "ready" {
			continue
		}
		if perr != nil {
			run.Entries[i].Status, run.Entries[i].Detail = "failed", "the guest passphrase could not be read"
			break
		}
		outcome, detail := a.runGuestOnDevice(applyCtx, run.SSID, pass, &run.Entries[i], "")
		run.Entries[i].Detail = detail
		if outcome == "applied" {
			run.Entries[i].Status = "applied"
			continue
		}
		run.Entries[i].Status = "failed"
		break
	}
	run.Status, run.Detail = guestRunOutcome(run.Entries)
	if err := a.finishGuestNetworkRun(ctx, run, ""); err != nil {
		reply("The guest network finished as " + run.Status + " but could not be recorded.")
		return "failed", 0
	}
	a.invalidateNetworkState()
	if run.Status != "applied" && run.Status != "partial" {
		reply("The guest network could not be created: " + run.Detail)
		return "failed", 0
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO guest_bot_networks(run_id,device_id,ssid,expires_at,last_seen_at)
		VALUES($1,$2,$3,NOW()+$4::interval,NOW())`, run.ID, device.ID, run.SSID, guestBotCreateMaxLife.String()); err != nil {
		reply("The guest network is up, but its expiry could not be recorded. Remove it from the Wi-Fi page.")
		return "failed", int(guestBotCreateMaxLife / time.Second)
	}
	ap := guestAP{SSID: run.SSID, passphrase: pass, wifiType: "WPA", QRSupported: true}
	payload, err := guestWifiPayload(ap)
	if err != nil {
		reply("The guest network is up, but a QR code cannot be made for it.")
		return "sent", int(guestBotCreateMaxLife / time.Second)
	}
	img, err := guestQRPNG(payload)
	if err != nil {
		reply("The guest network is up, but the QR code could not be generated.")
		return "sent", int(guestBotCreateMaxLife / time.Second)
	}
	caption := "Guest Wi-Fi: " + run.SSID + " on " + device.Name + ". Works for up to 24 hours, or 4 hours after the last guest leaves."
	if keyText {
		caption += "\nPassword: " + pass
	}
	if err := sendToChat(ctx, client, chatKindTelegram, chatSecret{BotToken: token, ChatID: strconv.FormatInt(chatID, 10)}, caption, img); err != nil {
		return "failed", int(guestBotCreateMaxLife / time.Second)
	}
	return "sent", int(guestBotCreateMaxLife / time.Second)
}

// ifnamesForSSID returns the device's wireless interfaces whose last poll label is this
// SSID. It is used only to decide whether a bot-created network is still in use.
func (c *ifaceLabels) ifnamesForSSID(deviceID, ssid string) []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []string
	for ifname, label := range c.byDevice[deviceID] {
		if label == ssid || strings.HasPrefix(label, ssid+" · ") {
			out = append(out, ifname)
		}
	}
	return out
}

func (a *app) guestSSIDInUse(ctx context.Context, deviceID string, ifnames []string) bool {
	var used bool
	err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM wifi_client_state
		WHERE device_id=$1 AND connected AND interface = ANY($2))`, deviceID, ifnames).Scan(&used)
	return err == nil && used
}

// expireBotGuestNetworks removes bot-created networks that are past 24 hours, or past
// 4 hours with no connected guest. force removes every live one (the kill switch). A
// device that cannot be reached keeps its row for the next pass.
func (a *app) expireBotGuestNetworks(ctx context.Context, force bool) int {
	// The kill switch must hold on the per-minute loop too, not only on the request that
	// set it: a row left behind by a slow or unreachable device is removed on the next
	// pass. An unreadable setting keeps the normal expiry rules (fail closed).
	if !force {
		var killed bool
		if err := a.db.QueryRow(ctx, `SELECT killed FROM guest_bot_settings WHERE id=TRUE`).Scan(&killed); err == nil && killed {
			force = true
		}
	}
	rows, err := a.db.Query(ctx, `SELECT id, run_id, device_id::text, ssid, expires_at, last_seen_at
		FROM guest_bot_networks WHERE removed_at IS NULL ORDER BY id LIMIT `+strconv.Itoa(guestBotCreateSweepLimit))
	if err != nil {
		return 0
	}
	type row struct {
		id, runID         int64
		deviceID, ssid    string
		expires, lastSeen time.Time
	}
	var due []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.runID, &r.deviceID, &r.ssid, &r.expires, &r.lastSeen); err != nil {
			rows.Close()
			return 0
		}
		due = append(due, r)
	}
	rows.Close()
	if rows.Err() != nil {
		return 0
	}
	now := time.Now()
	removed := 0
	for _, r := range due {
		expire := force || !r.expires.After(now)
		if !expire && now.Sub(r.lastSeen) >= guestBotCreateUnused {
			ifnames := a.wifiLabels.ifnamesForSSID(r.deviceID, r.ssid)
			if len(ifnames) == 0 {
				// No poll has named the SSID yet; only the 24 hour maximum applies.
				continue
			}
			if a.guestSSIDInUse(ctx, r.deviceID, ifnames) {
				_, _ = a.db.Exec(ctx, `UPDATE guest_bot_networks SET last_seen_at=NOW() WHERE id=$1`, r.id)
				continue
			}
			expire = true
		}
		if !expire {
			continue
		}
		if a.removeBotGuestNetwork(ctx, r.id, r.runID) {
			removed++
		}
	}
	return removed
}

func (a *app) removeBotGuestNetwork(ctx context.Context, id, runID int64) bool {
	var run guestNetworkRun
	err := scanGuestNetworkRun(a.db.QueryRow(ctx, `SELECT `+guestNetworkRunColumns+` FROM guest_network_runs WHERE id=$1`, runID), &run)
	if errors.Is(err, pgx.ErrNoRows) {
		_, _ = a.db.Exec(ctx, `UPDATE guest_bot_networks SET removed_at=NOW() WHERE id=$1`, id)
		return true
	}
	if err != nil {
		return false
	}
	if run.Status != "applied" && run.Status != "partial" {
		_, _ = a.db.Exec(ctx, `UPDATE guest_bot_networks SET removed_at=NOW() WHERE id=$1`, id)
		return true
	}
	if failed := a.runGuestNetworkRemoval(ctx, &run, ""); failed != "" {
		return false
	}
	run.Status, run.Detail, run.Undone = "undone", "", true
	if err := a.finishGuestNetworkUndo(ctx, run, "", true); err != nil {
		return false
	}
	_, err = a.db.Exec(ctx, `UPDATE guest_bot_networks SET removed_at=NOW() WHERE id=$1`, id)
	return err == nil
}

// ---- Per-device opt-in API ------------------------------------------------------------

type guestBotDeviceView struct {
	DeviceID    string `json:"device_id"`
	DeviceName  string `json:"device_name"`
	Role        string `json:"role"`
	AllowCreate bool   `json:"allow_create"`
}

func (a *app) listGuestBotDevices(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_guest_bot_devices") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT d.id::text, d.name, d.role, COALESCE(s.allow_create,FALSE)
		FROM devices d LEFT JOIN guest_bot_device_settings s ON s.device_id=d.id ORDER BY d.name, d.id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the bot device settings")
		return
	}
	defer rows.Close()
	out := []guestBotDeviceView{}
	for rows.Next() {
		var v guestBotDeviceView
		if err := rows.Scan(&v.DeviceID, &v.DeviceName, &v.Role, &v.AllowCreate); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read the bot device settings")
			return
		}
		out = append(out, v)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read the bot device settings")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *app) putGuestBotDevice(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_guest_bot_devices") {
		return
	}
	var in struct {
		DeviceID    string `json:"device_id"`
		AllowCreate *bool  `json:"allow_create"`
	}
	if err := decodeJSONBody(w, r, chatBodyLimit, &in); err != nil || !validUUID(in.DeviceID) || in.AllowCreate == nil {
		writeError(w, http.StatusBadRequest, "device_id and allow_create are required")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot device setting")
		return
	}
	defer tx.Rollback(r.Context())
	var name string
	err = tx.QueryRow(r.Context(), `SELECT name FROM devices WHERE id=$1`, in.DeviceID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot device setting")
		return
	}
	if _, err := tx.Exec(r.Context(), `INSERT INTO guest_bot_device_settings(device_id,allow_create,updated_at)
		VALUES($1,$2,NOW()) ON CONFLICT (device_id) DO UPDATE SET allow_create=EXCLUDED.allow_create, updated_at=NOW()`,
		in.DeviceID, *in.AllowCreate); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot device setting")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "guest_bot.device_optin", "device", in.DeviceID,
		map[string]any{"allow_create": *in.AllowCreate}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot device setting")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot device setting")
		return
	}
	writeJSON(w, http.StatusOK, guestBotDeviceView{DeviceID: in.DeviceID, DeviceName: name, AllowCreate: *in.AllowCreate})
}

// ---- Live bot-created networks: list and remove ---------------------------------------

type guestBotNetworkView struct {
	ID         int64     `json:"id"`
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	SSID       string    `json:"ssid"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

func (a *app) listGuestBotNetworks(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_guest_bot_networks") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT n.id, n.device_id::text, d.name, n.ssid, n.created_at, n.expires_at
		FROM guest_bot_networks n JOIN devices d ON d.id=n.device_id
		WHERE n.removed_at IS NULL ORDER BY n.id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the bot guest networks")
		return
	}
	defer rows.Close()
	out := []guestBotNetworkView{}
	for rows.Next() {
		var v guestBotNetworkView
		if err := rows.Scan(&v.ID, &v.DeviceID, &v.DeviceName, &v.SSID, &v.CreatedAt, &v.ExpiresAt); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read the bot guest networks")
			return
		}
		out = append(out, v)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read the bot guest networks")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// deleteGuestBotNetwork removes one live bot-created network now, the same way expiry does.
func (a *app) deleteGuestBotNetwork(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "delete_guest_bot_networks") {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid network id")
		return
	}
	var runID int64
	var deviceID string
	err = a.db.QueryRow(r.Context(), `SELECT run_id, device_id::text FROM guest_bot_networks WHERE id=$1 AND removed_at IS NULL`, id).Scan(&runID, &deviceID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "network not found or already removed")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the bot guest network")
		return
	}
	if !a.removeBotGuestNetwork(r.Context(), id, runID) {
		writeError(w, http.StatusBadGateway, "could not remove the guest network; the device may be unreachable. It will be retried.")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err == nil {
		defer tx.Rollback(r.Context())
		if insertAuditEvent(r.Context(), tx, user.ID, "guest_bot.network_removed", "device", deviceID, map[string]any{"network_id": id}) == nil {
			_ = tx.Commit(r.Context())
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"removed": true})
}

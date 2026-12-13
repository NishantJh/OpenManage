package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Inbound guest Wi-Fi bot, step E3d (docs/guest-wifi.md section 4). A Telegram
// destination that has "Accept commands" turned on gets one long-polling goroutine. Only
// chat IDs on its allowlist are answered; every other update is ignored without a reply.
// The bot token is read from the sealed destination at every poll and is never logged.
// Temporary keys go through the same create/expire path as the UI (E3c) and follow its
// feature flag; the standing guest passphrase is never sent as text.
//
// The only network target is https://api.telegram.org (HTTPS 443). There is no inbound
// port and no webhook.

const (
	guestBotPollTimeout   = 25 * time.Second
	guestBotHTTPTimeout   = 35 * time.Second
	guestBotPollLimit     = 100
	guestBotUpdateCap     = 256 << 10
	guestBotDropAfter     = 2 * time.Minute
	guestBotRatePerHour   = 5
	guestBotMaxChats      = 20
	guestBotRetryStart    = 5 * time.Second
	guestBotRetryMax      = 5 * time.Minute
	guestBotReconcile     = 30 * time.Second
	guestBotReplyMax      = 3000
	guestBotMaxDevices    = 500
	guestBotMaxCandidates = 50
)

var (
	botChatIDPattern     = regexp.MustCompile(`^-?[1-9][0-9]{0,19}$`)
	botLifetimeLike      = regexp.MustCompile(`^[0-9]{1,4}[mh]$`)
	errBotUnreachable    = errors.New("could not reach Telegram")
	errBotTokenRejected  = errors.New("telegram rejected the bot token")
	errBotWebhook        = errors.New("this bot has a webhook configured elsewhere, so it cannot receive commands")
	errBotDestinationOff = errors.New("the bot destination is not accepting commands")
	errBotRejectedFmt    = "Telegram rejected the request (HTTP %d)"
)

// guestBotManager owns the pollers and the per-chat rate limiter. Offsets live only in the
// pollers, so a restart forgets them and old updates are dropped by age.
type guestBotManager struct {
	mu      sync.Mutex
	pollers map[string]*botPollerHandle
	reload  chan struct{}
	rate    *sendRateLimiter
}

type botPollerHandle struct {
	cancel context.CancelFunc
}

func newGuestBotManager() *guestBotManager {
	return &guestBotManager{
		pollers: map[string]*botPollerHandle{},
		reload:  make(chan struct{}, 1),
		rate:    newSendRateLimiter(guestBotRatePerHour, time.Hour),
	}
}

func (m *guestBotManager) signal() {
	select {
	case m.reload <- struct{}{}:
	default:
	}
}

func (m *guestBotManager) stopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, h := range m.pollers {
		h.cancel()
		delete(m.pollers, id)
	}
}

func (m *guestBotManager) forget(id string, h *botPollerHandle) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pollers[id] == h {
		delete(m.pollers, id)
	}
}

func (m *guestBotManager) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.pollers)
}

// signalGuestBotReload wakes the supervisor after a setting, credential or allowlist change.
func (a *app) signalGuestBotReload() {
	if a.guestBot != nil {
		a.guestBot.signal()
	}
}

// guestBotLoop reconciles pollers on start, on every change, and once every 30 seconds as a
// safety net. A database error stops every poller instead of leaving an unknown state running.
func (a *app) guestBotLoop(ctx context.Context) {
	if a.guestBot == nil {
		return
	}
	ticker := time.NewTicker(guestBotReconcile)
	defer ticker.Stop()
	for {
		a.syncGuestBotPollers(ctx)
		select {
		case <-ctx.Done():
			a.guestBot.stopAll()
			return
		case <-a.guestBot.reload:
		case <-ticker.C:
		}
	}
}

func (a *app) syncGuestBotPollers(ctx context.Context) {
	m := a.guestBot
	if m == nil {
		return
	}
	var killed bool
	if err := a.db.QueryRow(ctx, `SELECT killed FROM guest_bot_settings WHERE id=TRUE`).Scan(&killed); err != nil {
		log.Printf("guest bot: could not read the kill switch; stopping every poller")
		m.stopAll()
		return
	}
	enabled := map[string]bool{}
	if !killed {
		rows, err := a.db.Query(ctx, `SELECT id::text FROM chat_destinations
			WHERE kind='telegram' AND NOT disabled AND accept_commands AND token_rejected_at IS NULL ORDER BY id`)
		if err != nil {
			log.Printf("guest bot: could not list enabled destinations; stopping every poller")
			m.stopAll()
			return
		}
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				enabled[id] = true
			}
		}
		rows.Close()
		if rows.Err() != nil {
			log.Printf("guest bot: could not list enabled destinations; stopping every poller")
			m.stopAll()
			return
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	for id, h := range m.pollers {
		if !enabled[id] {
			h.cancel()
			delete(m.pollers, id)
		}
	}
	for id := range enabled {
		if _, ok := m.pollers[id]; ok {
			continue
		}
		pollCtx, cancel := context.WithCancel(ctx)
		h := &botPollerHandle{cancel: cancel}
		m.pollers[id] = h
		go a.runGuestBotPoller(pollCtx, id, h)
	}
}

// runGuestBotPoller long-polls one Telegram destination. The token, key-text opt-in and
// allowlist are re-read on every cycle so a credential or role change applies without a
// restart. Errors back off; a destination that stops accepting commands exits and the
// supervisor will start it again if it is re-enabled.
func (a *app) runGuestBotPoller(ctx context.Context, destinationID string, handle *botPollerHandle) {
	defer a.guestBot.forget(destinationID, handle)
	client := newGuestBotClient()
	var offset int64
	// Commands sent before this poller started (for example while the kill switch was on)
	// are dropped, never run late. A little grace covers clock skew with Telegram.
	startedAt := time.Now().Add(-5 * time.Second).Unix()
	backoff := guestBotRetryStart
	for {
		token, roles, keyText, err := a.loadGuestBotDestination(ctx, destinationID)
		if errors.Is(err, errBotDestinationOff) {
			return
		}
		if err != nil {
			log.Printf("guest bot %s: could not load the destination: %v", destinationID, err)
			if !sleepGuestBot(ctx, backoff) {
				return
			}
			backoff = nextGuestBotBackoff(backoff)
			continue
		}
		updates, err := telegramBotGetUpdates(ctx, client, telegramAPIBase, token, offset)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errBotTokenRejected) {
			// A bad token cannot send a reply, so say so in the app and stop polling. Saving a
			// new token clears the mark and the supervisor starts the poller again.
			log.Printf("guest bot %s: %v; stopping this poller", destinationID, err)
			if _, e := a.db.Exec(context.WithoutCancel(ctx), `UPDATE chat_destinations SET token_rejected_at=NOW() WHERE id=$1 AND token_rejected_at IS NULL`, destinationID); e != nil {
				log.Printf("guest bot %s: could not record the rejected token", destinationID)
			}
			a.attention.invalidate()
			return
		}
		if err != nil {
			log.Printf("guest bot %s: %v", destinationID, err)
			if !sleepGuestBot(ctx, backoff) {
				return
			}
			backoff = nextGuestBotBackoff(backoff)
			continue
		}
		backoff = guestBotRetryStart
		for _, u := range updates {
			if u.UpdateID >= offset {
				offset = u.UpdateID + 1
			}
			if u.Message != nil && u.Message.Date < startedAt {
				continue
			}
			a.handleGuestBotUpdate(ctx, destinationID, token, roles, keyText, client, u)
		}
	}
}

func nextGuestBotBackoff(d time.Duration) time.Duration {
	d *= 2
	if d > guestBotRetryMax {
		return guestBotRetryMax
	}
	return d
}

func sleepGuestBot(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func newGuestBotClient() *http.Client {
	rt := chatTransport
	if rt == nil {
		rt = http.DefaultTransport.(*http.Transport).Clone()
	}
	return &http.Client{
		Timeout:   guestBotHTTPTimeout,
		Transport: rt,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("redirect refused")
		},
	}
}

type botChat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type botSender struct {
	ID int64 `json:"id"`
}

type botMessage struct {
	MessageID int64      `json:"message_id"`
	Date      int64      `json:"date"`
	Text      string     `json:"text"`
	Chat      botChat    `json:"chat"`
	From      *botSender `json:"from"`
}

type botUpdate struct {
	UpdateID int64       `json:"update_id"`
	Message  *botMessage `json:"message"`
}

type botUpdatesResponse struct {
	OK     bool        `json:"ok"`
	Result []botUpdate `json:"result"`
}

// telegramBotGetUpdates asks for message updates only. The offset is kept in memory by the
// caller. Only update id, message date/text, chat id/type and sender id are decoded.
func telegramBotGetUpdates(ctx context.Context, client *http.Client, base, token string, offset int64) ([]botUpdate, error) {
	form := url.Values{}
	if offset > 0 {
		form.Set("offset", strconv.FormatInt(offset, 10))
	}
	form.Set("timeout", strconv.Itoa(int(guestBotPollTimeout/time.Second)))
	form.Set("limit", strconv.Itoa(guestBotPollLimit))
	form.Set("allowed_updates", `["message"]`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/bot"+token+"/getUpdates", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, errBotUnreachable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return nil, errBotUnreachable
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, guestBotUpdateCap))
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			return nil, errBotTokenRejected
		case http.StatusConflict:
			return nil, errBotWebhook
		}
		return nil, fmt.Errorf(errBotRejectedFmt, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, guestBotUpdateCap+1))
	if err != nil || len(body) > guestBotUpdateCap {
		return nil, errBotUnreachable
	}
	var parsed botUpdatesResponse
	if err := json.Unmarshal(body, &parsed); err != nil || !parsed.OK {
		return nil, errBotUnreachable
	}
	return parsed.Result, nil
}

// sendTelegramMessage is used for short fixed replies and the "which network?" list. It
// sends plain text with no parse mode, so an SSID can never become markup.
func sendTelegramMessage(ctx context.Context, client *http.Client, base, token string, chatID int64, text string) error {
	form := url.Values{}
	form.Set("chat_id", strconv.FormatInt(chatID, 10))
	form.Set("text", truncateBotText(text, guestBotReplyMax))
	form.Set("disable_web_page_preview", "true")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/bot"+token+"/sendMessage", strings.NewReader(form.Encode()))
	if err != nil {
		return errBotUnreachable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return postChat(client, req)
}

func truncateBotText(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	out := []rune(s)
	if len(out) > max-1 {
		out = out[:max-1]
	}
	return string(out) + "…"
}

// loadGuestBotDestination reads and opens the token and allowlist for one poll cycle. A
// destination that was disabled or had commands turned off reports errBotDestinationOff.
func (a *app) loadGuestBotDestination(ctx context.Context, destinationID string) (string, map[string]string, bool, error) {
	var ciphertext []byte
	var keyText bool
	err := a.db.QueryRow(ctx, `SELECT secret_ciphertext, bot_key_text FROM chat_destinations
		WHERE id=$1 AND kind='telegram' AND NOT disabled AND accept_commands`, destinationID).Scan(&ciphertext, &keyText)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, false, errBotDestinationOff
	}
	if err != nil {
		return "", nil, false, err
	}
	secret, err := openChatSecret(destinationID, ciphertext)
	if err != nil {
		return "", nil, false, err
	}
	if !validTelegramToken(secret.BotToken) {
		return "", nil, false, errors.New("the stored bot token is not valid")
	}
	roles := map[string]string{}
	rows, err := a.db.Query(ctx, `SELECT id::text, chat_id_ciphertext, role FROM bot_chat_roles
		WHERE destination_id=$1 ORDER BY id`, destinationID)
	if err != nil {
		return "", nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, role string
		var chatCiphertext []byte
		if err := rows.Scan(&id, &chatCiphertext, &role); err != nil {
			return "", nil, false, err
		}
		chatID, err := openBotChatID(id, chatCiphertext)
		if err != nil || !validBotChatID(chatID) {
			continue
		}
		roles[chatID] = role
	}
	if rows.Err() != nil {
		return "", nil, false, rows.Err()
	}
	return secret.BotToken, roles, keyText, nil
}

// handleGuestBotUpdate filters an update before it can reach a device: only a recent text
// message in a private chat or group, and only a chat ID on the destination's allowlist.
func (a *app) handleGuestBotUpdate(ctx context.Context, destinationID, token string, roles map[string]string, keyText bool, client *http.Client, u botUpdate) {
	msg := u.Message
	if msg == nil || msg.Chat.ID == 0 || msg.Date <= 0 {
		return
	}
	if time.Since(time.Unix(msg.Date, 0)) > guestBotDropAfter {
		return
	}
	switch msg.Chat.Type {
	case "private", "group", "supergroup":
	default:
		return
	}
	chatID := strconv.FormatInt(msg.Chat.ID, 10)
	role, ok := roles[chatID]
	if !ok {
		return
	}
	if a.guestBot == nil {
		return
	}
	// E4 is dark: while the gate is false the command is ignored like any unknown text,
	// so the bot behaves exactly as before.
	createArgs, isCreate := []string(nil), false
	if guestBotCreateUnlocked {
		createArgs, isCreate = parseGuestBotCreateCommand(msg.Text)
	}
	var args []string
	if !isCreate {
		var ok bool
		args, ok = parseGuestBotCommand(msg.Text)
		if !ok {
			return
		}
	}
	if ok, _ := a.guestBot.rate.allow(destinationID+"|"+chatID, time.Now()); !ok {
		return
	}
	if isCreate {
		result, lifetimeSeconds := a.runGuestBotCreate(ctx, destinationID, token, msg.Chat.ID, role, keyText, client, createArgs)
		if err := a.auditGuestBotCommand(ctx, destinationID, chatID, "/guestnetwork", result, lifetimeSeconds); err != nil {
			log.Printf("guest bot: could not record a command for destination %s", destinationID)
		}
		return
	}
	result, lifetimeSeconds := a.runGuestBotCommand(ctx, destinationID, token, msg.Chat.ID, role, keyText, client, args)
	if err := a.auditGuestBotCommand(ctx, destinationID, chatID, "/guestqr", result, lifetimeSeconds); err != nil {
		log.Printf("guest bot: could not record a command for destination %s", destinationID)
	}
}

// parseGuestBotCommand accepts /guestqr and /guestqr@BotName; anything else is ignored.
func parseGuestBotCommand(text string) ([]string, bool) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return nil, false
	}
	cmd := fields[0]
	if i := strings.IndexByte(cmd, '@'); i >= 0 {
		cmd = cmd[:i]
	}
	if !strings.EqualFold(cmd, "/guestqr") {
		return nil, false
	}
	return fields[1:], true
}

// parseGuestBotArgs reads the optional lifetime first, then the optional SSID. A first
// token shaped like a lifetime but out of range is an error, not an SSID, so "721h" gets the
// limit explained instead of the list.
func parseGuestBotArgs(args []string) (time.Duration, bool, string, string) {
	if len(args) == 0 {
		return 0, false, "", ""
	}
	first := args[0]
	if d, msg := parseGuestLifetime(first); msg == "" {
		return d, true, strings.TrimSpace(strings.Join(args[1:], " ")), ""
	}
	if botLifetimeLike.MatchString(first) {
		return 0, false, "", "A temporary key lasts between 10 minutes and 30 days, for example 30m, 24h or 168h."
	}
	return 0, false, strings.TrimSpace(strings.Join(args, " ")), ""
}

func formatGuestLifetime(d time.Duration) string {
	if d%time.Hour == 0 {
		return strconv.Itoa(int(d/time.Hour)) + "h"
	}
	return strconv.Itoa(int(d/time.Minute)) + "m"
}

type botGuestCandidate struct {
	DeviceID   string
	DeviceName string
	AP         guestAP
	Pass       guestPassNetwork
}

// botGuestCandidates reads every device's newest snapshot and keeps the networks this
// command can use: any QR-capable guest network, or a guest network that can take a key.
// A device whose snapshot cannot be read is skipped; one bad device must not break the bot.
func (a *app) botGuestCandidates(ctx context.Context, wantKey bool) ([]botGuestCandidate, error) {
	rows, err := a.db.Query(ctx, `SELECT id::text, name FROM devices ORDER BY name, id LIMIT `+strconv.Itoa(guestBotMaxDevices))
	if err != nil {
		return nil, err
	}
	type deviceRow struct{ id, name string }
	var devices []deviceRow
	for rows.Next() {
		var d deviceRow
		if err := rows.Scan(&d.id, &d.name); err != nil {
			rows.Close()
			return nil, err
		}
		devices = append(devices, d)
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}

	out := []botGuestCandidate{}
	for _, d := range devices {
		cfg, _, found, err := a.latestSnapshotConfig(ctx, d.id)
		if err != nil || !found {
			continue
		}
		aps := guestAccessPoints(cfg, d.id, a.guestLabelsFor(ctx, d.id))
		seen := map[string]bool{}
		if wantKey {
			for _, n := range guestPassNetworks(cfg, d.id, a.guestLabelsFor(ctx, d.id)) {
				if !n.Available || !n.Enabled || seen[n.Network] {
					continue
				}
				c := botGuestCandidate{DeviceID: d.id, DeviceName: d.name, Pass: n}
				for _, ap := range aps {
					if ap.Section == n.Section {
						c.AP = ap
						break
					}
				}
				if c.AP.SSID == "" {
					c.AP.SSID = n.SSID
				}
				seen[n.Network] = true
				out = append(out, c)
				if len(out) >= guestBotMaxCandidates {
					return out, nil
				}
			}
			continue
		}
		for _, ap := range aps {
			if ap.QRSupported && !seen[ap.SSID] {
				seen[ap.SSID] = true
				out = append(out, botGuestCandidate{DeviceID: d.id, DeviceName: d.name, AP: ap})
				if len(out) >= guestBotMaxCandidates {
					return out, nil
				}
			}
		}
	}
	return out, nil
}

// chooseBotGuestCandidate returns the one match, or a reply that either lists the choices
// or explains why there is nothing to use.
func chooseBotGuestCandidate(cands []botGuestCandidate, ssid string, wantKey bool) (botGuestCandidate, string) {
	if ssid != "" {
		var matches []botGuestCandidate
		for _, c := range cands {
			if c.AP.SSID == ssid {
				matches = append(matches, c)
			}
		}
		switch len(matches) {
		case 1:
			return matches[0], ""
		case 0:
			return botGuestCandidate{}, "No guest Wi-Fi named \"" + ssid + "\" is available."
		default:
			return botGuestCandidate{}, "That guest Wi-Fi name appears on more than one device. Give one network a unique name first."
		}
	}
	if len(cands) == 0 {
		if wantKey {
			return botGuestCandidate{}, "No guest Wi-Fi can take temporary keys yet. The guest network must use WPA2-PSK with protected management frames off and a key file."
		}
		return botGuestCandidate{}, "No guest Wi-Fi network was found. Capture a device snapshot first."
	}
	if len(cands) == 1 {
		return cands[0], ""
	}
	return botGuestCandidate{}, botGuestList(cands, wantKey)
}

func botGuestList(cands []botGuestCandidate, wantKey bool) string {
	var b strings.Builder
	b.WriteString("More than one guest Wi-Fi is available. Reply with its name:\n")
	for i, c := range cands {
		if i == 10 {
			b.WriteString("and more…\n")
			break
		}
		b.WriteString("• " + c.AP.SSID + " (" + c.DeviceName + ")\n")
	}
	if wantKey {
		b.WriteString("Send /guestqr 2h <name> for a temporary key.")
	} else {
		b.WriteString("Send /guestqr <name> for its QR code, or /guestqr 2h <name> for a temporary key.")
	}
	return b.String()
}

// runGuestBotCommand performs one allowlisted command and returns the audit result plus the
// requested lifetime in seconds (0 for the standing QR).
func (a *app) runGuestBotCommand(ctx context.Context, destinationID, token string, chatID int64, role string, keyText bool, client *http.Client, args []string) (string, int) {
	reply := func(text string) {
		_ = sendTelegramMessage(ctx, client, telegramAPIBase, token, chatID, text)
	}
	lifetime, wantKey, ssid, parseMsg := parseGuestBotArgs(args)
	if parseMsg != "" {
		reply(parseMsg)
		return "rejected", 0
	}
	seconds := 0
	if wantKey {
		seconds = int(lifetime / time.Second)
	}
	if wantKey && role != "qr_and_create" {
		reply("This chat can ask for the guest Wi-Fi QR, but not for a temporary key.")
		return "rejected", seconds
	}
	if wantKey && !guestPassKeysEnabled() {
		reply("Temporary guest keys are turned off on this server.")
		return "unavailable", seconds
	}

	cands, err := a.botGuestCandidates(ctx, wantKey)
	if err != nil {
		reply("Could not read the guest Wi-Fi settings. Try again later.")
		return "error", seconds
	}
	cand, list := chooseBotGuestCandidate(cands, ssid, wantKey)
	if list != "" {
		reply(list)
		if len(cands) > 1 {
			return "choose", seconds
		}
		return "not_found", seconds
	}

	caption := guestChatCaption(cand.AP, false)
	ap := cand.AP
	if wantKey {
		created, status, msg := a.createGuestPass(ctx, cand.DeviceID, cand.AP.Section, lifetime, "bot", strconv.FormatInt(chatID, 10), "")
		if msg != "" {
			if status >= 500 {
				log.Printf("guest bot: could not create a key for device %s: %s", cand.DeviceID, msg)
				reply("Could not create a guest pass right now. Try again later.")
			} else {
				reply(msg)
			}
			return "failed", seconds
		}
		ap.passphrase = created.Key
		ap.wifiType = "WPA"
		ap.QRSupported = true
		caption = "Guest Wi-Fi: " + cand.AP.SSID + ". Works for " + formatGuestLifetime(lifetime) + "."
		if keyText {
			caption += "\nPassword: " + created.Key
		}
	}
	payload, err := guestWifiPayload(ap)
	if err != nil {
		reply("A QR code cannot be made for this network.")
		return "rejected", seconds
	}
	img, err := guestQRPNG(payload)
	if err != nil {
		reply("Could not generate the QR code. Try again later.")
		return "error", seconds
	}
	if err := sendToChat(ctx, client, chatKindTelegram, chatSecret{BotToken: token, ChatID: strconv.FormatInt(chatID, 10)}, caption, img); err != nil {
		return "failed", seconds
	}
	return "sent", seconds
}

// maskChatID hides all but the last 4 characters of a Telegram chat ID before writing to audit logs.
func maskChatID(chatID string) string {
	s := strings.TrimSpace(chatID)
	if s == "" {
		return ""
	}
	if len(s) <= 4 {
		return "****"
	}
	return "…" + s[len(s)-4:]
}

// auditGuestBotCommand records the command name, result and requested lifetime. It never
// records message text, the token, raw chat IDs, a temporary key or the standing passphrase.
func (a *app) auditGuestBotCommand(ctx context.Context, destinationID, chatID, command, result string, lifetimeSeconds int) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	details := map[string]any{"chat_id": maskChatID(chatID), "command": command, "result": result}
	if lifetimeSeconds > 0 {
		details["lifetime_seconds"] = lifetimeSeconds
	}
	if err := insertAuditEvent(ctx, tx, "", "guest_bot.command", "chat_destination", destinationID, details); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ---- Allowlist, opt-ins and kill switch -------------------------------------------------

func botChatAAD(id string) string { return "openmanage:bot-chat-role:v1:" + id }

func sealBotChatID(id, chatID string) ([]byte, error) {
	key, err := encryptionKey()
	if err != nil {
		return nil, err
	}
	return sealSecret(key, []byte(chatID), botChatAAD(id))
}

func openBotChatID(id string, ciphertext []byte) (string, error) {
	key, err := encryptionKey()
	if err != nil {
		return "", err
	}
	blob, err := openSecret(key, ciphertext, botChatAAD(id))
	if err != nil {
		return "", err
	}
	return string(blob), nil
}

func validBotChatID(s string) bool { return botChatIDPattern.MatchString(s) }

// maskBotChatID hides all but the last four characters. Chat IDs are secrets and the API
// never returns the full value after it has been saved.
func maskBotChatID(s string) string {
	r := []rune(s)
	if len(r) <= 4 {
		return "****"
	}
	return "***" + string(r[len(r)-4:])
}

type botChatRoleView struct {
	ID           string    `json:"id"`
	Role         string    `json:"role"`
	Label        string    `json:"label"`
	ChatIDMasked string    `json:"chat_id_masked"`
	CreatedAt    time.Time `json:"created_at"`
}

func validBotRole(role string) bool { return role == "qr_only" || role == "qr_and_create" }

// listBotChatRoles serves GET /api/chat-destinations/{id}/bot-chats.
func (a *app) listBotChatRoles(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_bot_chat_roles") {
		return
	}
	destinationID := strings.ToLower(r.PathValue("destination"))
	if !validUUID(destinationID) {
		writeError(w, http.StatusBadRequest, "invalid chat destination ID")
		return
	}
	var kind string
	err := a.db.QueryRow(r.Context(), `SELECT kind FROM chat_destinations WHERE id=$1`, destinationID).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "chat destination not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the chat destination")
		return
	}
	if kind != chatKindTelegram {
		writeError(w, http.StatusBadRequest, "only a Telegram destination can accept commands")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id::text, chat_id_ciphertext, role, label, created_at
		FROM bot_chat_roles WHERE destination_id=$1 ORDER BY created_at, id`, destinationID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list the bot chats")
		return
	}
	defer rows.Close()
	out := []botChatRoleView{}
	for rows.Next() {
		var v botChatRoleView
		var ciphertext []byte
		if err := rows.Scan(&v.ID, &ciphertext, &v.Role, &v.Label, &v.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read the bot chats")
			return
		}
		chatID, err := openBotChatID(v.ID, ciphertext)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read the bot chats; verify the configured encryption key")
			return
		}
		v.ChatIDMasked = maskBotChatID(chatID)
		out = append(out, v)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read the bot chats")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

type botChatRoleInput struct {
	ChatID string `json:"chat_id"`
	Role   string `json:"role"`
	Label  string `json:"label"`
}

// createBotChatRole serves POST /api/chat-destinations/{id}/bot-chats. The chat ID is
// validated, sealed, and checked against the existing allowlist inside a table lock so two
// simultaneous requests cannot add the same chat twice or exceed the cap.
func (a *app) createBotChatRole(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "create_bot_chat_role") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	destinationID := strings.ToLower(r.PathValue("destination"))
	if !validUUID(destinationID) {
		writeError(w, http.StatusBadRequest, "invalid chat destination ID")
		return
	}
	var in botChatRoleInput
	if err := decodeJSONBody(w, r, chatBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	in.ChatID = strings.TrimSpace(in.ChatID)
	if !validBotChatID(in.ChatID) {
		writeError(w, http.StatusBadRequest, "the chat ID must be the numeric ID Telegram reports for a private chat or group")
		return
	}
	if !validBotRole(in.Role) {
		writeError(w, http.StatusBadRequest, "role must be qr_only or qr_and_create")
		return
	}
	if !validChatLabel(in.Label) {
		writeError(w, http.StatusBadRequest, chatLabelRule)
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot chat")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `LOCK TABLE bot_chat_roles IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot chat")
		return
	}
	var kind string
	err = tx.QueryRow(r.Context(), `SELECT kind FROM chat_destinations WHERE id=$1`, destinationID).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "chat destination not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the chat destination")
		return
	}
	if kind != chatKindTelegram {
		writeError(w, http.StatusBadRequest, "only a Telegram destination can accept commands")
		return
	}
	rows, err := tx.Query(r.Context(), `SELECT id::text, chat_id_ciphertext FROM bot_chat_roles WHERE destination_id=$1`, destinationID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the bot chats")
		return
	}
	var existing []struct{ id, chatID string }
	for rows.Next() {
		var id string
		var ciphertext []byte
		if err := rows.Scan(&id, &ciphertext); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not read the bot chats")
			return
		}
		chatID, err := openBotChatID(id, ciphertext)
		if err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not read the bot chats; verify the configured encryption key")
			return
		}
		existing = append(existing, struct{ id, chatID string }{id, chatID})
	}
	rows.Close()
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read the bot chats")
		return
	}
	if len(existing) >= guestBotMaxChats {
		writeError(w, http.StatusConflict, "this destination already has 20 allowed chats")
		return
	}
	for _, e := range existing {
		if e.chatID == in.ChatID {
			writeError(w, http.StatusConflict, "that chat is already on the allowlist")
			return
		}
	}
	var id string
	if err := tx.QueryRow(r.Context(), `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot chat")
		return
	}
	ciphertext, err := sealBotChatID(id, in.ChatID)
	if err != nil {
		writeChatKeyError(w, err)
		return
	}
	var created time.Time
	if err := tx.QueryRow(r.Context(), `INSERT INTO bot_chat_roles(id,destination_id,chat_id_ciphertext,role,label)
		VALUES($1,$2,$3,$4,$5) RETURNING created_at`, id, destinationID, ciphertext, in.Role, in.Label).Scan(&created); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot chat")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "guest_bot.chat_add", "chat_destination", destinationID,
		map[string]any{"role": in.Role, "label": in.Label}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot chat")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot chat")
		return
	}
	a.signalGuestBotReload()
	writeJSON(w, http.StatusCreated, botChatRoleView{ID: id, Role: in.Role, Label: in.Label,
		ChatIDMasked: maskBotChatID(in.ChatID), CreatedAt: created})
}

// deleteBotChatRole serves DELETE /api/chat-destinations/{id}/bot-chats/{chat}.
func (a *app) deleteBotChatRole(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "delete_bot_chat_role") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	destinationID, roleID := strings.ToLower(r.PathValue("destination")), strings.ToLower(r.PathValue("chat"))
	if !validUUID(destinationID) || !validUUID(roleID) {
		writeError(w, http.StatusBadRequest, "invalid chat or destination ID")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the bot chat")
		return
	}
	defer tx.Rollback(r.Context())
	var role, label string
	err = tx.QueryRow(r.Context(), `DELETE FROM bot_chat_roles WHERE id=$1 AND destination_id=$2
		RETURNING role, label`, roleID, destinationID).Scan(&role, &label)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "bot chat not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the bot chat")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "guest_bot.chat_remove", "chat_destination", destinationID,
		map[string]any{"role": role, "label": label}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the bot chat")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove the bot chat")
		return
	}
	a.signalGuestBotReload()
	w.WriteHeader(http.StatusNoContent)
}

type guestBotStatus struct {
	Killed              bool `json:"killed"`
	EnabledDestinations int  `json:"enabled_destinations"`
	AllowedChats        int  `json:"allowed_chats"`
	RunningPollers      int  `json:"running_pollers"`
}

// getGuestBot serves GET /api/guest-bot, the admin kill-switch status.
func (a *app) getGuestBot(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_guest_bot") {
		return
	}
	var out guestBotStatus
	if err := a.db.QueryRow(r.Context(), `SELECT killed FROM guest_bot_settings WHERE id=TRUE`).Scan(&out.Killed); err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the bot setting")
		return
	}
	if err := a.db.QueryRow(r.Context(), `SELECT count(*) FROM chat_destinations
		WHERE kind='telegram' AND NOT disabled AND accept_commands`).Scan(&out.EnabledDestinations); err != nil {
		writeError(w, http.StatusInternalServerError, "could not count the enabled destinations")
		return
	}
	if err := a.db.QueryRow(r.Context(), `SELECT count(*) FROM bot_chat_roles`).Scan(&out.AllowedChats); err != nil {
		writeError(w, http.StatusInternalServerError, "could not count the allowed chats")
		return
	}
	if a.guestBot != nil {
		out.RunningPollers = a.guestBot.count()
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// putGuestBot serves PUT /api/guest-bot. Turning the kill switch on stops every poller
// immediately and removes all bot-created keys that are still live.
func (a *app) putGuestBot(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_guest_bot") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var in struct {
		Killed *bool `json:"killed"`
	}
	if err := decodeJSONBody(w, r, chatBodyLimit, &in); err != nil || in.Killed == nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot setting")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `INSERT INTO guest_bot_settings (id, killed, updated_at) VALUES (TRUE,$1,NOW())
		ON CONFLICT (id) DO UPDATE SET killed=EXCLUDED.killed, updated_at=NOW()`, *in.Killed); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot setting")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "guest_bot.kill_switch", "guest_bot", "",
		map[string]any{"killed": *in.Killed}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot setting")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the bot setting")
		return
	}
	a.signalGuestBotReload()
	expired := 0
	if *in.Killed {
		// Stop first, then clean up. The sweep is bounded (75s, inside the route's 90s handleLong budget so the reply still goes out) so a slow device cannot hold the
		// request forever; any row left behind is still selected by the expiry loop.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 75*time.Second)
		expired = a.expireBotGuestKeys(ctx)
		if guestBotCreateUnlocked {
			a.expireBotGuestNetworks(ctx, true)
		}
		cancel()
	}
	writeJSON(w, http.StatusOK, map[string]any{"killed": *in.Killed, "expired_bot_keys": expired})
}

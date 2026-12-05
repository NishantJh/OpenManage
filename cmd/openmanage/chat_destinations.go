package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Chat destinations: where a guest Wi-Fi QR may be sent (Telegram or Discord). Each row
// holds one sealed JSON blob (bot token + chat id, or webhook URL). The secret is never
// returned by the API, never logged, and never written to an audit event. Management is
// administrator-only; sending is a separate, per-send action (see guest_wifi_send.go).

const (
	chatKindTelegram    = "telegram"
	chatKindDiscord     = "discord"
	maxChatDestinations = 20
	chatBodyLimit       = 8 << 10
)

var (
	telegramTokenPattern    = regexp.MustCompile(`^[0-9]{5,15}:[A-Za-z0-9_-]{30,64}$`)
	telegramChatIDPattern   = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z0-9_]{5,32})$`)
	discordWebhookPathRegex = regexp.MustCompile(`^/api/webhooks/[0-9]{1,25}/[A-Za-z0-9_-]{20,100}$`)
)

type chatSecret struct {
	BotToken   string `json:"bot_token,omitempty"`
	ChatID     string `json:"chat_id,omitempty"`
	WebhookURL string `json:"webhook_url,omitempty"`
	Token      string `json:"token,omitempty"`
}

type chatDestination struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Label          string `json:"label"`
	Disabled       bool   `json:"disabled"`
	AcceptCommands bool   `json:"accept_commands"`
	BotKeyText     bool   `json:"bot_key_text"`
	// TokenRejected is true while Telegram refuses the bot token; the poller is stopped.
	TokenRejected bool      `json:"token_rejected"`
	CreatedAt     time.Time `json:"created_at"`
}

func chatDestinationAAD(id string) string { return "openmanage:chat-destination:v1:" + id }

func validChatLabel(label string) bool {
	n := utf8.RuneCountInString(label)
	if n < 1 || n > 60 || strings.TrimSpace(label) != label {
		return false
	}
	for _, r := range label {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return false
		}
	}
	return true
}

func validTelegramToken(s string) bool  { return telegramTokenPattern.MatchString(s) }
func validTelegramChatID(s string) bool { return telegramChatIDPattern.MatchString(s) }

// validDiscordWebhook accepts only https://[ptb.|canary.]discord(app).com/api/webhooks/<id>/<token>
// with no port, userinfo, query, fragment, or encoded path characters.
func validDiscordWebhook(raw string) bool {
	if raw == "" || len(raw) > 300 || strings.ContainsAny(raw, "?#\\ \t\r\n") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	if u.Host != u.Hostname() { // any port, even an empty one
		return false
	}
	switch u.Host {
	case "discord.com", "discordapp.com", "ptb.discord.com", "ptb.discordapp.com", "canary.discord.com", "canary.discordapp.com":
	default:
		return false
	}
	return u.EscapedPath() == u.Path && discordWebhookPathRegex.MatchString(u.Path)
}

// normalizeDiscordWebhook rewrites the legacy discordapp.com hosts to discord.com. Discord
// answers the old host with a redirect, and the chat client refuses every redirect, so a
// legacy URL would otherwise never send. Call it only on a URL validDiscordWebhook accepted.
func normalizeDiscordWebhook(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.Host = strings.Replace(u.Host, "discordapp.com", "discord.com", 1)
	return u.String()
}

// validateChatSecret checks the credential fields for a kind and returns the blob to seal.
// Error messages never include the submitted values.
func validateChatSecret(kind, botToken, chatID, webhookURL, token string) (chatSecret, string) {
	switch kind {
	case chatKindNtfy, chatKindGotify:
		if botToken != "" || chatID != "" {
			return chatSecret{}, "a push destination does not take a bot token or chat ID"
		}
		if !validPushURL(webhookURL) {
			return chatSecret{}, "the URL must be an http or https address with no login, query or fragment"
		}
		if msg := pushDestinationCheck(webhookURL); msg != "" {
			return chatSecret{}, msg
		}
		if !validPushToken(token) || (kind == chatKindGotify && token == "") {
			return chatSecret{}, "the access token is missing or has invalid characters"
		}
		return chatSecret{WebhookURL: webhookURL, Token: token}, ""
	case chatKindTelegram:
		if webhookURL != "" || token != "" {
			return chatSecret{}, "a Telegram destination does not take a webhook URL"
		}
		if !validTelegramToken(botToken) {
			return chatSecret{}, "the Telegram bot token is not in the expected format"
		}
		if !validTelegramChatID(chatID) {
			return chatSecret{}, "the Telegram chat ID must be a number or an @channelname"
		}
		return chatSecret{BotToken: botToken, ChatID: chatID}, ""
	case chatKindDiscord:
		if botToken != "" || chatID != "" || token != "" {
			return chatSecret{}, "a Discord destination does not take a bot token or chat ID"
		}
		if !validDiscordWebhook(webhookURL) {
			return chatSecret{}, "the Discord webhook URL is not a valid https://discord.com/api/webhooks/... address"
		}
		return chatSecret{WebhookURL: normalizeDiscordWebhook(webhookURL)}, ""
	}
	return chatSecret{}, "kind must be telegram, discord, ntfy or gotify"
}

func sealChatSecret(id string, s chatSecret) ([]byte, error) {
	key, err := encryptionKey()
	if err != nil {
		return nil, err
	}
	blob, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return sealSecret(key, blob, chatDestinationAAD(id))
}

func openChatSecret(id string, ciphertext []byte) (chatSecret, error) {
	var s chatSecret
	key, err := encryptionKey()
	if err != nil {
		return s, err
	}
	blob, err := openSecret(key, ciphertext, chatDestinationAAD(id))
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(blob, &s)
	return s, err
}

func writeChatKeyError(w http.ResponseWriter, err error) {
	if errors.Is(err, errEncryptionKeyMissing) || errors.Is(err, errEncryptionKeyInvalid) {
		writeError(w, http.StatusServiceUnavailable, "server encryption key is not configured")
		return
	}
	writeError(w, http.StatusInternalServerError, "could not protect the chat credentials")
}

// listChatDestinations serves GET /api/chat-destinations. Administrators and operators may
// read it because operators must pick a destination to send to; it carries only id, kind,
// label, disabled and created_at, never a credential. Changes stay administrator-only.
func (a *app) listChatDestinations(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_chat_destinations") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id, kind, label, disabled, accept_commands, bot_key_text, token_rejected_at IS NOT NULL, created_at
		FROM chat_destinations ORDER BY created_at, id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list chat destinations")
		return
	}
	defer rows.Close()
	out := []chatDestination{}
	for rows.Next() {
		var d chatDestination
		if err := rows.Scan(&d.ID, &d.Kind, &d.Label, &d.Disabled, &d.AcceptCommands, &d.BotKeyText, &d.TokenRejected, &d.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "could not list chat destinations")
			return
		}
		out = append(out, d)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not list chat destinations")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

type chatDestinationInput struct {
	Kind           string  `json:"kind"`
	Label          *string `json:"label"`
	Disabled       *bool   `json:"disabled"`
	AcceptCommands *bool   `json:"accept_commands"`
	BotKeyText     *bool   `json:"bot_key_text"`
	BotToken       string  `json:"bot_token"`
	ChatID         string  `json:"chat_id"`
	WebhookURL     string  `json:"webhook_url"`
	Token          string  `json:"token"`
}

func chatAuditDetails(id, kind, label string) map[string]string {
	return map[string]string{"id": id, "kind": kind, "label": label}
}

const chatLabelRule = "label must be 1 to 60 characters with no control characters or surrounding spaces"

// createChatDestination serves POST /api/chat-destinations.
func (a *app) createChatDestination(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "create_chat_destination") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var in chatDestinationInput
	if err := decodeJSONBody(w, r, chatBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if in.Label == nil || !validChatLabel(*in.Label) {
		writeError(w, http.StatusBadRequest, chatLabelRule)
		return
	}
	secret, msg := validateChatSecret(in.Kind, in.BotToken, in.ChatID, in.WebhookURL, in.Token)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	accept := in.AcceptCommands != nil && *in.AcceptCommands
	keyText := in.BotKeyText != nil && *in.BotKeyText
	if (accept || keyText) && in.Kind != chatKindTelegram {
		writeError(w, http.StatusBadRequest, "only a Telegram destination can accept commands")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the chat destination")
		return
	}
	defer tx.Rollback(r.Context())
	// The table lock serialises concurrent creates, so the count and the insert cannot
	// interleave and exceed the cap. It is held only until this short transaction ends.
	var count int
	if _, err := tx.Exec(r.Context(), `LOCK TABLE chat_destinations IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the chat destination")
		return
	}
	if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM chat_destinations`).Scan(&count); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the chat destination")
		return
	}
	if count >= maxChatDestinations {
		writeError(w, http.StatusConflict, "too many chat destinations; delete one first")
		return
	}
	var id string
	var created time.Time
	if err := tx.QueryRow(r.Context(), `SELECT gen_random_uuid()`).Scan(&id); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the chat destination")
		return
	}
	ct, err := sealChatSecret(id, secret)
	if err != nil {
		writeChatKeyError(w, err)
		return
	}
	if err := tx.QueryRow(r.Context(), `INSERT INTO chat_destinations(id,kind,label,secret_ciphertext,created_by,accept_commands,bot_key_text)
		VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING created_at`, id, in.Kind, *in.Label, ct, user.ID, accept, keyText).Scan(&created); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the chat destination")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "chat_destination.create", "chat_destination", id, chatAuditDetails(id, in.Kind, *in.Label)); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the chat destination")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the chat destination")
		return
	}
	a.signalGuestBotReload()
	writeJSON(w, http.StatusCreated, chatDestination{ID: id, Kind: in.Kind, Label: *in.Label,
		AcceptCommands: accept, BotKeyText: keyText, CreatedAt: created})
}

// updateChatDestination serves PATCH /api/chat-destinations/{id}: label and/or disabled,
// or a full replacement of the credentials for the existing kind.
func (a *app) updateChatDestination(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "update_chat_destination") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	id := strings.ToLower(r.PathValue("id"))
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid chat destination ID")
		return
	}
	var in chatDestinationInput
	if err := decodeJSONBody(w, r, chatBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	replacing := in.BotToken != "" || in.ChatID != "" || in.WebhookURL != "" || in.Token != ""
	if in.Label == nil && in.Disabled == nil && in.AcceptCommands == nil && in.BotKeyText == nil && !replacing {
		writeError(w, http.StatusBadRequest, "nothing to change")
		return
	}
	if in.Label != nil && !validChatLabel(*in.Label) {
		writeError(w, http.StatusBadRequest, chatLabelRule)
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update the chat destination")
		return
	}
	defer tx.Rollback(r.Context())
	var d chatDestination
	err = tx.QueryRow(r.Context(), `SELECT id, kind, label, disabled, accept_commands, bot_key_text, token_rejected_at IS NOT NULL, created_at
		FROM chat_destinations WHERE id=$1 FOR UPDATE`, id).
		Scan(&d.ID, &d.Kind, &d.Label, &d.Disabled, &d.AcceptCommands, &d.BotKeyText, &d.TokenRejected, &d.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "chat destination not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update the chat destination")
		return
	}
	if in.Kind != "" && in.Kind != d.Kind {
		writeError(w, http.StatusBadRequest, "the kind of a destination cannot change; add a new one")
		return
	}
	if in.Label != nil {
		d.Label = *in.Label
	}
	if in.Disabled != nil {
		d.Disabled = *in.Disabled
	}
	if in.AcceptCommands != nil {
		if *in.AcceptCommands && d.Kind != chatKindTelegram {
			writeError(w, http.StatusBadRequest, "only a Telegram destination can accept commands")
			return
		}
		d.AcceptCommands = *in.AcceptCommands
	}
	if in.BotKeyText != nil {
		if *in.BotKeyText && d.Kind != chatKindTelegram {
			writeError(w, http.StatusBadRequest, "only a Telegram destination can send temporary keys as text")
			return
		}
		d.BotKeyText = *in.BotKeyText
	}
	if replacing {
		secret, msg := validateChatSecret(d.Kind, in.BotToken, in.ChatID, in.WebhookURL, in.Token)
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		ct, err := sealChatSecret(id, secret)
		if err != nil {
			writeChatKeyError(w, err)
			return
		}
		if _, err := tx.Exec(r.Context(), `UPDATE chat_destinations SET label=$2, disabled=$3, accept_commands=$4, bot_key_text=$5, secret_ciphertext=$6, token_rejected_at=NULL, updated_at=NOW() WHERE id=$1`, id, d.Label, d.Disabled, d.AcceptCommands, d.BotKeyText, ct); err != nil {
			writeError(w, http.StatusInternalServerError, "could not update the chat destination")
			return
		}
	} else if _, err := tx.Exec(r.Context(), `UPDATE chat_destinations SET label=$2, disabled=$3, accept_commands=$4, bot_key_text=$5, updated_at=NOW() WHERE id=$1`, id, d.Label, d.Disabled, d.AcceptCommands, d.BotKeyText); err != nil {
		writeError(w, http.StatusInternalServerError, "could not update the chat destination")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "chat_destination.update", "chat_destination", id, chatAuditDetails(id, d.Kind, d.Label)); err != nil {
		writeError(w, http.StatusInternalServerError, "could not update the chat destination")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not update the chat destination")
		return
	}
	a.signalGuestBotReload()
	writeJSON(w, http.StatusOK, d)
}

// deleteChatDestination serves DELETE /api/chat-destinations/{id}.
func (a *app) deleteChatDestination(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "delete_chat_destination") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	id := strings.ToLower(r.PathValue("id"))
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid chat destination ID")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete the chat destination")
		return
	}
	defer tx.Rollback(r.Context())
	var kind, label string
	err = tx.QueryRow(r.Context(), `DELETE FROM chat_destinations WHERE id=$1 RETURNING kind, label`, id).Scan(&kind, &label)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "chat destination not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete the chat destination")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "chat_destination.delete", "chat_destination", id, chatAuditDetails(id, kind, label)); err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete the chat destination")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete the chat destination")
		return
	}
	a.signalGuestBotReload()
	w.WriteHeader(http.StatusNoContent)
}

// sendRateLimiter allows at most max events per key within window (in memory only).
type sendRateLimiter struct {
	mu     sync.Mutex
	events map[string][]time.Time
	max    int
	window time.Duration
}

func newSendRateLimiter(max int, window time.Duration) *sendRateLimiter {
	return &sendRateLimiter{events: map[string][]time.Time{}, max: max, window: window}
}

// allow records an attempt and reports whether it is within the limit; when it is not,
// retryAfter says how long until the oldest attempt leaves the window.
func (l *sendRateLimiter) allow(key string, now time.Time) (ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, ts := range l.events {
		if len(ts) == 0 || now.Sub(ts[len(ts)-1]) >= l.window {
			delete(l.events, k)
		}
	}
	keep := make([]time.Time, 0, len(l.events[key])+1)
	for _, t := range l.events[key] {
		if now.Sub(t) < l.window {
			keep = append(keep, t)
		}
	}
	if len(keep) >= l.max {
		l.events[key] = keep
		return false, keep[0].Add(l.window).Sub(now)
	}
	l.events[key] = append(keep, now)
	return true, 0
}

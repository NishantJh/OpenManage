package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Find chat ID helper: lets an administrator see which Telegram chats have recently
// contacted a bot, so they can pick a chat ID without opening getUpdates in a browser
// (which would leave the bot token in browser history). One explicit request makes one
// outbound call to https://api.telegram.org (HTTPS 443). Only chat.id, chat.type and a
// title (chat.title, or first_name for a private chat) are read from the response; message
// text, usernames and phone numbers are never decoded, stored, logged or returned. No
// offset is passed, so Telegram does not consume or acknowledge any update.

const (
	findChatsPerHour   = 10
	findChatsCap       = 256 << 10
	maxFoundChats      = 20
	maxFoundChatTitle  = 64
	errFindChatsEmpty  = "no chats yet: send a message to the bot or in the group, then try again"
	errFindChatsToken  = "Telegram rejected the bot token (HTTP 401)"
	errFindChatsHook   = "this bot has a webhook configured elsewhere, so OpenManage cannot look up chats; remove the webhook or enter the chat ID by hand"
	errFindChatsReach  = "could not reach Telegram"
	findChatsRejectFmt = "Telegram rejected the request (HTTP %d)"
)

var findChats = newSendRateLimiter(findChatsPerHour, time.Hour)

type foundChat struct {
	ChatID string `json:"chat_id"`
	Type   string `json:"type"`
	Title  string `json:"title"`
}

type findChatsInput struct {
	BotToken      string `json:"bot_token"`
	DestinationID string `json:"destination_id"`
}

type findChatsError struct {
	status int
	msg    string
}

func (e findChatsError) Error() string { return e.msg }

type updateChat struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	FirstName string `json:"first_name"`
}

type updateWrap struct {
	Chat *updateChat `json:"chat"`
}

type telegramUpdates struct {
	Result []struct {
		Message      *updateWrap `json:"message"`
		ChannelPost  *updateWrap `json:"channel_post"`
		MyChatMember *updateWrap `json:"my_chat_member"`
	} `json:"result"`
}

func cleanChatTitle(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) || r == utf8.RuneError {
			continue
		}
		b.WriteRune(r)
	}
	out := []rune(strings.TrimSpace(b.String()))
	if len(out) > maxFoundChatTitle {
		out = out[:maxFoundChatTitle]
	}
	return string(out)
}

// parseFoundChats extracts the deduplicated chat list (at most maxFoundChats) from a
// getUpdates body. Only the fields in the structs above are decoded.
func parseFoundChats(body []byte) ([]foundChat, error) {
	var u telegramUpdates
	if err := json.Unmarshal(body, &u); err != nil {
		return nil, err
	}
	out := []foundChat{}
	seen := map[int64]bool{}
	for _, upd := range u.Result {
		for _, w := range []*updateWrap{upd.Message, upd.ChannelPost, upd.MyChatMember} {
			if w == nil || w.Chat == nil || seen[w.Chat.ID] {
				continue
			}
			c := w.Chat
			switch c.Type {
			case "private", "group", "supergroup", "channel":
			default:
				continue
			}
			seen[c.ID] = true
			title := c.Title
			if c.Type == "private" {
				title = c.FirstName
			}
			out = append(out, foundChat{ChatID: strconv.FormatInt(c.ID, 10), Type: c.Type, Title: cleanChatTitle(title)})
			if len(out) >= maxFoundChats {
				return out, nil
			}
		}
	}
	return out, nil
}

// telegramGetUpdates calls getUpdates through the dedicated chat client and returns the
// parsed chat list. Errors are findChatsError with fixed text; nothing from the response
// body or the transport error is carried.
func telegramGetUpdates(ctx context.Context, client *http.Client, base, token string, limit int64) ([]foundChat, error) {
	form := url.Values{}
	form.Set("limit", "50")
	form.Set("timeout", "0")
	form.Set("allowed_updates", `["message","channel_post","my_chat_member"]`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/bot"+token+"/getUpdates", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, findChatsError{http.StatusBadGateway, errFindChatsReach}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return nil, findChatsError{http.StatusBadGateway, errFindChatsReach}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, chatResponseCap))
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			return nil, findChatsError{http.StatusBadGateway, errFindChatsToken}
		case http.StatusConflict:
			return nil, findChatsError{http.StatusBadGateway, errFindChatsHook}
		}
		return nil, findChatsError{http.StatusBadGateway, fmt.Sprintf(findChatsRejectFmt, resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(body)) > limit {
		return nil, findChatsError{http.StatusBadGateway, errFindChatsReach}
	}
	chats, err := parseFoundChats(body)
	if err != nil {
		return nil, findChatsError{http.StatusBadGateway, errFindChatsReach}
	}
	if len(chats) == 0 {
		return nil, findChatsError{http.StatusNotFound, errFindChatsEmpty}
	}
	return chats, nil
}

// findTelegramChats serves POST /api/chat-destinations/telegram/find-chats. Administrator
// only. Body: {"bot_token"} or {"destination_id"} (uses the stored token).
func (a *app) findTelegramChats(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "find_telegram_chats") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var in findChatsInput
	if err := decodeJSONBody(w, r, chatBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	in.DestinationID = strings.ToLower(in.DestinationID)
	if (in.BotToken == "") == (in.DestinationID == "") {
		writeError(w, http.StatusBadRequest, "send either a bot token or a destination")
		return
	}
	token := in.BotToken
	if token != "" && !validTelegramToken(token) {
		writeError(w, http.StatusBadRequest, "the Telegram bot token is not in the expected format")
		return
	}
	if in.DestinationID != "" {
		if !validUUID(in.DestinationID) {
			writeError(w, http.StatusBadRequest, "invalid chat destination ID")
			return
		}
		var kind string
		var ciphertext []byte
		err := a.db.QueryRow(r.Context(), `SELECT kind, secret_ciphertext FROM chat_destinations WHERE id=$1`, in.DestinationID).Scan(&kind, &ciphertext)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "chat destination not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load the chat destination")
			return
		}
		if kind != chatKindTelegram {
			writeError(w, http.StatusBadRequest, "only Telegram destinations have chats to find")
			return
		}
		secret, err := openChatSecret(in.DestinationID, ciphertext)
		if err != nil {
			if errors.Is(err, errEncryptionKeyMissing) || errors.Is(err, errEncryptionKeyInvalid) {
				writeChatKeyError(w, err)
				return
			}
			writeError(w, http.StatusInternalServerError, "the stored chat destination could not be decrypted; verify the configured encryption key")
			return
		}
		if !validTelegramToken(secret.BotToken) {
			writeError(w, http.StatusUnprocessableEntity, errChatSendInvalid.Error())
			return
		}
		token = secret.BotToken
	}
	if ok, wait := findChats.allow(user.ID, time.Now()); !ok {
		secs := int((wait + time.Second - 1) / time.Second)
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeError(w, http.StatusTooManyRequests, "too many chat lookups; try again later")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), chatSendTimeout+5*time.Second)
	defer cancel()
	chats, lookupErr := telegramGetUpdates(ctx, newChatClient(), telegramAPIBase, token, findChatsCap)

	// Audit: kind, count and destination id only. Never the token, chat ids or titles.
	details := map[string]any{"kind": chatKindTelegram, "count": len(chats)}
	if in.DestinationID != "" {
		details["destination_id"] = in.DestinationID
	}
	if err := a.auditFindChats(r.Context(), user.ID, in.DestinationID, details); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the lookup in the audit log")
		return
	}
	if lookupErr != nil {
		var fe findChatsError
		if errors.As(lookupErr, &fe) {
			writeError(w, fe.status, fe.msg)
		} else {
			writeError(w, http.StatusBadGateway, errFindChatsReach)
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, chats)
}

func (a *app) auditFindChats(ctx context.Context, userID, destID string, details map[string]any) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := insertAuditEvent(ctx, tx, userID, "chat_destination.find_chats", "chat_destination", destID, details); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

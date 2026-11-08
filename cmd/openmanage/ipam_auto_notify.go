package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"
)

// Notifications for the automatic conflict rule (plan.md Section 11, phase I3b). OpenManage
// has no general alerting; the app's one outbound notification path is the chat destinations
// an administrator already set up (Telegram bot or Discord webhook, chat_destinations.go).
// A router's rule may name one. The in-app list (ipam_auto_changes, shown on the Addresses
// page) is always kept, with or without a destination.
//
// A message names only the router address, the rule and the outcome: never a MAC, a hostname
// or a credential. Sending is best effort and rate limited; a failure is logged as a fixed
// line and never changes the outcome of the rule.

const autoChatSendsPerHour = 20

var autoChatSends = newSendRateLimiter(autoChatSendsPerHour, time.Hour)

func (a *app) autoNotify(ctx context.Context, rule autoRule, it autoItem, text string) {
	if rule.NotifyDestinationID == "" {
		return
	}
	if ok, _ := autoChatSends.allow(it.DeviceID, time.Now()); !ok {
		return
	}
	a.notifyChatDestination(ctx, rule.NotifyDestinationID, text)
}

// notifyChatDestination sends one fixed, secret-free message to a configured chat destination.
// Sending is best effort: a failure is logged as a fixed line and changes no outcome.
func (a *app) notifyChatDestination(ctx context.Context, destinationID, text string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), chatSendTimeout+5*time.Second)
	defer cancel()
	var kind string
	var disabled bool
	var ciphertext []byte
	err := a.db.QueryRow(ctx, `SELECT kind, disabled, secret_ciphertext FROM chat_destinations WHERE id=$1`, destinationID).
		Scan(&kind, &disabled, &ciphertext)
	if err != nil || disabled {
		return
	}
	secret, err := openChatSecret(destinationID, ciphertext)
	if err != nil {
		log.Printf("ipam auto: could not open the notification destination")
		return
	}
	if err := sendChatText(ctx, newChatClient(), kind, secret, text); err != nil {
		log.Printf("ipam auto: notification not delivered")
	}
}

// sendChatText sends a plain text message. Discord mentions are switched off.
func sendChatText(ctx context.Context, client *http.Client, kind string, s chatSecret, text string) error {
	switch kind {
	case chatKindNtfy, chatKindGotify:
		return sendPushText(ctx, client, kind, s, "OpenManage", text)
	case chatKindTelegram:
		if !validTelegramToken(s.BotToken) || !validTelegramChatID(s.ChatID) {
			return errChatSendInvalid
		}
		body, err := json.Marshal(map[string]any{"chat_id": s.ChatID, "text": text})
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, telegramAPIBase+"/bot"+s.BotToken+"/sendMessage", bytes.NewReader(body))
		if err != nil {
			return errChatSendUnreachable
		}
		req.Header.Set("Content-Type", "application/json")
		return postChat(client, req)
	case chatKindDiscord:
		if !validDiscordWebhook(s.WebhookURL) {
			return errChatSendInvalid
		}
		body, err := json.Marshal(map[string]any{"content": text, "allowed_mentions": map[string]any{"parse": []string{}}})
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, normalizeDiscordWebhook(s.WebhookURL)+"?wait=true", bytes.NewReader(body))
		if err != nil {
			return errChatSendUnreachable
		}
		req.Header.Set("Content-Type", "application/json")
		return postChat(client, req)
	}
	return errChatSendInvalid
}

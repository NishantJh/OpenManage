package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"rsc.io/qr"
)

// Sending a guest Wi-Fi QR to Telegram or Discord (Phase E2). One explicit request sends
// one message: no bot commands, no listener, no polling. The only network targets are
// https://api.telegram.org (port 443) and the stored Discord webhook, whose host is
// restricted to discord.com / discordapp.com. The QR contains the passphrase, so the
// caller must confirm per send that the password leaves the network.

const (
	chatSendTimeout      = 15 * time.Second
	chatResponseCap      = 64 << 10
	chatSendsPerHour     = 10
	chatPNGScale         = 8
	chatPNGQuiet         = 4
	maxChatPNGBytes      = 1 << 20
	errChatUnreachable   = "could not reach the chat service"
	chatRejectedTemplate = "the chat service rejected the message (HTTP %d)"
)

var (
	// Test seams. Production values are fixed; only tests assign these.
	telegramAPIBase = "https://api.telegram.org"
	chatTransport   http.RoundTripper // nil means a clone of http.DefaultTransport (proxy from environment, TLS verified)

	chatSends = newSendRateLimiter(chatSendsPerHour, time.Hour)
)

var (
	errChatSendUnreachable = errors.New(errChatUnreachable)
	errChatSendInvalid     = errors.New("the stored chat destination is not valid; replace its credentials")
)

type chatRejectedError struct{ status int }

func (e chatRejectedError) Error() string { return fmt.Sprintf(chatRejectedTemplate, e.status) }

var (
	defaultChatTransportOnce sync.Once
	defaultChatTransport     http.RoundTripper
)

// newChatClient builds the dedicated client: 15 s timeout, environment proxy, TLS
// verification on, and no redirects (a redirect would forward the secret URL elsewhere).
// Reuses one shared Transport so sustained alert traffic does not leak idle connection pools.
func newChatClient() *http.Client {
	rt := chatTransport
	if rt == nil {
		defaultChatTransportOnce.Do(func() {
			t := http.DefaultTransport.(*http.Transport).Clone()
			// An alert URL may name a LAN host, but never this machine, link-local space or the
			// unspecified address (security review S8). Checked on the address actually dialled.
			t.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: refuseLocalDial}).DialContext
			defaultChatTransport = t
		})
		rt = defaultChatTransport
	}
	return &http.Client{
		Timeout:   chatSendTimeout,
		Transport: rt,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("redirect refused")
		},
	}
}

// guestQRPNG renders the payload as a grayscale PNG: 8 px per module with a 4-module quiet zone.
func guestQRPNG(payload string) ([]byte, error) {
	code, err := qr.Encode(payload, qr.M)
	if err != nil {
		return nil, err
	}
	side := (code.Size + 2*chatPNGQuiet) * chatPNGScale
	img := image.NewGray(image.Rect(0, 0, side, side))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if !code.Black(x, y) {
				continue
			}
			x0, y0 := (x+chatPNGQuiet)*chatPNGScale, (y+chatPNGQuiet)*chatPNGScale
			for dy := 0; dy < chatPNGScale; dy++ {
				for dx := 0; dx < chatPNGScale; dx++ {
					img.SetGray(x0+dx, y0+dy, color.Gray{Y: 0})
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	if buf.Len() > maxChatPNGBytes {
		return nil, errors.New("QR image too large")
	}
	return buf.Bytes(), nil
}

// guestChatCaption is the message text. The passphrase appears only when asked for, and
// never for an open network (which has none).
func guestChatCaption(ap guestAP, includePassphrase bool) string {
	caption := "Guest Wi-Fi: " + ap.SSID + ". Scan to join."
	if includePassphrase && ap.wifiType == "WPA" && ap.passphrase != "" {
		caption += "\nPassword: " + ap.passphrase
	}
	return caption
}

func multipartPNG(w *multipart.Writer, field, filename string, data []byte) error {
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, field, filename))
	h.Set("Content-Type", "image/png")
	part, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	_, err = part.Write(data)
	return err
}

// postChat sends the request and inspects only the status code. The body is read up to a
// cap and discarded; transport errors (which can carry the URL) collapse to a fixed error.
func postChat(client *http.Client, req *http.Request) error {
	resp, err := client.Do(req)
	if err != nil {
		return errChatSendUnreachable
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, chatResponseCap))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return chatRejectedError{status: resp.StatusCode}
	}
	return nil
}

func sendTelegramPhoto(ctx context.Context, client *http.Client, base string, s chatSecret, caption string, img []byte) error {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("chat_id", s.ChatID); err != nil {
		return err
	}
	if err := mw.WriteField("caption", caption); err != nil {
		return err
	}
	if err := multipartPNG(mw, "photo", "guest-wifi-qr.png", img); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/bot"+s.BotToken+"/sendPhoto", &body)
	if err != nil {
		return errChatSendUnreachable
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return postChat(client, req)
}

func sendDiscordWebhook(ctx context.Context, client *http.Client, hookURL, caption string, img []byte) error {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	// allowed_mentions: an SSID such as "@everyone" must not ping the channel.
	payload, err := json.Marshal(map[string]any{"content": caption, "allowed_mentions": map[string]any{"parse": []string{}}})
	if err != nil {
		return err
	}
	if err := mw.WriteField("payload_json", string(payload)); err != nil {
		return err
	}
	if err := multipartPNG(mw, "files[0]", "guest-wifi-qr.png", img); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}
	// wait=true makes Discord answer only after the message is saved, so a 2xx really means
	// sent (without it an unsaved message can still return success). The stored URL has no
	// query (validDiscordWebhook), so appending is safe.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, normalizeDiscordWebhook(hookURL)+"?wait=true", &body)
	if err != nil {
		return errChatSendUnreachable
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return postChat(client, req)
}

// sendToChat re-validates the decrypted credentials, then sends through the right service.
func sendToChat(ctx context.Context, client *http.Client, kind string, s chatSecret, caption string, img []byte) error {
	switch kind {
	case chatKindTelegram:
		if !validTelegramToken(s.BotToken) || !validTelegramChatID(s.ChatID) {
			return errChatSendInvalid
		}
		return sendTelegramPhoto(ctx, client, telegramAPIBase, s, caption, img)
	case chatKindDiscord:
		if !validDiscordWebhook(s.WebhookURL) {
			return errChatSendInvalid
		}
		return sendDiscordWebhook(ctx, client, s.WebhookURL, caption, img)
	}
	return errChatSendInvalid
}

// chatSecretForSend loads one destination and opens its sealed credentials. The caller maps
// the returned status and message, so the shared and personal-pass send paths behave the same.
func (a *app) chatSecretForSend(ctx context.Context, destinationID string) (kind, label string, secret chatSecret, status int, msg string) {
	var disabled bool
	var ciphertext []byte
	err := a.db.QueryRow(ctx, `SELECT kind, label, disabled, secret_ciphertext FROM chat_destinations WHERE id=$1`, destinationID).
		Scan(&kind, &label, &disabled, &ciphertext)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", "", chatSecret{}, http.StatusNotFound, "chat destination not found"
	case err != nil:
		return "", "", chatSecret{}, http.StatusInternalServerError, "could not load the chat destination"
	case disabled:
		return "", "", chatSecret{}, http.StatusConflict, "this chat destination is turned off"
	}
	secret, err = openChatSecret(destinationID, ciphertext)
	if err != nil {
		if errors.Is(err, errEncryptionKeyMissing) || errors.Is(err, errEncryptionKeyInvalid) {
			return "", "", chatSecret{}, http.StatusServiceUnavailable, "server encryption key is not configured"
		}
		return "", "", chatSecret{}, http.StatusInternalServerError, "the stored chat destination could not be decrypted; verify the configured encryption key"
	}
	if (kind == chatKindNtfy || kind == chatKindGotify) && strings.HasPrefix(strings.ToLower(secret.WebhookURL), "http://") {
		return "", "", chatSecret{}, http.StatusUnprocessableEntity, "this destination is not encrypted (http://); a Wi-Fi key is only sent over https"
	}
	return kind, label, secret, 0, ""
}

type guestSendRequest struct {
	DestinationID     string `json:"destination_id"`
	ConfirmLeaves     *bool  `json:"confirm_passphrase_leaves_network"`
	IncludePassphrase bool   `json:"include_passphrase_text"`
}

// sendGuestWifiQR serves POST /api/devices/{id}/guest-wifi/{section}/send.
func (a *app) sendGuestWifiQR(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "send_guest_wifi_q_r") {
		return
	}
	deviceID, section := strings.ToLower(r.PathValue("id")), r.PathValue("section")
	if !validUUID(deviceID) || !uciSectionPattern.MatchString(section) {
		writeError(w, http.StatusBadRequest, "invalid device or network")
		return
	}
	var in guestSendRequest
	if err := decodeJSONBody(w, r, chatBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	in.DestinationID = strings.ToLower(in.DestinationID)
	if !validUUID(in.DestinationID) {
		writeError(w, http.StatusBadRequest, "choose a chat destination")
		return
	}
	if in.ConfirmLeaves == nil || !*in.ConfirmLeaves {
		writeError(w, http.StatusBadRequest, "confirm that the Wi-Fi password leaves your network before sending")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if ok, wait := chatSends.allow(user.ID, time.Now()); !ok {
		secs := int((wait + time.Second - 1) / time.Second)
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeError(w, http.StatusTooManyRequests, "too many chat sends; try again later")
		return
	}

	aps, _, found, err := a.latestGuestAPs(r.Context(), deviceID)
	if err != nil {
		writeGuestLookupError(w, err)
		return
	}
	var ap *guestAP
	for i := range aps {
		if aps[i].Section == section {
			ap = &aps[i]
		}
	}
	if !found || ap == nil {
		writeError(w, http.StatusNotFound, "guest network not found in the latest snapshot")
		return
	}
	if !ap.QRSupported {
		writeError(w, http.StatusUnprocessableEntity, ap.Reason)
		return
	}
	payload, err := guestWifiPayload(*ap)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "a QR code cannot be made for this network")
		return
	}
	img, err := guestQRPNG(payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not generate the QR code")
		return
	}

	kind, label, secret, status, msg := a.chatSecretForSend(r.Context(), in.DestinationID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	includeText := in.IncludePassphrase && ap.wifiType == "WPA"
	ctx, cancel := context.WithTimeout(r.Context(), chatSendTimeout+5*time.Second)
	defer cancel()
	sendErr := sendToChat(ctx, newChatClient(), kind, secret, guestChatCaption(*ap, includeText), img)

	result := "sent"
	if sendErr != nil {
		result = "failed"
	}
	if err := a.auditGuestQRSent(r.Context(), user.ID, deviceID, ap, in.DestinationID, kind, label, includeText, result); err != nil {
		if sendErr == nil {
			writeError(w, http.StatusInternalServerError, "the message was sent, but it could not be recorded in the audit log")
			return
		}
	}
	if sendErr != nil {
		var rej chatRejectedError
		switch {
		case errors.As(sendErr, &rej):
			writeError(w, http.StatusBadGateway, rej.Error())
		case errors.Is(sendErr, errChatSendInvalid):
			writeError(w, http.StatusUnprocessableEntity, sendErr.Error())
		default:
			writeError(w, http.StatusBadGateway, errChatUnreachable)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sent": true, "passphrase_text_included": includeText})
}

// auditGuestQRSent never records the passphrase, token, chat ID, or webhook URL.
func (a *app) auditGuestQRSent(ctx context.Context, userID, deviceID string, ap *guestAP, destID, kind, label string, textIncluded bool, result string) error {
	// A request cancelled by the client must not lose the audit of a send that happened.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	details := map[string]any{
		"section": ap.Section, "ssid": ap.SSID, "network": ap.Network,
		"destination_id": destID, "kind": kind, "label": label,
		"passphrase_text_included": textIncluded, "result": result,
	}
	if err := insertAuditEvent(ctx, tx, userID, "guest_wifi.qr_sent", "device", deviceID, details); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// refuseLocalDial is a net.Dialer Control hook that rejects loopback, link-local,
// unspecified and multicast destinations. Private LAN ranges stay allowed.
func refuseLocalDial(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if forbiddenDestinationIP(net.ParseIP(host)) {
		return errors.New("destination address is not allowed")
	}
	return nil
}

// refuseLinkLocalDial blocks link-local/IMDS and 0.0.0.0/8 addresses at dial time while
// keeping loopback (127.0.0.1, ::1) and private LAN addresses allowed (AUD-037).
func refuseLinkLocalDial(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if forbiddenLinkLocalIP(net.ParseIP(host)) {
		return errors.New("destination address is not allowed")
	}
	return nil
}

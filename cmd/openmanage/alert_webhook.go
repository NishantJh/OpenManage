package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Alert delivery (plan.md Section 1). Two push-service kinds, ntfy and Gotify, reuse the
// chat destination store (sealed secret, admin-only changes, never returned). Monitoring
// may name one destination; a message is sent only when a device's status changes, names
// the device and the new status, and never carries a credential, address or command output.
// The URL is an administrator-supplied egress target (often a LAN server); redirects are
// refused and sends are bounded by chatSendTimeout and a per-device rate limit.

const (
	chatKindNtfy   = "ntfy"
	chatKindGotify = "gotify"
	alertsPerHour  = 6

	localAlertDestination      = "This address points at the OpenManage computer itself, so alerts cannot reach it. Use an address other devices can reach."
	notAllowedAlertDestination = "This address is not allowed. Use an address other devices can reach."
)

var (
	alertSends           = newSendRateLimiter(alertsPerHour, time.Hour)
	errChatSendLocal     = errors.New("the alert destination points at this server")
	pushLookupTimeout    = 2 * time.Second
	pushDestinationCheck = pushDestinationProblem
)

// validPushURL accepts an http(s) URL with a host, no userinfo, query or fragment. For ntfy
// it is the topic URL; for Gotify the server base URL.
func validPushURL(raw string) bool {
	if raw == "" || len(raw) > 300 || strings.ContainsAny(raw, "?#\\ \t\r\n") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Hostname() == "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	return true
}

// forbiddenDestinationIP is the one rule save and send share: a push target may not point at
// this computer or at an address that cannot be routed to another device. Private LAN
// addresses stay allowed because a self-hosted ntfy on 192.168.x.x is the normal case.
func forbiddenDestinationIP(ip net.IP) bool {
	return ip == nil || ip.IsLoopback() || forbiddenLinkLocalIP(ip)
}

// forbiddenLinkLocalIP refuses link-local/IMDS (169.254.0.0/16, fe80::/10), 0.0.0.0/8,
// unspecified, and multicast addresses while allowing loopback and private LAN hosts
// (for co-hosted or LAN Home Assistant / MQTT brokers, AUD-037).
func forbiddenLinkLocalIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 0 {
		return true
	}
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast()
}

// destinationProblem explains why a push target is refused. Loopback and the unspecified
// address point at this computer; link-local, multicast and 0.x addresses cannot be routed
// to another device, so they get the plain "not allowed" wording.
func destinationProblem(ip net.IP) string {
	if ip == nil {
		return notAllowedAlertDestination
	}
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 0 {
		return notAllowedAlertDestination
	}
	if ip.IsLoopback() || ip.IsUnspecified() {
		return localAlertDestination
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return notAllowedAlertDestination
	}
	return ""
}

// pushDestinationProblem describes why a save or a send must refuse this push URL. An IP
// literal is checked directly. A name is resolved once with a short timeout; a name that
// resolves only to forbidden addresses is refused, and a DNS failure is accepted because the
// host may be reachable later.
func pushDestinationProblem(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil {
		return destinationProblem(ip)
	}
	ctx, cancel := context.WithTimeout(context.Background(), pushLookupTimeout)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(addrs) == 0 {
		return ""
	}
	problem := ""
	for _, a := range addrs {
		if !forbiddenDestinationIP(a.IP) {
			return ""
		}
		if problem == "" {
			problem = destinationProblem(a.IP)
		}
	}
	if problem == "" {
		problem = notAllowedAlertDestination
	}
	return problem
}

func validPushToken(s string) bool {
	if len(s) > 200 {
		return false
	}
	for _, r := range s {
		if r <= ' ' || r > '~' {
			return false
		}
	}
	return true
}

func sendPushText(ctx context.Context, client *http.Client, kind string, s chatSecret, title, text string) error {
	if !validPushURL(s.WebhookURL) || !validPushToken(s.Token) {
		return errChatSendInvalid
	}
	if pushDestinationCheck(s.WebhookURL) != "" {
		return errChatSendLocal
	}
	var req *http.Request
	var err error
	switch kind {
	case chatKindNtfy:
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, s.WebhookURL, strings.NewReader(text))
		if err == nil {
			req.Header.Set("Content-Type", "text/plain; charset=utf-8")
			req.Header.Set("Title", title)
			if s.Token != "" {
				req.Header.Set("Authorization", "Bearer "+s.Token)
			}
		}
	case chatKindGotify:
		if s.Token == "" {
			return errChatSendInvalid
		}
		body, merr := json.Marshal(map[string]any{"title": title, "message": text, "priority": 5})
		if merr != nil {
			return merr
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.WebhookURL, "/")+"/message", bytes.NewReader(body))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Gotify-Key", s.Token)
		}
	default:
		return errChatSendInvalid
	}
	if err != nil {
		return errChatSendUnreachable
	}
	return postChat(client, req)
}

// alertDeviceStatus sends one status-change alert for a device. Best effort: a failure is
// logged as a fixed line and never affects the monitoring result.
func (a *app) alertDeviceStatus(ctx context.Context, deviceID, name, prev, status string) {
	if prev == status || status == "error" || prev == "" {
		return
	}
	// Only a change into or out of a bad state alerts.
	bad := func(s string) bool { return s == "offline" || s == "degraded" }
	if !bad(status) && !bad(prev) {
		return
	}
	var dest *string
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	err := a.db.QueryRow(cctx, `SELECT alert_destination_id::text FROM monitoring_settings WHERE id=TRUE`).Scan(&dest)
	cancel()
	if err != nil || dest == nil {
		return
	}
	if ok, _ := alertSends.allow(deviceID, time.Now()); !ok {
		return
	}
	title := "OpenManage: " + name + " " + status
	if !bad(status) {
		title = "OpenManage: " + name + " recovered"
	}
	if err := a.sendAlert(ctx, *dest, title, "Device "+name+" is now "+status+" (was "+prev+")."); err != nil {
		log.Printf("alert not delivered")
	}
}

// sendAlert delivers a message to any destination kind. Disabled destinations are skipped.
func (a *app) sendAlert(ctx context.Context, destID, title, text string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), chatSendTimeout+5*time.Second)
	defer cancel()
	var kind string
	var disabled bool
	var ciphertext []byte
	if err := a.db.QueryRow(ctx, `SELECT kind, disabled, secret_ciphertext FROM chat_destinations WHERE id=$1`, destID).
		Scan(&kind, &disabled, &ciphertext); err != nil || disabled {
		return nil
	}
	secret, err := openChatSecret(destID, ciphertext)
	if err != nil {
		return err
	}
	if kind == chatKindNtfy || kind == chatKindGotify {
		return sendPushText(ctx, newChatClient(), kind, secret, title, text)
	}
	return sendChatText(ctx, newChatClient(), kind, secret, title+": "+text)
}

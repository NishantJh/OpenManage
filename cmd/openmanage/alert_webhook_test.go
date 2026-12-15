package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidPushURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://ntfy.sh/mytopic":   true,
		"http://192.168.1.5:8080/t": true,
		"ftp://x/y":                 false,
		"https://user:pw@ntfy.sh/t": false,
		"https://ntfy.sh/t?auth=x":  false,
		"https://ntfy.sh/t#f":       false,
		"":                          false,
		"https:///nohost":           false,
		"https://ntfy.sh/t u":       false,
	} {
		if got := validPushURL(raw); got != want {
			t.Errorf("%q: got %v want %v", raw, got, want)
		}
	}
}

func TestPushDestinationProblem(t *testing.T) {
	for raw, blocked := range map[string]bool{
		"http://127.0.0.1:8080/t":     true,
		"http://[::1]/t":              true,
		"http://localhost:8080/t":     true,
		"http://169.254.10.1/t":       true,
		"http://0.0.0.0/t":            true,
		"http://192.168.1.5:8080/t":   false,
		"https://not-there.invalid/t": false,
	} {
		got := pushDestinationProblem(raw)
		if (got != "") != blocked {
			t.Errorf("%q: got %q, blocked=%v", raw, got, blocked)
		}
	}
	if _, msg := validateChatSecret(chatKindNtfy, "", "", "http://127.0.0.1:8080/topic", ""); msg != localAlertDestination {
		t.Errorf("save must refuse a loopback address with the clear message, got %q", msg)
	}
	if _, msg := validateChatSecret(chatKindNtfy, "", "", "http://169.254.169.254/topic", ""); msg != notAllowedAlertDestination {
		t.Errorf("save must refuse a link-local address as not allowed, got %q", msg)
	}
	if got := pushDestinationProblem("http://169.254.169.254/t"); got != notAllowedAlertDestination {
		t.Errorf("link-local message = %q", got)
	}
	if got := pushDestinationProblem("http://127.0.0.1:8080/t"); got != localAlertDestination {
		t.Errorf("loopback message = %q", got)
	}
}

func TestValidateChatSecretPush(t *testing.T) {
	if s, m := validateChatSecret(chatKindNtfy, "", "", "https://ntfy.sh/t", ""); m != "" || s.Token != "" {
		t.Errorf("ntfy without token: %q", m)
	}
	if _, m := validateChatSecret(chatKindGotify, "", "", "https://g.lan", ""); m == "" {
		t.Error("gotify needs a token")
	}
	if _, m := validateChatSecret(chatKindNtfy, "x", "", "https://ntfy.sh/t", ""); m == "" {
		t.Error("bot token must be refused")
	}
	if _, m := validateChatSecret(chatKindNtfy, "", "", "https://ntfy.sh/t", "bad token"); m == "" {
		t.Error("token with space must be refused")
	}
	if _, m := validateChatSecret(chatKindTelegram, testBotToken, testChatID, "", "tok"); m == "" {
		t.Error("telegram must refuse a token field")
	}
}

func TestSendPushText(t *testing.T) {
	oldCheck := pushDestinationCheck
	pushDestinationCheck = func(string) string { return "" }
	t.Cleanup(func() { pushDestinationCheck = oldCheck })
	var gotPath, gotAuth, gotTitle, gotKey, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotPath, gotAuth, gotTitle, gotKey, gotBody = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Title"), r.Header.Get("X-Gotify-Key"), string(b)
	}))
	defer srv.Close()
	ctx := context.Background()
	if err := sendPushText(ctx, srv.Client(), chatKindNtfy, chatSecret{WebhookURL: srv.URL + "/topic", Token: "tk"}, "T", "msg"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/topic" || gotAuth != "Bearer tk" || gotTitle != "T" || gotBody != "msg" {
		t.Errorf("ntfy: %q %q %q %q", gotPath, gotAuth, gotTitle, gotBody)
	}
	if err := sendPushText(ctx, srv.Client(), chatKindGotify, chatSecret{WebhookURL: srv.URL + "/", Token: "gk"}, "T", "msg"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/message" || gotKey != "gk" || !strings.Contains(gotBody, `"message":"msg"`) {
		t.Errorf("gotify: %q %q %q", gotPath, gotKey, gotBody)
	}
	if err := sendPushText(ctx, srv.Client(), chatKindGotify, chatSecret{WebhookURL: srv.URL}, "T", "m"); err != errChatSendInvalid {
		t.Errorf("gotify without token: %v", err)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer bad.Close()
	if err := sendPushText(ctx, bad.Client(), chatKindNtfy, chatSecret{WebhookURL: bad.URL}, "T", "m"); err == nil {
		t.Error("401 must be an error")
	}
}

func TestAlertDeviceStatusSendsOnChange(t *testing.T) {
	// The test server is on loopback, which the real client refuses; use a plain transport and
	// skip the save-time local check for this one test.
	oldTransport := chatTransport
	chatTransport = http.DefaultTransport.(*http.Transport).Clone()
	oldCheck := pushDestinationCheck
	pushDestinationCheck = func(string) string { return "" }
	t.Cleanup(func() { chatTransport = oldTransport; pushDestinationCheck = oldCheck })
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.Header.Get("Title"))
	}))
	defer srv.Close()
	var dest string
	if err := a.db.QueryRow(ctx, `INSERT INTO chat_destinations(kind,label,secret_ciphertext) VALUES('ntfy','n','\x00') RETURNING id::text`).Scan(&dest); err != nil {
		t.Fatal(err)
	}
	sealed, err := sealChatSecret(dest, chatSecret{WebhookURL: srv.URL + "/t"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE chat_destinations SET secret_ciphertext=$2 WHERE id=$1`, dest, sealed); err != nil {
		t.Fatal(err)
	}
	a.alertDeviceStatus(ctx, "d1", "AP1", "online", "offline") // no destination set: quiet
	if len(hits) != 0 {
		t.Fatalf("sent without a destination: %v", hits)
	}
	if _, err := a.db.Exec(ctx, `UPDATE monitoring_settings SET alert_destination_id=$1`, dest); err != nil {
		t.Fatal(err)
	}
	a.alertDeviceStatus(ctx, "d1", "AP1", "online", "online")  // no change
	a.alertDeviceStatus(ctx, "d1", "AP1", "unknown", "online") // first sighting
	a.alertDeviceStatus(ctx, "d1", "AP1", "online", "offline")
	a.alertDeviceStatus(ctx, "d1", "AP1", "offline", "online")
	if len(hits) != 2 || !strings.Contains(hits[0], "offline") || !strings.Contains(hits[1], "recovered") {
		t.Fatalf("alerts = %v", hits)
	}
}

func TestMonitorAlertDecision(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		hist []string // newest first
		prev string
		due  bool
	}{
		{"empty", nil, "", false},
		{"one miss", []string{"offline", "online", "online"}, "", false},
		{"two misses", []string{"offline", "offline", "online"}, "online", true},
		{"still down", []string{"offline", "offline", "offline"}, "", false},
		{"recovered after alert", []string{"online", "offline", "offline"}, "offline", true},
		{"blip recovers quietly", []string{"online", "offline", "online"}, "", false},
		{"steady", []string{"online", "online", "online"}, "", false},
	}
	for _, c := range cases {
		prev, due := monitorAlertDecision(c.hist)
		if due != c.due || prev != c.prev {
			t.Errorf("%s: got (%q,%v), want (%q,%v)", c.name, prev, due, c.prev, c.due)
		}
	}
}

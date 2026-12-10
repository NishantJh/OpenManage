package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"rsc.io/qr"
)

const (
	testBotToken   = "123456789:AAEhBOweik6ad9r_QXMENQjcrOZnWg8CtdM"
	testChatID     = "-1001234567890"
	testWebhookID  = "123456789012345678"
	testWebhookTok = "sentinelWebhookTokenABCDEFGHIJ_-"
	testPassphrase = "sentinel-passphrase-123"
)

func testWebhookURL() string {
	return "https://discord.com/api/webhooks/" + testWebhookID + "/" + testWebhookTok
}

func TestValidTelegramToken(t *testing.T) {
	good := []string{testBotToken, "12345:" + strings.Repeat("a", 30), "123456789012345:" + strings.Repeat("A_-", 21)}
	bad := []string{"", "1234:" + strings.Repeat("a", 30), "123456789:" + strings.Repeat("a", 29), "123456789:" + strings.Repeat("a", 65),
		"abcde:" + strings.Repeat("a", 30), "123456789:" + strings.Repeat("a", 29) + "!", testBotToken + "\n", " " + testBotToken,
		"1234567890123456:" + strings.Repeat("a", 30), "../" + testBotToken}
	for _, s := range good {
		if !validTelegramToken(s) {
			t.Errorf("rejected %q", s)
		}
	}
	for _, s := range bad {
		if validTelegramToken(s) {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestValidTelegramChatID(t *testing.T) {
	for _, s := range []string{"123", "-1001234567890", "@mychannel", "@a_b_c_d_e", "12345678901234567890"} {
		if !validTelegramChatID(s) {
			t.Errorf("rejected %q", s)
		}
	}
	for _, s := range []string{"", "-", "--1", "1.5", "@abc", "@" + strings.Repeat("a", 33), "mychannel", "123456789012345678901", "12 3", "@bad-name", "1\n"} {
		if validTelegramChatID(s) {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestValidDiscordWebhook(t *testing.T) {
	tok := testWebhookTok
	ok := func(host string) string { return "https://" + host + "/api/webhooks/" + testWebhookID + "/" + tok }
	for _, s := range []string{ok("discord.com"), ok("discordapp.com"), ok("ptb.discord.com"), ok("canary.discordapp.com")} {
		if !validDiscordWebhook(s) {
			t.Errorf("rejected %q", s)
		}
	}
	bad := []string{
		"", strings.Replace(ok("discord.com"), "https", "http", 1), ok("example.com"), ok("evil.discord.com"),
		ok("discord.com.evil.com"), ok("discord.com:443"), ok("discord.com:"), ok("discord.com:8443"),
		ok("user@discord.com"), ok("user:pw@discord.com"), ok("discord.com") + "?wait=true", ok("discord.com") + "#x",
		ok("discord.com") + "?", ok("DISCORD.com.evil.test"), ok("discord.com") + "/extra",
		"https://discord.com/api/webhooks/../../" + testWebhookID + "/" + tok,
		"https://discord.com/api/webhooks/" + testWebhookID + "/../" + tok,
		"https://discord.com/api/webhooks/" + testWebhookID + "/%2e%2e" + tok,
		"https://discord.com/api/webhooks/abc/" + tok, "https://discord.com/api/webhooks/" + testWebhookID + "/short",
		"https://discord.com/api/webhooks/" + testWebhookID + "/" + strings.Repeat("a", 101),
		"https://discord.com/api/v9/webhooks/" + testWebhookID + "/" + tok,
		"https://discord.com\\@evil.com/api/webhooks/" + testWebhookID + "/" + tok,
		" " + ok("discord.com"), ok("discord.com") + "\n", "//discord.com/api/webhooks/" + testWebhookID + "/" + tok,
		"javascript:alert(1)", "https:discord.com/api/webhooks/" + testWebhookID + "/" + tok,
	}
	for _, s := range bad {
		if validDiscordWebhook(s) {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestValidChatLabel(t *testing.T) {
	for _, s := range []string{"Family", "Café 1", strings.Repeat("é", 60)} {
		if !validChatLabel(s) {
			t.Errorf("rejected %q", s)
		}
	}
	for _, s := range []string{"", " pad", "pad ", "a\nb", "a\x00b", strings.Repeat("a", 61), "bad\xff"} {
		if validChatLabel(s) {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestValidateChatSecretErrorsDoNotEchoInput(t *testing.T) {
	_, msg := validateChatSecret("telegram", "sentinel-bad-token", testChatID, "", "")
	_, msg2 := validateChatSecret("discord", "", "", "http://sentinel.example/x", "")
	for _, m := range []string{msg, msg2} {
		if m == "" || strings.Contains(m, "sentinel") {
			t.Fatalf("message %q", m)
		}
	}
	if _, m := validateChatSecret("telegram", testBotToken, testChatID, testWebhookURL(), ""); m == "" {
		t.Error("telegram with webhook accepted")
	}
	if _, m := validateChatSecret("irc", "", "", "", ""); m == "" {
		t.Error("unknown kind accepted")
	}
}

func TestGuestQRPNGDecodes(t *testing.T) {
	payload, err := guestWifiPayload(guestAP{SSID: "Guest", passphrase: testPassphrase, QRSupported: true, wifiType: "WPA"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := guestQRPNG(payload)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	code, _ := qr.Encode(payload, qr.M)
	want := (code.Size + 8) * 8
	if b := img.Bounds(); b.Dx() != want || b.Dy() != want {
		t.Fatalf("size %v, want %d", b, want)
	}
	r, _, _, _ := img.At(0, 0).RGBA() // quiet zone is white
	if r != 0xffff {
		t.Error("corner is not white")
	}
	// Finder pattern: the module at (0,0) is dark, 8 px per module after the quiet zone.
	if r, _, _, _ := img.At(4*8+3, 4*8+3).RGBA(); r != 0 || !code.Black(0, 0) {
		t.Error("first module is not dark")
	}
}

func TestGuestChatCaption(t *testing.T) {
	wpa := guestAP{SSID: "Guest", passphrase: testPassphrase, wifiType: "WPA"}
	if got := guestChatCaption(wpa, false); got != "Guest Wi-Fi: Guest. Scan to join." || strings.Contains(got, testPassphrase) {
		t.Errorf("without passphrase: %q", got)
	}
	if got := guestChatCaption(wpa, true); !strings.HasPrefix(got, "Guest Wi-Fi: Guest. Scan to join.") || !strings.Contains(got, testPassphrase) {
		t.Errorf("with passphrase: %q", got)
	}
	open := guestAP{SSID: "Open", wifiType: "nopass", passphrase: "ignored"}
	if got := guestChatCaption(open, true); strings.Contains(got, "ignored") {
		t.Errorf("open network caption: %q", got)
	}
}

type captured struct {
	path   string
	fields map[string]string
	file   []byte
	ctype  string
}

func parseMultipart(t *testing.T, r *http.Request) captured {
	t.Helper()
	mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/form-data" {
		t.Fatalf("content type %q", r.Header.Get("Content-Type"))
	}
	c := captured{path: r.URL.Path, fields: map[string]string{}}
	mr := multipart.NewReader(r.Body, params["boundary"])
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(p)
		if p.FileName() != "" {
			c.file, c.ctype = data, p.Header.Get("Content-Type")
			c.fields["file:"+p.FormName()] = p.FileName()
		} else {
			c.fields[p.FormName()] = string(data)
		}
	}
	return c
}

func tlsChatServer(t *testing.T, h http.HandlerFunc) (*httptest.Server, *http.Client) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	old := chatTransport
	chatTransport = srv.Client().Transport
	t.Cleanup(func() { chatTransport = old })
	return srv, newChatClient()
}

func TestSendTelegramPhotoBuildsRequest(t *testing.T) {
	var got captured
	srv, client := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = parseMultipart(t, r)
		if r.Method != http.MethodPost {
			t.Errorf("method %s", r.Method)
		}
		w.Write([]byte(`{"ok":true}`))
	})
	img := []byte("\x89PNG-fake")
	err := sendTelegramPhoto(context.Background(), client, srv.URL, chatSecret{BotToken: testBotToken, ChatID: testChatID}, "cap", img)
	if err != nil {
		t.Fatal(err)
	}
	if got.path != "/bot"+testBotToken+"/sendPhoto" || got.fields["chat_id"] != testChatID || got.fields["caption"] != "cap" ||
		got.fields["file:photo"] != "guest-wifi-qr.png" || got.ctype != "image/png" || !bytes.Equal(got.file, img) {
		t.Fatalf("request %+v", got)
	}
}

func TestSendDiscordWebhookBuildsRequest(t *testing.T) {
	var got captured
	var query string
	srv, client := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = parseMultipart(t, r)
		query = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
	})
	err := sendDiscordWebhook(context.Background(), client, srv.URL+"/api/webhooks/1/tok", "@everyone hi", []byte("png"))
	if query != "wait=true" {
		t.Fatalf("query %q, want wait=true so Discord confirms the message was saved", query)
	}
	if err != nil {
		t.Fatal(err)
	}
	var pj struct {
		Content string         `json:"content"`
		Allowed map[string]any `json:"allowed_mentions"`
	}
	if err := json.Unmarshal([]byte(got.fields["payload_json"]), &pj); err != nil {
		t.Fatal(err)
	}
	parse, _ := pj.Allowed["parse"].([]any)
	if got.path != "/api/webhooks/1/tok" || pj.Content != "@everyone hi" || parse == nil || len(parse) != 0 ||
		got.fields["file:files[0]"] != "guest-wifi-qr.png" || string(got.file) != "png" {
		t.Fatalf("request %+v payload %+v", got, pj)
	}
}

func TestChatRedirectRefused(t *testing.T) {
	var hits atomic.Int32
	srv, client := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			hits.Add(1)
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	})
	err := sendDiscordWebhook(context.Background(), client, srv.URL+"/api/webhooks/1/sentinel-secret-token", "c", []byte("x"))
	if err != errChatSendUnreachable {
		t.Fatalf("err = %v", err)
	}
	if hits.Load() != 0 {
		t.Fatal("redirect was followed")
	}
	if strings.Contains(err.Error(), "sentinel-secret-token") || strings.Contains(err.Error(), srv.URL) {
		t.Fatalf("error leaks URL: %v", err)
	}
}

func TestChatStatusMappingAndBodyNotEchoed(t *testing.T) {
	for _, code := range []int{400, 401, 403, 404, 429, 500, 502} {
		srv, client := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			w.Write([]byte("sentinel-response-body " + testBotToken))
		})
		err := sendTelegramPhoto(context.Background(), client, srv.URL, chatSecret{BotToken: testBotToken, ChatID: testChatID}, "c", []byte("x"))
		rej, ok := err.(chatRejectedError)
		if !ok || rej.status != code || err.Error() != "the chat service rejected the message (HTTP "+strconv.Itoa(code)+")" {
			t.Fatalf("code %d: err %v", code, err)
		}
		if strings.Contains(err.Error(), "sentinel") || strings.Contains(err.Error(), testBotToken) {
			t.Fatalf("code %d leaks: %v", code, err)
		}
	}
}

func TestChatUnreachableIsFixedError(t *testing.T) {
	srv, client := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {})
	base := srv.URL
	srv.Close()
	err := sendTelegramPhoto(context.Background(), client, base, chatSecret{BotToken: testBotToken, ChatID: testChatID}, "c", []byte("x"))
	if err != errChatSendUnreachable || err.Error() != "could not reach the chat service" {
		t.Fatalf("err = %v", err)
	}
}

func TestChatClientSettings(t *testing.T) {
	c := newChatClient()
	if c.Timeout != 15*time.Second || c.CheckRedirect == nil {
		t.Fatalf("client %+v", c)
	}
	if c.CheckRedirect(nil, nil) == nil {
		t.Error("redirects allowed")
	}
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr.Proxy == nil || (tr.TLSClientConfig != nil && tr.TLSClientConfig.InsecureSkipVerify) {
		t.Errorf("transport %+v", c.Transport)
	}
	if newChatClient().Transport != c.Transport {
		t.Error("newChatClient must reuse one shared http.Transport")
	}
}

func TestSendToChatRevalidatesStoredCredentials(t *testing.T) {
	c := newChatClient()
	for _, tc := range []struct {
		kind string
		s    chatSecret
	}{
		{"telegram", chatSecret{BotToken: "bad", ChatID: testChatID}},
		{"discord", chatSecret{WebhookURL: "http://discord.com/api/webhooks/1/" + testWebhookTok}},
		{"other", chatSecret{}},
	} {
		if err := sendToChat(context.Background(), c, tc.kind, tc.s, "c", nil); err != errChatSendInvalid {
			t.Errorf("%s: %v", tc.kind, err)
		}
	}
}

func chatUserReq(method, id, section, role, body string) *http.Request {
	req := httptest.NewRequest(method, "/", strings.NewReader(body))
	req.SetPathValue("id", id)
	req.SetPathValue("section", section)
	return req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "11111111-1111-4111-8111-111111111111", Role: role}))
}

func TestChatEndpointsRoleChecks(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	a := &app{} // nil db: any lookup would panic
	manage := map[string]func(http.ResponseWriter, *http.Request){
		"create": a.createChatDestination, "update": a.updateChatDestination, "delete": a.deleteChatDestination,
	}
	// Listing is readable by operators (they pick a destination) but not by read-only users.
	for _, role := range []string{"readonly", ""} {
		rec := httptest.NewRecorder()
		a.listChatDestinations(rec, chatUserReq(http.MethodGet, id, "", role, ""))
		if rec.Code != http.StatusForbidden {
			t.Errorf("list as %q: %d", role, rec.Code)
		}
	}
	for _, role := range []string{"readonly", "operator", ""} {
		for name, h := range manage {
			rec := httptest.NewRecorder()
			h(rec, chatUserReq(http.MethodPost, id, "", role, "{}"))
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s as %q: %d", name, role, rec.Code)
			}
		}
	}
	for _, role := range []string{"readonly", ""} {
		rec := httptest.NewRecorder()
		a.sendGuestWifiQR(rec, chatUserReq(http.MethodPost, id, "gw0", role, "{}"))
		if rec.Code != http.StatusForbidden {
			t.Errorf("send as %q: %d", role, rec.Code)
		}
	}
}

func TestSendRequiresConfirmation(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	a := &app{}
	for _, body := range []string{
		`{"destination_id":"` + id + `"}`,
		`{"destination_id":"` + id + `","confirm_passphrase_leaves_network":false}`,
		`{"destination_id":"` + id + `","confirm_passphrase_leaves_network":"true"}`,
		`{"destination_id":"` + id + `","confirm_passphrase_leaves_network":null}`,
		`{"destination_id":"bad","confirm_passphrase_leaves_network":true}`,
		`{"confirm_passphrase_leaves_network":true,"unknown":1}`,
		``,
	} {
		for _, role := range []string{"admin", "operator"} {
			rec := httptest.NewRecorder()
			a.sendGuestWifiQR(rec, chatUserReq(http.MethodPost, id, "gw0", role, body))
			if rec.Code != http.StatusBadRequest {
				t.Errorf("%s body %q: %d", role, body, rec.Code)
			}
		}
	}
}

func TestSendRateLimit(t *testing.T) {
	l := newSendRateLimiter(10, time.Hour)
	now := time.Now()
	for i := 0; i < 10; i++ {
		if ok, _ := l.allow("u1", now.Add(time.Duration(i)*time.Minute)); !ok {
			t.Fatalf("send %d refused", i)
		}
	}
	ok, wait := l.allow("u1", now.Add(11*time.Minute))
	if ok || wait != 49*time.Minute {
		t.Fatalf("ok=%v wait=%v", ok, wait)
	}
	if ok, _ := l.allow("u2", now); !ok {
		t.Error("other user limited")
	}
	if ok, _ := l.allow("u1", now.Add(61*time.Minute)); !ok {
		t.Error("window did not slide")
	}

	// Handler maps the limit to 429 with Retry-After, before any database access.
	old := chatSends
	chatSends = newSendRateLimiter(10, time.Hour)
	t.Cleanup(func() { chatSends = old })
	const dev = "00000000-0000-4000-8000-000000000001"
	for i := 0; i < 10; i++ {
		chatSends.allow("11111111-1111-4111-8111-111111111111", time.Now())
	}
	rec := httptest.NewRecorder()
	(&app{}).sendGuestWifiQR(rec, chatUserReq(http.MethodPost, dev, "gw0", "operator",
		`{"destination_id":"`+dev+`","confirm_passphrase_leaves_network":true}`))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("got %d %v", rec.Code, rec.Header())
	}
}

// ---- PostgreSQL-backed tests ----

func seedGuestSnapshot(t *testing.T, db *pgxpool.Pool, deviceID string, rawKey []byte) {
	t.Helper()
	export := `package network

config interface 'guest'
	option proto 'static'

package wireless

config wifi-iface 'gw0'
	option device 'radio0'
	option mode 'ap'
	option network 'guest'
	option ssid 'Guest'
	option encryption 'psk2'
	option key '` + testPassphrase + `'
`
	ct, err := sealSecret(rawKey, []byte(export), configSnapshotAAD(deviceID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(context.Background(), `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext) VALUES($1,'d',1,1,$2)`, deviceID, ct); err != nil {
		t.Fatal(err)
	}
}

func chatReq(method, path, id, role, userID, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.SetPathValue("id", id)
	req.SetPathValue("section", "gw0")
	return req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: role}))
}

func TestChatDestinationsEndToEnd(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, adminID := seedDeviceAndUser(t, db)
	rawKey := []byte("01234567890123456789012345678901")
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(rawKey))
	seedGuestSnapshot(t, db, deviceID, rawKey)
	old := chatSends
	chatSends = newSendRateLimiter(10, time.Hour)
	t.Cleanup(func() { chatSends = old })
	ctx := context.Background()
	a := &app{db: db}

	// Create: the secret is stored only as ciphertext.
	rec := httptest.NewRecorder()
	a.createChatDestination(rec, chatReq("POST", "/", "", "admin", adminID,
		`{"kind":"telegram","label":"Family","bot_token":"`+testBotToken+`","chat_id":"`+testChatID+`"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var created chatDestination
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if strings.Contains(rec.Body.String(), testBotToken) || strings.Contains(rec.Body.String(), testChatID) {
		t.Fatal("create response leaks the secret")
	}
	var row string
	if err := db.QueryRow(ctx, `SELECT chat_destinations::text FROM chat_destinations WHERE id=$1`, created.ID).Scan(&row); err != nil {
		t.Fatal(err)
	}
	var ct []byte
	if err := db.QueryRow(ctx, `SELECT secret_ciphertext FROM chat_destinations WHERE id=$1`, created.ID).Scan(&ct); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{testBotToken, testChatID, "AAEhBOweik6ad9r"} {
		if strings.Contains(row, s) || bytes.Contains(ct, []byte(s)) {
			t.Fatalf("row stores %q in clear", s)
		}
	}
	if _, err := openSecret(rawKey, ct, chatDestinationAAD("00000000-0000-4000-8000-000000000009")); err == nil {
		t.Error("ciphertext opens under another destination's AAD")
	}

	// GET never returns it.
	rec = httptest.NewRecorder()
	a.listChatDestinations(rec, chatReq("GET", "/", "", "operator", adminID, ""))
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "Family") || strings.Contains(body, testBotToken) || strings.Contains(body, testChatID) ||
		strings.Contains(body, "secret") || strings.Contains(body, "AAEhB") {
		t.Fatalf("list: %d %s", rec.Code, body)
	}

	// Send to a fake Telegram (TLS test server) as an operator.
	var got captured
	srv, _ := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = parseMultipart(t, r)
		w.Write([]byte(`{"ok":true}`))
	})
	oldBase := telegramAPIBase
	telegramAPIBase = srv.URL
	t.Cleanup(func() { telegramAPIBase = oldBase })
	sendBody := `{"destination_id":"` + created.ID + `","confirm_passphrase_leaves_network":true,"include_passphrase_text":false}`
	rec = httptest.NewRecorder()
	a.sendGuestWifiQR(rec, chatReq("POST", "/", deviceID, "operator", adminID, sendBody))
	if rec.Code != 200 {
		t.Fatalf("send: %d %s", rec.Code, rec.Body.String())
	}
	if got.path != "/bot"+testBotToken+"/sendPhoto" || got.fields["chat_id"] != testChatID ||
		got.fields["caption"] != "Guest Wi-Fi: Guest. Scan to join." {
		t.Fatalf("telegram request %+v", got)
	}
	if _, err := png.Decode(bytes.NewReader(got.file)); err != nil {
		t.Fatalf("sent image is not a PNG: %v", err)
	}

	// With text requested the caption carries the passphrase.
	rec = httptest.NewRecorder()
	a.sendGuestWifiQR(rec, chatReq("POST", "/", deviceID, "admin", adminID,
		`{"destination_id":"`+created.ID+`","confirm_passphrase_leaves_network":true,"include_passphrase_text":true}`))
	if rec.Code != 200 || !strings.Contains(got.fields["caption"], testPassphrase) {
		t.Fatalf("send with text: %d %q", rec.Code, got.fields["caption"])
	}

	// A rejected send is audited as failed and returns only the fixed message.
	srv2, _ := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		w.Write([]byte("sentinel-body " + testBotToken))
	})
	telegramAPIBase = srv2.URL
	rec = httptest.NewRecorder()
	a.sendGuestWifiQR(rec, chatReq("POST", "/", deviceID, "admin", adminID, sendBody))
	if rec.Code != http.StatusBadGateway || strings.TrimSpace(rec.Body.String()) != `{"error":"the chat service rejected the message (HTTP 403)"}` {
		t.Fatalf("failed send: %d %s", rec.Code, rec.Body.String())
	}

	// Audit rows hold no secret, passphrase, chat id, or URL.
	rows, err := db.Query(ctx, `SELECT action, details::text FROM audit_events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	actions := map[string][]string{}
	for rows.Next() {
		var action, details string
		if err := rows.Scan(&action, &details); err != nil {
			t.Fatal(err)
		}
		actions[action] = append(actions[action], details)
		for _, s := range []string{testBotToken, "AAEhBOweik6ad9r", testChatID, testPassphrase, "http", "WIFI:", "sentinel"} {
			if strings.Contains(details, s) {
				t.Errorf("audit %s contains %q: %s", action, s, details)
			}
		}
	}
	sent := actions["guest_wifi.qr_sent"]
	if len(actions["chat_destination.create"]) != 1 || len(sent) != 3 {
		t.Fatalf("audit actions %v", actions)
	}
	if !strings.Contains(sent[0], `"passphrase_text_included": false`) || !strings.Contains(sent[0], `"result": "sent"`) ||
		!strings.Contains(sent[1], `"passphrase_text_included": true`) || !strings.Contains(sent[2], `"result": "failed"`) ||
		!strings.Contains(sent[0], created.ID) || !strings.Contains(sent[0], "Family") {
		t.Fatalf("send audits: %v", sent)
	}

	// Disable blocks sending; rename keeps the secret; replacing the secret changes it.
	rec = httptest.NewRecorder()
	a.updateChatDestination(rec, chatReq("PATCH", "/", created.ID, "admin", adminID, `{"disabled":true,"label":"Family 2"}`))
	if rec.Code != 200 {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	a.sendGuestWifiQR(rec, chatReq("POST", "/", deviceID, "admin", adminID, sendBody))
	if rec.Code != http.StatusConflict {
		t.Fatalf("send to disabled: %d", rec.Code)
	}
	newTok := "987654321:BBEhBOweik6ad9r_QXMENQjcrOZnWg8CtdM"
	rec = httptest.NewRecorder()
	a.updateChatDestination(rec, chatReq("PATCH", "/", created.ID, "admin", adminID,
		`{"disabled":false,"bot_token":"`+newTok+`","chat_id":"@newchannel"}`))
	if rec.Code != 200 {
		t.Fatalf("replace: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	a.updateChatDestination(rec, chatReq("PATCH", "/", created.ID, "admin", adminID, `{"webhook_url":"`+testWebhookURL()+`"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("webhook on telegram: %d", rec.Code)
	}
	var s chatSecret
	if err := db.QueryRow(ctx, `SELECT secret_ciphertext FROM chat_destinations WHERE id=$1`, created.ID).Scan(&ct); err != nil {
		t.Fatal(err)
	}
	if s, err = openChatSecret(created.ID, ct); err != nil || s.BotToken != newTok || s.ChatID != "@newchannel" {
		t.Fatalf("secret not replaced: %v", err)
	}

	// Discord create rejects a bad URL and accepts a good one; delete removes the row.
	rec = httptest.NewRecorder()
	a.createChatDestination(rec, chatReq("POST", "/", "", "admin", adminID, `{"kind":"discord","label":"D","webhook_url":"http://discord.com/api/webhooks/1/`+testWebhookTok+`"}`))
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), testWebhookTok) {
		t.Fatalf("bad discord: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	a.createChatDestination(rec, chatReq("POST", "/", "", "admin", adminID, `{"kind":"discord","label":"D","webhook_url":"`+testWebhookURL()+`"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("discord: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	a.deleteChatDestination(rec, chatReq("DELETE", "/", created.ID, "admin", adminID, ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	a.deleteChatDestination(rec, chatReq("DELETE", "/", created.ID, "admin", adminID, ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("delete again: %d", rec.Code)
	}
	var n int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE details::text ~ 'discord.com|webhook|bot_token'`).Scan(&n)
	if n != 0 {
		t.Errorf("%d audit rows mention a URL or credential field", n)
	}
}

func TestChatDestinationMigrationAppliesTwice(t *testing.T) {
	db := newEnrollmentTestDB(t) // applies every migration once
	if err := applyMigrations(context.Background(), db); err != nil {
		t.Fatalf("re-applying migrations: %v", err)
	}
	var n int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM chat_destinations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
}

func TestDiscordLegacyHostIsNormalised(t *testing.T) {
	const path = "/api/webhooks/123456789/abcdefghijklmnopqrstuvwxyz_-0123"
	for in, want := range map[string]string{
		"https://discordapp.com" + path:        "https://discord.com" + path,
		"https://ptb.discordapp.com" + path:    "https://ptb.discord.com" + path,
		"https://canary.discordapp.com" + path: "https://canary.discord.com" + path,
		"https://discord.com" + path:           "https://discord.com" + path,
	} {
		s, msg := validateChatSecret(chatKindDiscord, "", "", in, "")
		if msg != "" || s.WebhookURL != want {
			t.Errorf("%s: got %q (%s), want %q", in, s.WebhookURL, msg, want)
		}
		if !validDiscordWebhook(s.WebhookURL) {
			t.Errorf("normalised URL %q no longer validates", s.WebhookURL)
		}
	}
}

// TestChatDestinationCapUnderConcurrency fires parallel creates at the edge of the cap: the
// table lock must let exactly one through.
func TestChatDestinationCapUnderConcurrency(t *testing.T) {
	db := newEnrollmentTestDB(t)
	_, adminID := seedDeviceAndUser(t, db)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	ctx := context.Background()
	for i := 0; i < maxChatDestinations-1; i++ {
		if _, err := db.Exec(ctx, `INSERT INTO chat_destinations(kind,label,secret_ciphertext) VALUES('telegram','x','\x00')`); err != nil {
			t.Fatal(err)
		}
	}
	a := &app{db: db}
	const racers = 6
	codes := make(chan int, racers)
	var wg sync.WaitGroup
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			a.createChatDestination(rec, chatReq("POST", "/", "", "admin", adminID,
				`{"kind":"telegram","label":"Race","bot_token":"`+testBotToken+`","chat_id":"`+testChatID+`"}`))
			codes <- rec.Code
		}()
	}
	wg.Wait()
	close(codes)
	created := 0
	for c := range codes {
		if c == http.StatusCreated {
			created++
		} else if c != http.StatusConflict {
			t.Fatalf("unexpected status %d", c)
		}
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM chat_destinations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if created != 1 || n != maxChatDestinations {
		t.Fatalf("created %d, rows %d; want 1 and %d", created, n, maxChatDestinations)
	}
}

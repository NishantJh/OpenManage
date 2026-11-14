package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	botTestChatID     = int64(-1009876543210)
	botTestChatIDText = "-1009876543210"
)

func TestParseGuestBotCommand(t *testing.T) {
	cases := []struct {
		text string
		ok   bool
		args string
	}{
		{"/guestqr", true, ""},
		{"/guestqr 2h", true, "2h"},
		{"/guestqr@OpenManageBot 30m Guests", true, "30m Guests"},
		{"  /guestqr   Guests  ", true, "Guests"},
		{"/GuestQR 2h", true, "2h"},
		{"/start", false, ""},
		{"hello", false, ""},
		{"/guestqr2h", false, ""},
		{"", false, ""},
	}
	for _, c := range cases {
		args, ok := parseGuestBotCommand(c.text)
		if ok != c.ok || strings.Join(args, " ") != c.args {
			t.Errorf("%q: ok=%v args=%q, want ok=%v args=%q", c.text, ok, strings.Join(args, " "), c.ok, c.args)
		}
	}
}

func TestParseGuestBotArgs(t *testing.T) {
	lifetime, wantKey, ssid, msg := parseGuestBotArgs(nil)
	if lifetime != 0 || wantKey || ssid != "" || msg != "" {
		t.Fatalf("empty: %v %v %q %q", lifetime, wantKey, ssid, msg)
	}
	lifetime, wantKey, ssid, msg = parseGuestBotArgs([]string{"2h"})
	if lifetime != 2*time.Hour || !wantKey || ssid != "" || msg != "" {
		t.Fatalf("2h: %v %v %q %q", lifetime, wantKey, ssid, msg)
	}
	lifetime, wantKey, ssid, msg = parseGuestBotArgs([]string{"30m", "Family", "Guest"})
	if lifetime != 30*time.Minute || !wantKey || ssid != "Family Guest" || msg != "" {
		t.Fatalf("30m: %v %v %q %q", lifetime, wantKey, ssid, msg)
	}
	lifetime, wantKey, ssid, msg = parseGuestBotArgs([]string{"Family", "Guest"})
	if lifetime != 0 || wantKey || ssid != "Family Guest" || msg != "" {
		t.Fatalf("ssid: %v %v %q %q", lifetime, wantKey, ssid, msg)
	}
	for _, bad := range []string{"721h", "9m", "0m"} {
		if _, _, _, msg := parseGuestBotArgs([]string{bad}); msg == "" {
			t.Errorf("%q was accepted", bad)
		}
	}
	if _, wantKey, ssid, msg := parseGuestBotArgs([]string{"tomorrow"}); wantKey || ssid != "tomorrow" || msg != "" {
		t.Errorf("tomorrow: %v %q %q", wantKey, ssid, msg)
	}
}

func TestMaskBotChatID(t *testing.T) {
	cases := map[string]string{
		"-1001234567890": "***7890",
		"12345":          "***2345",
		"1234":           "****",
		"-1":             "****",
	}
	for in, want := range cases {
		if got := maskBotChatID(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestChooseBotGuestCandidate(t *testing.T) {
	one := botGuestCandidate{DeviceName: "AP1", AP: guestAP{SSID: "Guests"}}
	other := botGuestCandidate{DeviceName: "AP2", AP: guestAP{SSID: "Visitors"}}
	if got, msg := chooseBotGuestCandidate([]botGuestCandidate{one}, "", false); msg != "" || got.AP.SSID != "Guests" {
		t.Fatalf("one: %+v %q", got, msg)
	}
	if _, msg := chooseBotGuestCandidate([]botGuestCandidate{one, other}, "", false); !strings.Contains(msg, "Guests") || !strings.Contains(msg, "Visitors") {
		t.Fatalf("list: %q", msg)
	}
	if got, msg := chooseBotGuestCandidate([]botGuestCandidate{one, other}, "Visitors", false); msg != "" || got.AP.SSID != "Visitors" {
		t.Fatalf("match: %+v %q", got, msg)
	}
	dup := botGuestCandidate{DeviceName: "AP2", AP: guestAP{SSID: "Guests"}}
	if _, msg := chooseBotGuestCandidate([]botGuestCandidate{one, dup}, "Guests", false); !strings.Contains(msg, "more than one device") {
		t.Fatalf("duplicate: %q", msg)
	}
	if _, msg := chooseBotGuestCandidate(nil, "", true); !strings.Contains(msg, "WPA2-PSK") {
		t.Fatalf("none: %q", msg)
	}
}

func TestTelegramBotGetUpdates(t *testing.T) {
	var gotPath, gotMethod, gotBody string
	body := `{"ok":true,"result":[
		{"update_id":41,"message":{"message_id":1,"date":1700000000,"text":"/guestqr 2h","chat":{"id":-1001,"type":"group"},"from":{"id":42}}},
		{"update_id":42,"message":{"message_id":2,"date":1700000001,"text":"hi","chat":{"id":7,"type":"private"}}},
		{"update_id":43,"channel_post":{"chat":{"id":-2,"type":"channel"},"text":"ignored"}}
	]}`
	srv, _ := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})
	old := telegramAPIBase
	telegramAPIBase = srv.URL
	t.Cleanup(func() { telegramAPIBase = old })

	updates, err := telegramBotGetUpdates(context.Background(), newGuestBotClient(), telegramAPIBase, testBotToken, 40)
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 3 || updates[0].UpdateID != 41 || updates[1].UpdateID != 42 || updates[2].Message != nil {
		t.Fatalf("updates: %+v", updates)
	}
	if updates[0].Message == nil || updates[0].Message.Text != "/guestqr 2h" || updates[0].Message.Chat.ID != -1001 || updates[0].Message.Chat.Type != "group" {
		t.Fatalf("first message: %+v", updates[0].Message)
	}
	if gotMethod != http.MethodPost || gotPath != "/bot"+testBotToken+"/getUpdates" {
		t.Fatalf("request %s %s", gotMethod, gotPath)
	}
	for _, s := range []string{"offset=40", "timeout=25", "limit=100", "allowed_updates=", "message"} {
		if !strings.Contains(gotBody, s) {
			t.Errorf("body missing %s: %s", s, gotBody)
		}
	}

	srv2, _ := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("sentinel " + testBotToken))
	})
	telegramAPIBase = srv2.URL
	if _, err := telegramBotGetUpdates(context.Background(), newGuestBotClient(), telegramAPIBase, testBotToken, 0); err != errBotTokenRejected {
		t.Fatalf("401: %v", err)
	}

	srv3, _ := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
	})
	telegramAPIBase = srv3.URL
	if _, err := telegramBotGetUpdates(context.Background(), newGuestBotClient(), telegramAPIBase, testBotToken, 0); err != errBotWebhook {
		t.Fatalf("409: %v", err)
	}

	srv4, _ := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not json " + testBotToken))
	})
	telegramAPIBase = srv4.URL
	if _, err := telegramBotGetUpdates(context.Background(), newGuestBotClient(), telegramAPIBase, testBotToken, 0); err != errBotUnreachable {
		t.Fatalf("bad body: %v", err)
	}
}

func TestSendTelegramMessage(t *testing.T) {
	var path, form string
	srv, _ := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = r.ParseForm()
		form = r.PostForm.Encode()
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	old := telegramAPIBase
	telegramAPIBase = srv.URL
	t.Cleanup(func() { telegramAPIBase = old })
	if err := sendTelegramMessage(context.Background(), newGuestBotClient(), telegramAPIBase, testBotToken, -1001, "hello <not markup>"); err != nil {
		t.Fatal(err)
	}
	if path != "/bot"+testBotToken+"/sendMessage" {
		t.Fatalf("path %s", path)
	}
	for _, s := range []string{"chat_id=-1001", "text=hello", "disable_web_page_preview=true"} {
		if !strings.Contains(form, s) {
			t.Errorf("form missing %s: %s", s, form)
		}
	}
}

// dbGuestBotApp builds a PostgreSQL-backed app with one device, a guest snapshot, and a fake
// key-file device. DB tests skip without OPENMANAGE_TEST_DATABASE_URL.
func dbGuestBotApp(t *testing.T) (*app, string, string, *fakePSKDevice) {
	t.Helper()
	db := newEnrollmentTestDB(t)
	deviceID, adminID := seedDeviceAndUser(t, db)
	rawKey := []byte("01234567890123456789012345678901")
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(rawKey))
	export := `package network

config interface 'guest'
	option proto 'static'
	option ipaddr '192.168.2.1'
	option netmask '255.255.255.0'

package wireless

config wifi-iface 'guest2g'
	option device 'radio0'
	option mode 'ap'
	option ssid 'Guests'
	option encryption 'psk2'
	option key 'guestpass123'
	option network 'guest'
	option ieee80211w '0'
	option wpa_psk_file '/etc/hostapd/om-guest.psk'

config wifi-iface 'guest5g'
	option device 'radio1'
	option mode 'ap'
	option ssid 'Guests'
	option encryption 'psk2'
	option key 'guestpass123'
	option network 'guest'
	option ieee80211w '0'
	option wpa_psk_file '/etc/hostapd/om-guest.psk'
`
	ct, err := sealSecret(rawKey, []byte(export), configSnapshotAAD(deviceID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(context.Background(), `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext)
		VALUES($1,'d',$2,1,$3)`, deviceID, len(export), ct); err != nil {
		t.Fatal(err)
	}
	f := newFakePSK("/etc/hostapd/om-guest.psk", "")
	open := startFakeSSH(t, fakeGuestIface(f, `{"radio0":{"interfaces":[{"section":"guest2g","ifname":"phy0-guest"}]}}`))
	a := &app{db: db, guestBot: newGuestBotManager()}
	a.guestPassDeps = func(context.Context, string) (pskDeps, string) { return pskDeps{open: open}, "" }
	return a, deviceID, adminID, f
}

func TestGuestBotCommandEndToEnd(t *testing.T) {
	t.Setenv("OPENMANAGE_GUEST_PASS_KEYS", "1")
	a, deviceID, adminID, f := dbGuestBotApp(t)
	ctx := context.Background()

	// Create a Telegram destination that accepts commands, then allowlist one chat.
	rec := httptest.NewRecorder()
	a.createChatDestination(rec, chatReq("POST", "/", "", "admin", adminID,
		`{"kind":"telegram","label":"Family","bot_token":"`+testBotToken+`","chat_id":"`+testChatID+`","accept_commands":true}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create destination: %d %s", rec.Code, rec.Body.String())
	}
	var dest chatDestination
	if err := json.Unmarshal(rec.Body.Bytes(), &dest); err != nil {
		t.Fatal(err)
	}
	if !dest.AcceptCommands {
		t.Fatal("accept_commands was not saved")
	}
	req := chatReq("POST", "/", "", "admin", adminID, `{"chat_id":"`+botTestChatIDText+`","role":"qr_and_create","label":"Family chat"}`)
	req.SetPathValue("destination", dest.ID)
	rec = httptest.NewRecorder()
	a.createBotChatRole(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add chat: %d %s", rec.Code, rec.Body.String())
	}
	var stored []byte
	if err := a.db.QueryRow(ctx, `SELECT chat_id_ciphertext FROM bot_chat_roles WHERE destination_id=$1`, dest.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), botTestChatIDText) {
		t.Fatal("chat ID stored in clear")
	}
	var createdRole botChatRoleView
	if err := json.Unmarshal(rec.Body.Bytes(), &createdRole); err != nil {
		t.Fatal(err)
	}
	roleID := createdRole.ID

	token, loadedRoles, keyText, err := a.loadGuestBotDestination(ctx, dest.ID)
	if err != nil || token != testBotToken || loadedRoles[botTestChatIDText] != "qr_and_create" || keyText {
		t.Fatalf("load destination: token=%q roles=%v keyText=%v err=%v", token, loadedRoles, keyText, err)
	}
	// The 2.4 and 5 GHz sections of one guest network are one choice, not two.
	cands, err := a.botGuestCandidates(ctx, false)
	if err != nil || len(cands) != 1 || cands[0].AP.SSID != "Guests" {
		t.Fatalf("QR candidates: %+v %v", cands, err)
	}
	keyCands, err := a.botGuestCandidates(ctx, true)
	if err != nil || len(keyCands) != 1 || keyCands[0].Pass.Network != "guest" {
		t.Fatalf("key candidates: %+v %v", keyCands, err)
	}

	var photos, messages []string
	var sentPNG []byte
	srv, _ := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/sendPhoto"):
			c := parseMultipart(t, r)
			photos = append(photos, c.fields["caption"])
			sentPNG = c.file
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			_ = r.ParseForm()
			messages = append(messages, r.PostForm.Get("text"))
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	old := telegramAPIBase
	telegramAPIBase = srv.URL
	t.Cleanup(func() { telegramAPIBase = old })
	botClient := newGuestBotClient()

	roles := map[string]string{botTestChatIDText: "qr_and_create"}
	update := func(text string) {
		a.handleGuestBotUpdate(ctx, dest.ID, testBotToken, roles, false, botClient, botUpdate{Message: &botMessage{
			MessageID: 1, Date: time.Now().Unix(), Text: text, Chat: botChat{ID: botTestChatID, Type: "supergroup"}}})
	}
	update("/guestqr 30m")
	if len(photos) != 1 || !strings.Contains(photos[0], "Guest Wi-Fi: Guests. Works for 30m.") || strings.Contains(photos[0], "Password:") {
		t.Fatalf("temporary caption: %+v", photos)
	}
	if len(sentPNG) == 0 {
		t.Fatal("no PNG sent")
	}
	var key string
	var ciphertext []byte
	if err := a.db.QueryRow(ctx, `SELECT key_ciphertext FROM guest_pass_keys WHERE device_id=$1 AND source='bot'`, deviceID).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := a.db.QueryRow(ctx, `SELECT id::text FROM guest_pass_keys WHERE device_id=$1 AND source='bot'`, deviceID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	key, err = openGuestPassKey(id, ciphertext)
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	file := f.files["/etc/hostapd/om-guest.psk"]
	f.mu.Unlock()
	if !strings.Contains(file, key) {
		t.Fatalf("key not written to the device file: %q", file)
	}

	// The standing QR still works and never includes the passphrase.
	update("/guestqr")
	if len(photos) != 2 || photos[1] != "Guest Wi-Fi: Guests. Scan to join." {
		t.Fatalf("plain caption: %+v", photos)
	}

	// An unknown chat gets no reply at all.
	before := len(photos) + len(messages)
	a.handleGuestBotUpdate(ctx, dest.ID, testBotToken, roles, false, botClient, botUpdate{Message: &botMessage{
		MessageID: 2, Date: time.Now().Unix(), Text: "/guestqr", Chat: botChat{ID: 9999, Type: "private"}}})
	if len(photos)+len(messages) != before {
		t.Fatal("unknown chat received a reply")
	}

	// A stale command is dropped.
	a.handleGuestBotUpdate(ctx, dest.ID, testBotToken, roles, false, botClient, botUpdate{Message: &botMessage{
		MessageID: 3, Date: time.Now().Add(-5 * time.Minute).Unix(), Text: "/guestqr", Chat: botChat{ID: botTestChatID, Type: "supergroup"}}})
	if len(photos)+len(messages) != before {
		t.Fatal("stale command was handled")
	}

	// A QR-only role cannot create a key.
	roles[botTestChatIDText] = "qr_only"
	update("/guestqr 10m")
	if len(messages) != 1 || !strings.Contains(messages[0], "not for a temporary key") {
		t.Fatalf("qr_only reply: %+v", messages)
	}
	var live int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM guest_pass_keys WHERE device_id=$1 AND source='bot'`, deviceID).Scan(&live); err != nil || live != 1 {
		t.Fatalf("qr_only created a key: %d %v", live, err)
	}
	roles[botTestChatIDText] = "qr_and_create"

	// The per-chat rate limit is enforced before a command can reach a device or Telegram.
	a.guestBot.rate = newSendRateLimiter(1, time.Hour)
	beforeRate := len(photos)
	update("/guestqr")
	firstRate := len(photos)
	if firstRate != beforeRate+1 {
		t.Fatalf("first rate-limited probe did not send: %+v", photos)
	}
	update("/guestqr")
	if len(photos) != firstRate {
		t.Fatalf("rate-limited command sent %d extra messages", len(photos)-firstRate)
	}

	// Audit: command and creation, with no key material.
	rows, err := a.db.Query(ctx, `SELECT action, details::text FROM audit_events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var all string
	sawCommand, sawCreate := false, false
	for rows.Next() {
		var action, details string
		_ = rows.Scan(&action, &details)
		all += details
		if action == "guest_bot.command" {
			sawCommand = true
		}
		if action == "guest_pass.create" {
			sawCreate = true
		}
	}
	if !sawCommand || !sawCreate {
		t.Fatalf("audit actions missing: command=%v create=%v", sawCommand, sawCreate)
	}
	for _, s := range []string{key, testBotToken, "guestpass123", "WIFI:"} {
		if strings.Contains(all, s) {
			t.Fatalf("audit leaks %q", s)
		}
	}

	// The kill switch removes the bot-created key now.
	rec = httptest.NewRecorder()
	a.putGuestBot(rec, chatReq("PUT", "/", "", "admin", adminID, `{"killed":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("kill switch: %d %s", rec.Code, rec.Body.String())
	}
	f.mu.Lock()
	file = f.files["/etc/hostapd/om-guest.psk"]
	f.mu.Unlock()
	if strings.Contains(file, key) {
		t.Fatalf("kill switch left the key on the device: %q", file)
	}
	var removed *time.Time
	if err := a.db.QueryRow(ctx, `SELECT removed_at FROM guest_pass_keys WHERE id=$1`, id).Scan(&removed); err != nil || removed == nil {
		t.Fatalf("kill switch did not mark the key removed: %v %v", removed, err)
	}

	// The allowlist API returns a masked chat ID, refuses duplicates and deletes by row id.
	req = chatReq("GET", "/", "", "admin", adminID, "")
	req.SetPathValue("destination", dest.ID)
	rec = httptest.NewRecorder()
	a.listBotChatRoles(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "***3210") || strings.Contains(rec.Body.String(), botTestChatIDText) {
		t.Fatalf("list roles: %d %s", rec.Code, rec.Body.String())
	}
	req = chatReq("POST", "/", "", "admin", adminID, `{"chat_id":"`+botTestChatIDText+`","role":"qr_only","label":"Duplicate"}`)
	req.SetPathValue("destination", dest.ID)
	rec = httptest.NewRecorder()
	a.createBotChatRole(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate chat: %d %s", rec.Code, rec.Body.String())
	}
	req = chatReq("DELETE", "/", "", "admin", adminID, "")
	req.SetPathValue("destination", dest.ID)
	req.SetPathValue("chat", roleID)
	rec = httptest.NewRecorder()
	a.deleteBotChatRole(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete role: %d %s", rec.Code, rec.Body.String())
	}
	req = chatReq("GET", "/", "", "admin", adminID, "")
	req.SetPathValue("destination", dest.ID)
	rec = httptest.NewRecorder()
	a.listBotChatRoles(rec, req)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("list after delete: %d %s", rec.Code, rec.Body.String())
	}
}

func TestGuestBotRateLimiter(t *testing.T) {
	limiter := newSendRateLimiter(guestBotRatePerHour, time.Hour)
	now := time.Now()
	for i := 0; i < guestBotRatePerHour; i++ {
		if ok, _ := limiter.allow("dest|1", now); !ok {
			t.Fatalf("attempt %d was refused", i+1)
		}
	}
	if ok, wait := limiter.allow("dest|1", now); ok || wait <= 0 {
		t.Fatalf("sixth attempt was allowed (wait %v)", wait)
	}
	if ok, _ := limiter.allow("dest|2", now); !ok {
		t.Fatal("another chat was limited by the first chat's count")
	}
}

func TestBotChatRoleValidation(t *testing.T) {
	for _, body := range []string{
		`{}`,
		`{"chat_id":"nope","role":"qr_only","label":"x"}`,
		`{"chat_id":"0","role":"qr_only","label":"x"}`,
		`{"chat_id":"1","role":"admin","label":"x"}`,
		`{"chat_id":"1","role":"qr_only","label":""}`,
	} {
		rec := httptest.NewRecorder()
		req := chatReq("POST", "/", "00000000-0000-4000-8000-000000000001", "admin", testUserID, body)
		req.SetPathValue("destination", "00000000-0000-4000-8000-000000000001")
		(&app{}).createBotChatRole(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", body, rec.Code)
		}
	}
}

func TestGuestBotAdminOnly(t *testing.T) {
	for _, role := range []string{"operator", "readonly"} {
		for _, h := range []struct {
			name string
			fn   http.HandlerFunc
			body string
		}{
			{"status", (&app{}).getGuestBot, ""},
			{"kill", (&app{}).putGuestBot, `{"killed":true}`},
			{"list", (&app{}).listBotChatRoles, ""},
			{"create", (&app{}).createBotChatRole, `{"chat_id":"1","role":"qr_only","label":"x"}`},
			{"delete", (&app{}).deleteBotChatRole, ""},
		} {
			rec := httptest.NewRecorder()
			req := chatReq("POST", "/", "", role, testUserID, h.body)
			req.SetPathValue("destination", "00000000-0000-4000-8000-000000000001")
			req.SetPathValue("chat", "00000000-0000-4000-8000-000000000002")
			h.fn(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s/%s: status %d", role, h.name, rec.Code)
			}
		}
	}
}

func TestGuestBotStatusShape(t *testing.T) {
	var st guestBotStatus
	raw := fmt.Sprintf(`{"killed":%v,"enabled_destinations":2,"allowed_chats":3,"running_pollers":1}`, false)
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		t.Fatal(err)
	}
	if st.Killed || st.EnabledDestinations != 2 || st.AllowedChats != 3 || st.RunningPollers != 1 {
		t.Fatalf("status: %+v", st)
	}
}

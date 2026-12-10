package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A realistic getUpdates body: message text, usernames and phone numbers must be ignored.
const sentinelUpdates = `{"ok":true,"result":[
 {"update_id":1,"message":{"message_id":5,"from":{"id":42,"is_bot":false,"first_name":"Sam","username":"sentinel_user"},"chat":{"id":42,"first_name":"Sam","username":"sentinel_user","type":"private"},"date":1,"text":"sentinel-message-text","contact":{"phone_number":"+15550100"}}},
 {"update_id":2,"message":{"message_id":6,"chat":{"id":-4001,"title":"Family","type":"group"},"date":2,"text":"hi"}},
 {"update_id":3,"message":{"message_id":7,"chat":{"id":-1001234567890,"title":"Big Family","type":"supergroup"},"date":3,"text":"hi"}},
 {"update_id":4,"channel_post":{"message_id":8,"chat":{"id":-1009999999999,"title":"News","type":"channel"},"date":4,"text":"post"}},
 {"update_id":5,"my_chat_member":{"chat":{"id":-4002,"title":"Added Group","type":"group"},"from":{"id":42,"first_name":"Sam","username":"sentinel_user"},"date":5}},
 {"update_id":6,"message":{"message_id":9,"chat":{"id":42,"first_name":"Sam","type":"private"},"date":6,"text":"again"}},
 {"update_id":7,"message":{"message_id":10,"chat":{"id":77,"type":"weird"},"date":7}}
]}`

func useFakeTelegram(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv, _ := tlsChatServer(t, h)
	old := telegramAPIBase
	telegramAPIBase = srv.URL
	t.Cleanup(func() { telegramAPIBase = old })
}

func TestParseFoundChats(t *testing.T) {
	chats, err := parseFoundChats([]byte(sentinelUpdates))
	if err != nil {
		t.Fatal(err)
	}
	want := []foundChat{
		{"42", "private", "Sam"}, {"-4001", "group", "Family"}, {"-1001234567890", "supergroup", "Big Family"},
		{"-1009999999999", "channel", "News"}, {"-4002", "group", "Added Group"},
	}
	if len(chats) != len(want) {
		t.Fatalf("got %+v", chats)
	}
	for i := range want {
		if chats[i] != want[i] {
			t.Errorf("chat %d: got %+v want %+v", i, chats[i], want[i])
		}
	}
	for _, c := range chats {
		if strings.Contains(c.Title+c.ChatID+c.Type, "sentinel") {
			t.Error("leaked ignored field")
		}
	}
}

func TestParseFoundChatsCapAndTitleClean(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`{"result":[`)
	for i := 1; i <= 30; i++ {
		if i > 1 {
			sb.WriteString(",")
		}
		fmt.Fprintf(&sb, `{"message":{"chat":{"id":-%d,"title":"G%d","type":"group"}}}`, i, i)
	}
	sb.WriteString(`,{"message":{"chat":{"id":1,"title":"x","type":"group"}}}]}`)
	chats, err := parseFoundChats([]byte(sb.String()))
	if err != nil || len(chats) != maxFoundChats {
		t.Fatalf("len %d err %v", len(chats), err)
	}
	long := cleanChatTitle("a\x00b\n" + strings.Repeat("é", 100))
	if len([]rune(long)) != maxFoundChatTitle || strings.ContainsAny(long, "\x00\n") {
		t.Errorf("title not cleaned: %q", long)
	}
	if _, err := parseFoundChats([]byte("not json")); err == nil {
		t.Error("bad JSON accepted")
	}
}

func TestTelegramGetUpdatesRequestAndMapping(t *testing.T) {
	var gotPath, gotMethod, gotBody string
	status := http.StatusOK
	body := sentinelUpdates
	useFakeTelegram(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotPath, gotMethod, gotBody = r.URL.Path, r.Method, string(b)
		w.WriteHeader(status)
		w.Write([]byte(body))
	})
	chats, err := telegramGetUpdates(context.Background(), newChatClient(), telegramAPIBase, testBotToken, findChatsCap)
	if err != nil || len(chats) != 5 {
		t.Fatalf("ok path: %v %+v", err, chats)
	}
	if gotMethod != http.MethodPost || gotPath != "/bot"+testBotToken+"/getUpdates" {
		t.Fatalf("request %s %s", gotMethod, gotPath)
	}
	for _, s := range []string{"limit=50", "timeout=0", "allowed_updates=", "channel_post", "my_chat_member"} {
		if !strings.Contains(gotBody, s) {
			t.Errorf("body missing %s: %s", s, gotBody)
		}
	}
	if strings.Contains(gotBody, "offset") {
		t.Error("offset must not be passed")
	}

	cases := []struct {
		status int
		body   string
		want   string
	}{
		{401, "sentinel-body " + testBotToken, errFindChatsToken},
		{409, "sentinel-body webhook", errFindChatsHook},
		{500, "sentinel-body", "Telegram rejected the request (HTTP 500)"},
		{200, "<html>sentinel-body", errFindChatsReach},
		{200, `{"result":[],"pad":"` + strings.Repeat("x", findChatsCap) + `"}`, errFindChatsReach},
	}
	for _, c := range cases {
		status, body = c.status, c.body
		_, err := telegramGetUpdates(context.Background(), newChatClient(), telegramAPIBase, testBotToken, findChatsCap)
		if err == nil || err.Error() != c.want || strings.Contains(err.Error(), "sentinel") || strings.Contains(err.Error(), testBotToken) {
			t.Errorf("status %d: got %v want %q", c.status, err, c.want)
		}
	}
	// No chats is a normal answer: 200 with an empty list, no error.
	for _, empty := range []string{
		`{"ok":true,"result":[]}`,
		`{"ok":true,"result":[{"message":{"chat":{"id":1,"type":"bogus"}}}]}`,
	} {
		status, body = 200, empty
		chats, err := telegramGetUpdates(context.Background(), newChatClient(), telegramAPIBase, testBotToken, findChatsCap)
		if err != nil || len(chats) != 0 {
			t.Errorf("empty result: %v %+v", err, chats)
		}
	}
}

func TestTelegramGetUpdatesUnreachableAndRedirect(t *testing.T) {
	srv, _ := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.invalid/x", http.StatusFound)
	})
	_, err := telegramGetUpdates(context.Background(), newChatClient(), srv.URL, testBotToken, findChatsCap)
	if err == nil || err.Error() != errFindChatsReach {
		t.Errorf("redirect: %v", err)
	}
	dead := httptest.NewTLSServer(http.NotFoundHandler())
	url := dead.URL
	dead.Close()
	_, err = telegramGetUpdates(context.Background(), newChatClient(), url, testBotToken, findChatsCap)
	if err == nil || err.Error() != errFindChatsReach || strings.Contains(err.Error(), testBotToken) {
		t.Errorf("unreachable: %v", err)
	}
}

func TestFindChatsAdminOnlyAndValidation(t *testing.T) {
	var calls atomic.Int32
	useFakeTelegram(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1) })
	for _, role := range []string{"operator", "viewer"} {
		rec := httptest.NewRecorder()
		(&app{}).findTelegramChats(rec, chatReq("POST", "/", "", role, "u", `{"bot_token":"`+testBotToken+`"}`))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s got %d", role, rec.Code)
		}
	}
	for _, body := range []string{`{}`, `{"bot_token":"nope"}`, `{"bot_token":"` + testBotToken + `","destination_id":"x"}`, `{"destination_id":"not-a-uuid"}`, `bad`} {
		rec := httptest.NewRecorder()
		(&app{}).findTelegramChats(rec, chatReq("POST", "/", "", "admin", "u", body))
		if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), testBotToken) {
			t.Errorf("%q got %d %s", body, rec.Code, rec.Body.String())
		}
	}
	if calls.Load() != 0 {
		t.Error("invalid requests reached Telegram")
	}
}

func TestFindChatsRateLimit(t *testing.T) {
	old := findChats
	findChats = newSendRateLimiter(10, time.Hour)
	t.Cleanup(func() { findChats = old })
	const uid = "11111111-1111-4111-8111-111111111111"
	for i := 0; i < 10; i++ {
		findChats.allow(uid, time.Now())
	}
	rec := httptest.NewRecorder()
	(&app{}).findTelegramChats(rec, chatReq("POST", "/", "", "admin", uid, `{"bot_token":"`+testBotToken+`"}`))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("got %d %v", rec.Code, rec.Header())
	}
}

func TestFindChatsEndToEnd(t *testing.T) {
	db := newEnrollmentTestDB(t)
	_, adminID := seedDeviceAndUser(t, db)
	rawKey := []byte("01234567890123456789012345678901")
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(rawKey))
	old := findChats
	findChats = newSendRateLimiter(100, time.Hour)
	t.Cleanup(func() { findChats = old })
	a := &app{db: db}

	status, body := http.StatusOK, sentinelUpdates
	var gotPath string
	useFakeTelegram(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(status)
		w.Write([]byte(body))
	})
	call := func(role, payload string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		a.findTelegramChats(rec, chatReq("POST", "/", "", role, adminID, payload))
		return rec
	}

	// Token path.
	rec := call("admin", `{"bot_token":"`+testBotToken+`"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"chat_id":"-1001234567890"`) || !strings.Contains(rec.Body.String(), `"title":"Sam"`) {
		t.Fatalf("token path: %d %s", rec.Code, rec.Body.String())
	}
	for _, s := range []string{testBotToken, "sentinel", "+1555"} {
		if strings.Contains(rec.Body.String(), s) {
			t.Fatalf("response leaks %q", s)
		}
	}

	// Stored-destination path uses the stored token.
	rec = httptest.NewRecorder()
	a.createChatDestination(rec, chatReq("POST", "/", "", "admin", adminID,
		`{"kind":"telegram","label":"Family","bot_token":"`+testBotToken+`","chat_id":"`+testChatID+`"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	id := strings.Split(strings.Split(rec.Body.String(), `"id":"`)[1], `"`)[0]
	gotPath = ""
	rec = call("admin", `{"destination_id":"`+id+`"}`)
	if rec.Code != 200 || gotPath != "/bot"+testBotToken+"/getUpdates" {
		t.Fatalf("stored path: %d %s (%s)", rec.Code, rec.Body.String(), gotPath)
	}
	rec = call("admin", `{"destination_id":"00000000-0000-4000-8000-000000000009"}`)
	if rec.Code != http.StatusNotFound {
		t.Errorf("missing destination: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	a.createChatDestination(rec, chatReq("POST", "/", "", "admin", adminID, `{"kind":"discord","label":"D","webhook_url":"`+testWebhookURL()+`"}`))
	did := strings.Split(strings.Split(rec.Body.String(), `"id":"`)[1], `"`)[0]
	if rec = call("admin", `{"destination_id":"`+did+`"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("discord destination: %d", rec.Code)
	}

	// Fixed error mapping, no body echo.
	for _, c := range []struct {
		st   int
		body string
		code int
		msg  string
	}{
		{401, "sentinel " + testBotToken, 502, errFindChatsToken},
		{409, "sentinel", 502, errFindChatsHook},
	} {
		status, body = c.st, c.body
		rec = call("admin", `{"bot_token":"`+testBotToken+`"}`)
		if rec.Code != c.code || strings.TrimSpace(rec.Body.String()) != fmt.Sprintf(`{"error":%q}`, c.msg) {
			t.Errorf("status %d: %d %s", c.st, rec.Code, rec.Body.String())
		}
	}
	// No chats is 200 with an empty list, not an error.
	status, body = 200, `{"ok":true,"result":[]}`
	rec = call("admin", `{"bot_token":"`+testBotToken+`"}`)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("empty chats: %d %s", rec.Code, rec.Body.String())
	}

	// Audit: kind, count, destination id; nothing sensitive.
	rows, err := db.Query(context.Background(), `SELECT details::text FROM audit_events WHERE action='chat_destination.find_chats' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var all []string
	for rows.Next() {
		var d string
		_ = rows.Scan(&d)
		all = append(all, d)
	}
	if len(all) != 5 { // token ok, stored ok, 401, 409, empty; discord/missing never reach the call
		t.Fatalf("audit rows: %d %v", len(all), all)
	}
	joined := strings.Join(all, "\n")
	for _, s := range []string{testBotToken, "AAEhB", "sentinel", "Sam", "Family", "-1001234567890", testChatID} {
		if strings.Contains(joined, s) {
			t.Fatalf("audit leaks %q: %s", s, joined)
		}
	}
	if !strings.Contains(all[0], `"count": 5`) && !strings.Contains(all[0], `"count":5`) {
		t.Errorf("first audit %s", all[0])
	}
	if !strings.Contains(all[1], id) {
		t.Errorf("stored audit lacks destination id: %s", all[1])
	}
}

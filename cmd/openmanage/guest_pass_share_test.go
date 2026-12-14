package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// testGuestPassKey is the pass key embedded in the QR: a fixed 16-character value.
const testGuestPassKey = "ABCDEFGHJKLMNPQR"
const testGuestPassID = "00000000-0000-4000-8000-0000000000aa"

func guestPassShareApp(t *testing.T) (*app, string, string) {
	t.Helper()
	db := newEnrollmentTestDB(t)
	deviceID, adminID := seedDeviceAndUser(t, db)
	rawKey := []byte("01234567890123456789012345678901")
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(rawKey))
	seedGuestSnapshot(t, db, deviceID, rawKey)
	ct, err := sealGuestPassKey(testGuestPassID, testGuestPassKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(context.Background(), `INSERT INTO guest_pass_keys(id,device_id,section,network,ssid,path,iface,key_ciphertext,source,expires_at)
		VALUES($1,$2,'gw0','guest','Guest','/etc/hostapd/om-guest.psk','phy0-guest',$3,'ui',NOW()+INTERVAL '1 day')`, testGuestPassID, deviceID, ct); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENMANAGE_GUEST_PASS_KEYS", "1")
	return &app{db: db}, deviceID, adminID
}

func guestPassReq(method, deviceID, keyID, role, userID, body string) *http.Request {
	req := httptest.NewRequest(method, "/", strings.NewReader(body))
	req.SetPathValue("id", deviceID)
	req.SetPathValue("key", keyID)
	return req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: role}))
}

func TestGuestPassQRMatchesThePassKey(t *testing.T) {
	a, deviceID, adminID := guestPassShareApp(t)
	rec := httptest.NewRecorder()
	a.guestPassQR(rec, guestPassReq(http.MethodGet, deviceID, testGuestPassID, "admin", adminID, ""))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("qr: %d %v", rec.Code, rec.Header())
	}
	ap := guestAP{SSID: "Guest", Section: "gw0", Network: "guest", QRSupported: true, wifiType: "WPA", passphrase: testGuestPassKey}
	payload, err := guestWifiPayload(ap)
	if err != nil {
		t.Fatal(err)
	}
	want, err := guestQRSVG(payload)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Body.String() != string(want) {
		t.Fatal("the QR does not encode the pass key")
	}
	var details string
	if err := a.db.QueryRow(context.Background(), `SELECT details::text FROM audit_events
		WHERE action='guest_pass.qr_fetch'`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(details, testGuestPassKey) {
		t.Fatal("audit contains the key")
	}
}

func TestGuestPassShareRefusals(t *testing.T) {
	a, deviceID, adminID := guestPassShareApp(t)
	ctx := context.Background()

	if rec := httptest.NewRecorder(); true {
		a.guestPassQR(rec, guestPassReq(http.MethodGet, deviceID, testGuestPassID, "readonly", adminID, ""))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("read-only QR: %d", rec.Code)
		}
	}
	t.Setenv("OPENMANAGE_GUEST_PASS_KEYS", "0")
	rec := httptest.NewRecorder()
	a.guestPassQR(rec, guestPassReq(http.MethodGet, deviceID, testGuestPassID, "admin", adminID, ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("flag-off QR: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	a.sendGuestPassQR(rec, guestPassReq(http.MethodPost, deviceID, testGuestPassID, "admin", adminID,
		`{"destination_id":"`+deviceID+`","confirm_passphrase_leaves_network":true}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("flag-off send: %d", rec.Code)
	}
	t.Setenv("OPENMANAGE_GUEST_PASS_KEYS", "1")

	// Expired pass.
	if _, err := a.db.Exec(ctx, `UPDATE guest_pass_keys SET expires_at=NOW()-INTERVAL '1 minute' WHERE id=$1`, testGuestPassID); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	a.guestPassQR(rec, guestPassReq(http.MethodGet, deviceID, testGuestPassID, "admin", adminID, ""))
	if rec.Code != http.StatusGone {
		t.Fatalf("expired pass: %d", rec.Code)
	}
	if _, err := a.db.Exec(ctx, `UPDATE guest_pass_keys SET expires_at=NOW()+INTERVAL '1 day' WHERE id=$1`, testGuestPassID); err != nil {
		t.Fatal(err)
	}

	// Send needs the per-send confirmation.
	rec = httptest.NewRecorder()
	a.sendGuestPassQR(rec, guestPassReq(http.MethodPost, deviceID, testGuestPassID, "admin", adminID,
		`{"destination_id":"`+deviceID+`"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing confirmation: %d", rec.Code)
	}

	// A disabled destination is refused before any network call.
	rec = httptest.NewRecorder()
	a.createChatDestination(rec, chatReq("POST", "/", "", "admin", adminID,
		`{"kind":"telegram","label":"Off","bot_token":"`+testBotToken+`","chat_id":"`+testChatID+`"}`))
	var dest chatDestination
	if err := json.Unmarshal(rec.Body.Bytes(), &dest); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE chat_destinations SET disabled=TRUE WHERE id=$1`, dest.ID); err != nil {
		t.Fatal(err)
	}
	oldSends := chatSends
	chatSends = newSendRateLimiter(10, time.Hour)
	t.Cleanup(func() { chatSends = oldSends })
	rec = httptest.NewRecorder()
	a.sendGuestPassQR(rec, guestPassReq(http.MethodPost, deviceID, testGuestPassID, "admin", adminID,
		`{"destination_id":"`+dest.ID+`","confirm_passphrase_leaves_network":true}`))
	if rec.Code != http.StatusConflict {
		t.Fatalf("disabled destination: %d %s", rec.Code, rec.Body)
	}

	// The shared limiter refuses without touching the device.
	limited := newSendRateLimiter(1, time.Hour)
	if ok, _ := limited.allow(adminID, time.Now()); !ok {
		t.Fatal("limiter did not allow its first send")
	}
	chatSends = limited
	rec = httptest.NewRecorder()
	a.sendGuestPassQR(rec, guestPassReq(http.MethodPost, deviceID, testGuestPassID, "admin", adminID,
		`{"destination_id":"`+dest.ID+`","confirm_passphrase_leaves_network":true}`))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("rate limit: %d %v", rec.Code, rec.Header())
	}
}

func TestGuestPassSendReachesChatWithoutLeaking(t *testing.T) {
	a, deviceID, adminID := guestPassShareApp(t)
	ctx := context.Background()
	rec := httptest.NewRecorder()
	a.createChatDestination(rec, chatReq("POST", "/", "", "admin", adminID,
		`{"kind":"telegram","label":"Family","bot_token":"`+testBotToken+`","chat_id":"`+testChatID+`"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("destination: %d %s", rec.Code, rec.Body)
	}
	var dest chatDestination
	if err := json.Unmarshal(rec.Body.Bytes(), &dest); err != nil {
		t.Fatal(err)
	}
	var got captured
	srv, _ := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = parseMultipart(t, r)
		w.Write([]byte(`{"ok":true}`))
	})
	oldBase := telegramAPIBase
	telegramAPIBase = srv.URL
	t.Cleanup(func() { telegramAPIBase = oldBase })
	oldSends := chatSends
	chatSends = newSendRateLimiter(10, time.Hour)
	t.Cleanup(func() { chatSends = oldSends })

	rec = httptest.NewRecorder()
	a.sendGuestPassQR(rec, guestPassReq(http.MethodPost, deviceID, testGuestPassID, "operator", adminID,
		`{"destination_id":"`+dest.ID+`","confirm_passphrase_leaves_network":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("send: %d %s", rec.Code, rec.Body)
	}
	if got.path != "/bot"+testBotToken+"/sendPhoto" || !strings.Contains(got.fields["caption"], "Works until") ||
		strings.Contains(got.fields["caption"], testGuestPassKey) {
		t.Fatalf("request %+v", got)
	}
	var details string
	if err := a.db.QueryRow(ctx, `SELECT details::text FROM audit_events
		WHERE action='guest_pass.qr_sent'`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(details, testGuestPassKey) {
		t.Fatal("send audit contains the key")
	}
}

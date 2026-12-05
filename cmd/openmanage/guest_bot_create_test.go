package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseGuestBotCreateCommand(t *testing.T) {
	cases := []struct {
		text string
		ok   bool
		args string
	}{
		{"/guestnetwork", true, ""},
		{"/guestnetwork Family", true, "Family"},
		{"/guestnet@OpenManageBot Guests 2026", true, "Guests 2026"},
		{"  /GuestNetwork   Visitors ", true, "Visitors"},
		{"/guestqr", false, ""},
		{"/guestnetwork2", false, ""},
		{"hello", false, ""},
		{"", false, ""},
	}
	for _, c := range cases {
		args, ok := parseGuestBotCreateCommand(c.text)
		if ok != c.ok || strings.Join(args, " ") != c.args {
			t.Errorf("%q: ok=%v args=%q, want ok=%v args=%q", c.text, ok, strings.Join(args, " "), c.ok, c.args)
		}
	}
}

func TestGuestBotCreateRoleDenied(t *testing.T) {
	var replies int32
	srv, client := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&replies, 1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	old := telegramAPIBase
	telegramAPIBase = srv.URL
	t.Cleanup(func() { telegramAPIBase = old })
	a := &app{}
	result, lifetime := a.runGuestBotCreate(context.Background(), "dest", testBotToken, botTestChatID, "qr_only", false, client, nil)
	if result != "rejected" || lifetime != 0 {
		t.Fatalf("result=%q lifetime=%d", result, lifetime)
	}
	if replies != 1 {
		t.Fatalf("replies = %d, want 1", replies)
	}
}

func TestGuestBotCreateKillSwitch(t *testing.T) {
	a, _, _, _ := dbGuestBotApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO guest_bot_settings(id,killed) VALUES(TRUE,TRUE)
		ON CONFLICT (id) DO UPDATE SET killed=TRUE`); err != nil {
		t.Fatal(err)
	}
	var replies int32
	srv, client := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&replies, 1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	old := telegramAPIBase
	telegramAPIBase = srv.URL
	t.Cleanup(func() { telegramAPIBase = old })
	result, _ := a.runGuestBotCreate(ctx, "dest", testBotToken, botTestChatID, "qr_and_create", false, client, nil)
	if result != "unavailable" || replies != 1 {
		t.Fatalf("result=%q replies=%d", result, replies)
	}
}

func TestGuestBotCreateNoOptIn(t *testing.T) {
	a, _, _, _ := dbGuestBotApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO guest_bot_settings(id,killed) VALUES(TRUE,FALSE)
		ON CONFLICT (id) DO UPDATE SET killed=FALSE`); err != nil {
		t.Fatal(err)
	}
	srv, client := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	old := telegramAPIBase
	telegramAPIBase = srv.URL
	t.Cleanup(func() { telegramAPIBase = old })
	result, _ := a.runGuestBotCreate(ctx, "dest", testBotToken, botTestChatID, "qr_and_create", false, client, nil)
	if result != "rejected" {
		t.Fatalf("result=%q", result)
	}
}

func TestGuestBotCreateCap(t *testing.T) {
	a, deviceID, _, _ := dbGuestBotApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO guest_bot_settings(id,killed) VALUES(TRUE,FALSE)
		ON CONFLICT (id) DO UPDATE SET killed=FALSE`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO guest_bot_device_settings(device_id,allow_create) VALUES($1,TRUE)`, deviceID); err != nil {
		t.Fatal(err)
	}
	var runID int64
	if err := a.db.QueryRow(ctx, `INSERT INTO guest_network_runs(status,ssid,entries) VALUES('undone','Guest','[]') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < guestBotCreateMaxPerDevice; i++ {
		if _, err := a.db.Exec(ctx, `INSERT INTO guest_bot_networks(run_id,device_id,ssid,expires_at) VALUES($1,$2,'Guest',NOW()+INTERVAL '1 hour')`, runID, deviceID); err != nil {
			t.Fatal(err)
		}
	}
	var replies int32
	srv, client := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&replies, 1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	old := telegramAPIBase
	telegramAPIBase = srv.URL
	t.Cleanup(func() { telegramAPIBase = old })
	result, _ := a.runGuestBotCreate(ctx, "dest", testBotToken, botTestChatID, "qr_and_create", false, client, nil)
	if result != "rejected" || replies != 1 {
		t.Fatalf("result=%q replies=%d", result, replies)
	}
}

func TestGuestBotCreateSecretSealed(t *testing.T) {
	a, deviceID, _, _ := dbGuestBotApp(t)
	ctx := context.Background()
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	const passphrase = "guest-secret-123"
	entries := []guestDevicePlan{{DeviceID: deviceID, DeviceName: "AP1", Role: "router", Status: "ready",
		Radios: []guestRadioPlan{{Band: "2g", Radio: "radio0", Section: "om_guest_radio0"}}}}
	run, err := a.storeGuestNetworkPreview(ctx, key, "", "Guests", entries, passphrase)
	if err != nil {
		t.Fatal(err)
	}
	var ssid, entriesText, detail string
	if err := a.db.QueryRow(ctx, `SELECT ssid, entries::text, detail FROM guest_network_runs WHERE id=$1`, run.ID).Scan(&ssid, &entriesText, &detail); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ssid+entriesText+detail, passphrase) {
		t.Fatal("the passphrase is in the run row")
	}
	var ciphertext []byte
	if err := a.db.QueryRow(ctx, `SELECT ciphertext FROM shared_wifi_secrets WHERE profile_key=$1`, guestNetworkSecretKey(run.ID)).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ciphertext), passphrase) {
		t.Fatal("the passphrase is stored in clear")
	}
	got, err := a.guestNetworkSecret(ctx, run.ID)
	if err != nil || got != passphrase {
		t.Fatalf("sealed passphrase did not open: %q %v", got, err)
	}
	var auditText string
	if err := a.db.QueryRow(ctx, `SELECT COALESCE(string_agg(details::text,' '),'') FROM audit_events`).Scan(&auditText); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(auditText, passphrase) {
		t.Fatal("the passphrase is in the audit log")
	}
}

func TestExpireBotGuestNetworks(t *testing.T) {
	a, deviceID, _, _ := dbGuestBotApp(t)
	ctx := context.Background()
	insertRun := func(status string) int64 {
		t.Helper()
		var id int64
		if err := a.db.QueryRow(ctx, `INSERT INTO guest_network_runs(status,ssid,entries) VALUES($1,'Guest','[]') RETURNING id`, status).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	insertNet := func(runID int64, ssid string, expires, lastSeen time.Time) int64 {
		t.Helper()
		var id int64
		if err := a.db.QueryRow(ctx, `INSERT INTO guest_bot_networks(run_id,device_id,ssid,expires_at,last_seen_at)
			VALUES($1,$2,$3,$4,$5) RETURNING id`, runID, deviceID, ssid, expires, lastSeen).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	removed := func(id int64) bool {
		t.Helper()
		var at *time.Time
		if err := a.db.QueryRow(ctx, `SELECT removed_at FROM guest_bot_networks WHERE id=$1`, id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at != nil
	}
	// Past the 24 hour maximum: removed even though the run is already undone.
	old := insertNet(insertRun("undone"), "Old", time.Now().Add(-time.Minute), time.Now())
	// 4 hours unused, no poll has named the SSID: left for the next pass.
	unknown := insertNet(insertRun("undone"), "Unknown", time.Now().Add(20*time.Hour), time.Now().Add(-5*time.Hour))
	// 4 hours unused, the SSID is known and no guest is connected: removed.
	a.wifiLabels.set(deviceID, map[string]string{"phy0-ap1": "Idle · 2.4 GHz"})
	idle := insertNet(insertRun("undone"), "Idle", time.Now().Add(20*time.Hour), time.Now().Add(-5*time.Hour))
	// 4 hours unused, a guest is connected: kept and its last-seen time moves.
	busy := insertNet(insertRun("undone"), "Busy", time.Now().Add(20*time.Hour), time.Now().Add(-5*time.Hour))
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_clients(client_key,mac_ciphertext,mac_hint) VALUES('\x01','\x00','x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_client_state(client_key,device_id,interface,connected) VALUES('\x01',$1,'phy0-ap2',TRUE)`, deviceID); err != nil {
		t.Fatal(err)
	}
	a.wifiLabels.set(deviceID, map[string]string{"phy0-ap1": "Idle · 2.4 GHz", "phy0-ap2": "Busy · 5 GHz"})
	if n := a.expireBotGuestNetworks(ctx, false); n != 2 {
		t.Fatalf("removed = %d, want 2", n)
	}
	if !removed(old) || !removed(idle) {
		t.Fatal("a due network was not removed")
	}
	if removed(unknown) {
		t.Fatal("a network with no poll data was removed")
	}
	if removed(busy) {
		t.Fatal("a network with a connected guest was removed")
	}
	var lastSeen time.Time
	if err := a.db.QueryRow(ctx, `SELECT last_seen_at FROM guest_bot_networks WHERE id=$1`, busy).Scan(&lastSeen); err != nil {
		t.Fatal(err)
	}
	if time.Since(lastSeen) > time.Minute {
		t.Fatal("the busy network's last-seen time did not move")
	}
	// The kill switch removes every live network, including the busy one.
	if n := a.expireBotGuestNetworks(ctx, true); n != 2 {
		t.Fatalf("force removed = %d, want 2", n)
	}
	if !removed(unknown) || !removed(busy) {
		t.Fatal("the kill switch left a network behind")
	}
}

func TestExpireBotGuestNetworksHonorsKillSwitch(t *testing.T) {
	a, deviceID, _, _ := dbGuestBotApp(t)
	ctx := context.Background()
	var runID int64
	if err := a.db.QueryRow(ctx, `INSERT INTO guest_network_runs(status,ssid,entries) VALUES('undone','Guest','[]') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	// Live: not past 24 hours and seen a moment ago, so only the kill switch can remove it.
	var id int64
	if err := a.db.QueryRow(ctx, `INSERT INTO guest_bot_networks(run_id,device_id,ssid,expires_at,last_seen_at)
		VALUES($1,$2,'Live',NOW()+INTERVAL '20 hours',NOW()) RETURNING id`, runID, deviceID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	// The kill switch is off: the loop must leave the live network alone.
	if n := a.expireBotGuestNetworks(ctx, false); n != 0 {
		t.Fatalf("removed = %d with the kill switch off, want 0", n)
	}
	if _, err := a.db.Exec(ctx, `UPDATE guest_bot_settings SET killed=TRUE WHERE id=TRUE`); err != nil {
		t.Fatal(err)
	}
	// The per-minute loop calls with force=false; it must still honour the kill switch.
	if n := a.expireBotGuestNetworks(ctx, false); n != 1 {
		t.Fatalf("removed = %d with the kill switch on, want 1", n)
	}
	var at *time.Time
	if err := a.db.QueryRow(ctx, `SELECT removed_at FROM guest_bot_networks WHERE id=$1`, id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	if at == nil {
		t.Fatal("the kill switch left a live network behind")
	}
}

func TestGuestBotCreateRoutesAreDarkWhileLocked(t *testing.T) {
	if guestBotCreateUnlocked {
		t.Skip("gate is unlocked; the routes are expected")
	}
	var paths []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		paths = append(paths, pattern)
	})
	for _, p := range paths {
		if strings.Contains(p, "/api/guest-bot/devices") {
			t.Fatalf("locked gate registered %s", p)
		}
	}
}

func TestGuestBotCreateCommandIgnoredWhileLocked(t *testing.T) {
	if guestBotCreateUnlocked {
		t.Skip("gate is unlocked; the command is expected")
	}
	var requests int32
	srv, client := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	old := telegramAPIBase
	telegramAPIBase = srv.URL
	t.Cleanup(func() { telegramAPIBase = old })
	a := &app{guestBot: newGuestBotManager()}
	u := botUpdate{UpdateID: 1, Message: &botMessage{MessageID: 1, Date: time.Now().Unix(), Text: "/guestnetwork",
		Chat: botChat{ID: botTestChatID, Type: "private"}}}
	a.handleGuestBotUpdate(context.Background(), "dest", testBotToken, map[string]string{botTestChatIDText: "qr_and_create"}, false, client, u)
	if requests != 0 {
		t.Fatalf("a locked command sent %d requests", requests)
	}
}

func TestGuestBotPollerStopsOnRejectedToken(t *testing.T) {
	a, _, adminID, _ := dbGuestBotApp(t)
	ctx := context.Background()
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
	var polls int32
	srv, _ := tlsChatServer(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&polls, 1)
		w.WriteHeader(http.StatusUnauthorized)
	})
	old := telegramAPIBase
	telegramAPIBase = srv.URL
	t.Cleanup(func() { telegramAPIBase = old })

	h := &botPollerHandle{cancel: func() {}}
	done := make(chan struct{})
	go func() { a.runGuestBotPoller(ctx, dest.ID, h); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the poller kept running after Telegram rejected the token")
	}
	if polls != 1 {
		t.Fatalf("polls = %d, want 1", polls)
	}
	items, err := a.attentionGuestBotItems(ctx, time.Now())
	if err != nil || len(items) != 1 || items[0].Severity != "problem" || items[0].Source != "guest_bot" {
		t.Fatalf("items=%v err=%v", items, err)
	}
	// Saving a new token clears the mark.
	rec = httptest.NewRecorder()
	a.updateChatDestination(rec, chatReq("PATCH", "/", dest.ID, "admin", adminID,
		`{"bot_token":"`+testBotToken+`","chat_id":"`+testChatID+`"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	if items, _ := a.attentionGuestBotItems(ctx, time.Now()); len(items) != 0 {
		t.Fatalf("mark not cleared: %v", items)
	}
}

func TestDeviceReason(t *testing.T) {
	got := deviceReason(operationResult{Stderr: "Command failed:\n Permission denied\x00 ", Error: "x"})
	if got != "Command failed: Permission denied" {
		t.Fatalf("got %q", got)
	}
	if got := deviceReason(operationResult{Error: "command failed or is unsupported by this firmware"}); !strings.Contains(got, "unsupported") {
		t.Fatalf("fallback: %q", got)
	}
	if got := deviceReason(operationResult{Stderr: strings.Repeat("a", 500)}); len(got) != 160 {
		t.Fatalf("len %d", len(got))
	}
}

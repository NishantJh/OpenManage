package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	haTestPassword = "s3cret-broker-pass"
	haTestUsername = "ha-user"
)

func haReq(method, path, role, userID, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if role == "" {
		return req
	}
	return req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: role}))
}

// haTestApp is the Wi-Fi test app with a floor plan, an admin user and a fake broker.
func haTestApp(t *testing.T) (*app, map[string]string, *fakeMQTT, string) {
	t.Helper()
	a, ids := newWifiTestApp(t)
	putTestLayout(t, a, ids)
	var adminID string
	if err := a.db.QueryRow(context.Background(), `INSERT INTO users(username,password_hash,role) VALUES('admin','not-a-real-hash','admin') RETURNING id::text`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	fake := &fakeMQTT{}
	a.mqtt = fake
	return a, ids, fake, adminID
}

func putHA(t *testing.T, a *app, adminID, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	a.putHomeAssistant(rec, haReq(http.MethodPut, "/api/home-assistant", "admin", adminID, body))
	return rec
}

func TestHomeAssistantSettingsAreEncryptedAndNeverReturned(t *testing.T) {
	a, _, _, adminID := haTestApp(t)
	ctx := context.Background()
	body := `{"host":"ha.local","port":8883,"username":"` + haTestUsername + `","password":"` + haTestPassword + `"}`
	rec := putHA(t, a, adminID, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), haTestPassword) || strings.Contains(rec.Body.String(), haTestUsername) {
		t.Fatalf("credentials returned: %s", rec.Body)
	}
	get := httptest.NewRecorder()
	a.getHomeAssistant(get, haReq(http.MethodGet, "/api/home-assistant", "admin", adminID, ""))
	if get.Code != http.StatusOK || strings.Contains(get.Body.String(), haTestPassword) || strings.Contains(get.Body.String(), haTestUsername) ||
		!strings.Contains(get.Body.String(), `"username_set":true`) || !strings.Contains(get.Body.String(), `"password_set":true`) {
		t.Fatalf("GET must report only whether credentials are set: %d %s", get.Code, get.Body)
	}
	// Stored sealed: no plaintext in the column, and the ciphertext is bound to this setting.
	var ct []byte
	if err := a.db.QueryRow(ctx, `SELECT credentials_ciphertext FROM home_assistant_settings`).Scan(&ct); err != nil || len(ct) == 0 {
		t.Fatalf("ciphertext: %v", err)
	}
	if bytes.Contains(ct, []byte(haTestPassword)) || bytes.Contains(ct, []byte(haTestUsername)) {
		t.Fatal("credentials stored in plaintext")
	}
	key, _ := encryptionKey()
	if _, err := openSecret(key, ct, "openmanage:chat-destination:v1:x"); err == nil {
		t.Fatal("the ciphertext must not open under another purpose")
	}
	creds, err := openHACredentials(ct)
	if err != nil || creds.Username != haTestUsername || creds.Password != haTestPassword {
		t.Fatalf("round trip: %+v %v", creds, err)
	}
	// Sending only a new password keeps the username; omitting both keeps both.
	if rec := putHA(t, a, adminID, `{"password":"another-pass"}`); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	s, _ := a.loadHASettings(ctx)
	if creds, _ = openHACredentials(s.Credentials); creds.Username != haTestUsername || creds.Password != "another-pass" {
		t.Fatalf("%+v", creds)
	}
	if rec := putHA(t, a, adminID, `{"topic_prefix":"home/oman"}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	s, _ = a.loadHASettings(ctx)
	if creds, _ = openHACredentials(s.Credentials); creds.Password != "another-pass" || s.TopicPrefix != "home/oman" {
		t.Fatalf("unrelated changes keep the credentials: %+v", creds)
	}
	// Clearing removes them.
	if rec := putHA(t, a, adminID, `{"clear_credentials":true}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"password_set":false`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if s, _ = a.loadHASettings(ctx); s.Credentials != nil || s.UsernameSet {
		t.Fatalf("%+v", s)
	}
	if rec := putHA(t, a, adminID, `{"password":"p"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a password needs a username: %d", rec.Code)
	}
}

func TestHomeAssistantEndpointsAreAdminOnly(t *testing.T) {
	a, _, fake, adminID := haTestApp(t)
	for _, role := range []string{"operator", "readonly", ""} {
		want := http.StatusForbidden
		if role == "" {
			want = http.StatusUnauthorized
		}
		for name, call := range map[string]func(http.ResponseWriter, *http.Request){"get": a.getHomeAssistant, "put": a.putHomeAssistant, "test": a.testHomeAssistant} {
			rec := httptest.NewRecorder()
			call(rec, haReq(http.MethodPut, "/api/home-assistant", role, adminID, `{"host":"evil.example"}`))
			if rec.Code != want {
				t.Errorf("%s as %q: %d", name, role, rec.Code)
			}
		}
	}
	if s, _ := a.loadHASettings(context.Background()); s.Host != "" || fake.count() != 0 {
		t.Fatalf("a refused request changed nothing: %+v", s)
	}
}

func TestHomeAssistantValidationErrorsDoNotEchoSecrets(t *testing.T) {
	a, _, _, adminID := haTestApp(t)
	for _, body := range []string{
		`{"host":"mqtt://ha.local"}`, `{"port":70000}`, `{"topic_prefix":"a/#"}`, `{"ca_pem":"nope"}`,
		`{"username":"u\u0000x","password":"` + haTestPassword + `"}`, `{"enabled":true}`,
	} {
		rec := putHA(t, a, adminID, body)
		if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), haTestPassword) {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
}

func TestHomeAssistantAuditHasNoSecrets(t *testing.T) {
	a, _, _, adminID := haTestApp(t)
	putHA(t, a, adminID, `{"host":"ha.local","enabled":true,"username":"`+haTestUsername+`","password":"`+haTestPassword+`"}`)
	rows, err := a.db.Query(context.Background(), `SELECT action, details::text FROM audit_events WHERE action LIKE 'home_assistant.%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var action, details string
		if err := rows.Scan(&action, &details); err != nil {
			t.Fatal(err)
		}
		n++
		if strings.Contains(details, haTestPassword) || strings.Contains(details, haTestUsername) {
			t.Fatalf("audit leaks credentials: %s", details)
		}
		if !strings.Contains(details, `"credentials": "set"`) && !strings.Contains(details, `"credentials":"set"`) {
			t.Fatalf("audit should say credentials were set: %s", details)
		}
	}
	if n != 1 {
		t.Fatalf("expected one audit event, got %d", n)
	}
}

func enableHA(t *testing.T, a *app, adminID string) {
	t.Helper()
	if rec := putHA(t, a, adminID, `{"host":"ha.local","enabled":true,"username":"`+haTestUsername+`","password":"`+haTestPassword+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// The broker sees counts per room and discovery configs, never a client identifier; it is sent
// on change and at the heartbeat, and a failed publish backs off.
func TestPublishRoomPresence(t *testing.T) {
	a, ids, fake, adminID := haTestApp(t)
	ctx := context.Background()
	enableHA(t, a, adminID)
	p := phone(7)
	poll := 5 * time.Minute
	t0 := time.Now().Truncate(time.Second)
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{p}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE wifi_clients SET label='Alice iPhone', dhcp_name='alice-iphone.lan'`); err != nil {
		t.Fatal(err)
	}
	setSeen := func(at time.Time) {
		if _, err := a.db.Exec(ctx, `UPDATE wifi_client_state SET last_seen=$1`, at); err != nil {
			t.Fatal(err)
		}
	}
	setSeen(t0)
	a.publishRoomPresence(ctx, poll, t0)
	if fake.count() != 1 {
		t.Fatalf("first publish: %d", fake.count())
	}
	call := fake.last()
	if call.Cfg.Host != "ha.local" || call.Cfg.Username != haTestUsername || call.Cfg.Password != haTestPassword || !call.Cfg.TLS {
		t.Fatalf("broker config: %+v", call.Cfg)
	}
	got := map[string]string{}
	for _, m := range call.Msgs {
		got[m.Topic] = string(m.Payload)
	}
	if got["openmanage/room/hall/count"] != "1" || got["openmanage/room/bed/count"] != "0" || len(got) != 4 {
		t.Fatalf("%v", got)
	}
	var clientID string
	_ = a.db.QueryRow(ctx, `SELECT encode(client_key,'hex') FROM wifi_clients`).Scan(&clientID)
	all := ""
	for topic, payload := range got {
		all += topic + " " + payload + "\n"
	}
	for _, secret := range []string{clientID, clientID[:12], p.MAC, p.MAC[:8], "Alice", "alice-iphone", maskMAC(p.MAC), haTestPassword} {
		if strings.Contains(all, secret) {
			t.Fatalf("broker messages leak %q:\n%s", secret, all)
		}
	}
	// Unchanged counts are not re-sent.
	a.publishRoomPresence(ctx, poll, t0.Add(time.Minute))
	if fake.count() != 1 {
		t.Fatal("no change, no publish")
	}
	// A move to the bedroom publishes at once.
	if err := a.applyClientPoll(ctx, ids["AP2"], []polledClient{p}); err != nil {
		t.Fatal(err)
	}
	setSeen(t0.Add(2 * time.Minute))
	a.publishRoomPresence(ctx, poll, t0.Add(2*time.Minute))
	if fake.count() != 2 {
		t.Fatal("change must publish")
	}
	last := map[string]string{}
	for _, m := range fake.last().Msgs {
		last[m.Topic] = string(m.Payload)
	}
	if last["openmanage/room/hall/count"] != "0" || last["openmanage/room/bed/count"] != "1" {
		t.Fatalf("%v", last)
	}
	// The heartbeat re-sends even without a change.
	setSeen(t0.Add(2*time.Minute + haHeartbeat))
	a.publishRoomPresence(ctx, poll, t0.Add(2*time.Minute+haHeartbeat))
	if fake.count() != 3 {
		t.Fatal("heartbeat")
	}
	// A hidden client is not counted.
	if _, err := a.db.Exec(ctx, `UPDATE wifi_clients SET hidden=TRUE`); err != nil {
		t.Fatal(err)
	}
	a.publishRoomPresence(ctx, poll, t0.Add(3*time.Minute+haHeartbeat))
	zero := map[string]string{}
	for _, m := range fake.last().Msgs {
		zero[m.Topic] = string(m.Payload)
	}
	if fake.count() != 4 || zero["openmanage/room/bed/count"] != "0" {
		t.Fatalf("hidden clients are not counted: %v", zero)
	}
	// Failure: status recorded with a fixed message, then backoff.
	fake.setErr(errors.New("dial failed password=" + haTestPassword))
	if _, err := a.db.Exec(ctx, `UPDATE wifi_clients SET hidden=FALSE`); err != nil {
		t.Fatal(err)
	}
	setSeen(t0.Add(4*time.Minute + haHeartbeat))
	now := t0.Add(4*time.Minute + haHeartbeat)
	a.publishRoomPresence(ctx, poll, now)
	s, _ := a.loadHASettings(ctx)
	if fake.count() != 5 || s.LastStatus != "error" || strings.Contains(s.LastMessage, haTestPassword) || s.LastMessage == "" {
		t.Fatalf("failure status: %d %+v", fake.count(), s)
	}
	a.publishRoomPresence(ctx, poll, now.Add(time.Minute))
	if fake.count() != 5 {
		t.Fatal("must back off after a failure")
	}
	fake.setErr(nil)
	setSeen(t0.Add(4*time.Minute + haHeartbeat + haRetryBackoff))
	a.publishRoomPresence(ctx, poll, now.Add(haRetryBackoff))
	if s, _ = a.loadHASettings(ctx); fake.count() != 6 || s.LastStatus != "ok" || s.LastSuccessAt == nil || len(s.PublishedRooms) != 2 {
		t.Fatalf("recovered: %d %+v", fake.count(), s)
	}
}

func TestPublishSkippedWhenDisabledOrNoRooms(t *testing.T) {
	a, _, fake, adminID := haTestApp(t)
	ctx := context.Background()
	a.publishRoomPresence(ctx, time.Minute, time.Now())
	if fake.count() != 0 {
		t.Fatal("nothing is sent before the feature is configured")
	}
	if rec := putHA(t, a, adminID, `{"host":"ha.local"}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	a.publishRoomPresence(ctx, time.Minute, time.Now())
	if fake.count() != 0 {
		t.Fatal("configured but not enabled: nothing is sent")
	}
	enableHA(t, a, adminID)
	if _, err := a.db.Exec(ctx, `UPDATE floor_plan SET layout='{"rooms":[],"placements":[]}'`); err != nil {
		t.Fatal(err)
	}
	a.publishRoomPresence(ctx, time.Minute, time.Now())
	if fake.count() != 0 {
		t.Fatal("no rooms, nothing to publish")
	}
}

// Disabling clears the retained discovery and state topics; a room removed from the plan is
// cleared on the next publish; an unreachable broker keeps the list for a retry.
func TestHomeAssistantDisableClearsRetainedTopics(t *testing.T) {
	a, ids, fake, adminID := haTestApp(t)
	ctx := context.Background()
	enableHA(t, a, adminID)
	now := time.Now()
	a.publishRoomPresence(ctx, time.Minute, now)
	if fake.count() != 1 {
		t.Fatal("publish")
	}
	// Remove the bedroom from the plan: the next publish clears its topics.
	layout := `{"rooms":[{"id":"hall","name":"Hall","x":0,"y":0,"w":5,"h":5}],"placements":[{"device_id":"` + ids["AP1"] + `","x":2,"y":2}]}`
	if _, err := a.db.Exec(ctx, `UPDATE floor_plan SET layout=$1`, layout); err != nil {
		t.Fatal(err)
	}
	a.publishRoomPresence(ctx, time.Minute, now.Add(time.Minute))
	var cleared []string
	for _, m := range fake.last().Msgs {
		if len(m.Payload) == 0 {
			if !m.Retain {
				t.Fatalf("clear messages are retained: %+v", m)
			}
			cleared = append(cleared, m.Topic)
		}
	}
	if len(cleared) != 2 || !strings.Contains(strings.Join(cleared, " "), "homeassistant/sensor/openmanage/bed/config") ||
		!strings.Contains(strings.Join(cleared, " "), "openmanage/room/bed/count") {
		t.Fatalf("removed room not cleared: %v", cleared)
	}
	if s, _ := a.loadHASettings(ctx); len(s.PublishedRooms) != 1 || s.PublishedRooms[0] != "hall" {
		t.Fatalf("%+v", s.PublishedRooms)
	}
	// Broker unreachable while disabling: settings are saved, the room list is kept.
	fake.setErr(errors.New("down"))
	before := fake.count()
	if rec := putHA(t, a, adminID, `{"enabled":false}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	s, _ := a.loadHASettings(ctx)
	if s.Enabled || len(s.PublishedRooms) != 1 || s.LastStatus != "error" || fake.count() != before+1 {
		t.Fatalf("unreachable broker keeps the list: %+v calls=%d", s, fake.count())
	}
	// The loop retries while the feature is off, after the backoff, and then forgets the list.
	a.publishRoomPresence(ctx, time.Minute, time.Now())
	fake.setErr(nil)
	a.ha.reset()
	a.publishRoomPresence(ctx, time.Minute, time.Now())
	last := fake.last()
	if len(last.Msgs) != 2 || len(last.Msgs[0].Payload) != 0 || len(last.Msgs[1].Payload) != 0 {
		t.Fatalf("retry clears: %+v", last.Msgs)
	}
	if s, _ = a.loadHASettings(ctx); len(s.PublishedRooms) != 0 || s.LastStatus != "ok" {
		t.Fatalf("%+v", s)
	}
	after := fake.count()
	a.publishRoomPresence(ctx, time.Minute, time.Now().Add(time.Hour))
	if fake.count() != after {
		t.Fatal("once cleared and disabled, nothing more is sent")
	}
	// Disabling while reachable clears immediately.
	enableHA(t, a, adminID)
	a.publishRoomPresence(ctx, time.Minute, time.Now())
	before = fake.count()
	if rec := putHA(t, a, adminID, `{"enabled":false}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if fake.count() != before+1 {
		t.Fatal("disable clears at once")
	}
	if s, _ = a.loadHASettings(ctx); len(s.PublishedRooms) != 0 {
		t.Fatalf("%+v", s)
	}
}

// Changing the topic prefix clears the topics under the old prefix, with the old credentials.
func TestHomeAssistantPrefixChangeClearsOldTopics(t *testing.T) {
	a, _, fake, adminID := haTestApp(t)
	ctx := context.Background()
	enableHA(t, a, adminID)
	a.publishRoomPresence(ctx, time.Minute, time.Now())
	if rec := putHA(t, a, adminID, `{"topic_prefix":"house"}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	last := fake.last()
	if len(last.Msgs) != 4 || !strings.HasPrefix(last.Msgs[1].Topic, "openmanage/room/") || len(last.Msgs[1].Payload) != 0 {
		t.Fatalf("old topics are cleared: %+v", last.Msgs)
	}
	if last.Cfg.Password != haTestPassword {
		t.Fatal("the clear uses the stored credentials")
	}
	// The next publish uses the new prefix.
	a.publishRoomPresence(ctx, time.Minute, time.Now())
	if m := fake.last().Msgs[1]; !strings.HasPrefix(m.Topic, "house/room/") {
		t.Fatalf("%+v", m)
	}
}

func TestHomeAssistantSendTest(t *testing.T) {
	a, _, fake, adminID := haTestApp(t)
	ctx := context.Background()
	rec := httptest.NewRecorder()
	a.testHomeAssistant(rec, haReq(http.MethodPost, "/api/home-assistant/test", "admin", adminID, ""))
	if rec.Code != http.StatusBadRequest || fake.count() != 0 {
		t.Fatalf("no broker saved: %d", rec.Code)
	}
	if rec := putHA(t, a, adminID, `{"host":"ha.local","username":"`+haTestUsername+`","password":"`+haTestPassword+`"}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	rec = httptest.NewRecorder()
	a.testHomeAssistant(rec, haReq(http.MethodPost, "/api/home-assistant/test", "admin", adminID, ""))
	if rec.Code != http.StatusOK || fake.count() != 1 || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	m := fake.last().Msgs
	if len(m) != 1 || m[0].Topic != "openmanage/test" || m[0].Retain || string(m[0].Payload) != haTestPayload {
		t.Fatalf("the test message is one plain, non-retained message: %+v", m)
	}
	// A failure is shown as a fixed message that holds no secret.
	fake.setErr(errMQTTAuth)
	rec = httptest.NewRecorder()
	a.testHomeAssistant(rec, haReq(http.MethodPost, "/api/home-assistant/test", "admin", adminID, ""))
	if !strings.Contains(rec.Body.String(), `"status":"error"`) || !strings.Contains(rec.Body.String(), errMQTTAuth.Error()) || strings.Contains(rec.Body.String(), haTestPassword) {
		t.Fatalf("%s", rec.Body)
	}
	var audits int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='home_assistant.test'`).Scan(&audits); err != nil || audits != 2 {
		t.Fatalf("audits=%d err=%v", audits, err)
	}
}

// Without the server encryption key the credentials cannot be stored, and nothing is saved.
func TestHomeAssistantNeedsEncryptionKeyForCredentials(t *testing.T) {
	a, _, _, adminID := haTestApp(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", "")
	rec := putHA(t, a, adminID, `{"host":"ha.local","username":"u","password":"p"}`)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if s, _ := a.loadHASettings(context.Background()); s.Host != "" || s.Credentials != nil {
		t.Fatalf("%+v", s)
	}
}

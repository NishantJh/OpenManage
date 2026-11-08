package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestHAWSURL(t *testing.T) {
	good := map[string]string{
		"http://homeassistant.local:8123": "ws://homeassistant.local:8123/api/websocket",
		"https://ha.example.com/":         "wss://ha.example.com/api/websocket",
		"http://192.168.1.10:8123":        "ws://192.168.1.10:8123/api/websocket",
	}
	for in, want := range good {
		if got, ok := haWSURL(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "ha.local", "ftp://ha.local", "http://u:p@ha.local", "http://ha.local/x", "http://ha.local?a=1", "http://ha.local:0", "http://"} {
		if _, ok := haWSURL(bad); ok {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestAnchorsFromRegistry(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	off := "user"
	reg := haRegistry{
		Areas: []haArea{{ID: "lr", Name: "Living room"}, {ID: "lr", Name: "dup"}, {ID: "bed", Name: "Bedroom"}},
		Devices: []haDeviceEntry{
			{Name: "TV", AreaID: "lr", Connections: [][]string{{"mac", "AA:BB:CC:00:00:01"}}},
			{Name: "Plug", NameByUser: "Lamp plug", AreaID: "bed", Connections: [][]string{{"mac", "aa:bb:cc:00:00:02"}, {"zigbee", "x"}, {"mac", "bad"}}},
			{Name: "Off", AreaID: "bed", DisabledBy: &off, Connections: [][]string{{"mac", "aa:bb:cc:00:00:03"}}},
			{Name: "No area", Connections: [][]string{{"mac", "aa:bb:cc:00:00:04"}}},
			{Name: "Unknown area", AreaID: "gone", Connections: [][]string{{"mac", "aa:bb:cc:00:00:05"}}},
			{Name: "Twin", AreaID: "lr", Connections: [][]string{{"mac", "aa-bb-cc-00-00-01"}}},
		},
	}
	areas, anchors := haAnchorsFromRegistry(reg, key)
	if len(areas) != 2 || len(anchors) != 2 {
		t.Fatalf("areas %v anchors %v", areas, anchors)
	}
	if anchors[0].Name != "TV" || anchors[1].Name != "Lamp plug" || anchors[1].AreaID != "bed" {
		t.Fatalf("anchors %+v", anchors)
	}
	if string(anchors[0].MACKey) != string(clientKey(key, "aa:bb:cc:00:00:01")) {
		t.Fatal("anchor key must be the Wi-Fi client key of the normalised address")
	}
}

func TestHAWSFetcherProtocol(t *testing.T) {
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.WriteMessage(websocket.TextMessage, []byte(`{"type":"auth_required"}`))
		var auth map[string]any
		_ = c.ReadJSON(&auth)
		if auth["access_token"] != "good-token" {
			_ = c.WriteMessage(websocket.TextMessage, []byte(`{"type":"auth_invalid"}`))
			return
		}
		_ = c.WriteMessage(websocket.TextMessage, []byte(`{"type":"auth_ok"}`))
		for i := 0; i < 2; i++ {
			var req struct {
				ID   int    `json:"id"`
				Type string `json:"type"`
			}
			if c.ReadJSON(&req) != nil {
				return
			}
			res := `[{"area_id":"lr","name":"Living room"}]`
			if req.Type == "config/device_registry/list" {
				res = `[{"name":"TV","area_id":"lr","disabled_by":null,"connections":[["mac","aa:bb:cc:00:00:01"]]}]`
			}
			_ = c.WriteMessage(websocket.TextMessage, []byte(`{"id":`+itoaTest(req.ID)+`,"type":"result","success":true,"result":`+res+`}`))
		}
	}))
	defer srv.Close()
	reg, err := haWSFetcher{}.Fetch(context.Background(), srv.URL, "", "good-token")
	if err != nil || len(reg.Areas) != 1 || len(reg.Devices) != 1 || reg.Devices[0].Name != "TV" {
		t.Fatalf("%v %+v", err, reg)
	}
	if _, err := (haWSFetcher{}).Fetch(context.Background(), srv.URL, "", "wrong"); err == nil || !strings.Contains(err.Error(), "refused the token") {
		t.Fatalf("bad token: %v", err)
	}
	if _, err := (haWSFetcher{}).Fetch(context.Background(), "http://127.0.0.1:1", "", "x"); err == nil {
		t.Fatal("unreachable must fail")
	}
	if _, err := (haWSFetcher{}).Fetch(context.Background(), "ftp://x", "", "x"); err == nil {
		t.Fatal("bad scheme must fail")
	}
}

func itoaTest(n int) string { return string(rune('0' + n)) }

type fakeRegistry struct {
	reg    haRegistry
	err    error
	tokens []string
}

func (f *fakeRegistry) Fetch(_ context.Context, _, _, token string) (haRegistry, error) {
	f.tokens = append(f.tokens, token)
	return f.reg, f.err
}

func haAPIReq(method, target, role, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	return req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: calUserID, Role: role}))
}

func TestHAPlacementAnchorsEndToEnd(t *testing.T) {
	a, ids := newWifiTestApp(t)
	putTestLayout(t, a, ids)
	ctx := context.Background()
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role) VALUES('admin','not-a-real-hash','admin') RETURNING id::text`).Scan(&calUserID); err != nil {
		t.Fatal(err)
	}
	tv := phone(7)
	fake := &fakeRegistry{reg: haRegistry{
		Areas:   []haArea{{ID: "bedroom", Name: "Bedroom"}},
		Devices: []haDeviceEntry{{Name: "Bedroom TV", AreaID: "bedroom", Connections: [][]string{{"mac", tv.MAC}}}},
	}}
	a.haAPI = fake
	do := func(h http.HandlerFunc, method, target, role, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := haAPIReq(method, target, role, body)
		if i := strings.LastIndex(target, "/"); strings.Contains(target, "/areas/") || strings.Contains(target, "/anchors/") {
			req.SetPathValue("id", target[i+1:])
		}
		h(rec, req)
		return rec
	}
	// Roles: administrator only.
	if rec := do(a.getHAAPI, "GET", "/api/home-assistant/api", "operator", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("operator: %d", rec.Code)
	}
	// Cannot enable without address and token.
	if rec := do(a.putHAAPI, "PUT", "/api/home-assistant/api", "admin", `{"enabled":true}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("enable without token: %d", rec.Code)
	}
	if rec := do(a.putHAAPI, "PUT", "/api/home-assistant/api", "admin", `{"url":"http://u:p@ha.local"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad url: %d", rec.Code)
	}
	rec := do(a.putHAAPI, "PUT", "/api/home-assistant/api", "admin", `{"url":"http://ha.local:8123/","token":"secret-token-123"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "secret-token-123") || !strings.Contains(rec.Body.String(), `"token_set":true`) {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	var stored []byte
	if err := a.db.QueryRow(ctx, `SELECT token_ciphertext FROM ha_api_settings`).Scan(&stored); err != nil || strings.Contains(string(stored), "secret-token") || len(stored) == 0 {
		t.Fatalf("token must be sealed: %v", err)
	}
	// Failed sync keeps the error visible and the token out of it.
	fake.err = errors.New("Home Assistant refused the token")
	rec = do(a.syncHAAPI, "POST", "/api/home-assistant/api/sync", "admin", "")
	if !strings.Contains(rec.Body.String(), `"status":"error"`) || strings.Contains(rec.Body.String(), "secret-token") {
		t.Fatalf("failed sync: %s", rec.Body)
	}
	fake.err = nil
	rec = do(a.syncHAAPI, "POST", "/api/home-assistant/api/sync", "admin", "")
	if len(fake.tokens) != 2 || fake.tokens[1] != "secret-token-123" || !strings.Contains(rec.Body.String(), `"name":"Bedroom TV"`) || !strings.Contains(rec.Body.String(), `"matched":false`) {
		t.Fatalf("sync: %v %s", fake.tokens, rec.Body)
	}
	// The TV connects to AP1 and is heard by AP2.
	now := time.Now()
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{{MAC: tv.MAC, Interface: "phy0-ap0", Signal: intp(-60)}}); err != nil {
		t.Fatal(err)
	}
	if err := a.applySignalPoll(ctx, ids["AP1"], mergeSignalObs([]polledClient{{MAC: tv.MAC, Signal: intp(-60)}}, nil), now); err != nil {
		t.Fatal(err)
	}
	if err := a.applySignalPoll(ctx, ids["AP2"], mergeSignalObs(nil, []usteerObs{{MAC: tv.MAC, Signal: -50}}), now); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		var n int
		_ = a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_room_samples WHERE anchor_key IS NOT NULL`).Scan(&n)
		return n
	}
	// Disabled and unmapped: nothing is stored.
	a.refreshAnchorSamples(ctx)
	if count() != 0 {
		t.Fatal("an unmapped area must not create fingerprints")
	}
	if rec := do(a.putHAAPIArea, "PUT", "/api/home-assistant/api/areas/bedroom", "admin", `{"room_id":"nope"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown room: %d", rec.Code)
	}
	if rec := do(a.putHAAPIArea, "PUT", "/api/home-assistant/api/areas/missing", "admin", `{"room_id":"bed"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown area: %d", rec.Code)
	}
	if rec := do(a.putHAAPIArea, "PUT", "/api/home-assistant/api/areas/bedroom", "admin", `{"room_id":"bed"}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"matched":true`) {
		t.Fatalf("map: %d %s", rec.Code, rec.Body)
	}
	if rec := do(a.putHAAPI, "PUT", "/api/home-assistant/api", "admin", `{"enabled":true}`); rec.Code != http.StatusOK {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body)
	}
	a.haState.mark(time.Now()) // registries already read
	a.haAPITick(ctx, time.Now())
	if count() != 1 {
		t.Fatalf("anchor fingerprint missing: %d", count())
	}
	var room string
	var created time.Time
	_ = a.db.QueryRow(ctx, `SELECT room_id, created_at FROM wifi_room_samples WHERE anchor_key IS NOT NULL`).Scan(&room, &created)
	a.refreshAnchorSamples(ctx)
	var created2 time.Time
	_ = a.db.QueryRow(ctx, `SELECT created_at FROM wifi_room_samples WHERE anchor_key IS NOT NULL`).Scan(&created2)
	if room != "bed" || !created2.Equal(created) {
		t.Fatalf("room %q; the fingerprint must not be rewritten within the refresh period", room)
	}
	// Reset of a room's hand-made samples leaves anchors alone.
	rec = httptest.NewRecorder()
	a.resetCalibration(rec, calReq("DELETE", "/api/wifi/calibration?room_id=bed", nil, "admin"))
	if rec.Code != http.StatusNoContent || count() != 1 {
		t.Fatalf("reset must keep anchors: %d %d", rec.Code, count())
	}
	// Excluding removes the fingerprint and keeps it away.
	var id string
	_ = a.db.QueryRow(ctx, `SELECT encode(mac_key,'hex') FROM ha_anchors`).Scan(&id)
	if rec := do(a.putHAAPIAnchor, "PUT", "/api/home-assistant/api/anchors/"+id, "admin", `{"excluded":true}`); rec.Code != http.StatusOK || count() != 0 {
		t.Fatalf("exclude: %d %d", rec.Code, count())
	}
	a.refreshAnchorSamples(ctx)
	if count() != 0 {
		t.Fatal("an excluded anchor must stay out")
	}
	do(a.putHAAPIAnchor, "PUT", "/api/home-assistant/api/anchors/"+id, "admin", `{"excluded":false}`)
	a.refreshAnchorSamples(ctx)
	if count() != 1 {
		t.Fatal("included again")
	}
	// A re-sync that no longer lists the device drops its fingerprint; turning off drops the rest.
	fake.reg.Devices = nil
	if err := a.syncHA(ctx); err != nil || count() != 0 {
		t.Fatalf("resync: %v %d", err, count())
	}
	fake.reg.Devices = []haDeviceEntry{{Name: "Bedroom TV", AreaID: "bedroom", Connections: [][]string{{"mac", tv.MAC}}}}
	_ = a.syncHA(ctx)
	a.refreshAnchorSamples(ctx)
	if rec := do(a.putHAAPI, "PUT", "/api/home-assistant/api", "admin", `{"enabled":false,"clear_token":true}`); rec.Code != http.StatusOK || count() != 0 {
		t.Fatalf("disable: %d %d", rec.Code, count())
	}
	var audits int
	_ = a.db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action LIKE 'home_assistant_api.%' AND details::text LIKE '%secret%'`).Scan(&audits)
	if audits != 0 {
		t.Fatal("the token must never reach the audit log")
	}
}

// A device that moves to a new area while its old area vanishes must lose its old fingerprint.
func TestHAStoreDropsFingerprintsOfVanishedAreas(t *testing.T) {
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	k := []byte("k1-0123456789abcdef0123456789abc")
	if err := a.storeHARegistry(ctx, []haArea{{ID: "old", Name: "Old"}}, []haAnchorEntry{{MACKey: k, AreaID: "old", Name: "TV"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_room_samples(room_id,room_name,signals,anchor_key) VALUES('hall','Hall','{"a":-50,"b":-60}',$1)`, k); err != nil {
		t.Fatal(err)
	}
	if err := a.storeHARegistry(ctx, []haArea{{ID: "new", Name: "New"}}, []haAnchorEntry{{MACKey: k, AreaID: "new", Name: "TV"}}); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_room_samples WHERE anchor_key IS NOT NULL`).Scan(&n)
	if n != 0 {
		t.Fatalf("stale fingerprint kept: %d", n)
	}
}

func TestHACAMustHoldOnlyCertificates(t *testing.T) {
	// A self-signed certificate plus a (fake) private key block must be refused.
	cert := "-----BEGIN CERTIFICATE-----\nMIIBhTCCASugAwIBAgIQIRi6zePL6mKjOipn+dNuaTAKBggqhkjOPQQDAjASMRAw\nDgYDVQQKEwdBY21lIENvMB4XDTE3MTAyMDE5NDMwNloXDTE4MTAyMDE5NDMwNlow\nEjEQMA4GA1UEChMHQWNtZSBDbzBZMBMGByqGSM49AgEGCCqGSM49AwEHA0IABD0d\n7VNhbWvZLWPuj/RtHFjvtJBEwOkhbN/BnnE8rnZR8+sbwnc/KhCk3FhnpHZnQz7B\n5aETbbIgmuvewdjvSBSjYzBhMA4GA1UdDwEB/wQEAwICpDATBgNVHSUEDDAKBggr\nBgEFBQcDATAPBgNVHRMBAf8EBTADAQH/MCkGA1UdEQQiMCCCDmxvY2FsaG9zdDo1\nNDUzgg4xMjcuMC4wLjE6NTQ1MzAKBggqhkjOPQQDAgNIADBFAiEA2zpJEPQyz6/l\nWf86aX6PepsntZv2GYlA5UpabfT2EZICICpJ5h/iI+i341gBmLiAFQOyTDT+/wQc\n6MF9+Yw1Yy0t\n-----END CERTIFICATE-----\n"
	key := "-----BEGIN PRIVATE KEY-----\nMEECAQAwEwYHKoZIzj0CAQYIKoZIzj0DAQcEJzAlAgEBBCBfake\n-----END PRIVATE KEY-----\n"
	if !validCAPEM(cert) {
		t.Fatal("a plain certificate must be accepted")
	}
	if validCAPEM(cert + key) {
		t.Fatal("a private key next to the certificate must be refused")
	}
}

func TestHAFetcherRejectsNullRegistry(t *testing.T) {
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.WriteMessage(websocket.TextMessage, []byte(`{"type":"auth_required"}`))
		var auth map[string]any
		_ = c.ReadJSON(&auth)
		_ = c.WriteMessage(websocket.TextMessage, []byte(`{"type":"auth_ok"}`))
		for i := 0; i < 2; i++ {
			var req struct {
				ID int `json:"id"`
			}
			if c.ReadJSON(&req) != nil {
				return
			}
			_ = c.WriteMessage(websocket.TextMessage, []byte(`{"id":`+itoaTest(req.ID)+`,"type":"result","success":true,"result":null}`))
		}
	}))
	defer srv.Close()
	if _, err := (haWSFetcher{}).Fetch(context.Background(), srv.URL, "", "t"); err == nil {
		t.Fatal("a null registry must be refused")
	}
}

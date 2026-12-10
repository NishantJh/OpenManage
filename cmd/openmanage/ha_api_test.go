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
		for i := 0; i < 4; i++ {
			var req struct {
				ID   int    `json:"id"`
				Type string `json:"type"`
			}
			if c.ReadJSON(&req) != nil {
				return
			}
			res := `[{"area_id":"lr","name":"Living room"}]`
			switch req.Type {
			case "config/device_registry/list":
				res = `[{"id":"dev1","name":"TV","area_id":"lr","disabled_by":null,"connections":[["mac","aa:bb:cc:00:00:01"]]},{"id":"dev2","name":"Motion","area_id":"lr","disabled_by":null,"connections":[["zigbee","00:15:8d:00"]],"identifiers":[["zha","00:15:8d:00"]]}]`
			case "config/entity_registry/list":
				res = `[{"entity_id":"binary_sensor.lr_motion","device_id":"dev2","area_id":"","disabled_by":null,"platform":"zha","device_class":"motion"}]`
			case "get_states":
				res = `[{"entity_id":"binary_sensor.lr_motion","state":"on","last_changed":"2026-11-23T06:00:00Z","attributes":{"device_class":"motion","friendly_name":"LR Motion"}}]`
			}
			_ = c.WriteMessage(websocket.TextMessage, []byte(`{"id":`+itoaTest(req.ID)+`,"type":"result","success":true,"result":`+res+`}`))
		}
	}))
	defer srv.Close()
	reg, err := haWSFetcher{}.Fetch(context.Background(), srv.URL, "", "good-token")
	if err != nil || len(reg.Areas) != 1 || len(reg.Devices) != 2 || reg.Devices[0].Name != "TV" || len(reg.Entities) != 1 || len(reg.States) != 1 {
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
	if err := a.storeHARegistry(ctx, []haArea{{ID: "old", Name: "Old"}}, []haAnchorEntry{{MACKey: k, AreaID: "old", Name: "TV"}}, nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_room_samples(room_id,room_name,signals,anchor_key) VALUES('hall','Hall','{"a":-50,"b":-60}',$1)`, k); err != nil {
		t.Fatal(err)
	}
	if err := a.storeHARegistry(ctx, []haArea{{ID: "new", Name: "New"}}, []haAnchorEntry{{MACKey: k, AreaID: "new", Name: "TV"}}, nil, false); err != nil {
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

func TestRefuseLinkLocalDial(t *testing.T) {
	t.Parallel()
	for _, blocked := range []string{
		"169.254.169.254:80",
		"[fe80::1]:8123",
		"0.0.0.0:1883",
		"0.1.2.3:8123",
		"224.0.0.1:1883",
	} {
		if err := refuseLinkLocalDial("tcp", blocked, nil); err == nil {
			t.Errorf("refuseLinkLocalDial(%q) = nil, want error", blocked)
		}
	}
	for _, allowed := range []string{
		"127.0.0.1:8123",
		"[::1]:1883",
		"192.168.1.50:8123",
		"10.0.0.5:1883",
	} {
		if err := refuseLinkLocalDial("tcp", allowed, nil); err != nil {
			t.Errorf("refuseLinkLocalDial(%q) = %v, want nil", allowed, err)
		}
	}
}

func TestZigbeeHintsFromRegistry(t *testing.T) {
	off := "user"
	stAttr := haStateEntry{EntityID: "binary_sensor.hall_presence", State: "on", LastChanged: "2026-11-23T05:30:00Z"}
	stAttr.Attributes.DeviceClass = "presence"
	stAttr.Attributes.FriendlyName = "Hall Radar Friendly"
	reg := haRegistry{
		Areas: []haArea{{ID: "kitchen", Name: "Kitchen"}, {ID: "hall", Name: "Hallway"}},
		Devices: []haDeviceEntry{
			{ID: "d-z", Name: "Kitchen Occupancy", AreaID: "kitchen", Identifiers: [][]string{{"zha", "00:11"}}},
			{ID: "d-mqtt", Name: "Hall Motion", AreaID: "", Identifiers: [][]string{{"mqtt", "zigbee2mqtt_0x123"}}},
			{ID: "d-ovr", Name: "Overridden Sensor", AreaID: "kitchen", Identifiers: [][]string{{"zha", "00:55"}}},
			{ID: "d-attr", Name: "", AreaID: "hall", Identifiers: [][]string{{"zha", "00:66"}}},
			{ID: "d-wifi", Name: "WiFi Motion", AreaID: "kitchen", Connections: [][]string{{"mac", "aa:bb:cc:dd:ee:01"}}, Identifiers: [][]string{{"zha", "00:22"}}},
			{ID: "d-off", Name: "Off Sensor", AreaID: "kitchen", DisabledBy: &off, Identifiers: [][]string{{"zha", "00:33"}}},
			{ID: "d-noarea", Name: "No Area", AreaID: "missing", Identifiers: [][]string{{"deconz", "00:44"}}},
		},
		Entities: []haEntityEntry{
			{EntityID: "binary_sensor.kitchen_occ", DeviceID: "d-z", Platform: "zha", DeviceClass: "occupancy"},
			{EntityID: "binary_sensor.kitchen_door", DeviceID: "d-z", Platform: "zha", DeviceClass: "door"},
			{EntityID: "sensor.kitchen_temp", DeviceID: "d-z", Platform: "zha", DeviceClass: "temperature"},
			{EntityID: "binary_sensor.kitchen_dis", DeviceID: "d-z", Platform: "zha", DeviceClass: "motion", DisabledBy: &off},
			{EntityID: "binary_sensor.hall_motion", DeviceID: "d-mqtt", AreaID: "hall", OriginalDeviceClass: "motion"},
			{EntityID: "binary_sensor.ovr_hall", DeviceID: "d-ovr", AreaID: "hall", Platform: "zha", DeviceClass: "motion"},
			{EntityID: "binary_sensor.ovr_missing", DeviceID: "d-ovr", AreaID: "unknown-area", Platform: "zha", DeviceClass: "motion"},
			{EntityID: "binary_sensor.hall_presence", DeviceID: "d-attr", Platform: "zha"},
			{EntityID: "binary_sensor.wifi_occ", DeviceID: "d-wifi", Platform: "zha", DeviceClass: "occupancy"},
			{EntityID: "binary_sensor.off_occ", DeviceID: "d-off", Platform: "zha", DeviceClass: "presence"},
			{EntityID: "binary_sensor.noarea_occ", DeviceID: "d-noarea", Platform: "deconz", DeviceClass: "presence"},
		},
		States: []haStateEntry{
			{EntityID: "binary_sensor.kitchen_occ", State: "on", LastChanged: "2026-11-23T05:00:00Z"},
			{EntityID: "binary_sensor.hall_motion", State: "off", LastChanged: "2026-11-23T04:00:00Z"},
			stAttr,
		},
	}
	hints := haZigbeeHintsFromRegistry(reg)
	if len(hints) != 4 {
		t.Fatalf("got %d hints (%+v), want 4", len(hints), hints)
	}
	if hints[0].EntityID != "binary_sensor.hall_motion" || hints[0].AreaID != "hall" || hints[0].Occupied || hints[0].SensorKind != "motion" {
		t.Fatalf("unexpected hall_motion hint: %+v", hints[0])
	}
	if hints[1].EntityID != "binary_sensor.hall_presence" || hints[1].DeviceName != "Hall Radar Friendly" || hints[1].SensorKind != "presence" || !hints[1].Occupied {
		t.Fatalf("unexpected hall_presence hint: %+v", hints[1])
	}
	if hints[2].EntityID != "binary_sensor.kitchen_occ" || !hints[2].Occupied || hints[2].LastChanged == nil || hints[2].SensorKind != "occupancy" {
		t.Fatalf("unexpected kitchen_occ hint: %+v", hints[2])
	}
	if hints[3].EntityID != "binary_sensor.ovr_hall" || hints[3].AreaID != "hall" {
		t.Fatalf("unexpected ovr_hall hint: %+v", hints[3])
	}

	// Optional entity_registry / get_states failures must degrade gracefully and flag HintsIncomplete.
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
		// Send an event frame before results to ensure non-result frames are skipped cleanly.
		_ = c.WriteMessage(websocket.TextMessage, []byte(`{"type":"event","event":{}}`))
		for i := 0; i < 4; i++ {
			var req struct {
				ID   int    `json:"id"`
				Type string `json:"type"`
			}
			if c.ReadJSON(&req) != nil {
				return
			}
			if req.ID <= 2 {
				res := `[{"area_id":"lr","name":"Living room"}]`
				if req.ID == 2 {
					res = `[{"id":"d1","name":"TV","area_id":"lr","connections":[["mac","aa:bb:cc:00:00:01"]]}]`
				}
				_ = c.WriteMessage(websocket.TextMessage, []byte(`{"id":`+itoaTest(req.ID)+`,"type":"result","success":true,"result":`+res+`}`))
			} else {
				_ = c.WriteMessage(websocket.TextMessage, []byte(`{"id":`+itoaTest(req.ID)+`,"type":"result","success":false}`))
			}
		}
	}))
	defer srv.Close()
	gotReg, err := haWSFetcher{}.Fetch(context.Background(), srv.URL, "", "tok")
	if err != nil || !gotReg.HintsIncomplete || len(gotReg.Areas) != 1 || len(gotReg.Devices) != 1 || len(gotReg.Entities) != 0 {
		t.Fatalf("graceful degradation failed: err=%v reg=%+v", err, gotReg)
	}

	// If IDs 3 and 4 arrive first and connection drops before ID 2, Fetch MUST fail (not wipe DB).
	dropSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.WriteMessage(websocket.TextMessage, []byte(`{"type":"auth_required"}`))
		var auth map[string]any
		_ = c.ReadJSON(&auth)
		_ = c.WriteMessage(websocket.TextMessage, []byte(`{"type":"auth_ok"}`))
		for i := 0; i < 4; i++ {
			var req struct {
				ID int `json:"id"`
			}
			_ = c.ReadJSON(&req)
		}
		_ = c.WriteMessage(websocket.TextMessage, []byte(`{"id":3,"type":"result","success":true,"result":[]}`))
		_ = c.WriteMessage(websocket.TextMessage, []byte(`{"id":4,"type":"result","success":true,"result":[]}`))
	}))
	defer dropSrv.Close()
	if _, err := (haWSFetcher{}).Fetch(context.Background(), dropSrv.URL, "", "tok"); err == nil {
		t.Fatal("incomplete read missing area/device registries must fail")
	}
}

func TestHAZigbeeHintsEndToEnd(t *testing.T) {
	a, ids := newWifiTestApp(t)
	putTestLayout(t, a, ids)
	ctx := context.Background()
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role) VALUES('admin-z','not-a-real-hash','admin') RETURNING id::text`).Scan(&calUserID); err != nil {
		t.Fatal(err)
	}
	fake := &fakeRegistry{reg: haRegistry{
		Areas: []haArea{{ID: "bedroom", Name: "Bedroom"}},
		Devices: []haDeviceEntry{
			{ID: "z1", Name: "Bedroom Presence", AreaID: "bedroom", Identifiers: [][]string{{"zha", "00:11:22"}}},
			{ID: "z2", Name: "Bedside Clear", AreaID: "bedroom", Identifiers: [][]string{{"zigbee2mqtt", "0x22"}}},
		},
		Entities: []haEntityEntry{
			{EntityID: "binary_sensor.bedroom_presence", DeviceID: "z1", Platform: "zha", DeviceClass: "occupancy"},
			{EntityID: "binary_sensor.bedroom_motion_dup", DeviceID: "z1", Platform: "zha", DeviceClass: "motion"},
			{EntityID: "binary_sensor.bedside_clear", DeviceID: "z2", Platform: "zigbee2mqtt", DeviceClass: "motion"},
		},
		States: []haStateEntry{
			{EntityID: "binary_sensor.bedroom_presence", State: "on", LastChanged: "2026-11-23T06:00:00Z"},
			{EntityID: "binary_sensor.bedroom_motion_dup", State: "on", LastChanged: "2026-11-23T05:55:00Z"},
			{EntityID: "binary_sensor.bedside_clear", State: "off", LastChanged: "2026-11-23T05:00:00Z"},
		},
	}}
	a.haAPI = fake
	rec := httptest.NewRecorder()
	a.putHAAPI(rec, haAPIReq("PUT", "/api/home-assistant/api", "admin", `{"url":"http://ha.local:8123","token":"tok-123"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("put settings: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	a.syncHAAPI(rec, haAPIReq("POST", "/api/home-assistant/api/sync", "admin", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"zigbee_hints"`) || !strings.Contains(rec.Body.String(), `"Bedroom Presence"`) {
		t.Fatalf("sync zigbee hints: %d %s", rec.Code, rec.Body)
	}
	var anchorCount int
	_ = a.db.QueryRow(ctx, `SELECT count(*) FROM ha_anchors`).Scan(&anchorCount)
	if anchorCount != 0 {
		t.Fatalf("Zigbee-only devices must never populate ha_anchors, got %d", anchorCount)
	}

	// Incomplete re-sync preserves existing Zigbee hints instead of wiping or zeroing them.
	savedReg := fake.reg
	fake.reg = haRegistry{Areas: savedReg.Areas, Devices: savedReg.Devices, HintsIncomplete: true}
	if err := a.syncHA(ctx); err != nil {
		t.Fatalf("incomplete hints sync: %v", err)
	}
	var hintCount int
	_ = a.db.QueryRow(ctx, `SELECT count(*) FROM ha_zigbee_hints`).Scan(&hintCount)
	if hintCount != 3 {
		t.Fatalf("incomplete sync must preserve 3 hints, got %d", hintCount)
	}
	fake.reg = savedReg

	// Map bedroom area -> "bed".
	rArea := haAPIReq("PUT", "/api/home-assistant/api/areas/bedroom", "admin", `{"room_id":"bed"}`)
	rArea.SetPathValue("id", "bedroom")
	rec = httptest.NewRecorder()
	a.putHAAPIArea(rec, rArea)
	if rec.Code != http.StatusOK {
		t.Fatalf("map area: %d %s", rec.Code, rec.Body)
	}

	// Disabled: floor plan omits room_hints.
	rec = httptest.NewRecorder()
	a.getFloorPlan(rec, haAPIReq("GET", "/api/floor-plan", "readonly", ""))
	if strings.Contains(rec.Body.String(), `"room_hints"`) {
		t.Fatalf("room_hints must be hidden while HA link is disabled: %s", rec.Body)
	}

	// Enabled: floor plan includes deduplicated room_hints, PUT /api/floor-plan preserves them, and calibration stays 0.
	rec = httptest.NewRecorder()
	a.putHAAPI(rec, haAPIReq("PUT", "/api/home-assistant/api", "admin", `{"enabled":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	a.getFloorPlan(rec, haAPIReq("GET", "/api/floor-plan", "readonly", ""))
	body := rec.Body.String()
	if !strings.Contains(body, `"room_hints"`) || !strings.Contains(body, `"sensor_count":3`) ||
		strings.Count(body, `"Bedroom Presence"`) != 1 {
		t.Fatalf("expected deduplicated multi-sensor room_hints: %s", body)
	}
	rec = httptest.NewRecorder()
	a.putFloorPlan(rec, haAPIReq("PUT", "/api/floor-plan", "admin", `{"rooms":[{"id":"bed","name":"Bedroom","x":0,"y":0,"w":4,"h":4}],"placements":[]}`))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"room_hints"`) {
		t.Fatalf("PUT /api/floor-plan must preserve room_hints: %d %s", rec.Code, rec.Body)
	}
	var calSamples int
	_ = a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_room_samples`).Scan(&calSamples)
	if calSamples != 0 {
		t.Fatalf("Zigbee hints must never create wifi_room_samples, got %d", calSamples)
	}
	// Complete re-sync with no Zigbee entities prunes stale rows.
	fake.reg.Entities = nil
	if err := a.syncHA(ctx); err != nil {
		t.Fatalf("prune sync: %v", err)
	}
	_ = a.db.QueryRow(ctx, `SELECT count(*) FROM ha_zigbee_hints`).Scan(&hintCount)
	if hintCount != 0 {
		t.Fatalf("expected stale Zigbee hints pruned to 0, got %d", hintCount)
	}
}

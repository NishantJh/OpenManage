package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// newWifiTestApp gives a PostgreSQL-backed app with tracking on and three APs: AP1 and AP2
// have SSH credentials, AP3 was added without a key.
func newWifiTestApp(t *testing.T) (*app, map[string]string) {
	t.Helper()
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=")
	ctx := context.Background()
	ids := map[string]string{}
	for i, name := range []string{"AP1", "AP2", "AP3"} {
		var id string
		if err := db.QueryRow(ctx, `INSERT INTO devices(name,address) VALUES($1,$2) RETURNING id::text`,
			name, fmt.Sprintf("192.168.1.%d", 2+i)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids[name] = id
		if name != "AP3" {
			if _, err := db.Exec(ctx, `INSERT INTO device_credentials(device_id,username,private_key_ciphertext,host_key_fingerprint)
				VALUES($1,'root','\x00','SHA256:test')`, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := db.Exec(ctx, `UPDATE monitoring_settings SET client_tracking_enabled=TRUE, client_poll_interval_seconds=300`); err != nil {
		t.Fatal(err)
	}
	return &app{db: db}, ids
}

func wifiClientsByMAC(t *testing.T, a *app) map[string]wifiClientView {
	t.Helper()
	rec := httptest.NewRecorder()
	a.listWifiClients(rec, httptest.NewRequest(http.MethodGet, "/api/wifi-clients", nil))
	var got []wifiClientView
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	out := map[string]wifiClientView{}
	for _, v := range got {
		out[v.MACHint] = v
	}
	return out
}

// phone returns a client whose masked MAC (first three octets) is unique per n.
func phone(n int) polledClient {
	return polledClient{MAC: fmt.Sprintf("%02x:bb:cc:00:00:01", n), Interface: "phy0-ap0"}
}

// Reproduces the field report: devices that moved to an AP OpenManage does not read stay red,
// "last on AP1", although they are connected.
func TestWifiClientsRoamToUnreadAP(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{phone(1), phone(2), phone(3)}); err != nil {
		t.Fatal(err)
	}
	if err := a.applyClientPoll(ctx, ids["AP2"], []polledClient{phone(4)}); err != nil {
		t.Fatal(err)
	}
	// Phone 2 walks to AP3, which has no SSH key, so only AP1's next poll says anything.
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{phone(1), phone(3)}); err != nil {
		t.Fatal(err)
	}
	got := wifiClientsByMAC(t, a)
	p2 := got[maskMAC(phone(2).MAC)]
	if p2.Connected || p2.DeviceID != ids["AP1"] {
		t.Fatalf("phone 2 should be red, last on AP1: %+v", p2)
	}
	if p1 := got[maskMAC(phone(1).MAC)]; !p1.Connected {
		t.Fatalf("phone 1 is still on AP1 and should be green: %+v", p1)
	}
}

// The AP's last poll also names its wireless interfaces, while the raw name is kept.
func TestWifiClientsShowWirelessInterfaceLabel(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	p := phone(5)
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{p}); err != nil {
		t.Fatal(err)
	}
	a.wifiLabels.set(ids["AP1"], map[string]string{"phy0-ap0": "HomeWiFi · 5 GHz"})
	c := wifiClientsByMAC(t, a)[maskMAC(p.MAC)]
	if c.InterfaceLabel != "HomeWiFi · 5 GHz" || c.Interface != "phy0-ap0" {
		t.Fatalf("label and physical name: %+v", c)
	}
}

// QS2: the client poll stores the link rate and retry counters from `iw station dump`; a
// usteer-only observation has no station data and must not overwrite them with NULL.
func TestApplySignalPollStoresStationRates(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	p := phone(9)
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{p}); err != nil {
		t.Fatal(err)
	}
	rate := 866
	packets, retries, failed := int64(1000), int64(12), int64(3)
	now := time.Now()
	if err := a.applySignalPoll(ctx, ids["AP1"], []signalObs{{MAC: p.MAC, Signal: -55, Connected: true, Source: "hostapd",
		LinkRateMbps: &rate, TxPackets: &packets, TxRetries: &retries, TxFailed: &failed}}, now); err != nil {
		t.Fatal(err)
	}
	read := func() (*int, *int64, *int64, *int64) {
		t.Helper()
		var gotRate *int
		var gotPackets, gotRetries, gotFailed *int64
		if err := a.db.QueryRow(ctx, `SELECT link_rate_mbps, tx_packets, tx_retries, tx_failed
			FROM wifi_signal_hourly WHERE device_id=$1`, ids["AP1"]).Scan(&gotRate, &gotPackets, &gotRetries, &gotFailed); err != nil {
			t.Fatal(err)
		}
		return gotRate, gotPackets, gotRetries, gotFailed
	}
	gotRate, gotPackets, gotRetries, gotFailed := read()
	if gotRate == nil || *gotRate != 866 || gotPackets == nil || *gotPackets != 1000 ||
		gotRetries == nil || *gotRetries != 12 || gotFailed == nil || *gotFailed != 3 {
		t.Fatalf("stored station rates = %v %v %v %v", gotRate, gotPackets, gotRetries, gotFailed)
	}
	if err := a.applySignalPoll(ctx, ids["AP1"], []signalObs{{MAC: p.MAC, Signal: -60, Connected: false, Source: "usteer"}}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	gotRate, gotPackets, _, _ = read()
	if gotRate == nil || *gotRate != 866 || gotPackets == nil || *gotPackets != 1000 {
		t.Fatalf("a usteer observation overwrote the station rates: %v %v", gotRate, gotPackets)
	}
}

// The status list names the AP that is never read, so the red devices above are explained.
func TestWifiPollStatusNamesAPWithoutKey(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	a.clientPolls.setStatus(ids["AP1"], true, "", 2)
	a.clientPolls.setStatus(ids["AP2"], false, "could not connect over SSH", 0)
	if _, err := a.db.Exec(ctx, `INSERT INTO devices(name,address,role) VALUES('gateway','192.168.1.1','router')`); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	a.wifiPollStatus(rec, httptest.NewRequest(http.MethodGet, "/api/wifi-clients/status", nil))
	var got []pollStatus
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	byID := map[string]pollStatus{}
	for _, s := range got {
		byID[s.DeviceID] = s
	}
	if len(got) != 3 || !byID[ids["AP1"]].OK || byID[ids["AP2"]].OK {
		t.Fatalf("unexpected statuses: %+v", got)
	}
	if s, ok := byID[ids["AP3"]]; !ok || s.OK || s.Error != noKeyPollError {
		t.Fatalf("AP3 without a key must be reported, got %+v", got)
	}
}

// A Home Assistant area mapped to a room is the administrator's manual choice: the map and the
// room counts use it ahead of calibration and the pin while the Home Assistant link is enabled.
func TestWifiClientRoomFromHomeAssistant(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	p := phone(6)
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{p}); err != nil {
		t.Fatal(err)
	}
	var key []byte
	if err := a.db.QueryRow(ctx, `SELECT client_key FROM wifi_clients WHERE mac_hint=$1`, maskMAC(p.MAC)).Scan(&key); err != nil {
		t.Fatal(err)
	}
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := a.db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`UPDATE wifi_client_state SET est_room_id='hall'`)
	mustExec(`UPDATE wifi_clients SET pinned_room_id='bed'`)
	mustExec(`INSERT INTO ha_areas(area_id,name,room_id) VALUES('living','Living room','living')`)
	mustExec(`INSERT INTO ha_anchors(mac_key,area_id,name) VALUES($1,'living','TV')`, key)
	mustExec(`UPDATE ha_api_settings SET enabled=TRUE`)
	mustExec(`UPDATE floor_plan SET layout='{"rooms":[{"id":"living","name":"Living room","x":0,"y":0,"w":5,"h":5},{"id":"hall","name":"Hall","x":6,"y":0,"w":5,"h":5},{"id":"bed","name":"Bedroom","x":0,"y":6,"w":5,"h":5}],"placements":[]}'`)

	want := func(room, source string) {
		t.Helper()
		c := wifiClientsByMAC(t, a)[maskMAC(p.MAC)]
		if c.RoomID != room || c.RoomSource != source {
			t.Fatalf("map room: want %s/%s, got %+v", room, source, c)
		}
		layout, err := a.loadFloorLayout(ctx)
		if err != nil {
			t.Fatal(err)
		}
		list, err := a.loadPresence(ctx, layout, 5*time.Minute, time.Hour, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for _, pc := range list {
			if hexString(pc.Key) == hexString(key) {
				if !pc.HaveRoom || pc.Room.ID != room {
					t.Fatalf("presence room: want %s, got %+v", room, pc)
				}
				return
			}
		}
		t.Fatal("client missing from presence")
	}
	want("living", "home_assistant")

	// Turning the link off leaves the manual pin in charge.
	mustExec(`UPDATE ha_api_settings SET enabled=FALSE`)
	want("bed", "pin")

	// Without a pin, calibration is the fallback.
	mustExec(`UPDATE wifi_clients SET pinned_room_id=NULL`)
	want("hall", "calibrated")

	// An excluded anchor does not force a room, even with the link on.
	mustExec(`UPDATE ha_api_settings SET enabled=TRUE`)
	mustExec(`UPDATE ha_anchors SET excluded=TRUE`)
	want("hall", "calibrated")
}

// Roam history is deleted by the configured retention, not a fixed 30 days.
func TestPruneUsesRoamHistoryDays(t *testing.T) {
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_clients(client_key,mac_ciphertext,mac_hint) VALUES ('\x01','\x00','aa:bb:cc')`); err != nil {
		t.Fatal(err)
	}
	for _, age := range []string{"2 hours", "3 days", "40 days"} {
		if _, err := a.db.Exec(ctx, `INSERT INTO wifi_client_events(client_key,kind,at) VALUES ('\x01','connect',NOW()-$1::interval)`, age); err != nil {
			t.Fatal(err)
		}
	}
	count := func() (n int) {
		if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM wifi_client_events`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	a.pruneWifiClients(ctx)
	if got := count(); got != 2 {
		t.Fatalf("default 30 days: want 2 events, got %d", got)
	}
	if _, err := a.db.Exec(ctx, `UPDATE monitoring_settings SET roam_history_days=1`); err != nil {
		t.Fatal(err)
	}
	a.pruneWifiClients(ctx)
	if got := count(); got != 1 {
		t.Fatalf("1 day: want 1 event, got %d", got)
	}
}

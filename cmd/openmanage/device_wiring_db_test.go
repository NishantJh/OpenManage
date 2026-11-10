package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeviceWiringRoundTrip(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	user := authUser{ID: userID, Username: "admin", Role: "admin"}
	call := func(method, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/devices/"+deviceID+"/wiring", strings.NewReader(body))
		req.SetPathValue("id", deviceID)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, user))
		rec := httptest.NewRecorder()
		if method == http.MethodGet {
			a.getDeviceWiring(rec, req)
		} else {
			a.putDeviceWiring(rec, req)
		}
		return rec
	}
	rec := call(http.MethodGet, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"port_count":0`) {
		t.Fatalf("default wiring = %d %s", rec.Code, rec.Body.String())
	}
	rec = call(http.MethodPut, `{"port_count":8,"uplink_kind":"switch","uplink_name":"Garage","uplink_port":"port 4","local_port":"lan1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("save wiring = %d %s", rec.Code, rec.Body.String())
	}
	var count int
	var kind, name, port, localPort string
	if err := db.QueryRow(context.Background(), `SELECT port_count FROM device_port_counts WHERE device_id=$1`, deviceID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(context.Background(), `SELECT kind,name,port,local_port FROM device_uplinks WHERE device_id=$1`, deviceID).Scan(&kind, &name, &port, &localPort); err != nil {
		t.Fatal(err)
	}
	if count != 8 || kind != "switch" || name != "Garage" || port != "port 4" || localPort != "lan1" {
		t.Fatalf("stored wiring = %d %s %s %s %s", count, kind, name, port, localPort)
	}
	rec = call(http.MethodGet, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"uplink_kind":"switch"`) || !strings.Contains(rec.Body.String(), `"local_port":"lan1"`) {
		t.Fatalf("read wiring = %d %s", rec.Code, rec.Body.String())
	}
	if rec = call(http.MethodPut, `{"port_count":97}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad count = %d, want 400", rec.Code)
	}
	// The router is the top of the network: it records only its own upstream port, never a far end.
	if _, err := db.Exec(context.Background(), `UPDATE devices SET role='router' WHERE id=$1`, deviceID); err != nil {
		t.Fatal(err)
	}
	if rec = call(http.MethodPut, `{"port_count":8,"uplink_kind":"switch","local_port":"wan"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("router far-end uplink = %d, want 400", rec.Code)
	}
	rec = call(http.MethodPut, `{"port_count":8,"uplink_kind":"auto","local_port":"wan"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("router local port = %d %s", rec.Code, rec.Body.String())
	}
	if err := db.QueryRow(context.Background(), `SELECT local_port FROM device_uplinks WHERE device_id=$1`, deviceID).Scan(&localPort); err != nil {
		t.Fatal(err)
	}
	if localPort != "wan" {
		t.Fatalf("router local port = %q, want wan", localPort)
	}
}

func TestParseWifiLabels(t *testing.T) {
	out := `if eth0 1 2
@@ wifi
{"radio0":{"config":{"band":"5g"},"interfaces":[{"ifname":"phy0-ap0","config":{"ssid":"HomeWiFi"}}]},"radio1":{"config":{"hwmode":"11g"},"interfaces":[{"ifname":"phy1-ap0","config":{"ssid":"HomeWiFi"}},{"ifname":"","config":{}}]}}`
	labels := parseWifiLabels(out)
	if labels["phy0-ap0"] != "HomeWiFi · 5 GHz" || labels["phy1-ap0"] != "HomeWiFi · 2.4 GHz" {
		t.Fatalf("labels = %+v", labels)
	}
	if len(labels) != 2 {
		t.Fatalf("unexpected labels: %+v", labels)
	}
	if parseWifiLabels("no marker") != nil {
		t.Fatal("a read without wireless status must not invent labels")
	}
}

// Port notes are display metadata: an admin can set, replace and clear one, and bad text is
// refused before it reaches the table.
func TestDevicePortLabelRoundTrip(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	user := authUser{ID: userID, Username: "admin", Role: "admin"}
	call := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPatch, "/api/devices/"+deviceID+"/wiring/ports", strings.NewReader(body))
		req.SetPathValue("id", deviceID)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, user))
		rec := httptest.NewRecorder()
		a.patchDevicePortLabel(rec, req)
		return rec
	}
	if rec := call(`{"port":"lan1","label":"  Living room TV  "}`); rec.Code != http.StatusOK {
		t.Fatalf("save note = %d %s", rec.Code, rec.Body.String())
	}
	var label string
	if err := db.QueryRow(context.Background(), `SELECT label FROM device_port_labels WHERE device_id=$1 AND port='lan1'`, deviceID).Scan(&label); err != nil {
		t.Fatal(err)
	}
	if label != "Living room TV" {
		t.Fatalf("stored note = %q", label)
	}
	// The topology read aggregates notes with jsonb_object_agg; pgx must scan it into bytes.
	var raw []byte
	if err := db.QueryRow(context.Background(), `SELECT COALESCE((SELECT jsonb_object_agg(port,label) FROM device_port_labels WHERE device_id=$1),'{}'::jsonb)`, deviceID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var labels map[string]string
	if err := json.Unmarshal(raw, &labels); err != nil || labels["lan1"] != "Living room TV" {
		t.Fatalf("topology labels = %s (%v)", raw, err)
	}
	if rec := call(`{"port":"lan1","label":""}`); rec.Code != http.StatusOK {
		t.Fatalf("clear note = %d %s", rec.Code, rec.Body.String())
	}
	var n int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM device_port_labels`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows after clear = %d, err %v", n, err)
	}
	for _, body := range []string{
		`{"port":"bad port","label":"x"}`,
		`{"port":"` + strings.Repeat("a", 33) + `","label":"x"}`,
		`{"port":"lan1","label":"` + strings.Repeat("x", 81) + `"}`,
		`{"port":"lan1","label":"a\nb"}`,
	} {
		if rec := call(body); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d, want 400", body, rec.Code)
		}
	}
}

package main

import (
	"context"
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
	rec = call(http.MethodPut, `{"port_count":8,"uplink_kind":"switch","uplink_name":"Garage","uplink_port":"port 4"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("save wiring = %d %s", rec.Code, rec.Body.String())
	}
	var count int
	var kind, name, port string
	if err := db.QueryRow(context.Background(), `SELECT port_count FROM device_port_counts WHERE device_id=$1`, deviceID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(context.Background(), `SELECT kind,name,port FROM device_uplinks WHERE device_id=$1`, deviceID).Scan(&kind, &name, &port); err != nil {
		t.Fatal(err)
	}
	if count != 8 || kind != "switch" || name != "Garage" || port != "port 4" {
		t.Fatalf("stored wiring = %d %s %s %s", count, kind, name, port)
	}
	rec = call(http.MethodGet, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"uplink_kind":"switch"`) {
		t.Fatalf("read wiring = %d %s", rec.Code, rec.Body.String())
	}
	if rec = call(http.MethodPut, `{"port_count":97}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad count = %d, want 400", rec.Code)
	}
}

func TestParseWifiLabels(t *testing.T) {
	out := `if eth0 1 2
@@wifi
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

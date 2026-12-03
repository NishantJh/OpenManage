package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestDiagnoseWifiClientReadsStoredFacts covers the endpoint end to end: facts come from the
// latest state and poll, the lease is matched from the sealed MAC in memory, and neither the
// MAC nor the IP is returned.
func TestDiagnoseWifiClientReadsStoredFacts(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	mac := "aa:bb:cc:dd:ee:11"
	clientKeyBytes := clientKey(key, mac)
	clientID := hex.EncodeToString(clientKeyBytes)
	ciphertext, err := sealSecret(key, []byte(mac), clientAAD(clientKeyBytes))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_clients(client_key,mac_ciphertext,mac_hint,label)
		VALUES($1,$2,'…:11','Test phone')`, clientKeyBytes, ciphertext); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_client_state(client_key,device_id,interface,signal_dbm,connected,connected_since)
		VALUES($1,$2,'phy0-ap0',-61,TRUE,NOW())`, clientKeyBytes, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	a.ipamObs.set(ids["AP1"], ipamObservation{ObservedAt: time.Now(),
		Leases: []ipamLease{{MAC: mac, IP: "192.168.1.50"}}})

	req := httptest.NewRequest(http.MethodGet, "/api/wifi-clients/"+clientID+"/diagnosis", nil)
	req.SetPathValue("id", clientID)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: testUserID, Role: "readonly"}))
	rec := httptest.NewRecorder()
	a.diagnoseWifiClient(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var d clientDiagnosis
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.Label != "Test phone" || d.DeviceName != "AP1" || !d.LeaseKnown || len(d.Verdicts) != 1 || d.Verdicts[0].Code != "ok" {
		t.Fatalf("diagnosis = %+v", d)
	}
	body := rec.Body.String()
	if strings.Contains(body, mac) || strings.Contains(body, "192.168.1.50") {
		t.Fatalf("raw MAC or IP leaked: %s", body)
	}

	unknown := httptest.NewRequest(http.MethodGet, "/api/wifi-clients/"+strings.Repeat("0", 64)+"/diagnosis", nil)
	unknown.SetPathValue("id", strings.Repeat("0", 64))
	unknown = unknown.WithContext(context.WithValue(unknown.Context(), userContextKey, authUser{ID: testUserID, Role: "readonly"}))
	rec = httptest.NewRecorder()
	a.diagnoseWifiClient(rec, unknown)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown id: %d", rec.Code)
	}
}

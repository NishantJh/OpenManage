package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Pages now read the snapshot instead of deriving their own view, so it has to carry the same
// devices and canonical clients the per-entity endpoints serve.
func TestNetworkStateSnapshot(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{phone(1)}); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	a.getNetworkState(rec, attentionTestRequest(http.MethodGet, "/api/network-state", "u1", "readonly", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("snapshot: %d %s", rec.Code, rec.Body)
	}
	var state networkState
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Devices) != 3 {
		t.Fatalf("devices = %d, want 3", len(state.Devices))
	}
	if len(state.Clients) != 1 || !state.Clients[0].Connected || state.Clients[0].DeviceID != ids["AP1"] {
		t.Fatalf("clients = %+v", state.Clients)
	}
	if state.GeneratedAt.IsZero() {
		t.Fatal("generated_at is zero")
	}

	// A device added right after a build is not in the cached snapshot, so a second visit
	// within the TTL does not run the queries again.
	if _, err := a.db.Exec(ctx, `INSERT INTO devices(name,address) VALUES('AP4','192.168.1.5')`); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	a.getNetworkState(rec, attentionTestRequest(http.MethodGet, "/api/network-state", "u1", "admin", ""))
	var cached networkState
	if err := json.Unmarshal(rec.Body.Bytes(), &cached); err != nil {
		t.Fatal(err)
	}
	if !cached.GeneratedAt.Equal(state.GeneratedAt) || len(cached.Devices) != 3 {
		t.Fatalf("second call rebuilt the snapshot: %+v", cached.GeneratedAt)
	}
}

func TestNetworkStateRequiresSignIn(t *testing.T) {
	a := &app{}
	rec := httptest.NewRecorder()
	a.getNetworkState(rec, httptest.NewRequest(http.MethodGet, "/api/network-state", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d %s", rec.Code, rec.Body)
	}
}

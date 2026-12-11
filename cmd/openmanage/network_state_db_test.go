package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// Pages now read the snapshot instead of deriving their own view, so it has to carry the same
// devices and canonical clients the per-entity endpoints serve.
func TestNetworkStateSnapshot(t *testing.T) {
	t.Parallel()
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
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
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
	a.getNetworkState(rec, attentionTestRequest(http.MethodGet, "/api/network-state", "u1", "operator", ""))
	var cached networkState
	if err := json.Unmarshal(rec.Body.Bytes(), &cached); err != nil {
		t.Fatal(err)
	}
	if !cached.GeneratedAt.Equal(state.GeneratedAt) || len(cached.Devices) != 3 {
		t.Fatalf("second call rebuilt the snapshot: %+v", cached.GeneratedAt)
	}

	// Once the TTL passes, the next caller rebuilds and sees the new device.
	a.netState.mu.Lock()
	a.netState.at = time.Now().Add(-networkStateTTL - time.Second)
	a.netState.mu.Unlock()
	rec = httptest.NewRecorder()
	a.getNetworkState(rec, attentionTestRequest(http.MethodGet, "/api/network-state", "u1", "admin", ""))
	var rebuilt networkState
	if err := json.Unmarshal(rec.Body.Bytes(), &rebuilt); err != nil {
		t.Fatal(err)
	}
	if len(rebuilt.Devices) != 4 || !rebuilt.GeneratedAt.After(state.GeneratedAt) {
		t.Fatalf("expired snapshot was not rebuilt: %d devices, generated %v", len(rebuilt.Devices), rebuilt.GeneratedAt)
	}
}

// Callers that arrive together must share one build, not each run the same queries.
func TestNetworkStateServesOneBuild(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	const callers = 8
	type result struct {
		state networkState
		err   error
	}
	out := make(chan result, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			state, err := a.cachedNetworkState(context.Background())
			out <- result{state: state, err: err}
		}()
	}
	wg.Wait()
	close(out)
	var first time.Time
	for r := range out {
		if r.err != nil {
			t.Fatalf("call: %v", r.err)
		}
		if first.IsZero() {
			first = r.state.GeneratedAt
			continue
		}
		if !r.state.GeneratedAt.Equal(first) {
			t.Fatalf("callers built separate snapshots: %v vs %v", r.state.GeneratedAt, first)
		}
	}
	if first.IsZero() {
		t.Fatal("no snapshot")
	}
}

func TestNetworkStateRequiresSignIn(t *testing.T) {
	t.Parallel()
	a := &app{}
	rec := httptest.NewRecorder()
	a.getNetworkState(rec, httptest.NewRequest(http.MethodGet, "/api/network-state", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d %s", rec.Code, rec.Body)
	}
}

// Store review R3: a status change and a client connect, roam or disconnect move the state
// version, so open pages re-read; an unchanged poll does not.
func TestStatusAndClientChangesMoveStateVersion(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	version := func() (v int64) {
		t.Helper()
		if err := a.db.QueryRow(ctx, `SELECT state_version FROM device_state_meta WHERE id=1`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	setStatus := func(status string) bool {
		t.Helper()
		tx, err := a.db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		changed, err := bumpIfStatusChanges(ctx, tx, ids["AP1"], status)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE devices SET status=$2 WHERE id=$1`, ids["AP1"], status); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		return changed
	}
	setStatus("online")
	v := version()
	if setStatus("online") || version() != v {
		t.Error("an unchanged status moved the version")
	}
	if !setStatus("offline") || version() != v+1 {
		t.Errorf("status flip: version %d, want %d", version(), v+1)
	}

	step := func(what string, wantMove bool, deviceID string, clients []polledClient) {
		t.Helper()
		before := version()
		if err := a.applyClientPoll(ctx, deviceID, clients); err != nil {
			t.Fatal(err)
		}
		if moved := version() != before; moved != wantMove {
			t.Errorf("%s: version moved=%v, want %v", what, moved, wantMove)
		}
	}
	p := phone(1)
	step("connect", true, ids["AP1"], []polledClient{p})
	step("unchanged poll", false, ids["AP1"], []polledClient{p})
	weaker := p
	weaker.Signal = intp(-80)
	step("signal only", false, ids["AP1"], []polledClient{weaker})
	step("roam", true, ids["AP2"], []polledClient{p})
	step("disconnect", true, ids["AP2"], nil)
	step("empty poll again", false, ids["AP2"], nil)
}

// N3: the snapshot carries 24 h of usage for roles that may see traffic; a readonly user gets
// the same cached snapshot with usage removed, and never sees interface data.
func TestNetworkStateUsageIsRoleGated(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO usage_hourly(device_id,iface,hour,rx_bytes,tx_bytes) VALUES($1,'br-lan',date_trunc('hour',NOW()),10,20)`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	get := func(role string) networkState {
		rec := httptest.NewRecorder()
		a.getNetworkState(rec, attentionTestRequest(http.MethodGet, "/api/network-state", "u1", role, ""))
		var st networkState
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	op := get("operator")
	if op.Usage == nil || op.Usage.Hours != 24 || len(op.Usage.Interfaces) != 1 || op.Usage.Interfaces[0].RX != 20 {
		t.Fatalf("operator usage = %+v", op.Usage)
	}
	if ro := get("readonly"); ro.Usage != nil {
		t.Fatalf("readonly must not receive usage: %+v", ro.Usage)
	}
	if again := get("operator"); again.Usage == nil {
		t.Fatal("removing usage for one user changed the cached snapshot")
	}
}

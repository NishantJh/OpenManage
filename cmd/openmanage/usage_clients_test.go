package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseWifiClientsBytes(t *testing.T) {
	t.Parallel()
	out := "@@ hostapd.phy0-ap0\n" + `{"clients":{
"aa:bb:cc:00:00:01":{"assoc":true,"signal":-50,"bytes":{"rx":100,"tx":900}},
"aa:bb:cc:00:00:02":{"assoc":true,"signal":-50},
"aa:bb:cc:00:00:03":{"assoc":true,"bytes":{"rx":-5,"tx":1}}}}`
	got := map[string]polledClient{}
	for _, c := range parseWifiClients(out) {
		got[c.MAC] = c
	}
	if c := got["aa:bb:cc:00:00:01"]; c.Up == nil || *c.Up != 100 || *c.Down != 900 {
		t.Fatalf("bytes: %#v", c)
	}
	if got["aa:bb:cc:00:00:02"].Up != nil || got["aa:bb:cc:00:00:03"].Up != nil {
		t.Fatal("missing or negative counters must be ignored")
	}
}

func TestClientUsageStoreAndAPI(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	id := ids["AP1"]
	mac := "aa:bb:cc:00:00:01"
	t0 := time.Date(2026, 11, 9, 10, 5, 0, 0, time.UTC)
	poll := func(at time.Time, up, down int64, listed bool) {
		t.Helper()
		var cs []polledClient
		if listed {
			cs = []polledClient{{MAC: mac, Interface: "phy0-ap0", Up: &up, Down: &down}}
		}
		if err := a.applyClientPoll(ctx, id, cs); err != nil {
			t.Fatal(err)
		}
		if err := a.applyClientUsage(ctx, id, cs, at); err != nil {
			t.Fatal(err)
		}
	}
	sum := func() (n int, up, down int64) {
		t.Helper()
		if err := a.db.QueryRow(ctx, `SELECT count(*), COALESCE(sum(up_bytes),0), COALESCE(sum(down_bytes),0) FROM usage_client_hourly`).Scan(&n, &up, &down); err != nil {
			t.Fatal(err)
		}
		return
	}
	poll(t0, 100, 1000, true) // tracking off: nothing stored
	if n, _, _ := sum(); n != 0 {
		t.Fatal("stored while off")
	}
	if _, err := a.db.Exec(ctx, `UPDATE monitoring_settings SET usage_tracking_enabled=TRUE`); err != nil {
		t.Fatal(err)
	}
	poll(t0, 100, 1000, true)                    // baseline only
	poll(t0.Add(5*time.Minute), 150, 1400, true) // +50 / +400
	poll(t0.Add(10*time.Minute), 0, 0, false)    // left: baseline dropped
	poll(t0.Add(15*time.Minute), 70, 90, true)   // back with high counters: baseline again, no double count
	poll(t0.Add(20*time.Minute), 80, 100, true)  // +10 / +10
	if n, up, down := sum(); n != 1 || up != 60 || down != 410 {
		t.Fatalf("rows=%d up=%d down=%d", n, up, down)
	}
	if _, err := a.db.Exec(ctx, `UPDATE usage_client_hourly SET hour = date_trunc('hour', NOW())`); err != nil {
		t.Fatal(err)
	}
	get := func(role, q string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/usage/clients"+q, nil)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
		a.getClientUsage(rec, req)
		return rec
	}
	if rec := get("operator", "?hours=24"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"up_bytes":60`) ||
		!strings.Contains(rec.Body.String(), `"down_bytes":410`) || !strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	if get("operator", "?hours=9999").Code != http.StatusBadRequest || get("readonly", "").Code != http.StatusForbidden {
		t.Fatal("validation or role check failed")
	}
	if _, err := a.db.Exec(ctx, `UPDATE wifi_clients SET hidden=TRUE`); err != nil {
		t.Fatal(err)
	}
	if rec := get("admin", ""); strings.Contains(rec.Body.String(), `"up_bytes"`) {
		t.Fatalf("hidden client listed: %s", rec.Body.String())
	}
	// Removing the client removes its usage.
	if _, err := a.db.Exec(ctx, `DELETE FROM wifi_clients`); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := sum(); n != 0 {
		t.Fatal("usage must cascade with the client")
	}
}

func TestPruneUsageRemovesExpiredClientRows(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	up, down := int64(1), int64(1)
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{{MAC: "aa:bb:cc:00:00:09", Interface: "phy0-ap0", Up: &up, Down: &down}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO usage_client_hourly(client_key,hour,up_bytes,down_bytes)
		SELECT client_key, NOW() - INTERVAL '31 days', 1, 1 FROM wifi_clients`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO usage_client_counters(client_key,device_id,up_bytes,down_bytes,read_at)
		SELECT client_key, $1, 1, 1, NOW() - INTERVAL '8 days' FROM wifi_clients`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	a.pruneUsage(ctx)
	var n int
	if err := a.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM usage_client_hourly)+(SELECT count(*) FROM usage_client_counters)`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("left=%d err=%v", n, err)
	}
}

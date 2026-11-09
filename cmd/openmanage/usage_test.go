package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUsageOperationIsReadOnly(t *testing.T) {
	op := usageOperation
	if op.Class != operationRead || op.Audit != auditBestEffort || op.Timeout <= 0 || op.OutputLimit <= 0 {
		t.Fatalf("bad operation: %#v", op)
	}
	for _, bad := range []string{"rm ", "reboot", "restart", "uci set", "uci commit", "opkg", "> /"} {
		if strings.Contains(op.command, bad) {
			t.Errorf("command must stay read-only, found %q", bad)
		}
	}
}

func TestParseUsage(t *testing.T) {
	out := "wan eth1\nif eth0 100 200\nif eth1 5 6\nif phy0-ap0 7 8\nif bad name 1 2\nif x -1 2\nif y abc 2\ngarbage\nif ../etc 1 2\n"
	wan, c := parseUsage(out)
	if wan != "eth1" || len(c) != 3 || c[0] != (ifaceCounter{"eth0", 100, 200}) || c[2].Name != "phy0-ap0" {
		t.Fatalf("wan=%q counters=%#v", wan, c)
	}
	if w, c := parseUsage("if eth0 1 2\n"); w != "" || len(c) != 1 {
		t.Fatalf("no wan: %q %#v", w, c)
	}
}

func TestParseUsageCapsInterfaces(t *testing.T) {
	var b strings.Builder
	for i := 0; i < usageMaxInterfaces+20; i++ {
		b.WriteString("if v" + strings.Repeat("a", i%5) + string(rune('a'+i%26)) + " 1 1\n")
	}
	if _, c := parseUsage(b.String()); len(c) != usageMaxInterfaces {
		t.Fatalf("got %d", len(c))
	}
}

func TestCounterDelta(t *testing.T) {
	cases := []struct{ last, cur, want int64 }{{10, 25, 15}, {10, 10, 0}, {1000, 30, 30}, {0, 0, 0}}
	for _, c := range cases {
		if got := counterDelta(c.last, c.cur); got != c.want {
			t.Errorf("delta(%d,%d)=%d want %d", c.last, c.cur, got, c.want)
		}
	}
}

func TestUsageKind(t *testing.T) {
	for name, want := range map[string]string{"eth1": "wan", "phy0-ap0": "wifi", "wlan0": "wifi", "br-lan": "bridge", "eth0": "port"} {
		if got := usageKind(name, name == "eth1"); got != want {
			t.Errorf("%s: %s want %s", name, got, want)
		}
	}
}

func TestUsageStoreAndAPI(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	id := ids["AP1"]
	t0 := time.Date(2026, 11, 9, 10, 5, 0, 0, time.UTC)
	step := func(at time.Time, rx, tx int64) {
		t.Helper()
		tx0, err := a.db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx0.Rollback(ctx)
		if err := applyUsage(ctx, tx0, id, "eth1", []ifaceCounter{{"eth1", rx, tx}}, at); err != nil {
			t.Fatal(err)
		}
		if err := tx0.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	step(t0, 1000, 500)                     // baseline only
	step(t0.Add(10*time.Minute), 1600, 700) // +600/+200 in hour 10
	step(t0.Add(70*time.Minute), 50, 20)    // reset: +50/+20 in hour 11
	var rx, tx int64
	var n int
	if err := a.db.QueryRow(ctx, `SELECT count(*), COALESCE(sum(rx_bytes),0), COALESCE(sum(tx_bytes),0) FROM usage_hourly WHERE device_id=$1`, id).Scan(&n, &rx, &tx); err != nil {
		t.Fatal(err)
	}
	if n != 2 || rx != 650 || tx != 220 {
		t.Fatalf("rows=%d rx=%d tx=%d", n, rx, tx)
	}
	// Rows are old relative to NOW(), so shift them into the window for the API read.
	// Two steps: a one-hour shift would move a row onto the other row's still-occupied slot.
	if _, err := a.db.Exec(ctx, `UPDATE usage_hourly SET hour = hour + INTERVAL '1000 days'`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE usage_hourly SET hour = hour - INTERVAL '1000 days' + (date_trunc('hour', NOW()) - TIMESTAMPTZ '2026-11-09 11:00+00')`); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/usage?hours=48", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: "operator"}))
	a.getUsage(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"kind":"wan"`) || !strings.Contains(body, `"rx_bytes":650`) || !strings.Contains(body, `"enabled":false`) {
		t.Fatalf("get: %d %s", rec.Code, body)
	}
	bad := httptest.NewRecorder()
	br := httptest.NewRequest(http.MethodGet, "/api/usage?hours=9999", nil)
	br = br.WithContext(context.WithValue(br.Context(), userContextKey, authUser{ID: "u", Role: "operator"}))
	a.getUsage(bad, br)
	ro := httptest.NewRecorder()
	rr := httptest.NewRequest(http.MethodGet, "/api/usage", nil)
	rr = rr.WithContext(context.WithValue(rr.Context(), userContextKey, authUser{ID: "u", Role: "readonly"}))
	a.getUsage(ro, rr)
	if bad.Code != http.StatusBadRequest || ro.Code != http.StatusForbidden {
		t.Fatalf("bad=%d readonly=%d", bad.Code, ro.Code)
	}
}

func TestUsagePollTrackerOrdersOldestFirst(t *testing.T) {
	var tr pollTracker
	now := time.Now()
	tr.mark("b", now.Add(-time.Minute))
	tr.mark("c", now.Add(-time.Hour))
	if !tr.lastPolled("a").IsZero() || !tr.lastPolled("c").Before(tr.lastPolled("b")) {
		t.Fatal("never-polled must sort first, then oldest")
	}
}

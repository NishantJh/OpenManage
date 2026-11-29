package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNlbwOperationIsReadOnly(t *testing.T) {
	t.Parallel()
	op := nlbwOperation
	if op.Class != operationRead || op.Timeout <= 0 || op.OutputLimit < 256<<10 {
		t.Fatalf("bad operation: %#v", op)
	}
	for _, bad := range []string{"rm ", "reboot", "restart", "uci set", "uci commit", "opkg", "apk", "> /"} {
		if strings.Contains(op.command, bad) {
			t.Errorf("command must stay read-only, found %q", bad)
		}
	}
}

func TestParseNlbw(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/nlbw-mac.json")
	if err != nil {
		t.Fatal(err)
	}
	rows, found := parseNlbw(string(raw))
	if !found || len(rows) != 2 || rows[0] != (nlbwRow{"aa:bb:cc:00:00:01", 1073741824, 52428800}) || rows[1].MAC != "aa:bb:cc:00:00:02" {
		t.Fatalf("found=%v rows=%#v", found, rows)
	}
	// Reordered columns, a repeated MAC, a bad MAC and a negative count.
	re := `{"columns":["tx_bytes","mac","rx_bytes"],"data":[[5,"aa:bb:cc:00:00:01",7],[1,"aa:bb:cc:00:00:01",2],[1,"nope",1],[-1,"aa:bb:cc:00:00:09",1],[1,2]]}`
	rows, found = parseNlbw(re)
	if !found || len(rows) != 1 || rows[0] != (nlbwRow{"aa:bb:cc:00:00:01", 9, 6}) {
		t.Fatalf("reordered: %v %#v", found, rows)
	}
	// Empty table is still "found"; missing nlbw, garbage and missing columns are not.
	if rows, found := parseNlbw(`{"columns":["mac","rx_bytes","tx_bytes"],"data":[]}`); !found || len(rows) != 0 {
		t.Fatalf("empty: %v %#v", found, rows)
	}
	for _, bad := range []string{"", "garbage", `{"columns":["mac"],"data":[]}`, `{"data":[]}`} {
		if _, found := parseNlbw(bad); found {
			t.Errorf("%q must not be found", bad)
		}
	}
}

func TestParseNlbwCapsRows(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString(`{"columns":["mac","rx_bytes","tx_bytes"],"data":[`)
	for i := 0; i < usageDeviceMaxRows+20; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`["02:00:00:00:` + hex2(i/256) + `:` + hex2(i%256) + `",1,1]`)
	}
	b.WriteString("]}")
	if rows, _ := parseNlbw(b.String()); len(rows) != usageDeviceMaxRows {
		t.Fatalf("rows=%d", len(rows))
	}
}

func hex2(n int) string { return string("0123456789abcdef"[n/16]) + string("0123456789abcdef"[n%16]) }

func TestDeviceUsageStoreAndAPI(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	id := ids["AP1"]
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 11, 9, 10, 5, 0, 0, time.UTC)
	step := func(at time.Time, rows ...nlbwRow) {
		t.Helper()
		tx, err := a.db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if err := applyDeviceUsage(ctx, tx, id, key, rows, at); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	pc, phone := "aa:bb:cc:00:00:01", "aa:bb:cc:00:00:02"
	step(t0, nlbwRow{pc, 1000, 100}, nlbwRow{phone, 50, 5})                  // baseline only
	step(t0.Add(10*time.Minute), nlbwRow{pc, 1600, 150})                     // +600/+50; phone missing keeps baseline
	step(t0.Add(70*time.Minute), nlbwRow{pc, 30, 10}, nlbwRow{phone, 60, 6}) // pc reset: +30/+10; phone +10/+1
	var down, up int64
	var n int
	if err := a.db.QueryRow(ctx, `SELECT count(*), COALESCE(sum(down_bytes),0), COALESCE(sum(up_bytes),0) FROM usage_device_hourly`).Scan(&n, &down, &up); err != nil {
		t.Fatal(err)
	}
	if n != 3 || down != 640 || up != 61 {
		t.Fatalf("rows=%d down=%d up=%d", n, down, up)
	}
	// Move the rows into the window, in two steps so no row lands on an occupied slot.
	if _, err := a.db.Exec(ctx, `UPDATE usage_device_hourly SET hour = hour + INTERVAL '1000 days'`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE usage_device_hourly SET hour = hour - INTERVAL '1000 days' + (date_trunc('hour', NOW()) - TIMESTAMPTZ '2026-11-09 11:00+00')`); err != nil {
		t.Fatal(err)
	}
	// A WAN counter with 1000 bytes in the same window gives matched_percent 70 (701 of 1000).
	if _, err := a.db.Exec(ctx, `INSERT INTO usage_counters(device_id,iface,rx_bytes,tx_bytes,read_at,is_wan) VALUES($1,'eth0',0,0,NOW(),TRUE)`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO usage_hourly(device_id,iface,hour,rx_bytes,tx_bytes) VALUES($1,'eth0',date_trunc('hour', NOW()),900,100)`, id); err != nil {
		t.Fatal(err)
	}
	a.leaseNames.set(id, map[string]string{phone: "Phone"})
	a.clientIPs.set(id, map[string]string{pc: "192.168.1.50"})
	a.usageNlbw.set(id, true)
	get := func(url, role string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, url, nil)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
		a.getDeviceUsage(rec, req)
		return rec
	}
	rec := get("/api/usage/devices?hours=48", "operator")
	body := rec.Body.String()
	for _, want := range []string{`"available":true`, `"wan_bytes":1000`, `"matched_percent":70`, `"name":"Phone"`, `"ip":"192.168.1.50"`, `"down_bytes":630`, `"mac_hint":"aa:bb:cc:••:••:••"`} {
		if rec.Code != http.StatusOK || !strings.Contains(body, want) {
			t.Fatalf("want %s in %d %s", want, rec.Code, body)
		}
	}
	if strings.Contains(body, "aa:bb:cc:00") {
		t.Fatalf("full MAC leaked: %s", body)
	}
	// A hidden wifi client is left out.
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_clients(client_key,mac_ciphertext,mac_hint,hidden) VALUES($1,'\x00','x',TRUE)`, clientKey(key, phone)); err != nil {
		t.Fatal(err)
	}
	if body := get("/api/usage/devices", "admin").Body.String(); strings.Contains(body, `"Phone"`) {
		t.Fatalf("hidden client listed: %s", body)
	}
	if c := get("/api/usage/devices?hours=9999", "operator").Code; c != http.StatusBadRequest {
		t.Fatalf("bad hours: %d", c)
	}
	if c := get("/api/usage/devices", "readonly").Code; c != http.StatusForbidden {
		t.Fatalf("readonly: %d", c)
	}
	// Prune drops old rows; clear drops everything.
	if _, err := a.db.Exec(ctx, `UPDATE usage_device_hourly SET hour = hour - INTERVAL '40 days'; UPDATE usage_device_counters SET read_at = NOW() - INTERVAL '8 days'`); err != nil {
		t.Fatal(err)
	}
	a.pruneUsage(ctx)
	var left int
	if err := a.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM usage_device_hourly)+(SELECT count(*) FROM usage_device_counters)`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("prune left %d err=%v", left, err)
	}
}

func TestDeviceUsageNotAvailable(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/usage/devices", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: "operator"}))
	a.getDeviceUsage(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"available":false`) || !strings.Contains(body, `"devices":[]`) || strings.Contains(body, "matched_percent") {
		t.Fatalf("%d %s", rec.Code, body)
	}
}

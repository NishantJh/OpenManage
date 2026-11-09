package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseIfaceCounters(t *testing.T) {
	out := `##ifaces
eth0 1000 2000
br-lan 3000 4000
bad name 1 2
lo 9 9
eth1 zero x
##clients
@@ hostapd.phy0-ap0
{"clients":{}}`
	got := parseIfaceCounters(out)
	if len(got) != 2 || got[0].Name != "eth0" || got[0].RX != 1000 || got[1].TX != 4000 {
		t.Fatalf("ifaces = %+v", got)
	}
	if len(parseIfaceCounters("##ifaces\n")) != 0 {
		t.Fatal("empty section returned rows")
	}
	// A device cannot make us keep more than the cap.
	var b strings.Builder
	b.WriteString("##ifaces\n")
	for i := 0; i < usageMaxIfaces+10; i++ {
		b.WriteString("if" + strconv.Itoa(i) + " 1 2\n")
	}
	if n := len(parseIfaceCounters(b.String())); n != usageMaxIfaces {
		t.Fatalf("cap = %d", n)
	}
}

func TestUsageDeltaResets(t *testing.T) {
	if got := usageDelta(1000, 400); got != 600 {
		t.Errorf("normal = %d", got)
	}
	if got := usageDelta(100, 900); got != 100 {
		t.Errorf("reset = %d", got)
	}
	if got := usageDelta(0, 0); got != 0 {
		t.Errorf("equal = %d", got)
	}
	if got := usageDelta(math.MaxUint64, 0); got != math.MaxInt64 {
		t.Errorf("clamp = %d", got)
	}
}

func TestParseWifiClientsByteCounters(t *testing.T) {
	out := `@@ hostapd.phy0-ap0
{"clients":{"aa:bb:cc:dd:ee:ff":{"assoc":true,"signal":-50,"rx_bytes":1234,"tx_bytes":5678}}}`
	clients := parseWifiClients(out)
	if len(clients) != 1 || clients[0].RXBytes != 1234 || clients[0].TXBytes != 5678 {
		t.Fatalf("clients = %+v", clients)
	}
	out = `@@ hostapd.phy0-ap0
{"clients":{"aa:bb:cc:dd:ee:ff":{"assoc":true,"rx_bytes":"99","tx_bytes":"100"}}}`
	clients = parseWifiClients(out)
	if len(clients) != 1 || clients[0].RXBytes != 99 || clients[0].TXBytes != 100 {
		t.Fatalf("string counters = %+v", clients)
	}
}

func TestUsageCountersOperationPolicy(t *testing.T) {
	op := usageCountersOperation
	if op.Class != operationRead || op.Audit != auditBestEffort || op.Timeout <= 0 || op.OutputLimit <= 0 ||
		!op.allows("admin") || !op.allows("operator") || op.command == "" {
		t.Fatalf("usage operation = %+v", op)
	}
}

func TestUsageIntervalForRange(t *testing.T) {
	for in, want := range map[string]string{"": "24 hours", "24h": "24 hours", "7d": "7 days", "30d": "30 days"} {
		if got, ok := usageIntervalForRange(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	if _, ok := usageIntervalForRange("90d"); ok {
		t.Error("90d accepted")
	}
}

func TestUsageEndpointsRequireOperatorOrAdmin(t *testing.T) {
	for _, role := range []string{"readonly"} {
		req := httptest.NewRequest(http.MethodGet, "/api/usage", nil)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
		rec := httptest.NewRecorder()
		(&app{}).usageOverview(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("overview/%s: %d", role, rec.Code)
		}
	}
	for _, role := range []string{"operator", "readonly"} {
		req := httptest.NewRequest(http.MethodDelete, "/api/usage", nil)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
		rec := httptest.NewRecorder()
		(&app{}).clearUsage(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("clear/%s: %d", role, rec.Code)
		}
	}
}

func TestStoreUsageDeltasRollupsAndReset(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, _ := seedDeviceAndUser(t, db)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	a := &app{db: db}
	ctx := context.Background()
	ts := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)

	if err := a.storeUsage(ctx, deviceID, ts, []ifaceCounters{{Name: "eth0", RX: 1000, TX: 2000}}, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := a.storeUsage(ctx, deviceID, ts.Add(5*time.Minute), []ifaceCounters{{Name: "eth0", RX: 1500, TX: 2600}}, nil, false); err != nil {
		t.Fatal(err)
	}
	var rx, tx int64
	if err := db.QueryRow(ctx, `SELECT rx_delta, tx_delta FROM usage_samples WHERE device_id=$1 AND ts=$2`, deviceID, ts.Add(5*time.Minute)).Scan(&rx, &tx); err != nil {
		t.Fatal(err)
	}
	if rx != 500 || tx != 600 {
		t.Fatalf("delta = %d/%d", rx, tx)
	}
	if err := db.QueryRow(ctx, `SELECT rx_bytes, tx_bytes FROM usage_hourly WHERE device_id=$1 AND iface='eth0'`, deviceID).Scan(&rx, &tx); err != nil {
		t.Fatal(err)
	}
	if rx != 500 || tx != 600 {
		t.Fatalf("hourly = %d/%d", rx, tx)
	}

	// A reset stores the new value, not a negative delta; the same timestamp is not doubled.
	if err := a.storeUsage(ctx, deviceID, ts.Add(10*time.Minute), []ifaceCounters{{Name: "eth0", RX: 100, TX: 50}}, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := a.storeUsage(ctx, deviceID, ts.Add(10*time.Minute), []ifaceCounters{{Name: "eth0", RX: 100, TX: 50}}, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT rx_bytes, tx_bytes FROM usage_hourly WHERE device_id=$1 AND iface='eth0'`, deviceID).Scan(&rx, &tx); err != nil {
		t.Fatal(err)
	}
	if rx != 600 || tx != 650 {
		t.Fatalf("after reset/duplicate = %d/%d", rx, tx)
	}

	// Per-client samples use the same keyed hash and delta logic.
	if err := a.storeUsage(ctx, deviceID, ts, nil, []polledClient{{MAC: "aa:bb:cc:dd:ee:ff", RXBytes: 100, TXBytes: 200}}, true); err != nil {
		t.Fatal(err)
	}
	if err := a.storeUsage(ctx, deviceID, ts.Add(5*time.Minute), nil, []polledClient{{MAC: "aa:bb:cc:dd:ee:ff", RXBytes: 300, TXBytes: 400}}, true); err != nil {
		t.Fatal(err)
	}
	var clients int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM usage_client_hourly WHERE device_id=$1`, deviceID).Scan(&clients); err != nil || clients != 1 {
		t.Fatalf("client rollups = %d %v", clients, err)
	}
	if err := db.QueryRow(ctx, `SELECT rx_bytes, tx_bytes FROM usage_client_hourly WHERE device_id=$1`, deviceID).Scan(&rx, &tx); err != nil {
		t.Fatal(err)
	}
	if rx != 200 || tx != 200 {
		t.Fatalf("client hourly = %d/%d", rx, tx)
	}
}

func TestUsageCollectionIsOffByDefault(t *testing.T) {
	db := newEnrollmentTestDB(t)
	var enabled bool
	var interval int
	if err := db.QueryRow(context.Background(), `SELECT usage_enabled, usage_interval_seconds FROM monitoring_settings WHERE id=TRUE`).
		Scan(&enabled, &interval); err != nil {
		t.Fatal(err)
	}
	if enabled || interval != 300 {
		t.Fatalf("defaults = %v %d", enabled, interval)
	}
}

func TestUsageOverviewReadsRollupsAndDeviceFilter(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	hour := time.Now().UTC().Truncate(time.Hour)
	if _, err := db.Exec(ctx, `UPDATE monitoring_settings SET usage_enabled=TRUE, usage_interval_seconds=300, client_tracking_enabled=FALSE`); err != nil {
		t.Fatal(err)
	}
	// Enabled but no samples yet: the API must return empty lists and null timestamps.
	a := &app{db: db}
	call := func(query string) usageOverview {
		req := httptest.NewRequest(http.MethodGet, "/api/usage?"+query, nil)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: "operator"}))
		rec := httptest.NewRecorder()
		a.usageOverview(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", query, rec.Code, rec.Body.String())
		}
		var out usageOverview
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return out
	}
	empty := call("range=24h")
	if !empty.Enabled || empty.Samples != 0 || len(empty.Series) != 0 {
		t.Fatalf("empty = %+v", empty)
	}
	if _, err := db.Exec(ctx, `INSERT INTO usage_hourly(device_id,iface,hour,rx_bytes,tx_bytes)
		VALUES($1,'eth0',$2,1000,2000),($1,'phy0-ap0',$2,300,400)`, deviceID, hour); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO usage_samples(device_id,iface,ts,rx_bytes,tx_bytes,rx_delta,tx_delta)
		VALUES($1,'eth0',NOW(),1300,2400,0,0)`, deviceID); err != nil {
		t.Fatal(err)
	}
	out := call("range=24h")
	if !out.Enabled || out.Totals.RXBytes != 1300 || out.Totals.TXBytes != 2400 || out.Samples != 1 {
		t.Fatalf("overview = %+v", out)
	}
	if len(out.Series) != 1 || len(out.Devices) != 1 || len(out.Interfaces) != 2 || len(out.Clients) != 0 {
		t.Fatalf("lists = series %d devices %d interfaces %d clients %d", len(out.Series), len(out.Devices), len(out.Interfaces), len(out.Clients))
	}
	filtered := call("range=24h&device=" + deviceID)
	if filtered.DeviceID != deviceID || filtered.Totals.RXBytes != 1300 || len(filtered.Devices) != 1 {
		t.Fatalf("filtered = %+v", filtered)
	}
	if _, err := db.Exec(ctx, `UPDATE monitoring_settings SET usage_enabled=FALSE`); err != nil {
		t.Fatal(err)
	}
	off := call("range=24h")
	if off.Enabled || len(off.Series) != 0 {
		t.Fatalf("off = %+v", off)
	}
}

package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestConnectionTableOperationIsReadOnly(t *testing.T) {
	op := connectionTableOperation
	if op.Class != operationRead || op.Timeout <= 0 || op.OutputLimit < 256<<10 {
		t.Fatalf("bad operation: %#v", op)
	}
	for _, bad := range []string{"rm ", "reboot", "restart", "uci set", "uci commit", "opkg", "apk", "> /"} {
		if strings.Contains(op.command, bad) {
			t.Errorf("command must stay read-only, found %q", bad)
		}
	}
}

func TestParseConnectionTable(t *testing.T) {
	out := strings.Join([]string{
		"acct 1",
		"flow tcp 192.168.1.50 1.1.1.1 443 1000 5000 0",
		"flow udp 192.168.1.50 8.8.8.8 53 100 200 0",
		"flow tcp 192.168.1.60 93.184.216.34 80 10 20 1",
		"flow icmpv6 fe80::1 2001:db8::1 0 5 6 0",
		"flow tcp 8.8.8.8 192.168.1.50 443 1 2 0",   // source is not a home device
		"flow sctp 192.168.1.50 1.1.1.1 9 1 1 0",    // unknown protocol
		"flow tcp 192.168.1.50 1.1.1.1 70000 1 1 0", // bad port
		"flow tcp not-an-ip 1.1.1.1 443 1 1 0",      // bad address
		"flow tcp 192.168.1.50 1.1.1.1 443 x 1 0",   // bad byte count
		"flow tcp 192.168.1.50 1.1.1.1 443 1 1",     // short line
		"garbage",
		"total 12",
	}, "\n")
	available, accounting, total, rows := parseConnectionTable(out)
	if !available || !accounting || total != 12 {
		t.Fatalf("available=%v accounting=%v total=%d", available, accounting, total)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4: %#v", len(rows), rows)
	}
	// Biggest first: the 6000-byte flow leads.
	if rows[0].Dst != "1.1.1.1" || rows[0].DPort != 443 || rows[0].Up != 1000 || rows[0].Down != 5000 {
		t.Fatalf("first row = %#v", rows[0])
	}
	if rows[1].Proto != "udp" || rows[1].DPort != 53 {
		t.Fatalf("second row = %#v", rows[1])
	}
	if !rows[2].Offloaded || rows[2].Dst != "93.184.216.34" {
		t.Fatalf("offloaded row = %#v", rows[2])
	}
	if rows[3].Proto != "icmpv6" || rows[3].DPort != 0 {
		t.Fatalf("icmpv6 row = %#v", rows[3])
	}
}

func TestParseConnectionTableMissingAndNoAccounting(t *testing.T) {
	if available, _, _, _ := parseConnectionTable("missing\n"); available {
		t.Fatal("a missing table must not be available")
	}
	available, accounting, total, rows := parseConnectionTable("acct 0\nflow tcp 192.168.1.50 1.1.1.1 443 0 0 0\ntotal 1\n")
	if !available || accounting || total != 1 || len(rows) != 1 || rows[0].Up != 0 || rows[0].Down != 0 {
		t.Fatalf("available=%v accounting=%v total=%d rows=%#v", available, accounting, total, rows)
	}
}

func TestParseConnectionTableCapsRows(t *testing.T) {
	var b strings.Builder
	b.WriteString("acct 1\n")
	for i := 0; i < usageFlowsMaxRows+20; i++ {
		b.WriteString("flow tcp 192.168.1.50 1.1.1.1 443 1 1 0\n")
	}
	b.WriteString("total 999\n")
	if _, _, _, rows := parseConnectionTable(b.String()); len(rows) != usageFlowsMaxRows {
		t.Fatalf("rows = %d", len(rows))
	}
}

func TestBuildUsageFlowsNamesAndCaps(t *testing.T) {
	a := &app{}
	a.leaseNames.set("d1", map[string]string{"aa:bb:cc:00:00:01": "Laptop"})
	a.clientIPs.set("d1", map[string]string{"aa:bb:cc:00:00:01": "192.168.1.50"})
	var rows []usageFlowRow
	for i := 0; i < usageFlowsTopRows+5; i++ {
		rows = append(rows, usageFlowRow{Proto: "tcp", Src: "192.168.1.50", Dst: "1.1.1.1", DPort: 443 + i, Up: int64(i + 1), Down: int64(i + 1)})
	}
	rows = append(rows, usageFlowRow{Proto: "udp", Src: "192.168.1.99", Dst: "8.8.8.8", DPort: 53, Up: 1, Down: 1})
	view := a.buildUsageFlows(context.Background(), rows, 99, true, time.Now(), nil)
	if !view.Available || !view.Accounting || view.TotalConnections != 99 {
		t.Fatalf("view = %#v", view)
	}
	if len(view.Devices) != 2 {
		t.Fatalf("devices = %d", len(view.Devices))
	}
	if view.Devices[0].Name != "Laptop" || view.Devices[0].IP != "192.168.1.50" {
		t.Fatalf("named device = %#v", view.Devices[0])
	}
	if len(view.Devices[0].Top) != usageFlowsTopRows {
		t.Fatalf("top rows = %d", len(view.Devices[0].Top))
	}
	if view.Devices[1].Name != "192.168.1.99" {
		t.Fatalf("unknown device name = %q", view.Devices[1].Name)
	}
}

func TestUsageFlowsHandlerRoleAndCache(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO usage_counters(device_id,iface,rx_bytes,tx_bytes,read_at,is_wan) VALUES($1,'eth0',0,0,NOW(),TRUE)`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	var reads int32
	a.usageFlowsRead = func(context.Context, string) (string, string) {
		atomic.AddInt32(&reads, 1)
		return "acct 1\nflow tcp 192.168.1.50 1.1.1.1 443 1000 5000 0\ntotal 1\n", ""
	}
	get := func(role string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/usage/flows", nil)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "", Role: role}))
		a.getUsageFlows(rec, req)
		return rec
	}
	if rec := get("operator"); rec.Code != http.StatusForbidden {
		t.Fatalf("operator: %d %s", rec.Code, rec.Body.String())
	}
	if reads != 0 {
		t.Fatal("a refused role must not read the router")
	}
	rec := get("admin")
	body := rec.Body.String()
	for _, want := range []string{`"available":true`, `"accounting":true`, `"total_connections":1`, `"ip":"192.168.1.50"`, `"service":"HTTPS"`, `"down_bytes":5000`} {
		if rec.Code != http.StatusOK || !strings.Contains(body, want) {
			t.Fatalf("want %s in %d %s", want, rec.Code, body)
		}
	}
	if reads != 1 {
		t.Fatalf("reads = %d, want 1", reads)
	}
	// A second click inside ten seconds is served from memory.
	if rec := get("admin"); rec.Code != http.StatusOK || reads != 1 {
		t.Fatalf("cache miss: %d reads=%d", rec.Code, reads)
	}
	// An expired cache reads again.
	a.flowsCache.mu.Lock()
	a.flowsCache.at = time.Now().Add(-usageFlowsCacheTTL - time.Second)
	a.flowsCache.mu.Unlock()
	if rec := get("admin"); rec.Code != http.StatusOK || reads != 2 {
		t.Fatalf("cache expiry: %d reads=%d", rec.Code, reads)
	}
	var audited int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='usage.flows.view'`).Scan(&audited); err != nil || audited != 3 {
		t.Fatalf("audit rows = %d err=%v", audited, err)
	}
}

func TestUsageFlowsNoWANRouter(t *testing.T) {
	a, _ := newWifiTestApp(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/usage/flows", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "", Role: "admin"}))
	a.getUsageFlows(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"available":false`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestUsageFlowsRoutesAreDarkWhileLocked(t *testing.T) {
	if liveFlowsUnlocked {
		t.Skip("gate is unlocked; the route is expected")
	}
	var paths []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		paths = append(paths, pattern)
	})
	for _, p := range paths {
		if strings.Contains(p, "/api/usage/flows") {
			t.Fatalf("locked gate registered %s", p)
		}
	}
}

func TestParseDNSNames(t *testing.T) {
	got := parseDNSNames("dns 93.184.216.34 www.Example.com.\ndns 2606:4700::1 cdn.x.net\ndns 1.2.3.4 bad name\ndns bogus a.com\ndns 5.6.7.8 -evil.com\ntotal 3")
	if len(got) != 2 || got["93.184.216.34"] != "www.example.com" || got["2606:4700::1"] != "cdn.x.net" {
		t.Fatalf("%v", got)
	}
}

func TestNameDestinationsPrefersRouterDNSLogThenPTR(t *testing.T) {
	a := &app{}
	calls := 0
	a.rdns.lookup = func(_ context.Context, ip string) ([]string, error) {
		calls++
		if ip == "8.8.8.8" {
			return []string{"dns.google."}, nil
		}
		return nil, errors.New("none")
	}
	devs := []usageFlowDevice{{Top: []usageFlowTop{{Dst: "93.184.216.34"}, {Dst: "8.8.8.8"}, {Dst: "192.168.1.9"}, {Dst: "1.1.1.1"}}}}
	a.nameDestinations(context.Background(), devs, map[string]string{"93.184.216.34": "www.example.com"})
	top := devs[0].Top
	if top[0].DstName != "www.example.com" || top[1].DstName != "dns.google" || top[2].DstName != "" || top[3].DstName != "" {
		t.Fatalf("%+v", top)
	}
	if calls != 2 {
		t.Fatalf("lookups = %d, want 2 (log hit and private skipped)", calls)
	}
}

func TestFillDeviceTotalsWithoutDBLeavesNil(t *testing.T) {
	a := &app{}
	devs := []usageFlowDevice{{IP: "192.168.1.5"}}
	a.fillDeviceTotals(context.Background(), devs)
	if devs[0].TotalDown != nil || devs[0].TotalUp != nil {
		t.Fatalf("%+v", devs[0])
	}
}

func TestParseDNSLogOn(t *testing.T) {
	if !parseDNSLogOn("acct 1\ndnslog 1\n") || parseDNSLogOn("dnslog 0\n") || parseDNSLogOn("acct 1\n") {
		t.Fatal("dnslog flag")
	}
}

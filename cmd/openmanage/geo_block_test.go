package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGeoBlockRuleset(t *testing.T) {
	t.Parallel()
	empty, n, err := geoBlockRuleset(nil)
	if err != nil || n != 0 {
		t.Fatalf("empty ruleset: n=%d err=%v", n, err)
	}
	if !strings.Contains(empty, "add table inet openmanage_geo") || !strings.Contains(empty, "delete table inet openmanage_geo") || strings.Contains(empty, "table inet openmanage_geo {") {
		t.Fatalf("empty ruleset = %q", empty)
	}
	rules, n, err := geoBlockRuleset([]string{"us", "US", "AU"})
	if err != nil || n == 0 {
		t.Fatalf("ruleset: n=%d err=%v", n, err)
	}
	for _, want := range []string{
		"add table inet openmanage_geo",
		"delete table inet openmanage_geo",
		"table inet openmanage_geo {",
		"set om_geo_AU {",
		"set om_geo_US {",
		"type ipv4_addr",
		"flags interval",
		"auto-merge",
		"elements = {",
		"type filter hook forward priority -10; policy accept;",
		"ip daddr @om_geo_AU drop",
		"ip daddr @om_geo_US drop",
	} {
		if !strings.Contains(rules, want) {
			t.Errorf("ruleset missing %q", want)
		}
	}
	if strings.Index(rules, "set om_geo_AU") > strings.Index(rules, "set om_geo_US") {
		t.Error("sets must be sorted")
	}
	if strings.Count(rules, "set om_geo_US") != 1 {
		t.Error("duplicate country must be written once")
	}
	if _, _, err := geoBlockRuleset([]string{"ZZ"}); err == nil {
		t.Error("ZZ must not be blockable")
	}
	if _, _, err := geoBlockRuleset([]string{"NOPE"}); err == nil {
		t.Error("unknown country must fail")
	}
}

func TestParseGeoBlockChain(t *testing.T) {
	t.Parallel()
	if present, codes, err := parseGeoBlockChain("missing"); err != nil || present || len(codes) != 0 {
		t.Fatalf("missing: present=%v codes=%v err=%v", present, codes, err)
	}
	if _, _, err := parseGeoBlockChain("nft-missing"); err == nil {
		t.Fatal("nft-missing must be an error")
	}
	out := `table inet openmanage_geo {
  chain forward {
    type filter hook forward priority -10; policy accept;
    ip daddr @om_geo_US drop
    ip daddr @om_geo_AU drop
  }
}`
	present, codes, err := parseGeoBlockChain(out)
	if err != nil || !present || len(codes) != 2 || codes[0] != "AU" || codes[1] != "US" {
		t.Fatalf("present=%v codes=%v err=%v", present, codes, err)
	}
}

func TestGeoBlockTableMatches(t *testing.T) {
	t.Parallel()
	if !geoBlockTableMatches(false, nil, nil) {
		t.Error("empty expected with missing table must match")
	}
	if geoBlockTableMatches(true, nil, nil) {
		t.Error("empty expected with present table must not match")
	}
	if !geoBlockTableMatches(true, []string{"AU", "US"}, []string{"AU", "US"}) {
		t.Error("same codes must match")
	}
	if geoBlockTableMatches(true, []string{"AU"}, []string{"AU", "US"}) {
		t.Error("missing code must not match")
	}
	if geoBlockTableMatches(false, nil, []string{"US"}) {
		t.Error("missing table must not match a non-empty list")
	}
}

func TestBuildGeoBlockPreview(t *testing.T) {
	t.Parallel()
	p, status, msg := buildGeoBlockPreview("US", true, nil)
	if msg != "" || status != 0 {
		t.Fatalf("preview US: status=%d msg=%q", status, msg)
	}
	if !p.RequiresAck || p.CIDRCount == 0 || p.RulesetBytes == 0 || len(p.ActiveAfter) != 1 || p.ActiveAfter[0] != "US" {
		t.Fatalf("preview = %+v", p)
	}
	joined := strings.Join(p.Warnings, " ")
	for _, want := range []string{"CDN", "Existing connections", "router itself is not blocked", "IPv4 only", "Runtime only", "flow offloading", "Small routers"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q: %v", want, p.Warnings)
		}
	}
	if _, status, _ := buildGeoBlockPreview("US", true, []string{"US"}); status != http.StatusConflict {
		t.Errorf("already blocked status = %d", status)
	}
	if _, status, _ := buildGeoBlockPreview("US", false, nil); status != http.StatusConflict {
		t.Errorf("not blocked status = %d", status)
	}
	un, status, msg := buildGeoBlockPreview("US", false, []string{"US"})
	if msg != "" || status != 0 || un.RequiresAck || len(un.ActiveAfter) != 0 {
		t.Fatalf("unblock preview = %+v status=%d msg=%q", un, status, msg)
	}
	if !strings.Contains(strings.Join(un.Warnings, " "), "allowed again") {
		t.Errorf("unblock warnings = %v", un.Warnings)
	}
	if _, status, _ := buildGeoBlockPreview("NOPE", true, nil); status != http.StatusBadRequest {
		t.Errorf("unknown country status = %d", status)
	}
}

func TestBuildUsageFlowsCountries(t *testing.T) {
	t.Parallel()
	a := &app{}
	a.rdns.lookup = func(context.Context, string) ([]string, error) { return nil, errors.New("none") }
	rows := []usageFlowRow{
		{Proto: "tcp", Src: "192.168.1.50", Dst: "8.8.8.8", DPort: 443, Up: 10, Down: 100},
		{Proto: "tcp", Src: "192.168.1.50", Dst: "1.1.1.1", DPort: 443, Up: 20, Down: 200},
		{Proto: "tcp", Src: "192.168.1.50", Dst: "192.168.1.9", DPort: 80, Up: 1, Down: 2},
		{Proto: "icmpv6", Src: "192.168.1.50", Dst: "2001:db8::1", DPort: 0, Up: 3, Down: 4},
		{Proto: "udp", Src: "192.168.1.60", Dst: "8.8.8.8", DPort: 53, Up: 5, Down: 6},
	}
	view := a.buildUsageFlows(context.Background(), rows, 5, true, time.Now(), nil, dnsNames{})
	if len(view.Devices) != 2 {
		t.Fatalf("devices = %d", len(view.Devices))
	}
	var laptop usageFlowDevice
	for _, d := range view.Devices {
		if d.IP == "192.168.1.50" {
			laptop = d
		}
	}
	if len(laptop.Top) != 4 {
		t.Fatalf("laptop top = %d", len(laptop.Top))
	}
	byDst := map[string]usageFlowTop{}
	for _, t := range laptop.Top {
		byDst[t.Dst] = t
	}
	if byDst["8.8.8.8"].CountryCode != "US" || byDst["1.1.1.1"].CountryCode != "AU" {
		t.Fatalf("country fields = %+v", byDst)
	}
	if byDst["192.168.1.9"].CountryCode != "" || byDst["2001:db8::1"].CountryCode != "" {
		t.Fatalf("private/IPv6 must have no country: %+v", byDst)
	}
	if len(laptop.Countries) != 2 {
		t.Fatalf("laptop countries = %+v", laptop.Countries)
	}
	if len(view.Countries) != 2 {
		t.Fatalf("view countries = %+v", view.Countries)
	}
	us := view.Countries[0]
	if us.Code != "US" || us.Connections != 2 || us.Down != 106 || len(us.Devices) != 2 {
		t.Fatalf("US aggregate = %+v", us)
	}
}

type fakeGeoNft struct {
	mu          sync.Mutex
	codes       []string
	writes      int
	failWrite   bool
	ignoreWrite bool
}

func fakeGeoChain(codes []string) string {
	if len(codes) == 0 {
		return "missing"
	}
	var b strings.Builder
	b.WriteString("table inet openmanage_geo {\n  chain forward {\n    type filter hook forward priority -10; policy accept;\n")
	for _, cc := range codes {
		fmt.Fprintf(&b, "    ip daddr @om_geo_%s drop\n", cc)
	}
	b.WriteString("  }\n}\n")
	return b.String()
}

func (f *fakeGeoNft) handle(cmd string, stdin []byte) (string, uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if cmd == geoBlockReadOperation.command {
		return fakeGeoChain(f.codes), 0
	}
	if cmd == geoBlockApplyOperation.command {
		f.writes++
		if f.failWrite {
			return "nft: syntax error", 1
		}
		if f.ignoreWrite {
			return "", 0
		}
		seen := map[string]bool{}
		var codes []string
		for _, m := range geoBlockRuleRe.FindAllStringSubmatch(string(stdin), -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				codes = append(codes, m[1])
			}
		}
		sort.Strings(codes)
		f.codes = codes
		return "", 0
	}
	return "", 127
}

func geoBlockTestApp(t *testing.T) (*app, string, string, *fakeGeoNft) {
	t.Helper()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO usage_counters(device_id,iface,rx_bytes,tx_bytes,read_at,is_wan) VALUES($1,'eth0',0,0,NOW(),TRUE)`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	var userID string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role) VALUES('geo-admin','x','admin') RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	fake := &fakeGeoNft{}
	open := startFakeSSH(t, fake.handle)
	a.geoBlockOpenSession = func(context.Context, string) (*deviceSession, error) { return open() }
	return a, ids["AP1"], userID, fake
}

func geoBlockRequestRecorder(a *app, userID, role, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: role}))
	switch path {
	case "/api/geo/blocks/preview":
		a.previewGeoBlock(rec, req)
	case "/api/geo/blocks/apply":
		a.applyGeoBlock(rec, req)
	case "/api/geo/blocks/reapply":
		a.reapplyGeoBlocks(rec, req)
	case "/api/geo/blocks":
		a.getGeoBlocks(rec, req)
	case "/api/geo/countries":
		a.getGeoCountries(rec, req)
	}
	return rec
}

func TestApplyGeoBlockRulesWithFakeRouter(t *testing.T) {
	fake := &fakeGeoNft{}
	open := startFakeSSH(t, fake.handle)
	a := &app{geoBlockOpenSession: func(context.Context, string) (*deviceSession, error) { return open() }}
	detail, err := a.applyGeoBlockRules(context.Background(), "dev", []string{"KP"})
	if err != nil || !strings.Contains(detail, "1 country") {
		t.Fatalf("apply: detail=%q err=%v", detail, err)
	}
	if len(fake.codes) != 1 || fake.codes[0] != "KP" {
		t.Fatalf("router codes = %v", fake.codes)
	}
	detail, err = a.applyGeoBlockRules(context.Background(), "dev", nil)
	if err != nil || !strings.Contains(detail, "removed") {
		t.Fatalf("unblock: detail=%q err=%v", detail, err)
	}
	if len(fake.codes) != 0 {
		t.Fatalf("router codes after unblock = %v", fake.codes)
	}
	fake.ignoreWrite = true
	if _, err := a.applyGeoBlockRules(context.Background(), "dev", []string{"KP"}); err == nil || !strings.Contains(err.Error(), "did not match") {
		t.Fatalf("mismatch err = %v", err)
	}
	if len(fake.codes) != 0 {
		t.Fatalf("router codes after mismatch = %v", fake.codes)
	}
}

func TestGeoBlockApplyAndUnblock(t *testing.T) {
	a, deviceID, userID, fake := geoBlockTestApp(t)
	ctx := context.Background()
	if rec := geoBlockRequestRecorder(a, userID, "operator", http.MethodPost, "/api/geo/blocks/apply", `{"country_code":"KP","block":true,"acknowledge":true}`); rec.Code != http.StatusForbidden {
		t.Fatalf("operator: %d %s", rec.Code, rec.Body.String())
	}
	if rec := geoBlockRequestRecorder(a, userID, "admin", http.MethodPost, "/api/geo/blocks/apply", `{"country_code":"KP","block":true}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing ack: %d %s", rec.Code, rec.Body.String())
	}
	if fake.writes != 0 {
		t.Fatalf("refused requests wrote %d times", fake.writes)
	}
	rec := geoBlockRequestRecorder(a, userID, "admin", http.MethodPost, "/api/geo/blocks/apply", `{"country_code":"KP","block":true,"acknowledge":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body.String())
	}
	if len(fake.codes) != 1 || fake.codes[0] != "KP" {
		t.Fatalf("router codes = %v", fake.codes)
	}
	var blocks int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM geo_blocks WHERE device_id=$1 AND country_code='KP'`, deviceID).Scan(&blocks); err != nil || blocks != 1 {
		t.Fatalf("geo_blocks rows = %d err=%v", blocks, err)
	}
	var audits int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='geo.block.apply'`).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("audit rows = %d err=%v", audits, err)
	}
	// The list is served from the store.
	rec = geoBlockRequestRecorder(a, userID, "admin", http.MethodGet, "/api/geo/blocks", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"country_code":"KP"`) || !strings.Contains(rec.Body.String(), `"available":true`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	// Unblock removes the row and the router rules.
	rec = geoBlockRequestRecorder(a, userID, "admin", http.MethodPost, "/api/geo/blocks/apply", `{"country_code":"KP","block":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("unblock: %d %s", rec.Code, rec.Body.String())
	}
	if len(fake.codes) != 0 {
		t.Fatalf("router codes after unblock = %v", fake.codes)
	}
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM geo_blocks WHERE device_id=$1`, deviceID).Scan(&blocks); err != nil || blocks != 0 {
		t.Fatalf("geo_blocks rows after unblock = %d err=%v", blocks, err)
	}
}

func TestGeoBlockApplyRestoresOnReadBackMismatch(t *testing.T) {
	a, deviceID, userID, fake := geoBlockTestApp(t)
	fake.ignoreWrite = true
	rec := geoBlockRequestRecorder(a, userID, "admin", http.MethodPost, "/api/geo/blocks/apply", `{"country_code":"KP","block":true,"acknowledge":true}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "did not match") {
		t.Fatalf("mismatch: %d %s", rec.Code, rec.Body.String())
	}
	var blocks int
	if err := a.db.QueryRow(context.Background(), `SELECT count(*) FROM geo_blocks WHERE device_id=$1`, deviceID).Scan(&blocks); err != nil || blocks != 0 {
		t.Fatalf("geo_blocks rows = %d err=%v", blocks, err)
	}
	if len(fake.codes) != 0 {
		t.Fatalf("router codes = %v", fake.codes)
	}
}

func TestGeoBlockReapply(t *testing.T) {
	a, deviceID, userID, fake := geoBlockTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO geo_blocks(device_id,country_code,created_by,applied_at) VALUES($1,'KP',$2,NOW())`, deviceID, userID); err != nil {
		t.Fatal(err)
	}
	rec := geoBlockRequestRecorder(a, userID, "admin", http.MethodPost, "/api/geo/blocks/reapply", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("reapply: %d %s", rec.Code, rec.Body.String())
	}
	if len(fake.codes) != 1 || fake.codes[0] != "KP" {
		t.Fatalf("router codes = %v", fake.codes)
	}
	var audits int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='geo.block.reapply'`).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("audit rows = %d err=%v", audits, err)
	}
}

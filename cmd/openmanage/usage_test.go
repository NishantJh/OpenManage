package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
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

// Virtual interfaces (PPPoE, IFB, tunnels) repeat traffic that a physical port already reports.
// The WAN device itself is kept even when it is a PPPoE interface.
func TestParseUsageSkipsVirtualInterfaces(t *testing.T) {
	_, counters := parseUsage(`wan pppoe-wan
if pppoe-wan 100 200
if ifb4pppoe-100 10 20
if eth0 1 2
if br-lan 3 4
if wg0 5 6
if docker0 7 8`)
	got := map[string]bool{}
	for _, c := range counters {
		got[c.Name] = true
	}
	for _, want := range []string{"pppoe-wan", "eth0", "br-lan"} {
		if !got[want] {
			t.Errorf("missing %s: %+v", want, counters)
		}
	}
	for _, bad := range []string{"ifb4pppoe-100", "wg0", "docker0"} {
		if got[bad] {
			t.Errorf("virtual interface %s was kept: %+v", bad, counters)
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
		if err := applyUsage(ctx, tx0, id, "eth1", []ifaceCounter{{"eth1", rx, tx}}, nil, at); err != nil {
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
	// A port note is the label the Usage and device pages show, ahead of the interface name.
	if _, err := a.db.Exec(ctx, `INSERT INTO device_port_labels(device_id,port,label) VALUES($1,'eth1','Living room TV')`, id); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/usage?hours=48", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: "operator"}))
	a.getUsage(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"kind":"wan"`) || !strings.Contains(body, `"rx_bytes":650`) || !strings.Contains(body, `"enabled":false`) || !strings.Contains(body, `"label":"Living room TV"`) {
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

func TestUsagePortClientsKeepTheMapClientID(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	// A router's ports are all local; the poll stores the client's place in network_links (C8).
	if _, err := a.db.Exec(ctx, `UPDATE devices SET role='router' WHERE id=$1`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	const mac = "aa:bb:cc:dd:ee:ff"
	tx, err := a.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := storeWiredClientLinks(ctx, tx, ids["AP1"], "router", "", portMACs{"lan1": []string{mac}}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	list := []usageInterface{{DeviceID: ids["AP1"], DeviceName: "AP1", Name: "lan1", Kind: "port"}}
	a.fillPortClients(ctx, list)
	if len(list[0].Clients) != 1 {
		t.Fatalf("clients %#v", list[0].Clients)
	}
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}
	want := hex.EncodeToString(clientKey(key, mac))
	if got := list[0].Clients[0].ID; got != want {
		t.Fatalf("wired client id %q, want the map client id %q", got, want)
	}
	if !strings.Contains(strings.ToLower(list[0].Clients[0].Attachment), "plugged into ap1") {
		t.Fatalf("attachment = %q, want the plugged-into phrase", list[0].Clients[0].Attachment)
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

func TestDropConduits(t *testing.T) {
	out := "conduit eth0\nif eth0 9 9\nif lan4 5 6\nif phy1-ap0 1 2\nconduit bad name\n"
	_, c := parseUsage(out)
	cond := parseConduits(out)
	if len(cond) != 1 || !cond["eth0"] {
		t.Fatalf("conduits=%v", cond)
	}
	got := dropConduits(c, cond, "")
	if len(got) != 2 || got[0].Name != "lan4" {
		t.Fatalf("conduit not dropped: %#v", got)
	}
	// The Internet port is kept even if it is a conduit.
	if got := dropConduits(c, cond, "eth0"); len(got) != 3 {
		t.Fatalf("wan conduit dropped: %#v", got)
	}
}

func TestParsePortClients(t *testing.T) {
	out := "brport br-lan lan4 1\nbrport br-lan phy1-ap0 5\n" +
		"fdb br-lan aa:bb:cc:00:00:01 01 00\n" + // port 1 -> lan4
		"fdb br-lan aa:bb:cc:00:00:01 01 00\n" + // duplicate
		"fdb br-lan aa:bb:cc:00:00:02 05 00\n" + // wifi port
		"fdb br-lan 01:00:5e:00:00:01 01 00\n" + // multicast skipped
		"fdb br-lan aa:bb:cc:00:00:03 09 00\n" + // unknown port skipped
		"fdb br-lan nonsense 01 00\n"
	m := parsePortClients(out)
	if len(m["lan4"]) != 1 || m["lan4"][0] != "aa:bb:cc:00:00:01" || len(m["phy1-ap0"]) != 1 || len(m) != 2 {
		t.Fatalf("got %#v", m)
	}
}

func TestPortClientsScriptReadOnly(t *testing.T) {
	for _, bad := range []string{"rm ", "reboot", "uci set", "> /"} {
		if strings.Contains(portClientsScript, bad) {
			t.Errorf("script must stay read-only, found %q", bad)
		}
	}
}

// M2: portClientsScript must filter local rows ($8=="00") before capping with head -n 512,
// so 300 local entries before 5 learned entries still keep all 5 learned MACs.
func TestPortClientsScriptFiltersLocalBeforeHead(t *testing.T) {
	awkIdx := strings.Index(portClientsScript, `awk -v b="$bn" '$8=="00"`)
	headIdx := strings.Index(portClientsScript, `head -n 512`)
	if awkIdx < 0 || headIdx < 0 || awkIdx > headIdx {
		t.Fatalf("expected awk filter before head -n 512 in %q", portClientsScript)
	}
	if _, err := exec.LookPath("awk"); err != nil {
		t.Skip("awk not available in test environment")
	}
	// Extract the exact awk | head pipeline from portClientsScript and feed 300 local + 5 learned rows.
	pipeline := strings.TrimSuffix(strings.TrimSpace(portClientsScript[awkIdx:]), "; done;")
	var in strings.Builder
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&in, "aa bb cc 00 %02x %02x 01 01 00 00 00 00 00 00 00 00 \n", i>>8, i&0xff)
	}
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&in, "aa bb cc 11 00 %02x 01 00 00 00 00 00 00 00 00 00 \n", i)
	}
	cmd := exec.Command("sh", "-c", "bn=br-lan; "+pipeline)
	cmd.Stdin = strings.NewReader(in.String())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pipeline failed: %v (%s)", err, out)
	}
	parsed := parsePortClients("brport br-lan lan1 1\n" + string(out))
	if len(parsed["lan1"]) != 5 {
		t.Fatalf("got %d learned MACs (%v), want 5", len(parsed["lan1"]), parsed["lan1"])
	}
}

func TestUsageOutputFitsForwardingRows(t *testing.T) {
	if usageOperation.OutputLimit < 32<<10 {
		t.Fatalf("limit %d too small for forwarding rows", usageOperation.OutputLimit)
	}
}

func TestParseWANPhysAndOffload(t *testing.T) {
	out := "wan pppoe-wan\nwanphys eth0\noffload 1 0\nif pppoe-wan 100 200\nif eth0 1 2\n"
	if got := parseWANPhys(out); got != "eth0" {
		t.Fatalf("phys=%q", got)
	}
	if sw, hw := parseOffload(out); !sw || hw {
		t.Fatalf("offload %v %v", sw, hw)
	}
	for _, o := range []string{"wan eth1\nwanphys eth1\n", "wanphys eth0\n", "wan pppoe-wan\nwanphys bad name\n", "wan x\nwanphys ../e\n"} {
		if got := parseWANPhys(o); got != "" {
			t.Errorf("%q: phys=%q", o, got)
		}
	}
	if sw, hw := parseOffload("offload 1\n"); sw || hw {
		t.Fatal("bad offload line accepted")
	}
}

// Non-WAN ports count from the device's side (rx = sent by clients), so the API swaps them.
func TestUsageNonWANPortSwapsDirection(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	id := ids["AP1"]
	t0 := time.Now().UTC().Add(-30 * time.Minute)
	for i, c := range []ifaceCounter{{"br-lan", 1000, 500}, {"br-lan", 1600, 700}} {
		tx0, err := a.db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := applyUsage(ctx, tx0, id, "eth1", []ifaceCounter{c}, nil, t0.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
		if err := tx0.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	view, err := a.loadUsageView(ctx, 24)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range view.Interfaces {
		if i.Name == "br-lan" {
			if i.RX != 200 || i.TX != 600 {
				t.Fatalf("down=%d up=%d, want 200/600", i.RX, i.TX)
			}
			return
		}
	}
	t.Fatal("br-lan missing")
}

// A port set as the device's uplink faces upstream: rx stays download.
func TestUsageUplinkPortKeepsDirection(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	id := ids["AP1"]
	if _, err := a.db.Exec(ctx, `INSERT INTO usage_hourly(device_id,iface,hour,rx_bytes,tx_bytes) VALUES($1,'lan1',date_trunc('hour',NOW()),10,20)`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO device_uplinks(device_id,kind,name,port,local_port) VALUES($1,'router','','','lan1')`, id); err != nil {
		t.Fatal(err)
	}
	view, err := a.loadUsageView(ctx, 24)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Interfaces) != 1 || view.Interfaces[0].RX != 10 {
		t.Fatalf("%+v", view.Interfaces)
	}
}

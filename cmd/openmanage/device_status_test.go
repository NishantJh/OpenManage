package main

import (
	"fmt"
	"strings"
	"testing"
)

// L22: log text is scrubbed before it leaves the server.
func TestScrubStatusText(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		`daemon.info hostapd: wpa-psk=supersecret value`: `daemon.info hostapd: wpa-psk=[redacted] value`,
		`api_key: abc123def`:                             `api_key: [redacted]`,
		`Authorization: Bearer abcdefghijklmnop`:         `Authorization: [redacted]`,
		`option password "hunter2"`:                      `option password [redacted]`,
		`nothing secret here`:                            `nothing secret here`,
		`token=xyz token=abc`:                            `token=[redacted] token=[redacted]`,
		`private_key='AAAAB3NzaC1yc2E'`:                  `private_key=[redacted]`,
	}
	for in, want := range cases {
		if got := scrubStatusText(in); got != want {
			t.Fatalf("scrub(%q) = %q, want %q", in, got, want)
		}
	}
}

// The P4 rule: Admin always, Operator only when an administrator opened logs.
func TestLogsAllowed(t *testing.T) {
	t.Parallel()
	if !logsAllowed(roleAdmin, false) {
		t.Fatal("admin must read logs with the setting off")
	}
	if logsAllowed(roleOperator, false) {
		t.Fatal("operator must not read logs by default")
	}
	if !logsAllowed(roleOperator, true) {
		t.Fatal("operator must read logs when the setting is on")
	}
	if logsAllowed(roleReadonly, true) {
		t.Fatal("read-only must never read logs")
	}
}

func TestParseStatusRoutes(t *testing.T) {
	t.Parallel()
	out := `default via 192.168.1.1 dev br-lan proto static 
192.168.1.0/24 dev br-lan proto kernel scope link src 192.168.1.2 metric 10 
@@6
default via fe80::1 dev br-lan proto static metric 1024 
2001:db8::/64 dev br-lan proto static metric 100 `
	routes := parseStatusRoutes(out)
	if len(routes) != 4 {
		t.Fatalf("routes = %d, want 4", len(routes))
	}
	if routes[0].Family != "ipv4" || routes[0].Gateway != "192.168.1.1" || routes[0].Device != "br-lan" {
		t.Fatalf("first route = %+v", routes[0])
	}
	if routes[1].Metric != 10 {
		t.Fatalf("metric = %d", routes[1].Metric)
	}
	if routes[2].Family != "ipv6" || routes[3].Target != "2001:db8::/64" {
		t.Fatalf("ipv6 routes = %+v", routes[2:])
	}
}

func TestParseStatusConnections(t *testing.T) {
	t.Parallel()
	c := parseStatusConnections("42\n65536\n")
	if c.Used != 42 || c.Max != 65536 {
		t.Fatalf("connections = %+v", c)
	}
	if empty := parseStatusConnections(""); empty.Used != 0 || empty.Max != 0 {
		t.Fatalf("garbage must read as zero, got %+v", empty)
	}
}

func TestParseStatusProcesses(t *testing.T) {
	t.Parallel()
	out := "  PID USER       TIME COMMAND\n" +
		"    1 root      00:00:01 /sbin/init\n" +
		"  120 root      00:02:30 /usr/sbin/hostapd\n" +
		"  121 root      00:00:10 /usr/sbin/dnsmasq\n"
	p := parseStatusProcesses(out)
	if p.Total != 3 {
		t.Fatalf("total = %d, want 3 (header dropped)", p.Total)
	}
	if len(p.Rows) != 3 || !strings.Contains(p.Rows[0], "hostapd") {
		t.Fatalf("busiest row = %q", p.Rows)
	}
}

// Search and level are applied in Go so the device command stays fixed.
func TestFilterStatusLog(t *testing.T) {
	t.Parallel()
	text := "Mon Nov 24 12:00:00 2026 daemon.err hostapd[1]: radar\n" +
		"Mon Nov 24 12:00:01 2026 daemon.info dnsmasq[2]: started\n" +
		"Mon Nov 24 12:00:02 2026 kern.warning kernel: [1] link down\n"
	got, truncated := filterStatusLog(text, "", "", 10)
	if len(got) != 3 || truncated {
		t.Fatalf("all lines = %d, truncated %v", len(got), truncated)
	}
	errs, _ := filterStatusLog(text, "", "err", 10)
	if len(errs) != 1 || !strings.Contains(errs[0].Text, "radar") {
		t.Fatalf("level filter = %+v", errs)
	}
	found, _ := filterStatusLog(text, "DNSMASQ", "", 10)
	if len(found) != 1 {
		t.Fatalf("search filter = %+v", found)
	}
	capped, truncated := filterStatusLog(text, "", "", 2)
	if len(capped) != 2 || !truncated {
		t.Fatalf("cap = %d truncated %v", len(capped), truncated)
	}
}

// JSON-shaped and env-style secrets are the shapes a failing script writes to syslog.
func TestScrubStatusTextJSONAndEnv(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		`{"password":"hunter2"}`,
		`{"api_key": "abc123","user":"bob"}`,
		`PASS=hunter2`,
		`export WPA_PSK=hunter2`,
		`psk_key=hunter2`,
	} {
		got := scrubStatusText(in)
		if strings.Contains(got, "hunter2") || strings.Contains(got, "abc123") {
			t.Fatalf("secret survived scrubbing: %q -> %q", in, got)
		}
	}
}

// BusyBox prints days as d-hh:mm:ss; the first field must still rank by uptime.
func TestPsTimeDays(t *testing.T) {
	t.Parallel()
	if got := psTime("  120 root      1-02:03:04 hostapd"); got != 86400+2*3600+3*60+4 {
		t.Fatalf("days form = %d", got)
	}
	if got := psTime("no time column here"); got != 0 {
		t.Fatalf("no time = %d", got)
	}
}

// Two default routes, a type-prefixed route and a host route must all be kept and stay unique.
func TestParseStatusRoutesDuplicates(t *testing.T) {
	t.Parallel()
	out := "default via 192.168.1.1 dev br-lan metric 10 \n" +
		"default via 10.0.0.1 dev wg0 metric 20 \n" +
		"unreachable 10.9.0.0/16 \n" +
		"192.168.1.5 dev br-lan scope link \n"
	routes := parseStatusRoutes(out)
	if len(routes) != 4 {
		t.Fatalf("routes = %d, want 4: %+v", len(routes), routes)
	}
	if routes[2].Target != "10.9.0.0/16" || routes[3].Target != "192.168.1.5" {
		t.Fatalf("type/host routes = %+v", routes[2:])
	}
	recs := statusRecords(statusSnapshot{Routes: routes}, statusSections{Routes: true})
	seen := map[string]bool{}
	for _, r := range recs {
		if seen[r.id()] {
			t.Fatalf("duplicate record key %q", r.id())
		}
		seen[r.id()] = true
	}
}

// Quoted multi-word values and command-line flags are the two shapes a real syslog line has.
func TestScrubStatusTextQuotedAndFlags(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		`{"password": "hunter two words"}`,
		`password="hunter two words"`,
		`--password hunter2`,
		`/usr/bin/x -token=abc123`,
	} {
		got := scrubStatusText(in)
		if strings.Contains(got, "hunter") || strings.Contains(got, "two words") || strings.Contains(got, "abc123") {
			t.Fatalf("secret survived scrubbing: %q -> %q", in, got)
		}
	}
	if got := scrubStatusText("nothing secret here"); got != "nothing secret here" {
		t.Fatalf("plain prose was redacted: %q", got)
	}
}

// Counters prefer nft and fall back to iptables when nft printed nothing.
// A busy device can hold more than the output limit. The device keeps the newest bytes and
// the handler reports that older lines were cut instead of failing with a 502.
func TestTailStatusLogKeepsNewestLines(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	for i := 0; i < 6000; i++ {
		fmt.Fprintf(&b, "line %04d %s\n", i, strings.Repeat("x", 20))
	}
	raw := b.String()
	if len(raw) <= statusLogTailBytes {
		t.Fatalf("test log is only %d bytes", len(raw))
	}
	tail, cut := tailStatusLog(raw)
	if !cut || len(tail) > statusLogTailBytes {
		t.Fatalf("tail = %d bytes, cut = %v", len(tail), cut)
	}
	if !strings.Contains(tail, "line 5999") || strings.Contains(tail, "line 0000") {
		t.Fatal("tail must keep the newest lines and drop the oldest")
	}
	if strings.HasPrefix(tail, "ine ") {
		t.Fatal("tail must drop a partial first line")
	}
	if short, cut := tailStatusLog("one line\n"); cut || short != "one line\n" {
		t.Fatalf("short log = %q, cut = %v", short, cut)
	}
}

func TestParseStatusCountersFallback(t *testing.T) {
	t.Parallel()
	if got := parseStatusCounters("chain x { packets 1 }\n@@IPT\n"); len(got) != 1 || !strings.Contains(got[0], "chain x") {
		t.Fatalf("nft block = %+v", got)
	}
	if got := parseStatusCounters("\n@@IPT\nChain INPUT (policy ACCEPT)\n"); len(got) != 1 || !strings.Contains(got[0], "INPUT") {
		t.Fatalf("iptables fallback = %+v", got)
	}
	if got := parseStatusCounters("\n@@IPT\n"); len(got) != 0 {
		t.Fatalf("empty answer must stay empty, got %+v", got)
	}
}

// A section that did not read writes no record, so the store keeps what it had.
func TestStatusRecordsOnlyOnOkSections(t *testing.T) {
	t.Parallel()
	recs := statusRecords(statusSnapshot{Routes: []statusRoute{{Target: "default"}}}, statusSections{})
	if len(recs) != 0 {
		t.Fatalf("no section read must write nothing, got %d records", len(recs))
	}
	recs = statusRecords(statusSnapshot{}, statusSections{Connections: true})
	if len(recs) != 1 || recs[0].Entity != entityStatusConnCount {
		t.Fatalf("only the connection record expected, got %+v", recs)
	}
}

// An access point, a router and a device with no connection table answer differently.
func TestParseStatusConnectionsStates(t *testing.T) {
	t.Parallel()
	ap := parseStatusConnections("0\n262144\n@@NAT\n0")
	if ap.Used != 0 || ap.Max != 262144 || ap.NAT == nil || *ap.NAT {
		t.Fatalf("access point = %+v", ap)
	}
	router := parseStatusConnections("412\n65536\n@@NAT\n1")
	if router.Used != 412 || router.NAT == nil || !*router.NAT {
		t.Fatalf("router = %+v", router)
	}
	none := parseStatusConnections("@@NAT\n0")
	if none.Max != 0 || none.Used != 0 {
		t.Fatalf("no table = %+v", none)
	}
}

package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const sampleClients = `@@ hostapd.phy0-ap0
{"freq":2437,"clients":{"AA:BB:CC:11:22:33":{"auth":true,"assoc":true,"signal":-58},"aa:bb:cc:44:55:66":{"auth":true,"assoc":false}}}
@@ hostapd.phy1-ap0
{"freq":5180,"clients":{"de:ad:be:ef:00:01":{"auth":true,"assoc":true,"signal":-61},"not-a-mac":{"assoc":true}}}
@@ hostapd.bad name!
{"clients":{"11:22:33:44:55:66":{"assoc":true}}}
@@ hostapd.phy2-ap0
this is not json
`

func TestParseWifiClients(t *testing.T) {
	t.Parallel()
	got := parseWifiClients(sampleClients)
	byMAC := map[string]polledClient{}
	for _, c := range got {
		byMAC[c.MAC] = c
	}
	if len(got) != 2 {
		t.Fatalf("want 2 associated clients, got %d: %+v", len(got), got)
	}
	a := byMAC["aa:bb:cc:11:22:33"]
	if a.Interface != "phy0-ap0" || a.Signal == nil || *a.Signal != -58 {
		t.Fatalf("unexpected client: %+v", a)
	}
	if b := byMAC["de:ad:be:ef:00:01"]; b.Interface != "phy1-ap0" {
		t.Fatalf("unexpected client: %+v", b)
	}
	if len(parseWifiClients("")) != 0 {
		t.Fatal("empty output should list no clients")
	}
}

func TestParseWifiClientsBounds(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	for i := 0; i < clientMaxInterfaces+4; i++ {
		b.WriteString("@@ hostapd.wlan" + string(rune('a'+i)) + "\n{\"clients\":{\"02:00:00:00:00:" + string("0123456789abcdef"[i%16]) + string("0123456789abcdef"[i/16]) + "\":{\"assoc\":true,\"signal\":40}}}\n")
	}
	got := parseWifiClients(b.String())
	if len(got) != clientMaxInterfaces {
		t.Fatalf("interfaces should be capped at %d, got %d clients", clientMaxInterfaces, len(got))
	}
	if got[0].Signal != nil {
		t.Fatal("a positive signal is not a valid dBm reading and should be dropped")
	}
}

func TestParseStationDump(t *testing.T) {
	out := "##neigh\naa:bb:cc:11:22:33 192.168.1.50\n" +
		"##stations\n" +
		"Station aa:bb:cc:11:22:33 (on wlan0)\n" +
		"\tinactive time:\t120 ms\n" +
		"\ttx bitrate:\t866.7 MBit/s VHT-MCS 9 80MHz short GI VHT-NSS 2\n" +
		"\trx bitrate:\t780.0 MBit/s VHT-MCS 8\n" +
		"\ttx packets:\t1000\n" +
		"\ttx retries:\t12\n" +
		"\ttx failed:\t3\n" +
		"Station de:ad:be:ef:00:01 (on wlan1)\n" +
		"\trx bitrate:\t144.4 MBit/s MCS 15\n" +
		"\ttx packets:\t50\n" +
		"Station not-a-mac (on wlan0)\n" +
		"\ttx bitrate:\t10.0 MBit/s\n" +
		"##usteer\n" +
		"Station 02:00:00:00:00:99 (on wlan0)\n" +
		"\ttx bitrate:\t999.0 MBit/s\n"
	got := parseStationDump(out)
	if len(got) != 2 {
		t.Fatalf("stations = %+v", got)
	}
	a := got["aa:bb:cc:11:22:33"]
	if a.LinkRateMbps == nil || *a.LinkRateMbps != 867 || a.TxPackets == nil || *a.TxPackets != 1000 ||
		a.TxRetries == nil || *a.TxRetries != 12 || a.TxFailed == nil || *a.TxFailed != 3 {
		t.Fatalf("station a = %+v", a)
	}
	// No tx bitrate: the rx rate is the negotiated link rate. Missing counters stay nil.
	b := got["de:ad:be:ef:00:01"]
	if b.LinkRateMbps == nil || *b.LinkRateMbps != 144 || b.TxPackets == nil || *b.TxPackets != 50 ||
		b.TxRetries != nil || b.TxFailed != nil {
		t.Fatalf("station b = %+v", b)
	}
	// A device without `iw` prints nothing: no data, not zero.
	if len(parseStationDump("##neigh\naa:bb:cc:11:22:33 192.168.1.50\n")) != 0 {
		t.Fatal("a device without iw must report no stations")
	}
}

func TestWifiClientsOperationReadsStationsInTheSameCall(t *testing.T) {
	if !strings.Contains(wifiClientsOperation.command, "##stations") ||
		!strings.Contains(wifiClientsOperation.command, "iw dev") ||
		!strings.Contains(wifiClientsOperation.command, "station dump") {
		t.Fatal("the client poll must read iw station dump in its one command")
	}
	if wifiClientsOperation.OutputLimit < 1<<20+stationOutputCap {
		t.Fatalf("output limit %d does not leave room for the station dump", wifiClientsOperation.OutputLimit)
	}
}

func TestClassifyAssociation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		prev *clientState
		want string
	}{
		{"new client", nil, "connect"},
		{"came back after leaving", &clientState{DeviceID: "a", Connected: false}, "connect"},
		{"came back on another AP", &clientState{DeviceID: "b", Connected: false}, "connect"},
		{"moved between APs", &clientState{DeviceID: "b", Connected: true}, "roam"},
		{"still on the same AP", &clientState{DeviceID: "a", Connected: true}, ""},
	}
	for _, c := range cases {
		if got := classifyAssociation(c.prev, "a"); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestClientKeyAndMask(t *testing.T) {
	t.Parallel()
	k1, k2 := make([]byte, 32), make([]byte, 32)
	k2[0] = 1
	mac := "aa:bb:cc:11:22:33"
	if string(clientKey(k1, mac)) == string(clientKey(k2, mac)) {
		t.Fatal("client key must depend on the server key")
	}
	c1, c2 := clientKey(k1, mac), clientKey(k1, mac)
	if string(c1) != string(c2) || string(c1) == string(clientKey(k1, "aa:bb:cc:11:22:34")) {
		t.Fatal("client key must be stable per MAC and differ between MACs")
	}
	if got := maskMAC(mac); got != "aa:bb:cc:••:••:••" || strings.Contains(got, "11") {
		t.Fatalf("mask leaks the device part: %s", got)
	}
	if _, ok := normalizeMAC("aa-bb-cc-11-22-33"); !ok {
		t.Fatal("dash-separated MAC should parse")
	}
	if _, ok := normalizeMAC("aa:bb:cc:11:22:33:44:55"); ok {
		t.Fatal("8-octet address is not a MAC-48")
	}
}

func TestPollTracker(t *testing.T) {
	t.Parallel()
	var p pollTracker
	now := time.Now()
	if !p.due("a", now, time.Minute) {
		t.Fatal("never-polled AP should be due")
	}
	p.mark("a", now)
	if p.due("a", now.Add(30*time.Second), time.Minute) || !p.due("a", now.Add(time.Minute), time.Minute) {
		t.Fatal("AP should be due exactly one interval after its last poll")
	}
}

func TestParsePreamble(t *testing.T) {
	t.Parallel()
	out := "##leases\nAA:BB:CC:11:22:33 nishants-iphone\nde:ad:be:ef:00:01 <script>\n" +
		"##neigh\naa:bb:cc:11:22:33 192.168.1.50\nde:ad:be:ef:00:01 not-an-ip\nde:ad:be:ef:00:02 fe80::1\n" + sampleClients
	leases, neigh := parsePreamble(leaseSection(out))
	if len(leases) != 1 || leases["aa:bb:cc:11:22:33"] != "nishants-iphone" {
		t.Fatalf("unexpected leases: %v", leases)
	}
	if len(neigh) != 1 || neigh["aa:bb:cc:11:22:33"] != "192.168.1.50" {
		t.Fatalf("unexpected neighbours: %v", neigh)
	}
	for _, c := range parseWifiClients(out) {
		if c.Name != "" {
			t.Fatalf("parseWifiClients must not name clients, got %q for %s", c.Name, c.MAC)
		}
	}
	if l, n := parsePreamble(""); len(l) != 0 || len(n) != 0 {
		t.Fatal("empty output should have no side tables")
	}
}

func TestLeaseCacheNamesAcrossDevices(t *testing.T) {
	t.Parallel()
	var c leaseCache
	c.set("router", map[string]string{"aa:bb:cc:11:22:33": "nishants-iphone"})
	c.set("ap", nil)
	if got := c.lookup("aa:bb:cc:11:22:33"); got != "nishants-iphone" {
		t.Fatalf("lookup = %q", got)
	}
	if got := c.lookup("de:ad:be:ef:00:01"); got != "" {
		t.Fatalf("unknown MAC should have no name, got %q", got)
	}
	c.set("router", nil)
	if got := c.lookup("aa:bb:cc:11:22:33"); got != "" {
		t.Fatalf("a device that reports no leases must drop its names, got %q", got)
	}
}

// A busy AP's get_clients output is long (hostapd prints capabilities and counters per client);
// it must fit the operation's output limit and still parse every client.
func TestWifiClientsBusyAPFitsLimit(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("@@ hostapd.phy0-ap0\n{\n\t\"clients\": {\n")
	var pad strings.Builder // about 2 KB of per-client detail
	for k := 0; k < 80; k++ {
		fmt.Fprintf(&pad, "\t\t\t\"k%d\": 1234567890,\n", k)
	}
	pad.WriteString("\t\t\t\"last\": 0\n")
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&b, "\t\t\"aa:bb:cc:00:%02x:%02x\": {\n\t\t\t\"assoc\": true,\n\t\t\t\"signal\": -55,\n%s\t\t},\n", i/256, i%256, pad.String())
	}
	out := strings.TrimSuffix(b.String(), ",\n") + "\n\t}\n}\n"
	if len(out) <= 64*1024 {
		t.Fatalf("fixture should exceed the old 64 KB limit, got %d", len(out))
	}
	if len(out) > wifiClientsOperation.OutputLimit {
		t.Fatalf("a 120-client AP (%d bytes) exceeds the output limit %d", len(out), wifiClientsOperation.OutputLimit)
	}
	if got := len(parseWifiClients(out)); got != 120 {
		t.Fatalf("parsed %d clients, want 120", got)
	}
}

func TestPollTrackerStatus(t *testing.T) {
	t.Parallel()
	var p pollTracker
	p.setStatus("b", true, "", 3)
	p.setStatus("a", false, strings.Repeat("x", 500), 0)
	got := p.statuses()
	if len(got) != 2 || got[0].DeviceID != "a" || got[0].OK || len(got[0].Error) != pollErrorMax || got[1].Clients != 3 {
		t.Fatalf("unexpected statuses: %+v", got)
	}
}

func TestParsePreambleLeaseIPs(t *testing.T) {
	t.Parallel()
	out := "##leases\naa:bb:cc:11:22:33 phone\n##leaseips\naa:bb:cc:11:22:33 192.168.1.50\nde:ad:be:ef:00:01 192.168.1.51\nbad 1.2.3.4\n##neigh\nde:ad:be:ef:00:01 192.168.1.99\n@@ hostapd.x\n{}"
	leases, ips := parsePreamble(leaseSection(out))
	if leases["aa:bb:cc:11:22:33"] != "phone" || len(leases) != 1 {
		t.Fatalf("an address must never become a name: %v", leases)
	}
	if ips["aa:bb:cc:11:22:33"] != "192.168.1.50" || ips["de:ad:be:ef:00:01"] != "192.168.1.99" {
		t.Fatalf("lease addresses fill in, the neighbour table wins: %v", ips)
	}
}

func TestParseStaticHosts(t *testing.T) {
	t.Parallel()
	out := "##leases\naa:bb:cc:11:22:33 old-name\n##hosts\n" +
		"dhcp.lan=dhcp\ndhcp.@host[0]=host\ndhcp.@host[0].name='nas'\ndhcp.@host[0].mac='AA:BB:CC:11:22:33 de:ad:be:ef:00:01'\n" +
		"dhcp.@domain[0]=domain\ndhcp.@domain[0].name='ignored'\ndhcp.@domain[0].mac='aa:aa:aa:aa:aa:aa'\n" +
		"dhcp.@host[1]=host\ndhcp.@host[1].name='bad name!'\ndhcp.@host[1].mac='11:22:33:44:55:66'\n" +
		"dhcp.@host[2]=host\ndhcp.@host[2].name='tv'\ndhcp.@host[2].mac='22:22:22:22:22:22' '33:33:33:33:33:33'\n" +
		"##neigh\n@@ hostapd.x\n{}"
	got := parseStaticHosts(leaseSection(out))
	if len(got) != 4 || got["aa:bb:cc:11:22:33"] != "nas" || got["de:ad:be:ef:00:01"] != "nas" ||
		got["22:22:22:22:22:22"] != "tv" || got["33:33:33:33:33:33"] != "tv" {
		t.Fatalf("static hosts = %v", got)
	}
	if leases, _ := parsePreamble(leaseSection(out)); len(leases) != 1 || leases["aa:bb:cc:11:22:33"] != "old-name" {
		t.Fatalf("parsePreamble must leave host lines alone: %v", leases)
	}
}

// The wireless status appended after the hostapd sections must not become a fake AP section.
func TestParseWifiClientsIgnoresWirelessStatus(t *testing.T) {
	t.Parallel()
	out := sampleClients + "\n@@ wifi\n{\"radio0\":{\"config\":{\"band\":\"5g\"},\"interfaces\":[{\"ifname\":\"phy0-ap0\",\"config\":{\"ssid\":\"HomeWiFi\"}}]}}"
	got := parseWifiClients(out)
	if len(got) != len(parseWifiClients(sampleClients)) {
		t.Fatalf("wireless status changed the client list: %+v", got)
	}
	if labels := parseWifiLabels(out); labels["phy0-ap0"] != "HomeWiFi · 5 GHz" {
		t.Fatalf("wireless labels = %+v", labels)
	}
}

func TestIfaceLabels(t *testing.T) {
	t.Parallel()
	var c ifaceLabels
	c.set("ap1", nil) // a failed read must not erase a working label table
	if got := c.get("ap1", "phy0-ap0"); got != "" {
		t.Fatalf("empty set invented a label: %q", got)
	}
	c.set("ap1", map[string]string{"phy0-ap0": "HomeWiFi · 5 GHz"})
	if got := c.get("ap1", "phy0-ap0"); got != "HomeWiFi · 5 GHz" {
		t.Fatalf("label = %q", got)
	}
	if got := c.get("ap2", "phy0-ap0"); got != "" {
		t.Fatalf("another AP borrowed the label: %q", got)
	}
	c.set("ap1", map[string]string{}) // a successful read with no interfaces clears stale names
	if got := c.get("ap1", "phy0-ap0"); got != "" {
		t.Fatalf("empty read kept a stale label: %q", got)
	}
}

// The "##stations" block must end the "##neigh" section so station lines never read as table rows.
func TestParseSideTablesStopsAtStations(t *testing.T) {
	out := "##neigh\n192.168.2.10 aa:bb:cc:dd:ee:01\n##stations\nStation aa:bb:cc:dd:ee:02 (on wlan0)\n\tauthorized: yes\n"
	if got := parseSideTables(out); len(got.Neigh) != 0 {
		t.Fatalf("neigh = %v, want none", got.Neigh)
	}
}

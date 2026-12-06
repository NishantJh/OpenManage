package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/connections"
)

func TestParsePortProbeSend(t *testing.T) {
	cases := map[string]probeSend{
		"sent arping AA:BB:CC:00:00:01": {mac: "aa:bb:cc:00:00:01", method: "arping"},
		"sent ping aa:bb:cc:00:00:02":   {mac: "aa:bb:cc:00:00:02", method: "ping"},
		"nosender aa:bb:cc:00:00:03":    {mac: "aa:bb:cc:00:00:03", reason: "Install arping to use this check"},
		"sendfailed aa:bb:cc:00:00:04":  {mac: "aa:bb:cc:00:00:04", reason: "the frame could not be sent"},
		"noip aa:bb:cc:00:00:05":        {mac: "aa:bb:cc:00:00:05", reason: "the LAN bridge has no address"},
		"nobridge":                      {reason: "no LAN bridge"},
		"garbage":                       {reason: "the device gave no answer"},
		"sent arping not-a-mac":         {reason: "the device reported no usable bridge address"},
	}
	for out, want := range cases {
		if got := parsePortProbeSend(out); got != want {
			t.Errorf("%q = %+v, want %+v", out, got, want)
		}
	}
}

// Stock OpenWrt 25.12 has no arping and a BusyBox ping that rejects -b. The send command
// must therefore try the plain broadcast ping before the iputils -b form, and must keep the
// arping branch first for devices that have it.
func TestPortProbeSendOperationTriesBusyBoxPingFirst(t *testing.T) {
	t.Parallel()
	cmd := portProbeSendOperation.command
	arping := strings.Index(cmd, "command -v arping")
	busy := strings.Index(cmd, "ping -c 1 -W 1 -I $b 255.255.255.255")
	iputils := strings.Index(cmd, "ping -c 1 -W 1 -b -I $b 255.255.255.255")
	if arping < 0 || busy < 0 || iputils < 0 {
		t.Fatalf("send command lost a branch: %s", cmd)
	}
	if !(arping < busy && busy < iputils) {
		t.Fatalf("send command order is arping=%d busybox=%d iputils=%d", arping, busy, iputils)
	}
	if !strings.Contains(cmd, `echo "nosender $mac"`) {
		t.Fatal("send command must report a device with no sender")
	}
}

func TestParsePortProbeFDBShapes(t *testing.T) {
	out, _ := parsePortProbeFDBAndLLDP(`brport lan2 1
@@bridge br-lan
aa:bb:cc:00:00:01 dev lan1 master br-lan
aa:bb:cc:00:00:02 dev wlan0 self
aa:bb:cc:00:00:03 dev br-lan master br-lan permanent
01:00:5e:00:00:01 dev lan1 master br-lan
@@brctl br-lan
port no mac addr		is local?	ageing timer
  1	aa:bb:cc:00:00:04	no		0.00
  2	aa:bb:cc:00:00:05	yes		0.00
  9	aa:bb:cc:00:00:07	no		0.00
@@arl switch0
Port 1: MAC aa:bb:cc:00:00:06 VID 1
Port 2: MAC aa:bb:cc:00:00:01 VID 1
`)
	want := map[string]string{
		"aa:bb:cc:00:00:01": "lan1", // named bridge port; ARL ignored when bridge has real ports
		"aa:bb:cc:00:00:04": "lan2", // brctl port 1 mapped via brport
	}
	if len(out) != len(want) {
		t.Fatalf("FDB = %+v, want %+v", out, want)
	}
	for mac, port := range want {
		if out[mac] != port {
			t.Errorf("%s = %q, want %q (all %+v)", mac, out[mac], port, out)
		}
	}
}

func TestParsePortProbeFDBSwconfigFallback(t *testing.T) {
	t.Parallel()
	// When bridge fdb only sees the CPU/conduit port (e.g. eth0.1), swconfig ARL fills in
	// swN:<port> entries so they cannot collide with kernel interface names.
	conduitOnly, _ := parsePortProbeFDBAndLLDP(`conduit eth0
@@bridge br-lan
aa:bb:cc:00:00:01 dev eth0.1 master br-lan
@@arl switch0
Port 1: MAC aa:bb:cc:00:00:01 VID 1
Port 3: MAC aa:bb:cc:00:00:02 VID 1
`)
	want := map[string]string{
		"aa:bb:cc:00:00:01": "sw0:1",
		"aa:bb:cc:00:00:02": "sw0:3",
	}
	if len(conduitOnly) != len(want) {
		t.Fatalf("conduitOnly = %+v, want %+v", conduitOnly, want)
	}
	for mac, port := range want {
		if conduitOnly[mac] != port {
			t.Errorf("%s = %q, want %q", mac, conduitOnly[mac], port)
		}
	}

	// Non-br-lan bridge name is also filtered out of bridge fdb entries.
	customBridge, _ := parsePortProbeFDBAndLLDP(`brport lan3 2
@@bridge br-xyz
aa:bb:cc:00:00:10 dev br-xyz master br-xyz
aa:bb:cc:00:00:11 dev lan4 master br-xyz
@@brctl br-xyz
port no mac addr		is local?	ageing timer
  2	aa:bb:cc:00:00:12	no		0.00
  7	aa:bb:cc:00:00:13	no		0.00
`)
	if len(customBridge) != 2 || customBridge["aa:bb:cc:00:00:11"] != "lan4" || customBridge["aa:bb:cc:00:00:12"] != "lan3" {
		t.Fatalf("customBridge = %+v", customBridge)
	}
}

func TestPortProbeOperationsNonBrLanFallback(t *testing.T) {
	t.Parallel()
	for name, cmd := range map[string]string{
		"send": portProbeSendOperation.command,
		"fdb":  portProbeFDBOperation.command,
	} {
		if !strings.Contains(cmd, "/sys/class/net/br-*") || !strings.Contains(cmd, `$d/brif`) {
			t.Errorf("%s command missing br-* fallback: %s", name, cmd)
		}
	}
	if !strings.Contains(portProbeFDBOperation.command, `brport ${p##*/}`) {
		t.Errorf("fdb command missing brport emission: %s", portProbeFDBOperation.command)
	}
}

// probeFixture seeds a router and an AP with facts and a fake device side that answers both
// send and forwarding-table reads.
func probeFixture(t *testing.T) (*app, string, map[string]string) {
	t.Helper()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `UPDATE devices SET role='router' WHERE id=$1`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	macs := map[string]string{ids["AP1"]: "aa:bb:cc:00:01:01", ids["AP2"]: "aa:bb:cc:00:01:02"}
	for id, mac := range macs {
		if _, err := a.db.Exec(ctx, `INSERT INTO device_facts(device_id,mac,source) VALUES($1,$2,'test')`, id, mac); err != nil {
			t.Fatal(err)
		}
	}
	var userID string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role) VALUES('probe-admin','x','admin') RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	read := map[string]map[string]string{
		ids["AP1"]: {macs[ids["AP2"]]: "lan2"},
		ids["AP2"]: {macs[ids["AP1"]]: "lan1"},
	}
	a.probeDeps = &portProbeDeps{
		load: func(_ context.Context, id string) (deviceTarget, error) {
			return deviceTarget{ID: id}, nil
		},
		send: func(_ context.Context, target deviceTarget) (string, string, string) {
			return macs[target.ID], "arping", ""
		},
		fdb: func(_ context.Context, target deviceTarget) (map[string]string, error) {
			return read[target.ID], nil
		},
		now:  func() time.Time { return time.Unix(2000, 0) },
		wait: func(time.Duration) {},
	}
	return a, userID, ids
}

func probeRequest(a *app, userID string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/network/probe", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
	rec := httptest.NewRecorder()
	a.runPortProbe(rec, req)
	return rec
}

func TestPortProbeWritesProbeEvidenceLinksAndAudit(t *testing.T) {
	a, userID, ids := probeFixture(t)
	rec := probeRequest(a, userID)
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body)
	}
	var res portProbeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Probed != 2 || res.NotProbed != 0 || res.LinksUpdated == 0 {
		t.Fatalf("result = %+v", res)
	}
	var n int
	if err := a.db.QueryRow(context.Background(), `SELECT count(*) FROM network_link_evidence
		WHERE source='probe' AND child_id=$1 AND parent_id=$2 AND parent_port='lan2'`, ids["AP2"], ids["AP1"]).Scan(&n); err != nil || n != 1 {
		t.Fatalf("probe evidence = %d, %v", n, err)
	}
	var state, source string
	if err := a.db.QueryRow(context.Background(), `SELECT state,source FROM network_links
		WHERE child_kind='device' AND child_id=$1`, ids["AP2"]).Scan(&state, &source); err != nil {
		t.Fatal(err)
	}
	if state != linkInferred || source != connections.SourceProbe {
		t.Fatalf("link = %s %s", state, source)
	}
	var details string
	if err := a.db.QueryRow(context.Background(), `SELECT details::text FROM audit_events
		WHERE action='network.probe'`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(details), "aa:bb") || strings.Contains(strings.ToLower(details), "aa:cc") {
		t.Fatalf("audit details carry a MAC: %s", details)
	}
	// One run per five minutes.
	if again := probeRequest(a, userID); again.Code != http.StatusTooManyRequests || again.Header().Get("Retry-After") == "" {
		t.Fatalf("second run = %d %q", again.Code, again.Header().Get("Retry-After"))
	}
}

// A probe is evidence, never a user answer: a confirmed link stays exactly as the user set it,
// and a contradiction only changes its state to conflict for the existing ask card.
func TestPortProbeKeepsConfirmedAndMarksConflict(t *testing.T) {
	a, userID, ids := probeFixture(t)
	if _, err := a.db.Exec(context.Background(), `INSERT INTO network_links
		(child_kind,child_id,child_port,parent_kind,parent_id,parent_port,medium,state,confidence,source)
		VALUES('device',$1,'lan9','device',$2,'lan9','cable','confirmed',100,'wiring')`, ids["AP2"], ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	if rec := probeRequest(a, userID); rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body)
	}
	var state, parentPort, source string
	var confidence int
	if err := a.db.QueryRow(context.Background(), `SELECT state,parent_port,source,confidence FROM network_links
		WHERE child_kind='device' AND child_id=$1`, ids["AP2"]).Scan(&state, &parentPort, &source, &confidence); err != nil {
		t.Fatal(err)
	}
	if state != linkConflict || parentPort != "lan9" || source != "wiring" || confidence != connections.ConfidenceConflict {
		t.Fatalf("confirmed link = %s %s %s %d", state, parentPort, source, confidence)
	}
}

func TestPortProbeSkipsWithoutSender(t *testing.T) {
	a, userID, _ := probeFixture(t)
	a.probeDeps.send = func(context.Context, deviceTarget) (string, string, string) {
		return "", "", "Install arping to use this check"
	}
	rec := probeRequest(a, userID)
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body)
	}
	var res portProbeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Probed != 0 || res.NotProbed != 2 || res.LinksUpdated != 0 {
		t.Fatalf("result = %+v", res)
	}
	for _, d := range res.Devices {
		if d.Reason != "Install arping to use this check" {
			t.Fatalf("reason = %+v", d)
		}
	}
	var evidence, audits int
	_ = a.db.QueryRow(context.Background(), `SELECT count(*) FROM network_link_evidence WHERE source='probe'`).Scan(&evidence)
	_ = a.db.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE action='network.probe'`).Scan(&audits)
	if evidence != 0 || audits != 1 {
		t.Fatalf("evidence=%d audits=%d", evidence, audits)
	}
}

func TestPortProbeRefusesBusyDevice(t *testing.T) {
	a, userID, ids := probeFixture(t)
	if _, err := a.db.Exec(context.Background(), `INSERT INTO config_changes(device_id,setting,old_value,new_value,status)
		VALUES($1,'system.hostname','a','b','applying')`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	rec := probeRequest(a, userID)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "busy") {
		t.Fatalf("busy probe = %d %s", rec.Code, rec.Body)
	}
	var audits int
	_ = a.db.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE action='network.probe'`).Scan(&audits)
	if audits != 0 {
		t.Fatalf("a refused probe was audited %d times", audits)
	}
}

func TestPortProbeSendWithPeersAndLLDPParsing(t *testing.T) {
	t.Parallel()
	op := portProbeSendOperationWithPeers([]string{
		"192.168.1.2",
		"192.168.1.2",         // duplicate
		"192.168.1.3; rm -rf", // injection rejected
		"127.0.0.1",           // loopback rejected
		"224.0.0.1",           // multicast rejected
		"fe80::1",             // IPv6 rejected
		"192.168.1.4",
	})
	if !strings.Contains(op.command, "ping -c 1 -W 1 -I $b 192.168.1.2") ||
		!strings.Contains(op.command, "ping -c 1 -W 1 -I $b 192.168.1.4") {
		t.Fatalf("expected validated unicast peer pings, got:\n%s", op.command)
	}
	if strings.Contains(op.command, "rm -rf") || strings.Contains(op.command, "127.0.0.1") || strings.Contains(op.command, "224.0.0.1") {
		t.Fatalf("unsafe or disallowed peer IP leaked into command:\n%s", op.command)
	}
	if strings.Count(op.command, "192.168.1.2") != 1 {
		t.Fatalf("expected deduplicated peer IP, got:\n%s", op.command)
	}
	for name, script := range map[string]string{
		"sendWithPeers": op.command,
		"fdbWithLLDP":   portProbeFDBOperation.command,
	} {
		cmd := exec.Command("sh", "-n", "-c", script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s has invalid POSIX shell syntax: %v\n%s", name, err, out)
		}
	}

	raw := strings.Join([]string{
		"@@bridge br-lan",
		"aa:bb:cc:00:00:02 dev lan2 vlan 1 master br-lan",
		"@@lldp",
		lldpOnePeer,
	}, "\n")
	fdb, peers := parsePortProbeFDBAndLLDP(raw)
	if fdb["aa:bb:cc:00:00:02"] != "lan2" {
		t.Fatalf("fdb = %+v, want aa:bb:cc:00:00:02 -> lan2", fdb)
	}
	if len(peers) != 1 || peers[0].LocalPort != "eth0" || peers[0].PortID != "lan1" {
		t.Fatalf("peers = %+v, want 1 peer on eth0 -> lan1", peers)
	}

	// Verify probeConnections forwards peer IPs to sendPeers and records LLDP neighbours.
	var gotPeerIPs [][]string
	a := &app{}
	now := time.Now().UTC()
	devices := []portProbeDevice{
		{ID: "d1", Name: "Router", Role: "router", Address: "192.168.1.1"},
		{ID: "d2", Name: "AP1", Role: "access_point", Address: "192.168.1.2"},
	}
	res := a.probeConnections(context.Background(), devices, portProbeDeps{
		load: func(_ context.Context, id string) (deviceTarget, error) {
			return deviceTarget{ID: id}, nil
		},
		sendPeers: func(_ context.Context, target deviceTarget, peerIPs []string) (string, string, string) {
			gotPeerIPs = append(gotPeerIPs, peerIPs)
			if target.ID == "d1" {
				return "aa:bb:cc:00:00:01", "ping", ""
			}
			return "aa:bb:cc:00:00:02", "ping", ""
		},
		fdbAndLLDP: func(_ context.Context, target deviceTarget) (map[string]string, []lldpPeer, error) {
			if target.ID == "d1" {
				return map[string]string{"aa:bb:cc:00:00:02": "lan2"}, peers, nil
			}
			return map[string]string{"aa:bb:cc:00:00:01": "lan1"}, nil, nil
		},
		now:  func() time.Time { return now },
		wait: func(time.Duration) {},
	}, now)
	if len(gotPeerIPs) != 2 || len(gotPeerIPs[0]) != 1 || gotPeerIPs[0][0] != "192.168.1.2" || gotPeerIPs[1][0] != "192.168.1.1" {
		t.Fatalf("peerIPs = %+v, want each device to receive the other's IP", gotPeerIPs)
	}
	if len(res.lldpByID["d1"]) != 1 || res.lldpByID["d1"][0].LocalPort != "eth0" {
		t.Fatalf("lldpByID = %+v, want d1 LLDP peer on eth0", res.lldpByID)
	}
}

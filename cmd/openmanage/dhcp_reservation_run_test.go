package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// fakeRouter answers the fixed ubus commands of the reservation workflow with state: staged
// changes become live on `uci apply`, `uci rollback` restores the previous list, and
// lieAfterApply makes read-backs show the old list (a forced verification failure).
type fakeRouter struct {
	mu            sync.Mutex
	hosts         map[string]map[string]any
	backup        map[string]map[string]any
	pending       func(map[string]map[string]any)
	applied       bool
	confirmed     bool
	rolledBack    bool
	lieAfterApply bool
	calls         []string
	params        map[string]string
	ifaces        map[string]map[string]any
	// pools are the dhcp sections of type dhcp (phase I3b); poolBackup is their pre-apply copy.
	pools        map[string]map[string]any
	poolBackup   map[string]map[string]any
	pendingPools func(map[string]map[string]any)
	// pollOut answers the fixed client-poll command (lease and neighbour tables).
	pollOut string
}

func newFakeRouter() *fakeRouter {
	return &fakeRouter{params: map[string]string{}, ifaces: map[string]map[string]any{
		"lan": {".type": "interface", "proto": "static", "ipaddr": "192.168.1.1", "netmask": "255.255.255.0"},
	}, hosts: map[string]map[string]any{
		"cfg0a1b2c": {".type": "host", "name": "printer", "mac": "aa:bb:cc:00:00:01", "ip": "192.168.1.20"},
	}}
}

func cloneHosts(in map[string]map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for k, v := range in {
		c := map[string]any{}
		for ok, ov := range v {
			c[ok] = ov
		}
		out[k] = c
	}
	return out
}

func (f *fakeRouter) handle(cmd string, stdin []byte) (string, uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if cmd == wifiClientsOperation.command {
		f.calls = append(f.calls, "poll")
		return f.pollOut, 0
	}
	const pre, suf = "read -r p && ubus call ", ` "$p"`
	if !strings.HasPrefix(cmd, pre) || !strings.HasSuffix(cmd, suf) {
		return "", 127
	}
	name := strings.TrimSuffix(strings.TrimPrefix(cmd, pre), suf)
	f.calls = append(f.calls, name)
	f.params[name] = strings.TrimSpace(string(stdin))
	var p struct {
		Section string         `json:"section"`
		Name    string         `json:"name"`
		Type    string         `json:"type"`
		Values  map[string]any `json:"values"`
	}
	_ = json.Unmarshal(stdin, &p)
	switch name {
	case "session create":
		return `{"ubus_rpc_session":"sess1"}`, 0
	case "session grant", "session destroy":
		return "{}", 0
	case "uci get":
		if p.Type == "interface" {
			out, _ := json.Marshal(map[string]any{"values": f.ifaces})
			return string(out), 0
		}
		src, srcPools := f.hosts, f.pools
		if f.applied && f.lieAfterApply {
			src, srcPools = f.backup, f.poolBackup
		}
		if p.Type == "dhcp" {
			out, _ := json.Marshal(map[string]any{"values": srcPools})
			return string(out), 0
		}
		out, _ := json.Marshal(map[string]any{"values": src})
		return string(out), 0
	case "uci add":
		f.pending = func(h map[string]map[string]any) {
			h[p.Name] = map[string]any{".type": "host"}
			for k, v := range p.Values {
				h[p.Name][k] = v
			}
		}
		return `{"section":"` + p.Name + `"}`, 0
	case "uci set":
		if _, isPool := f.pools[p.Section]; isPool {
			f.pendingPools = func(h map[string]map[string]any) {
				for k, v := range p.Values {
					h[p.Section][k] = v
				}
			}
			return "{}", 0
		}
		f.pending = func(h map[string]map[string]any) {
			for k, v := range p.Values {
				h[p.Section][k] = v
			}
		}
		return "{}", 0
	case "uci delete":
		f.pending = func(h map[string]map[string]any) { delete(h, p.Section) }
		return "{}", 0
	case "uci apply":
		f.backup, f.poolBackup = cloneHosts(f.hosts), cloneHosts(f.pools)
		if f.pending != nil {
			f.pending(f.hosts)
		}
		if f.pendingPools != nil {
			f.pendingPools(f.pools)
		}
		f.pending, f.pendingPools = nil, nil
		f.applied = true
		return "{}", 0
	case "uci confirm":
		f.confirmed = true
		return "{}", 0
	case "uci rollback":
		f.hosts, f.pools, f.rolledBack = cloneHosts(f.backup), cloneHosts(f.poolBackup), true
		return "{}", 0
	}
	return "", 127
}

// startFakeRouterSSH serves handle over SSH and returns an opener that dials a fresh
// connection each time, like the workflow's fresh verification session.
func startFakeRouterSSH(t *testing.T, f *fakeRouter) func() (*deviceSession, error) {
	t.Helper()
	return startFakeSSH(t, f.handle)
}

// startFakeSSH serves any exec handler over SSH with a pinned host key.
// wrap, when given, wraps the server side of each connection.
func startFakeSSH(t *testing.T, handle func(cmd string, stdin []byte) (string, uint32), wrap ...func(net.Conn) net.Conn) func() (*deviceSession, error) {
	t.Helper()
	signer, _ := generatedSigner(t)
	hostSigner, _ := generatedSigner(t)
	config := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if bytes.Equal(key.Marshal(), signer.PublicKey().Marshal()) {
			return nil, nil
		}
		return nil, errors.New("unauthorized key")
	}}
	config.AddHostKey(hostSigner)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			for _, w := range wrap {
				conn = w(conn)
			}
			go func() {
				defer conn.Close()
				sconn, chans, reqs, err := ssh.NewServerConn(conn, config)
				if err != nil {
					return
				}
				defer sconn.Close()
				go ssh.DiscardRequests(reqs)
				for newCh := range chans {
					ch, chReqs, err := newCh.Accept()
					if err != nil {
						continue
					}
					go func() {
						defer ch.Close()
						for req := range chReqs {
							if req.Type != "exec" || len(req.Payload) < 4 {
								_ = req.Reply(false, nil)
								continue
							}
							_ = req.Reply(true, nil)
							stdin, _ := io.ReadAll(ch)
							out, code := handle(string(req.Payload[4:]), stdin)
							_, _ = ch.Write([]byte(out))
							status := make([]byte, 4)
							binary.BigEndian.PutUint32(status, code)
							_, _ = ch.SendRequest("exit-status", false, status)
							return
						}
					}()
				}
			}()
		}
	}()
	fp := ssh.FingerprintSHA256(hostSigner.PublicKey())
	addr := ln.Addr().String()
	return func() (*deviceSession, error) {
		client, err := dialPinnedSSH(context.Background(), addr, "root", signer, fp, time.Now().Add(5*time.Second))
		if err != nil {
			return nil, err
		}
		return watchDeviceSession(context.Background(), client), nil
	}
}

func readFake(t *testing.T, f *fakeRouter) []dhcpHost {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := json.Marshal(map[string]any{"values": f.hosts})
	hosts, err := parseDHCPHosts(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return hosts
}

var reservationRunKey = []byte("0123456789abcdef0123456789abcdef")

func TestReservationApplyAddEditRemoveOverSSH(t *testing.T) {
	fastApplyTiming(t)
	f := newFakeRouter()
	open := startFakeRouterSSH(t, f)
	snaps := 0
	deps := reservationDeps{open: open, snapshot: func(bool) string { snaps++; return "" }}
	digest := dhcpHostListDigest(reservationRunKey, readFake(t, f))

	// Add.
	add := reservationPlan{Op: "add", Section: "om_0011223344", New: &dhcpHostValues{Name: "cam", IP: "192.168.1.30", MACs: []string{"aa:bb:cc:00:00:09"}}}
	outcome, detail := runReservationOnDevice(deps, reservationRunKey, add, digest)
	if outcome != "applied" || !f.confirmed || f.rolledBack || snaps != 2 {
		t.Fatalf("add: %s %s confirmed=%v rolledBack=%v snaps=%d", outcome, detail, f.confirmed, f.rolledBack, snaps)
	}
	if got := f.params["uci add"]; got != `{"config":"dhcp","name":"om_0011223344","type":"host","ubus_rpc_session":"sess1","values":{"ip":"192.168.1.30","mac":"aa:bb:cc:00:00:09","name":"cam"}}` {
		t.Fatalf("uci add params = %s", got)
	}
	if got := f.params["session grant"]; !strings.Contains(got, `[["dhcp","read"],["dhcp","write"]]`) || strings.Contains(got, "network") {
		t.Fatalf("grant = %s", got)
	}
	if got := f.params["uci apply"]; got != `{"ubus_rpc_session":"sess1","rollback":true,"timeout":60}` && !strings.Contains(got, `"rollback":true`) {
		t.Fatalf("apply params = %s", got)
	}
	idx := func(name string) int {
		for i, c := range f.calls {
			if c == name {
				return i
			}
		}
		return -1
	}
	if !(idx("uci get") < idx("session create") && idx("session create") < idx("uci add") && idx("uci add") < idx("uci apply") && idx("uci apply") < idx("uci confirm")) {
		t.Fatalf("call order = %v", f.calls)
	}

	// Edit.
	f.confirmed, f.applied, f.calls = false, false, nil
	hosts := readFake(t, f)
	var old dhcpHostValues
	for _, h := range hosts {
		if h.Section == "om_0011223344" {
			old = h.dhcpHostValues
		}
	}
	edit := reservationPlan{Op: "edit", Section: "om_0011223344", Old: &old, New: &dhcpHostValues{Name: "cam2", IP: "192.168.1.31", MACs: []string{"aa:bb:cc:00:00:09", "aa:bb:cc:00:00:0a"}}}
	if outcome, detail = runReservationOnDevice(deps, reservationRunKey, edit, ""); outcome != "applied" {
		t.Fatalf("edit: %s %s", outcome, detail)
	}
	if got := f.params["uci set"]; !strings.Contains(got, `"section":"om_0011223344"`) || !strings.Contains(got, `"mac":"aa:bb:cc:00:00:09 aa:bb:cc:00:00:0a"`) {
		t.Fatalf("uci set params = %s", got)
	}

	// Remove.
	f.confirmed, f.applied = false, false
	cur := edit.New
	rm := reservationPlan{Op: "remove", Section: "om_0011223344", Old: cur}
	if outcome, detail = runReservationOnDevice(deps, reservationRunKey, rm, ""); outcome != "applied" {
		t.Fatalf("remove: %s %s", outcome, detail)
	}
	if got := f.params["uci delete"]; got != `{"config":"dhcp","section":"om_0011223344","ubus_rpc_session":"sess1"}` {
		t.Fatalf("uci delete params = %s", got)
	}
	if hosts := readFake(t, f); len(hosts) != 1 || hosts[0].Section != "cfg0a1b2c" {
		t.Fatalf("hosts after remove = %+v", hosts)
	}
}

func TestUndoRequestRemovesAnAppliedAddOverSSH(t *testing.T) {
	fastApplyTiming(t)
	f := newFakeRouter()
	deps := reservationDeps{open: startFakeRouterSSH(t, f), snapshot: func(bool) string { return "" }}
	added := dhcpHostValues{Name: "cam", IP: "192.168.1.30", MACs: []string{"aa:bb:cc:00:00:09"}}
	add := reservationPlan{Op: reservationOpAdd, Section: "om_0011223344", New: &added}
	if outcome, detail := runReservationOnDevice(deps, reservationRunKey, add, dhcpHostListDigest(reservationRunKey, readFake(t, f))); outcome != "applied" {
		t.Fatalf("add: %s %s", outcome, detail)
	}
	req, _, why := reservationUndoRequestFor(reservationStored{Op: reservationOpAdd, Section: "om_0011223344"}, reservationSecret{New: &added})
	if why != "" || req.Op != reservationOpRemove || req.Section != "om_0011223344" {
		t.Fatalf("undo request = %+v %q", req, why)
	}
	f.confirmed, f.applied = false, false
	if outcome, detail := runReservationOnDevice(deps, reservationRunKey, reservationPlan{Op: req.Op, Section: req.Section, Old: &added}, ""); outcome != "applied" {
		t.Fatalf("undo remove: %s %s", outcome, detail)
	}
	if hosts := readFake(t, f); len(hosts) != 1 || hosts[0].Section != "cfg0a1b2c" {
		t.Fatalf("hosts after undo = %+v", hosts)
	}
}

func TestReservationVerifyFailureRollsBack(t *testing.T) {
	fastApplyTiming(t)
	f := newFakeRouter()
	f.lieAfterApply = true // the fresh session cannot see the new section
	open := startFakeRouterSSH(t, f)
	digest := dhcpHostListDigest(reservationRunKey, readFake(t, f))
	add := reservationPlan{Op: "add", Section: "om_0011223344", New: &dhcpHostValues{IP: "192.168.1.30", MACs: []string{"aa:bb:cc:00:00:09"}}}
	outcome, detail := runReservationOnDevice(reservationDeps{open: open, snapshot: func(bool) string { return "" }}, reservationRunKey, add, digest)
	if outcome != "rolled_back" || f.confirmed || !f.rolledBack || !strings.Contains(detail, "did not read back") {
		t.Fatalf("%s %s confirmed=%v rolledBack=%v", outcome, detail, f.confirmed, f.rolledBack)
	}
	f.lieAfterApply = false
	for _, h := range readFake(t, f) {
		if h.Section == "om_0011223344" {
			t.Fatal("section survived the rollback")
		}
	}
}

func TestReservationStaleStopsBeforeStaging(t *testing.T) {
	f := newFakeRouter()
	open := startFakeRouterSSH(t, f)
	old := dhcpHostValues{Name: "printer", IP: "192.168.1.20", MACs: []string{"aa:bb:cc:00:00:01"}}
	f.hosts["cfg0a1b2c"]["ip"] = "192.168.1.25" // changed after the preview
	edit := reservationPlan{Op: "edit", Section: "cfg0a1b2c", Old: &old, New: &dhcpHostValues{Name: "printer", IP: "192.168.1.26", MACs: old.MACs}}
	outcome, detail := runReservationOnDevice(reservationDeps{open: open, snapshot: func(bool) string { return "" }}, reservationRunKey, edit, "")
	if outcome != "failed" || !strings.Contains(detail, "changed since the preview") {
		t.Fatalf("%s %s", outcome, detail)
	}
	for _, c := range f.calls {
		if c != "uci get" {
			t.Fatalf("staged something despite staleness: %v", f.calls)
		}
	}
	// A new conflicting reservation that appeared after an add preview is also stale.
	f2 := newFakeRouter()
	open2 := startFakeRouterSSH(t, f2)
	digest := dhcpHostListDigest(reservationRunKey, readFake(t, f2))
	f2.hosts["other"] = map[string]any{".type": "host", "ip": "192.168.1.30", "mac": "aa:bb:cc:00:00:55"}
	add := reservationPlan{Op: "add", Section: "om_0011223344", New: &dhcpHostValues{IP: "192.168.1.30", MACs: []string{"aa:bb:cc:00:00:09"}}}
	if outcome, _ = runReservationOnDevice(reservationDeps{open: open2, snapshot: func(bool) string { return "" }}, reservationRunKey, add, digest); outcome != "failed" || len(f2.calls) != 1 {
		t.Fatalf("outcome %s calls %v", outcome, f2.calls)
	}
}

func TestReservationSnapshotFailureStopsEverything(t *testing.T) {
	f := newFakeRouter()
	open := startFakeRouterSSH(t, f)
	rm := reservationPlan{Op: "remove", Section: "cfg0a1b2c", Old: &dhcpHostValues{Name: "printer", IP: "192.168.1.20", MACs: []string{"aa:bb:cc:00:00:01"}}}
	outcome, _ := runReservationOnDevice(reservationDeps{open: open, snapshot: func(bool) string { return "boom" }}, reservationRunKey, rm, "")
	if outcome != "failed" || len(f.calls) != 0 {
		t.Fatalf("%s %v", outcome, f.calls)
	}
}

func TestReservationApplyRevalidatesLANSubnet(t *testing.T) {
	fastApplyTiming(t)
	plan := reservationPlan{Op: "add", Section: "om_0011223344", New: &dhcpHostValues{IP: "192.168.1.30", MACs: []string{"aa:bb:cc:00:00:09"}}}
	run := func(f *fakeRouter) (string, string) {
		digest := dhcpHostListDigest(reservationRunKey, readFake(t, f))
		return runReservationOnDevice(reservationDeps{open: startFakeRouterSSH(t, f), snapshot: func(bool) string { return "" }}, reservationRunKey, plan, digest)
	}
	moved := newFakeRouter()
	moved.ifaces["lan"]["ipaddr"] = "10.0.0.1"
	outcome, detail := run(moved)
	if outcome != "failed" || detail != reservationLANChangedDetail {
		t.Fatalf("%s %s", outcome, detail)
	}
	for _, c := range moved.calls {
		if c != "uci get" {
			t.Fatalf("staged despite a changed LAN: %v", moved.calls)
		}
	}
	listed := newFakeRouter() // ipaddr as a CIDR list, still containing the address
	listed.ifaces["lan"]["ipaddr"] = []string{"192.168.1.1/24"}
	delete(listed.ifaces["lan"], "netmask")
	if outcome, detail = run(listed); outcome != "applied" {
		t.Fatalf("list form: %s %s", outcome, detail)
	}
	routerAddr := newFakeRouter()
	routerAddr.ifaces["lan"]["ipaddr"] = "192.168.1.30"
	if outcome, _ = run(routerAddr); outcome != "failed" {
		t.Fatalf("address became the router's: %s", outcome)
	}
	if outcome, detail = run(newFakeRouter()); outcome != "applied" {
		t.Fatalf("unchanged: %s %s", outcome, detail)
	}
}

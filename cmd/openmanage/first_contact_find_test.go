package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

type fakeFCHost struct {
	addr                 string
	fingerprint          string
	mu                   sync.Mutex
	authorized           map[string]ssh.PublicKey
	commands             []string
	authPublicKeys       []string
	authAttempts         atomic.Int32
	tcpConnections       atomic.Int32
	factsOutput          string
	passwordOnly         string
	noClientAuth         bool
	rejectVerifyKey      string
	failRemove           bool
	failReadBack         bool
	keepSetupKeyOnRemove bool
}

func newFakeFCHost(t *testing.T, factsOutput string, authorizedLines ...string) *fakeFCHost {
	t.Helper()
	return newFakeFCHostWithOpts(t, factsOutput, false, false, "", authorizedLines...)
}

func newFakeFCHostWithOpts(t *testing.T, factsOutput string, withRSA, noClientAuth bool, passwordOnly string, authorizedLines ...string) *fakeFCHost {
	t.Helper()
	h := &fakeFCHost{
		authorized:   map[string]ssh.PublicKey{},
		factsOutput:  factsOutput,
		passwordOnly: passwordOnly,
		noClientAuth: noClientAuth,
	}
	for _, line := range authorizedLines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil {
			t.Fatalf("parse authorized key: %v", err)
		}
		h.authorized[line] = pub
	}
	hostSigner, _ := generatedSigner(t)
	config := &ssh.ServerConfig{NoClientAuth: noClientAuth}
	if passwordOnly != "" {
		config.PasswordCallback = func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if string(p) == passwordOnly {
				return nil, nil
			}
			return nil, errors.New("bad password")
		}
	} else if !noClientAuth {
		config.PublicKeyCallback = func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			h.authAttempts.Add(1)
			raw := key.Marshal()
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.rejectVerifyKey != "" {
				if pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(h.rejectVerifyKey)); err == nil && bytes.Equal(pub.Marshal(), raw) {
					return nil, errors.New("rejected verify key")
				}
			}
			for line, want := range h.authorized {
				if bytes.Equal(want.Marshal(), raw) {
					return &ssh.Permissions{Extensions: map[string]string{"key_line": line}}, nil
				}
			}
			return nil, errors.New("unauthorized key")
		}
	}
	config.AddHostKey(hostSigner)
	if withRSA {
		rk, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		rs, err := ssh.NewSignerFromKey(rk)
		if err != nil {
			t.Fatal(err)
		}
		config.AddHostKey(rs)
	}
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
			h.tcpConnections.Add(1)
			go func() {
				defer conn.Close()
				sconn, chans, reqs, err := ssh.NewServerConn(conn, config)
				if err != nil {
					return
				}
				defer sconn.Close()
				go ssh.DiscardRequests(reqs)
				usedKey := ""
				if sconn.Permissions != nil {
					usedKey = sconn.Permissions.Extensions["key_line"]
				}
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
							n := int(binary.BigEndian.Uint32(req.Payload[:4]))
							cmd := string(req.Payload[4:])
							if len(cmd) > n {
								cmd = cmd[:n]
							}
							stdin, _ := io.ReadAll(ch)
							out, code := h.exec(cmd, stdin, usedKey)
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
	h.addr = ln.Addr().String()
	h.fingerprint = ssh.FingerprintSHA256(hostSigner.PublicKey())
	return h
}

func (h *fakeFCHost) exec(cmd string, stdin []byte, usedKey string) (string, uint32) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.commands = append(h.commands, cmd)
	if usedKey != "" {
		h.authPublicKeys = append(h.authPublicKeys, usedKey)
	}
	switch cmd {
	case firstContactFactsCommand:
		return h.factsOutput, 0
	case installKeyCommand:
		line := strings.TrimSpace(string(stdin))
		pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil {
			return "", 1
		}
		h.authorized[line] = pub
		return "", 0
	case removeKeyCommand:
		if h.failRemove {
			return "rm failed", 1
		}
		line := strings.TrimSpace(string(stdin))
		if !h.keepSetupKeyOnRemove {
			delete(h.authorized, line)
		}
		return "", 0
	case readAuthorizedKeysCommand:
		if h.failReadBack {
			return "", 1
		}
		var lines []string
		for line := range h.authorized {
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n") + "\n", 0
	default:
		return "", 127
	}
}

func (h *fakeFCHost) hasKey(line string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.authorized[strings.TrimSpace(line)]
	return ok
}

func (h *fakeFCHost) keyCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.authorized)
}

func (h *fakeFCHost) recordedCommands() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, len(h.commands))
	copy(out, h.commands)
	return out
}

func (m *firstContactScanManager) set(runID string, found []firstContactFound) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureMap()
	st, ok := m.byID[runID]
	if !ok {
		st = &firstContactRunState{triedHosts: map[string]bool{}}
		m.byID[runID] = st
	}
	st.found = cloneFirstContactFound(found)
}

func (m *firstContactScanManager) wait() {
	m.wg.Wait()
}

func TestFirstContactScanHosts(t *testing.T) {
	hosts, err := firstContactScanHosts("192.168.1.0/24")
	if err != nil || len(hosts) != 254 {
		t.Fatalf("hosts = %d, err = %v", len(hosts), err)
	}
	if hosts[0] != "192.168.1.1" || hosts[len(hosts)-1] != "192.168.1.254" {
		t.Fatalf("range = %s .. %s", hosts[0], hosts[len(hosts)-1])
	}
	hosts, err = firstContactScanHosts("10.0.0.0/23")
	if err != nil || len(hosts) != 510 {
		t.Fatalf("/23 hosts = %d, err = %v", len(hosts), err)
	}
	for _, bad := range []string{"10.0.0.0/22", "8.8.8.0/24", "not-a-subnet", "192.168.1.1"} {
		if _, err := firstContactScanHosts(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestParseFirstContactFacts(t *testing.T) {
	out := "##mac\nAA:BB:CC:11:22:33\n" +
		"##hostname\nOM-AP-abcdef\n" +
		"##board\n{\"model\":{\"name\":\"Netgear AX23\"}}\n" +
		"##ubus\n{\"model\":\"ignored\"}\n" +
		"##lease\n{\"ipv4-address\":[{\"address\":\"192.168.1.37\",\"mask\":24}]}\n"
	got := parseFirstContactFacts("192.168.1.1", []byte(out), "SHA256:test")
	if got.MAC != "aa:bb:cc:11:22:33" || got.Hostname != "OM-AP-abcdef" ||
		got.Model != "Netgear AX23" || got.Address != "192.168.1.37" || got.HostKeyFingerprint != "SHA256:test" {
		t.Fatalf("facts = %+v", got)
	}
	// Missing sections are skipped, and a public lease address is not used.
	got = parseFirstContactFacts("192.168.1.1", []byte("##mac\nnot-a-mac\n##lease\n{\"ipv4-address\":[{\"address\":\"8.8.8.8\"}]}\n"), "")
	if got.MAC != "" || got.Address != "192.168.1.1" {
		t.Fatalf("malformed facts = %+v", got)
	}
}

func TestFirstContactFindCache(t *testing.T) {
	var c firstContactScanManager
	c.set("run", []firstContactFound{{MAC: "aa:bb:cc:11:22:33", Address: "192.168.1.37"}})
	if f, ok := c.get("run", "AA:BB:CC:11:22:33"); !ok || f.Address != "192.168.1.37" {
		t.Fatalf("cache = %+v ok=%v", f, ok)
	}
	if _, ok := c.get("run", "aa:bb:cc:00:00:00"); ok {
		t.Fatal("a different MAC must not match")
	}
	if _, ok := c.get("other", "aa:bb:cc:11:22:33"); ok {
		t.Fatal("a different run must not match")
	}
}

func TestFirstContactResolveSubnet(t *testing.T) {
	if got := firstContactResolveSubnet("10.10.0.0/24", []string{"192.168.1.0/24"}, []string{"172.16.0.5"}); got != "10.10.0.0/24" {
		t.Fatalf("explicit subnet lost: %q", got)
	}
	if got := firstContactResolveSubnet("", []string{"192.168.50.0/24"}, []string{"10.0.0.5"}); got != "192.168.50.0/24" {
		t.Fatalf("AP subnet lost: %q", got)
	}
	if got := firstContactResolveSubnet("", nil, []string{"10.0.0.5"}); got != "10.0.0.0/24" {
		t.Fatalf("device /24 lost: %q", got)
	}
	if got := firstContactResolveSubnet("", nil, []string{"8.8.8.8", "bad"}); got != "" {
		t.Fatalf("invalid device addrs yielded %q", got)
	}
}

func TestFirstContactFindIgnoresRemoteAddrAndReturnsNeedSubnet(t *testing.T) {
	const runID = "11111111-1111-4111-8111-111111111111"
	_, privPEM, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	a := &app{
		firstContactDeps: &firstContactDeps{
			loadRun: func(_ context.Context, id string) (firstContactRun, []byte, error) {
				return firstContactRun{ID: id, AddressMode: "follow", ExpiresAt: time.Now().Add(time.Hour)}, append([]byte(nil), privPEM...), nil
			},
			networkHints: func(context.Context) ([]string, []string) { return nil, nil },
		},
	}
	req := attentionTestRequest(http.MethodPost, "/api/first-contact/find", "u1", roleAdmin, `{"setup_run_id":"`+runID+`"}`)
	req.RemoteAddr = "172.17.0.1:54321"
	rec := httptest.NewRecorder()
	a.firstContactFindHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp firstContactFindResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Fallback != "need_subnet" || len(resp.Found) != 0 {
		t.Fatalf("RemoteAddr must be ignored and yield need_subnet; got %+v", resp)
	}
}

func TestFirstContactFindRoutesAreDarkWhileLocked(t *testing.T) {
	if apOnlyUnlocked {
		t.Skip("gate is unlocked; the routes are expected")
	}
	var paths []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		paths = append(paths, pattern)
	})
	for _, p := range paths {
		if strings.Contains(p, "/api/first-contact/find") || strings.Contains(p, "/api/first-contact/adopt") {
			t.Fatalf("locked gate registered %s", p)
		}
	}
}

func TestFirstContactFindAsyncOneMatchAndPoll(t *testing.T) {
	const runID = "22222222-2222-4222-8222-222222222222"
	privPEM, pubLine, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	host := newFakeFCHost(t, "##mac\nAA:BB:CC:11:22:33\n##hostname\nOM-AP-222222\n##board\n{\"model\":{\"name\":\"Archer AX23\"}}\n##lease\n{\"ipv4-address\":[{\"address\":\"192.168.1.37\"}]}\n", pubLine)

	gate := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-gate:
		default:
			close(gate)
		}
	})
	var auditMu sync.Mutex
	var audits []map[string]any
	zeroPace := time.Duration(0)
	var gatedOnce atomic.Bool
	a := &app{
		firstContactDeps: &firstContactDeps{
			scanPace: &zeroPace,
			targetAddr: func(ip string) (string, bool) {
				if ip == "192.168.1.37" {
					if !gatedOnce.Swap(true) {
						<-gate
					}
					return host.addr, true
				}
				return "", false
			},
			loadRun: func(_ context.Context, id string) (firstContactRun, []byte, error) {
				return firstContactRun{ID: id, AddressMode: "follow", PublicKey: pubLine, ExpiresAt: time.Now().Add(time.Hour)}, append([]byte(nil), privPEM...), nil
			},
			audit: func(_ context.Context, _, action, _, _ string, details map[string]any) {
				auditMu.Lock()
				audits = append(audits, map[string]any{"action": action, "details": details})
				auditMu.Unlock()
			},
		},
	}

	callFind := func() firstContactFindResponse {
		req := attentionTestRequest(http.MethodPost, "/api/first-contact/find", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","subnet":"192.168.1.0/24"}`)
		rec := httptest.NewRecorder()
		a.firstContactFindHandler(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("find status=%d body=%s", rec.Code, rec.Body.String())
		}
		var resp firstContactFindResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp
	}

	first := callFind()
	if first.Done {
		t.Fatalf("first POST must return immediately with done=false: %+v", first)
	}
	pollWhileRunning := callFind()
	if pollWhileRunning.Done {
		t.Fatalf("in-flight poll must return done=false without starting overlapping scan: %+v", pollWhileRunning)
	}

	close(gate)
	a.firstContactScans.wait()

	done := callFind()
	if !done.Done || done.Fallback != "" || len(done.Found) != 1 {
		t.Fatalf("final poll = %+v", done)
	}
	f := done.Found[0]
	if f.Address != "192.168.1.37" || f.MAC != "aa:bb:cc:11:22:33" || f.Hostname != "OM-AP-222222" || f.Model != "Archer AX23" || f.HostKeyFingerprint != host.fingerprint {
		t.Fatalf("found = %+v", f)
	}
	if host.authAttempts.Load() != 1 {
		t.Fatalf("host authAttempts = %d, want 1", host.authAttempts.Load())
	}
	for _, cmd := range host.recordedCommands() {
		if cmd != firstContactFactsCommand {
			t.Fatalf("find wrote unexpected command %q", cmd)
		}
	}
	auditMu.Lock()
	defer auditMu.Unlock()
	if len(audits) != 1 || audits[0]["action"] != "first_contact.find" {
		t.Fatalf("audits = %+v", audits)
	}
	rawAudit, _ := json.Marshal(audits)
	if strings.Contains(string(rawAudit), pubLine) || strings.Contains(string(rawAudit), "PRIVATE KEY") {
		t.Fatalf("audit leaked key material: %s", rawAudit)
	}
}

func TestFirstContactFindTwoMatchesAndAdoptChosen(t *testing.T) {
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	const runID = "33333333-3333-4333-8333-333333333333"
	privPEM, pubLine, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	host1 := newFakeFCHost(t, "##mac\nAA:BB:CC:11:22:33\n##hostname\nOM-AP-1\n##lease\n{\"ipv4-address\":[{\"address\":\"192.168.1.37\"}]}\n", pubLine)
	host2 := newFakeFCHost(t, "##mac\nAA:BB:CC:11:22:44\n##hostname\nOM-AP-2\n##lease\n{\"ipv4-address\":[{\"address\":\"192.168.1.38\"}]}\n", pubLine)

	var auditMu sync.Mutex
	var audits []map[string]any
	var deletedRun bool
	zeroPace := time.Duration(0)
	a := &app{
		firstContactDeps: &firstContactDeps{
			scanPace: &zeroPace,
			targetAddr: func(ip string) (string, bool) {
				switch ip {
				case "192.168.1.37":
					return host1.addr, true
				case "192.168.1.38":
					return host2.addr, true
				default:
					return "", false
				}
			},
			loadRun: func(_ context.Context, id string) (firstContactRun, []byte, error) {
				if deletedRun {
					return firstContactRun{}, nil, errFirstContactRunExpired
				}
				return firstContactRun{ID: id, AddressMode: "follow", PublicKey: pubLine, ExpiresAt: time.Now().Add(time.Hour)}, append([]byte(nil), privPEM...), nil
			},
			deleteRun: func(_ context.Context, _ string) {
				deletedRun = true
			},
			macExists: func(context.Context, string) (bool, error) { return false, nil },
			storeAdopted: func(_ context.Context, _ string, req bootstrapRequest, _ []byte, _ string, follow bool) (device, error) {
				if !follow || req.Address != "192.168.1.38" || req.ExpectedFingerprint != host2.fingerprint {
					return device{}, errors.New("unexpected adopt request")
				}
				return device{ID: "dddddddd-dddd-4ddd-8ddd-dddddddddddd", Name: req.Name, Address: req.Address, Role: req.Role, HasKey: true}, nil
			},
			audit: func(_ context.Context, _, action, _, _ string, details map[string]any) {
				auditMu.Lock()
				audits = append(audits, map[string]any{"action": action, "details": details})
				auditMu.Unlock()
			},
		},
	}

	rec := httptest.NewRecorder()
	a.firstContactFindHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/find", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","subnet":"192.168.1.0/24"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("find status=%d", rec.Code)
	}
	a.firstContactScans.wait()
	rec = httptest.NewRecorder()
	a.firstContactFindHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/find", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","subnet":"192.168.1.0/24"}`))
	var foundResp firstContactFindResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &foundResp); err != nil {
		t.Fatal(err)
	}
	if !foundResp.Done || len(foundResp.Found) != 2 {
		t.Fatalf("expected 2 matches, got %+v", foundResp)
	}

	// Adopt host2 only.
	rec = httptest.NewRecorder()
	a.firstContactAdoptHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/adopt", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","mac":"AA:BB:CC:11:22:44"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("adopt status=%d body=%s", rec.Code, rec.Body.String())
	}
	var adoptResp firstContactAdoptResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &adoptResp); err != nil {
		t.Fatal(err)
	}
	if adoptResp.Warning != "" || adoptResp.Address != "192.168.1.38" {
		t.Fatalf("adoptResp = %+v", adoptResp)
	}
	if !deletedRun {
		t.Fatal("run should be deleted after adopt")
	}
	if host2.hasKey(pubLine) {
		t.Fatal("setup key must be removed from adopted host after adopt")
	}
	if host2.keyCount() != 1 {
		t.Fatalf("adopted host should retain only the permanent management key, count=%d", host2.keyCount())
	}
	// Verify removeKeyCommand and readAuthorizedKeysCommand ran over the NEW management key, not setup key.
	host2.mu.Lock()
	var sawRemoveWithMgmt, sawReadBackWithMgmt bool
	for i, cmd := range host2.commands {
		if i < len(host2.authPublicKeys) && host2.authPublicKeys[i] != pubLine {
			if cmd == removeKeyCommand {
				sawRemoveWithMgmt = true
			}
			if cmd == readAuthorizedKeysCommand {
				sawReadBackWithMgmt = true
			}
		}
	}
	host2.mu.Unlock()
	if !sawRemoveWithMgmt || !sawReadBackWithMgmt {
		t.Fatalf("setup key removal (%v) and read-back (%v) must use the new management-key session", sawRemoveWithMgmt, sawReadBackWithMgmt)
	}
	// host1 was not adopted, so it stays untouched.
	if !host1.hasKey(pubLine) || host1.keyCount() != 1 {
		t.Fatal("unchosen host must not be modified")
	}
	rawAudit, _ := json.Marshal(audits)
	if strings.Contains(string(rawAudit), pubLine) || strings.Contains(string(rawAudit), "PRIVATE KEY") {
		t.Fatalf("audit leaked key text: %s", rawAudit)
	}
}

func TestFirstContactFindWrongKeySingleTryPasswordAndManagedSkipped(t *testing.T) {
	const runID = "44444444-4444-4444-8444-444444444444"
	oldGap := firstContactScanRetryGap
	firstContactScanRetryGap = time.Hour // this test checks the cached result, not the retry
	t.Cleanup(func() { firstContactScanRetryGap = oldGap })
	privPEM, pubLine, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	_, otherPubLine, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}

	wrongKeyMultiHost := newFakeFCHostWithOpts(t, "##mac\naa:bb:cc:00:00:10\n", true, false, "", otherPubLine)
	passwordHost := newFakeFCHostWithOpts(t, "##mac\naa:bb:cc:00:00:11\n", false, false, "secret")
	noAuthHost := newFakeFCHostWithOpts(t, "##mac\naa:bb:cc:00:00:12\n", false, true, "")
	managedHost := newFakeFCHost(t, "##mac\naa:bb:cc:00:00:13\n", pubLine)

	zeroPace := time.Duration(0)
	a := &app{
		firstContactDeps: &firstContactDeps{
			scanPace: &zeroPace,
			managedAddrs: func(context.Context) map[string]bool {
				return map[string]bool{"192.168.1.13": true}
			},
			targetAddr: func(ip string) (string, bool) {
				switch ip {
				case "192.168.1.10":
					return wrongKeyMultiHost.addr, true
				case "192.168.1.11":
					return passwordHost.addr, true
				case "192.168.1.12":
					return noAuthHost.addr, true
				case "192.168.1.13":
					return managedHost.addr, true
				default:
					return "", false
				}
			},
			loadRun: func(_ context.Context, id string) (firstContactRun, []byte, error) {
				return firstContactRun{ID: id, AddressMode: "follow", PublicKey: pubLine, ExpiresAt: time.Now().Add(time.Hour)}, append([]byte(nil), privPEM...), nil
			},
		},
	}

	req := attentionTestRequest(http.MethodPost, "/api/first-contact/find", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","subnet":"192.168.1.0/24"}`)
	rec := httptest.NewRecorder()
	a.firstContactFindHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	a.firstContactScans.wait()
	// Pretend the rescan window is over so the finished pass is returned as is.
	a.firstContactScans.mu.Lock()
	a.firstContactScans.byID[runID].firstStart = time.Now().Add(-2 * firstContactRescanWindow)
	a.firstContactScans.mu.Unlock()

	rec = httptest.NewRecorder()
	a.firstContactFindHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/find", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","subnet":"192.168.1.0/24"}`))
	var resp firstContactFindResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Done || len(resp.Found) != 0 || resp.Fallback != "type_address" {
		t.Fatalf("resp = %+v", resp)
	}
	if wrongKeyMultiHost.authAttempts.Load() != 1 {
		t.Fatalf("wrong-key multi-algo host authAttempts = %d, want strictly 1", wrongKeyMultiHost.authAttempts.Load())
	}
	if managedHost.tcpConnections.Load() != 0 || managedHost.authAttempts.Load() != 0 {
		t.Fatalf("already-managed IP should be skipped completely: tcp=%d auth=%d", managedHost.tcpConnections.Load(), managedHost.authAttempts.Load())
	}

	// Scanning a wider /23 in the same run must STILL not re-try auth on 192.168.1.10.
	rec = httptest.NewRecorder()
	a.firstContactFindHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/find", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","subnet":"192.168.0.0/23"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("second subnet status=%d", rec.Code)
	}
	a.firstContactScans.wait()
	if wrongKeyMultiHost.authAttempts.Load() != 1 {
		t.Fatalf("same host retried in same run: authAttempts = %d, want 1", wrongKeyMultiHost.authAttempts.Load())
	}
}

func TestFirstContactFindRetriesEmptyPassAndFindsLateDevice(t *testing.T) {
	const runID = "88888888-8888-4888-8888-888888888888"
	privPEM, pubLine, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	_, otherPubLine, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	late := newFakeFCHost(t, "##mac\naa:bb:cc:00:00:37\n", pubLine)
	wrongKey := newFakeFCHostWithOpts(t, "##mac\naa:bb:cc:00:00:38\n", true, false, "", otherPubLine)

	var lateCalls atomic.Int32
	zeroPace := time.Duration(0)
	oldGap := firstContactScanRetryGap
	firstContactScanRetryGap = 0
	t.Cleanup(func() { firstContactScanRetryGap = oldGap })

	a := &app{
		firstContactDeps: &firstContactDeps{
			scanPace: &zeroPace,
			targetAddr: func(ip string) (string, bool) {
				switch ip {
				case "192.168.1.37":
					if lateCalls.Add(1) == 1 {
						return "", false // not plugged in during the first pass
					}
					return late.addr, true
				case "192.168.1.38":
					return wrongKey.addr, true
				default:
					return "", false
				}
			},
			loadRun: func(_ context.Context, id string) (firstContactRun, []byte, error) {
				return firstContactRun{ID: id, AddressMode: "follow", PublicKey: pubLine, ExpiresAt: time.Now().Add(time.Hour)}, append([]byte(nil), privPEM...), nil
			},
		},
	}

	find := func() firstContactFindResponse {
		rec := httptest.NewRecorder()
		a.firstContactFindHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/find", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","subnet":"192.168.1.0/24"}`))
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
		var resp firstContactFindResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp
	}

	if resp := find(); resp.Done {
		t.Fatalf("first pass must be running: %+v", resp)
	}
	a.firstContactScans.wait()
	if resp := find(); resp.Done || len(resp.Found) != 0 {
		t.Fatalf("second pass must start after an empty pass: %+v", resp)
	}
	a.firstContactScans.wait()
	resp := find()
	if !resp.Done || len(resp.Found) != 1 || resp.Found[0].MAC != "aa:bb:cc:00:00:37" {
		t.Fatalf("late device not found: %+v", resp)
	}
	if lateCalls.Load() != 2 {
		t.Fatalf("late host target calls = %d, want 2", lateCalls.Load())
	}
	if wrongKey.authAttempts.Load() != 1 {
		t.Fatalf("wrong-key host authAttempts = %d, want 1", wrongKey.authAttempts.Load())
	}
}

func TestFirstContactFindSlash23CapAndFakeClockPacing(t *testing.T) {
	const runID = "55555555-5555-4555-8555-555555555555"
	privPEM, pubLine, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	var clockMu sync.Mutex
	fakeNow := time.Unix(1000, 0)
	var sleeps []time.Duration
	a := &app{
		firstContactDeps: &firstContactDeps{
			now: func() time.Time {
				clockMu.Lock()
				defer clockMu.Unlock()
				return fakeNow
			},
			sleep: func(_ context.Context, d time.Duration) bool {
				clockMu.Lock()
				defer clockMu.Unlock()
				sleeps = append(sleeps, d)
				fakeNow = fakeNow.Add(d)
				return true
			},
			targetAddr: func(string) (string, bool) { return "", false },
			loadRun: func(_ context.Context, id string) (firstContactRun, []byte, error) {
				return firstContactRun{ID: id, AddressMode: "follow", PublicKey: pubLine, ExpiresAt: fakeNow.Add(time.Hour)}, append([]byte(nil), privPEM...), nil
			},
		},
	}

	// /22 must be refused.
	rec := httptest.NewRecorder()
	a.firstContactFindHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/find", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","subnet":"10.0.0.0/22"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("/22 should fail with 400, got %d %s", rec.Code, rec.Body.String())
	}

	// /23 scans 510 hosts at 50ms (20/s) pace.
	rec = httptest.NewRecorder()
	a.firstContactFindHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/find", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","subnet":"10.0.0.0/23"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("/23 status=%d body=%s", rec.Code, rec.Body.String())
	}
	a.firstContactScans.wait()

	clockMu.Lock()
	gotSleeps := len(sleeps)
	firstSleep := sleeps[0]
	elapsed := fakeNow.Sub(time.Unix(1000, 0))
	clockMu.Unlock()
	if gotSleeps != firstContactScanMax || firstSleep != 50*time.Millisecond || elapsed != 510*50*time.Millisecond {
		t.Fatalf("sleeps=%d pace=%v elapsed=%v", gotSleeps, firstSleep, elapsed)
	}

	// Also verify 90 s window caps a slower scan on the fake clock.
	const runID2 = "55555555-5555-4555-8555-555555555556"
	slowPace := 500 * time.Millisecond
	clockMu.Lock()
	fakeNow = time.Unix(2000, 0)
	sleeps = nil
	clockMu.Unlock()
	a.firstContactDeps.scanPace = &slowPace
	rec = httptest.NewRecorder()
	a.firstContactFindHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/find", "u1", roleAdmin, `{"setup_run_id":"`+runID2+`","subnet":"10.0.0.0/23"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("window cap status=%d", rec.Code)
	}
	a.firstContactScans.wait()
	clockMu.Lock()
	cappedSleeps := len(sleeps)
	clockMu.Unlock()
	if cappedSleeps != 180 { // 90s / 500ms = 180 hosts
		t.Fatalf("90s window should stop at 180 hosts, scanned %d", cappedSleeps)
	}
}

func TestFirstContactFindExpiredRunPruned(t *testing.T) {
	const expiredID = "66666666-6666-4666-8666-666666666666"
	var m firstContactScanManager
	now := time.Unix(1000, 0)
	_, _, started := m.beginScan(expiredID, "192.168.1.0/24", now.Add(-time.Second), now)
	if !started {
		t.Fatal("expected start")
	}
	m.finish(expiredID, now)
	m.pruneExpired(now)
	if _, ok := m.byID[expiredID]; ok {
		t.Fatal("expired run state must be pruned from memory")
	}

	a := &app{
		firstContactDeps: &firstContactDeps{
			loadRun: func(context.Context, string) (firstContactRun, []byte, error) {
				return firstContactRun{}, nil, errFirstContactRunExpired
			},
		},
	}
	rec := httptest.NewRecorder()
	a.firstContactFindHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/find", "u1", roleAdmin, `{"setup_run_id":"`+expiredID+`","subnet":"192.168.1.0/24"}`))
	if rec.Code != http.StatusConflict {
		t.Fatalf("expired run status=%d, want 409", rec.Code)
	}
}

func TestFirstContactAdoptRollbackConflictAndWarning(t *testing.T) {
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	privPEM, pubLine, err := generateManagementKey()
	if err != nil {
		t.Fatal(err)
	}
	const runID = "77777777-7777-4777-8777-777777777777"
	const mac = "aa:bb:cc:11:22:55"

	t.Run("verify failure removes installed management key", func(t *testing.T) {
		lnHost := startRollbackFakeHost(t, pubLine)
		a := &app{
			firstContactDeps: &firstContactDeps{
				targetAddr: func(string) (string, bool) { return lnHost.addr, true },
				loadRun: func(_ context.Context, id string) (firstContactRun, []byte, error) {
					return firstContactRun{ID: id, AddressMode: "follow", PublicKey: pubLine, ExpiresAt: time.Now().Add(time.Hour)}, append([]byte(nil), privPEM...), nil
				},
				macExists: func(context.Context, string) (bool, error) { return false, nil },
			},
		}
		a.firstContactScans.set(runID, []firstContactFound{{Address: "192.168.1.50", MAC: mac, HostKeyFingerprint: lnHost.fingerprint}})

		rec := httptest.NewRecorder()
		a.firstContactAdoptHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/adopt", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","mac":"`+mac+`"}`))
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("verify fail status=%d body=%s", rec.Code, rec.Body.String())
		}
		if !lnHost.installed.Load() || !lnHost.removed.Load() {
			t.Fatalf("expected install (%v) and rollback remove (%v)", lnHost.installed.Load(), lnHost.removed.Load())
		}
	})

	t.Run("store conflict returns 409 device_exists and rolls back key", func(t *testing.T) {
		host := newFakeFCHost(t, "", pubLine)
		a := &app{
			firstContactDeps: &firstContactDeps{
				targetAddr: func(string) (string, bool) { return host.addr, true },
				loadRun: func(_ context.Context, id string) (firstContactRun, []byte, error) {
					return firstContactRun{ID: id, AddressMode: "follow", PublicKey: pubLine, ExpiresAt: time.Now().Add(time.Hour)}, append([]byte(nil), privPEM...), nil
				},
				macExists: func(context.Context, string) (bool, error) { return false, nil },
				storeAdopted: func(context.Context, string, bootstrapRequest, []byte, string, bool) (device, error) {
					return device{}, errDeviceAddressTaken
				},
			},
		}
		a.firstContactScans.set(runID, []firstContactFound{{Address: "192.168.1.50", MAC: mac, HostKeyFingerprint: host.fingerprint}})

		rec := httptest.NewRecorder()
		a.firstContactAdoptHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/adopt", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","mac":"`+mac+`"}`))
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"device_exists"`) {
			t.Fatalf("conflict status=%d body=%s", rec.Code, rec.Body.String())
		}
		if host.keyCount() != 1 || !host.hasKey(pubLine) {
			t.Fatalf("management key must be removed on conflict rollback, leaving only setup key; count=%d", host.keyCount())
		}
	})

	t.Run("duplicate MAC in device_facts returns 409 device_mac_exists", func(t *testing.T) {
		host := newFakeFCHost(t, "", pubLine)
		a := &app{
			firstContactDeps: &firstContactDeps{
				targetAddr: func(string) (string, bool) { return host.addr, true },
				loadRun: func(_ context.Context, id string) (firstContactRun, []byte, error) {
					return firstContactRun{ID: id, AddressMode: "follow", PublicKey: pubLine, ExpiresAt: time.Now().Add(time.Hour)}, append([]byte(nil), privPEM...), nil
				},
				macExists: func(context.Context, string) (bool, error) { return true, nil },
			},
		}
		a.firstContactScans.set(runID, []firstContactFound{{Address: "192.168.1.50", MAC: mac, HostKeyFingerprint: host.fingerprint}})
		rec := httptest.NewRecorder()
		a.firstContactAdoptHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/adopt", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","mac":"`+mac+`"}`))
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"device_mac_exists"`) {
			t.Fatalf("duplicate MAC status=%d body=%s", rec.Code, rec.Body.String())
		}
		if len(host.recordedCommands()) != 0 {
			t.Fatal("duplicate MAC must be refused before SSH key install")
		}
	})

	t.Run("keep_existing re-adopts the old record instead of inserting", func(t *testing.T) {
		host := newFakeFCHost(t, "", pubLine)
		oldID := "77777777-7777-4777-8777-777777777777"
		var reAdoptedID string
		storeCalled := false
		a := &app{
			firstContactDeps: &firstContactDeps{
				targetAddr: func(string) (string, bool) { return host.addr, true },
				loadRun: func(_ context.Context, id string) (firstContactRun, []byte, error) {
					return firstContactRun{ID: id, AddressMode: "follow", PublicKey: pubLine, ExpiresAt: time.Now().Add(time.Hour)}, append([]byte(nil), privPEM...), nil
				},
				deleteRun: func(context.Context, string) {},
				macDevice: func(context.Context, string) (macDeviceRef, bool, error) {
					return macDeviceRef{ID: oldID, Name: "hall-ap", Address: "192.168.2.9"}, true, nil
				},
				storeAdopted: func(context.Context, string, bootstrapRequest, []byte, string, bool) (device, error) {
					storeCalled = true
					return device{}, nil
				},
				reAdopt: func(_ context.Context, _, id string, req bootstrapRequest, _ []byte, _ string, _ bool) (device, error) {
					reAdoptedID = id
					return device{ID: id, Name: "hall-ap", Address: req.Address, Role: req.Role, HasKey: true}, nil
				},
				audit: func(context.Context, string, string, string, string, map[string]any) {},
			},
		}
		a.firstContactScans.set(runID, []firstContactFound{{Address: "192.168.1.50", MAC: mac, HostKeyFingerprint: host.fingerprint}})
		rec := httptest.NewRecorder()
		a.firstContactAdoptHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/adopt", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","mac":"`+mac+`","keep_existing":true}`))
		if rec.Code != http.StatusCreated || reAdoptedID != oldID || storeCalled {
			t.Fatalf("re-adopt status=%d id=%q store=%v body=%s", rec.Code, reAdoptedID, storeCalled, rec.Body.String())
		}
	})

	t.Run("setup key removal or read-back failure emits warning in response, audit, and activity", func(t *testing.T) {
		host := newFakeFCHost(t, "", pubLine)
		host.keepSetupKeyOnRemove = true // removal command exits 0, but read-back still sees setup key!
		devID := "88888888-8888-4888-8888-888888888888"
		var audits []map[string]any
		a := &app{
			firstContactDeps: &firstContactDeps{
				targetAddr: func(string) (string, bool) { return host.addr, true },
				loadRun: func(_ context.Context, id string) (firstContactRun, []byte, error) {
					return firstContactRun{ID: id, AddressMode: "follow", PublicKey: pubLine, ExpiresAt: time.Now().Add(time.Hour)}, append([]byte(nil), privPEM...), nil
				},
				deleteRun: func(context.Context, string) {},
				macExists: func(context.Context, string) (bool, error) { return false, nil },
				storeAdopted: func(_ context.Context, _ string, req bootstrapRequest, _ []byte, _ string, _ bool) (device, error) {
					return device{ID: devID, Name: req.Name, Address: req.Address, Role: req.Role, HasKey: true}, nil
				},
				audit: func(_ context.Context, _, action, _, _ string, details map[string]any) {
					audits = append(audits, map[string]any{"action": action, "details": details})
				},
			},
		}
		a.firstContactScans.set(runID, []firstContactFound{{Address: "192.168.1.50", MAC: mac, HostKeyFingerprint: host.fingerprint}})
		rec := httptest.NewRecorder()
		a.firstContactAdoptHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/adopt", "u1", roleAdmin, `{"setup_run_id":"`+runID+`","mac":"`+mac+`"}`))
		if rec.Code != http.StatusCreated {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
		var resp firstContactAdoptResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Warning == "" {
			t.Fatal("expected non-empty warning when read-back still finds setup key")
		}
		if len(audits) != 1 || audits[0]["details"].(map[string]any)["warning"] == nil {
			t.Fatalf("expected audit warning, got %+v", audits)
		}
		entries := deviceActivity.since(devID, 0)
		foundWarn := false
		for _, e := range entries {
			if e.Status == "error" && e.Error != "" {
				foundWarn = true
			}
		}
		if !foundWarn {
			t.Fatalf("expected deviceActivity warning entry, got %+v", entries)
		}
	})
}

type rollbackFakeHost struct {
	addr        string
	fingerprint string
	installed   atomic.Bool
	removed     atomic.Bool
}

func startRollbackFakeHost(t *testing.T, setupPubLine string) *rollbackFakeHost {
	t.Helper()
	setupPub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(setupPubLine))
	if err != nil {
		t.Fatal(err)
	}
	h := &rollbackFakeHost{}
	hostSigner, _ := generatedSigner(t)
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(key.Marshal(), setupPub.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("verify denied")
		},
	}
	cfg.AddHostKey(hostSigner)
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
			go func() {
				defer conn.Close()
				sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				defer sc.Close()
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					ch, reqs, err := nc.Accept()
					if err != nil {
						continue
					}
					go func() {
						defer ch.Close()
						for req := range reqs {
							if req.Type != "exec" || len(req.Payload) < 4 {
								_ = req.Reply(false, nil)
								continue
							}
							_ = req.Reply(true, nil)
							cmd := string(req.Payload[4:])
							_, _ = io.ReadAll(ch)
							if cmd == installKeyCommand {
								h.installed.Store(true)
							} else if cmd == removeKeyCommand {
								h.removed.Store(true)
							}
							_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
							return
						}
					}()
				}
			}()
		}
	}()
	h.addr = ln.Addr().String()
	h.fingerprint = ssh.FingerprintSHA256(hostSigner.PublicKey())
	return h
}

func TestFirstContactAdoptDBUpsertsMACAndRefusesDuplicate(t *testing.T) {
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	var userID string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role) VALUES('adopt-admin','x','admin') RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	run, err := a.getOrCreateFirstContactRun(ctx, userID, "ap", "follow")
	if err != nil {
		t.Fatal(err)
	}
	_, privPEM, err := a.loadFirstContactRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	zeroBytes(privPEM)

	host := newFakeFCHost(t, "##mac\nAA:BB:CC:99:88:77\n##hostname\nOM-AP-adopt\n", run.PublicKey)
	a.firstContactDeps = &firstContactDeps{
		targetAddr: func(string) (string, bool) { return host.addr, true },
	}
	a.firstContactScans.set(run.ID, []firstContactFound{{
		Address:            "192.168.1.77",
		MAC:                "aa:bb:cc:99:88:77",
		Hostname:           "OM-AP-adopt",
		HostKeyFingerprint: host.fingerprint,
	}})

	rec := httptest.NewRecorder()
	a.firstContactAdoptHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/adopt", userID, roleAdmin, `{"setup_run_id":"`+run.ID+`","mac":"aa:bb:cc:99:88:77"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("adopt status=%d body=%s", rec.Code, rec.Body.String())
	}
	var adopted device
	if err := json.Unmarshal(rec.Body.Bytes(), &adopted); err != nil {
		t.Fatal(err)
	}
	var mac, mode string
	if err := a.db.QueryRow(ctx, `SELECT mac FROM device_facts WHERE device_id=$1`, adopted.ID).Scan(&mac); err != nil || mac != "aa:bb:cc:99:88:77" {
		t.Fatalf("device_facts mac=%q err=%v", mac, err)
	}
	if err := a.db.QueryRow(ctx, `SELECT address_mode FROM devices WHERE id=$1`, adopted.ID).Scan(&mode); err != nil || mode != "follow" {
		t.Fatalf("address_mode=%q err=%v", mode, err)
	}

	// Second run trying to adopt the same MAC must return 409 device_mac_exists.
	run2, err := a.getOrCreateFirstContactRun(ctx, userID, "ap", "follow")
	if err != nil {
		t.Fatal(err)
	}
	a.firstContactScans.set(run2.ID, []firstContactFound{{
		Address: "192.168.1.78", MAC: "aa:bb:cc:99:88:77", HostKeyFingerprint: host.fingerprint,
	}})
	rec = httptest.NewRecorder()
	a.firstContactAdoptHandler(rec, attentionTestRequest(http.MethodPost, "/api/first-contact/adopt", userID, roleAdmin, `{"setup_run_id":"`+run2.ID+`","mac":"aa:bb:cc:99:88:77"}`))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"device_mac_exists"`) {
		t.Fatalf("duplicate MAC status=%d body=%s", rec.Code, rec.Body.String())
	}
}

// A finished pass with nothing found starts another one while the person is still plugging
// the AP in, keeps the tried-host set, and stops after the rescan window.
func TestFirstContactScanRescansUntilFoundOrWindowEnds(t *testing.T) {
	const id = "77777777-7777-4777-8777-777777777777"
	var m firstContactScanManager
	t0 := time.Unix(5000, 0)
	exp := t0.Add(time.Hour)
	if _, _, started := m.beginScan(id, "192.168.1.0/24", exp, t0); !started {
		t.Fatal("first pass must start")
	}
	m.markTried(id, "192.168.1.9")
	m.finish(id, t0)
	// Nothing found, still inside the window: a new pass starts, tried hosts are kept.
	if _, _, started := m.beginScan(id, "192.168.1.0/24", exp, t0.Add(10*time.Second)); !started {
		t.Fatal("a second pass must start while nothing is found")
	}
	if m.markTried(id, "192.168.1.9") {
		t.Fatal("a tried host must not get a second login attempt")
	}
	m.addFound(id, firstContactFound{MAC: "aa:bb:cc:11:22:33", Address: "192.168.1.37"})
	m.finish(id, t0.Add(10*time.Second))
	// Found: the result is returned, no new pass.
	if resp, _, started := m.beginScan(id, "192.168.1.0/24", exp, t0.Add(20*time.Second)); started || !resp.Done || len(resp.Found) != 1 {
		t.Fatalf("found result must be returned as is: started=%v resp=%+v", started, resp)
	}
	const id2 = "88888888-8888-4888-8888-888888888888"
	if _, _, started := m.beginScan(id2, "192.168.1.0/24", exp, t0); !started {
		t.Fatal("first pass must start")
	}
	m.finish(id2, t0)
	if _, _, started := m.beginScan(id2, "192.168.1.0/24", exp, t0.Add(firstContactRescanWindow+time.Second)); started {
		t.Fatal("no new pass after the rescan window")
	}
}

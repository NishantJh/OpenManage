package main

import (
	"context"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

func TestPooledSessionReusesOneLoginAndRecovers(t *testing.T) {
	signer, _ := generatedSigner(t)
	addr, fp := startExecSSHServer(t, signer.PublicKey(), map[string]fakeCommand{"ok": {output: "fine"}})
	host, port, _ := net.SplitHostPort(addr)
	old := sshPoolPort
	sshPoolPort = port
	t.Cleanup(func() { sshPoolPort = old })
	target := deviceTarget{ID: "d1", Address: host, Username: "root", Fingerprint: fp, signer: signer}
	ctx := context.Background()
	op := readOperation("ok", "ok", "ok")

	s1, err := openPooledDeviceSession(ctx, target, 5e9)
	if err != nil {
		t.Fatal(err)
	}
	if r := s1.run(op); r.Status != "ok" {
		t.Fatalf("run: %+v", r)
	}
	first := s1.client
	s1.Close()
	s2, err := openPooledDeviceSession(ctx, target, 5e9)
	if err != nil {
		t.Fatal(err)
	}
	if s2.client != first {
		t.Fatal("second poll opened a new login")
	}
	// Peer drops the link: the next command logs in once more instead of failing.
	_ = first.Close()
	if r := s2.run(op); r.Status != "ok" {
		t.Fatalf("after drop: %+v", r)
	}
	if s2.client == first {
		t.Fatal("expected a fresh connection after the drop")
	}
	s2.Close()
	s2.pool.shut()
}

// countingProxy forwards TCP to dst and counts accepted connections (one per SSH login).
func countingProxy(t *testing.T, dst string) (string, *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	n := &atomic.Int32{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			up, err := net.Dial("tcp", dst)
			if err != nil {
				_ = c.Close()
				continue
			}
			go func() { _, _ = io.Copy(up, c); _ = up.Close() }()
			go func() { _, _ = io.Copy(c, up); _ = c.Close() }()
		}
	}()
	return ln.Addr().String(), n
}

func TestPooledPollsLogInOnceWhereFreshPollsLogInEachTime(t *testing.T) {
	signer, _ := generatedSigner(t)
	addr, fp := startExecSSHServer(t, signer.PublicKey(), map[string]fakeCommand{"ok": {output: "fine"}})
	paddr, logins := countingProxy(t, addr)
	host, port, _ := net.SplitHostPort(paddr)
	old := sshPoolPort
	sshPoolPort = port
	t.Cleanup(func() { sshPoolPort = old })
	target := deviceTarget{ID: "d2", Address: host, Username: "root", Fingerprint: fp, signer: signer}
	op := readOperation("ok", "ok", "ok")
	for i := 0; i < 5; i++ {
		s, err := openPooledDeviceSession(context.Background(), target, 5e9)
		if err != nil {
			t.Fatal(err)
		}
		if r := s.run(op); r.Status != "ok" {
			t.Fatalf("poll %d: %+v", i, r)
		}
		s.Close()
	}
	if got := logins.Load(); got != 1 {
		t.Fatalf("5 pooled polls made %d logins, want 1", got)
	}
	poolKey := poolKeyFor(target)
	sshPool.mu.Lock()
	c := sshPool.conns[poolKey]
	sshPool.mu.Unlock()
	c.shut()
	// Fresh sessions (writes, key checks) still log in every time.
	before := logins.Load()
	for i := 0; i < 3; i++ {
		client, err := dialPinnedSSH(context.Background(), paddr, "root", signer, fp, time.Now().Add(5*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		_ = client.Close()
	}
	if got := logins.Load() - before; got != 3 {
		t.Fatalf("fresh dials made %d logins, want 3", got)
	}
}

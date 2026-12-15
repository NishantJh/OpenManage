package main

import (
	"context"
	"net"
	"testing"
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

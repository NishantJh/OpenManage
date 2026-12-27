package main

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"
)

// freezeProxy forwards to addr. While gate is held, nothing from the device reaches
// the app, which is what a stuck command looks like: dropbear does not answer a
// channel close until the process exits.
func freezeProxy(t *testing.T, addr string, gate *sync.Mutex) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		in, err := ln.Accept()
		if err != nil {
			return
		}
		out, err := net.Dial("tcp", addr)
		if err != nil {
			return
		}
		t.Cleanup(func() { in.Close(); out.Close() })
		go func() {
			buf := make([]byte, 4096)
			for {
				n, err := in.Read(buf)
				if n > 0 {
					_, _ = out.Write(buf[:n])
				}
				if err != nil {
					return
				}
			}
		}()
		buf := make([]byte, 4096)
		for {
			n, err := out.Read(buf)
			gate.Lock()
			if n > 0 {
				_, _ = in.Write(buf[:n])
			}
			gate.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return ln.Addr().String()
}

// One stuck command must not hold the caller past its time limit, or one stuck
// device holds the monitoring batch (and every other device) with it.
func TestRunGivesUpOnStuckCommand(t *testing.T) {
	t.Parallel()
	signer, _ := generatedSigner(t)
	addr, fp := startExecSSHServer(t, signer.PublicKey(), map[string]fakeCommand{
		"stuck": {delay: 30 * time.Second}, "ok": {output: "fine"},
	})
	var gate sync.Mutex
	client, err := dialPinnedSSH(context.Background(), freezeProxy(t, addr, &gate), "root", signer, fp, time.Now().Add(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	s := watchDeviceSession(context.Background(), client)
	t.Cleanup(s.Close)
	op := func(command string) operation {
		o := readOperation(command, command, command)
		o.Timeout = 500 * time.Millisecond
		return o
	}

	done := make(chan operationResult, 1)
	go func() { done <- s.run(op("stuck")) }()
	time.Sleep(200 * time.Millisecond) // the command is running
	gate.Lock()
	var got operationResult
	select {
	case got = <-done:
		gate.Unlock()
	case <-time.After(10 * time.Second):
		gate.Unlock()
		t.Fatal("stuck command held the caller past its time limit")
	}
	if got.Status != "error" || got.Error != "command timed out" {
		t.Fatalf("got %q %q", got.Status, got.Error)
	}
	if next := s.run(op("ok")); next.Status != "ok" || next.Output != "fine" {
		t.Fatalf("session unusable after a stuck command: %+v", next)
	}
}

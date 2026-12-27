package main

import (
	"net"
	"sync/atomic"
	"testing"
	"time"
)

type mutedConn struct {
	net.Conn
	muted *atomic.Bool
}

func (c mutedConn) Write(p []byte) (int, error) {
	if c.muted.Load() {
		return len(p), nil // the device never hears the channel close
	}
	return c.Conn.Write(p)
}

// A device whose command never ends (and never answers a channel close) must still be let go
// at the operation's own limit, not at the request's.
func TestOperationTimeoutEndsAHungCommand(t *testing.T) {
	old := operationCloseGrace
	operationCloseGrace = 100 * time.Millisecond
	t.Cleanup(func() { operationCloseGrace = old })
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	var muted atomic.Bool
	open := startFakeSSH(t, func(string, []byte) (string, uint32) {
		muted.Store(true)
		<-release
		return "", 0
	}, func(c net.Conn) net.Conn { return mutedConn{c, &muted} })
	s, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	done := make(chan operationResult, 1)
	go func() {
		done <- s.execute(operation{Name: "hang", Class: operationRead, command: "x", Timeout: 200 * time.Millisecond, OutputLimit: 1024}, nil)
	}()
	select {
	case res := <-done:
		if res.Error != "command timed out" {
			t.Fatalf("error = %q", res.Error)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("command still waiting long after its limit")
	}
}

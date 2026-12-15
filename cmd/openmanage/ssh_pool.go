package main

import (
	"context"
	"net"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Pooled SSH for periodic read pollers. A fresh login per poll writes 2-3 dropbear lines to
// the device's 64 KiB syslog ring (monitor 15 s, internet health 1 min, clients 5 min, ...),
// which pushes out radar and crash lines. Pollers share one long-lived, pinned connection per
// device and open a new channel per command instead. Writes, enrolment and key checks keep
// using openDeviceSession (a fresh login), so they never trust a stale connection.
const (
	sshPoolIdle       = 10 * time.Minute // close a connection nobody used for this long
	sshPoolMaxAge     = time.Hour        // re-login hourly so a removed key or changed password is noticed
	sshPoolKeepalive  = 30 * time.Second // detects a dead peer without logging a login
	sshPoolKeepaliveT = 10 * time.Second
)

// sshPoolPort is a var only so tests can point at a local server.
var sshPoolPort = "22"

type sshPoolKey struct{ addr, user, hostFP, keyFP string }

type pooledConn struct {
	key      sshPoolKey
	client   *ssh.Client
	mu       sync.Mutex // guards refs, lastUse, closed
	refs     int
	lastUse  time.Time
	born     time.Time
	closed   bool
	stopOnce sync.Once
	stop     chan struct{}
}

var sshPool = struct {
	mu    sync.Mutex
	conns map[sshPoolKey]*pooledConn
	dial  map[sshPoolKey]*sync.Mutex
}{conns: map[sshPoolKey]*pooledConn{}, dial: map[sshPoolKey]*sync.Mutex{}}

func poolKeyFor(t deviceTarget) sshPoolKey {
	k := sshPoolKey{addr: net.JoinHostPort(t.Address, sshPoolPort), user: t.Username, hostFP: t.Fingerprint}
	if t.signer != nil {
		k.keyFP = ssh.FingerprintSHA256(t.signer.PublicKey())
	}
	return k
}

func (c *pooledConn) shut() {
	c.stopOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.mu.Unlock()
		close(c.stop)
		_ = c.client.Close()
		sshPool.mu.Lock()
		if sshPool.conns[c.key] == c {
			delete(sshPool.conns, c.key)
		}
		sshPool.mu.Unlock()
	})
}

func (c *pooledConn) watch() {
	t := time.NewTicker(sshPoolKeepalive)
	defer t.Stop()
	for {
		select {
		case <-c.stop:
			return
		case <-t.C:
		}
		c.mu.Lock()
		idle := c.refs == 0 && (time.Since(c.lastUse) > sshPoolIdle || time.Since(c.born) > sshPoolMaxAge)
		c.mu.Unlock()
		if idle {
			c.shut()
			return
		}
		res := make(chan error, 1)
		go func() {
			_, _, err := c.client.SendRequest("keepalive@openssh.com", true, nil)
			res <- err
		}()
		select {
		case err := <-res:
			if err != nil {
				c.shut()
				return
			}
		case <-time.After(sshPoolKeepaliveT):
			c.shut()
			return
		case <-c.stop:
			return
		}
	}
}

// acquire returns a live pooled connection, dialling at most once per device at a time.
func acquirePooled(ctx context.Context, target deviceTarget, timeout time.Duration) (*pooledConn, error) {
	key := poolKeyFor(target)
	sshPool.mu.Lock()
	dm := sshPool.dial[key]
	if dm == nil {
		dm = &sync.Mutex{}
		sshPool.dial[key] = dm
	}
	sshPool.mu.Unlock()
	dm.Lock()
	defer dm.Unlock()

	sshPool.mu.Lock()
	c := sshPool.conns[key]
	sshPool.mu.Unlock()
	if c != nil {
		c.mu.Lock()
		if !c.closed {
			c.refs++
			c.lastUse = time.Now()
			c.mu.Unlock()
			return c, nil
		}
		c.mu.Unlock()
	}
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	// The dial must outlive this poll's context so the next poll can reuse it.
	client, err := dialPinnedSSH(ctx, key.addr, target.Username, target.signer, target.Fingerprint, deadline)
	if err != nil {
		return nil, err
	}
	c = &pooledConn{key: key, client: client, refs: 1, lastUse: time.Now(), born: time.Now(), stop: make(chan struct{})}
	sshPool.mu.Lock()
	sshPool.conns[key] = c
	sshPool.mu.Unlock()
	go func() { _ = client.Wait(); c.shut() }()
	go c.watch()
	return c, nil
}

func (c *pooledConn) release() {
	c.mu.Lock()
	if c.refs > 0 {
		c.refs--
	}
	c.lastUse = time.Now()
	c.mu.Unlock()
}

// openPooledDeviceSession is openDeviceSession for periodic read pollers: it reuses one
// pinned connection per device. Use it only for reads. Never for writes or credential checks.
func openPooledDeviceSession(ctx context.Context, target deviceTarget, timeout time.Duration) (*deviceSession, error) {
	c, err := acquirePooled(ctx, target, timeout)
	if err != nil {
		return nil, err
	}
	return &deviceSession{client: c.client, done: make(chan struct{}), deviceID: target.ID, ctx: ctx,
		pool: c, target: target, timeout: timeout}, nil
}

// reconnect replaces a pooled connection the peer dropped (reboot, dropbear restart).
func (s *deviceSession) reconnect() bool {
	if s.pool == nil {
		return false
	}
	s.pool.shut()
	c, err := acquirePooled(s.ctx, s.target, s.timeout)
	if err != nil {
		return false
	}
	s.pool, s.client = c, c.client
	return true
}

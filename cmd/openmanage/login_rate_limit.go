package main

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	loginFailureLimit      = 10
	loginFailureWindow     = 5 * time.Minute
	loginBlockDuration     = 5 * time.Minute
	loginLimiterMaxEntries = 4096
)

type loginAttempt struct {
	failures     int
	windowStart  time.Time
	blockedUntil time.Time
	lastSeen     time.Time
}

// loginRateLimiter bounds memory usage and tracks failed logins by client
// address (see requestClientIP: the forwarded header counts only from a trusted proxy).
type loginRateLimiter struct {
	mu          sync.Mutex
	entries     map[string]loginAttempt
	maxFailures int
	window      time.Duration
	block       time.Duration
	maxEntries  int
}

func newLoginRateLimiter(maxFailures int, window, block time.Duration, maxEntries int) *loginRateLimiter {
	if maxFailures < 1 {
		maxFailures = 1
	}
	if window <= 0 {
		window = time.Minute
	}
	if block <= 0 {
		block = window
	}
	if maxEntries < 1 {
		maxEntries = 1
	}
	return &loginRateLimiter{
		entries: make(map[string]loginAttempt), maxFailures: maxFailures,
		window: window, block: block, maxEntries: maxEntries,
	}
}

func (l *loginRateLimiter) isBlocked(client string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(now)
	entry, ok := l.entries[client]
	if !ok {
		return false, 0
	}
	entry.lastSeen = now
	l.entries[client] = entry
	if entry.blockedUntil.After(now) {
		return true, entry.blockedUntil.Sub(now)
	}
	return false, 0
}

func (l *loginRateLimiter) recordFailure(client string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(now)
	entry, ok := l.entries[client]
	if !ok {
		if len(l.entries) >= l.maxEntries {
			l.evictOldest(now)
		}
		entry = loginAttempt{windowStart: now}
	}
	if !entry.blockedUntil.IsZero() && !entry.blockedUntil.After(now) {
		entry = loginAttempt{windowStart: now}
	}
	if now.Sub(entry.windowStart) >= l.window || now.Before(entry.windowStart) {
		entry.failures = 0
		entry.windowStart = now
		entry.blockedUntil = time.Time{}
	}
	entry.failures++
	entry.lastSeen = now
	if entry.failures >= l.maxFailures {
		entry.blockedUntil = now.Add(l.block)
	}
	l.entries[client] = entry
}

func (l *loginRateLimiter) clear(client string) {
	l.mu.Lock()
	delete(l.entries, client)
	l.mu.Unlock()
}

func (l *loginRateLimiter) prune(now time.Time) {
	for client, entry := range l.entries {
		if !entry.blockedUntil.After(now) && now.Sub(entry.lastSeen) > l.window {
			delete(l.entries, client)
		}
	}
}

func (l *loginRateLimiter) evictOldest(now time.Time) {
	var oldestUnblockedClient string
	var oldestUnblocked time.Time
	var oldestAnyClient string
	var oldestAny time.Time
	for client, entry := range l.entries {
		blocked := !entry.blockedUntil.IsZero() && entry.blockedUntil.After(now)
		if !blocked && (oldestUnblockedClient == "" || entry.lastSeen.Before(oldestUnblocked)) {
			oldestUnblockedClient, oldestUnblocked = client, entry.lastSeen
		}
		if oldestAnyClient == "" || entry.lastSeen.Before(oldestAny) {
			oldestAnyClient, oldestAny = client, entry.lastSeen
		}
	}
	if oldestUnblockedClient != "" {
		delete(l.entries, oldestUnblockedClient)
		return
	}
	if oldestAnyClient != "" {
		delete(l.entries, oldestAnyClient)
	}
}

func loginClientIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		host = strings.Trim(strings.TrimSpace(remoteAddr), "[]")
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	return "unknown"
}

var loginAttempts = newLoginRateLimiter(
	loginFailureLimit, loginFailureWindow, loginBlockDuration, loginLimiterMaxEntries,
)

func writeLoginRateLimited(w http.ResponseWriter, retryAfter time.Duration) {
	seconds := int((retryAfter + time.Second - 1) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	writeError(w, http.StatusTooManyRequests, "too many login attempts; try again later")
}

// trustedProxies lists the reverse proxies (OPENMANAGE_TRUSTED_PROXY, comma-separated IPs
// or CIDRs) whose X-Forwarded-For header is believed. Empty means never trust the header.
var trustedProxies []*net.IPNet

func parseTrustedProxies(list string) []*net.IPNet {
	var out []*net.IPNet
	for _, part := range strings.Split(list, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !strings.Contains(part, "/") {
			ip := net.ParseIP(part)
			if ip == nil {
				continue
			}
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			part = ip.String() + "/" + strconv.Itoa(bits)
		}
		if _, n, err := net.ParseCIDR(part); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// requestClientIP is the address the login limiter keys on. Only when the socket peer is
// a trusted proxy is the last X-Forwarded-For hop (the one that proxy appended) used.
func requestClientIP(r *http.Request) string {
	peer := loginClientIP(r.RemoteAddr)
	ip := net.ParseIP(peer)
	if ip == nil || len(trustedProxies) == 0 {
		return peer
	}
	trusted := false
	for _, n := range trustedProxies {
		if n.Contains(ip) {
			trusted = true
			break
		}
	}
	if !trusted {
		return peer
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	if forwarded := net.ParseIP(strings.TrimSpace(hops[len(hops)-1])); forwarded != nil {
		return forwarded.String()
	}
	return peer
}

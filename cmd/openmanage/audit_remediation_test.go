package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAuditRemediationSecurityAndAPI(t *testing.T) {
	t.Parallel()

	t.Run("AUD-005 validUpstreamForBuildServer", func(t *testing.T) {
		if !validUpstreamForBuildServer("https://sysupgrade.openwrt.org", "https://downloads.openwrt.org") {
			t.Fatal("official downloads.openwrt.org must be allowed")
		}
		if !validUpstreamForBuildServer("http://192.168.1.50:8000", "http://192.168.1.50:8000/releases") {
			t.Fatal("same-host self-hosted LAN ASU upstream must be allowed")
		}
		if validUpstreamForBuildServer("https://sysupgrade.openwrt.org", "https://127.0.0.1") {
			t.Fatal("loopback upstream from remote overview.json must be rejected")
		}
		if validUpstreamForBuildServer("https://sysupgrade.openwrt.org", "https://evil.example.com") {
			t.Fatal("arbitrary third-party upstream host must be rejected")
		}
	})

	t.Run("AUD-011 maskChatID", func(t *testing.T) {
		if got := maskChatID("-1001234567890"); got != "…7890" {
			t.Fatalf("got %q, want …7890", got)
		}
		if got := maskChatID("123"); got != "****" {
			t.Fatalf("got %q, want ****", got)
		}
		if got := maskChatID(""); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})

	t.Run("AUD-020 me allows API token auth without CSRF cookie", func(t *testing.T) {
		a := &app{}
		req := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
		ctx := context.WithValue(req.Context(), userContextKey, authUser{ID: "u1", Username: "bot", Role: roleReadonly})
		ctx = context.WithValue(ctx, tokenAuthContextKey, true)
		rec := httptest.NewRecorder()
		a.me(rec, req.WithContext(ctx))
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if _, hasCSRF := body["csrf_token"]; hasCSRF {
			t.Fatal("API token /me response must not expose csrf_token")
		}
	})

	t.Run("AUD-023 forbiddenDestinationIP blocks 0.0.0.0/8", func(t *testing.T) {
		if !forbiddenDestinationIP(net.ParseIP("0.1.2.3")) {
			t.Fatal("0.1.2.3 (0.0.0.0/8) must be forbidden")
		}
		if forbiddenDestinationIP(net.ParseIP("192.168.1.50")) {
			t.Fatal("private LAN IP must remain allowed for self-hosted ntfy/Gotify")
		}
	})

	t.Run("AUD-033 loginRateLimiter prefers evicting unblocked entries", func(t *testing.T) {
		lim := newLoginRateLimiter(2, time.Minute, 5*time.Minute, 2)
		now := time.Now()
		lim.recordFailure("blocked-ip", now)
		lim.recordFailure("blocked-ip", now.Add(time.Second))
		lim.recordFailure("noise-1", now.Add(2*time.Second))
		lim.recordFailure("noise-2", now.Add(3*time.Second))
		if blocked, _ := lim.isBlocked("blocked-ip", now.Add(4*time.Second)); !blocked {
			t.Fatal("active block was evicted instead of unblocked noise entry")
		}
	})

	t.Run("AUD-036 deviceSession Close is idempotent", func(t *testing.T) {
		s := &deviceSession{done: make(chan struct{})}
		s.Close()
		s.Close() // must not panic
	})
}

package main

import (
	"net/http"
	"testing"
	"time"
)

func TestTOTPRFC6238Vector(t *testing.T) {
	t.Parallel()
	const secret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" // "12345678901234567890"
	got, err := totpCodeAt(secret, 1)                 // T=59s
	if err != nil || got != "287082" {
		t.Fatalf("got %q err %v, want 287082", got, err)
	}
	if step := totpMatch(secret, "287082", time.Unix(59, 0)); step != 1 {
		t.Fatalf("match step %d, want 1", step)
	}
	if totpMatch(secret, "287082", time.Unix(59+300, 0)) != 0 {
		t.Fatal("old code accepted")
	}
	if totpMatch(secret, "12345", time.Unix(59, 0)) != 0 {
		t.Fatal("short code accepted")
	}
}

func TestRecoveryCodes(t *testing.T) {
	t.Parallel()
	codes, err := newRecoveryCodes()
	if err != nil || len(codes) != recoveryCodeCount {
		t.Fatal("bad codes", err)
	}
	if n := normalizeRecoveryCode(" " + codes[0] + " "); len(n) != 8 {
		t.Fatalf("normalized %q", n)
	}
}

func TestAPITokenAllowlist(t *testing.T) {
	t.Parallel()
	ok := []string{"/api/devices", "/api/devices/abc/activity", "/api/attention", "/api/ipam/free"}
	for _, p := range ok {
		if !apiTokenMayRead(http.MethodGet, p) {
			t.Errorf("%s should be allowed", p)
		}
	}
	bad := []string{"/api/devices/abc/wifi-secret", "/api/devices/abc/secrets", "/api/devices/abc/guest-pass-keys", "/api/devices/abc/backups",
		"/api/users", "/api/radius", "/api/auth/totp", "/api/api-tokens", "/api/audit", "/api/devices/abc/settings", "/api/devicesx"}
	for _, p := range bad {
		if apiTokenMayRead(http.MethodGet, p) {
			t.Errorf("%s must be refused", p)
		}
	}
	if apiTokenMayRead(http.MethodPost, "/api/devices") || apiTokenMayRead(http.MethodDelete, "/api/devices") {
		t.Error("token must be read-only")
	}
}

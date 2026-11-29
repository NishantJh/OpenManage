package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestRequestClientIPTrustsProxyHeaderOnlyFromProxy(t *testing.T) {
	saved := trustedProxies
	defer func() { trustedProxies = saved }()
	trustedProxies = parseTrustedProxies("10.0.0.0/24, 192.168.1.5")
	mk := func(remote, xff string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		return r
	}
	if got := requestClientIP(mk("10.0.0.7:5", "9.9.9.9, 192.168.1.50")); got != "192.168.1.50" {
		t.Fatalf("trusted peer: %q", got)
	}
	if got := requestClientIP(mk("192.168.1.5:5", "192.168.1.60")); got != "192.168.1.60" {
		t.Fatalf("single-IP trusted peer: %q", got)
	}
	if got := requestClientIP(mk("203.0.113.9:5", "192.168.1.50")); got != "203.0.113.9" {
		t.Fatalf("untrusted peer must ignore the header: %q", got)
	}
	if got := requestClientIP(mk("10.0.0.7:5", "not-an-ip")); got != "10.0.0.7" {
		t.Fatalf("bad header: %q", got)
	}
	trustedProxies = nil
	if got := requestClientIP(mk("10.0.0.7:5", "192.168.1.50")); got != "10.0.0.7" {
		t.Fatalf("no trusted proxies: %q", got)
	}
}

func TestSecurityHeadersCSPAndHSTS(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	res := httptest.NewRecorder()
	securityHeadersWith(ok, false).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Contains(res.Header().Get("Content-Security-Policy"), "google") {
		t.Fatal("CSP must not allow Google Fonts")
	}
	if res.Header().Get("Strict-Transport-Security") != "" {
		t.Fatal("no HSTS without secure cookies")
	}
	res = httptest.NewRecorder()
	securityHeadersWith(ok, true).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/", nil))
	if res.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("HSTS expected with secure cookies")
	}
}

func TestLoginLimitsPerUserAndCSRFBinding(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	saved := loginAttempts
	loginAttempts = newLoginRateLimiter(3, time.Minute, time.Minute, 100)
	defer func() { loginAttempts = saved }()
	savedSleep := loginFailureSleep
	loginFailureSleep = 0
	defer func() { loginFailureSleep = savedSleep }()
	hash, _ := bcrypt.GenerateFromPassword([]byte("right-password-12"), bcrypt.MinCost)
	for _, n := range []string{"alice", "bob"} {
		if _, err := db.Exec(ctx, `INSERT INTO users(username,password_hash,role) VALUES($1,$2,'admin')`, n, string(hash)); err != nil {
			t.Fatal(err)
		}
	}
	login := func(user, pass, remote string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"`+user+`","password":"`+pass+`"}`))
		r.RemoteAddr = remote
		res := httptest.NewRecorder()
		a.login(res, r)
		return res
	}
	for i := 0; i < 3; i++ {
		if c := login("alice", "wrong", "192.0.2."+string(rune('1'+i))+":1").Code; c != http.StatusUnauthorized {
			t.Fatalf("wrong password: %d", c)
		}
	}
	if c := login("alice", "right-password-12", "192.0.2.9:1").Code; c != http.StatusTooManyRequests {
		t.Fatalf("alice should be blocked from any address: %d", c)
	}
	res := login("bob", "right-password-12", "192.0.2.9:1")
	if res.Code != http.StatusOK {
		t.Fatalf("bob must not be locked out: %d %s", res.Code, res.Body)
	}

	// The session row binds its own CSRF token: a matching but foreign cookie/header pair fails.
	var session, csrf string
	for _, c := range res.Result().Cookies() {
		switch c.Name {
		case "om_session":
			session = c.Value
		case "om_csrf":
			csrf = c.Value
		}
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	post := func(csrfValue string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/devices", nil)
		r.AddCookie(&http.Cookie{Name: "om_session", Value: session})
		r.AddCookie(&http.Cookie{Name: "om_csrf", Value: csrfValue})
		r.Header.Set("X-CSRF-Token", csrfValue)
		w := httptest.NewRecorder()
		a.authMiddleware(next).ServeHTTP(w, r)
		return w.Code
	}
	if c := post(csrf); c != http.StatusNoContent {
		t.Fatalf("own token: %d", c)
	}
	if c := post("attacker-chosen-token"); c != http.StatusForbidden {
		t.Fatalf("foreign matching pair: %d", c)
	}
}

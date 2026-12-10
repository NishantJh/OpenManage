package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestTokenHashIsStableAndNotRawToken(t *testing.T) {
	token := "example-session-token"
	first := tokenHash(token)
	if first != tokenHash(token) {
		t.Fatal("same token must hash deterministically")
	}
	if first == token {
		t.Fatal("stored session value must not be the raw token")
	}
	if len(first) != 64 {
		t.Fatalf("expected 64-character SHA-256 hex hash, got %d", len(first))
	}
}

func TestRandomTokenHasExpectedHexLength(t *testing.T) {
	token, err := randomToken(32)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 64 {
		t.Fatalf("expected 64 hex characters, got %d", len(token))
	}
	if token == "" {
		t.Fatal("token must not be empty")
	}
}

func TestAuthMiddlewareRequiresSessionForAPI(t *testing.T) {
	a := &app{}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	handler := a.authMiddleware(next)
	req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated API request, got %d", res.Code)
	}
}

func TestAuthMiddlewareAllowsLoginEndpoint(t *testing.T) {
	a := &app{}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	handler := a.authMiddleware(next)
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusNoContent {
		t.Fatalf("expected login endpoint to bypass session check, got %d", res.Code)
	}
}

func TestSecurityHeadersAreApplied(t *testing.T) {
	handler := securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing X-Content-Type-Options")
	}
	if !strings.Contains(res.Header().Get("Content-Security-Policy"), "img-src 'self' data: blob:") {
		t.Fatal("CSP must allow blob: images (guest QR is shown from a blob URL)")
	}
	if res.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("missing Content-Security-Policy")
	}
}

func TestValidUUID(t *testing.T) {
	valid := []string{
		"550e8400-e29b-41d4-a716-446655440000",
		"550E8400-E29B-41D4-A716-446655440000",
	}
	for _, value := range valid {
		if !validUUID(value) {
			t.Errorf("expected UUID %q to be valid", value)
		}
	}
	invalid := []string{
		"", "not-a-uuid", "550e8400e29b41d4a716446655440000",
		"550e8400-e29b-41d4-a716-44665544000z",
		"550e8400_e29b-41d4-a716-446655440000",
	}
	for _, value := range invalid {
		if validUUID(value) {
			t.Errorf("expected %q to be rejected", value)
		}
	}
}

func TestRequire(t *testing.T) {
	for _, tc := range []struct {
		name   string
		user   *authUser
		action string
		want   bool
		status int
	}{
		{name: "admin allowed", user: &authUser{Role: "admin"}, action: "list_audit", want: true, status: http.StatusOK},
		{name: "operator allowed for inventory writes", user: &authUser{Role: "operator"}, action: "create_device", want: true, status: http.StatusOK},
		{name: "readonly denied for writes", user: &authUser{Role: "readonly"}, action: "create_device", want: false, status: http.StatusForbidden},
		{name: "operator denied audit listing", user: &authUser{Role: "operator"}, action: "list_audit", want: false, status: http.StatusForbidden},
		{name: "unknown action refused", user: &authUser{Role: "admin"}, action: "no_such_action", want: false, status: http.StatusForbidden},
		{name: "missing actor denied", action: "list_audit", want: false, status: http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.user != nil {
				req = req.WithContext(context.WithValue(req.Context(), userContextKey, *tc.user))
			}
			rec := httptest.NewRecorder()
			got := require(rec, req, tc.action)
			if got != tc.want {
				t.Fatalf("got allowed=%v, want %v", got, tc.want)
			}
			if !got && rec.Code != tc.status {
				t.Fatalf("status %d, want %d", rec.Code, tc.status)
			}
		})
	}
}

func TestReadonlyCannotCreateOrDeleteDevices(t *testing.T) {
	ctx := context.WithValue(context.Background(), userContextKey, authUser{ID: "user-id", Role: "readonly"})
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		method  string
		path    string
		body    string
	}{
		{name: "create", handler: (&app{}).createDevice, method: http.MethodPost, path: "/api/devices", body: `{"name":"router","address":"192.168.1.1"}`},
		{name: "delete", handler: (&app{}).deleteDevice, method: http.MethodDelete, path: "/api/devices/550e8400-e29b-41d4-a716-446655440000"},
		{name: "audit listing", handler: (&app{}).listAudit, method: http.MethodGet, path: "/api/audit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)).WithContext(ctx)
			if strings.Contains(tc.path, "/api/devices/") {
				req.SetPathValue("id", "550e8400-e29b-41d4-a716-446655440000")
			}
			rec := httptest.NewRecorder()
			tc.handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("expected 403 before database access, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestDatabaseConfigAcceptsReservedCharactersInPGPassword(t *testing.T) {
	want := "slash/at@colon:question?hash#plus+equals="
	t.Setenv("PGPASSWORD", want)

	cfg, err := pgxpool.ParseConfig("postgres://openmanage@db:5432/openmanage?sslmode=disable")
	if err != nil {
		t.Fatalf("parse database config: %v", err)
	}
	if got := cfg.ConnConfig.Password; got != want {
		t.Fatalf("password mismatch: got %q, want %q", got, want)
	}
}

func TestValidateDatabasePassword(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{
		"",
		"   ",
		"changeme",
		"CHANGE_ME",
		"change-me",
		"password",
		"Password",
		"postgres",
		"secret",
		"replace-with-a-random-password",
		"your-db-password",
	} {
		if err := validateDatabasePassword(bad); err == nil {
			t.Errorf("validateDatabasePassword(%q) = nil, want error", bad)
		}
	}
	for _, ok := range []string{
		"ci-only-not-a-secret",
		"lab-db-password",
		"K9v#2pL!8xQz7mR4wN",
	} {
		if err := validateDatabasePassword(ok); err != nil {
			t.Errorf("validateDatabasePassword(%q) = %v, want nil", ok, err)
		}
	}
}

func TestListHandlersPropagateQueryErrors(t *testing.T) {
	a, ids := newWifiTestApp(t)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	for _, tc := range []struct {
		name    string
		path    string
		handler http.HandlerFunc
	}{
		{"link_events", "/api/network/link-events", a.listLinkEvents},
		{"package_installs", "/api/package-installs", a.listPackageInstalls},
	} {
		t.Run(tc.name+"/ok", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.SetPathValue("id", ids["AP1"])
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: "admin"}))
			rec := httptest.NewRecorder()
			tc.handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s ok: status %d body=%s", tc.name, rec.Code, rec.Body.String())
			}
		})
		t.Run(tc.name+"/canceled", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil).WithContext(canceled)
			req.SetPathValue("id", ids["AP1"])
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: "admin"}))
			rec := httptest.NewRecorder()
			tc.handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("%s canceled: status %d, want 500", tc.name, rec.Code)
			}
		})
	}
}

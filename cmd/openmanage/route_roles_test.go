package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every write route must refuse a read-only user before it touches the database
// (security review C1). A route that is open to every signed-in user on purpose goes in
// openToReadonly with the reason.
func TestWriteRoutesRefuseReadonlyUsers(t *testing.T) {
	t.Setenv("OPENMANAGE_GUEST_PASS_KEYS", "1") // feature-flagged routes answer 404 when off
	openToReadonly := map[string]string{
		"POST /api/auth/login":                 "before sign-in",
		"POST /api/setup":                      "before sign-in (setup code gates it)",
		"POST /api/auth/logout":                "own session",
		"POST /api/auth/password":              "own password",
		"POST /api/auth/totp/setup":            "own two-step login",
		"POST /api/auth/totp/enable":           "own two-step login",
		"POST /api/auth/totp/disable":          "own two-step login",
		"POST /api/devices/{id}/health-check":  "read-only device check (healthOperations allows readonly)",
		"POST /api/devices/{id}/network-check": "read-only device check (netOperations allows readonly)",
		"PUT /api/preferences/ui":              "own UI preference",
	}
	type route struct {
		pattern string
		h       func(http.ResponseWriter, *http.Request)
	}
	var routes []route
	registerRoutes(&app{}, func(pattern string, h func(http.ResponseWriter, *http.Request)) {
		routes = append(routes, route{pattern, h})
	})
	if len(routes) < 200 {
		t.Fatalf("only %d routes registered", len(routes))
	}
	for _, rt := range routes {
		method, path, _ := strings.Cut(rt.pattern, " ")
		if method == http.MethodGet || openToReadonly[rt.pattern] != "" {
			continue
		}
		t.Run(rt.pattern, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("reached the database before a role check: %v", r)
				}
			}()
			// The {id} wildcard is a device UUID; any other wildcard is tried as a UUID, then a number.
			got := 0
			for _, other := range []string{"550e8400-e29b-41d4-a716-446655440001", "1"} {
				concrete, names := path, []string{}
				for {
					i := strings.Index(concrete, "{")
					if i < 0 {
						break
					}
					j := strings.Index(concrete[i:], "}") + i
					names = append(names, concrete[i+1:j])
					value := other
					if concrete[i+1:j] == "id" {
						value = "550e8400-e29b-41d4-a716-446655440000"
					}
					concrete = concrete[:i] + value + concrete[j+1:]
				}
				req := httptest.NewRequest(method, concrete, strings.NewReader("{}"))
				req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "550e8400-e29b-41d4-a716-446655440000", Role: "readonly"}))
				for _, n := range names {
					value := other
					if n == "id" {
						value = "550e8400-e29b-41d4-a716-446655440000"
					}
					req.SetPathValue(n, value)
				}
				rec := httptest.NewRecorder()
				rt.h(rec, req)
				if got = rec.Code; got == http.StatusForbidden {
					return
				}
			}
			t.Fatalf("readonly got %d, want 403", got)
		})
	}
}

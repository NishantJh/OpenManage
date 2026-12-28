package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A read-only token checks Roaming on a real network: findings, plan, apply history.
func TestAPITokenReadsRoaming(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"/api/wifi/advisor", "/api/wifi/advisor/radio-plan", "/api/wifi/roaming-check",
		"/api/wifi/roaming-excluded", "/api/wifi/roaming-learned", "/api/wifi/roaming-profile/runs",
		"/api/wifi/optimize", "/api/wifi/optimize/7",
		"/api/wifi-client-events", "/api/wifi-clients/ab/roams"} {
		if !apiTokenMayRead(http.MethodGet, p) {
			t.Errorf("a token must read %s", p)
		}
		if apiTokenMayRead(http.MethodPost, p) {
			t.Errorf("a token must never write %s", p)
		}
	}
	// Role-gated reads pass for a token and stay refused for a signed-in read-only user.
	for action := range apiTokenReadActions {
		ctx := context.WithValue(context.Background(), userContextKey, authUser{ID: "u", Role: "readonly"})
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if require(httptest.NewRecorder(), req.WithContext(ctx), action) && !canDo("readonly", action) {
			t.Errorf("%s opened to signed-in read-only users", action)
		}
		if !require(httptest.NewRecorder(), req.WithContext(context.WithValue(ctx, tokenAuthContextKey, true)), action) {
			t.Errorf("a token must pass %s", action)
		}
	}
}

// The token passes the roaming check's admin gate; a signed-in read-only user does not.
func TestRoamingCheckAllowsToken(t *testing.T) {
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", "") // stops the handler right after the role check
	ctx := context.WithValue(context.Background(), userContextKey, authUser{ID: "u", Role: "readonly"})
	for want, c := range map[int]context.Context{
		http.StatusForbidden:          ctx,
		http.StatusServiceUnavailable: context.WithValue(ctx, tokenAuthContextKey, true),
	} {
		rec := httptest.NewRecorder()
		(&app{}).roamingCheck(rec, httptest.NewRequest(http.MethodGet, "/api/wifi/roaming-check", nil).WithContext(c))
		if rec.Code != want {
			t.Errorf("status = %d, want %d", rec.Code, want)
		}
	}
}

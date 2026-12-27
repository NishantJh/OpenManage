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
		"/api/wifi/optimize", "/api/wifi/optimize/7"} {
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

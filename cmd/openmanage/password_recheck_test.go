package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Only the most disruptive actions re-check the signed-in user's password: factory reset,
// restore and changing one's own password. Everything else trusts the session.
func TestPasswordRecheckOnlyForDisruptiveActions(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	deviceID, userID := seedDeviceAndUser(t, db)
	saved := loginAttempts
	loginAttempts = newLoginRateLimiter(1000, time.Minute, time.Minute, 100)
	defer func() { loginAttempts = saved }()
	var target string
	if err := db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role) VALUES('other','x','readonly') RETURNING id::text`).Scan(&target); err != nil {
		t.Fatal(err)
	}
	call := func(h http.HandlerFunc, body string, set func(*http.Request)) int {
		req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
		req.RemoteAddr = "192.0.2.9:1"
		if set != nil {
			set(req)
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec.Code
	}
	setDev := func(r *http.Request) { r.SetPathValue("id", deviceID) }
	// Re-checked: a wrong or missing password is 403.
	for _, tc := range []struct {
		name string
		h    http.HandlerFunc
		body string
	}{
		{"factory reset", a.runMaintenanceOp, `{"op":"factory_reset","confirm_name":"test-router","confirm_erase":true,"confirm_physical":true,"confirm_disruptive":true,"admin_password":"bad"}`},
		{"factory reset, no password", a.runMaintenanceOp, `{"op":"factory_reset","confirm_name":"test-router","confirm_erase":true,"confirm_physical":true,"confirm_disruptive":true}`},
		{"own password", a.changeOwnPassword, `{"current_password":"bad","new_password":"another-long-pass"}`},
	} {
		if c := call(tc.h, tc.body, setDev); c != http.StatusForbidden {
			t.Errorf("%s with a wrong password: %d, want 403", tc.name, c)
		}
	}
	// Not re-checked: no password in the body, and the request is not refused for lacking one.
	if c := call(a.createUser, `{"username":"n1","role":"readonly","password":"long-enough-pass"}`, nil); c != http.StatusCreated && c != http.StatusOK {
		t.Errorf("create user without password: %d", c)
	}
	if c := call(a.resetUserPassword, `{"password":"long-enough-pass"}`, func(r *http.Request) { r.SetPathValue("id", target) }); c == http.StatusForbidden {
		t.Errorf("reset password refused without admin password")
	}
}

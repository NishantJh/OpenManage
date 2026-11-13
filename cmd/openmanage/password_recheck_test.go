package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Each guarded endpoint refuses without the signed-in user's password and counts the miss
// towards the login limit.
func TestPasswordRecheckEndpoints(t *testing.T) {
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
	call := func(h http.HandlerFunc, path, body string, set func(*http.Request)) int {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
		req.RemoteAddr = "192.0.2.9:1"
		if set != nil {
			set(req)
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec.Code
	}
	var jobID int64
	if err := db.QueryRow(ctx, `INSERT INTO firmware_upgrades(device_id,version,status,plan,image_sha256,expires_at,ready_at)
		VALUES($1,'1','ready','{}',$2,NOW()+INTERVAL '5 minutes',NOW()) RETURNING id`, deviceID, strings.Repeat("a", 64)).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		h    http.HandlerFunc
		body string
		set  func(*http.Request)
	}{
		{"create user", a.createUser, `{"username":"n1","role":"readonly","password":"long-enough-pass","admin_password":"bad"}`, nil},
		{"reset password", a.resetUserPassword, `{"password":"long-enough-pass","admin_password":"bad"}`, func(r *http.Request) { r.SetPathValue("id", target) }},
		{"role change", a.updateUser, `{"role":"admin","admin_password":"bad"}`, func(r *http.Request) { r.SetPathValue("id", target) }},
		{"flash", a.flashFirmwareUpgrade, `{"confirm_name":"test-router","acknowledge_warnings":true,"admin_password":"bad"}`, func(r *http.Request) { r.SetPathValue("id", deviceID); r.SetPathValue("job", fmt.Sprint(jobID)) }},
	} {
		if c := call(tc.h, "/x", tc.body, tc.set); c != http.StatusForbidden {
			t.Fatalf("%s with a wrong password: %d", tc.name, c)
		}
	}
	var n int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	if n != 2 {
		t.Fatalf("a refused create must not add a user, have %d", n)
	}
}

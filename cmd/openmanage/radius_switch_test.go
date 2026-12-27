package main

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The UI switch starts and stops the listener, remembers its position across a restart, and
// is locked while the environment sets the listener. Needs OPENMANAGE_TEST_DATABASE_URL.
func TestRADIUSSwitch(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("OPENMANAGE_RADIUS_LISTEN", "")
	old := radiusDefaultAddr
	radiusDefaultAddr = "127.0.0.1:0"
	t.Cleanup(func() { radiusDefaultAddr = old })
	ctx := context.Background()
	var user authUser
	if err := db.QueryRow(ctx, `INSERT INTO users (username, password_hash, role)
		VALUES ('radius-switch-test', 'x', 'admin') RETURNING id::text`).Scan(&user.ID); err != nil {
		t.Fatal(err)
	}
	user.Role = "admin"

	put := func(a *app, as authUser, body string) int {
		req := httptest.NewRequest(http.MethodPut, "/api/radius/enabled", strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, as))
		rec := httptest.NewRecorder()
		a.setRADIUSEnabled(rec, req)
		return rec.Code
	}

	a := &app{db: db}
	a.startSavedRADIUS(ctx)
	if a.radius.Load() != nil {
		t.Fatal("listener is on by default")
	}
	viewer := authUser{ID: user.ID, Role: "viewer"}
	if code := put(a, viewer, `{"enabled":true}`); code != http.StatusForbidden || a.radius.Load() != nil {
		t.Fatalf("viewer: code %d", code)
	}
	for i := 0; i < 2; i++ { // turning on twice is not an error
		if code := put(a, user, `{"enabled":true}`); code != http.StatusOK || a.radius.Load() == nil {
			t.Fatalf("turn on: code %d", code)
		}
	}
	a.stopRADIUS()

	restarted := &app{db: db}
	restarted.startSavedRADIUS(ctx)
	if restarted.radius.Load() == nil {
		t.Fatal("the switch was not remembered across a restart")
	}
	if code := put(restarted, user, `{"enabled":false}`); code != http.StatusOK || restarted.radius.Load() != nil {
		t.Fatalf("turn off: code %d", code)
	}
	if on, err := restarted.radiusSwitchOn(ctx); err != nil || on {
		t.Fatalf("saved switch = %v, %v", on, err)
	}

	t.Setenv("OPENMANAGE_RADIUS_LISTEN", "127.0.0.1:0")
	if code := put(restarted, user, `{"enabled":false}`); code != http.StatusConflict {
		t.Fatalf("env managed: code %d", code)
	}
}

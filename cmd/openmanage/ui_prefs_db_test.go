package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestUIPrefsArePerUser covers S8a: a new user defaults to simple mode off, PUT merges the
// key for that user only, read-only may change their own preference, and unknown fields fail.
func TestUIPrefsArePerUser(t *testing.T) {
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	user := func(name, role string) string {
		t.Helper()
		var id string
		if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role)
			VALUES($1,'not-a-real-hash',$2) RETURNING id::text`, name, role).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	user1 := user("ui-prefs-one", "operator")
	user2 := user("ui-prefs-two", "readonly")

	call := func(method, userID, role, body string) (int, uiPrefs, string) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/preferences/ui", strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: role}))
		rec := httptest.NewRecorder()
		if method == http.MethodGet {
			a.getUIPrefs(rec, req)
		} else {
			a.putUIPrefs(rec, req)
		}
		var out uiPrefs
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out, rec.Body.String()
	}

	if code, prefs, body := call(http.MethodGet, user1, "operator", ""); code != http.StatusOK || prefs.SimpleMode {
		t.Fatalf("default get: %d %s", code, body)
	}
	if code, prefs, body := call(http.MethodPut, user1, "operator", `{"simple_mode":true}`); code != http.StatusOK || !prefs.SimpleMode {
		t.Fatalf("put: %d %s", code, body)
	}
	if code, prefs, _ := call(http.MethodGet, user1, "operator", ""); code != http.StatusOK || !prefs.SimpleMode {
		t.Fatalf("get after put: %d %+v", code, prefs)
	}
	if code, prefs, _ := call(http.MethodGet, user2, "readonly", ""); code != http.StatusOK || prefs.SimpleMode {
		t.Fatalf("user B changed: %d %+v", code, prefs)
	}
	// Read-only may change their own display preference.
	if code, prefs, body := call(http.MethodPut, user2, "readonly", `{"simple_mode":true}`); code != http.StatusOK || !prefs.SimpleMode {
		t.Fatalf("readonly put: %d %s", code, body)
	}
	if code, _, body := call(http.MethodPut, user1, "operator", `{"simple_mode":true,"other":1}`); code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d %s", code, body)
	}
	if code, _, body := call(http.MethodPut, user1, "operator", `{`); code != http.StatusBadRequest {
		t.Fatalf("invalid JSON: %d %s", code, body)
	}
}

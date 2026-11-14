package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// TestFirstAdminGetsSimpleMode covers S8c: a fresh install starts the first admin in simple
// mode, while an existing database keeps its users' saved choice.
func TestFirstAdminGetsSimpleMode(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	t.Setenv("OPENMANAGE_ADMIN_USERNAME", "first-admin")
	t.Setenv("OPENMANAGE_ADMIN_PASSWORD", "long-enough-password")
	if err := bootstrapAdmin(ctx, db); err != nil {
		t.Fatal(err)
	}
	var first string
	if err := db.QueryRow(ctx, `SELECT ui_prefs->>'simple_mode' FROM users WHERE username='first-admin'`).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if first != "true" {
		t.Fatalf("first admin simple_mode = %q, want true", first)
	}
	// A later start with users already present must not rewrite anyone's preference.
	if _, err := db.Exec(ctx, `INSERT INTO users(username,password_hash,role) VALUES('existing','x','admin')`); err != nil {
		t.Fatal(err)
	}
	if err := bootstrapAdmin(ctx, db); err != nil {
		t.Fatal(err)
	}
	var existing string
	if err := db.QueryRow(ctx, `SELECT ui_prefs::text FROM users WHERE username='existing'`).Scan(&existing); err != nil {
		t.Fatal(err)
	}
	if existing != "{}" {
		t.Fatalf("existing user prefs = %q, want {}", existing)
	}
}

// TestCreateUserStartsWithSimpleMode covers the other S8c path: users an administrator adds
// later also start in simple mode; read-only users can then change their own toggle.
func TestCreateUserStartsWithSimpleMode(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	hash, err := bcrypt.GenerateFromPassword([]byte("admin-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	var adminID string
	if err := db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role)
		VALUES('creator',$1,'admin') RETURNING id::text`, string(hash)).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/users", strings.NewReader(
		`{"username":"newbie","role":"readonly","password":"long-enough-pass","admin_password":"admin-password"}`))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: adminID, Role: "admin"}))
	rec := httptest.NewRecorder()
	a.createUser(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create user: %d %s", rec.Code, rec.Body)
	}
	var simple string
	if err := db.QueryRow(ctx, `SELECT ui_prefs->>'simple_mode' FROM users WHERE username='newbie'`).Scan(&simple); err != nil {
		t.Fatal(err)
	}
	if simple != "true" {
		t.Fatalf("new user simple_mode = %q, want true", simple)
	}
}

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

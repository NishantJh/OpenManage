package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

const testUserID = "550e8400-e29b-41d4-a716-446655440000"

func userRequest(method, path, body, role string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.SetPathValue("id", testUserID)
	return req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
}

func TestUserAdministrationRequiresAdmin(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		method  string
		body    string
	}{
		{"list", (&app{}).listUsers, http.MethodGet, ""},
		{"create", (&app{}).createUser, http.MethodPost, `{"username":"x","role":"readonly","password":"long-enough-pass"}`},
		{"update", (&app{}).updateUser, http.MethodPatch, `{"role":"admin"}`},
		{"reset password", (&app{}).resetUserPassword, http.MethodPost, `{"password":"long-enough-pass"}`},
	} {
		for _, role := range []string{"operator", "readonly"} {
			t.Run(tc.name+"/"+role, func(t *testing.T) {
				rec := httptest.NewRecorder()
				tc.handler.ServeHTTP(rec, userRequest(tc.method, "/api/users", tc.body, role))
				if rec.Code != http.StatusForbidden {
					t.Fatalf("status %d, want 403", rec.Code)
				}
			})
		}
	}
}

func TestCreateUserValidatesInput(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		`{"username":"","role":"readonly","password":"long-enough-pass"}`,
		`{"username":"-dash","role":"readonly","password":"long-enough-pass"}`,
		`{"username":"has space","role":"readonly","password":"long-enough-pass"}`,
		`{"username":"` + strings.Repeat("a", 65) + `","role":"readonly","password":"long-enough-pass"}`,
		`{"username":"ok","role":"root","password":"long-enough-pass"}`,
		`{"username":"ok","role":"readonly","password":"short"}`,
		`{"username":"ok","role":"readonly","password":"` + strings.Repeat("p", 73) + `"}`,
		`{"username":"ok","role":"readonly","password":"long-enough-pass","extra":1}`,
	} {
		rec := httptest.NewRecorder()
		(&app{}).createUser(rec, userRequest(http.MethodPost, "/api/users", body, "admin"))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", body, rec.Code)
		}
	}
}

func TestUpdateUserValidatesInput(t *testing.T) {
	t.Parallel()
	for _, body := range []string{`{}`, `{"role":"root"}`, `{"username":"rename"}`} {
		rec := httptest.NewRecorder()
		(&app{}).updateUser(rec, userRequest(http.MethodPatch, "/api/users/"+testUserID, body, "admin"))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", body, rec.Code)
		}
	}
}

func TestPasswordChangesRejectWeakPasswords(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	(&app{}).changeOwnPassword(rec, userRequest(http.MethodPost, "/api/auth/password",
		`{"current_password":"whatever","new_password":"short"}`, "readonly"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("own change: status %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	(&app{}).resetUserPassword(rec, userRequest(http.MethodPost, "/api/users/"+testUserID+"/password",
		`{"password":"`+strings.Repeat("p", 73)+`"}`, "admin"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("reset: status %d, want 400", rec.Code)
	}
}

func TestChangeOwnPasswordRotatesSessionAndInvalidatesOldCookie(t *testing.T) {
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	oldPass := "initial-strong-password-1"
	newPass := "rotated-strong-password-2"
	hash, err := bcrypt.GenerateFromPassword([]byte(oldPass), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	var userID string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,role,password_hash) VALUES('pw-rotator','admin',$1) RETURNING id::text`, string(hash)).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	oldSession := "old-session-token-for-rotation-test"
	oldCSRF := "old-csrf-token-for-rotation-test"
	if _, err := a.db.Exec(ctx, `INSERT INTO sessions(token_hash,user_id,expires_at,csrf_hash) VALUES($1,$2,NOW()+INTERVAL '1 hour',$3)`,
		tokenHash(oldSession), userID, tokenHash(oldCSRF)); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/password",
		strings.NewReader(`{"current_password":"`+oldPass+`","new_password":"`+newPass+`"}`))
	req.AddCookie(&http.Cookie{Name: "om_session", Value: oldSession})
	req.AddCookie(&http.Cookie{Name: "om_csrf", Value: oldCSRF})
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Username: "pw-rotator", Role: "admin"}))
	rec := httptest.NewRecorder()
	a.changeOwnPassword(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("changeOwnPassword: status %d body=%s", rec.Code, rec.Body.String())
	}

	var newSession, newCSRF string
	for _, c := range rec.Result().Cookies() {
		switch c.Name {
		case "om_session":
			newSession = c.Value
		case "om_csrf":
			newCSRF = c.Value
		}
	}
	if newSession == "" || newSession == oldSession {
		t.Fatalf("expected rotated om_session cookie, got %q", newSession)
	}
	if newCSRF == "" || newCSRF == oldCSRF {
		t.Fatalf("expected rotated om_csrf cookie, got %q", newCSRF)
	}

	// Old session cookie must now be rejected with 401.
	oldCheck := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	oldCheck.AddCookie(&http.Cookie{Name: "om_session", Value: oldSession})
	oldRec := httptest.NewRecorder()
	a.authMiddleware(http.HandlerFunc(a.me)).ServeHTTP(oldRec, oldCheck)
	if oldRec.Code != http.StatusUnauthorized {
		t.Fatalf("old session cookie after password change: status %d, want 401", oldRec.Code)
	}

	// New session cookie must work without re-login.
	newCheck := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	newCheck.AddCookie(&http.Cookie{Name: "om_session", Value: newSession})
	newCheck.AddCookie(&http.Cookie{Name: "om_csrf", Value: newCSRF})
	newRec := httptest.NewRecorder()
	a.authMiddleware(http.HandlerFunc(a.me)).ServeHTTP(newRec, newCheck)
	if newRec.Code != http.StatusOK {
		t.Fatalf("new session cookie after password change: status %d body=%s, want 200", newRec.Code, newRec.Body.String())
	}
}

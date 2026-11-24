package main

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func setupRequest(a *app, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/setup", strings.NewReader(body))
	req.RemoteAddr = "192.0.2.50:4000"
	rec := httptest.NewRecorder()
	a.setupFirstRun(rec, req)
	return rec
}

func resetSetupState(t *testing.T, code string) {
	t.Helper()
	setupCodeState.Lock()
	setupCodeState.code = code
	setupCodeState.Unlock()
	setupLimiter = newLoginRateLimiter(5, 10*time.Minute, 10*time.Minute, 256)
	t.Cleanup(func() { resetSetupStateRaw("") })
}

func resetSetupStateRaw(code string) {
	setupCodeState.Lock()
	setupCodeState.code = code
	setupCodeState.Unlock()
}

// First run with no key configured: the code gates it, the key file is made once with
// mode 0600, the recovery key is returned once, and a second attempt is refused.
func TestFirstRunSetupCreatesAdminAndKey(t *testing.T) {
	db := newEnrollmentTestDB(t)
	dir := t.TempDir()
	t.Setenv("OPENMANAGE_DATA_DIR", dir)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", "")
	resetSetupState(t, "abc123code")
	a := &app{db: db}

	if rec := setupRequest(a, `{"code":"wrong","username":"boss","password":"a-long-enough-pass"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong code: %d", rec.Code)
	}
	if rec := setupRequest(a, `{"code":"abc123code","username":"boss","password":"short"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("short password: %d", rec.Code)
	}
	rec := setupRequest(a, `{"code":"abc123code","username":"boss","password":"a-long-enough-pass"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	key := ""
	if i := strings.Index(body, `"recovery_key":"`); i >= 0 {
		key = strings.SplitN(body[i+len(`"recovery_key":"`):], `"`, 2)[0]
	}
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != 32 {
		t.Fatalf("recovery key not a 32-byte base64 key: %q", key)
	}
	info, err := os.Stat(filepath.Join(dir, keyFileName))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", err, info)
	}
	if k, err := encryptionKey(); err != nil || base64.StdEncoding.EncodeToString(k) != key {
		t.Fatalf("encryptionKey does not use the file: %v", err)
	}
	var hash, role string
	if err := db.QueryRow(context.Background(), "SELECT password_hash,role FROM users WHERE username='boss'").Scan(&hash, &role); err != nil || role != "admin" {
		t.Fatalf("admin row: %v %q", err, role)
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte("a-long-enough-pass")) != nil {
		t.Fatal("stored hash does not match")
	}
	var audits int
	_ = db.QueryRow(context.Background(), "SELECT count(*) FROM audit_events WHERE action='setup.first_run'").Scan(&audits)
	if audits != 1 {
		t.Fatalf("audit events = %d", audits)
	}
	if rec := setupRequest(a, `{"code":"abc123code","username":"two","password":"a-long-enough-pass"}`); rec.Code != http.StatusConflict {
		t.Fatalf("second setup: %d", rec.Code)
	}
}

// A configured key is kept: no file is written and no recovery key is returned.
func TestFirstRunSetupKeepsConfiguredKey(t *testing.T) {
	db := newEnrollmentTestDB(t)
	dir := t.TempDir()
	t.Setenv("OPENMANAGE_DATA_DIR", dir)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	resetSetupState(t, "codecode1234")
	a := &app{db: db}
	rec := setupRequest(a, `{"code":"codecode1234","username":"boss","password":"a-long-enough-pass"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"recovery_key":""`) {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, keyFileName)); !os.IsNotExist(err) {
		t.Fatal("key file written although a key was configured")
	}
}

// Five wrong codes block the address, even for the right code.
func TestFirstRunSetupRateLimit(t *testing.T) {
	setupFailureSleep = 0
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_DATA_DIR", t.TempDir())
	resetSetupState(t, "rightcode123")
	a := &app{db: db}
	for i := 0; i < 5; i++ {
		setupRequest(a, `{"code":"nope","username":"boss","password":"a-long-enough-pass"}`)
	}
	if rec := setupRequest(a, `{"code":"rightcode123","username":"boss","password":"a-long-enough-pass"}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("after 5 wrong codes: %d", rec.Code)
	}
}

// Status reports setup only while no user exists and this server armed a code.
func TestFirstRunSetupStatus(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	get := func() string {
		rec := httptest.NewRecorder()
		a.setupStatus(rec, httptest.NewRequest(http.MethodGet, "/api/setup/status", nil))
		return strings.TrimSpace(rec.Body.String())
	}
	resetSetupState(t, "")
	if got := get(); got != `{"needs_setup":false}` {
		t.Fatalf("not armed: %s", got)
	}
	resetSetupStateRaw("somecode")
	if got := get(); got != `{"needs_setup":true}` {
		t.Fatalf("armed: %s", got)
	}
	if _, err := db.Exec(context.Background(), `INSERT INTO users(username,password_hash,role) VALUES('x','x','admin')`); err != nil {
		t.Fatal(err)
	}
	if got := get(); got != `{"needs_setup":false}` {
		t.Fatalf("user exists: %s", got)
	}
}

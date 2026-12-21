package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

// First-run setup (N1a). A fresh install with no OPENMANAGE_ADMIN_* variables prints a
// one-time setup code to the server log. The browser then asks for that code, an
// administrator name and password, and (when OPENMANAGE_ENCRYPTION_KEY is not set) the
// server makes the encryption key, stores it in a private file outside the database and
// returns it once as the recovery key. Nothing here touches a device.

const (
	keyFileName      = "encryption.key"
	setupBodyLimit   = 4 * 1024
	setupMinPassword = 12
	setupMaxPassword = 72 // bcrypt input limit
)

var setupCodeState struct {
	sync.Mutex
	code string
}

// setupLimiter bounds setup-code guesses per client address.
var setupLimiter = newLoginRateLimiter(5, 10*time.Minute, 10*time.Minute, 256)

// setupFailureSleep is the delay after a failed setup-code guess. Injectable for tests.
var setupFailureSleep = 300 * time.Millisecond

func dataDir() string { return env("OPENMANAGE_DATA_DIR", "/data") }

func keyFilePath() string { return filepath.Join(dataDir(), keyFileName) }

// readKeyFile returns the stored key text, or "" when there is no readable key file.
func readKeyFile() string {
	raw, err := os.ReadFile(keyFilePath())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// keyFileReadError returns the error for a key file that exists but cannot be read, such as
// one owned by another user after a container UID change. A missing file returns nil.
func keyFileReadError() error {
	_, err := os.ReadFile(keyFilePath())
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// createKeyFile writes a new random key with O_EXCL and mode 0600, so an existing key is
// never replaced. It returns the key in the base64 form the environment variable uses.
func createKeyFile() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	encoded := base64.StdEncoding.EncodeToString(raw)
	// A directory needs the owner execute bit; 0700 is owner-only.
	// nosemgrep
	if err := os.MkdirAll(dataDir(), 0o700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(keyFilePath(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(encoded + "\n"); err != nil {
		f.Close()
		_ = os.Remove(keyFilePath())
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(keyFilePath())
		return "", err
	}
	return encoded, nil
}

func hasUsers(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (bool, error) {
	var exists bool
	err := db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users)").Scan(&exists)
	return exists, err
}

// announceFirstRunSetup makes the setup code and prints it. It does nothing when a user
// already exists.
func announceFirstRunSetup(ctx context.Context, db *pgxpool.Pool) error {
	exists, err := hasUsers(ctx, db)
	if err != nil {
		return err
	}
	codeFile := filepath.Join(dataDir(), "setup-code.txt")
	if exists {
		if runningAsService {
			_ = os.Remove(codeFile) // no longer needed
		}
		return nil
	}
	code, err := randomToken(9) // 12 URL-safe characters
	if err != nil {
		return err
	}
	setupCodeState.Lock()
	setupCodeState.code = code
	setupCodeState.Unlock()
	if !runningAsService {
		log.Printf("OpenManage first-run setup: open the web page and enter setup code %s", code)
	}
	if runningAsService {
		// A service has no console, so the code also goes in a file the Start menu can open.
		if werr := os.WriteFile(codeFile, []byte("OpenManage setup code: "+code+"\r\n"), 0o600); werr != nil {
			log.Printf("write %s: %v", codeFile, werr)
		} else {
			log.Printf("OpenManage first-run setup: the setup code is in %s", codeFile)
		}
	}
	return nil
}

func (a *app) setupStatus(w http.ResponseWriter, r *http.Request) {
	exists, err := hasUsers(r.Context(), a.db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read setup state")
		return
	}
	setupCodeState.Lock()
	armed := setupCodeState.code != ""
	setupCodeState.Unlock()
	// Needs setup only while no user exists AND this server printed a code, so a database
	// emptied behind a running server cannot be claimed without a restart.
	writeJSON(w, http.StatusOK, map[string]bool{"needs_setup": !exists && armed})
}

func (a *app) setupFirstRun(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code       string `json:"code"`
		Username   string `json:"username"`
		Password   string `json:"password"`
		RouterKind string `json:"router_kind,omitempty"`
	}
	if err := decodeJSONBody(w, r, setupBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	clientIP := requestClientIP(r)
	if blocked, retryAfter := setupLimiter.isBlocked(clientIP, time.Now()); blocked {
		writeLoginRateLimited(w, retryAfter)
		return
	}
	setupCodeState.Lock()
	want := setupCodeState.code
	setupCodeState.Unlock()
	if want == "" {
		writeError(w, http.StatusConflict, "setup is already done")
		return
	}
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(in.Code)), []byte(want)) != 1 {
		setupLimiter.recordFailure(clientIP, time.Now())
		time.Sleep(setupFailureSleep)
		writeError(w, http.StatusForbidden, "that setup code is not right")
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	switch {
	case !validUsername.MatchString(in.Username):
		writeError(w, http.StatusBadRequest, "username must start with a letter or number and use only letters, numbers, ., _, - (1 to 64 characters)")
		return
	case len(in.Password) < setupMinPassword:
		writeError(w, http.StatusBadRequest, "the password needs at least 12 characters")
		return
	case len(in.Password) > setupMaxPassword:
		writeError(w, http.StatusBadRequest, "the password can be at most 72 bytes")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not set up the administrator")
		return
	}
	recovery, status, msg := a.finishFirstRun(r.Context(), in.Username, string(hash), in.RouterKind)
	if status != http.StatusOK {
		writeError(w, status, msg)
		return
	}
	setupCodeState.Lock()
	setupCodeState.code = ""
	setupCodeState.Unlock()
	setupLimiter.clear(clientIP)
	log.Printf("first-run setup finished; administrator %q created", in.Username)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "recovery_key": recovery})
}

// finishFirstRun creates the administrator and, if no key is configured, the key file, in
// one step. A key file made here is removed again if the database write fails. It returns
// the new key text (empty when a key was already configured) or an error status.
func (a *app) finishFirstRun(ctx context.Context, username, hash, routerKind string) (string, int, string) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "", http.StatusInternalServerError, "could not set up the administrator"
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "LOCK TABLE users IN EXCLUSIVE MODE"); err != nil {
		return "", http.StatusInternalServerError, "could not set up the administrator"
	}
	if exists, err := hasUsers(ctx, tx); err != nil {
		return "", http.StatusInternalServerError, "could not set up the administrator"
	} else if exists {
		return "", http.StatusConflict, "setup is already done"
	}
	recovery, madeKey := "", false
	if _, keyErr := encryptionKey(); errors.Is(keyErr, errEncryptionKeyMissing) {
		if recovery, err = createKeyFile(); err != nil {
			log.Printf("first-run setup: cannot write the key file: %v", err)
			return "", http.StatusInternalServerError, "OpenManage could not save its encryption key. Make " + dataDir() + " writable, or set OPENMANAGE_ENCRYPTION_KEY."
		}
		madeKey = true
	} else if keyErr != nil {
		return "", http.StatusConflict, "OPENMANAGE_ENCRYPTION_KEY is set but not valid. Fix it or remove it, then restart."
	}
	var id string
	err = tx.QueryRow(ctx, "INSERT INTO users(username,password_hash,role,ui_prefs) VALUES($1,$2,'admin','{\"simple_mode\":true}'::jsonb) RETURNING id::text", username, hash).Scan(&id)
	if err == nil && apOnlyUnlocked {
		switch routerKind {
		case "openwrt", "other", "unknown":
			_, err = tx.Exec(ctx, `INSERT INTO router_settings(id,router_kind,updated_at) VALUES(TRUE,$1,NOW())
				ON CONFLICT (id) DO UPDATE SET router_kind=EXCLUDED.router_kind, updated_at=NOW()`, routerKind)
		}
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, id, "setup.first_run", "user", id, map[string]bool{"key_created": madeKey})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		if madeKey {
			_ = os.Remove(keyFilePath())
		}
		return "", http.StatusInternalServerError, "could not set up the administrator"
	}
	return recovery, http.StatusOK, ""
}

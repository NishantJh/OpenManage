package main

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// Read-only API tokens (security review P10). Stored hashed, shown once, expiry required, GET only,
// and only on an allowlist of paths that never reveal a secret. A token acts as a read-only user.
const (
	apiTokenPrefix  = "omt_"
	apiTokenMaxLive = 20
	apiTokenMaxDays = 365
)

// Paths a token may read. Anything not listed is refused, so a new endpoint is closed to tokens by default.
var apiTokenAllowed = []string{
	"/api/devices", "/api/attention", "/api/network-state", "/api/ipam", "/api/usage",
	"/api/monitoring/history", "/api/wifi-clients", "/api/wifi-client-events", "/api/wifi/score", "/api/wifi/coverage", "/api/wifi/usteer",
	"/api/firmware/releases", "/api/firmware/rollouts", "/api/network/topology", "/api/auth/me",
	"/api/network/links",
	// Roaming findings, plan and apply history: names, channels, power and roaming options only.
	"/api/wifi/advisor", "/api/wifi/roaming-check", "/api/wifi/roaming-excluded", "/api/wifi/roaming-learned",
	"/api/wifi/roaming-profile/runs", "/api/wifi/optimize",
}

// Path parts that reveal secrets or stored files, refused even under an allowed prefix.
var apiTokenDenied = []string{"wifi-secret", "/secrets", "guest-pass", "backups", "qr.svg", "config-snapshots", "/settings", "radius"}

// Per-token request limit: a fixed one-minute window, kept in memory. A token over the limit gets 429.
const apiTokenRatePerMinute = 120

var apiTokenRate = struct {
	sync.Mutex
	win   map[string]int
	start time.Time
}{win: map[string]int{}}

// apiTokenAllow counts one request for the token and reports whether it is within the limit.
func apiTokenAllow(id string, now time.Time) bool {
	apiTokenRate.Lock()
	defer apiTokenRate.Unlock()
	if now.Sub(apiTokenRate.start) >= time.Minute {
		apiTokenRate.win = map[string]int{}
		apiTokenRate.start = now
	}
	apiTokenRate.win[id]++
	return apiTokenRate.win[id] <= apiTokenRatePerMinute
}

// apiTokenReadActions are the role-gated reads a token may also do. apiTokenMayRead still
// limits tokens to GET on the allowed paths.
var apiTokenReadActions = map[string]bool{
	"wifi_advisor_radio_plan": true, "wifi_roaming_excluded": true, "wifi_roaming_learned": true,
	"list_roaming_runs": true, "list_wifi_optimize": true, "get_wifi_optimize": true,
}

func apiTokenMayRead(method, path string) bool {
	if method != http.MethodGet && method != http.MethodHead {
		return false
	}
	for _, bad := range apiTokenDenied {
		if strings.Contains(path, bad) {
			return false
		}
	}
	for _, ok := range apiTokenAllowed {
		if path == ok || strings.HasPrefix(path, ok+"/") {
			return true
		}
	}
	return false
}

// tokenUser resolves a Bearer token to a read-only user and the token id, or false.
// The first use after an idle hour is audited with the client address; busy tokens are not logged per request.
// The rate limit protects handlers, not this lookup, so its map keys stay limited to real token ids.
func (a *app) tokenUser(r *http.Request) (authUser, string, bool) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer "+apiTokenPrefix) {
		return authUser{}, "", false
	}
	tok := strings.TrimPrefix(h, "Bearer ")
	var u authUser
	var id string
	err := a.db.QueryRow(r.Context(), `SELECT t.id::text,u.id::text,u.username FROM api_tokens t JOIN users u ON u.id=t.user_id
		WHERE t.token_hash=$1 AND t.revoked_at IS NULL AND t.expires_at>NOW() AND u.disabled_at IS NULL`, tokenHash(tok)).Scan(&id, &u.ID, &u.Username)
	if err != nil {
		return authUser{}, "", false
	}
	ip := requestClientIP(r)
	// One atomic claim: only the request that moves last_used_at past an idle hour writes the audit row.
	_ = a.inTx(r.Context(), func(tx pgx.Tx) error {
		var claimed string
		err := tx.QueryRow(r.Context(), `UPDATE api_tokens SET last_used_at=NOW(),last_used_ip=$2
			WHERE id=$1 AND (last_used_at IS NULL OR last_used_at<NOW()-INTERVAL '1 hour') RETURNING id::text`, id, ip).Scan(&claimed)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		return insertAuditEvent(r.Context(), tx, u.ID, "api_token.use", "api_token", id, map[string]string{"ip": ip})
	})
	_, _ = a.db.Exec(r.Context(), `UPDATE api_tokens SET last_used_at=NOW(),last_used_ip=$2 WHERE id=$1 AND last_used_at<NOW()-INTERVAL '1 minute'`, id, ip)
	u.Role = roleReadonly
	return u, id, true
}

type apiTokenRecord struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	LastUsedIP *string    `json:"last_used_ip"`
}

func (a *app) listAPITokens(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_api_tokens") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id::text,name,created_at,expires_at,last_used_at,last_used_ip FROM api_tokens
		WHERE revoked_at IS NULL AND expires_at>NOW() ORDER BY created_at DESC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load tokens")
		return
	}
	defer rows.Close()
	out := []apiTokenRecord{}
	for rows.Next() {
		var t apiTokenRecord
		if err := rows.Scan(&t.ID, &t.Name, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.LastUsedIP); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read tokens")
			return
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not read tokens")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *app) createAPIToken(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "create_api_token") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var in struct {
		Name    string `json:"name"`
		Days    int    `json:"days"`
		TwoStep string `json:"code"`
	}
	if err := decodeJSONBody(w, r, userBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) < 1 || len(in.Name) > 64 {
		writeError(w, http.StatusBadRequest, "name must be 1 to 64 characters")
		return
	}
	if in.Days < 1 || in.Days > apiTokenMaxDays {
		writeError(w, http.StatusBadRequest, "expiry must be 1 to 365 days")
		return
	}
	if a.totpEnabled(r.Context(), user.ID) && !a.checkSecondFactor(r.Context(), user.ID, in.TwoStep) {
		writeError(w, http.StatusForbidden, "two-step code is not valid")
		return
	}
	var live int
	if err := a.db.QueryRow(r.Context(), `SELECT COUNT(*) FROM api_tokens WHERE revoked_at IS NULL AND expires_at>NOW()`).Scan(&live); err != nil || live >= apiTokenMaxLive {
		writeError(w, http.StatusConflict, "too many active tokens; revoke one first")
		return
	}
	raw, err := randomToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not make token")
		return
	}
	token := apiTokenPrefix + raw
	var rec apiTokenRecord
	err = a.inTx(r.Context(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `INSERT INTO api_tokens(user_id,name,token_hash,expires_at)
			VALUES($1,$2,$3,NOW()+make_interval(days=>$4)) RETURNING id::text,name,created_at,expires_at,last_used_at`,
			user.ID, in.Name, tokenHash(token), in.Days).Scan(&rec.ID, &rec.Name, &rec.CreatedAt, &rec.ExpiresAt, &rec.LastUsedAt); err != nil {
			return err
		}
		return insertAuditEvent(r.Context(), tx, user.ID, "api_token.create", "api_token", rec.ID, map[string]any{"name": rec.Name, "days": in.Days})
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "record": rec})
}

func (a *app) revokeAPIToken(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "revoke_api_token") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid token id")
		return
	}
	var notFound bool
	err := a.inTx(r.Context(), func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE api_tokens SET revoked_at=NOW() WHERE id=$1 AND revoked_at IS NULL`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			notFound = true
			return nil
		}
		return insertAuditEvent(r.Context(), tx, user.ID, "api_token.revoke", "api_token", id, map[string]string{})
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not revoke token")
		return
	}
	if notFound {
		writeError(w, http.StatusNotFound, "token not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

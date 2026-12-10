package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- RFC 6238 TOTP is defined over HMAC-SHA1; authenticator apps need it.
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Two-step login (TOTP, RFC 6238). Optional and off by default: each user turns it on for their own
// account; nobody is forced. The secret is sealed with the encryption key; recovery codes are stored
// as hashes and each works once.
const (
	totpAAD           = "openmanage:totp:v1"
	totpPeriod        = 30
	totpDigits        = 6
	recoveryCodeCount = 10
)

var totpEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func newTOTPSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return totpEncoding.EncodeToString(b), nil
}

func totpCodeAt(secret string, step int64) (string, error) {
	key, err := totpEncoding.DecodeString(strings.ToUpper(secret))
	if err != nil {
		return "", err
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step)) // #nosec G115 -- step is a positive time counter
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	bin := (uint32(sum[off])&0x7f)<<24 | uint32(sum[off+1])<<16 | uint32(sum[off+2])<<8 | uint32(sum[off+3])
	return fmt.Sprintf("%0*d", totpDigits, bin%1000000), nil
}

// totpMatch returns the matched time step (allowing one step of clock drift each way), or 0.
func totpMatch(secret, code string, now time.Time) int64 {
	code = strings.TrimSpace(code)
	if len(code) != totpDigits {
		return 0
	}
	cur := now.Unix() / totpPeriod
	for _, d := range []int64{0, -1, 1} {
		want, err := totpCodeAt(secret, cur+d)
		if err == nil && hmac.Equal([]byte(want), []byte(code)) {
			return cur + d
		}
	}
	return 0
}

func totpURI(secret, username string) string {
	label := url.PathEscape("OpenManage:" + username)
	q := url.Values{"secret": {secret}, "issuer": {"OpenManage"}, "digits": {"6"}, "period": {"30"}}
	return "otpauth://totp/" + label + "?" + q.Encode()
}

func normalizeRecoveryCode(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	return strings.NewReplacer("-", "", " ", "").Replace(code)
}

func newRecoveryCodes() ([]string, error) {
	out := make([]string, recoveryCodeCount)
	for i := range out {
		b := make([]byte, 5)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		s := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)) // 8 chars
		out[i] = s[:4] + "-" + s[4:]
	}
	return out, nil
}

func (a *app) totpSecret(ctx context.Context, userID string, wantEnabled bool) (string, error) {
	var ct []byte
	err := a.db.QueryRow(ctx, `SELECT secret_ciphertext FROM user_totp WHERE user_id=$1 AND enabled=$2`, userID, wantEnabled).Scan(&ct)
	if err != nil {
		return "", err
	}
	key, err := encryptionKey()
	if err != nil {
		return "", err
	}
	plain, err := openSecret(key, ct, totpAAD+":"+userID)
	return string(plain), err
}

// totpEnabled reports whether the user has two-step login on.
func (a *app) totpEnabled(ctx context.Context, userID string) bool {
	var on bool
	err := a.db.QueryRow(ctx, `SELECT enabled FROM user_totp WHERE user_id=$1`, userID).Scan(&on)
	return err == nil && on
}

// checkSecondFactor accepts a current authenticator code (each time step once) or an unused recovery code.
func (a *app) checkSecondFactor(ctx context.Context, userID, code string) bool {
	if len(strings.TrimSpace(code)) > 32 {
		return false
	}
	if secret, err := a.totpSecret(ctx, userID, true); err == nil {
		if step := totpMatch(secret, code, time.Now()); step > 0 {
			tag, err := a.db.Exec(ctx, `UPDATE user_totp SET last_step=$2 WHERE user_id=$1 AND enabled AND last_step<$2`, userID, step)
			return err == nil && tag.RowsAffected() == 1
		}
	}
	norm := normalizeRecoveryCode(code)
	if len(norm) != 8 {
		return false
	}
	tag, err := a.db.Exec(ctx, `UPDATE user_recovery_codes SET used_at=NOW() WHERE user_id=$1 AND code_hash=$2 AND used_at IS NULL`, userID, tokenHash(norm))
	return err == nil && tag.RowsAffected() == 1
}

func (a *app) totpStatus(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "view_own_two_step") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	left := 0
	_ = a.db.QueryRow(r.Context(), `SELECT COUNT(*) FROM user_recovery_codes WHERE user_id=$1 AND used_at IS NULL`, user.ID).Scan(&left)
	writeJSON(w, http.StatusOK, map[string]any{"enabled": a.totpEnabled(r.Context(), user.ID), "recovery_left": left})
}

// startTOTP makes a new pending secret (password re-check). Refused while two-step is already on.
func (a *app) startTOTP(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "manage_own_two_step") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var in struct {
		Password string `json:"password"`
	}
	if err := decodeJSONBody(w, r, userBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if a.totpEnabled(r.Context(), user.ID) {
		writeError(w, http.StatusConflict, "two-step login is already on")
		return
	}
	if !a.verifyUserPassword(w, r, user.ID, in.Password, "password is incorrect") {
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	secret, err := newTOTPSecret()
	if err == nil {
		var ct []byte
		if ct, err = sealSecret(key, []byte(secret), totpAAD+":"+user.ID); err == nil {
			_, err = a.db.Exec(r.Context(), `INSERT INTO user_totp(user_id,secret_ciphertext,enabled) VALUES($1,$2,FALSE)
				ON CONFLICT (user_id) DO UPDATE SET secret_ciphertext=$2, enabled=FALSE, last_step=0, created_at=NOW(), enabled_at=NULL`, user.ID, ct)
		}
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start two-step setup")
		return
	}
	uri := totpURI(secret, user.Username)
	svg, _ := guestQRSVG(uri) // QR is a convenience; the typed key always works
	writeJSON(w, http.StatusOK, map[string]string{"secret": secret, "uri": uri, "qr_svg": string(svg)})
}

// enableTOTP turns two-step on once the user proves the app shows a valid code, and returns the recovery codes once.
func (a *app) enableTOTP(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "manage_own_two_step") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var in struct {
		Code string `json:"code"`
	}
	if err := decodeJSONBody(w, r, userBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if blocked, retry := loginAttempts.isBlocked("totp:"+user.ID, time.Now()); blocked {
		writeLoginRateLimited(w, retry)
		return
	}
	secret, err := a.totpSecret(r.Context(), user.ID, false)
	if err != nil {
		writeError(w, http.StatusConflict, "start two-step setup first")
		return
	}
	step := totpMatch(secret, in.Code, time.Now())
	if step == 0 {
		loginAttempts.recordFailure("totp:"+user.ID, time.Now())
		writeError(w, http.StatusForbidden, "that code does not match; check the phone clock and try again")
		return
	}
	codes, err := newRecoveryCodes()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not make recovery codes")
		return
	}
	err = a.inTx(r.Context(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE user_totp SET enabled=TRUE, enabled_at=NOW(), last_step=$2 WHERE user_id=$1 AND NOT enabled`, user.ID, step); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM user_recovery_codes WHERE user_id=$1`, user.ID); err != nil {
			return err
		}
		for _, c := range codes {
			if _, err := tx.Exec(r.Context(), `INSERT INTO user_recovery_codes(user_id,code_hash) VALUES($1,$2)`, user.ID, tokenHash(normalizeRecoveryCode(c))); err != nil {
				return err
			}
		}
		return insertAuditEvent(r.Context(), tx, user.ID, "auth.two_step_on", "user", user.ID, map[string]string{})
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not turn on two-step login")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

// disableTOTP needs the password and a current code (or recovery code).
func (a *app) disableTOTP(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "manage_own_two_step") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decodeJSONBody(w, r, userBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if blocked, retry := loginAttempts.isBlocked("totp:"+user.ID, time.Now()); blocked {
		writeLoginRateLimited(w, retry)
		return
	}
	if !a.verifyUserPassword(w, r, user.ID, in.Password, "password is incorrect") {
		return
	}
	if !a.totpEnabled(r.Context(), user.ID) {
		writeError(w, http.StatusConflict, "two-step login is not on")
		return
	}
	if !a.checkSecondFactor(r.Context(), user.ID, in.Code) {
		loginAttempts.recordFailure("totp:"+user.ID, time.Now())
		writeError(w, http.StatusForbidden, "that code is not valid")
		return
	}
	err := a.inTx(r.Context(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `DELETE FROM user_totp WHERE user_id=$1`, user.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM user_recovery_codes WHERE user_id=$1`, user.ID); err != nil {
			return err
		}
		return insertAuditEvent(r.Context(), tx, user.ID, "auth.two_step_off", "user", user.ID, map[string]string{})
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not turn off two-step login")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// twoStepUsers lists user ids that have two-step on, for the Admin People view.
func (a *app) twoStepUsers(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	rows, err := a.db.Query(ctx, `SELECT user_id::text FROM user_totp WHERE enabled`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	if rows.Err() != nil {
		return nil
	}
	return out
}

var errNoTx = errors.New("no database")

func (a *app) inTx(ctx context.Context, fn func(pgx.Tx) error) error {
	if a.db == nil {
		return errNoTx
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// A token request is audited once after an idle hour, records the client address, and
// is refused once it passes the per-minute limit. Skips without OPENMANAGE_TEST_DATABASE_URL.
func TestAPITokenUseAuditLastIPAndRateLimit(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	_, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ctx := context.Background()
	token := apiTokenPrefix + "test-token-value-not-real"
	var id string
	if err := db.QueryRow(ctx, `INSERT INTO api_tokens(user_id,name,token_hash,expires_at)
		VALUES($1,'t',$2,NOW()+INTERVAL '1 day') RETURNING id::text`, userID, tokenHash(token)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	h := a.authMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	call := func() int {
		req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
		req.RemoteAddr = "192.0.2.7:5555"
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if c := call(); c != http.StatusOK {
		t.Fatalf("first call: %d", c)
	}
	if c := call(); c != http.StatusOK {
		t.Fatalf("second call: %d", c)
	}
	var uses int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_events WHERE action='api_token.use' AND resource_id=$1`, id).Scan(&uses); err != nil || uses != 1 {
		t.Fatalf("api_token.use events = %d (%v), want 1", uses, err)
	}
	var ip string
	if err := db.QueryRow(ctx, `SELECT COALESCE(last_used_ip,'') FROM api_tokens WHERE id=$1`, id).Scan(&ip); err != nil || ip != "192.0.2.7" {
		t.Fatalf("last_used_ip = %q (%v)", ip, err)
	}
	rec := httptest.NewRecorder()
	a.listAPITokens(rec, attentionTestRequest(http.MethodGet, "/api/api-tokens", userID, "admin", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "192.0.2.7") {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	last := 0
	for i := 0; i < apiTokenRatePerMinute+1; i++ {
		last = call()
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("over limit status = %d, want 429", last)
	}
}

// A burst after an idle hour writes one audit row, not one per request.
func TestAPITokenIdleBurstAuditsOnce(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	_, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ctx := context.Background()
	token := apiTokenPrefix + "burst-token-value-not-real"
	var id string
	if err := db.QueryRow(ctx, `INSERT INTO api_tokens(user_id,name,token_hash,expires_at,last_used_at)
		VALUES($1,'b',$2,NOW()+INTERVAL '1 day',NOW()-INTERVAL '3 hours') RETURNING id::text`, userID, tokenHash(token)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			if _, _, ok := a.tokenUser(req); !ok {
				t.Error("token refused")
			}
		}()
	}
	wg.Wait()
	var n int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_events WHERE action='api_token.use' AND resource_id=$1`, id).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit rows = %d (%v), want 1", n, err)
	}
}

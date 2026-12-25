package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestAttentionDismissIsPerUserAndExpires exercises the attention endpoints against
// PostgreSQL: dismissing a note hides it for that user only, an expired dismissal stops
// hiding it, Restore removes the row, and a warning cannot be hidden this way.
func TestAttentionDismissIsPerUserAndExpires(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	user := func(name string) string {
		t.Helper()
		var id string
		if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role)
			VALUES($1,'not-a-real-hash','admin') RETURNING id::text`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	user1, user2 := user("attention-user-1"), user("attention-user-2")
	if _, err := a.db.Exec(ctx, `UPDATE devices SET status='offline', last_seen_at=NOW()-INTERVAL '3 hours' WHERE id=$1`,
		ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	offlineKey := "device_offline:" + ids["AP1"]
	noteKey := "setup:monitoring" // the test app leaves monitoring off, so this note exists

	list := func(userID string) attentionResponse {
		t.Helper()
		rec := httptest.NewRecorder()
		a.listAttention(rec, attentionTestRequest(http.MethodGet, "/api/attention", userID, "admin", ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}
		var out attentionResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	dismiss := func(userID, key string) {
		t.Helper()
		req := attentionTestRequest(http.MethodPost, "/api/attention/"+key+"/dismiss", userID, "admin", `{"days":7}`)
		req.SetPathValue("key", key)
		rec := httptest.NewRecorder()
		a.dismissAttention(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("dismiss %s: %d %s", key, rec.Code, rec.Body)
		}
	}

	first := list(user1)
	if !attentionHasKey(first.Items, offlineKey) || !attentionHasKey(first.Items, noteKey) {
		t.Fatalf("feed is missing the offline device or the monitoring note: %+v", first.Items)
	}

	dismiss(user1, noteKey)
	after := list(user1)
	if attentionHasKey(after.Items, noteKey) {
		t.Fatal("dismissed note still visible to its user")
	}
	if !attentionHasDismissed(after.Dismissed, noteKey) {
		t.Fatalf("dismissed note not listed for restore: %+v", after.Dismissed)
	}
	if !attentionHasKey(after.Items, offlineKey) {
		t.Fatal("dismissing a note hid an unrelated warning")
	}
	if !attentionHasKey(list(user2).Items, noteKey) {
		t.Fatal("one user's dismissal hid the item for another user")
	}

	if _, err := a.db.Exec(ctx, `UPDATE attention_dismissals SET dismissed_until=NOW()-INTERVAL '1 minute'
		WHERE user_id=$1 AND item_key=$2`, user1, noteKey); err != nil {
		t.Fatal(err)
	}
	if !attentionHasKey(list(user1).Items, noteKey) {
		t.Fatal("expired dismissal still hides the item")
	}

	// A warning must not be hideable from the attention feed.
	req := attentionTestRequest(http.MethodPost, "/api/attention/"+offlineKey+"/dismiss", user1, "admin", `{"days":7}`)
	req.SetPathValue("key", offlineKey)
	rec := httptest.NewRecorder()
	a.dismissAttention(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("dismiss warning: status %d, want 400: %s", rec.Code, rec.Body)
	}

	dismiss(user1, noteKey)
	req = attentionTestRequest(http.MethodDelete, "/api/attention/"+noteKey, user1, "admin", "")
	req.SetPathValue("key", noteKey)
	rec = httptest.NewRecorder()
	a.restoreAttention(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	if !attentionHasKey(list(user1).Items, noteKey) {
		t.Fatal("item not visible after Restore")
	}
}

// A failing optional source must be named in `unavailable`, not silently dropped: Home must
// be able to say a check is missing instead of "Nothing needs you".
func TestAttentionUnavailableSourceIsReported(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `DROP TABLE best_practice_dismissals`); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	a.listAttention(rec, attentionTestRequest(http.MethodGet, "/api/attention", testUserID, "admin", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var out attentionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !attentionHasUnavailable(out.Unavailable, "best_practice") {
		t.Fatalf("unavailable = %v, want best_practice", out.Unavailable)
	}
	if len(out.Items) == 0 {
		t.Fatal("one broken source hid the whole feed")
	}
}

// A device that has never answered becomes an item once checks are on; while checks are off,
// the setup note is the explanation and the device is not blamed.
func TestAttentionNeverReachedDevice(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `UPDATE monitoring_settings SET enabled=TRUE`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE devices SET status='unknown', last_seen_at=NOW()-INTERVAL '2 days' WHERE id=$1`, ids["AP3"]); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	a.listAttention(rec, attentionTestRequest(http.MethodGet, "/api/attention", testUserID, "admin", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var out attentionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !attentionHasKey(out.Items, "device_never:"+ids["AP3"]) {
		t.Fatalf("never-reached device missing: %+v", out.Items)
	}
}

// Read-only users cannot dismiss, so no note should advertise a dismiss action to them.
func TestAttentionReadOnlyNotesAreNotDismissible(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	rec := httptest.NewRecorder()
	a.listAttention(rec, attentionTestRequest(http.MethodGet, "/api/attention", testUserID, "readonly", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var out attentionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	notes := 0
	for _, item := range out.Items {
		if item.Severity == "note" {
			notes++
			if item.Dismissible {
				t.Fatalf("read-only note is dismissible: %+v", item)
			}
		}
	}
	if notes == 0 {
		t.Fatal("test fleet has no note items to check")
	}
}

// Drift and stale-backup items come straight from stored rows; this also checks the
// singular/plural detail and that warnings are not dismissible while stale-backup notes are.
func TestAttentionDriftAndStaleBackup(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO config_snapshots(device_id,drift,digest,size_bytes,option_count,ciphertext)
		VALUES($1,TRUE,'d',1,0,'\x00')`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO device_backups(id,device_id,captured_at,digest,size_bytes,file_count,ciphertext)
		VALUES(gen_random_uuid(),$1,NOW()-INTERVAL '40 days','d',1,0,'\x00')`, ids["AP2"]); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	a.listAttention(rec, attentionTestRequest(http.MethodGet, "/api/attention", testUserID, "admin", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var out attentionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	find := func(key string) *attentionItem {
		for i := range out.Items {
			if out.Items[i].Key == key {
				return &out.Items[i]
			}
		}
		return nil
	}
	drift := find("drift:" + ids["AP1"])
	if drift == nil || drift.Severity != "warning" || drift.Dismissible {
		t.Fatalf("drift item = %+v", drift)
	}
	if !strings.Contains(drift.Detail, "1 saved snapshot differs") {
		t.Fatalf("drift detail = %q", drift.Detail)
	}
	backup := find("backup_stale:" + ids["AP2"])
	if backup == nil || backup.Severity != "note" || !backup.Dismissible {
		t.Fatalf("stale backup item = %+v", backup)
	}
}

func TestAttentionDismissRequiresOperator(t *testing.T) {
	t.Parallel()
	req := attentionTestRequest(http.MethodPost, "/api/attention/x/dismiss", testUserID, "readonly", `{"days":7}`)
	req.SetPathValue("key", "setup:monitoring")
	rec := httptest.NewRecorder()
	(&app{}).dismissAttention(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", rec.Code)
	}
}

// Best-practice findings need the admin-only config-export role, so operators and read-only
// users do not see them even though the rest of the feed is shared. They keep their own
// per-device dismissals.
func TestAttentionBestPracticeHiddenFromNonAdmins(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	var userID string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role)
		VALUES('attention-admin','not-a-real-hash','admin') RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	a.attention.at = time.Now()
	a.attention.items = []attentionItem{{
		Key: "best_practice:x", Severity: "note", Source: "best_practice",
		Title: "A finding", Detail: "Details", Since: time.Now(), Dismissible: false,
	}}
	visible := func(role string) bool {
		t.Helper()
		rec := httptest.NewRecorder()
		a.listAttention(rec, attentionTestRequest(http.MethodGet, "/api/attention", userID, role, ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("list as %s: %d %s", role, rec.Code, rec.Body)
		}
		var out attentionResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return attentionHasKey(out.Items, "best_practice:x")
	}
	if !visible("admin") {
		t.Fatal("admin cannot see the best-practice item")
	}
	for _, role := range []string{"operator", "readonly"} {
		if visible(role) {
			t.Fatalf("%s user can see a best-practice item", role)
		}
	}
	req := attentionTestRequest(http.MethodPost, "/api/attention/best_practice:x/dismiss", userID, "admin", `{"days":7}`)
	req.SetPathValue("key", "best_practice:x")
	rec := httptest.NewRecorder()
	a.dismissAttention(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("dismiss best-practice item: status %d, want 400: %s", rec.Code, rec.Body)
	}
	for _, role := range []string{"operator", "readonly"} {
		req := attentionTestRequest(http.MethodPost, "/api/attention/best_practice:x/dismiss", userID, role, `{"days":7}`)
		req.SetPathValue("key", "best_practice:x")
		rec := httptest.NewRecorder()
		a.dismissAttention(rec, req)
		want := http.StatusNotFound
		if role == "readonly" {
			want = http.StatusForbidden
		}
		if rec.Code != want {
			t.Fatalf("%s probe: status %d, want %d: %s", role, rec.Code, want, rec.Body)
		}
	}
}

// A dismissal hides the note it was made for. If the same key later becomes a warning, the
// warning must be visible again (for example a nearly full DHCP pool becoming full).
func TestAttentionDismissalDoesNotHideEscalatedWarning(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	var userID string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role)
		VALUES('attention-escalation','not-a-real-hash','admin') RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	key := "ipam_pool:test-key"
	if _, err := a.db.Exec(ctx, `INSERT INTO attention_dismissals(user_id,item_key,dismissed_until)
		VALUES($1,$2,NOW()+INTERVAL '7 days')`, userID, key); err != nil {
		t.Fatal(err)
	}
	// Inject a cache entry so the test does not need a full router snapshot. Tests run on one
	// goroutine, so this is safe without the cache mutex.
	setItem := func(severity string) {
		a.attention.at = time.Now()
		a.attention.items = []attentionItem{{
			Key: key, Severity: severity, Source: "ipam", Title: "Pool", Since: time.Now(),
			Dismissible: severity == "note",
		}}
	}
	list := func() attentionResponse {
		t.Helper()
		rec := httptest.NewRecorder()
		a.listAttention(rec, attentionTestRequest(http.MethodGet, "/api/attention", userID, "admin", ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}
		var out attentionResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	setItem("warning")
	if !attentionHasKey(list().Items, key) {
		t.Fatal("an earlier note dismissal hid a warning")
	}
	setItem("note")
	if attentionHasKey(list().Items, key) {
		t.Fatal("the dismissal stopped hiding the note it was made for")
	}
}

func attentionTestRequest(method, path, userID, role, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	return req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: role}))
}

func attentionHasKey(items []attentionItem, key string) bool {
	for _, item := range items {
		if item.Key == key {
			return true
		}
	}
	return false
}

func attentionHasDismissed(items []attentionDismissed, key string) bool {
	for _, item := range items {
		if item.Key == key {
			return true
		}
	}
	return false
}

func attentionHasUnavailable(sources []string, source string) bool {
	for _, s := range sources {
		if s == source {
			return true
		}
	}
	return false
}

// A scheduled backup that has not verified for three intervals raises a warning, a recent one
// does not, and nothing is raised while scheduled backups are off.
func TestAttentionOverdueScheduledBackup(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO device_backups(id,device_id,captured_at,last_verified_at,digest,size_bytes,file_count,ciphertext)
		VALUES(gen_random_uuid(),$1,NOW()-INTERVAL '10 days',NOW()-INTERVAL '10 days','d',1,0,'\x00')`, ids["AP2"]); err != nil {
		t.Fatal(err)
	}
	has := func() bool {
		items, err := a.attentionBackupItems(ctx, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			if it.Key == "backup_overdue:"+ids["AP2"] {
				return it.Severity == "warning" && !it.Dismissible
			}
		}
		return false
	}
	if _, err := a.db.Exec(ctx, `UPDATE monitoring_settings SET backups_enabled=FALSE WHERE id=TRUE`); err != nil {
		t.Fatal(err)
	}
	if has() {
		t.Fatal("overdue raised while scheduled backups are off")
	}
	if _, err := a.db.Exec(ctx, `UPDATE monitoring_settings SET backups_enabled=TRUE, backup_interval_seconds=86400 WHERE id=TRUE`); err != nil {
		t.Fatal(err)
	}
	if !has() {
		t.Fatal("overdue not raised for a 10 day old verification on a daily schedule")
	}
	if _, err := a.db.Exec(ctx, `UPDATE device_backups SET last_verified_at=NOW() WHERE device_id=$1`, ids["AP2"]); err != nil {
		t.Fatal(err)
	}
	if has() {
		t.Fatal("overdue raised for a fresh verification")
	}
}

// Update checks are off by default, so the feed must say that nothing was compared.
func TestAttentionSaysWhenFirmwareIsNotChecked(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	if got := a.firmwareCheckState(t.Context(), nil); got != "off" {
		t.Fatalf("default settings: got %q, want off", got)
	}
	if _, err := db.Exec(t.Context(), `INSERT INTO firmware_settings (id, build_server_enabled, build_server_url)
		VALUES (TRUE, TRUE, 'https://sysupgrade.openwrt.org')
		ON CONFLICT (id) DO UPDATE SET build_server_enabled = TRUE`); err != nil {
		t.Fatal(err)
	}
	if got := a.firmwareCheckState(t.Context(), nil); got != "on" {
		t.Fatalf("build server on: got %q, want on", got)
	}
}

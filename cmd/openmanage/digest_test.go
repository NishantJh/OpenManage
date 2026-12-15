package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDigestDue(t *testing.T) {
	monday := time.Date(2026, 11, 9, 9, 5, 0, 0, time.Local)
	if !digestDue(monday, 1, 9) {
		t.Fatal("Monday 09:xx should be due for Monday at 09")
	}
	if digestDue(monday, 2, 9) || digestDue(monday, 1, 10) {
		t.Fatal("wrong day or hour was due")
	}
	sunday := time.Date(2026, 11, 15, 18, 0, 0, 0, time.Local)
	if !digestDue(sunday, 7, 18) {
		t.Fatal("Sunday should map to ISO day 7")
	}
}

func TestDigestText(t *testing.T) {
	now := time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)
	items := []attentionItem{
		{Source: "setup", Title: "Device checks are off"},
		{Source: "devices", Title: "An AP is offline"},
		{Source: "drift", Title: "Unreviewed changes"},
		{Source: "backups", Title: "No backup"},
		{Source: "firmware", Title: "Update available"},
		{Source: "advisor", Title: "Devices cling"},
		{Source: "ipam", Title: "Pool is full"},
	}
	text := digestText(items, []string{"firmware"}, 2, 3, now)
	for _, want := range []string{
		"OpenManage weekly digest - Sat 14 Nov 2026",
		"Needs attention:",
		"- An AP is offline",
		"- Devices cling",
		"And 1 more in OpenManage.",
		"Wi-Fi changes this week: 2 optimize runs and 3 automatic channel changes.",
		"Some checks could not run: firmware.",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("digest text missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Device checks are off") || strings.Contains(text, "- Pool is full") {
		t.Fatalf("setup or sixth item leaked:\n%s", text)
	}
	quiet := digestText(nil, nil, 0, 0, now)
	if !strings.Contains(quiet, "Nothing needs attention this week.") || !strings.Contains(quiet, "No Wi-Fi changes were applied this week.") {
		t.Fatalf("quiet digest = %q", quiet)
	}
}

func TestMaybeSendDigestClaimsOnce(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	a := &app{db: db}
	var dest string
	if err := db.QueryRow(ctx, `INSERT INTO chat_destinations(kind,label,secret_ciphertext)
		VALUES('telegram','digest','\x00') RETURNING id::text`).Scan(&dest); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := db.Exec(ctx, `UPDATE monitoring_settings SET digest_enabled=TRUE,
		digest_weekday=$1, digest_hour=$2, alert_destination_id=$3`, digestISODay(now), now.Hour(), dest); err != nil {
		t.Fatal(err)
	}
	calls := 0
	var gotDest, gotText string
	a.digestSend = func(_ context.Context, destinationID, title, text string) error {
		calls++
		gotDest, gotText = destinationID, text
		return nil
	}
	a.maybeSendDigest(ctx)
	if calls != 1 || gotDest != dest || !strings.Contains(gotText, "OpenManage weekly digest") {
		t.Fatalf("first send: calls=%d dest=%q text=%q", calls, gotDest, gotText)
	}
	var sent *time.Time
	if err := db.QueryRow(ctx, `SELECT digest_last_sent_at FROM monitoring_settings WHERE id=TRUE`).Scan(&sent); err != nil {
		t.Fatal(err)
	}
	if sent == nil {
		t.Fatal("digest_last_sent_at was not recorded")
	}
	a.maybeSendDigest(ctx)
	if calls != 1 {
		t.Fatalf("second call sent again (%d)", calls)
	}
}

func TestMaybeSendDigestRetriesAfterFailure(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	a := &app{db: db}
	var dest string
	if err := db.QueryRow(ctx, `INSERT INTO chat_destinations(kind,label,secret_ciphertext)
		VALUES('telegram','digest','\x00') RETURNING id::text`).Scan(&dest); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := db.Exec(ctx, `UPDATE monitoring_settings SET digest_enabled=TRUE,
		digest_weekday=$1, digest_hour=$2, alert_destination_id=$3`, digestISODay(now), now.Hour(), dest); err != nil {
		t.Fatal(err)
	}
	calls, failOnce := 0, true
	a.digestSend = func(_ context.Context, _, _, _ string) error {
		calls++
		if failOnce {
			failOnce = false
			return errors.New("network down")
		}
		return nil
	}
	a.maybeSendDigest(ctx)
	var sent *time.Time
	if err := db.QueryRow(ctx, `SELECT digest_last_sent_at FROM monitoring_settings WHERE id=TRUE`).Scan(&sent); err != nil || sent != nil {
		t.Fatalf("after a failed send digest_last_sent_at = %v, err = %v; want NULL", sent, err)
	}
	// Too soon: the retry gap has not passed.
	a.maybeSendDigest(ctx)
	if calls != 1 {
		t.Fatalf("retried inside the gap (%d calls)", calls)
	}
	// A later check, past the gap, tries again and succeeds.
	a.digestTries.mu.Lock()
	a.digestTries.last = a.digestTries.last.Add(-time.Hour)
	a.digestTries.mu.Unlock()
	a.maybeSendDigest(ctx)
	if calls != 2 {
		t.Fatalf("no retry on a later tick (%d calls)", calls)
	}
	if err := db.QueryRow(ctx, `SELECT digest_last_sent_at FROM monitoring_settings WHERE id=TRUE`).Scan(&sent); err != nil || sent == nil {
		t.Fatalf("digest_last_sent_at = %v, err = %v; want set after success", sent, err)
	}
}

func TestDigestAttemptsLimitPerDay(t *testing.T) {
	var d digestAttempts
	now := time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)
	for i := 0; i < digestMaxAttemptsPerDay; i++ {
		if !d.try(now.Add(time.Duration(i) * time.Hour)) {
			t.Fatalf("attempt %d refused", i+1)
		}
	}
	if d.try(now.Add(5 * time.Hour)) {
		t.Fatal("fourth attempt in one day allowed")
	}
	if !d.try(now.Add(24 * time.Hour)) {
		t.Fatal("next day refused")
	}
}

func TestDigestDueUsesLocalZone(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Skip("no zoneinfo")
	}
	utc := time.Date(2026, 12, 14, 3, 30, 0, 0, time.UTC) // Monday 09:00 in India
	if digestDue(utc, 1, 9) {
		t.Error("03:30 UTC is not 09:00")
	}
	if !digestDue(utc.In(loc), 1, 9) {
		t.Error("Monday 09:00 India should be due")
	}
}

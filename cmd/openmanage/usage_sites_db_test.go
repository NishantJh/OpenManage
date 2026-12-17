package main

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// These tests need a real database; they skip without OPENMANAGE_TEST_DATABASE_URL.

func siteTestCount(t *testing.T, a *app, key string) int {
	t.Helper()
	var n int
	if err := a.db.QueryRow(context.Background(), `SELECT count(*) FROM usage_site_daily WHERE client_key=decode($1,'hex')`, key).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func siteTestEnable(t *testing.T, a *app) {
	t.Helper()
	if _, err := a.db.Exec(context.Background(), `UPDATE monitoring_settings SET site_history_enabled=TRUE WHERE id=TRUE`); err != nil {
		t.Fatal(err)
	}
}

func TestRecordSiteDailyKeepsTop20AcrossFolds(t *testing.T) {
	a, _ := newWifiTestApp(t)
	siteTestEnable(t, a)
	key := "aa11bb22cc33dd44"
	day := time.Now().UTC()
	for fold := 0; fold < 2; fold++ {
		var rows []siteDailyRollup
		for i := 1; i <= 15; i++ {
			rows = append(rows, siteDailyRollup{ClientKeyHex: key, Site: fmt.Sprintf("site%02d-%d.com", i, fold), DownBytes: int64(i * 100)})
		}
		if err := a.recordSiteDaily(context.Background(), day, rows); err != nil {
			t.Fatal(err)
		}
	}
	if n := siteTestCount(t, a, key); n != siteHistoryMaxPerDevDay {
		t.Fatalf("rows = %d, want %d", n, siteHistoryMaxPerDevDay)
	}
}

func TestRecordSiteDailySkipsExcludedClient(t *testing.T) {
	a, _ := newWifiTestApp(t)
	siteTestEnable(t, a)
	key := "ee55ff66aa77bb88"
	if _, err := a.db.Exec(context.Background(), `INSERT INTO usage_site_excluded(client_key) VALUES(decode($1,'hex'))`, key); err != nil {
		t.Fatal(err)
	}
	rows := []siteDailyRollup{{ClientKeyHex: key, Site: "example.com", DownBytes: 10}}
	if err := a.recordSiteDaily(context.Background(), time.Now().UTC(), rows); err != nil {
		t.Fatal(err)
	}
	if n := siteTestCount(t, a, key); n != 0 {
		t.Fatalf("excluded client got %d rows", n)
	}
}

func TestRecordSiteDailyRefoldKeepsBytes(t *testing.T) {
	a, _ := newWifiTestApp(t)
	siteTestEnable(t, a)
	key := "0102030405060708"
	rows := []siteDailyRollup{{ClientKeyHex: key, Site: "example.com", DownBytes: 500, UpBytes: 50}}
	for i := 0; i < 2; i++ {
		if err := a.recordSiteDaily(context.Background(), time.Now().UTC(), rows); err != nil {
			t.Fatal(err)
		}
	}
	var down int64
	if err := a.db.QueryRow(context.Background(), `SELECT down_bytes FROM usage_site_daily WHERE client_key=decode($1,'hex')`, key).Scan(&down); err != nil || down != 500 {
		t.Fatalf("down=%d err=%v", down, err)
	}
}

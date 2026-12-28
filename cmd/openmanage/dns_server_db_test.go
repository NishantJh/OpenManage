package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// These tests need a real database; they skip without OPENMANAGE_TEST_DATABASE_URL.

func TestDNSServerSaveAndRemove(t *testing.T) {
	a, ids := newWifiTestApp(t)
	adminID := ids["admin"]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, p, _ := r.BasicAuth(); p != "test-pass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(testQueryLog))
	}))
	defer srv.Close()
	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		a.putDNSServer(rec, haReq(http.MethodPut, "/api/dns-server", "admin", adminID, body))
		return rec
	}
	if rec := put(`{"url":"` + srv.URL + `","username":"admin","password":"nope"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong password: %d %s", rec.Code, rec.Body)
	}
	for _, pw := range []string{"test-pass", ""} { // an empty password keeps the stored one
		if rec := put(`{"url":"` + srv.URL + `","username":"admin","password":"` + pw + `"}`); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "test-pass") {
			t.Fatalf("save: %d %s", rec.Code, rec.Body)
		}
	}
	names, configured, err := a.dnsServerNames(context.Background())
	if err != nil || !configured || names.name("192.168.1.10", "203.0.113.5") != "video.example.com" {
		t.Fatalf("configured=%v err=%v", configured, err)
	}
	if rec := put(`{"url":""}`); rec.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if _, configured, _ := a.dnsServerNames(context.Background()); configured {
		t.Fatal("still configured")
	}
}

// "Last 24 hours" includes yesterday, and addresses never come back raw.
func TestClientSitesIncludesYesterdayWithoutAddresses(t *testing.T) {
	a, ids := newWifiTestApp(t)
	adminID := ids["admin"]
	siteTestEnable(t, a)
	key := strings.Repeat("12", 32)
	rows := []siteDailyRollup{
		{ClientKeyHex: key, Site: "video.example.com", DownBytes: 10},
		{ClientKeyHex: key, Site: "203.0.113.5", DownBytes: 5},
	}
	if err := a.recordSiteDaily(context.Background(), time.Now().UTC().AddDate(0, 0, -1), rows); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := haReq(http.MethodGet, "/api/wifi-clients/"+key+"/sites?days=1", "admin", adminID, "")
	req.SetPathValue("id", key)
	a.wifiClientSites(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "example.com") || !strings.Contains(body, `"unnamed"`) || strings.Contains(body, "203.0.113.5") {
		t.Fatalf("%d %s", rec.Code, body)
	}
}

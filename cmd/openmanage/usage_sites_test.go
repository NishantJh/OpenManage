package main

import (
	"fmt"
	"testing"
)

func TestRegistrableDomain(t *testing.T) {
	cases := map[string]string{
		"www.youtube.com":              "youtube.com",
		"https://sub.news.bbc.co.uk/a": "bbc.co.uk",
		"api.github.com:443":           "github.com",
		"EXAMPLE.ORG.":                 "example.org",
		"1.1.1.1":                      "1.1.1.1",
		"  ":                           "",
	}
	for in, want := range cases {
		if got := registrableDomain(in); got != want {
			t.Errorf("registrableDomain(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFoldSiteRollupsCapsAndExclude(t *testing.T) {
	rows := make([]siteDailyRollup, 0, 30)
	for i := 1; i <= 25; i++ {
		rows = append(rows, siteDailyRollup{
			ClientKeyHex: "c1",
			Site:         fmt.Sprintf("sub.site%02d.example.com", i),
			DownBytes:    int64(i * 100),
			UpBytes:      int64(i * 10),
		})
	}
	// Distinct eTLD+1 sites to test top-20 cap:
	distinct := make([]siteDailyRollup, 0, 26)
	for i := 1; i <= 25; i++ {
		distinct = append(distinct, siteDailyRollup{
			ClientKeyHex: "c1",
			Site:         fmt.Sprintf("www.domain%02d.com", i),
			DownBytes:    int64(i * 100),
		})
	}
	distinct = append(distinct, siteDailyRollup{
		ClientKeyHex: "c2",
		Site:         "www.secret.com",
		DownBytes:    999999,
	})
	got := foldSiteRollups(distinct, map[string]bool{"c2": true})
	if len(got) != siteHistoryMaxPerDevDay {
		t.Fatalf("expected cap at %d sites per device, got %d", siteHistoryMaxPerDevDay, len(got))
	}
	if got[0].Site != "domain25.com" || got[len(got)-1].Site != "domain06.com" {
		t.Fatalf("expected top 20 by bytes, got first=%s last=%s", got[0].Site, got[len(got)-1].Site)
	}
	for _, r := range got {
		if r.ClientKeyHex == "c2" {
			t.Fatalf("excluded client c2 must not appear: %+v", r)
		}
	}
	// Verify folding subdomains under one eTLD+1 merges into 1 row:
	merged := foldSiteRollups(rows, nil)
	if len(merged) != 1 || merged[0].Site != "example.com" {
		t.Fatalf("expected subdomains to fold into example.com, got %+v", merged)
	}
}

func TestRegistrableDomainPublicSuffix(t *testing.T) {
	cases := map[string]string{
		"a.b.example.co.uk":   "example.co.uk",
		"shop.example.com.au": "example.com.au",
		"www.example.com":     "example.com",
		"foo.github.io":       "foo.github.io",
		"co.uk":               "co.uk",
	}
	for in, want := range cases {
		if got := registrableDomain(in); got != want {
			t.Errorf("registrableDomain(%q) = %q, want %q", in, got, want)
		}
	}
}

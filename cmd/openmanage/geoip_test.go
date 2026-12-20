package main

import (
	"net"
	"testing"
)

func TestGeoLookup(t *testing.T) {
	t.Parallel()
	cases := []struct {
		ip   string
		code string
		ok   bool
	}{
		{"8.8.8.8", "US", true},
		{"1.1.1.1", "AU", true},
		{"192.168.1.1", "", false},
		{"127.0.0.1", "", false},
		{"not-an-ip", "", false},
	}
	for _, tc := range cases {
		info, ok := geoLookup(tc.ip)
		if ok != tc.ok || (tc.ok && info.Code != tc.code) {
			t.Errorf("geoLookup(%q) = %+v, %v; want %q, %v", tc.ip, info, ok, tc.code, tc.ok)
		}
	}
	if info, ok := geoLookup("1.1.1.1"); !ok || info.Name != "Australia" || info.Lat == 0 || info.Lon == 0 {
		t.Errorf("1.1.1.1 = %+v, want Australia with a centroid", info)
	}
	if info, ok := geoLookup("8.8.8.8"); !ok || info.Name != "United States of America" || info.Lat == 0 || info.Lon == 0 {
		t.Errorf("8.8.8.8 = %+v, want United States of America with a centroid", info)
	}
}

func TestGeoDataSourceAndCountries(t *testing.T) {
	t.Parallel()
	if len(geoDataSource) != 7 || geoDataSource[4] != '-' {
		t.Fatalf("geoDataSource = %q, want YYYY-MM", geoDataSource)
	}
	found := false
	for _, c := range geoCountryList() {
		if c.Code == "SG" && c.Name == "Singapore" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("Singapore (SG) is missing from the country list")
	}
}

func TestGeoCountryCIDRs(t *testing.T) {
	t.Parallel()
	cidrs, err := geoCountryCIDRs("US")
	if err != nil || len(cidrs) == 0 {
		t.Fatalf("US CIDRs = %d, err %v", len(cidrs), err)
	}
	for _, c := range cidrs[:min(20, len(cidrs))] {
		if _, _, err := net.ParseCIDR(c); err != nil {
			t.Fatalf("invalid CIDR %q: %v", c, err)
		}
	}
	if _, err := geoCountryCIDRs("ZZ"); err == nil {
		t.Fatal("ZZ must not be blockable")
	}
	if _, err := geoCountryCIDRs("NOPE"); err == nil {
		t.Fatal("unknown country must fail")
	}
}

func TestRangeToCIDRs(t *testing.T) {
	t.Parallel()
	if got := rangeToCIDRs(0, 0xffffffff); len(got) != 1 || got[0] != "0.0.0.0/0" {
		t.Fatalf("full range = %v", got)
	}
	if got := rangeToCIDRs(0x01000000, 0x010000ff); len(got) != 1 || got[0] != "1.0.0.0/24" {
		t.Fatalf("single /24 = %v", got)
	}
}

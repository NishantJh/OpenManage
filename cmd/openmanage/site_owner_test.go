package main

import "testing"

func TestOwnerLabel(t *testing.T) {
	for in, want := range map[string]string{
		"Google LLC":                "Google server",
		"Facebook, Inc.":            "Facebook server",
		"Amazon.com, Inc.":          "Amazon.com server",
		"Akamai International B.V.": "Akamai International server",
		"Microsoft Corporation":     "Microsoft server",
		"Reliance Jio Infocomm Ltd": "Reliance Jio Infocomm server",
		"":                          "",
		"Bad\x00name<script>":       "",
	} {
		if got := ownerLabel(in); got != want {
			t.Errorf("ownerLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

// Addresses with no name are grouped by owner, or together as unnamed: never a list of IPs.
func TestGroupSiteRows(t *testing.T) {
	owner := func(ip string) string {
		if ip == "192.0.2.1" || ip == "192.0.2.2" {
			return "Google server"
		}
		return ""
	}
	got := groupSiteRows([]clientSiteRow{
		{Site: "youtube.com", DownBytes: 5},
		{Site: "192.0.2.1", DownBytes: 100, UpBytes: 1},
		{Site: "192.0.2.2", DownBytes: 100},
		{Site: "198.51.100.7", DownBytes: 900},
		{Site: "2001:db8::1", DownBytes: 1},
	}, owner, 10)
	want := []clientSiteRow{
		{Site: "Google server", Kind: "owner", Addresses: 2, DownBytes: 200, UpBytes: 1},
		{Site: "youtube.com", Kind: "name", DownBytes: 5},
		{Site: "Unnamed addresses", Kind: "unnamed", Addresses: 2, DownBytes: 901},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	// The limit cuts named and owner rows, never the unnamed total.
	if got := groupSiteRows(want[:2], owner, 1); len(got) != 1 {
		t.Fatalf("limit: %+v", got)
	}
}

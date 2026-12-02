package main

import "testing"

func TestSuggestPlanRoleUsesOnlyDefinedRoles(t *testing.T) {
	t.Parallel()
	roles := []planRole{{Name: "phones"}, {Name: "servers"}, {Name: "media"}, {Name: "iot"}}
	cases := []struct {
		host string
		want string
	}{
		{"iPhone-13", "phones"},
		{"pixel-8", "phones"},
		{"nas-01", "servers"},
		{"proxmox", "servers"},
		{"living-room-tv", "media"},
		{"esp32-sensor", "iot"},
		{"shellyplug-1", "iot"},
		{"printer", ""},      // no matching role defined
		{"unknown-host", ""}, // nothing matches
		{"", ""},             // no hostname
		{"my-router", ""},    // infrastructure role not defined
		{"smart-tv-stand", "media"},
	}
	for _, c := range cases {
		if got := suggestPlanRole(c.host, roles); got != c.want {
			t.Errorf("%q: got %q, want %q", c.host, got, c.want)
		}
	}
}

func TestSuggestPlanRoleInfraAndPrinter(t *testing.T) {
	t.Parallel()
	roles := []planRole{{Name: "infrastructure"}, {Name: "printers"}}
	if got := suggestPlanRole("hall-access-point", roles); got != "infrastructure" {
		t.Errorf("access point = %q", got)
	}
	if got := suggestPlanRole("officejet-9010", roles); got != "printers" {
		t.Errorf("printer = %q", got)
	}
}

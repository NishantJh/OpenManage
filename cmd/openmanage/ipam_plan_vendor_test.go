package main

import "testing"

func TestSuggestPlanRoleForVendor(t *testing.T) {
	t.Parallel()
	iot := []planRole{{Name: "iot"}, {Name: "phones"}}
	if got := suggestPlanRoleFor("24:0a:c4:11:22:33", "", iot); got != "iot" {
		t.Errorf("espressif = %q", got)
	}
	phoneOrLaptop := []planRole{{Name: "laptops"}, {Name: "phones"}}
	if got := suggestPlanRoleFor("f0:18:98:11:22:33", "", phoneOrLaptop); got != "phones" {
		t.Errorf("apple should prefer phones first: %q", got)
	}
	if got := suggestPlanRoleFor("00:0d:93:11:22:33", "", phoneOrLaptop); got != "phones" {
		t.Errorf("apple full OUI should prefer phones first: %q", got)
	}
	servers := []planRole{{Name: "servers"}}
	if got := suggestPlanRoleFor("b8:27:eb:11:22:33", "", servers); got != "servers" {
		t.Errorf("raspberry pi = %q", got)
	}
	printers := []planRole{{Name: "printers"}}
	if got := suggestPlanRoleFor("00:80:77:11:22:33", "", printers); got != "printers" {
		t.Errorf("brother = %q", got)
	}
}

func TestSuggestPlanRoleForHostnameWinsOverVendor(t *testing.T) {
	t.Parallel()
	roles := []planRole{{Name: "phones"}, {Name: "laptops"}}
	if got := suggestPlanRoleFor("f0:18:98:11:22:33", "macbook-pro", roles); got != "laptops" {
		t.Errorf("hostname should win: %q", got)
	}
}

func TestSuggestPlanRoleForUnknownVendor(t *testing.T) {
	t.Parallel()
	roles := []planRole{{Name: "iot"}}
	if got := suggestPlanRoleFor("02:00:00:00:00:01", "", roles); got != "" {
		t.Errorf("unknown vendor = %q", got)
	}
	if got := suggestPlanRoleFor("not-a-mac", "", roles); got != "" {
		t.Errorf("invalid MAC = %q", got)
	}
	if got := suggestPlanRoleFor("24:0a:c4:11:22:33", "", []planRole{{Name: "phones"}}); got != "" {
		t.Errorf("vendor matches but no role: %q", got)
	}
}

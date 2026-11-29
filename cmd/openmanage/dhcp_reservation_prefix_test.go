package main

import (
	"reflect"
	"testing"
)

func TestResolveMACsFromIPPrefixed(t *testing.T) {
	t.Parallel()
	obs := &ipamObservation{
		Leases: []ipamLease{{MAC: "dc:a6:32:00:00:01", IP: "192.168.1.222"}, {MAC: "dc:a6:32:00:00:02", IP: "192.168.1.222"}, {MAC: "46:11:22:00:00:03", IP: "192.168.1.222"}},
	}
	if _, perr := resolveMACsFromIP("192.168.1.222", obs); perr == nil {
		t.Fatal("several MACs without a prefix must be refused")
	}
	got, perr := resolveMACsFromIPPrefixed("192.168.1.222", []string{"dc:a6:32"}, obs)
	if perr != nil || !reflect.DeepEqual(got, []string{"dc:a6:32:00:00:01", "dc:a6:32:00:00:02"}) {
		t.Fatalf("same-maker prefix: got %v %v", got, perr)
	}
	got, perr = resolveMACsFromIPPrefixed("192.168.1.222", []string{"46:11:22"}, obs)
	if perr != nil || !reflect.DeepEqual(got, []string{"46:11:22:00:00:03"}) {
		t.Fatalf("single prefix: got %v %v", got, perr)
	}
	if _, perr = resolveMACsFromIPPrefixed("192.168.1.222", []string{"aa:bb:cc"}, obs); perr == nil {
		t.Fatal("a prefix matching nothing must be refused")
	}
}

func TestReservationRequestPrefixes(t *testing.T) {
	t.Parallel()
	ok := dhcpReservationRequest{Op: "add", IP: "192.168.1.5", FromIP: "192.168.1.5", FromIPPrefixes: []string{" DC:A6:32 "}}
	in, msg := validateReservationRequest(ok)
	if msg != "" || in.FromIPPrefixes[0] != "dc:a6:32" {
		t.Fatalf("valid prefix: %q %v", msg, in.FromIPPrefixes)
	}
	bad := ok
	bad.FromIPPrefixes = []string{"dc:a6"}
	if _, msg := validateReservationRequest(bad); msg == "" {
		t.Fatal("short prefix must be refused")
	}
	noIP := dhcpReservationRequest{Op: "add", IP: "192.168.1.5", MACs: []string{"aa:bb:cc:dd:ee:ff"}, FromIPPrefixes: []string{"aa:bb:cc"}}
	if _, msg := validateReservationRequest(noIP); msg == "" {
		t.Fatal("prefixes without from_ip must be refused")
	}
}

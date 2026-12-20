package main

import (
	"testing"
	"time"
)

func TestDeviceGuess(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ mac, guess, name string }{
		{"00:03:93:11:22:33", "Apple, most likely a phone", "apple-phone"},
		{"00:0d:93:11:22:33", "Apple, most likely a phone", "apple-phone"}, // full OUI, not the curated table
		{"00:1F:29:11:22:33", "HP, most likely a printer", "hp-printer"},
		{"00:11:32:aa:bb:cc", "Synology, most likely a small computer", "synology-computer"},
		{"46:11:22:33:44:55", privateMACGuess, ""},
		{"04:00:00:00:00:01", "", ""}, // unknown prefix
		{"nonsense", "", ""},
	} {
		if g, n := deviceGuess(tc.mac); g != tc.guess || n != tc.name {
			t.Errorf("deviceGuess(%s) = %q, %q; want %q, %q", tc.mac, g, n, tc.guess, tc.name)
		}
	}
	for prefix := range planOUIHints {
		if g, n := deviceGuess(prefix + ":00:00:01"); g == "" || !leaseNamePattern.MatchString(n) {
			t.Errorf("%s: guess %q, name %q is not a usable hostname", prefix, g, n)
		}
	}
}

// Rows without a name get a suggestion nothing else uses; named rows keep theirs.
func TestIPAMNameSuggestions(t *testing.T) {
	t.Parallel()
	obs := ipamObservation{ObservedAt: time.Now(), Leases: []ipamLease{
		{MAC: "00:03:93:00:00:01", IP: "192.168.1.110"},
		{MAC: "00:03:93:00:00:02", IP: "192.168.1.111"},
		{MAC: "00:03:93:00:00:03", IP: "192.168.1.112", Hostname: "apple-phone-2"},
		{MAC: "00:03:93:00:00:04", IP: "192.168.1.113", Hostname: "kitchen"},
	}}
	v := conflictView(t, conflictCfg, obs)
	got := map[string]ipamAddress{}
	for _, a := range v.Addresses {
		got[a.IP] = a
	}
	if a := got["192.168.1.110"]; a.NameSuggestion != "apple-phone" || a.DeviceGuess == "" {
		t.Errorf(".110 = %+v", a)
	}
	if a := got["192.168.1.111"]; a.NameSuggestion != "apple-phone-3" { // -2 is a real hostname
		t.Errorf(".111 suggestion = %q", a.NameSuggestion)
	}
	if a := got["192.168.1.113"]; a.NameSuggestion != "" || a.DeviceGuess == "" {
		t.Errorf("a named row keeps its name and still gets the guess: %+v", a)
	}
}

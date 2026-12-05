package main

import "testing"

func TestOwnRadioCountry(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		cfg  uciConfig
		want string
	}{
		{"set", uciConfig{"wireless.radio0": "wifi-device", "wireless.radio0.country": "in"}, "IN"},
		{"world placeholder", uciConfig{"wireless.radio0": "wifi-device", "wireless.radio0.country": "00"}, ""},
		{"none", uciConfig{"wireless.radio0": "wifi-device"}, ""},
		{"second radio", uciConfig{"wireless.radio0": "wifi-device", "wireless.radio1": "wifi-device", "wireless.radio1.country": "GB"}, "GB"},
	} {
		if got := ownRadioCountry(c.cfg); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestSetupHostname(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in      string
		want    string
		changed bool
	}{
		{"Hall AP 2", "hall-ap-2", true},
		{"hall-ap-2", "hall-ap-2", false},
		{"Hall", "Hall", false},
		{"  Living_room.AP  ", "living-room-ap", true},
		{"Café AP", "caf-ap", true},
		{"---", "", true},
		{"", "", false},
	} {
		got, changed := setupHostname(c.in)
		if got != c.want || changed != c.changed {
			t.Errorf("%q: got %q,%v want %q,%v", c.in, got, changed, c.want, c.changed)
		}
	}
}

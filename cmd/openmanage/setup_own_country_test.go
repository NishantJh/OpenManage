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

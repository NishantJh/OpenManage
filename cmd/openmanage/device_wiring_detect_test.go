package main

import "testing"

func TestDetectedUplinkFrom(t *testing.T) {
	cases := []struct {
		f    map[string]string
		want string
	}{
		{map[string]string{"default_kind": "wired"}, "wired"},
		{map[string]string{"default_kind": "wireless"}, "wireless"},
		{map[string]string{"default_kind": "bridge", "port_kind": "wired"}, "wired"},
		{map[string]string{"default_kind": "bridge", "port_kind": "wireless"}, "wireless"},
		{map[string]string{"default_kind": "bridge"}, ""},
		{map[string]string{}, ""},
	}
	for _, c := range cases {
		if got := detectedUplinkFrom(c.f); got != c.want {
			t.Errorf("%v: got %q want %q", c.f, got, c.want)
		}
	}
}

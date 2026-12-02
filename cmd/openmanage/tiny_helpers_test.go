package main

import "testing"

func TestValidDeviceRole(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		role string
		want bool
	}{
		{"access point", "access_point", true},
		{"router", "router", true},
		{"empty", "", false},
		{"wrong case", "Router", false},
		{"leading space", " router", false},
		{"other role", "switch", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := validDeviceRole(c.role); got != c.want {
				t.Fatalf("validDeviceRole(%q) = %v, want %v", c.role, got, c.want)
			}
		})
	}
}

func TestTroublePhrase(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		code string
		want string
	}{
		{"far access point", "far_ap", "stayed on a weak access point while a stronger one was in range"},
		{"weak signal", "weak_signal", "had weak signal for hours"},
		{"many drops", "many_drops", "dropped and reconnected often"},
		{"ping pong", "ping_pong", "moved back and forth between access points"},
		{"unknown code", "slow_dns", ""},
		{"empty code", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := troublePhrase(c.code); got != c.want {
				t.Fatalf("troublePhrase(%q) = %q, want %q", c.code, got, c.want)
			}
		})
	}
}

func TestUIPrefsFromJSON(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		raw  []byte
		want bool
	}{
		{"nil", nil, false},
		{"empty", []byte{}, false},
		{"simple mode on", []byte(`{"simple_mode":true}`), true},
		{"simple mode off", []byte(`{"simple_mode":false}`), false},
		{"invalid JSON falls back to defaults", []byte(`{bad`), false},
		{"unknown keys are ignored", []byte(`{"simple_mode":true,"other":1}`), true},
		{"only unknown keys", []byte(`{"other":true}`), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := uiPrefsFromJSON(c.raw); got.SimpleMode != c.want {
				t.Fatalf("uiPrefsFromJSON(%s).SimpleMode = %v, want %v", c.raw, got.SimpleMode, c.want)
			}
		})
	}
}

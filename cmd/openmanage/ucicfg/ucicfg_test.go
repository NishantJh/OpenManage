package ucicfg

import "testing"

func TestSectionsAndTokens(t *testing.T) {
	cfg := Config{
		"network.lan":            "interface",
		"network.lan.proto":      "static",
		"network.wan":            "interface",
		"network.@rule[0]":       "rule",
		"firewall.@zone[0]":      "zone",
		"firewall.@zone[0].name": "lan",
	}
	got := Sections(cfg, "network", "interface")
	if len(got) != 2 || got[0] != "lan" || got[1] != "wan" {
		t.Errorf("sections = %#v", got)
	}
	if toks := Tokens("a\nb  c"); len(toks) != 3 || toks[0] != "a" || toks[2] != "c" {
		t.Errorf("tokens = %#v", toks)
	}
}

func TestCleanValue(t *testing.T) {
	cases := []struct{ in, want string }{
		{" lan ", "lan"},
		{"a\nb", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := CleanValue(c.in); got != c.want {
			t.Errorf("CleanValue(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSecretOptionName(t *testing.T) {
	cases := []struct {
		opt  string
		want bool
	}{
		{"password", true}, {"key", true}, {"psk", true}, {"r0kh", true},
		{"pincode", true}, {"wps_pin", true}, {"auth_server", false}, {"ssid", false},
		{"PasswordAuth", false}, {"RootPasswordAuth", false},
	}
	for _, c := range cases {
		if got := SecretOptionName(c.opt); got != c.want {
			t.Errorf("SecretOptionName(%q) = %v, want %v", c.opt, got, c.want)
		}
	}
}

func TestDiffSortsAndRedacts(t *testing.T) {
	before := Config{"wireless.radio0.key": "old", "network.lan.proto": "static", "network.old": "x"}
	after := Config{"wireless.radio0.key": "new", "network.lan.proto": "dhcp", "network.new": "x"}
	got := Diff(before, after)
	if len(got) != 4 {
		t.Fatalf("got %d changes: %+v", len(got), got)
	}
	byPath := map[string]Change{}
	for _, c := range got {
		byPath[c.Path] = c
	}
	if c := byPath["wireless.radio0.key"]; !c.Redacted || c.Old != "" || c.New != "" || c.Kind != "changed" {
		t.Errorf("secret change = %+v", c)
	}
	if c := byPath["network.lan.proto"]; c.Redacted || c.Old != "static" || c.New != "dhcp" {
		t.Errorf("plain change = %+v", c)
	}
	if c := byPath["network.old"]; c.Kind != "removed" {
		t.Errorf("removed = %+v", c)
	}
	if c := byPath["network.new"]; c.Kind != "added" {
		t.Errorf("added = %+v", c)
	}
	for i := 1; i < len(got); i++ {
		if got[i-1].Path > got[i].Path {
			t.Errorf("changes are not sorted: %+v", got)
		}
	}
}

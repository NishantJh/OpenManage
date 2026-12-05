package main

import "testing"

func TestParseServiceArgs(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		ok     bool
		err    bool
		action string
		listen string
	}{
		{"not a service command", []string{"rotate-key"}, false, false, "", ""},
		{"none", nil, false, false, "", ""},
		{"bare", []string{"service"}, true, true, "", ""},
		{"unknown", []string{"service", "bogus"}, true, true, "", ""},
		{"install", []string{"service", "install"}, true, false, "install", ""},
		{"install listen", []string{"service", "install", "--listen", "0.0.0.0:8080"}, true, false, "install", "0.0.0.0:8080"},
		{"bad listen", []string{"service", "install", "--listen", "nope"}, true, true, "", ""},
		{"run", []string{"service", "run", "--listen", "127.0.0.1:9000"}, true, false, "run", "127.0.0.1:9000"},
		{"uninstall", []string{"service", "uninstall"}, true, false, "uninstall", ""},
	}
	for _, c := range cases {
		cmd, ok, err := parseServiceArgs(c.args)
		if ok != c.ok || (err != nil) != c.err {
			t.Errorf("%s: ok=%v err=%v", c.name, ok, err)
			continue
		}
		if err == nil && ok && (cmd.Action != c.action || cmd.Listen != c.listen) {
			t.Errorf("%s: got %+v", c.name, cmd)
		}
	}
}

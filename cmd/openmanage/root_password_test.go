package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestRootPasswordCommands runs the two device commands against temporary passwd and
// shadow files, with a stand-in for passwd.
func TestRootPasswordCommands(t *testing.T) {
	const hash = "$1$abc$defghijklmnopqrstuvwxy"
	cases := []struct {
		name, passwd, shadow string
		noShadow             bool
		set, damaged         bool
		wantShadow           string
	}{
		{name: "normal", passwd: "x", shadow: "root:" + hash + ":0:0:99999:7:::\n", set: true, wantShadow: "root:" + hash + ":0:0:99999:7:::\n"},
		{name: "fresh", passwd: "x", shadow: "root::0:0:99999:7:::\n", wantShadow: "root::0:0:99999:7:::\n"},
		{name: "empty shadow", passwd: "x", wantShadow: "root:!:0:0:99999:7:::\n"},
		{name: "missing shadow", passwd: "", noShadow: true, wantShadow: "root:!:0:0:99999:7:::\n"},
		{name: "hash in passwd", passwd: hash, damaged: true, wantShadow: "root:" + hash + ":0:0:99999:7:::\n"},
		{name: "no final newline", passwd: "x", shadow: "daemon:*:0:0:99999:7:::", wantShadow: "daemon:*:0:0:99999:7:::\nroot:!:0:0:99999:7:::\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			passwd, shadow := filepath.Join(dir, "passwd"), filepath.Join(dir, "shadow")
			if err := os.WriteFile(passwd, []byte("root:"+c.passwd+":0:0:root:/root:/bin/ash\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if !c.noShadow {
				if err := os.WriteFile(shadow, []byte(c.shadow), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			run := func(command, stdin string) string {
				command = strings.NewReplacer("/etc/shadow", shadow, "/etc/passwd", passwd, "| passwd root", "| cat >/dev/null").Replace(command)
				cmd := exec.Command("sh", "-c", command)
				cmd.Stdin = strings.NewReader(stdin)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%v: %s", err, out)
				}
				return string(out)
			}
			state := run(opRootPasswordState.command, "")
			if got := strings.Contains(state, "root_password_set=yes"); got != c.set {
				t.Errorf("set = %v, output %q", got, state)
			}
			if got := passwordFileDamaged(state); got != c.damaged {
				t.Errorf("damaged = %v, output %q", got, state)
			}
			if strings.Contains(state, "$1$") {
				t.Errorf("state output shows the hash: %q", state)
			}
			// No newline: the callers send the password alone.
			run(opSetRootPassword.command, "new-password")
			got, err := os.ReadFile(shadow)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.wantShadow {
				t.Errorf("shadow = %q, want %q", got, c.wantShadow)
			}
		})
	}
}

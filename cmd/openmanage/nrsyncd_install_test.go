package main

import (
	"strings"
	"testing"
)

func TestNrsyncdInstallCommandPropagatesFailures(t *testing.T) {
	command := nrsyncdInstallOperation.command
	if !strings.Contains(command, "set -eu;") {
		t.Fatal("installer shell must exit on the first failed command")
	}
	install := strings.Index(command, "sh scripts/install.sh --deps-auto-yes --no-start")
	enable := strings.Index(command, "/etc/init.d/nrsyncd enable")
	start := strings.Index(command, "/etc/init.d/nrsyncd start")
	if install < 0 || enable <= install || start <= enable {
		t.Fatalf("expected install, enable and start in order: %s", command)
	}
	if strings.Contains(command, "echo \"EXIT:$?\"") {
		t.Fatal("a trailing echo must not mask the installer or service exit status")
	}
}

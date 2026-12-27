package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runGuard runs the guarded install with a stub apk/opkg on PATH and returns the exit code,
// stderr and the list of commands the stub saw.
func runGuard(t *testing.T, stub string, script string) (int, string, string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	body := "#!/bin/sh\necho \"$0 $*\" >> " + log + "\n" + stub
	for _, n := range []string{"apk"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A PATH with only the stub and basic tools, so opkg is absent and the apk branch runs.
	sh, _ := exec.LookPath("sh")
	for _, tool := range []string{"awk", "df", "grep", "echo", "cat", "sleep"} {
		if p, err := exec.LookPath(tool); err == nil {
			_ = os.Symlink(p, filepath.Join(dir, tool))
		}
	}
	cmd := exec.Command(sh, "-c", script)
	cmd.Env = []string{"PATH=" + dir}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	_ = cmd.Run()
	code := cmd.ProcessState.ExitCode()
	b, _ := os.ReadFile(log)
	return code, stderr.String(), string(b)
}

func TestFeedInstallGuard(t *testing.T) {
	script := feedInstallScript("foo bar")
	t.Run("clean install", func(t *testing.T) {
		code, _, log := runGuard(t, `case "$1" in add) echo "Installing foo (1.0)";; esac; exit 0`, script)
		if code != 0 || !strings.Contains(log, "apk add foo bar") || !strings.Contains(log, "--simulate") {
			t.Fatalf("code %d log %q", code, log)
		}
	})
	t.Run("upgrade refused", func(t *testing.T) {
		code, errOut, log := runGuard(t, `echo "Upgrading libc (1.0 -> 1.1)"; exit 0`, script)
		if code != feedGuardExit || !strings.Contains(errOut, "OM_GUARD:upgrade") {
			t.Fatalf("code %d err %q", code, errOut)
		}
		if strings.Contains(log, "apk add foo bar") && !strings.Contains(log, "--simulate foo bar") {
			t.Fatal("installed after refusal")
		}
		for _, l := range strings.Split(log, "\n") {
			if strings.Contains(l, "apk add foo") && !strings.Contains(l, "--simulate") {
				t.Fatalf("real install ran: %q", l)
			}
		}
	})
	// apk 3 numbers each line of the plan.
	for name, line := range map[string]string{
		"numbered upgrade": "(1/2) Upgrading libc (1.0 -> 1.1)",
		"numbered purge":   "(1/2) Purging other (1.0)",
	} {
		t.Run(name, func(t *testing.T) {
			code, errOut, _ := runGuard(t, `case "$*" in *--simulate*) echo "`+line+`";; esac; exit 0`, script)
			if code != feedGuardExit || !strings.Contains(errOut, "OM_GUARD:upgrade") {
				t.Fatalf("code %d err %q", code, errOut)
			}
		})
	}
	t.Run("kernel mismatch refused", func(t *testing.T) {
		code, errOut, _ := runGuard(t, `case "$*" in *--simulate*) echo "ERROR: unable to select packages"; exit 1;; esac; exit 0`, script)
		if code != feedGuardExit || !strings.Contains(errOut, "OM_GUARD:simulate") {
			t.Fatalf("code %d err %q", code, errOut)
		}
	})
	t.Run("feed down refused", func(t *testing.T) {
		code, errOut, _ := runGuard(t, `[ "$1" = update ] && exit 1; exit 0`, script)
		if code != feedGuardExit || !strings.Contains(errOut, "OM_GUARD:feed") {
			t.Fatalf("code %d err %q", code, errOut)
		}
	})
}

func TestFeedGuardError(t *testing.T) {
	if got := feedGuardError("x\nOM_GUARD:upgrade\n"); !strings.Contains(got, "update the firmware first") {
		t.Fatal(got)
	}
	if feedGuardError("boom") != "" {
		t.Fatal("no guard line must give empty")
	}
}

func TestFeedGuardQuotedHasNoBareSingleQuote(t *testing.T) {
	q := feedGuardFnQuoted()
	if strings.Contains(strings.ReplaceAll(q, `'\''`, ""), "'") {
		t.Fatal("single quote would break sh -c wrapper")
	}
}

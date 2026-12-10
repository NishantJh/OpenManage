package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// A package file that does not exist yet (fstab without block-mount) must read as empty and
// be created before its first section is staged.
func TestAddSectionCreatesMissingPackageFileFirst(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var order []string
	open := startFakeSSH(t, func(cmd string, stdin []byte) (string, uint32) {
		mu.Lock()
		defer mu.Unlock()
		switch cmd {
		case opUCIEnsureConfig.command:
			if !strings.Contains(string(stdin), `"config":"fstab"`) {
				t.Errorf("ensure input = %q", stdin)
			}
			order = append(order, "ensure")
			return "", 0
		case opUCIAdd.command:
			order = append(order, "add")
			return `{"section":"cfg0a1b2c"}`, 0
		}
		return "", 127
	})
	sess, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	it := configBatchItem{Op: "add_section", Config: "fstab", SectionType: "mount", Values: map[string]string{"target": "/mnt/data"}}
	if m := stageSectionBatchItem(sess, "s1", &it); m != "" {
		t.Fatalf("stage: %s", m)
	}
	if strings.Join(order, ",") != "ensure,add" || it.CreatedSection != "cfg0a1b2c" {
		t.Fatalf("order=%v created=%q", order, it.CreatedSection)
	}
	bad := configBatchItem{Op: "add_section", Config: "../x", SectionType: "mount"}
	if m := stageSectionBatchItem(sess, "s1", &bad); m == "" {
		t.Fatal("bad package name accepted")
	}
}

// Runs the real device shell commands against a stub ubus: exit 4 (not found) reads as an
// empty package, other failures still fail, and the ensure step creates the file once.
func TestMissingPackageShellCommands(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stub := filepath.Join(dir, "ubus")
	script := "#!/bin/sh\nexit ${UBUS_RC:-0}\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(command, stdin, rc string) (string, error) {
		c := exec.Command("sh", "-c", command)
		c.Stdin = strings.NewReader(stdin)
		c.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "UBUS_RC="+rc)
		out, err := c.Output()
		return strings.TrimSpace(string(out)), err
	}
	_ = stub
	exists := strings.ReplaceAll(opUCIConfigExists.command, "/etc/config", dir)
	if out, err := run(exists, `{"config":"nopkg"}`+"\n", "0"); err != nil || out != "missing" {
		t.Fatalf("missing = %q, %v", out, err)
	}
	if out, err := run(exists, `{"config":"ubus"}`+"\n", "0"); err != nil || out != "present" {
		t.Fatalf("present = %q, %v", out, err)
	}
	if _, err := run(exists, `{"config":"../x"}`+"\n", "0"); err == nil {
		t.Fatal("bad name must fail")
	}
	// The ensure command writes under /etc/config; check its name filter by swapping the root.
	cmd := strings.ReplaceAll(opUCIEnsureConfig.command, "/etc/config", dir)
	if _, err := run(cmd, `{"config":"fstab"}`+"\n", "0"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "fstab")); err != nil {
		t.Fatalf("fstab not created: %v", err)
	}
	if _, err := run(cmd, `{"config":"../evil"}`+"\n", "0"); err == nil {
		t.Fatal("bad name must fail")
	}
}

func TestMissingPackageReadsAsEmpty(t *testing.T) {
	t.Parallel()
	var state atomic.Value
	state.Store("missing")
	open := startFakeSSH(t, func(cmd string, stdin []byte) (string, uint32) {
		switch cmd {
		case opUCIGetConfig.command:
			return "", 4
		case opUCIConfigExists.command:
			return state.Load().(string), 0
		}
		return "", 127
	})
	sess, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	got, err := readUCIConfigPackagesOnSession(sess, []string{"fstab"})
	if err != nil || len(got["fstab"]) != 0 {
		t.Fatalf("missing package: %v, %v", got, err)
	}
	state.Store("present")
	if _, err := readUCIConfigPackagesOnSession(sess, []string{"fstab"}); err == nil {
		t.Fatal("a failed read of an existing package must still fail")
	}
}

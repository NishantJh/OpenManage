package main

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestBundledEnabled(t *testing.T) {
	if !bundledEnabled("windows", envOf(nil)) {
		t.Fatal("windows without DATABASE_URL must be bundled")
	}
	if bundledEnabled("windows", envOf(map[string]string{"DATABASE_URL": "postgres://x"})) {
		t.Fatal("DATABASE_URL set must not be bundled")
	}
	if bundledEnabled("linux", envOf(nil)) {
		t.Fatal("linux must never be bundled")
	}
}

func TestBundledDataDir(t *testing.T) {
	if got := bundledDataDir("C:/om", envOf(nil)); got != filepath.Join("C:/om", "data") {
		t.Fatalf("default: %q", got)
	}
	if got := bundledDataDir("C:/om", envOf(map[string]string{"OPENMANAGE_DATA_DIR": "D:/x"})); got != "D:/x" {
		t.Fatalf("override: %q", got)
	}
}

func TestBundledDSNAndArgs(t *testing.T) {
	if got := bundledDSN(54317, "abc", "openmanage"); got != "postgres://openmanage:abc@127.0.0.1:54317/openmanage?sslmode=disable" {
		t.Fatal(got)
	}
	start := strings.Join(pgStartArgs("d/pg", "d/pg.log", 54318), " ")
	if !strings.Contains(start, "listen_addresses=127.0.0.1") || !strings.Contains(start, "-p 54318") {
		t.Fatal(start)
	}
	if !strings.Contains(strings.Join(initdbArgs("d/pg", "d/pg.pw"), " "), "scram-sha-256") {
		t.Fatal("initdb must use scram")
	}
	if !strings.Contains(strings.Join(pgStopArgs("d/pg"), " "), "-m fast") {
		t.Fatal("stop must be fast")
	}
}

func TestPickPortSkipsBusy(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	defer l.Close()
	busy := l.Addr().(*net.TCPAddr).Port
	got, err := pickPort(busy, 20)
	if err != nil {
		t.Fatal(err)
	}
	if got == busy {
		t.Fatal("picked a busy port " + strconv.Itoa(got))
	}
}

func TestBundledPasswordStable(t *testing.T) {
	f := filepath.Join(t.TempDir(), "pg.pw")
	a, created, err := bundledPassword(f)
	if err != nil || !created || len(a) < 32 {
		t.Fatalf("first: %q %v %v", a, created, err)
	}
	b, created, err := bundledPassword(f)
	if err != nil || created || a != b {
		t.Fatalf("second must reuse: %q %v %v", b, created, err)
	}
	if _, err := os.Stat(f); err != nil {
		t.Fatal(err)
	}
}

func TestBrowserHost(t *testing.T) {
	for in, want := range map[string]string{":8080": "127.0.0.1:8080", "0.0.0.0:80": "127.0.0.1:80", "127.0.0.1:8080": "127.0.0.1:8080"} {
		if got := browserHost(in); got != want {
			t.Fatalf("%s: %s", in, got)
		}
	}
}

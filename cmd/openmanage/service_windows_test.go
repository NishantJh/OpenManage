//go:build windows

package main

import "testing"

func TestServiceDataDir(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if got := serviceDataDir(env(map[string]string{"ProgramData": `C:\PD`})); got != `C:\PD\OpenManage` {
		t.Errorf("got %q", got)
	}
	if got := serviceDataDir(env(nil)); got != `C:\ProgramData\OpenManage` {
		t.Errorf("fallback %q", got)
	}
	if got := serviceDataDir(env(map[string]string{"OPENMANAGE_DATA_DIR": `D:\x`})); got != `D:\x` {
		t.Errorf("override %q", got)
	}
	a := serviceArgs("0.0.0.0:8080")
	if len(a) != 4 || a[3] != "0.0.0.0:8080" {
		t.Errorf("args %v", a)
	}
}

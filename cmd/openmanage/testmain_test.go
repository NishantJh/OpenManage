package main

import (
	"os"
	"testing"
)

// TestMain sets the encryption key once for the package. Tests that need a different key
// (missing, invalid, or another value) use t.Setenv and stay serial; Go forbids t.Setenv in
// a parallel test, so the default lives here instead of in a per-test helper.
func TestMain(m *testing.M) {
	old, had := os.LookupEnv("OPENMANAGE_ENCRYPTION_KEY")
	if err := os.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey); err != nil {
		panic(err)
	}
	code := m.Run()
	if had {
		_ = os.Setenv("OPENMANAGE_ENCRYPTION_KEY", old)
	} else {
		_ = os.Unsetenv("OPENMANAGE_ENCRYPTION_KEY")
	}
	os.Exit(code)
}

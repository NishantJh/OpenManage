package main

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The key file is read only when the environment variable is empty, and never replaced.
func TestKeyFileFallbackAndNoOverwrite(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OPENMANAGE_DATA_DIR", dir)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", "")
	if _, err := encryptionKey(); err != errEncryptionKeyMissing {
		t.Fatalf("no key anywhere: %v", err)
	}
	made, err := createKeyFile()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := createKeyFile(); err == nil {
		t.Fatal("createKeyFile replaced an existing key")
	}
	key, err := encryptionKey()
	if err != nil || base64.StdEncoding.EncodeToString(key) != made {
		t.Fatalf("file key not used: %v", err)
	}
	other := base64.StdEncoding.EncodeToString(make([]byte, 32))
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", other)
	if key, _ := encryptionKey(); base64.StdEncoding.EncodeToString(key) != other {
		t.Fatal("environment key must win over the file")
	}
	if err := os.WriteFile(filepath.Join(dir, keyFileName), []byte("not-a-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", "")
	if _, err := encryptionKey(); err != errEncryptionKeyInvalid {
		t.Fatalf("bad key file: %v", err)
	}
}

func TestKeyFileReadError(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OPENMANAGE_DATA_DIR", dir)
	if err := keyFileReadError(); err != nil {
		t.Fatalf("missing key file must not be a read error: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, keyFileName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := keyFileReadError(); err == nil {
		t.Fatal("unreadable key path must report a read error")
	}
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", "")
	_, err := encryptionKey()
	if !errors.Is(err, errEncryptionKeyUnreadable) || !errors.Is(err, errEncryptionKeyMissing) {
		t.Fatalf("unreadable key file must be reported as unreadable and still count as missing: %v", err)
	}
	item := encryptionKeyAttention(err, time.Now())
	if item.Severity != "warning" || item.Dismissible || !strings.Contains(item.Title, "cannot be read") {
		t.Fatalf("unreadable key file needs a warning that cannot be dismissed: %+v", item)
	}
	if item := encryptionKeyAttention(errEncryptionKeyMissing, time.Now()); item.Severity != "note" || !item.Dismissible {
		t.Fatalf("missing key stays a dismissible note: %+v", item)
	}
}

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func testSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func TestArchiveAuthorizesKey(t *testing.T) {
	t.Parallel()
	ours, other := testSigner(t), testSigner(t)
	line := func(s ssh.Signer, comment string) string {
		return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(s.PublicKey()))) + " " + comment + "\n"
	}
	both := []byte("# comment\n" + line(other, "other") + line(ours, "openmanage"))
	if !archiveAuthorizesKey(both, ours.PublicKey()) {
		t.Fatal("key listed second must be found")
	}
	if archiveAuthorizesKey([]byte(line(other, "other")), ours.PublicKey()) {
		t.Fatal("another key must not count")
	}
	restricted := []byte(`command="/bin/true" ` + line(ours, "openmanage"))
	if archiveAuthorizesKey(restricted, ours.PublicKey()) {
		t.Fatal("a key entry with options must not count")
	}
	for _, in := range []string{"", "garbage\n", "ssh-ed25519 notbase64 x\n"} {
		if archiveAuthorizesKey([]byte(in), ours.PublicKey()) {
			t.Fatalf("%q must not authorize", in)
		}
	}
}

func TestRestorePreflight(t *testing.T) {
	t.Parallel()
	signer := testSigner(t)
	target := deviceTarget{Fingerprint: "SHA256:pinned", signer: signer}
	keys := ssh.MarshalAuthorizedKey(signer.PublicKey())
	b := deviceBackup{BoardName: "tplink,c7", Release: "24.10.4", HardwareID: "aa:bb:cc:dd:ee:ff"}
	good := archiveInfo{AuthorizedKeys: keys, HostKeyFingerprint: "SHA256:pinned"}
	live := backupBoard{Name: "tplink,c7", Release: "24.10.4"}
	for name, tc := range map[string]struct {
		info     archiveInfo
		board    backupBoard
		hw       string
		accept   bool
		wantCode string
	}{
		"ok":                  {good, live, "aa:bb:cc:dd:ee:ff", false, ""},
		"hardware unreadable": {good, live, "", false, "hardware_unreadable"},
		"unreadable accepted": {good, live, "", true, ""},
		"board":               {good, backupBoard{Name: "other", Release: "24.10.4"}, "aa:bb:cc:dd:ee:ff", false, "board_mismatch"},
		"hardware":            {good, live, "11:22:33:44:55:66", false, "hardware_mismatch"},
		"release":             {good, backupBoard{Name: "tplink,c7", Release: "23.05.5"}, "aa:bb:cc:dd:ee:ff", false, "release_mismatch"},
		"release accepted":    {good, backupBoard{Name: "tplink,c7", Release: "23.05.5"}, "aa:bb:cc:dd:ee:ff", true, ""},
		"key removed":         {archiveInfo{AuthorizedKeys: []byte("\n"), HostKeyFingerprint: "SHA256:pinned"}, live, "aa:bb:cc:dd:ee:ff", false, "lockout_key"},
		"no authorized_keys":  {archiveInfo{HostKeyFingerprint: "SHA256:pinned"}, live, "aa:bb:cc:dd:ee:ff", false, "lockout_key"},
		"host key differs":    {archiveInfo{AuthorizedKeys: keys, HostKeyFingerprint: "SHA256:other"}, live, "aa:bb:cc:dd:ee:ff", false, "lockout_host_key"},
		"no host key":         {archiveInfo{AuthorizedKeys: keys}, live, "aa:bb:cc:dd:ee:ff", false, "lockout_host_key"},
	} {
		t.Run(name, func(t *testing.T) {
			err := restorePreflight(b, tc.info, target, tc.board, tc.hw, tc.accept)
			switch {
			case tc.wantCode == "" && err != nil:
				t.Fatalf("unexpected refusal: %v", err)
			case tc.wantCode != "" && (err == nil || err.code != tc.wantCode):
				t.Fatalf("got %v, want code %s", err, tc.wantCode)
			}
		})
	}
}

func TestRestoreCommandsAreFixedAdminOnlyWrites(t *testing.T) {
	t.Parallel()
	for _, op := range restoreOperations {
		if op.Class != operationWrite || op.allows("operator") || op.allows("readonly") || !op.allows("admin") {
			t.Fatalf("%s must be an admin-only write", op.Name)
		}
		if !strings.Contains(op.command, restoreDir) || strings.Contains(op.command, "$") {
			t.Fatalf("%s must use the fixed path and no variables: %s", op.Name, op.command)
		}
	}
	if !strings.HasPrefix(opRestoreUpload.command, "umask 077; mkdir -m 700 "+restoreDir+" &&") {
		t.Fatal("upload must create a fresh private directory, failing if the name exists")
	}
}

func TestRestoreEndpointRequiresAdminAndConfirmation(t *testing.T) {
	t.Parallel()
	dev, backup := "550e8400-e29b-41d4-a716-446655440000", "650e8400-e29b-41d4-a716-446655440000"
	call := func(role, body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/devices/"+dev+"/backups/"+backup+"/restore", strings.NewReader(body))
		req.SetPathValue("id", dev)
		req.SetPathValue("backup", backup)
		if role != "" {
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
		}
		rec := httptest.NewRecorder()
		(&app{}).restoreDeviceBackup(rec, req)
		return rec.Code
	}
	if got := call("", `{}`); got != http.StatusUnauthorized {
		t.Fatalf("unauthenticated: %d", got)
	}
	for _, role := range []string{"operator", "readonly"} {
		if got := call(role, `{"confirm_name":"x"}`); got != http.StatusForbidden {
			t.Fatalf("%s: %d", role, got)
		}
	}
	if got := call("admin", `{"unknown":1}`); got != http.StatusBadRequest {
		t.Fatalf("unknown field: %d", got)
	}
	if got := call("admin", `{"confirm_name":"x"}`); got != http.StatusBadRequest {
		t.Fatalf("missing password: %d", got)
	}
}

// Missing identity metadata must fail closed. Empty values must not compare equal and
// accidentally bypass the board/release confirmation gates.
func TestRestorePreflightRejectsUnknownIdentity(t *testing.T) {
	t.Parallel()
	signer := testSigner(t)
	target := deviceTarget{Fingerprint: "SHA256:pinned", signer: signer}
	keys := ssh.MarshalAuthorizedKey(signer.PublicKey())
	good := archiveInfo{AuthorizedKeys: keys, HostKeyFingerprint: "SHA256:pinned"}
	backup := deviceBackup{BoardName: "tplink,c7", Release: "24.10.4"}
	cases := []struct {
		name     string
		backup   deviceBackup
		live     backupBoard
		wantCode string
	}{
		{name: "missing backup board", backup: deviceBackup{Release: "24.10.4"}, live: backupBoard{Name: "tplink,c7", Release: "24.10.4"}, wantCode: "board_unknown"},
		{name: "missing live board", backup: backup, live: backupBoard{Release: "24.10.4"}, wantCode: "board_unknown"},
		{name: "missing backup release", backup: deviceBackup{BoardName: "tplink,c7"}, live: backupBoard{Name: "tplink,c7", Release: "24.10.4"}, wantCode: "release_mismatch"},
		{name: "missing live release", backup: backup, live: backupBoard{Name: "tplink,c7"}, wantCode: "release_mismatch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := restorePreflight(tc.backup, good, target, tc.live, "", false)
			if err == nil || err.code != tc.wantCode {
				t.Fatalf("got %v, want code %s", err, tc.wantCode)
			}
			if tc.wantCode == "board_unknown" && (!strings.Contains(err.msg, "board details") || !strings.Contains(err.msg, "Restore is blocked")) {
				t.Fatalf("board_unknown message must be plain and say restore is blocked: %q", err.msg)
			}
		})
	}
}

func TestRestorePreflightRequiresConfirmationWhenBackupHardwareIsMissing(t *testing.T) {
	t.Parallel()
	signer := testSigner(t)
	target := deviceTarget{Fingerprint: "SHA256:pinned", signer: signer}
	good := archiveInfo{
		AuthorizedKeys:     ssh.MarshalAuthorizedKey(signer.PublicKey()),
		HostKeyFingerprint: "SHA256:pinned",
	}
	live := backupBoard{Name: "tplink,c7", Release: "24.10.4"}
	backup := deviceBackup{BoardName: "tplink,c7", Release: "24.10.4"}

	if err := restorePreflight(backup, good, target, live, "aa:bb:cc:dd:ee:ff", false); err == nil || err.code != "hardware_unreadable" {
		t.Fatalf("missing backup hardware identity: got %v, want hardware_unreadable", err)
	}
	if err := restorePreflight(backup, good, target, live, "aa:bb:cc:dd:ee:ff", true); err != nil {
		t.Fatalf("explicit confirmation should allow missing backup hardware identity: %v", err)
	}
	if err := restorePreflight(backup, good, target, live, "", false); err == nil || err.code != "hardware_unreadable" {
		t.Fatalf("both hardware identities missing: got %v, want hardware_unreadable", err)
	}
}

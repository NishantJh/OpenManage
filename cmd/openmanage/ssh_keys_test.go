package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func testPubLine(t *testing.T, comment string) (string, string) {
	t.Helper()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	k, _ := ssh.NewPublicKey(pub)
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
	if comment != "" {
		line += " " + comment
	}
	return line, ssh.FingerprintSHA256(k)
}

func TestParseAuthorizedKeys(t *testing.T) {
	own, ownFP := testPubLine(t, "openmanage")
	other, otherFP := testPubLine(t, "laptop")
	file := "# note\n" + own + "\n\nnot a key\n" + other + "\n"
	keys, bad := parseAuthorizedKeys(file, ownFP)
	if len(keys) != 2 || bad != 1 {
		t.Fatalf("keys=%d bad=%d", len(keys), bad)
	}
	if !keys[0].view.OpenManage || keys[1].view.OpenManage || keys[1].view.Fingerprint != otherFP || keys[1].view.Comment != "laptop" {
		t.Fatalf("bad parse: %+v", keys)
	}
	if !hasFingerprint(keys, otherFP) || hasFingerprint(keys, "SHA256:nope") {
		t.Fatal("hasFingerprint wrong")
	}
	v := accessViewOf(keys, bad, rootPassword{})
	if len(v.Keys) != 2 || v.Unreadable != 1 {
		t.Fatal("view wrong")
	}
}

func TestNormalizeNewSSHKey(t *testing.T) {
	good, fp := testPubLine(t, "me@home")
	line, gotFP, problem := normalizeNewSSHKey("  " + good + "  ")
	if problem != "" || gotFP != fp || line != good {
		t.Fatalf("good key refused: %q %q", problem, line)
	}
	bare, _ := testPubLine(t, "")
	if _, _, p := normalizeNewSSHKey(bare); p != "" {
		t.Fatalf("key without comment refused: %s", p)
	}
	bad := map[string]string{
		"empty":     "",
		"garbage":   "hello world",
		"two lines": good + "\n" + good,
		"options":   `command="ls" ` + good,
		"comment":   strings.Replace(good, "me@home", "a;rm -rf", 1),
		"private":   "-----BEGIN OPENSSH PRIVATE KEY-----",
	}
	for name, in := range bad {
		if _, _, p := normalizeNewSSHKey(in); p == "" {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestAccessOpsAreFixedAndAdminOnly(t *testing.T) {
	for _, op := range []operation{opAddAuthorizedKey, opRemoveAuthorizedKey} {
		if op.Class != operationWrite || !canDo("admin", "device_access_write") || strings.Contains(op.command, "%s\\n\" \"$") {
			t.Errorf("op %s not a fixed admin write", op.Name)
		}
	}
	if canDo("operator", "device_access_write") || canDo("viewer", "device_access_read") {
		t.Error("non-admin can reach access actions")
	}
}

func TestAccessRecordsRoundTrip(t *testing.T) {
	own, ownFP := testPubLine(t, "openmanage")
	other, _ := testPubLine(t, "laptop")
	keys, bad := parseAuthorizedKeys(own+"\n"+other+"\n", ownFP)
	yes := true
	recs := accessRecords(keys, bad, rootPassword{Set: &yes, Damaged: true})
	if len(recs) != 3 {
		t.Fatalf("records=%d", len(recs))
	}
	view := deviceAccessView{Keys: []sshKeyView{}}
	for _, r := range recs {
		if r.Category != "system" || strings.Contains(strings.Join(mapValues(r.Fields), " "), "AAAAC3") {
			t.Fatalf("bad record %+v", r)
		}
		applyAccessRecord(&view, r.Entity, r.Key, r.Fields)
	}
	if !view.Known || view.PasswordSet == nil || !*view.PasswordSet || len(view.Keys) != 2 || !view.Keys[0].OpenManage {
		t.Fatalf("round trip lost data: %+v", view)
	}
	empty := deviceAccessView{Keys: []sshKeyView{}}
	if empty.Known {
		t.Fatal("empty view must be unknown")
	}
}

func mapValues(m map[string]string) []string {
	var out []string
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

func TestKeyLineStdinEndsWithOneNewline(t *testing.T) {
	for _, in := range []string{"ssh-ed25519 AAAA laptop", "ssh-ed25519 AAAA laptop\r", "ssh-ed25519 AAAA laptop\n"} {
		if got := string(keyLineStdin(in)); got != "ssh-ed25519 AAAA laptop\n" {
			t.Errorf("keyLineStdin(%q) = %q", in, got)
		}
	}
}

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPSKReloadFallsBackWhenHostapdCLIIsMissing(t *testing.T) {
	run := func(withCLI bool) string {
		dir := t.TempDir()
		bin := filepath.Join(dir, "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		marker := filepath.Join(dir, "called")
		stub := func(name, word string) {
			body := "#!/bin/sh\necho " + word + " >> " + marker + "\n"
			if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if withCLI {
			stub("hostapd_cli", "hostapd_cli")
		}
		stub("ubus", "ubus")
		cmd := exec.Command("sh", "-c", "i=phy0-ap0\n"+pskReloadCommand)
		cmd.Env = []string{"PATH=" + bin}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("reload (%v): %v %s", withCLI, err, out)
		}
		data, err := os.ReadFile(marker)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if got := run(true); !strings.Contains(got, "hostapd_cli") || strings.Contains(got, "ubus") {
		t.Fatalf("hostapd_cli branch = %q", got)
	}
	if got := run(false); !strings.Contains(got, "ubus") {
		t.Fatalf("ubus fallback = %q", got)
	}
}

// fakePSKDevice models the file, backup and restore timer behind the fixed psk_file commands.
type fakePSKDevice struct {
	mu           sync.Mutex
	files        map[string]string
	timerArmed   bool
	timerPath    string
	reloads      int
	failOp       string // command name that exits 1
	corruptWrite bool   // the written file differs from what was sent
	reloadSeen   []string
}

func newFakePSK(path, content string) *fakePSKDevice {
	f := &fakePSKDevice{files: map[string]string{}}
	if content != "" {
		f.files[path] = content
	}
	return f
}

func (f *fakePSKDevice) handle(cmd string, stdin []byte) (string, uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	lines := strings.SplitN(string(stdin), "\n", 4)
	path := lines[0]
	restore := func() {
		if bak, ok := f.files[path+pskBackupSuffix]; ok {
			f.files[path] = bak
			delete(f.files, path+pskBackupSuffix)
		} else {
			delete(f.files, path)
		}
	}
	name := ""
	for _, op := range pskOperations {
		if op.command == cmd {
			name = op.Name
		}
	}
	if name == "" {
		return "", 127
	}
	if f.failOp == name {
		return "", 1
	}
	switch name {
	case opPSKRead.Name:
		return f.files[path], 0
	case opPSKArm.Name:
		delete(f.files, path+pskBackupSuffix)
		if c, ok := f.files[path]; ok {
			f.files[path+pskBackupSuffix] = c
		}
		f.timerArmed, f.timerPath = true, path
	case opPSKWrite.Name:
		content := lines[1]
		if len(lines) > 2 {
			content += "\n" + strings.Join(lines[2:], "\n")
		}
		if f.corruptWrite {
			content += "# tampered\n"
		}
		f.files[path] = content
	case opPSKReload.Name:
		f.reloads++
		f.reloadSeen = append(f.reloadSeen, lines[1])
	case opPSKRestore.Name:
		f.timerArmed = false
		restore()
		f.reloads++
	case opPSKDisarm.Name:
		f.timerArmed = false
		delete(f.files, path+pskBackupSuffix)
	}
	return "", 0
}

// fireTimer simulates the device-side timer expiring (the SSH link was lost).
func (f *fakePSKDevice) fireTimer() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.timerArmed {
		return
	}
	p := f.timerPath
	if bak, ok := f.files[p+pskBackupSuffix]; ok {
		f.files[p] = bak
		delete(f.files, p+pskBackupSuffix)
	} else {
		delete(f.files, p)
	}
	f.timerArmed = false
}

const testPSKPath = "/etc/hostapd/guest.psk"

var testPSKEntries = []pskEntry{
	{Key: "Tempkey2345abcde", MAC: "00:00:00:00:00:00", Expires: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)},
}

func testPSKReq(current string) pskUpdate {
	return pskUpdate{Path: testPSKPath, Iface: "phy0-ap1", ExpectedHash: pskHash([]byte(current)), Entries: testPSKEntries}
}

func TestPSKUpdateAppliesAndVerifies(t *testing.T) {
	f := newFakePSK(testPSKPath, "")
	open := startFakeSSH(t, f.handle)
	var steps []string
	res := updatePSKFile(pskDeps{open: open, audit: func(s, st string) { steps = append(steps, s+":"+st) }}, testPSKReq(""))
	if res.Status != pskApplied {
		t.Fatalf("got %+v", res)
	}
	if f.files[testPSKPath] != string(renderPSKFile(testPSKEntries)) || f.timerArmed {
		t.Fatalf("file %q armed %v", f.files[testPSKPath], f.timerArmed)
	}
	if _, ok := f.files[testPSKPath+pskBackupSuffix]; ok {
		t.Fatal("backup (holds keys) left behind")
	}
	if f.reloadSeen[0] != "phy0-ap1" {
		t.Fatalf("reload iface %v", f.reloadSeen)
	}
	for _, s := range append(steps, res.Steps...) {
		if strings.Contains(s, "Tempkey") {
			t.Fatal("key in audit steps")
		}
	}
	if strings.Join(steps, ",") != "read:ok,arm:ok,write:ok,reload:ok,verify:ok,disarm:ok" {
		t.Fatalf("steps %v", steps)
	}
}

func TestPSKUpdateRefusesChangedFile(t *testing.T) {
	f := newFakePSK(testPSKPath, "# someone edited\n")
	res := updatePSKFile(pskDeps{open: startFakeSSH(t, f.handle)}, testPSKReq(""))
	if res.Status != pskRefused || f.timerArmed || f.files[testPSKPath] != "# someone edited\n" {
		t.Fatalf("got %+v files %v", res, f.files)
	}
}

func TestPSKUpdateRestoresOriginalOnEachFailure(t *testing.T) {
	const original = "# original\n00:00:00:00:00:00 StandingKey123\n"
	for _, tc := range []struct {
		name, fail string
		corrupt    bool
	}{
		{"write fails", opPSKWrite.Name, false},
		{"reload fails", opPSKReload.Name, false},
		{"read-back differs", "", true},
		{"disarm fails", opPSKDisarm.Name, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakePSK(testPSKPath, original)
			f.failOp, f.corruptWrite = tc.fail, tc.corrupt
			res := updatePSKFile(pskDeps{open: startFakeSSH(t, f.handle)}, testPSKReq(original))
			if res.Status != pskRolledBack {
				t.Fatalf("got %+v", res)
			}
			if f.files[testPSKPath] != original || f.timerArmed {
				t.Fatalf("file %q armed %v", f.files[testPSKPath], f.timerArmed)
			}
		})
	}
}

func TestPSKUpdateRemovesNewFileOnFailure(t *testing.T) {
	f := newFakePSK(testPSKPath, "")
	f.failOp = opPSKReload.Name
	res := updatePSKFile(pskDeps{open: startFakeSSH(t, f.handle)}, testPSKReq(""))
	if res.Status != pskRolledBack {
		t.Fatalf("got %+v", res)
	}
	if _, ok := f.files[testPSKPath]; ok {
		t.Fatal("file that did not exist before should be gone")
	}
}

func TestPSKArmFailureNeverDeletesOriginal(t *testing.T) {
	const original = "# original\n"
	f := newFakePSK(testPSKPath, original)
	f.failOp = opPSKArm.Name
	res := updatePSKFile(pskDeps{open: startFakeSSH(t, f.handle)}, testPSKReq(original))
	if res.Status != pskRefused || f.files[testPSKPath] != original {
		t.Fatalf("got %+v files %v", res, f.files)
	}
}

// If the link drops after the write, the restore also fails; the device timer undoes the change.
func TestPSKLostLinkLeavesDeviceTimerToRestore(t *testing.T) {
	const original = "# original\n"
	f := newFakePSK(testPSKPath, original)
	good := startFakeSSH(t, f.handle)
	calls := 0
	open := func() (*deviceSession, error) {
		calls++
		if calls > 1 { // verify and retry connections fail
			return nil, errTargetNotFound
		}
		return good()
	}
	f.failOp = opPSKRestore.Name
	res := updatePSKFile(pskDeps{open: open, rollback: 90 * time.Second}, testPSKReq(original))
	if res.Status != pskUnverified || !strings.Contains(res.Detail, "90 seconds") {
		t.Fatalf("got %+v", res)
	}
	if !f.timerArmed || f.files[testPSKPath] == original {
		t.Fatalf("expected written file and armed timer: %q armed %v", f.files[testPSKPath], f.timerArmed)
	}
	f.fireTimer()
	if f.files[testPSKPath] != original {
		t.Fatalf("timer did not restore: %q", f.files[testPSKPath])
	}
}

func TestPSKRejectsBadInput(t *testing.T) {
	for _, path := range []string{"/etc/passwd", "/etc/hostapd/../shadow", "/etc/hostapd/", "/tmp/..", "/tmp/a b", "/tmp/x;reboot", "/etc/hostapd/g.om-bak", "/etc/hostapd/g.om-new", "relative", "/tmp/" + strings.Repeat("a", 41), "/etc/hostapd/sub/g"} {
		if validatePSKTarget(path, "phy0-ap1") == nil {
			t.Errorf("path %q accepted", path)
		}
	}
	for _, path := range []string{"/etc/hostapd/guest.psk", "/tmp/guest_1.psk"} {
		if err := validatePSKTarget(path, "phy0-ap1"); err != nil {
			t.Errorf("path %q rejected: %v", path, err)
		}
	}
	for _, iface := range []string{"", "-i", "a b", "a;b", "a\nb", strings.Repeat("a", 16)} {
		if validatePSKTarget(testPSKPath, iface) == nil {
			t.Errorf("iface %q accepted", iface)
		}
	}
	bad := []pskEntry{
		{Key: "short", MAC: "00:00:00:00:00:00"},
		{Key: strings.Repeat("a", 64), MAC: "00:00:00:00:00:00"},
		{Key: "has space1234", MAC: "00:00:00:00:00:00"},
		{Key: "new\nline12345", MAC: "00:00:00:00:00:00"},
		{Key: "goodkey123", MAC: "zz:00:00:00:00:00"},
		{Key: "goodkey123", MAC: "00:00:00:00:00:00", VLANID: 5000},
	}
	for _, e := range bad {
		if validatePSKEntries([]pskEntry{e}) == nil {
			t.Errorf("entry %+v accepted", e)
		}
	}
	dup := pskEntry{Key: "goodkey123", MAC: "00:00:00:00:00:00"}
	if validatePSKEntries([]pskEntry{dup, dup}) == nil {
		t.Error("duplicate accepted")
	}
	if validatePSKEntries(make([]pskEntry, pskMaxEntries+1)) == nil {
		t.Error("too many accepted")
	}
	// A rejected request never reaches the device.
	res := updatePSKFile(pskDeps{open: func() (*deviceSession, error) { t.Fatal("device contacted"); return nil, nil }},
		pskUpdate{Path: "/etc/passwd", Iface: "x", ExpectedHash: "x"})
	if res.Status != pskRefused {
		t.Fatalf("got %+v", res)
	}
}

func TestPSKRenderParseRoundTrip(t *testing.T) {
	in := []pskEntry{
		{Key: "AAAAbbbb1234", MAC: "aa:bb:cc:dd:ee:ff", VLANID: 30, Expires: time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)},
		{Key: "Zz9Zz9Zz9Zz9", MAC: "00:00:00:00:00:00"},
	}
	out, err := parsePSKFile(renderPSKFile(in))
	if err != nil || len(out) != 2 || out[0] != in[0] || out[1] != in[1] {
		t.Fatalf("out %+v err %v", out, err)
	}
	for _, bad := range []string{"keyid=x 00:00:00:00:00:00 secret123\n", "00:00:00:00:00:00\n", "# om-expires nonsense\n"} {
		if _, err := parsePSKFile([]byte(bad)); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	if e, err := parsePSKFile(nil); err != nil || len(e) != 0 {
		t.Fatalf("empty: %v %v", e, err)
	}
}

func TestPSKOperationsAreFixedWrites(t *testing.T) {
	for _, op := range pskOperations {
		if op.Class != operationWrite || op.allows("readonly") || !op.allows("admin") || op.Audit != auditTransactional {
			t.Errorf("%s: class %s roles %v", op.Name, op.Class, op.Roles)
		}
		// Every use of a stdin variable is double-quoted; no eval, no unquoted expansion.
		for _, bad := range []string{"eval", " $p ", " $i ", " $n "} {
			if strings.Contains(op.command, bad) {
				t.Errorf("%s contains %q", op.Name, bad)
			}
		}
	}
}

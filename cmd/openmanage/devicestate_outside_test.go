package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func stampFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "config_stamp", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The fixtures are the real output of the stamp command on BusyBox 1.36.1 (the version in
// OpenWrt 23.05 and 24.10) over a small /etc/config.
func TestParseConfigStampBusyBoxOutput(t *testing.T) {
	base, problem := parseConfigStamp(stampFixture(t, "busybox-1.36.1-sha256.txt"))
	if base == "" || problem != "" {
		t.Fatalf("sha256 output: stamp=%q problem=%q", base, problem)
	}
	changed, problem := parseConfigStamp(stampFixture(t, "busybox-1.36.1-sha256-hostname-changed.txt"))
	if changed == "" || problem != "" || changed == base {
		t.Fatalf("one changed file must change the stamp: %q vs %q (%s)", changed, base, problem)
	}
	md5, problem := parseConfigStamp(stampFixture(t, "busybox-1.36.1-md5.txt"))
	if md5 == "" || problem != "" {
		t.Fatalf("md5 fallback output: stamp=%q problem=%q", md5, problem)
	}
	if again, _ := parseConfigStamp("\n" + strings.ReplaceAll(stampFixture(t, "busybox-1.36.1-sha256.txt"), "\n", "\r\n")); again != base {
		t.Fatal("line endings and blank lines must not matter")
	}
	for name, tc := range map[string]struct{ out, want string }{
		"no digest tool":      {stampFixture(t, "no-digest-tool.txt"), configCheckNoTool},
		"empty":               {"  \n", configCheckNoFiles},
		"old stat output":     {"/etc/config/wireless 1700000000 20\n", configCheckBadOutput},
		"shell error text":    {"ash: sha256sum: not found\n", configCheckBadOutput},
		"path outside config": {strings.Repeat("a", 64) + "  /etc/passwd\n", configCheckBadOutput},
		"one bad line":        {stampFixture(t, "busybox-1.36.1-sha256.txt") + "garbage\n", configCheckBadOutput},
	} {
		if stamp, problem := parseConfigStamp(tc.out); stamp != "" || problem != tc.want {
			t.Errorf("%s: stamp=%q problem=%q, want %q", name, stamp, problem, tc.want)
		}
	}
}

// The stamp command must not use anything stock OpenWrt lacks (store review R1: `stat` is not
// in OpenWrt's BusyBox). Allowed: shell builtins and the sha256sum and md5sum applets.
func TestConfigStampCommandUsesOnlyStockTools(t *testing.T) {
	allowed := map[string]bool{"for": true, "f": true, "in": true, "do": true, "done": true, "continue": true,
		"echo": true, "nohash": true, "sha256sum": true, "md5sum": true, "etc": true, "config": true, "dev": true, "null": true}
	for _, word := range regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`).FindAllString(configStampOperation.command, -1) {
		if !allowed[word] {
			t.Errorf("stamp command uses %q; stock OpenWrt may not have it", word)
		}
	}
}

// runStampCommand runs the real command text in a real shell, over dir instead of /etc/config,
// and returns the output as the device would print it.
func runStampCommand(t *testing.T, shell []string, dir, path string) string {
	t.Helper()
	text := strings.ReplaceAll(configStampOperation.command, configStampDir+"/", dir+"/")
	cmd := exec.Command(shell[0], append(shell[1:], "-c", text)...)
	if path != "" {
		cmd.Env = []string{"PATH=" + path}
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: the stamp command must exit 0: %v", shell, err)
	}
	return strings.ReplaceAll(string(out), dir+"/", configStampDir+"/")
}

// The real command text runs in a POSIX shell, and in BusyBox ash when BusyBox is installed.
func TestConfigStampCommandInRealShell(t *testing.T) {
	shells := map[string][]string{}
	if p, err := exec.LookPath("sh"); err == nil {
		shells["sh"] = []string{p}
	}
	if p, err := exec.LookPath("busybox"); err == nil {
		shells["busybox ash"] = []string{p, "ash"}
	}
	if len(shells) == 0 {
		t.Skip("no shell to run the command in")
	}
	for name, shell := range shells {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(file, text string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if out := runStampCommand(t, shell, dir, ""); strings.TrimSpace(out) != "" {
				t.Fatalf("empty folder printed %q", out)
			}
			write("system", "config system\n\toption hostname 'OpenWrt'\n")
			write("wireless", "config wifi-device 'radio0'\n")
			write("empty", "")
			write("odd name", "x\n")
			if err := os.Mkdir(filepath.Join(dir, "folder"), 0o700); err != nil {
				t.Fatal(err)
			}
			out := runStampCommand(t, shell, dir, "")
			first, problem := parseConfigStamp(out)
			if first == "" || problem != "" || strings.Count(out, "\n") != 4 {
				t.Fatalf("stamp=%q problem=%q out=%q", first, problem, out)
			}
			// Same content, new modification time: no change.
			old := time.Now().Add(-time.Hour)
			if err := os.Chtimes(filepath.Join(dir, "system"), old, old); err != nil {
				t.Fatal(err)
			}
			if again, _ := parseConfigStamp(runStampCommand(t, shell, dir, "")); again != first {
				t.Fatal("stamp moved without a content change")
			}
			// What `uci set` + `uci commit` does: the file content changes.
			write("system", "config system\n\toption hostname 'changed'\n")
			if next, problem := parseConfigStamp(runStampCommand(t, shell, dir, "")); next == "" || next == first || problem != "" {
				t.Fatalf("content change not seen: %q -> %q (%s)", first, next, problem)
			}
			// A new file is a change too.
			write("sqm", "config queue\n")
			if next, _ := parseConfigStamp(runStampCommand(t, shell, dir, "")); next == first {
				t.Fatal("new file not seen")
			}
			// No digest tool on the device: said plainly, never an empty "nothing changed".
			noTool := runStampCommand(t, shell, dir, t.TempDir())
			if strings.Contains(noTool, "nohash") { // BusyBox ash may run its own applets whatever PATH says
				if _, problem := parseConfigStamp(noTool); problem != configCheckNoTool {
					t.Fatalf("missing tools gave problem %q, out %q", problem, noTool)
				}
			} else if _, problem := parseConfigStamp(noTool); problem != "" {
				t.Fatalf("out=%q problem=%q", noTool, problem)
			}
		})
	}
}

// The poll's check against a device over SSH: a check that cannot run is stored and shown
// (attention card, change list); a working check stores the outside change and clears it.
func TestConfigCheckStateStoredAndShown(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	if _, err := db.Exec(ctx, `UPDATE devices SET status='online' WHERE id=$1`, deviceID); err != nil {
		t.Fatal(err)
	}
	stampOut, stampCode := stampFixture(t, "no-digest-tool.txt"), uint32(0)
	exportOut, exportCode := ingestWifiBase, uint32(0)
	exports := 0
	open := startFakeSSH(t, func(cmd string, _ []byte) (string, uint32) {
		if cmd == configStampOperation.command {
			return stampOut, stampCode
		}
		if cmd == configExportOperation.command {
			exports++
			return exportOut, exportCode
		}
		return "", 127
	})
	poll := func() configCheck {
		t.Helper()
		session, err := open()
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		c := a.readConfigCheck(ctx, session, deviceID)
		a.storeConfigCheckState(ctx, deviceID, c, a.ingestOutsideChange(ctx, deviceID, c))
		return c
	}
	state := func() (string, string) {
		t.Helper()
		var st, reason string
		if err := db.QueryRow(ctx, `SELECT fields->>'state', fields->>'reason' FROM device_records
			WHERE device_id=$1 AND category='device' AND entity=$2`, deviceID, entityConfigCheck).Scan(&st, &reason); err != nil {
			t.Fatal(err)
		}
		return st, reason
	}
	cards := func() []attentionItem {
		t.Helper()
		items, err := a.attentionConfigCheckItems(ctx, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return items
	}

	// A device without a digest tool: failed, with a card and a line for the change list.
	if c := poll(); !c.Ran || c.Problem != configCheckNoTool {
		t.Fatalf("check = %+v", c)
	}
	if st, reason := state(); st != "failed" || reason != configCheckNoTool {
		t.Fatalf("state=%s reason=%s", st, reason)
	}
	items := cards()
	if len(items) != 1 || items[0].Key != "config_check:"+deviceID || !strings.Contains(items[0].Title, "cannot check test-router") ||
		!strings.Contains(items[0].Detail, "sha256sum") {
		t.Fatalf("cards = %+v", items)
	}
	rec := httptest.NewRecorder()
	a.listDeviceChanges(rec, userRequest(http.MethodGet, "/api/device-changes?device_id="+deviceID, "", roleReadonly))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"reason":"no_tool"`) {
		t.Fatalf("change list = %d %s", rec.Code, rec.Body.String())
	}
	var since time.Time
	_ = db.QueryRow(ctx, `SELECT read_at FROM device_records WHERE device_id=$1 AND entity=$2`, deviceID, entityConfigCheck).Scan(&since)
	poll() // still failing: the "since" time stays
	var since2 time.Time
	_ = db.QueryRow(ctx, `SELECT read_at FROM device_records WHERE device_id=$1 AND entity=$2`, deviceID, entityConfigCheck).Scan(&since2)
	if !since.Equal(since2) {
		t.Fatal("an unchanged state was rewritten")
	}
	// The stamp command itself fails (exit status).
	stampCode = 1
	poll()
	if _, reason := state(); reason != configCheckStampFailed {
		t.Fatalf("reason=%s", reason)
	}
	// The stamp works but the changed config cannot be read.
	stampOut, stampCode, exportCode = stampFixture(t, "busybox-1.36.1-sha256.txt"), 0, 1
	poll()
	if _, reason := state(); reason != configCheckExportFailed {
		t.Fatalf("reason=%s", reason)
	}
	// Working: baseline stored, state ok, card gone, stamp saved.
	exportCode = 0
	if c := poll(); !c.Ran || c.Problem != "" || c.Export == "" {
		t.Fatalf("check = %+v", c)
	}
	if st, reason := state(); st != "ok" || reason != "" {
		t.Fatalf("state=%s reason=%s", st, reason)
	}
	if len(cards()) != 0 {
		t.Fatal("card stayed after the check worked")
	}
	want, _ := parseConfigStamp(stampOut)
	var stamp string
	_ = db.QueryRow(ctx, `SELECT config_stamp FROM devices WHERE id=$1`, deviceID).Scan(&stamp)
	if stamp != want {
		t.Fatalf("stamp = %q", stamp)
	}
	// Unchanged stamp: no export read.
	before := exports
	if c := poll(); !c.Ran || c.Export != "" || exports != before {
		t.Fatalf("unchanged stamp read the export: %+v", c)
	}
	// A hand-made change on the device: seen on the next poll as an outside change.
	stampOut, exportOut = stampFixture(t, "busybox-1.36.1-sha256-hostname-changed.txt"), ingestWifiNew
	poll()
	var drift bool
	var source string
	_ = db.QueryRow(ctx, `SELECT drift, source FROM config_snapshots WHERE device_id=$1 ORDER BY id DESC LIMIT 1`, deviceID).Scan(&drift, &source)
	if !drift || source != ingestSourceOutsideChange {
		t.Fatalf("outside change: drift=%v source=%s", drift, source)
	}
}

func TestOutsideChangeDetail(t *testing.T) {
	got := outsideChangeDetail([]string{"a", "b", "c", "d", "e", "f", "g"})
	if got != "Changed: a; b; c; d; e; and 2 more." {
		t.Fatalf("detail = %q", got)
	}
}

// A changed export read by the poll is stored with source outside_change, lists the change on
// the attention card, ignores our own changes, and the stamp is kept only after storing.
func TestOutsideChangeIngestAndCard(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}

	// No export: nothing happens.
	a.ingestOutsideChange(ctx, deviceID, configCheck{Stamp: "s0"})
	var n int
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM config_snapshots WHERE device_id=$1`, deviceID).Scan(&n)
	if n != 0 {
		t.Fatalf("snapshots = %d", n)
	}
	// First read is a baseline: no drift, source poll, stamp saved.
	a.ingestOutsideChange(ctx, deviceID, configCheck{Stamp: "s1", Export: ingestWifiBase})
	var drift bool
	var source, stamp string
	_ = db.QueryRow(ctx, `SELECT drift, source FROM config_snapshots WHERE device_id=$1 ORDER BY id DESC LIMIT 1`, deviceID).Scan(&drift, &source)
	_ = db.QueryRow(ctx, `SELECT config_stamp FROM devices WHERE id=$1`, deviceID).Scan(&stamp)
	if drift || source != ingestSourcePoll || stamp != "s1" {
		t.Fatalf("baseline: drift=%v source=%s stamp=%s", drift, source, stamp)
	}
	// Same config, new stamp (our own change already captured): no drift, stamp moves.
	a.ingestOutsideChange(ctx, deviceID, configCheck{Stamp: "s2", Export: ingestWifiBase})
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM config_snapshots WHERE device_id=$1 AND drift`, deviceID).Scan(&n)
	if n != 0 {
		t.Fatalf("unchanged export made drift")
	}
	// A real outside change: drift, source outside_change, card lists it.
	a.ingestOutsideChange(ctx, deviceID, configCheck{Stamp: "s3", Export: ingestWifiNew})
	_ = db.QueryRow(ctx, `SELECT drift, source FROM config_snapshots WHERE device_id=$1 ORDER BY id DESC LIMIT 1`, deviceID).Scan(&drift, &source)
	if !drift || source != ingestSourceOutsideChange {
		t.Fatalf("outside: drift=%v source=%s", drift, source)
	}
	items, err := a.attentionDriftItems(ctx, time.Now())
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%v err=%v", items, err)
	}
	if !strings.Contains(items[0].Title, "outside OpenManage") || !strings.Contains(items[0].Detail, "NewIoT") {
		t.Fatalf("card = %+v", items[0])
	}
}

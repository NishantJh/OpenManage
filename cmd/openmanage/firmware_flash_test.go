package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUpgradeOutcome(t *testing.T) {
	ok, warn, bad := upgradeCheck{"a", "ok", ""}, upgradeCheck{"b", "warning", ""}, upgradeCheck{"c", "failed", ""}
	for name, tc := range map[string]struct {
		checks []upgradeCheck
		want   string
	}{
		"all ok":        {[]upgradeCheck{ok, ok}, "done"},
		"one warning":   {[]upgradeCheck{ok, warn}, "done_with_warnings"},
		"failure wins":  {[]upgradeCheck{warn, bad, ok}, "needs_attention"},
		"failure first": {[]upgradeCheck{bad, warn}, "needs_attention"},
		"no checks yet": {nil, "done"},
	} {
		if got := upgradeOutcome(tc.checks); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

func TestMissingPackages(t *testing.T) {
	plan := firmwarePlan{Packages: []string{"-wpad-basic-mbedtls", "luci-theme-fluent", "libubus", "tcpdump"}}
	exp := expectedPackages(plan)
	if len(exp) != 3 || exp[0] != "luci-theme-fluent" {
		t.Fatalf("expected = %v", exp)
	}
	installed := []firmwarePackage{{Name: "luci-theme-fluent"}, {Name: "libubus20250102"}}
	got := missingPackages(exp, installed)
	if len(got) != 1 || got[0] != "tcpdump" {
		t.Fatalf("missing = %v (an ABI-suffixed library must satisfy its plain name)", got)
	}
}

func TestRestartVerdict(t *testing.T) {
	long := flashDownWait + time.Second
	for name, tc := range map[string]struct {
		now, before     string
		reachable, down bool
		since           time.Duration
		want            string
	}{
		"unreachable":                {"", "b1", false, true, time.Minute, "waiting"},
		"new boot id":                {"b2", "b1", true, false, time.Second, "restarted"},
		"same boot soon":             {"b1", "b1", true, false, time.Minute, "waiting"},
		"same boot long after":       {"b1", "b1", true, false, long, "never_restarted"},
		"same boot after a blip":     {"b1", "b1", true, true, long, "never_restarted"},
		"unknown boot, seen down":    {"", "", true, true, time.Minute, "restarted"},
		"unknown boot, never down":   {"", "", true, false, long, "never_restarted"},
		"unknown before, boot given": {"b2", "", true, true, time.Minute, "restarted"},
	} {
		if got := restartVerdict(tc.now, tc.before, tc.reachable, tc.down, tc.since); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

func TestFlashOperationIsFixedAndAdminOnly(t *testing.T) {
	op := opUpgradeFlash
	if op.Class != operationWrite || op.allows("operator") || op.allows("readonly") || !op.allows("admin") {
		t.Fatal("flashing is a write operation for admins only")
	}
	for _, bad := range []string{" -n", " -F", " -f", " -R", "$"} {
		// "$want" is the one allowed expansion: the hash arrives on stdin.
		if bad == "$" {
			if strings.Count(op.command, "$") != 1 || !strings.Contains(op.command, `"$want  `) {
				t.Errorf("only $want may be expanded: %s", op.command)
			}
			continue
		}
		if strings.Contains(op.command, bad) {
			t.Errorf("the flash command must never carry %q: %s", bad, op.command)
		}
	}
	if !strings.Contains(op.command, "sha256sum -c -s") || !strings.Contains(op.command, "read -r want") {
		t.Errorf("the flash command must re-check the hash from stdin before flashing: %s", op.command)
	}
	// Preparation operations may only test an image, never flash it.
	for _, prep := range upgradeOperations {
		if strings.Contains(prep.command, "sysupgrade") && !strings.Contains(prep.command, " -T ") {
			t.Errorf("%s must not flash: %s", prep.Name, prep.command)
		}
	}
}

func TestFlashEndpointRefusesNonAdmins(t *testing.T) {
	dev := "550e8400-e29b-41d4-a716-446655440000"
	for _, role := range []string{"operator", "readonly"} {
		req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"confirm_name":"x"}`))
		req.SetPathValue("id", dev)
		req.SetPathValue("job", "1")
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
		rec := httptest.NewRecorder()
		(&app{}).flashFirmwareUpgrade(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d, want 403", role, rec.Code)
		}
	}
}

func TestFlashClaimChecksAndAcknowledge(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	deviceID, userID := seedDeviceAndUser(t, db)
	var backupID string
	if err := db.QueryRow(ctx, `INSERT INTO device_backups(id,device_id,digest,size_bytes,file_count,board_name,target,release,hardware_id,hostkey_fingerprint,key_version,ciphertext,pinned)
		VALUES(gen_random_uuid(),$1,'d',1,1,'b','t','24.10.4','','fp',1,'\x00',TRUE) RETURNING id::text`, deviceID).Scan(&backupID); err != nil {
		t.Fatal(err)
	}
	var id int64
	plan := `{"warnings":["This moves to a new release branch."],"packages":[]}`
	if err := db.QueryRow(ctx, `INSERT INTO firmware_upgrades(device_id,version,status,plan,image_sha256,backup_id,backup_pinned_by_job,created_by,ready_at,expires_at)
		VALUES($1,'25.12.2','ready',$2,$3,$4,TRUE,$5,NOW(),NOW()+INTERVAL '10 minutes') RETURNING id`,
		deviceID, plan, strings.Repeat("a", 64), backupID, userID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	flash := func(body string) int {
		req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(body))
		req.SetPathValue("id", deviceID)
		req.SetPathValue("job", fmt.Sprint(id))
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
		rec := httptest.NewRecorder()
		a.flashFirmwareUpgrade(rec, req)
		return rec.Code
	}
	status := func() (s, detail string) {
		_ = db.QueryRow(ctx, `SELECT status, detail FROM firmware_upgrades WHERE id=$1`, id).Scan(&s, &detail)
		return
	}
	if c := flash(`{"confirm_name":"wrong-name","acknowledge_warnings":true}`); c != http.StatusBadRequest {
		t.Fatalf("wrong device name: %d", c)
	}
	if c := flash(`{"admin_password":"test-admin-password","confirm_name":"test-router"}`); c != http.StatusBadRequest {
		t.Fatalf("unacknowledged warnings: %d", c)
	}
	if s, _ := status(); s != "ready" {
		t.Fatalf("a refused flash must leave the job ready, status = %q", s)
	}
	_, _ = db.Exec(ctx, `UPDATE firmware_upgrades SET expires_at=NOW()-INTERVAL '1 minute' WHERE id=$1`, id)
	if c := flash(`{"admin_password":"test-admin-password","confirm_name":"test-router","acknowledge_warnings":true}`); c != http.StatusConflict {
		t.Fatalf("expired image: %d", c)
	}
	_, _ = db.Exec(ctx, `UPDATE firmware_upgrades SET expires_at=NOW()+INTERVAL '10 minutes' WHERE id=$1`, id)

	// A VLAN path test or a Wi-Fi key change on the device blocks the flash (S3).
	if _, err := db.Exec(ctx, `INSERT INTO vlan_path_tests
		(vlan_id,router_device_id,ap_device_id,router_name,ap_name,status,expires_at,started_at)
		VALUES (20,$1,$1,'R','A','running',NOW()+INTERVAL '10 minutes',NOW())`, deviceID); err != nil {
		t.Fatal(err)
	}
	if c := flash(`{"admin_password":"test-admin-password","confirm_name":"test-router","acknowledge_warnings":true}`); c != http.StatusConflict {
		t.Fatalf("flash during a VLAN path test: %d", c)
	}
	_, _ = db.Exec(ctx, `DELETE FROM vlan_path_tests`)
	var wifiID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,section,ssid,options,generated,status,created_by)
		VALUES($1,'default_radio0','Home',ARRAY['key']::text[],false,'applying',$2) RETURNING id`, deviceID, userID).Scan(&wifiID); err != nil {
		t.Fatal(err)
	}
	if c := flash(`{"admin_password":"test-admin-password","confirm_name":"test-router","acknowledge_warnings":true}`); c != http.StatusConflict {
		t.Fatalf("flash during a Wi-Fi key change: %d", c)
	}
	_, _ = db.Exec(ctx, `DELETE FROM wifi_secret_changes WHERE id=$1`, wifiID)
	if s, _ := status(); s != "ready" {
		t.Fatalf("a busy refusal must leave the job ready, status = %q", s)
	}

	// The claim succeeds; the device has no credentials here, so the job ends as stopped
	// before any command is sent, and releases the backup it pinned.
	if c := flash(`{"admin_password":"test-admin-password","confirm_name":"test-router","acknowledge_warnings":true}`); c != http.StatusAccepted {
		t.Fatalf("valid flash: %d", c)
	}
	if c := flash(`{"admin_password":"test-admin-password","confirm_name":"test-router","acknowledge_warnings":true}`); c != http.StatusConflict {
		t.Fatalf("a second flash of the same job: %d", c)
	}
	var s, detail string
	for range 40 {
		if s, detail = status(); s == "stopped" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if s != "stopped" || !strings.HasPrefix(detail, "not flashed:") {
		t.Fatalf("status = %q, detail = %q", s, detail)
	}
	var pinned bool
	_ = db.QueryRow(ctx, `SELECT pinned FROM device_backups WHERE id=$1`, backupID).Scan(&pinned)
	if pinned {
		t.Fatal("a job that never flashed must release its backup")
	}

	// Acknowledging a finished result releases the backup the job pinned, once.
	_, _ = db.Exec(ctx, `UPDATE device_backups SET pinned=TRUE WHERE id=$1`, backupID)
	_, _ = db.Exec(ctx, `UPDATE firmware_upgrades SET status='needs_attention' WHERE id=$1`, id)
	ack := func() int {
		req := httptest.NewRequest(http.MethodPost, "/x", nil)
		req.SetPathValue("id", deviceID)
		req.SetPathValue("job", fmt.Sprint(id))
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "operator"}))
		rec := httptest.NewRecorder()
		a.acknowledgeFirmwareUpgrade(rec, req)
		return rec.Code
	}
	if c := ack(); c != http.StatusOK {
		t.Fatalf("acknowledge: %d", c)
	}
	_ = db.QueryRow(ctx, `SELECT pinned FROM device_backups WHERE id=$1`, backupID).Scan(&pinned)
	if pinned {
		t.Fatal("acknowledging must release the pinned backup")
	}
	if c := ack(); c != http.StatusConflict {
		t.Fatalf("a second acknowledge: %d", c)
	}
}

func TestWebUICheckAndPackageDiff(t *testing.T) {
	pk := func(names ...string) []firmwarePackage {
		var out []firmwarePackage
		for _, n := range names {
			out = append(out, firmwarePackage{Name: n})
		}
		return out
	}
	before := pk("luci", "luci-base", "uhttpd", "libfoo20240101", "luci-app-old", "busybox")
	if c := webUICheck(before, pk("uhttpd", "busybox"), firmwarePlan{}); c.Status != "failed" {
		t.Fatalf("lost luci = %+v", c)
	}
	if c := webUICheck(before, pk("luci", "luci-base", "uhttpd"), firmwarePlan{}); c.Status != "warning" {
		t.Fatalf("lost app = %+v", c)
	}
	plan := firmwarePlan{Dropped: []string{"luci-app-old"}}
	if c := webUICheck(before, pk("luci", "luci-base", "uhttpd"), plan); c.Status != "ok" {
		t.Fatalf("dropped on purpose = %+v", c)
	}
	if c := webUICheck(pk("busybox"), pk("busybox"), plan); c.Status != "ok" {
		t.Fatalf("no web ui before = %+v", c)
	}
	after := pk("luci", "luci-base", "uhttpd", "libfoo20250101", "luci-app-new", "busybox")
	if c := packageDiffCheck(firmwareManifest{Packages: before}, firmwareManifest{Packages: after}, plan); c.Status != "ok" || !strings.Contains(c.Detail, "1 added") {
		t.Fatalf("diff = %+v", c)
	}
	if c := packageDiffCheck(firmwareManifest{Packages: before}, firmwareManifest{Packages: pk("busybox")}, plan); c.Status != "warning" || !strings.Contains(c.Detail, "luci-base") {
		t.Fatalf("diff = %+v", c)
	}
	// Only world packages are compared: dependency and kmod churn is not noise.
	worldBefore := firmwareManifest{World: []string{"luci", "tcpdump"}, Packages: before}
	worldAfter := firmwareManifest{World: []string{"luci", "tcpdump"}, Packages: append(after, firmwarePackage{Name: "kmod-new"})}
	if c := packageDiffCheck(worldBefore, worldAfter, plan); c.Status != "ok" {
		t.Fatalf("dependency churn must not warn: %+v", c)
	}
}

func TestPackageDiffSameReleaseKeepsInstalledPackages(t *testing.T) {
	t.Parallel()
	// A same-release reinstall can drop a package from the world set while it stays
	// installed. It is not a removal, and a version bump is not a change.
	before := firmwareManifest{
		World:    []string{"dnsmasq", "iwinfo", "luci", "hostapd-utils"},
		Packages: []firmwarePackage{{Name: "dnsmasq", Version: "2.90-r2"}, {Name: "iwinfo", Version: "1"}, {Name: "luci", Version: "1"}, {Name: "hostapd-utils", Version: "r7"}},
	}
	after := firmwareManifest{
		World:    []string{},
		Packages: []firmwarePackage{{Name: "dnsmasq", Version: "2.90-r4"}, {Name: "iwinfo", Version: "2"}, {Name: "luci", Version: "2"}, {Name: "hostapd-utils", Version: "r9"}},
	}
	if c := packageDiffCheck(before, after, firmwarePlan{}); c.Status != "ok" {
		t.Fatalf("same-release version bumps must not warn: %+v", c)
	}
}

func TestABIVersionFree(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"libgcc1":  "libgcc",
		"jansson4": "jansson",
		"dnsmasq":  "dnsmasq",
		"libfoo2":  "libfoo",
		"openssl3": "openssl",
		"123":      "123",
		// Real installed names against what the 25.12 feeds list.
		"libiptext6-0": "libiptext6",
		"libiptext0":   "libiptext",
		"libusb-1.0-0": "libusb-1.0",
		"libbz2-1.0":   "libbz2",
		"libpcre2":     "libpcre",
		"kmod-nf-nat6": "kmod-nf-nat",
	}
	for in, want := range cases {
		if got := abiVersionFree(in); got != want {
			t.Errorf("abiVersionFree(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRecoveryNamesIncludesNotIncludedAndRemoved(t *testing.T) {
	before := firmwareManifest{World: []string{"luci", "tcpdump", "theme"}, Packages: []firmwarePackage{{Name: "luci"}, {Name: "tcpdump"}, {Name: "theme"}}}
	after := firmwareManifest{World: []string{"luci"}, Packages: []firmwarePackage{{Name: "luci"}}}
	plan := firmwarePlan{Unavailable: []string{"third-party"}, NotIncluded: []string{"image-only"}, Dropped: []string{"theme"}}
	got := recoveryNames(plan, before, after)
	want := map[string]bool{"third-party": true, "image-only": true, "tcpdump": true}
	if len(got) != len(want) {
		t.Fatalf("recovery names = %v", got)
	}
	for _, name := range got {
		if !want[name] {
			t.Fatalf("unexpected recovery name %q in %v", name, got)
		}
	}
}

func TestPackagesCheckFailsOnMissingWifiStack(t *testing.T) {
	installed := []firmwarePackage{{Name: "busybox"}, {Name: "wpad-basic-mbedtls"}}
	if c := packagesCheck([]string{"busybox", "wpad-openssl"}, installed); c.Status != "failed" || !strings.Contains(c.Detail, "Wi-Fi") {
		t.Fatalf("missing wpad must fail: %+v", c)
	}
	if c := packagesCheck([]string{"busybox"}, installed); c.Status != "ok" {
		t.Fatalf("installed package: %+v", c)
	}
}

func TestAfterFlashChecksWarnsWithoutBaseline(t *testing.T) {
	checks := afterFlashChecks(firmwareManifest{}, firmwareManifest{Release: "25.12.6"}, firmwarePlan{})
	if len(checks) != 1 || checks[0].Status != "warning" || !strings.Contains(checks[0].Detail, "no pre-flash inventory") {
		t.Fatalf("checks = %+v", checks)
	}
}

func TestPostFlashWiFiCheck(t *testing.T) {
	before := firmwareManifest{Wireless: []firmwareRadio{{Name: "radio0", Up: true, SSIDs: []string{"Home", "Guest"}}}}
	good := firmwareManifest{Wireless: []firmwareRadio{{Name: "radio0", Up: true, SSIDs: []string{"Home", "Guest"}}}}
	if c := postFlashWiFiCheck(before, good); c.Status != "ok" {
		t.Fatalf("healthy Wi-Fi = %+v", c)
	}
	if c := postFlashWiFiCheck(before, firmwareManifest{Wireless: []firmwareRadio{{Name: "radio0", Up: false}}}); c.Status != "failed" {
		t.Fatalf("radio down = %+v", c)
	}
	if c := postFlashWiFiCheck(before, firmwareManifest{Wireless: []firmwareRadio{{Name: "radio0", Up: true, SSIDs: []string{"Home"}}}}); c.Status != "failed" {
		t.Fatalf("missing SSID = %+v", c)
	}
	off := firmwareManifest{Wireless: []firmwareRadio{{Name: "radio1", Up: false}}}
	if c := postFlashWiFiCheck(off, off); c.Status != "ok" {
		t.Fatalf("an already-disabled radio must not fail: %+v", c)
	}
	if c := postFlashWiFiCheck(firmwareManifest{}, firmwareManifest{}); c.Status != "warning" {
		t.Fatalf("a wired device without Wi-Fi must warn, not fail: %+v", c)
	}
}

func TestJudgePostFlashInternet(t *testing.T) {
	t.Parallel()
	one := 10.0
	good := healthNet{WANIface: "wan", WANUp: true, Internet: netPing{Sent: true, AvgMs: &one},
		DNS: []netDNSProbe{{Server: "127.0.0.1", Name: "openwrt.org", OK: true}}}
	cases := []struct {
		name   string
		mod    func(h *healthNet)
		status string
		final  bool
	}{
		{"good", func(h *healthNet) {}, "ok", true},
		{"no wan configured", func(h *healthNet) { h.WANIface = "" }, "ok", true},
		{"wan down", func(h *healthNet) { h.WANUp = false }, "failed", false},
		{"no ping", func(h *healthNet) { h.Internet.LossPct = 100 }, "failed", false},
		{"no ping sent", func(h *healthNet) { h.Internet.Sent = false }, "failed", false},
		{"dns broken", func(h *healthNet) { h.DNS[0].OK = false }, "failed", false},
	}
	for _, c := range cases {
		h := good
		h.DNS = append([]netDNSProbe(nil), good.DNS...)
		c.mod(&h)
		got, final := judgePostFlashInternet(h)
		if got.Status != c.status || final != c.final {
			t.Errorf("%s: got (%s,%v), want (%s,%v)", c.name, got.Status, final, c.status, c.final)
		}
	}
}

// A device without a radio has nothing to check, which is not a warning. A status that
// could not be read still is.
func TestPostFlashWiFiCheckNoRadio(t *testing.T) {
	t.Parallel()
	// A radio-less x86 device answers "Not found" to ubus, so that section is empty.
	for name, tc := range map[string]struct {
		radios []string
		want   bool
	}{
		"no radio":                 {[]string{"0", "0"}, true},
		"driver failed":            {[]string{"0", "1"}, false},
		"radio not yet configured": {[]string{"1", "0"}, false},
		"not read":                 {nil, false},
	} {
		if got := noRadios(tc.radios); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	m, err := parseFirmwareInventory("@@board\n{\"release\":{\"version\":\"25.12.7\"}}\n@@manager\napk\n@@wireless\n@@radios\n0\n0\n")
	if err != nil || !m.NoRadios {
		t.Fatalf("empty wireless status with no radio: %v %v", m.NoRadios, err)
	}
	if got := postFlashWiFiCheck(firmwareManifest{NoRadios: true}, firmwareManifest{}); got.Status != "ok" {
		t.Errorf("no radio: %+v", got)
	}
	if got := postFlashWiFiCheck(firmwareManifest{}, firmwareManifest{}); got.Status != "warning" {
		t.Errorf("unknown: %+v", got)
	}
}

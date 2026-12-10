package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeWifiAP answers the fixed commands of the Wi-Fi package job. The detached script is
// simulated: starting it sets the status file to swapOutcome, and a successful swap
// changes the installed packages.
type fakeWifiAP struct {
	mu       sync.Mutex
	manager  string
	calls    []string
	script   string
	uplink   string
	wireless string

	overlayFreeKB int64
	tmpFreeKB     int64
	tmpAfterKB    int64  // free /tmp once staged
	swapStatusNow string // status file contents seen by the probe
	wifiBefore    string
	wifiAfter     string

	driftNeedsLists, listsFresh           bool // apk simulation fails until the lists are refreshed
	failFeeds, failStageNew, failStageOld bool
	feedDiag                              string // output of the feed diagnostic when feeds fail
	oldFileVersion                        string // version of the downloaded old file; empty = installed version
	newKB, oldKB                          int

	started         bool   // the swap script was started
	neither         bool   // after a failed rollback no Wi-Fi package is installed at all
	swapOutcome     string // status the script ends with: ok, rolled-back, rollback-failed, stage-corrupt
	rollbackOutcome string // status after the explicit rollback command
	status          string
	swapped         bool
	rolledBack      bool
}

func newFakeWifiAP(manager string) *fakeWifiAP {
	return &fakeWifiAP{
		manager: manager, uplink: "default br-lan bridge\nmember lan1 wired\nmember phy0-ap0 wireless",
		wireless:      "wireless.default_radio0=wifi-iface\nwireless.default_radio0.mode='ap'",
		overlayFreeKB: 20000, tmpFreeKB: 50000, tmpAfterKB: 49000, newKB: 400, oldKB: 200,
		wifiBefore: "up=2 hostapd=2 bss=0", wifiAfter: "up=2 hostapd=2 bss=2", swapOutcome: "ok", rollbackOutcome: "rolled-back",
	}
}

func (f *fakeWifiAP) installed() string {
	oldPkg, newPkg := "wpad-basic-mbedtls\t2024.03.12-r1\t", "wpad-mbedtls\t2024.03.12-r1\t"
	flags := "-"
	if f.manager == "opkg" {
		flags = "user"
	}
	pkg := oldPkg + flags
	if f.swapped && !f.rolledBack {
		pkg = newPkg + flags
	}
	if f.neither && f.started {
		pkg = "hostapd-common\t1\t" + flags
	}
	return pkg + "\nlibc\t1.2.5-r4\t" + flags + "\ndropbear\t2024.85-r0\t" + flags
}

func (f *fakeWifiAP) files(old bool) string {
	ver := "2024.03.12-r1"
	if old && f.oldFileVersion != "" {
		ver = f.oldFileVersion
	}
	name, dir := "wpad-mbedtls", "new"
	if old {
		name, dir = "wpad-basic-mbedtls", "old"
	}
	_ = dir
	if f.manager == "opkg" {
		return name + "_" + ver + "_aarch64_cortex-a53.ipk"
	}
	return name + "_" + ver + ".apk"
}

func (f *fakeWifiAP) wifi() string {
	if f.swapped && !f.rolledBack {
		return f.wifiAfter
	}
	return f.wifiBefore
}

func (f *fakeWifiAP) handle(cmd string, stdin []byte) (string, uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ops, _ := wifiStageOperations(f.manager, "wpad-basic-mbedtls", "2024.03.12-r1", "wpad-mbedtls")
	switch cmd {
	case firmwareInventoryCommand:
		return "@@board\n{\"board_name\":\"ap\",\"model\":\"AP\",\"release\":{\"version\":\"24.10.0\",\"revision\":\"r1\",\"target\":\"mediatek/filogic\"}}\n" +
			"@@arch\naarch64_cortex-a53\n@@manager\n" + f.manager + "\n@@installed\n" + f.installed() + "\n@@world\n" +
			"@@df\nFilesystem 1K-blocks Used Available Use% Mounted on\noverlayfs:/overlay 100000 1000 " + itoa64(f.overlayFreeKB) + " 2% /overlay\n", 0
	case wifiProbeCommand:
		return "@@uplink\n" + f.uplink + "\n@@wireless\n" + f.wireless + "\n@@tmp\nFilesystem 1K-blocks Used Available Use% Mounted on\ntmpfs 60000 100 " + itoa64(f.tmpFreeKB) + " 1% /tmp\n@@wifi\n" + f.wifiBefore + "\n@@stage\nabsent\n@@swapstatus\n" + f.swapStatusNow + "\n", 0
	case wifiReadbackOperation.command:
		f.calls = append(f.calls, "readback")
		return f.wifi() + "\n", 0
	case wifiStatusOperation.command:
		return f.status, 0
	case wifiStagedListOperation.command:
		f.calls = append(f.calls, "list")
		return "@@new\n" + f.files(false) + "\n@@old\n" + f.files(true) + "\n@@size\n" + itoa64(int64(f.newKB)) + "\t" + wifiPkgDir + "/new\n" +
			itoa64(int64(f.oldKB)) + "\t" + wifiPkgDir + "/old\n@@tmp\nFilesystem 1K-blocks Used Available Use% Mounted on\ntmpfs 60000 100 " + itoa64(f.tmpAfterKB) + " 1% /tmp\n", 0
	case opWifiPkgCleanup.command:
		f.calls = append(f.calls, "cleanup")
	case opWifiPkgMkdir.command:
		f.calls = append(f.calls, "mkdir")
	case ops.Feeds.command:
		f.calls = append(f.calls, "feeds")
		f.listsFresh = true
		if f.failFeeds {
			return "", 1
		}
	case ops.StageNew.command:
		f.calls = append(f.calls, "stage-new")
		if f.failStageNew {
			return "", 1
		}
	case ops.StageOld.command:
		f.calls = append(f.calls, "stage-old")
		if f.failStageOld {
			return "", 1
		}
	case ops.StageOldFeed.command:
		// only reached when the exact build is gone: the feed's build is staged instead
		f.calls = append(f.calls, "stage-old-feed")
		f.oldFileVersion = "2025.08.26~ca266cc2-r9"
		f.failStageOld = false
	case wifiCacheCleanOperation(f.manager).command:
		f.calls = append(f.calls, "cache-clean")
	case wifiFeedDiagOperation.command:
		f.calls = append(f.calls, "feed-diag")
		return f.feedDiag, 0
	case opWifiPkgHash.command:
		f.calls = append(f.calls, "hash")
	case opWifiPkgWriteScript.command:
		f.calls = append(f.calls, "write-script")
		f.script = string(stdin)
	case opWifiPkgStart.command:
		f.calls = append(f.calls, "start-swap")
		f.started = true
		f.status = f.swapOutcome
		f.swapped = f.swapOutcome == "ok"
		f.rolledBack = f.swapOutcome == "rolled-back" || f.swapOutcome == "rollback-failed"
	case opWifiPkgRollback.command:
		f.calls = append(f.calls, "start-rollback")
		f.status = f.rollbackOutcome
		f.rolledBack = f.rollbackOutcome == "rolled-back"
	case "apk add --simulate wpad-mbedtls '!wpad-basic-mbedtls' </dev/null 2>/dev/null":
		f.calls = append(f.calls, "drift")
		if f.driftNeedsLists && !f.listsFresh {
			return "", 1
		}
		return "", 0
	default:
		f.calls = append(f.calls, "UNKNOWN: "+cmd)
		return "", 127
	}
	return "", 0
}

func itoa64(n int64) string { b, _ := json.Marshal(n); return string(b) }

func (f *fakeWifiAP) called(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == name {
			return true
		}
	}
	return false
}

func runFakeWifi(t *testing.T, f *fakeWifiAP, hooks wifiUpgradeHooks) wifiUpgradeResult {
	t.Helper()
	old := wifiSwapPoll
	wifiSwapPoll = 5 * time.Millisecond
	t.Cleanup(func() { wifiSwapPoll = old })
	dial := startFakeSSH(t, f.handle)
	open := func(context.Context) (*deviceSession, error) { return dial() }
	return runWifiPackageUpgrade(context.Background(), open, hooks)
}

func TestRunWifiPackageUpgrade(t *testing.T) {
	for _, manager := range []string{"opkg"} {
		manager := manager
		t.Run(manager+" success", func(t *testing.T) {
			f := newFakeWifiAP(manager)
			begun := false
			res := runFakeWifi(t, f, wifiUpgradeHooks{BeginSwap: func() (context.Context, bool) { begun = true; return context.Background(), true }})
			if res.Status != "done" || !begun || res.NewPackage != "wpad-mbedtls" || res.OldVersion != "2024.03.12-r1" {
				t.Fatalf("%+v", res)
			}
			want := []string{"cleanup", "mkdir", "feeds", "stage-new", "stage-old", "list", "hash", "write-script", "start-swap"}
			f.mu.Lock()
			got := f.calls[:len(want)]
			last := f.calls[len(f.calls)-1]
			f.mu.Unlock()
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Errorf("order = %v", got)
			}
			if last != "cleanup" {
				t.Errorf("staged files must be removed after success, last call %q", last)
			}
			if !strings.Contains(f.script, "wpad-basic-mbedtls") || !strings.Contains(f.script, "sha256sum -c") {
				t.Error("the generated template was not sent")
			}
			if res.StagedNewKB != 400 || res.StagedOldKB != 200 {
				t.Errorf("sizes %d/%d", res.StagedNewKB, res.StagedOldKB)
			}
		})
	}

	// Anything that fails before the swap leaves the device unchanged: no script is
	// written or started and the staging directory is removed again.
	for name, c := range map[string]struct {
		setup func(f *fakeWifiAP)
		check string
	}{
		"feeds unreachable":     {func(f *fakeWifiAP) { f.failFeeds = true }, "package lists"},
		"full package download": {func(f *fakeWifiAP) { f.failStageNew = true }, "full package download"},
		"old package download":  {func(f *fakeWifiAP) { f.failStageOld = true }, "old package download"},
		"not enough flash": {func(f *fakeWifiAP) {
			f.newKB, f.oldKB = 3000, 1000
			f.overlayFreeKB = wifiPackageFlashNeedKB(3000, 1000) - 1
		}, "flash space for the swap"},
		"not enough /tmp left": {func(f *fakeWifiAP) { f.tmpAfterKB = wifiPkgTmpMarginKB - 1 }, "temporary space"},
	} {
		t.Run("no change: "+name, func(t *testing.T) {
			f := newFakeWifiAP("opkg")
			c.setup(f)
			begun := false
			res := runFakeWifi(t, f, wifiUpgradeHooks{BeginSwap: func() (context.Context, bool) { begun = true; return context.Background(), true }})
			if res.Status != "failed" || begun {
				t.Fatalf("status=%s begun=%v: %+v", res.Status, begun, res)
			}
			if !strings.Contains(strings.ToLower(res.Detail), "not changed") {
				t.Errorf("detail must say nothing changed: %q", res.Detail)
			}
			for _, banned := range []string{"write-script", "start-swap", "start-rollback"} {
				if f.called(banned) {
					t.Errorf("%s must not run", banned)
				}
			}
			found := false
			for _, ch := range res.Checks {
				if ch.Status == "failed" && strings.Contains(ch.Name, c.check) {
					found = true
				}
			}
			if !found {
				t.Errorf("no failed check mentioning %q: %+v", c.check, res.Checks)
			}
			f.mu.Lock()
			last := f.calls[len(f.calls)-1]
			f.mu.Unlock()
			if last != "cleanup" {
				t.Errorf("staging must be cleaned up, last call %q", last)
			}
		})
	}
}

func TestRunWifiPackageUpgradeRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		setup func(f *fakeWifiAP)
		check string
	}{
		"wifi-only uplink":     {func(f *fakeWifiAP) { f.uplink = "default phy0-sta0 wireless" }, "wired uplink"},
		"mesh interface":       {func(f *fakeWifiAP) { f.wireless += "\nwireless.mesh0=wifi-iface\nwireless.mesh0.mode='mesh'" }, "wired uplink"},
		"low flash":            {func(f *fakeWifiAP) { f.overlayFreeKB = wifiPkgMinFlashKB - 1 }, "flash space"},
		"low /tmp before load": {func(f *fakeWifiAP) { f.tmpFreeKB = wifiPkgMinTmpKB - 1 }, "temporary space"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeWifiAP("opkg")
			c.setup(f)
			res := runFakeWifi(t, f, wifiUpgradeHooks{})
			if res.Status != "failed" || !strings.Contains(strings.ToLower(res.Detail), "not changed") {
				t.Fatalf("%+v", res)
			}
			for _, banned := range []string{"cleanup", "mkdir", "feeds", "stage-new", "write-script", "start-swap"} {
				if f.called(banned) {
					t.Errorf("a refused device must see no write: %s ran", banned)
				}
			}
			found := false
			for _, ch := range res.Checks {
				if ch.Status == "failed" && strings.Contains(ch.Name, c.check) && ch.Detail != "" {
					found = true
				}
			}
			if !found {
				t.Errorf("want a failed %q check with a reason: %+v", c.check, res.Checks)
			}
		})
	}

	t.Run("already full", func(t *testing.T) {
		f := newFakeWifiAP("opkg")
		f.swapped = true
		res := runFakeWifi(t, f, wifiUpgradeHooks{})
		if res.Status != "failed" || f.called("mkdir") {
			t.Fatalf("%+v", res)
		}
	})
}

func TestRunWifiPackageUpgradeRollbacks(t *testing.T) {
	t.Run("the script rolled back by itself", func(t *testing.T) {
		f := newFakeWifiAP("opkg")
		f.swapOutcome = "rolled-back"
		res := runFakeWifi(t, f, wifiUpgradeHooks{})
		if res.Status != "rolled_back" || f.called("start-rollback") || !f.called("cleanup") {
			t.Fatalf("%+v calls=%v", res, f.calls)
		}
	})
	t.Run("the script says ok but the independent read-back disagrees", func(t *testing.T) {
		f := newFakeWifiAP("opkg")
		f.wifiAfter = "up=2 hostapd=2 bss=0"
		res := runFakeWifi(t, f, wifiUpgradeHooks{})
		if res.Status != "rolled_back" || !f.called("start-rollback") {
			t.Fatalf("%+v calls=%v", res, f.calls)
		}
		if !strings.Contains(res.Detail, "read-back") {
			t.Errorf("detail = %q", res.Detail)
		}
	})
	t.Run("the explicit rollback clears the swap's status first", func(t *testing.T) {
		// Otherwise the poll could read the swap's "ok" before the rollback writes.
		if !strings.HasPrefix(opWifiPkgRollback.command, "rm -f "+wifiPkgDir+"/status && ") {
			t.Errorf("rollback command = %q", opWifiPkgRollback.command)
		}
	})
	t.Run("rollback fails and the staged files are kept", func(t *testing.T) {
		f := newFakeWifiAP("opkg")
		f.swapOutcome = "rollback-failed"
		f.neither = true
		res := runFakeWifi(t, f, wifiUpgradeHooks{})
		if res.Status != "failed" || !strings.Contains(res.Detail, "rollback both failed") {
			t.Fatalf("%+v", res)
		}
		f.mu.Lock()
		last := f.calls[len(f.calls)-1]
		f.mu.Unlock()
		if last == "cleanup" {
			t.Error("staged files are the only way back and must be kept")
		}
	})
	t.Run("a failed rollback that left the old package installed is reported as that", func(t *testing.T) {
		f := newFakeWifiAP("opkg")
		f.swapOutcome = "rollback-failed" // the old package is still there (f.swapped stays false)
		res := runFakeWifi(t, f, wifiUpgradeHooks{})
		if res.Status != "rolled_back" || strings.Contains(res.Detail, "both failed") {
			t.Fatalf("%+v", res)
		}
	})
	t.Run("corrupt staged files change nothing", func(t *testing.T) {
		f := newFakeWifiAP("opkg")
		f.swapOutcome = "stage-corrupt"
		res := runFakeWifi(t, f, wifiUpgradeHooks{})
		if res.Status != "failed" || !strings.Contains(strings.ToLower(res.Detail), "not changed") {
			t.Fatalf("%+v", res)
		}
	})
	t.Run("an unconfirmed outcome is reported, not guessed", func(t *testing.T) {
		old := wifiSwapStartGrace
		wifiSwapStartGrace = 30 * time.Millisecond
		defer func() { wifiSwapStartGrace = old }()
		f := newFakeWifiAP("opkg")
		f.swapOutcome = "" // the script never reports
		f.neither = true
		res := runFakeWifi(t, f, wifiUpgradeHooks{})
		if res.Status != "failed" || !strings.Contains(res.Detail, "could not be confirmed") || f.called("start-rollback") {
			t.Fatalf("%+v calls=%v", res, f.calls)
		}
	})
}

func TestRunWifiPackageUpgradeCancelledBeforeSwap(t *testing.T) {
	f := newFakeWifiAP("opkg")
	res := runFakeWifi(t, f, wifiUpgradeHooks{BeginSwap: func() (context.Context, bool) { return nil, false }})
	if res.Status != "cancelled" || f.called("start-swap") || !f.called("cleanup") {
		t.Fatalf("%+v calls=%v", res, f.calls)
	}
}

func TestWifiPackageUpgradeRequestAndCancel(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	deviceID, userID := seedDeviceAndUser(t, db)
	call := func(h http.HandlerFunc, role, method, path string, body any, vals map[string]string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		r.SetPathValue("id", deviceID)
		for k, v := range vals {
			r.SetPathValue(k, v)
		}
		r = r.WithContext(context.WithValue(r.Context(), userContextKey, authUser{ID: userID, Role: role}))
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	valid := wifiUpgradeRequest{ConfirmName: "test-router", ApplyNow: true, AcknowledgeWifiDrop: true}
	if got := call(a.startWifiPackageUpgrade, "operator", "POST", "/x", valid, nil).Code; got != http.StatusForbidden {
		t.Fatalf("operator status=%d", got)
	}
	if got := call(a.getWifiPackagePreview, "operator", "GET", "/x", nil, nil).Code; got != http.StatusForbidden {
		t.Fatalf("operator preview status=%d", got)
	}
	for name, mutate := range map[string]func(*wifiUpgradeRequest){
		"wrong name":   func(r *wifiUpgradeRequest) { r.ConfirmName = "other" },
		"no apply-now": func(r *wifiUpgradeRequest) { r.ApplyNow = false },
		"no wifi ack":  func(r *wifiUpgradeRequest) { r.AcknowledgeWifiDrop = false },
	} {
		bad := valid
		mutate(&bad)
		if got := call(a.startWifiPackageUpgrade, "admin", "POST", "/x", bad, nil).Code; got != http.StatusBadRequest {
			t.Errorf("%s: status=%d", name, got)
		}
	}
	w := call(a.startWifiPackageUpgrade, "admin", "POST", "/x", valid, nil)
	if w.Code != http.StatusAccepted {
		t.Fatalf("valid status=%d body=%s", w.Code, w.Body)
	}
	var job wifiPackageUpgrade
	if err := json.Unmarshal(w.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	// The unenrolled test device fails fast.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var status string
		_ = db.QueryRow(ctx, "SELECT status FROM wifi_package_upgrades WHERE id=$1", job.ID).Scan(&status)
		if status == "failed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job status=%q, want failed for unenrolled test device", status)
		}
		time.Sleep(50 * time.Millisecond)
	}
	var audited int
	var details string
	if err := db.QueryRow(ctx, "SELECT count(*), coalesce(max(details::text),'') FROM audit_events WHERE action='device.wifi_package_upgrade'").Scan(&audited, &details); err != nil || audited != 1 {
		t.Fatalf("audit count=%d err=%v", audited, err)
	}
	if strings.Contains(details, "opkg") || strings.Contains(details, "apk") {
		t.Errorf("audit details hold package output: %s", details)
	}

	// A running job blocks a second start and other package jobs; cancel only works
	// before the swap has started.
	var running int64
	if err := db.QueryRow(ctx, "INSERT INTO wifi_package_upgrades (device_id) VALUES ($1) RETURNING id", deviceID).Scan(&running); err != nil {
		t.Fatal(err)
	}
	if got := call(a.startWifiPackageUpgrade, "admin", "POST", "/x", valid, nil).Code; got != http.StatusConflict {
		t.Fatalf("second start status=%d, want conflict", got)
	}
	var busy bool
	if err := db.QueryRow(ctx, deviceBusyChecks[2].sql, deviceID).Scan(&busy); err != nil || !busy {
		t.Fatalf("other package jobs must see the running upgrade: %v %v", busy, err)
	}
	cancelCall := func(id int64) int {
		return call(a.cancelWifiPackageUpgrade, "admin", "POST", "/x", nil, map[string]string{"upgrade_id": itoa64(id)}).Code
	}
	if _, err := db.Exec(ctx, "UPDATE wifi_package_upgrades SET swap_started_at=NOW() WHERE id=$1", running); err != nil {
		t.Fatal(err)
	}
	if got := cancelCall(running); got != http.StatusConflict {
		t.Fatalf("cancel after the swap started status=%d, want conflict", got)
	}
	if _, err := db.Exec(ctx, "UPDATE wifi_package_upgrades SET swap_started_at=NULL WHERE id=$1", running); err != nil {
		t.Fatal(err)
	}
	if got := cancelCall(running); got != http.StatusAccepted {
		t.Fatalf("cancel before the swap status=%d", got)
	}
	var cancelled bool
	if err := db.QueryRow(ctx, "SELECT cancel_requested FROM wifi_package_upgrades WHERE id=$1", running).Scan(&cancelled); err != nil || !cancelled {
		t.Fatalf("cancel_requested=%v err=%v", cancelled, err)
	}
	if _, err := a.recoverWifiPackageUpgrades(ctx, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM wifi_package_upgrades WHERE status='running'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("running=%d err=%v", n, err)
	}
	if got := call(a.listWifiPackageUpgrades, "operator", "GET", "/x", nil, nil).Code; got != http.StatusOK {
		t.Fatalf("list status=%d", got)
	}
}

func TestWifiPackageUpgradeRefusesRouter(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	deviceID, userID := seedDeviceAndUser(t, db)
	if _, err := db.Exec(context.Background(), "UPDATE devices SET role='router' WHERE id=$1", deviceID); err != nil {
		t.Fatal(err)
	}
	do := func(h http.HandlerFunc, body any) int {
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, "/x", bytes.NewReader(raw))
		r.SetPathValue("id", deviceID)
		r = r.WithContext(context.WithValue(r.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
		w := httptest.NewRecorder()
		h(w, r)
		return w.Code
	}
	if got := do(a.startWifiPackageUpgrade, wifiUpgradeRequest{ConfirmName: "test-router", ApplyNow: true, AcknowledgeWifiDrop: true}); got != http.StatusUnprocessableEntity {
		t.Fatalf("start on a router status=%d", got)
	}
	if got := do(a.getWifiPackagePreview, nil); got != http.StatusUnprocessableEntity {
		t.Fatalf("preview on a router status=%d", got)
	}
	var n int
	if err := db.QueryRow(context.Background(), "SELECT count(*) FROM wifi_package_upgrades").Scan(&n); err != nil || n != 0 {
		t.Fatalf("a router must create no job: %d %v", n, err)
	}
}

func TestPreflightRefusesWhileEarlierSwapRuns(t *testing.T) {
	for _, st := range []string{"verifying", "swapping", "rolling-back"} {
		f := newFakeWifiAP("opkg")
		f.swapStatusNow = st
		res := runFakeWifi(t, f, wifiUpgradeHooks{})
		if res.Status != "failed" || f.called("cleanup") || f.called("mkdir") {
			t.Fatalf("%s: staging must not be touched: %+v calls=%v", st, res, f.calls)
		}
	}
}

func TestRestartRecoveryKeepsDeviceLockedUntilScriptEnds(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	deviceID, _ := seedDeviceAndUser(t, db)
	var swapped, staging int64
	if err := db.QueryRow(ctx, "INSERT INTO wifi_package_upgrades (device_id, swap_started_at) VALUES ($1, NOW()) RETURNING id", deviceID).Scan(&swapped); err != nil {
		t.Fatal(err)
	}
	// Only one running job per device, so test the pre-swap case separately.
	ids, err := a.recoverWifiPackageUpgrades(ctx, time.Now().Add(time.Second))
	if err != nil || len(ids) != 1 || ids[0] != swapped {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
	var status string
	var busy bool
	_ = db.QueryRow(ctx, "SELECT status FROM wifi_package_upgrades WHERE id=$1", swapped).Scan(&status)
	if err := db.QueryRow(ctx, deviceBusyChecks[2].sql, deviceID).Scan(&busy); err != nil || status != "running" || !busy {
		t.Fatalf("a swap in progress must keep the device locked: status=%s busy=%v err=%v", status, busy, err)
	}

	// The script is still swapping: the watcher waits, then records the final state.
	f := newFakeWifiAP("opkg")
	f.status = "swapping"
	old := wifiSwapPoll
	wifiSwapPoll = 5 * time.Millisecond
	defer func() { wifiSwapPoll = old }()
	dial := startFakeSSH(t, f.handle)
	open := func(context.Context) (*deviceSession, error) { return dial() }
	done := make(chan struct{})
	go func() { a.watchRecoveredWifiUpgrade(ctx, swapped, open); close(done) }()
	time.Sleep(100 * time.Millisecond)
	_ = db.QueryRow(ctx, "SELECT status FROM wifi_package_upgrades WHERE id=$1", swapped).Scan(&status)
	if status != "running" {
		t.Fatalf("still swapping, status=%s", status)
	}
	f.mu.Lock()
	f.status = "rolled-back"
	f.mu.Unlock()
	<-done
	_ = db.QueryRow(ctx, "SELECT status FROM wifi_package_upgrades WHERE id=$1", swapped).Scan(&status)
	if status != "rolled_back" || !f.called("cleanup") {
		t.Fatalf("status=%s calls=%v", status, f.calls)
	}

	// A failed rollback keeps the staged files and ends failed.
	if err := db.QueryRow(ctx, "INSERT INTO wifi_package_upgrades (device_id, swap_started_at) VALUES ($1, NOW()) RETURNING id", deviceID).Scan(&staging); err != nil {
		t.Fatal(err)
	}
	f2 := newFakeWifiAP("opkg")
	f2.status = "rollback-failed"
	dial2 := startFakeSSH(t, f2.handle)
	a.watchRecoveredWifiUpgrade(ctx, staging, func(context.Context) (*deviceSession, error) { return dial2() })
	_ = db.QueryRow(ctx, "SELECT status FROM wifi_package_upgrades WHERE id=$1", staging).Scan(&status)
	if status != "failed" || f2.called("cleanup") {
		t.Fatalf("status=%s calls=%v", status, f2.calls)
	}

	// Past the maximum runtime with no answer: failed with a pointer to the AP.
	var late int64
	if err := db.QueryRow(ctx, "INSERT INTO wifi_package_upgrades (device_id, swap_started_at) VALUES ($1, NOW() - interval '2 hours') RETURNING id", deviceID).Scan(&late); err != nil {
		t.Fatal(err)
	}
	f3 := newFakeWifiAP("opkg")
	f3.status = "swapping"
	dial3 := startFakeSSH(t, f3.handle)
	a.watchRecoveredWifiUpgrade(ctx, late, func(context.Context) (*deviceSession, error) { return dial3() })
	var detail string
	_ = db.QueryRow(ctx, "SELECT status, detail FROM wifi_package_upgrades WHERE id=$1", late).Scan(&status, &detail)
	if status != "failed" || !strings.Contains(detail, "Check the AP") {
		t.Fatalf("status=%s detail=%s", status, detail)
	}

	// A job that never started its swap fails at once.
	var pre int64
	if err := db.QueryRow(ctx, "INSERT INTO wifi_package_upgrades (device_id) VALUES ($1) RETURNING id", deviceID).Scan(&pre); err != nil {
		t.Fatal(err)
	}
	if ids, err := a.recoverWifiPackageUpgrades(ctx, time.Now().Add(time.Second)); err != nil || len(ids) != 0 {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
	_ = db.QueryRow(ctx, "SELECT status FROM wifi_package_upgrades WHERE id=$1", pre).Scan(&status)
	if status != "failed" {
		t.Fatalf("pre-swap job status=%s", status)
	}
}

func TestWifiExtraAckProblem(t *testing.T) {
	extra := []wifiPackageChange{{Name: "libucode"}}
	if wifiExtraAckProblem(extra, false) == "" {
		t.Fatal("unacknowledged drift must be refused")
	}
	if wifiExtraAckProblem(extra, true) != "" || wifiExtraAckProblem(nil, false) != "" {
		t.Fatal("acknowledged drift or no drift must pass")
	}
}

// A fresh device has every radio switched off, so Wi-Fi is down by config. The swap must still
// run (nothing to lose), and the read-back must not demand hostapd afterwards.
func TestRunWifiPackageUpgradeFreshDeviceWifiOff(t *testing.T) {
	f := newFakeWifiAP("opkg")
	f.wireless = "wireless.radio0=wifi-device\nwireless.radio0.disabled='1'\nwireless.default_radio0=wifi-iface\nwireless.default_radio0.device='radio0'\nwireless.default_radio0.mode='ap'"
	f.wifiBefore, f.wifiAfter = "up=0 hostapd=0 bss=0", "up=0 hostapd=0 bss=0"
	res := runFakeWifi(t, f, wifiUpgradeHooks{BeginSwap: func() (context.Context, bool) { return context.Background(), true }})
	if res.Status != "done" {
		t.Fatalf("%+v", res)
	}
	if !strings.Contains(f.script, "WIFI_OFF=1 #") {
		t.Error("script must know Wi-Fi was off")
	}
}

// Wi-Fi configured on but not running (factory-reset radios, a crashed hostapd) cannot be cut off
// by a swap either: the card must offer the install instead of staying blank.
func TestRunWifiPackageUpgradeWifiNotRunning(t *testing.T) {
	f := newFakeWifiAP("opkg")
	f.wifiBefore, f.wifiAfter = "up=0 hostapd=0 bss=0", "up=0 hostapd=0 bss=0"
	res := runFakeWifi(t, f, wifiUpgradeHooks{BeginSwap: func() (context.Context, bool) { return context.Background(), true }})
	if res.Status != "done" || !strings.Contains(f.script, "WIFI_OFF=1 #") {
		t.Fatalf("%+v", res)
	}
}

// Radios that report "up" while no access point interface exists (nothing is serving clients) are
// still safe to swap under: the factory-reset AX23 looked like this.
func TestRunWifiPackageUpgradeRadioUpNoAccessPoint(t *testing.T) {
	f := newFakeWifiAP("opkg")
	f.wifiBefore, f.wifiAfter = "up=2 hostapd=0 bss=0", "up=2 hostapd=0 bss=0"
	res := runFakeWifi(t, f, wifiUpgradeHooks{BeginSwap: func() (context.Context, bool) { return context.Background(), true }})
	if res.Status != "done" {
		t.Fatalf("%+v", res)
	}
}

// The on-device settle step must not wait for access point interfaces that never existed: radios
// up with no wifi-iface (a reset device, or a wizard that stopped half way) gave a false
// "rollback failed" after six minutes. Run the real function under sh with a stubbed read-back.
func TestSwapScriptSettleIgnoresMissingAccessPoints(t *testing.T) {
	script, ok := wifiSwapScript(wifiPkgDir, "opkg", "wpad-basic-mbedtls", "wpad-mbedtls")
	if !ok {
		t.Fatal("no script")
	}
	i := strings.Index(script, "settle() {")
	j := strings.Index(script[i:], "\n}\n")
	if i < 0 || j < 0 {
		t.Fatal("settle not found")
	}
	fn := script[i : i+j+3]
	run := func(base, now string) error {
		prog := "rb() { " + now + "; }\nsleep() { :; }\n" + base + "\n" + fn + "\nsettle 1\n"
		return exec.Command("sh", "-c", prog).Run()
	}
	// radios up, no access point interface at start: nothing to wait for, even with WIFI_OFF=0.
	if err := run("WIFI_OFF=0; BASE_UP=2; BASE_H=0", "UP=2; H=0; B=0"); err != nil {
		t.Errorf("settle must pass with no access points at start: %v", err)
	}
	// access points existed and are gone: still a failure.
	if err := run("WIFI_OFF=0; BASE_UP=2; BASE_H=2", "UP=0; H=0; B=0"); err == nil {
		t.Error("settle must fail when the access points did not come back")
	}
}

func TestWifiOldStillInstalled(t *testing.T) {
	f := newFakeWifiAP("opkg")
	dial := startFakeSSH(t, f.handle)
	open := func(context.Context) (*deviceSession, error) { return dial() }
	pf := wifiPreflight{Variant: wifiVariant{Current: "wpad-basic-mbedtls", Target: "wpad-mbedtls"}}
	if !wifiOldStillInstalled(context.Background(), open, pf, nil) {
		t.Error("the old package is installed and the new one is not")
	}
	f.mu.Lock()
	f.swapped = true
	f.mu.Unlock()
	if wifiOldStillInstalled(context.Background(), open, pf, nil) {
		t.Error("after a swap the new package is installed")
	}
}

func TestWifiJobCleansPackageCaches(t *testing.T) {
	for _, mgr := range []string{"opkg"} {
		f := newFakeWifiAP(mgr)
		res := runFakeWifi(t, f, wifiUpgradeHooks{BeginSwap: func() (context.Context, bool) { return context.Background(), true }})
		if res.Status != "done" || !f.called("cache-clean") {
			t.Fatalf("%s: %+v calls=%v", mgr, res, f.calls)
		}
		found := false
		for _, c := range res.Checks {
			found = found || c.Name == "flash used by the swap"
		}
		if !found {
			t.Errorf("%s: the flash used by the swap must be reported", mgr)
		}
	}
	if !strings.Contains(wifiCacheCleanOperation("apk").command, "/var/cache/apk") {
		t.Error("apk cache not cleaned")
	}
}

func TestIsFullWpadName(t *testing.T) {
	for name, want := range map[string]bool{
		"wpad-basic-mbedtls": false, "wpad-basic-wolfssl": false, "wpad-mini": false,
		"wpad-mbedtls": true, "wpad-openssl": true, "wpad-mesh-openssl": true, "hostapd-common": false,
	} {
		if got := isFullWpadName(name); got != want {
			t.Errorf("%s: got %v want %v", name, got, want)
		}
	}
}

func TestWifiOffByConfig(t *testing.T) {
	cases := map[string]struct {
		cfg  string
		want bool
	}{
		"empty":          {"", true},
		"radio disabled": {"wireless.r0=wifi-device\nwireless.r0.disabled='1'\nwireless.i0=wifi-iface\nwireless.i0.device='r0'", true},
		"iface disabled": {"wireless.r0=wifi-device\nwireless.i0=wifi-iface\nwireless.i0.device='r0'\nwireless.i0.disabled='1'", true},
		"radio on":       {"wireless.r0=wifi-device\nwireless.i0=wifi-iface\nwireless.i0.device='r0'", false},
		"one of two on":  {"wireless.r0=wifi-device\nwireless.r0.disabled='1'\nwireless.r1=wifi-device\nwireless.i0=wifi-iface\nwireless.i0.device='r0'\nwireless.i1=wifi-iface\nwireless.i1.device='r1'", false},
	}
	for name, c := range cases {
		if got := wifiOffByConfig(strings.Split(c.cfg, "\n")); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
	if !wifiReadbackGood(wifiReadback{OK: true}, wifiReadback{OK: true, Off: true}, true) {
		t.Error("off baseline must accept any good read")
	}
	if wifiReadbackGood(wifiReadback{OK: true}, wifiReadback{OK: true}, true) {
		t.Error("on baseline still needs hostapd")
	}
}

// A fresh device has no apk package lists: the dependency simulation fails until `apk update`.
func TestWifiPreflightRefreshesListsOnFreshApk(t *testing.T) {
	f := newFakeWifiAP("apk")
	f.driftNeedsLists = true
	res := runFakeWifi(t, f, wifiUpgradeHooks{})
	ok := false
	for _, ch := range res.Checks {
		if ch.Name == "package dependency simulation" && ch.Status == "ok" {
			ok = true
		}
	}
	if !ok || !f.called("feeds") {
		t.Fatalf("simulation must pass after a list refresh: %+v", res.Checks)
	}
}

// The preview must stay read-only: no apk update, and a missing list is a warning, not a write.
func TestWifiPreviewDoesNotRefreshLists(t *testing.T) {
	f := newFakeWifiAP("apk")
	f.driftNeedsLists = true
	dial := startFakeSSH(t, f.handle)
	session, err := dial()
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	pf, msg := wifiPackagePreflight(session, "", false)
	if msg != "" || f.called("feeds") {
		t.Fatalf("preview wrote: %q %v", msg, f.calls)
	}
	for _, ch := range pf.Preview.Checks {
		if ch.Name == "package dependency simulation" && ch.Status != "warning" {
			t.Errorf("want warning, got %+v", ch)
		}
	}
}

// A failed feed refresh is explained by what the device itself shows, never guessed.
func TestWifiUpgradeFeedFailureNamesTheCause(t *testing.T) {
	mk := func(route, dns, fetch string) string {
		return "@@clock\n2026\n@@route\n" + route + "\n@@url\nhttps://downloads.openwrt.org/releases/24.10.0/packages/x/base/Packages.gz\n@@dns\n" + dns + "\n@@fetch\n" + fetch + "\n"
	}
	for name, c := range map[string]struct{ diag, want string }{
		"no internet": {mk("no", "fail", "dns"), "no internet connection"},
		"dns":         {mk("yes", "fail", "dns"), "DNS fails"},
		"wrong feed":  {mk("yes", "ok", "404"), "wrong or retired path"},
		"unclear":     {"", "no single cause was found"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeWifiAP("apk")
			f.failFeeds, f.feedDiag = true, c.diag
			res := runFakeWifi(t, f, wifiUpgradeHooks{})
			if res.Status != "failed" || !strings.HasPrefix(res.Detail, "Not changed. ") || !strings.Contains(res.Detail, c.want) || !f.called("feed-diag") {
				t.Fatalf("status=%s detail=%q", res.Status, res.Detail)
			}
			if f.called("stage-new") || f.called("start-swap") {
				t.Fatal("nothing may be downloaded or swapped after the feeds failed")
			}
		})
	}
}

// The preview is read by the page as arrays: none of them may encode as JSON null.
func TestWifiPreviewListsAreNeverNull(t *testing.T) {
	for _, mgr := range []string{"opkg", "apk"} {
		f := newFakeWifiAP(mgr)
		session, err := startFakeSSH(t, f.handle)()
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		pf, msg := wifiPackagePreflight(session, "", false)
		if msg != "" {
			t.Fatalf("%s: %s", mgr, msg)
		}
		b, _ := json.Marshal(pf.Preview)
		if strings.Contains(string(b), "null") {
			t.Errorf("%s: preview has a null: %s", mgr, b)
		}
	}
}

// The exact installed build left the feed: the feed's build of the same package is the rollback,
// the swap goes ahead and the check says so plainly.
func TestRunWifiPackageUpgradeFeedBuildRollback(t *testing.T) {
	f := newFakeWifiAP("opkg")
	f.oldFileVersion = "2025.01.01-r1"
	res := runFakeWifi(t, f, wifiUpgradeHooks{})
	if res.Status != "done" {
		t.Fatalf("status=%s: %+v", res.Status, res)
	}
	found := false
	for _, c := range res.Checks {
		if c.Name == "old package download" && c.Status == "warning" && strings.Contains(c.Detail, "left the package feed") {
			found = true
		}
	}
	if !found {
		t.Errorf("missing feed-build rollback note: %+v", res.Checks)
	}
}

// apk, installed r7 gone from the feed (r9 there): the exact fetch fails its file check, the feed
// build is staged, the swap goes ahead.
func TestRunWifiPackageUpgradeApkFeedFallback(t *testing.T) {
	f := newFakeWifiAP("apk")
	f.failStageOld = true
	res := runFakeWifi(t, f, wifiUpgradeHooks{})
	if res.Status != "done" || !f.called("stage-old-feed") {
		t.Fatalf("status=%s calls=%v: %+v", res.Status, f.calls, res)
	}
}

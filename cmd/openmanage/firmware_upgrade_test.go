package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestMemoryShortfallNamesFreeAndNeeded(t *testing.T) {
	t.Parallel()
	msg := memoryShortfall(24*1<<20, 9*1<<20)
	for _, want := range []string{"24.0 MB free", "25.0 MB", "9.0 MB image", "16.0 MB safety margin", "Reboot"} {
		if !strings.Contains(msg, want) {
			t.Errorf("memoryShortfall lacks %q: %s", want, msg)
		}
	}
}

func TestUpgradePathProblem(t *testing.T) {
	branches := []string{"23.05", "24.10", "25.12"}
	for name, tc := range map[string]struct {
		from, to string
		problem  bool
	}{
		"same release reinstall": {"24.10.4", "24.10.4", false},
		"same family newer":      {"24.10.0", "24.10.4", false},
		"next family":            {"24.10.4", "25.12.2", false},
		"skips a family":         {"23.05.5", "25.12.2", true},
		"downgrade":              {"25.12.2", "24.10.4", false},
		"downgrade in family":    {"24.10.4", "24.10.0", false},
		"downgrade two families": {"25.12.2", "23.05.5", false},
		"snapshot target":        {"24.10.4", "SNAPSHOT", true},
		"branch snapshot target": {"24.10.4", "25.12-SNAPSHOT", true},
		"snapshot device":        {"SNAPSHOT", "25.12.2", true},
		"device family unlisted": {"22.03.7", "23.05.5", true},
		"garbage":                {"x", "25.12.2", true},
	} {
		if got := upgradePathProblem(tc.from, tc.to, branches, true); (got != "") != tc.problem {
			t.Errorf("%s: problem = %q, want problem=%v", name, got, tc.problem)
		}
	}
}

func TestUpgradePathProblemRolloutRefusesDowngrade(t *testing.T) {
	if upgradePathProblem("25.12.2", "24.10.4", []string{"24.10", "25.12"}, false) == "" {
		t.Error("a rollout must refuse a downgrade")
	}
}

func TestPickSysupgradeImage(t *testing.T) {
	h := strings.Repeat("a", 64)
	good := asuImage{Name: "x-squashfs-sysupgrade.bin", Type: "sysupgrade", Filesystem: "squashfs", SHA256: h}
	for name, tc := range map[string]struct {
		in   []asuImage
		want string
		fail bool
	}{
		"single": {[]asuImage{{Name: "f.itb", Type: "factory", SHA256: h}, good}, good.Name, false},
		"prefers squashfs": {[]asuImage{
			{Name: "x-ext4-sysupgrade.img.gz", Type: "sysupgrade", Filesystem: "ext4", SHA256: h}, good}, good.Name, false},
		"two ext4":      {[]asuImage{{Name: "a.img", Type: "sysupgrade", Filesystem: "ext4", SHA256: h}, {Name: "b.img", Type: "sysupgrade", Filesystem: "btrfs", SHA256: h}}, "", true},
		"no hash":       {[]asuImage{{Name: "a.bin", Type: "sysupgrade", Filesystem: "squashfs"}}, "", true},
		"bad name":      {[]asuImage{{Name: "../a.bin", Type: "sysupgrade", Filesystem: "squashfs", SHA256: h}}, "", true},
		"no sysupgrade": {[]asuImage{{Name: "a.bin", Type: "factory", SHA256: h}}, "", true},
	} {
		got, err := pickSysupgradeImage(tc.in, "ramips/mt7621", "bios", "")
		if (err != nil) != tc.fail || got.Name != tc.want {
			t.Errorf("%s: got %q, %v", name, got.Name, err)
		}
	}
}

func TestUpgradeOperationsAreFixedWriteOperations(t *testing.T) {
	for _, op := range upgradeOperations {
		if op.Class != operationWrite || op.allows("readonly") || !op.allows("operator") || !op.allows("admin") {
			t.Errorf("%s must be a write operation for admins and operators", op.Name)
		}
		if strings.Contains(op.command, "sysupgrade ") && !strings.Contains(op.command, " -T ") {
			t.Errorf("%s must only test the image, never flash it: %s", op.Name, op.command)
		}
	}
	if !strings.Contains(opUpgradeUpload.command, "mkdir -m 700") {
		t.Error("the staging directory must be created fresh with mode 700")
	}
}

// fakeBuildServer answers ASU's build API: a POST that queues, GETs that stay pending
// until pendingPolls have passed, then a finished build with one image.
func fakeBuildServer(t *testing.T, image []byte, pendingPolls int32, imageHash string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var polls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/build":
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":202,"detail":"queued","request_hash":"abcdef0123456789","queue_position":2}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/build/abcdef0123456789":
			if polls.Add(1) <= pendingPolls {
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{"status":202,"detail":"started","request_hash":"abcdef0123456789"}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":200,"detail":"done","bin_dir":"abcdef0123456789","images":[{"name":"img-sysupgrade.bin","type":"sysupgrade","filesystem":"squashfs","sha256":"` + imageHash + `"}],"manifest":{"luci":"1","busybox":"2"}}`))
		case r.URL.Path == "/store/abcdef0123456789/img-sysupgrade.bin":
			_, _ = w.Write(image)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	old, oldImages, oldPoll := buildServer, imageClient, upgradeBuildPoll
	buildServer = newBuildServerClient()
	buildServer.http.Transport = srv.Client().Transport
	imageClient = &http.Client{Transport: srv.Client().Transport, CheckRedirect: refuseCrossHostRedirect}
	upgradeBuildPoll = time.Millisecond
	t.Cleanup(func() { buildServer, imageClient, upgradeBuildPoll = old, oldImages, oldPoll })
	return srv, &polls
}

func TestBuildAndDownloadAgainstFakeBuildServer(t *testing.T) {
	image := []byte("firmware image bytes")
	sum := sha256.Sum256(image)
	srv, polls := fakeBuildServer(t, image, 2, hex.EncodeToString(sum[:]))
	var steps []string
	res, err := buildFirmwareImage(context.Background(), srv.URL, firmwarePlan{Version: "25.12.2", Target: "x86/64", Profile: "generic", Packages: []string{"luci"}},
		func(s string) { steps = append(steps, s) })
	if err != nil {
		t.Fatal(err)
	}
	if polls.Load() != 3 || len(steps) != 3 || !strings.Contains(steps[0], "position 2") {
		t.Fatalf("polls=%d steps=%v", polls.Load(), steps)
	}
	if res.Manifest["luci"] != "1" || len(res.Manifest) != 2 {
		t.Fatalf("manifest = %v", res.Manifest)
	}
	img, err := pickSysupgradeImage(res.Images, "ramips/mt7621", "bios", "squashfs")
	if err != nil {
		t.Fatal(err)
	}
	got, err := downloadFirmwareImage(context.Background(), srv.URL, res.BinDir, img.Name)
	if err != nil || string(got) != string(image) {
		t.Fatalf("download = %q, %v", got, err)
	}
	if _, err := downloadFirmwareImage(context.Background(), srv.URL, "../x", img.Name); err == nil {
		t.Fatal("an unusable build directory must be refused")
	}
	if _, err := downloadFirmwareImage(context.Background(), srv.URL, res.BinDir, "missing.bin"); err == nil {
		t.Fatal("a missing image must fail")
	}
}

func TestBuildFirmwareImageSurfacesRefusalAndTimeout(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"detail":"Unsupported profile"}`))
	}))
	defer srv.Close()
	old := buildServer
	buildServer = newBuildServerClient()
	buildServer.http.Transport = srv.Client().Transport
	defer func() { buildServer = old }()
	_, err := buildFirmwareImage(context.Background(), srv.URL, firmwarePlan{}, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "Unsupported profile") {
		t.Fatalf("err = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := buildFirmwareImage(ctx, srv.URL, firmwarePlan{}, func(string) {}); err == nil {
		t.Fatal("a cancelled context must stop the build wait")
	}
}

// A full queue (529), a lost job (404) and a dropped connection are all waited out.
func TestBuildFirmwareImageWaitsForABusyServer(t *testing.T) {
	var posts, gets atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if posts.Add(1) <= 2 {
				w.WriteHeader(529)
				_, _ = w.Write([]byte(`{"detail":"server overload, queue contains too many build requests: 201"}`))
				return
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"request_hash":"abcdef0123456789","queue_position":199}`))
			return
		}
		switch gets.Add(1) {
		case 1:
			panic(http.ErrAbortHandler)
		case 2:
			w.WriteHeader(http.StatusNotFound)
		default:
			_, _ = w.Write([]byte(`{"bin_dir":"abcdef0123456789"}`))
		}
	}))
	defer srv.Close()
	old, oldPoll, oldWait, oldMax := buildServer, upgradeBuildPoll, upgradeBusyWait, upgradeBusyWaitMax
	buildServer = newBuildServerClient()
	buildServer.http.Transport = srv.Client().Transport
	upgradeBuildPoll, upgradeBusyWait, upgradeBusyWaitMax = time.Millisecond, time.Millisecond, 2*time.Millisecond
	defer func() {
		buildServer, upgradeBuildPoll, upgradeBusyWait, upgradeBusyWaitMax = old, oldPoll, oldWait, oldMax
	}()

	var steps []string
	res, err := buildFirmwareImage(context.Background(), srv.URL, firmwarePlan{}, func(s string) { steps = append(steps, s) })
	if err != nil || res.BinDir != "abcdef0123456789" {
		t.Fatalf("res = %+v, err = %v, steps = %v", res, err, steps)
	}
	all := strings.Join(steps, "\n")
	if !strings.Contains(all, "build server busy") || !strings.Contains(all, "position 199") {
		t.Fatalf("steps = %v", steps)
	}
	for _, s := range steps {
		if !strings.HasPrefix(s, upgradeBuildStep) {
			t.Fatalf("a restart would not resume from step %q", s)
		}
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for in, want := range map[string]time.Duration{
		"": 0, "90": 90 * time.Second, "-5": 0, "9999999999999": upgradeRetryAfterLimit,
		now.Add(time.Minute).Format(http.TimeFormat): time.Minute, "junk": 0,
	} {
		if got := parseRetryAfter(in, now); got != want {
			t.Errorf("parseRetryAfter(%q) = %s, want %s", in, got, want)
		}
	}
}

// A job still waiting for its image is taken up again after a restart.
func TestRecoverResumesAJobWaitingForTheBuild(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	deviceID, userID := seedDeviceAndUser(t, db)
	var id int64
	if err := db.QueryRow(ctx, `INSERT INTO firmware_upgrades(device_id,version,status,step,created_by)
		VALUES($1,'25.12.2','preparing','build queued (position 9)',$2) RETURNING id`, deviceID, userID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := a.recoverFirmwareUpgrades(ctx, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	// The resumed job runs on; with no reachable device it stops with its own reason,
	// never with the "server restarted" one.
	var detail string
	for range 200 {
		_ = db.QueryRow(ctx, `SELECT detail FROM firmware_upgrades WHERE id=$1`, id).Scan(&detail)
		if detail != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.HasPrefix(detail, "could not read the device") {
		t.Fatalf("detail = %q", detail)
	}
}

func TestDownloadFirmwareImageEnforcesLimit(t *testing.T) {
	big := make([]byte, upgradeImageLimit+1)
	srv, _ := fakeBuildServer(t, big, 0, strings.Repeat("0", 64))
	if _, err := downloadFirmwareImage(context.Background(), srv.URL, "abcdef0123456789", "img-sysupgrade.bin"); err == nil || !strings.Contains(err.Error(), "64 MiB") {
		t.Fatalf("err = %v", err)
	}
}

func TestStartFirmwareUpgradeRoles(t *testing.T) {
	dev := "550e8400-e29b-41d4-a716-446655440000"
	for _, role := range []string{"readonly", ""} {
		req := httptest.NewRequest(http.MethodPost, "/api/devices/"+dev+"/firmware-upgrades", strings.NewReader(`{"version":"25.12.2"}`))
		req.SetPathValue("id", dev)
		if role != "" {
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
		}
		rec := httptest.NewRecorder()
		(&app{}).startFirmwareUpgrade(rec, req)
		want := http.StatusForbidden
		if role == "" {
			want = http.StatusUnauthorized
		}
		if rec.Code != want {
			t.Fatalf("role %q: status = %d, want %d", role, rec.Code, want)
		}
	}
}

func TestFirmwareUpgradeJobsInDatabase(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	deviceID, userID := seedDeviceAndUser(t, db)

	var backupID string
	if err := db.QueryRow(ctx, `INSERT INTO device_backups(id,device_id,digest,size_bytes,file_count,board_name,target,release,hardware_id,hostkey_fingerprint,key_version,ciphertext)
		VALUES(gen_random_uuid(),$1,'d',1,1,'b','t','24.10.4','','fp',1,'\x00') RETURNING id::text`, deviceID).Scan(&backupID); err != nil {
		t.Fatal(err)
	}
	insert := func(status string) (int64, error) {
		var id int64
		err := db.QueryRow(ctx, `INSERT INTO firmware_upgrades(device_id,version,status,created_by) VALUES($1,'25.12.2',$2,$3) RETURNING id`,
			deviceID, status, userID).Scan(&id)
		return id, err
	}

	id, err := insert("preparing")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := insert("ready"); err == nil {
		t.Fatal("a second open job on the same device must be refused")
	} else if pg, ok := err.(*pgconn.PgError); !ok || pg.Code != "23505" {
		t.Fatalf("err = %v", err)
	}
	var open bool
	if err := db.QueryRow(ctx, deviceBusyChecks[1].sql, deviceID).Scan(&open); err != nil || !open {
		t.Fatalf("open = %v, %v", open, err)
	}

	// The job pinned the backup; stopping it unpins and audits in one step, once.
	if _, err := db.Exec(ctx, `UPDATE device_backups SET pinned=TRUE WHERE id=$1`, backupID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE firmware_upgrades SET backup_id=$2, backup_pinned_by_job=TRUE WHERE id=$1`, id, backupID); err != nil {
		t.Fatal(err)
	}
	if stopped, dev := a.markUpgradeStopped(ctx, id, "ready", "x", ""); stopped || dev != "" {
		t.Fatal("a job in another status must not be stopped")
	}
	if stopped, dev := a.markUpgradeStopped(ctx, id, "preparing", "cancelled", userID); !stopped || dev != deviceID {
		t.Fatalf("stopped = %v, device = %q", stopped, dev)
	}
	if stopped, _ := a.markUpgradeStopped(ctx, id, "preparing", "cancelled", userID); stopped {
		t.Fatal("a job can only be stopped once")
	}
	var pinned bool
	var status string
	var audits int
	_ = db.QueryRow(ctx, `SELECT pinned FROM device_backups WHERE id=$1`, backupID).Scan(&pinned)
	_ = db.QueryRow(ctx, `SELECT status FROM firmware_upgrades WHERE id=$1`, id).Scan(&status)
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_events WHERE action='device.firmware_upgrade_stopped'`).Scan(&audits)
	if pinned || status != "stopped" || audits != 1 {
		t.Fatalf("pinned=%v status=%q audits=%d", pinned, status, audits)
	}

	// A backup that was already pinned before the job is left pinned.
	id, err = insert("ready")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(ctx, `UPDATE device_backups SET pinned=TRUE WHERE id=$1`, backupID)
	_, _ = db.Exec(ctx, `UPDATE firmware_upgrades SET backup_id=$2, backup_pinned_by_job=FALSE WHERE id=$1`, id, backupID)
	if stopped, _ := a.markUpgradeStopped(ctx, id, "ready", "expired", ""); !stopped {
		t.Fatal("ready job must stop")
	}
	_ = db.QueryRow(ctx, `SELECT pinned FROM device_backups WHERE id=$1`, backupID).Scan(&pinned)
	if !pinned {
		t.Fatal("a backup pinned by someone else must stay pinned")
	}
	if err := db.QueryRow(ctx, deviceBusyChecks[1].sql, deviceID).Scan(&open); err != nil || open {
		t.Fatalf("after stopping, open = %v, %v", open, err)
	}
}

func TestDeviceClaimsAreSerialisedByTheDeviceLock(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	deviceID, _ := seedDeviceAndUser(t, db)
	first, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Rollback(ctx)
	if _, err := first.Exec(ctx, lockDeviceSQL, deviceID); err != nil {
		t.Fatal(err)
	}
	second, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Rollback(ctx)
	short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if _, err := second.Exec(short, lockDeviceSQL, deviceID); err == nil {
		t.Fatal("a second claim must wait while the first holds the device lock")
	}
}

func TestRecoverFirmwareUpgradesOnlyEndsJobsFromBeforeStartup(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	deviceID, userID := seedDeviceAndUser(t, db)
	var id int64
	if err := db.QueryRow(ctx, `INSERT INTO firmware_upgrades(device_id,version,status,created_by) VALUES($1,'25.12.2','preparing',$2) RETURNING id`,
		deviceID, userID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := a.recoverFirmwareUpgrades(ctx, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	var status string
	_ = db.QueryRow(ctx, `SELECT status FROM firmware_upgrades WHERE id=$1`, id).Scan(&status)
	if status != "preparing" {
		t.Fatalf("a job started after startup must not be touched, status = %q", status)
	}
	if err := a.recoverFirmwareUpgrades(ctx, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	_ = db.QueryRow(ctx, `SELECT status FROM firmware_upgrades WHERE id=$1`, id).Scan(&status)
	if status != "stopped" {
		t.Fatalf("a job from before startup must be ended, status = %q", status)
	}
}

func TestPickSysupgradeImageByBootAndFilesystem(t *testing.T) {
	t.Parallel()
	h := strings.Repeat("a", 64)
	img := func(name, typ, fs string) asuImage { return asuImage{Name: name, Type: typ, Filesystem: fs, SHA256: h} }
	x86 := []asuImage{
		img("x-squashfs-combined.img.gz", "combined", "squashfs"),
		img("x-squashfs-combined-efi.img.gz", "combined-efi", "squashfs"),
		img("x-squashfs-combined-efi.vmdk", "combined-efi", "squashfs"),
		img("x-ext4-combined-efi.img.gz", "combined-efi", "ext4"),
		img("x-squashfs-rootfs.img.gz", "rootfs", "squashfs"),
	}
	sunxi := []asuImage{img("s-squashfs-sdcard.img.gz", "sdcard", "squashfs"), img("s-ext4-sdcard.img.gz", "sdcard", "ext4")}
	for name, tc := range map[string]struct {
		images               []asuImage
		target, boot, rootfs string
		want                 string
	}{
		"x86 bios":           {x86, "x86/64", "bios", "squashfs", "x-squashfs-combined.img.gz"},
		"x86 efi":            {x86, "x86/64", "efi", "squashfs", "x-squashfs-combined-efi.img.gz"},
		"x86 efi ext4":       {x86, "x86/64", "efi", "ext4", "x-ext4-combined-efi.img.gz"},
		"x86 boot unknown":   {x86, "x86/64", "", "squashfs", ""},
		"x86 rootfs unknown": {x86, "x86/64", "efi", "", ""},
		"armsr bios":         {x86[1:2], "armsr/armv8", "bios", "squashfs", ""},
		"sdcard":             {sunxi, "sunxi/cortexa7", "bios", "squashfs", "s-squashfs-sdcard.img.gz"},
		"two kinds":          {[]asuImage{img("a.bin", "sdcard", "squashfs"), img("b.bin", "trx", "squashfs")}, "kirkwood/generic", "bios", "squashfs", ""},
		"wrong filesystem":   {sunxi[1:], "sunxi/cortexa7", "bios", "squashfs", ""},
	} {
		got, err := pickSysupgradeImage(tc.images, tc.target, tc.boot, tc.rootfs)
		if got.Name != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%s: got %q, %v", name, got.Name, err)
		}
	}
}

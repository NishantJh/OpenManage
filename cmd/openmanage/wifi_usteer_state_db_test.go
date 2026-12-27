package main

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

// A failed or timed-out setup run must not turn a known "installed" into "not installed",
// and a device that was never read must not claim either. Needs OPENMANAGE_TEST_DATABASE_URL.
func TestUsteerStateSurvivesFailedRun(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	read := func() usteerDeviceSetup {
		t.Helper()
		var r usteerDeviceSetup
		if err := db.QueryRow(ctx, `SELECT status, usteer_installed, usteer_running, detail, probed_at IS NOT NULL
			FROM wifi_usteer_setup WHERE device_id=$1`, deviceID).
			Scan(&r.Status, &r.UsteerInstalled, &r.UsteerRunning, &r.Detail, &r.Known); err != nil {
			t.Fatal(err)
		}
		return r
	}

	a.saveUsteerFailure(ctx, deviceID, "command timed out")
	if r := read(); r.Known || r.Status != "failed" {
		t.Fatalf("never read: %+v", r)
	}

	got, ok := parseUsteerState("usteer_installed=1 usteer_running=1 nrsyncd_installed=1 nrsyncd_running=1")
	if !ok {
		t.Fatal("state not parsed")
	}
	a.recordUsteerState(ctx, ingestSourceRefresh, deviceID, got)
	a.saveUsteerFailure(ctx, deviceID, "command timed out")
	if r := read(); !r.Known || !r.UsteerInstalled || !r.UsteerRunning || r.Detail != "command timed out" {
		t.Fatalf("failed run dropped the read state: %+v", r)
	}

	// A set-up device that runs again clears the old failure; one that stopped becomes partial.
	a.saveUsteerDeviceSetup(ctx, usteerDeviceSetup{DeviceID: deviceID, Status: "ok", UsteerInstalled: true, ConfigApplied: true})
	a.saveUsteerFailure(ctx, deviceID, "command timed out")
	a.recordUsteerState(ctx, ingestSourceRefresh, deviceID, got)
	if r := read(); r.Status != "ok" || strings.Contains(r.Detail, "timed out") {
		t.Fatalf("running device stays failed: %+v", r)
	}
	gone, _ := parseUsteerState("usteer_installed=0 usteer_running=0 nrsyncd_installed=0 nrsyncd_running=0")
	a.recordUsteerState(ctx, ingestSourceRefresh, deviceID, gone)
	if r := read(); r.Status != "partial" || r.UsteerInstalled {
		t.Fatalf("removed package not reported: %+v", r)
	}

	if _, ok := parseUsteerState("no_wifi_radios=1"); ok {
		t.Fatal("a device without radios has no state")
	}
	if _, ok := parseUsteerState("usteer_installed=1"); ok {
		t.Fatal("a cut-off answer must not be stored")
	}
}

func TestFeedUpdateHasTimeLimit(t *testing.T) {
	t.Parallel()
	op := usteerSetupOperation(usteerConfigValues(defaultUsteerSettings()))
	for _, pm := range []string{"apk", "opkg"} {
		if strings.Contains(strings.ReplaceAll(op.command, "om_t "+feedUpdateSeconds+" "+pm+" update", ""), pm+" update >") {
			t.Fatalf("%s update without a time limit", pm)
		}
	}
	// The limiter keeps the exit status and kills a hung command.
	out, err := exec.Command("sh", "-c", feedTimeLimitFn+`om_t 5 true && echo ok; om_t 5 false || echo failed; s=$(date +%s); om_t 2 sleep 30 || echo killed; [ $(($(date +%s)-s)) -lt 10 ] && echo fast`).Output()
	if err != nil || string(out) != "ok\nfailed\nkilled\nfast\n" {
		t.Fatalf("om_t: %v %q", err, out)
	}
	if !parseUsteerSetupOutput("INSTALL_ERR:update INSTALL_ERR:nrsyncd:feed usteer_installed=1").FeedUnreachable {
		t.Fatal("unreachable feed not flagged")
	}
}

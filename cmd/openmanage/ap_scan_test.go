package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

// Every scan from an access point interface must force it, or mac80211 answers EOPNOTSUPP.
func TestScansFromAnAccessPointForceIt(t *testing.T) {
	t.Parallel()
	ac, _ := acScanOperationFor("phy1-ap0")
	for name, command := range map[string]string{"auto channel": ac.command, "Wi-Fi link": meshScanOperation.command} {
		if !strings.Contains(command, "scan ap-force") {
			t.Errorf("%s scans without ap-force", name)
		}
	}
}

// The administrator starts the Wi-Fi link check, so it scans radios with devices on them too.
func TestMeshScanIncludesRadiosInUse(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	iw := `#!/bin/sh
case "$*" in
"dev") printf 'Interface phy0-ap0\n' ;;
*"station dump") echo 'Station aa:bb:cc:dd:ee:ff (on phy0-ap0)' ;;
*"scan ap-force") printf 'BSS 11:22:33:44:55:66(on phy0-ap0)\n\tsignal: -50.00 dBm\n\tSSID: Home\n' ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "iw"), []byte(iw), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", meshScanOperation.command)
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := parseMeshScan(string(out)); len(got) != 1 {
		t.Fatalf("a radio with devices was not scanned: %q", out)
	}
}

// Outside the change window an automatic cycle leaves a radio with anyone on it alone.
func TestAutoChannelScanLimit(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	window := acSettingsRow{WindowEnabled: true, WindowStart: "02:00", WindowEnd: "05:00", WindowTZ: "UTC"}
	for name, c := range map[string]struct {
		s    acSettingsRow
		now  time.Time
		dry  bool
		want int
	}{
		"in the window":  {window, now, false, autochannel.ScanMaxClients},
		"outside":        {window, now.Add(8 * time.Hour), false, 0},
		"no window set":  {acSettingsRow{}, now, false, autochannel.ScanMaxClients},
		"manual check":   {window, now.Add(8 * time.Hour), true, autochannel.ScanMaxClients},
		"manual, window": {window, now, true, autochannel.ScanMaxClients},
	} {
		if got := acScanLimit(c.s, c.now, c.dry); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

// A scan that failed or was skipped says nothing: the stored neighbours stay.
func TestFailedScanKeepsStoredNeighbours(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	id := ids["AP1"]
	neighbours := func() int {
		t.Helper()
		var n int
		if err := a.db.QueryRow(ctx, `SELECT count(*) FROM device_records WHERE device_id=$1 AND category='wifi' AND entity=$2`, id, entityNeighbourAP).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	ok := parseACScan("@@survey phy1-ap0\n@@scan phy1-ap0\nBSS 11:22:33:44:55:66(on phy1-ap0)\n\tfreq: 5180\n\tsignal: -50.00 dBm\n")
	a.ingestChannelScan(ctx, ingestSourcePoll, id, ok)
	failed := parseACScan("@@survey phy1-ap0\nSurvey data from phy1-ap0\n\tfrequency:\t\t\t5180 MHz [in use]\n\tchannel active time:\t\t1000 ms\n\tchannel busy time:\t\t900 ms\n@@scanfailed phy1-ap0\n")
	if !failed.ScanFailed["phy1-ap0"] {
		t.Fatal("the failure must be remembered")
	}
	failed.RadioIfaces["radio1"] = []string{"phy1-ap0"}
	a.ingestChannelScan(ctx, ingestSourcePoll, id, failed)
	if neighbours() != 1 {
		t.Fatalf("a failed scan wiped the stored neighbours: %d left", neighbours())
	}
}

func TestMeshScanSaysWhyNothingWasHeard(t *testing.T) {
	t.Parallel()
	for out, want := range map[string]string{
		"@@scan\nfailed phy0-ap0\n": "scan did not run",
		"@@scan\n":                  "",
	} {
		if got := meshScanProblem(out); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%q: %q", out, got)
		}
	}
}

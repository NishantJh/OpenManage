package main

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestUsteerSetupOperationShellSyntax(t *testing.T) {
	op := usteerSetupOperation(map[string]string{"roam_scan_snr": "-65"})
	if !strings.Contains(op.command, "{ ubus -t 3 call usteer get_clients") {
		t.Fatalf("expected brace group for u_run check, got:\n%s", op.command)
	}
	// Validate POSIX shell syntax of the full outer command string.
	cmd := exec.Command("sh", "-n", "-c", op.command)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("outer usteer setup command has invalid shell syntax: %v\n%s", err, out)
	}
}

func TestBestPracticeTreatsOmittedWifiModeAsAP(t *testing.T) {
	cfg := uciConfig{
		"wireless.radio0":         "wifi-device",
		"wireless.radio0.country": "US",
		"wireless.ap0":            "wifi-iface",
		"wireless.ap0.device":     "radio0",
		"wireless.ap0.ssid":       "GuestOpen",
		"wireless.ap0.encryption": "none",
		"wireless.ap0.wds":        "1",
	}
	findings := practiceChecks(practiceDevice{ID: "d1", Name: "AP1", Cfg: cfg})
	foundOpen := false
	for _, f := range findings {
		if strings.HasPrefix(f.Code, "wifi_open") {
			foundOpen = true
			break
		}
	}
	if !foundOpen {
		t.Fatalf("expected wifi_open finding for wifi-iface with omitted mode, got %+v", findings)
	}
	mesh := meshSections(cfg)
	if len(mesh) != 1 || mesh[0] != "ap0" {
		t.Fatalf("expected meshSections to include ap0 with omitted mode and wds=1, got %v", mesh)
	}
}

func TestAADNormalizesUUIDCase(t *testing.T) {
	upper := "A1B2C3D4-E5F6-7890-ABCD-EF1234567890"
	lower := strings.ToLower(upper)
	if radiusSecretAAD(upper) != radiusSecretAAD(lower) {
		t.Fatalf("radiusSecretAAD differs by case: %q vs %q", radiusSecretAAD(upper), radiusSecretAAD(lower))
	}
	if configSnapshotAAD(upper) != configSnapshotAAD(lower) {
		t.Fatalf("configSnapshotAAD differs by case: %q vs %q", configSnapshotAAD(upper), configSnapshotAAD(lower))
	}
	if reservationAAD(upper) != reservationAAD(lower) {
		t.Fatalf("reservationAAD differs by case: %q vs %q", reservationAAD(upper), reservationAAD(lower))
	}
}

func TestProbeDeviceHTTPSRespectsContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	msg := probeDeviceHTTPS(ctx, "192.0.2.1", "deadbeef")
	if msg == "" {
		t.Fatalf("expected error message for cancelled context")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("probeDeviceHTTPS took %v despite cancelled context", elapsed)
	}
}

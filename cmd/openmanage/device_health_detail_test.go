package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestHealthDetailOperationIsReadOnlyAndBounded(t *testing.T) {
	t.Parallel()
	op := healthDetailOperation
	if op.Class != operationRead || op.Audit != auditBestEffort || op.Timeout <= 0 || op.OutputLimit <= 0 || len(op.Roles) == 0 {
		t.Fatalf("bad operation: %#v", op)
	}
	if op.Timeout != healthDetailTimeout || strings.Contains(op.command, "firewall") {
		t.Fatalf("timeout %v, firewall must not be probed", op.Timeout)
	}
	for _, bad := range []string{"rm ", "reboot", "restart", "start", "stop", "reload", ">", "uci set", "uci commit"} {
		if strings.Contains(op.command, bad) {
			t.Errorf("command must stay read-only, found %q", bad)
		}
	}
}

func TestParseHealthDetail(t *testing.T) {
	t.Parallel()
	out := "mem 100000 4000\nload 0.10 0.20 0.30\ncpus 4\ntemp 48000\ntemp 85500\noverlay 10000 9000\ntmp 50000 100\nsvc dropbear up\nsvc dnsmasq down\n"
	d := parseHealthDetail(out)
	if d.MemUsedPct != 96 || d.CPUs != 4 || len(d.Load) != 3 || d.Load[2] != 0.30 {
		t.Fatalf("basic fields: %#v", d)
	}
	if d.TemperatureC == nil || *d.TemperatureC != 85.5 {
		t.Fatalf("temp: %v", d.TemperatureC)
	}
	if d.Overlay == nil || d.Overlay.UsedPercent != 90 || d.Tmp == nil || d.Tmp.UsedPercent != 0 {
		t.Fatalf("storage: %#v %#v", d.Overlay, d.Tmp)
	}
	if len(d.Services) != 2 || d.Services[1].Running {
		t.Fatalf("services: %#v", d.Services)
	}
	if len(d.Warnings) != 4 {
		t.Fatalf("warnings: %v", d.Warnings)
	}
}

func TestParseHealthDetailToleratesJunk(t *testing.T) {
	t.Parallel()
	out := "mem x y\nload 1 2\ncpus -3\ntemp abc\ntemp 0\noverlay 0 5\ntmp 10 20\nsvc a maybe\nrandom text\n\n"
	d := parseHealthDetail(out)
	if d.MemTotalKB != 0 || d.Load != nil || d.CPUs != 0 || d.TemperatureC != nil || d.Overlay != nil || d.Tmp != nil || len(d.Services) != 0 || len(d.Warnings) != 0 {
		t.Fatalf("junk must be ignored: %#v", d)
	}
}

func TestParseHealthDetailCapsServices(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	for i := 0; i < 40; i++ {
		b.WriteString("svc s up\n")
	}
	if n := len(parseHealthDetail(b.String()).Services); n != maxHealthServices {
		t.Fatalf("services = %d", n)
	}
}

func TestCollectHealthDetailSkipsWhenLittleTimeLeft(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if collectHealthDetail(ctx, nil) != nil {
		t.Fatal("must skip, without touching the session, when under the minimum time left")
	}
}

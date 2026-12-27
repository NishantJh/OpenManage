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

func TestTemperatureLimitWarning(t *testing.T) {
	t.Parallel()
	// Sensor limit 70 C: warn from 60 C. Limit 115 C: keep the 80 C default. No limit: 80 C.
	d := parseHealthDetail("temp 62000\nlimit 70000\nlimit 95000\n")
	if d.TemperatureLimitC == nil || *d.TemperatureLimitC != 70 || len(d.Warnings) != 1 {
		t.Fatalf("low limit: %#v", d)
	}
	if d := parseHealthDetail("temp 82000\nlimit 115000\n"); len(d.Warnings) != 1 {
		t.Fatalf("high limit still warns at 80: %v", d.Warnings)
	}
	if d := parseHealthDetail("temp 70000\nlimit 115000\n"); len(d.Warnings) != 0 {
		t.Fatalf("70 C is fine: %v", d.Warnings)
	}
	if d := parseHealthDetail("temp 70000\nlimit 0\nlimit abc\n"); d.TemperatureLimitC != nil || len(d.Warnings) != 0 {
		t.Fatalf("junk limits ignored: %#v", d)
	}
}

func TestHealthDetailRoundTrip(t *testing.T) {
	t.Parallel()
	d := parseHealthDetail("mem 100000 50000\nload 0.10 0.20 0.30\ncpus 4\ntemp 52300\nlimit 105000\noverlay 10000 1000\n")
	got := healthDetailFromFields(healthDetailRecords(&d)[0].Fields)
	if got.TemperatureC == nil || *got.TemperatureC != 52.3 || got.TemperatureLimitC == nil || *got.TemperatureLimitC != 105 ||
		got.CPUs != 4 || len(got.Load) != 3 || got.Overlay == nil || got.Overlay.UsedPercent != 10 {
		t.Fatalf("round trip: %#v", got)
	}
}

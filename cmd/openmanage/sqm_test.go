package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestParseTCStats(t *testing.T) {
	t.Parallel()
	cake := `qdisc cake 8001: root refcnt 2 bandwidth 100Mbit besteffort triple-isolate nonat wash no-split-gso linklayer ethernet overhead 44
 Sent 12345678 bytes 9876 pkt (dropped 12, overlimits 34 requeues 5)
 backlog 4096b 7p requeues 0
 memory used: 0b of 4Mb
`
	s := parseTCStats(cake)
	if !s.Known || s.SentBytes != 12345678 || s.SentPackets != 9876 || s.Dropped != 12 || s.Overlimits != 34 || s.Requeues != 5 {
		t.Fatalf("cake = %+v", s)
	}
	if s.BacklogBytes != 4096 || s.BacklogPackets != 7 {
		t.Fatalf("backlog = %+v", s)
	}
	fq := `qdisc fq_codel 0: root refcnt 2 limit 10240p flows 1024 quantum 1514 target 5ms interval 100ms memory_limit 32Mb ecn
 Sent 100 bytes 2 pkt (dropped 0, overlimits 0 requeues 0)
 backlog 0b 0p requeues 0
`
	if s := parseTCStats(fq); !s.Known || s.SentBytes != 100 || s.SentPackets != 2 {
		t.Fatalf("fq_codel = %+v", s)
	}
	if s := parseTCStats(""); s.Known {
		t.Fatal("empty output must not be known")
	}
	if s := parseTCStats("garbage\n"); s.Known {
		t.Fatal("garbage must not be known")
	}
}

func TestBuildSQMPlanPerWANType(t *testing.T) {
	t.Parallel()
	speed := speedTestResult{DownMbps: 100, UpMbps: 20, IdleMs: 10, LoadedMs: 40}
	for _, tc := range []struct {
		name string
		cfg  uciConfig
		want string
	}{
		{"dhcp", func() uciConfig { c := mustCfg(t, freshRouter); c["network.wan.device"] = "eth0"; return c }(), "eth0"},
		{"pppoe", func() uciConfig { c := mustCfg(t, freshRouter); c["network.wan.proto"] = "pppoe"; return c }(), "pppoe-wan"},
		{"static", func() uciConfig {
			c := mustCfg(t, freshRouter)
			c["network.wan.proto"] = "static"
			c["network.wan.device"] = "wan"
			return c
		}(), "wan"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := buildSQMPlan(tc.cfg, speed, sqmCPU{Cores: 4, Model: "ARMv8"}, map[string]bool{})
			if p.Interface != tc.want {
				t.Fatalf("interface = %q, want %q", p.Interface, tc.want)
			}
			if p.DownloadKbps != 90000 || p.UploadKbps != 18000 {
				t.Fatalf("rates = %d/%d", p.DownloadKbps, p.UploadKbps)
			}
			if len(p.NeedsPackages) != 2 {
				t.Fatalf("packages = %v", p.NeedsPackages)
			}
			if len(p.Items) == 0 {
				t.Fatal("no plan items")
			}
		})
	}
}

func TestBuildSQMPlanVariesAndCPUCeiling(t *testing.T) {
	t.Parallel()
	cfg := mustCfg(t, freshRouter)
	cfg["network.wan.device"] = "eth0"
	speed := speedTestResult{DownMbps: 900, UpMbps: 100, Varies: true}
	p := buildSQMPlan(cfg, speed, sqmCPU{Cores: 2, Model: "MediaTek MT7621"}, map[string]bool{})
	if p.DownloadKbps != 500000 {
		t.Fatalf("MT7621 ceiling = %d", p.DownloadKbps)
	}
	if len(p.Warnings) == 0 {
		t.Fatal("a lowered target needs a plain warning")
	}
	p = buildSQMPlan(cfg, speed, sqmCPU{Cores: 4, Model: "ARMv8"}, map[string]bool{})
	if p.DownloadKbps != 765000 {
		t.Fatalf("varying runs must use 85%%, got %d", p.DownloadKbps)
	}
}

func TestBuildSQMPlanNeedsAMeasurement(t *testing.T) {
	t.Parallel()
	cfg := mustCfg(t, freshRouter)
	p := buildSQMPlan(cfg, speedTestResult{}, sqmCPU{}, map[string]bool{})
	if len(p.Items) != 0 || len(p.Warnings) == 0 {
		t.Fatalf("no measurement must not plan: %+v", p)
	}
}

func TestSQMPlanUsesCatalogFields(t *testing.T) {
	t.Parallel()
	cfg := mustCfg(t, freshRouter)
	cfg["network.wan.device"] = "eth0"
	p := buildSQMPlan(cfg, speedTestResult{DownMbps: 100, UpMbps: 20}, sqmCPU{Cores: 4}, map[string]bool{sqmPackageScripts: true, sqmPackageCake: true})
	for _, it := range p.Items {
		f, ok := settingsField(it.Key)
		if !ok {
			t.Fatalf("%s is not a catalog field", it.Key)
		}
		if !batchEditableField(f) {
			t.Fatalf("%s is not batch-editable", it.Key)
		}
	}
}

func TestGradeSQM(t *testing.T) {
	t.Parallel()
	before := speedTestResult{LoadedMs: 20}
	for _, tc := range []struct {
		after int
		want  string
	}{
		{20, "A"}, {30, "B"}, {45, "C"}, {70, "D"}, {110, "E"}, {200, "F"},
	} {
		if got := gradeSQM(before, speedTestResult{LoadedMs: tc.after}); got.Letter != tc.want {
			t.Errorf("increase %d = %s, want %s", tc.after-20, got.Letter, tc.want)
		}
	}
	if got := gradeSQM(speedTestResult{}, speedTestResult{}); got.Letter != "" {
		t.Fatalf("no data must not grade: %+v", got)
	}
}

type fakeSpeedClient struct {
	downErr, upErr, pingErr error
	downBytes               int64
	upBytes                 int64
	ping                    time.Duration
}

func (f fakeSpeedClient) Download(context.Context, string, int64) (int64, time.Duration, error) {
	return f.downBytes, 100 * time.Millisecond, f.downErr
}
func (f fakeSpeedClient) Upload(context.Context, string, int64) (int64, time.Duration, error) {
	return f.upBytes, 100 * time.Millisecond, f.upErr
}
func (f fakeSpeedClient) Latency(context.Context, string) (time.Duration, error) {
	return f.ping, f.pingErr
}

func TestRunSpeedTestFallsBackToTheNextHost(t *testing.T) {
	t.Parallel()
	hosts := []speedTestHost{
		{Name: "first", Down: "https://first/%d", Ping: "https://first/ping"},
		{Name: "second", Down: "https://second/%d", Up: "https://second/up", Ping: "https://second/ping"},
	}
	client := fakeSpeedClient{downBytes: 10 << 20, upBytes: 2 << 20, ping: 20 * time.Millisecond}
	// The first host fails only on download; the second answers.
	failFirst := speedClientFunc(func(ctx context.Context, url string, limit int64) (int64, time.Duration, error) {
		if strings.Contains(url, "first") {
			return 0, 0, errors.New("no answer")
		}
		return client.Download(ctx, url, limit)
	})
	res, err := runSpeedTest(context.Background(), speedClientWithDownload{failFirst, client}, hosts, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Host != "second" || res.DownMbps <= 0 || res.UpMbps <= 0 {
		t.Fatalf("result = %+v", res)
	}
}

type speedClientFunc func(context.Context, string, int64) (int64, time.Duration, error)

type speedClientWithDownload struct {
	download speedClientFunc
	base     fakeSpeedClient
}

func (s speedClientWithDownload) Download(ctx context.Context, url string, limit int64) (int64, time.Duration, error) {
	return s.download(ctx, url, limit)
}
func (s speedClientWithDownload) Upload(ctx context.Context, url string, size int64) (int64, time.Duration, error) {
	return s.base.Upload(ctx, url, size)
}
func (s speedClientWithDownload) Latency(ctx context.Context, url string) (time.Duration, error) {
	return s.base.Latency(ctx, url)
}

func TestRunSpeedTestMeteredCapsAndNoLoadedPass(t *testing.T) {
	t.Parallel()
	hosts := []speedTestHost{{Name: "only", Down: "https://only/%d", Up: "https://only/up", Ping: "https://only/ping"}}
	var gotLimit int64
	client := speedClientFunc(func(_ context.Context, _ string, limit int64) (int64, time.Duration, error) {
		gotLimit = limit
		return limit, 100 * time.Millisecond, nil
	})
	res, err := runSpeedTest(context.Background(), speedClientWithDownload{client, fakeSpeedClient{upBytes: 1, ping: 10 * time.Millisecond}}, hosts, true)
	if err != nil {
		t.Fatal(err)
	}
	if gotLimit != 2<<20 {
		t.Fatalf("metered download cap = %d", gotLimit)
	}
	if res.LoadedMs != 0 {
		t.Fatalf("metered runs must not run the loaded pass: %+v", res)
	}
}

func TestParseSQMProbe(t *testing.T) {
	t.Parallel()
	out := `@@cpu
4
model name	: ARMv8 Processor rev 1
@@sqm
sqm.@queue[0]=queue
sqm.@queue[0].enabled='1'
@@service
running=1
@@tc
qdisc cake 8001: root refcnt 2
 Sent 100 bytes 2 pkt (dropped 0, overlimits 0 requeues 0)
 backlog 0b 0p requeues 0
`
	p := parseSQMProbe(out)
	if p.CPU.Cores != 4 || !strings.Contains(p.CPU.Model, "ARMv8") {
		t.Fatalf("cpu = %+v", p.CPU)
	}
	if !p.Running || !p.Stats.Known || p.Stats.SentBytes != 100 {
		t.Fatalf("probe = %+v", p)
	}
}

func TestSQMProbeCommandUsesOnlyStockTools(t *testing.T) {
	t.Parallel()
	allowed := map[string]bool{
		"echo": true, "cpu": true, "grep": true, "c": true, "processor": true, "proc": true,
		"cpuinfo": true, "m1": true, "model": true, "name": true, "cut": true, "d": true, "f2": true, "f2-": true,
		"sqm": true, "uci": true, "q": true, "show": true, "service": true, "if": true, "x": true,
		"etc": true, "init": true, "running": true, "then": true, "fi": true, "tc": true, "s": true,
		"qdisc": true, "true": true, "n": true, "dev": true, "null": true,
	}
	for _, word := range regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`).FindAllString(sqmProbeOperation.command, -1) {
		if !allowed[word] {
			t.Errorf("SQM probe uses %q; stock OpenWrt may not have it", word)
		}
	}
}

func TestSettingsSchemaHidesDarkGuidedFields(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest(http.MethodGet, "/api/config/schema", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u1", Role: "admin"}))
	rec := httptest.NewRecorder()
	(&app{}).getConfigSchema(rec, req)
	var out struct {
		Pages []settingsPage `json:"pages"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("schema: %d %s", rec.Code, rec.Body)
	}
	for _, p := range out.Pages {
		if p.Key == "sqm" && !sqmUnlocked {
			t.Fatal("the SQM page is visible while its gate is locked")
		}
		for _, f := range p.Fields {
			if f.Key == "network.globals.packet_steering" && !routerSetupUnlocked {
				t.Fatal("packet steering is visible while the router gate is locked")
			}
			if (f.Key == "firewall.@defaults[0].flow_offloading" || f.Key == "firewall.@defaults[0].flow_offloading_hw") && !sqmUnlocked {
				t.Fatalf("%s is visible while the SQM gate is locked", f.Key)
			}
		}
	}
}

func TestSQMRoutesAreDarkWhileLocked(t *testing.T) {
	t.Parallel()
	if sqmUnlocked {
		t.Skip("gate is unlocked; the SQM routes are expected")
	}
	var paths []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		paths = append(paths, pattern)
	})
	for _, p := range paths {
		if strings.Contains(p, "/sqm") {
			t.Fatalf("locked gate registered %s", p)
		}
	}
}

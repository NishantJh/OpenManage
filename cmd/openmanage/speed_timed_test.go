package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// pacedClient moves bytes at a fixed rate, with a slow first part like TCP slow start.
type pacedClient struct {
	speedTestClient
	bytesPerTick int64
}

func (p pacedClient) DownloadCount(ctx context.Context, _ string, count *atomic.Int64) error {
	start := time.Now()
	t := time.NewTicker(10 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			n := p.bytesPerTick
			if time.Since(start) < 100*time.Millisecond {
				n /= 10 // ramp-up
			}
			count.Add(n)
		}
	}
}

func (p pacedClient) UploadCount(ctx context.Context, u string, count *atomic.Int64) error {
	return p.DownloadCount(ctx, u, count)
}

func TestTimedTransferIgnoresRampUp(t *testing.T) {
	oldRamp := speedTestRamp
	speedTestRamp = 200 * time.Millisecond
	defer func() { speedTestRamp = oldRamp }()
	// 1 stream, 12500 bytes per 10 ms = 10 Mbit/s.
	c := pacedClient{bytesPerTick: 12500}
	n, d, err := timedTransfer(context.Background(), 1, time.Second, func(ctx context.Context, count *atomic.Int64) error {
		return c.DownloadCount(ctx, "", count)
	})
	if err != nil {
		t.Fatal(err)
	}
	got := mbps(n, d)
	if got < 8 || got > 11 {
		t.Fatalf("got %.1f Mbit/s, want about 10 (ramp-up must not count)", got)
	}
}

func TestTimedTransferNoData(t *testing.T) {
	_, _, err := timedTransfer(context.Background(), 2, 100*time.Millisecond, func(ctx context.Context, _ *atomic.Int64) error {
		<-ctx.Done()
		return nil
	})
	if err == nil {
		t.Fatal("want an error when no byte moved")
	}
}

type rttClient struct {
	speedTestClient
	rtt map[string]time.Duration
}

func (r rttClient) Latency(_ context.Context, url string) (time.Duration, error) {
	if d, ok := r.rtt[url]; ok {
		return d, nil
	}
	return 0, context.DeadlineExceeded
}

// A far host (150 ms) must not be tried before a near one, and a dead host goes last.
func TestHostsByLatencyNearestFirst(t *testing.T) {
	hosts := []speedTestHost{
		{Name: "dead", Ping: "d"}, {Name: "far", Ping: "f"}, {Name: "near", Ping: "n"},
	}
	c := rttClient{rtt: map[string]time.Duration{"f": 150 * time.Millisecond, "n": 12 * time.Millisecond}}
	got := hostsByLatency(context.Background(), c, hosts)
	if got[0].Name != "near" || got[1].Name != "far" || got[2].Name != "dead" {
		t.Fatalf("order %v", got)
	}
}

func TestTimedURLScalesWithSpeed(t *testing.T) {
	cf := speedTestHost{Down: "https://x/__down?bytes=%d"}
	if got := cf.timedURL(0, 6, 8*time.Second); got != "https://x/__down?bytes=8388608" {
		t.Fatalf("unknown speed: %s", got)
	}
	// 100 Mbit/s: 100e6/8*8/6 = 16.7 MB per stream.
	if got := cf.timedURL(100, 6, 8*time.Second); got != "https://x/__down?bytes=16666666" {
		t.Fatalf("100 Mbit/s: %s", got)
	}
	// Gigabit asks for a lot, but never more than Cloudflare answers (25 MB; 100 MB is a 403).
	if got := cf.timedURL(5000, 6, 8*time.Second); got != "https://x/__down?bytes=25000000" {
		t.Fatalf("cap: %s", got)
	}
	// A host that refuses big byte counts (Cloudflare 403 above ~25 MB) is capped.
	capped := speedTestHost{Down: "https://x/__down?bytes=%d", MaxBytes: 25_000_000}
	if got := capped.timedURL(5000, 6, 8*time.Second); got != "https://x/__down?bytes=25000000" {
		t.Fatalf("host cap: %s", got)
	}
	if speedTestHosts[0].Name != "Cloudflare" || speedTestHosts[0].MaxBytes != 25_000_000 {
		t.Fatalf("cloudflare must stay capped: %+v", speedTestHosts[0])
	}
	fixed := speedTestHost{Down: "d", Files: []speedTestFile{{1 << 20, "s"}, {100 << 20, "m"}, {1 << 30, "l"}}}
	if got := fixed.timedURL(20, 6, 8*time.Second); got != "m" { // 3.3 MB need -> min 8 MB -> 100 MB file
		t.Fatalf("20 Mbit/s: %s", got)
	}
	if got := fixed.timedURL(2000, 6, 8*time.Second); got != "l" {
		t.Fatalf("2 Gbit/s: %s", got)
	}
}

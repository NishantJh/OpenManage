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

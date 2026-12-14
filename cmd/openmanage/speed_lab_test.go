package main

import (
	"context"
	"net/http"
	"os"
	"testing"
)

// TestSpeedLab runs the real speed test against a rate-limited lab server. It only runs
// when OM_SPEED_LAB_URL is set (scripts/speedtest-lab.sh).
func TestSpeedLab(t *testing.T) {
	base := os.Getenv("OM_SPEED_LAB_URL")
	if base == "" {
		t.Skip("OM_SPEED_LAB_URL not set")
	}
	hosts := []speedTestHost{{Name: "lab", Down: base + "/down?bytes=%d", Up: base + "/up", Ping: base + "/down?bytes=0"}}
	// fixedOnly hides the timed methods, so the run uses the old fixed-size transfers.
	type fixedOnly struct{ speedTestClient }
	for i := 0; i < 6; i++ {
		var c speedTestClient = httpSpeedClient{c: &http.Client{}}
		if i%2 == 1 {
			c = fixedOnly{c}
			t.Log("fixed-size method:")
		}
		res, err := runSpeedTest(context.Background(), c, hosts, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("down %.1f up %.1f idle %dms loaded %dms", res.DownMbps, res.UpMbps, res.IdleMs, res.LoadedMs)
	}
}

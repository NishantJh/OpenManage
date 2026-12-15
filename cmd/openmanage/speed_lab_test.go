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
	// A host whose test file is tiny (OVH 10Mb.dat is 1.25 MB) cannot fill a fast, far line.
	small := []speedTestHost{{Name: "small-file", Down: base + "/small", Ping: base + "/down?bytes=0"}}
	res, err := runSpeedTest(context.Background(), httpSpeedClient{c: &http.Client{}}, small, false)
	if err != nil {
		t.Logf("tiny-file host error: %v", err)
	} else {
		t.Logf("tiny-file host, timed method: down %.1f", res.DownMbps)
		type fixed struct{ speedTestClient }
		if old, oerr := runSpeedTest(context.Background(), fixed{httpSpeedClient{c: &http.Client{}}}, small, false); oerr == nil {
			t.Logf("tiny-file host, old fixed method: down %.1f", old.DownMbps)
		}
	}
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

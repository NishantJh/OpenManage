package main

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A phone beside an AP stayed on 2.4 GHz: usteer only steers after the signal rose 5 dB, so
// OpenManage asks such devices itself.
func steerPoll(mac string, signal int, onHigh bool) string {
	low, high := `"clients":{}`, `"clients":{}`
	client := `"clients":{"` + mac + `":{"assoc":true,"signal":` + strconv.Itoa(signal) + `,"extended_capabilities":[4,0,8,0]}}`
	if onHigh {
		high = client
	} else {
		low = client
	}
	return "##leases\n@@ hostapd.phy0-ap0\n{\"freq\":2437," + low + "}\n@@ hostapd.phy1-ap0\n{\"freq\":5180," + high + "}\n" +
		`@@ wifi
{"radio0":{"interfaces":[{"ifname":"phy0-ap0","config":{"mode":"ap","ssid":"Home"}}]},"radio1":{"interfaces":[{"ifname":"phy1-ap0","config":{"mode":"ap","ssid":"Home"}}]}}`
}

func TestBandSteerAsks(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_usteer_settings(id,enabled,band_steering) VALUES(TRUE,TRUE,TRUE)
		ON CONFLICT (id) DO UPDATE SET enabled=TRUE, band_steering=TRUE`); err != nil {
		t.Fatal(err)
	}
	const mac = "de:ad:be:ef:00:01"
	now := time.Now()
	poll := func(signal int, onHigh bool, at time.Time) []bandSteerAsk {
		t.Helper()
		out := steerPoll(mac, signal, onHigh)
		clients := parseWifiClients(out)
		ssids := parseWifiSSIDs(out)
		for i := range clients {
			clients[i].SSID = ssids[clients[i].Interface]
		}
		if err := a.applyClientPoll(ctx, ids["AP1"], clients); err != nil {
			t.Fatal(err)
		}
		if _, err := a.db.Exec(ctx, `UPDATE wifi_client_state SET connected_since=$1`, at.Add(-10*time.Minute)); err != nil {
			t.Fatal(err)
		}
		asks, err := a.planBandSteer(ctx, ids["AP1"], clients, out, at)
		if err != nil {
			t.Fatal(err)
		}
		return asks
	}
	if got := poll(-35, false, now); len(got) != 0 {
		t.Fatalf("a device never seen on 5 GHz was asked: %+v", got)
	}
	poll(-55, true, now) // proves it can use 5 GHz
	if got := poll(-70, false, now.Add(2*time.Hour)); len(got) != 0 {
		t.Fatalf("asked with a weak signal: %+v", got)
	}
	got := poll(-35, false, now.Add(2*time.Hour))
	if len(got) != 1 || got[0].Interface != "phy0-ap0" || got[0].Target != "phy1-ap0" || got[0].MAC != mac {
		t.Fatalf("asks = %+v", got)
	}
	if got := poll(-35, false, now.Add(3*time.Hour)); len(got) != 0 {
		t.Fatalf("nagged again within a day: %+v", got)
	}
	// It moved, then came back by itself: asking again would ping-pong it.
	poll(-48, true, now.Add(4*time.Hour))
	if got := poll(-35, false, now.Add(6*time.Hour)); len(got) != 0 {
		t.Fatalf("asked again a device that went back by itself: %+v", got)
	}
	if got := poll(-35, false, now.Add(27*time.Hour)); len(got) != 1 {
		t.Fatalf("second ask after a day missing: %+v", got)
	}
	if got := poll(-35, false, now.Add(60*time.Hour)); len(got) != 0 {
		t.Fatalf("a device that refused twice is left for a week: %+v", got)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_roaming_excluded(ssid) VALUES('Home')`); err != nil {
		t.Fatal(err)
	}
	if got := poll(-35, false, now.Add(30*24*time.Hour)); len(got) != 0 {
		t.Fatalf("asked on a no-roaming network: %+v", got)
	}
	if _, err := a.db.Exec(ctx, `DELETE FROM wifi_roaming_excluded; UPDATE wifi_usteer_settings SET band_steering=FALSE`); err != nil {
		t.Fatal(err)
	}
	if got := poll(-35, false, now.Add(60*24*time.Hour)); len(got) != 0 {
		t.Fatalf("asked with band steering off: %+v", got)
	}
}

func TestBandSteerNeverDisconnects(t *testing.T) {
	cmd := bandSteerOperation.command
	if !strings.Contains(cmd, `disassociation_imminent\":false`) || strings.Contains(cmd, "del_client") {
		t.Fatalf("the ask must never disconnect: %s", cmd)
	}
}

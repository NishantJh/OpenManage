package main

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

const steerMAC = "de:ad:be:ef:00:01"

// steerRead builds the steering read for one client of "Home", on the 2.4 or the 5 GHz radio.
func steerRead(signal, connectedSecs int, onHigh, btm bool) string {
	caps := "[4,0,0,0]"
	if btm {
		caps = "[4,0,8,0]"
	}
	low, high := `"clients":{}`, `"clients":{}`
	client := `"clients":{"` + steerMAC + `":{"assoc":true,"signal":` + strconv.Itoa(signal) + `,"extended_capabilities":` + caps + `}}`
	if onHigh {
		high = client
	} else {
		low = client
	}
	return "##stations\nStation " + steerMAC + " (on phy0-ap0)\n\tconnected time:\t" + strconv.Itoa(connectedSecs) + " seconds\n" +
		"##usteer\n{}\n@@ hostapd.phy0-ap0\n{\"freq\":2437," + low + "}\n@@ hostapd.phy1-ap0\n{\"freq\":5180," + high + "}\n" +
		`@@ wifi
{"radio0":{"interfaces":[{"ifname":"phy0-ap0","config":{"mode":"ap","ssid":"Home"}}]},"radio1":{"interfaces":[{"ifname":"phy1-ap0","config":{"mode":"ap","ssid":"Home"}}]}}`
}

func steerApp(t *testing.T) (*app, string) {
	t.Helper()
	a, ids := newWifiTestApp(t)
	if _, err := a.db.Exec(context.Background(), `INSERT INTO wifi_usteer_settings(id,enabled,band_steering) VALUES(TRUE,TRUE,TRUE)
		ON CONFLICT (id) DO UPDATE SET enabled=TRUE, band_steering=TRUE`); err != nil {
		t.Fatal(err)
	}
	return a, ids["AP1"]
}

func steerPlan(t *testing.T, a *app, ap, out string, at time.Time) []bandSteerAsk {
	t.Helper()
	asks, err := a.planBandSteer(context.Background(), ap, out, at)
	if err != nil {
		t.Fatal(err)
	}
	return asks
}

func lastSteer(t *testing.T, a *app) (decision, reason string) {
	t.Helper()
	if err := a.db.QueryRow(context.Background(), `SELECT decision, reason FROM wifi_steer_log ORDER BY id DESC LIMIT 1`).
		Scan(&decision, &reason); err != nil {
		t.Fatal(err)
	}
	return
}

// A phone beside an AP, on 2.4 GHz, that OpenManage never saw on 5 GHz and that joined moments
// ago: the walk test of 2026-12-28.
func TestBandSteerAsksAFreshlyJoinedUnknownPhone(t *testing.T) {
	t.Parallel()
	a, ap := steerApp(t)
	got := steerPlan(t, a, ap, steerRead(-32, 40, false, true), time.Now())
	if len(got) != 1 || got[0].Interface != "phy0-ap0" || got[0].Target != "phy1-ap0" || got[0].MAC != steerMAC {
		t.Fatalf("asks = %+v", got)
	}
}

// Each answer has its own wait: silence is retried soon, a refusal much later.
func TestBandSteerWaits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		answers []string
		wait    time.Duration
	}{
		{"never answered", []string{steerNoAnswer}, 2 * time.Minute},
		{"never answered twice", []string{steerNoAnswer, steerNoAnswer}, 5 * time.Minute},
		{"refused", []string{steerRefused}, 30 * time.Minute},
		{"refused twice", []string{steerRefused, steerRefused}, 6 * time.Hour},
		{"moved then came back", []string{steerAccepted}, 5 * time.Minute},
		{"moved, was on 5 GHz, came straight back", []string{steerAccepted, steerOnHigh}, 5 * time.Minute},
		{"moves and comes back again and again", []string{steerAccepted, steerAccepted, steerAccepted}, time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, ap := steerApp(t)
			start := time.Now()
			for i, answer := range tc.answers {
				got := steerPlan(t, a, ap, steerRead(-40, 600, false, true), start.Add(time.Duration(i)*time.Millisecond))
				if len(got) == 0 {
					got = []bandSteerAsk{{MAC: steerMAC}}
				}
				a.logSteer(context.Background(), ap, got[0].MAC, answer, "", nil, start.Add(time.Duration(i)*time.Millisecond))
			}
			if got := steerPlan(t, a, ap, steerRead(-40, 600, false, true), start.Add(tc.wait-time.Second)); len(got) != 0 {
				t.Fatalf("asked before %v: %+v", tc.wait, got)
			}
			if d, _ := lastSteer(t, a); d != steerSkipped {
				t.Fatalf("waiting was not recorded: %s", d)
			}
			if got := steerPlan(t, a, ap, steerRead(-40, 600, false, true), start.Add(tc.wait+time.Second)); len(got) != 1 {
				t.Fatalf("not asked after %v", tc.wait)
			}
		})
	}
}

// Reaching 5 GHz clears the wait, so a phone that walked away and back is asked at once.
func TestBandSteerAfterFiveGHzAsksAtOnce(t *testing.T) {
	t.Parallel()
	a, ap := steerApp(t)
	now := time.Now()
	a.logSteer(context.Background(), ap, steerMAC, steerRefused, "", nil, now)
	steerPlan(t, a, ap, steerRead(-50, 600, true, true), now.Add(time.Minute))
	if got := steerPlan(t, a, ap, steerRead(-35, 30, false, true), now.Add(2*time.Minute)); len(got) != 1 {
		t.Fatalf("not asked after it had been on 5 GHz: %+v", got)
	}
}

func TestBandSteerSkipsWithAReason(t *testing.T) {
	t.Parallel()
	a, ap := steerApp(t)
	now := time.Now()
	for _, tc := range []struct{ out, reason string }{
		{steerRead(-70, 600, false, true), "2.4 GHz signal is weak"},
		{steerRead(-35, 3, false, true), "just joined"},
		{steerRead(-35, 600, false, false), "does not accept move requests (802.11v)"},
		{strings.ReplaceAll(steerRead(-35, 600, false, true), "##usteer\n{}", `##usteer
{"`+steerMAC+`":{"hostapd.phy1-ap0":{"signal":-80}}}`), "5 GHz signal is weak"},
	} {
		if got := steerPlan(t, a, ap, tc.out, now); len(got) != 0 {
			t.Fatalf("%s: asked %+v", tc.reason, got)
		}
		if d, r := lastSteer(t, a); d != steerSkipped || r != tc.reason {
			t.Fatalf("logged %s %q, want %q", d, r, tc.reason)
		}
	}
	// The same skip again adds no row.
	var before, after int
	_ = a.db.QueryRow(context.Background(), `SELECT count(*) FROM wifi_steer_log`).Scan(&before)
	steerPlan(t, a, ap, strings.ReplaceAll(steerRead(-35, 600, false, true), "##usteer\n{}", `##usteer
{"`+steerMAC+`":{"hostapd.phy1-ap0":{"signal":-81}}}`), now)
	_ = a.db.QueryRow(context.Background(), `SELECT count(*) FROM wifi_steer_log`).Scan(&after)
	if after != before {
		t.Fatalf("repeated skip logged again")
	}
	if _, err := a.db.Exec(context.Background(), `INSERT INTO wifi_roaming_excluded(ssid) VALUES('Home')`); err != nil {
		t.Fatal(err)
	}
	if got := steerPlan(t, a, ap, steerRead(-35, 600, false, true), now); len(got) != 0 {
		t.Fatalf("asked on a no-roaming network: %+v", got)
	}
	if _, err := a.db.Exec(context.Background(), `DELETE FROM wifi_roaming_excluded; UPDATE wifi_usteer_settings SET band_steering=FALSE`); err != nil {
		t.Fatal(err)
	}
	if got := steerPlan(t, a, ap, steerRead(-35, 600, false, true), now); len(got) != 0 {
		t.Fatalf("asked with band steering off: %+v", got)
	}
}

func TestSteerAnswer(t *testing.T) {
	for _, tc := range []struct{ out, decision, reason string }{
		{"asked\n{ \"bss-transition-response\": {\"address\":\"" + steerMAC + "\",\"status-code\":0} }\n", steerAccepted, ""},
		{"asked\n{ \"bss-transition-response\": {\"address\":\"" + steerMAC + "\",\"status-code\":6} }\n", steerRefused, "the device said no (status 6)"},
		{"asked\n", steerNoAnswer, ""},
		{"asked\n{ \"bss-transition-response\": {\"address\":\"aa:aa:aa:aa:aa:aa\",\"status-code\":0} }\n", steerNoAnswer, ""},
	} {
		if d, r := steerAnswer(tc.out, steerMAC); d != tc.decision || r != tc.reason {
			t.Errorf("%q: %s %q", tc.out, d, r)
		}
	}
}

func TestSteerBackoff(t *testing.T) {
	var b steerBackoff
	now := time.Now()
	b.done("ap", false, 0, now)
	if b.due("ap", now.Add(30*time.Second)) || !b.due("ap", now.Add(time.Minute)) {
		t.Fatal("first failure waits a minute")
	}
	for range 20 {
		b.done("ap", true, bandSteerSlow, now)
	}
	if b.due("ap", now.Add(9*time.Minute)) || !b.due("ap", now.Add(bandSteerMaxBackoff)) {
		t.Fatal("a slow access point waits at most ten minutes")
	}
	b.done("ap", true, time.Second, now)
	if !b.due("ap", now) {
		t.Fatal("a good read clears the wait")
	}
}

func TestBandSteerNeverDisconnects(t *testing.T) {
	cmd := bandSteerOperation.command
	if !strings.Contains(cmd, `disassociation_imminent\":false`) || strings.Contains(cmd, "del_client") {
		t.Fatalf("the ask must never disconnect: %s", cmd)
	}
}

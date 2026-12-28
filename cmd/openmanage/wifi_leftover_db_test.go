package main

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

// An access point can go on listing a device that has left without saying goodbye. The field
// report of 2026-12-28: a phone at -35 on AP3 was shown moving to AP1 at -90 and back, again
// and again, and advice said it was clinging to AP1.

func seen(connectedSecs, inactiveMS int64, signal int) polledClient {
	c := phone(1)
	c.Signal, c.ConnectedSecs, c.InactiveMS = &signal, &connectedSecs, &inactiveMS
	return c
}

// pollAP stores one poll the way pollWifiClients does.
func pollAP(t *testing.T, a *app, ap string, clients ...polledClient) {
	t.Helper()
	ctx := context.Background()
	kept, _ := a.dropLeftovers(ctx, ap, clients)
	if err := a.applyClientPoll(ctx, ap, kept); err != nil {
		t.Fatal(err)
	}
}

func roamCount(t *testing.T, a *app) (n int) {
	t.Helper()
	if err := a.db.QueryRow(context.Background(), `SELECT COUNT(*) FROM wifi_client_events WHERE kind='roam'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return
}

func TestLeftoverEntryDoesNotTakeTheClientBack(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	pollAP(t, a, ids["AP1"], seen(600, 100, -60))
	pollAP(t, a, ids["AP3"], seen(20, 100, -35)) // the phone moved: one real roam
	for i := int64(1); i <= 3; i++ {             // AP1 still lists it, silent
		pollAP(t, a, ids["AP1"], seen(600+300*i, 300000*i, -91))
		pollAP(t, a, ids["AP3"], seen(20+300*i, 100, -35))
	}
	got := wifiClientsByMAC(t, a)[maskMAC(phone(1).MAC)]
	if got.DeviceID != ids["AP3"] || !got.Connected || roamCount(t, a) != 1 {
		t.Fatalf("on %s connected=%v roams=%d", got.DeviceID, got.Connected, roamCount(t, a))
	}

	// The phone leaves Wi-Fi: the leftover must not bring it back.
	pollAP(t, a, ids["AP3"])
	pollAP(t, a, ids["AP1"], seen(2000, 1500000, -91))
	if got = wifiClientsByMAC(t, a)[maskMAC(phone(1).MAC)]; got.Connected || got.DeviceID != ids["AP3"] {
		t.Fatalf("gone phone shown as %+v", got)
	}
}

func TestRealMovesAreStillRoams(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	pollAP(t, a, ids["AP1"], seen(600, 100, -60))
	pollAP(t, a, ids["AP3"], seen(20, 100, -50))
	pollAP(t, a, ids["AP1"], seen(5, 100, -55)) // came back: a new association
	// An older association that is carrying traffic (kept through a fast transition) is real too.
	pollAP(t, a, ids["AP3"], seen(900, 50, -50))
	if got := wifiClientsByMAC(t, a)[maskMAC(phone(1).MAC)]; got.DeviceID != ids["AP3"] || roamCount(t, a) != 3 {
		t.Fatalf("on %s roams=%d", got.DeviceID, roamCount(t, a))
	}
	// No "iw" on the access point: no times, so what it lists is taken as before.
	pollAP(t, a, ids["AP1"], phone(1))
	if got := wifiClientsByMAC(t, a)[maskMAC(phone(1).MAC)]; got.DeviceID != ids["AP1"] {
		t.Fatalf("on %s", got.DeviceID)
	}
}

// The steering read must not log or ask a device that is only a leftover entry.
func TestSteeringSkipsALeftoverEntry(t *testing.T) {
	t.Parallel()
	a, ap1 := steerApp(t)
	ctx := context.Background()
	var ap3 string
	if err := a.db.QueryRow(ctx, `SELECT id::text FROM devices WHERE name='AP3'`).Scan(&ap3); err != nil {
		t.Fatal(err)
	}
	real := seen(20, 100, -35)
	real.MAC = steerMAC
	pollAP(t, a, ap3, real)
	out := strings.Replace(steerRead(-91, 900, true, true), "connected time:", "inactive time:\t"+strconv.Itoa(300000)+" ms\n\tconnected time:", 1)
	steerPlan(t, a, ap1, out, time.Now())
	steerPlan(t, a, ap1, out, time.Now())
	var n int
	var reason string
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*), MIN(reason) FROM wifi_steer_log`).Scan(&n, &reason); err != nil {
		t.Fatal(err)
	}
	if n != 1 || reason != steerLeftoverReason {
		t.Fatalf("%d entries, %q", n, reason)
	}
}

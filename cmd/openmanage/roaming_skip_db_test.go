package main

import (
	"context"
	"testing"
	"time"
)

func has(rep advisorReport, code string) bool {
	for _, s := range rep.Suggestions {
		if s.Code == code {
			return true
		}
	}
	return false
}

// History on a network marked "Never add roaming" gives no roaming findings, and the same
// history does while the network is not marked. Needs OPENMANAGE_TEST_DATABASE_URL.
func TestRoamingFindingsSkipExcludedNetwork(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	p := phone(7)
	p.SSID = "Guest"
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{p}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	// Three separate hours: weak on AP1 (Guest) while AP2 hears the client well.
	for h := 1; h <= 3; h++ {
		at := now.Add(-time.Duration(h) * time.Hour)
		for range 2 {
			if err := a.applySignalPoll(ctx, ids["AP1"], []signalObs{{MAC: p.MAC, SSID: "Guest", Signal: -82, Connected: true, Source: "hostapd"}}, at); err != nil {
				t.Fatal(err)
			}
			if err := a.applySignalPoll(ctx, ids["AP2"], []signalObs{{MAC: p.MAC, Signal: -55, Source: "usteer"}}, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	analyze := func() advisorReport {
		in, err := a.loadAdvisorInput(ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		return analyzeAdvisor(in, now)
	}
	if !has(analyze(), "sticky_clients") {
		t.Fatal("expected a sticky finding before the network is marked")
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_roaming_excluded(ssid) VALUES('Guest')`); err != nil {
		t.Fatal(err)
	}
	if has(analyze(), "sticky_clients") {
		t.Fatal("a marked network must give no sticky finding")
	}
	// Rows stored before network names were kept follow the client's current network.
	if _, err := a.db.Exec(ctx, `UPDATE wifi_signal_hourly SET ssid=NULL`); err != nil {
		t.Fatal(err)
	}
	if has(analyze(), "sticky_clients") {
		t.Fatal("unnamed history of a client on a marked network must be skipped")
	}
	if _, err := a.db.Exec(ctx, `UPDATE wifi_client_state SET ssid='Home'`); err != nil {
		t.Fatal(err)
	}
	if !has(analyze(), "sticky_clients") {
		t.Fatal("the same client on another network must be judged again")
	}
}

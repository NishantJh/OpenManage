package main

import (
	"context"
	"testing"
)

func TestWifiBandChannel(t *testing.T) {
	for _, tc := range []struct {
		freq    int
		band    string
		channel int
	}{
		{2412, "2.4 GHz", 1}, {2437, "2.4 GHz", 6}, {2484, "2.4 GHz", 14},
		{5180, "5 GHz", 36}, {5520, "5 GHz", 104}, {5825, "5 GHz", 165},
		{5935, "6 GHz", 2}, {5955, "6 GHz", 1}, {6115, "6 GHz", 33},
		{0, "", 0}, {60480, "", 0},
	} {
		if band, ch := wifiBandChannel(tc.freq); band != tc.band || ch != tc.channel {
			t.Errorf("wifiBandChannel(%d) = %q %d, want %q %d", tc.freq, band, ch, tc.band, tc.channel)
		}
	}
}

func TestParseWifiClientsReadsFrequency(t *testing.T) {
	got := parseWifiClients("@@ hostapd.phy1-ap0\n{\"freq\":5180,\"clients\":{\"de:ad:be:ef:00:01\":{\"assoc\":true}}}\n" +
		"@@ hostapd.phy0-ap0\n{\"clients\":{\"de:ad:be:ef:00:02\":{\"assoc\":true}}}\n")
	if len(got) != 2 || got[0].Freq != 5180 || got[1].Freq != 0 {
		t.Fatalf("clients = %+v", got)
	}
}

// The channel is the one hostapd reported with the client, follows a channel change and is
// left out as soon as the reading is too old to be trusted.
func TestWifiClientsShowCurrentChannel(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	c := phone(1)
	poll := func(freq int) wifiClientView {
		t.Helper()
		c.Freq = freq
		if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{c}); err != nil {
			t.Fatal(err)
		}
		return wifiClientsByMAC(t, a)[maskMAC(c.MAC)]
	}
	version := func() (v int64) {
		t.Helper()
		if err := a.db.QueryRow(ctx, `SELECT state_version FROM device_state_meta WHERE id=1`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := poll(5520); v.Band != "5 GHz" || v.Channel != 104 {
		t.Fatalf("got %q %d, want 5 GHz 104", v.Band, v.Channel)
	}
	before := version()
	if v := poll(5180); v.Channel != 36 {
		t.Fatalf("after a channel change got %d, want 36", v.Channel)
	}
	if version() == before {
		t.Fatal("a channel change must move the state version so open pages re-read")
	}
	if _, err := a.db.Exec(ctx, `UPDATE wifi_client_state SET last_seen = NOW() - INTERVAL '1 hour'`); err != nil {
		t.Fatal(err)
	}
	if v := wifiClientsByMAC(t, a)[maskMAC(c.MAC)]; v.Band != "" || v.Channel != 0 {
		t.Fatalf("stale reading still shows %q %d", v.Band, v.Channel)
	}
}

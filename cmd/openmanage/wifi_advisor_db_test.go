package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Each poll adds one sample to the client's hourly row per AP; min, max, count and the
// histogram median follow, and a client that is not tracked gets no row.
func TestSignalHourlyAggregation(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	p := phone(21)
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{p}); err != nil {
		t.Fatal(err)
	}
	hour := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	for i, dbm := range []int{-60, -70, -64, -90} {
		obs := []signalObs{{MAC: p.MAC, Signal: dbm, Connected: i < 3, Source: "hostapd"}, {MAC: "02:00:00:00:00:99", Signal: -50, Source: "usteer"}}
		if err := a.applySignalPoll(ctx, ids["AP1"], obs, hour.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	// The next hour starts a new row; another AP has its own.
	if err := a.applySignalPoll(ctx, ids["AP1"], []signalObs{{MAC: p.MAC, Signal: -55, Connected: true, Source: "hostapd"}}, hour.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := a.applySignalPoll(ctx, ids["AP2"], []signalObs{{MAC: p.MAC, Signal: -45, Source: "usteer"}}, hour); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_signal_hourly`).Scan(&rows); err != nil || rows != 3 {
		t.Fatalf("rows %d err %v (passers-by must not be summarised)", rows, err)
	}
	in, err := a.loadAdvisorInput(ctx, hour.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var first *advisorHour
	for i := range in.Hours {
		if in.Hours[i].DeviceID == ids["AP1"] && in.Hours[i].Hour.Equal(hour) {
			first = &in.Hours[i]
		}
	}
	if first == nil {
		t.Fatalf("hour row missing: %+v", in.Hours)
	}
	s := first.Stats
	if s.Samples != 4 || s.Connected != 3 || s.Min != -90 || s.Max != -60 {
		t.Fatalf("summary: %+v", s)
	}
	// Sorted -90 -70 -64 -60: lower median -70 (bucket -70..-69).
	if m := s.median(); m < -71 || m > -69 {
		t.Fatalf("median %v", m)
	}
	var sum int
	for _, n := range s.Hist {
		sum += n
	}
	if sum != 4 {
		t.Fatalf("histogram holds %d samples", sum)
	}
	// Clearing the client removes its summaries (foreign key).
	if _, err := a.db.Exec(ctx, `DELETE FROM wifi_clients`); err != nil {
		t.Fatal(err)
	}
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_signal_hourly`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("rows after clear: %d %v", rows, err)
	}
}

// Rows older than 30 days are purged with the roaming history; newer ones stay.
func TestSignalHourlyRetention(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	p := phone(22)
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{p}); err != nil {
		t.Fatal(err)
	}
	old, recent := time.Now().Add(-31*24*time.Hour), time.Now().Add(-29*24*time.Hour)
	for _, at := range []time.Time{old, recent} {
		if err := a.applySignalPoll(ctx, ids["AP1"], []signalObs{{MAC: p.MAC, Signal: -60, Connected: true, Source: "hostapd"}}, at); err != nil {
			t.Fatal(err)
		}
	}
	a.pruneWifiClients(ctx)
	var n int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_signal_hourly`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("after prune %d rows, err %v", n, err)
	}
}

// The advisor endpoint, end to end: a sticky client, a ping-pong pair and a channel clash from a
// stored snapshot-free input; the JSON carries masked hints and AP names, never a MAC.
func TestWifiAdvisorEndpoint(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	p := phone(23)
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{p}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE wifi_clients SET label='Alex phone'`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for h := 1; h <= 4; h++ {
		for m := 0; m < 3; m++ {
			at := now.Add(-time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
			if err := a.applySignalPoll(ctx, ids["AP1"], []signalObs{{MAC: p.MAC, Signal: -82, Connected: true, Source: "hostapd"}}, at); err != nil {
				t.Fatal(err)
			}
			if err := a.applySignalPoll(ctx, ids["AP2"], []signalObs{{MAC: p.MAC, Signal: -58, Source: "usteer"}}, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := 0; i < 4; i++ { // A to B to A to B to A
		from, to := ids["AP1"], ids["AP2"]
		if i%2 == 1 {
			from, to = to, from
		}
		if _, err := a.db.Exec(ctx, `INSERT INTO wifi_client_events(client_key,kind,from_device_id,to_device_id,at)
			SELECT client_key,'roam',$1,$2,$3 FROM wifi_clients`, from, to, now.Add(-time.Duration(30-5*i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	a.wifiAdvisor(rec, httptest.NewRequest(http.MethodGet, "/api/wifi/advisor", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body)
	}
	var rep advisorReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	sticky, bounce := findCode(rep, "sticky_clients"), findCode(rep, "ping_pong")
	if len(sticky) != 1 || len(bounce) != 1 {
		t.Fatalf("suggestions: %s", rec.Body)
	}
	c := sticky[0].Evidence.Clients
	if len(c) != 1 || c[0].Label != "Alex phone" || c[0].MACHint != maskMAC(p.MAC) || len(c[0].ID) != 64 {
		t.Fatalf("client refs: %+v", c)
	}
	if strings.Join(sticky[0].Devices, ",") != "AP1,AP2" {
		t.Fatalf("devices: %v", sticky[0].Devices)
	}
	if strings.Contains(strings.ToLower(rec.Body.String()), strings.ToLower(p.MAC)) {
		t.Fatalf("response leaks the MAC: %s", rec.Body)
	}
}

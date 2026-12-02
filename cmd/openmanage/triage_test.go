package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeTriageSession struct {
	results map[string]operationResult
}

func (f fakeTriageSession) run(op operation) operationResult {
	if r, ok := f.results[op.Name]; ok {
		return r
	}
	return operationResult{Name: op.Name, Status: "error"}
}

const routeWithDefault = `{"interface":[
 {"interface":"lan","up":true,"route":[{"target":"192.168.1.0","mask":24}]},
 {"interface":"wan","up":true,"device":"eth1","route":[{"target":"0.0.0.0","mask":0,"nexthop":"192.168.1.1"}]}
]}`

const routeWithoutDefault = `{"interface":[
 {"interface":"lan","up":true,"route":[{"target":"192.168.1.0","mask":24}]},
 {"interface":"wan","up":false,"route":[{"target":"0.0.0.0","mask":0}]}
]}`

func TestParseDefaultRoute(t *testing.T) {
	t.Parallel()
	got, err := parseDefaultRoute(routeWithDefault)
	if err != nil || !got.Found || got.Iface != "wan" {
		t.Fatalf("default route = %+v, %v", got, err)
	}
	got, err = parseDefaultRoute(routeWithoutDefault)
	if err != nil || got.Found {
		t.Fatalf("down interface route = %+v, %v", got, err)
	}
	if _, err := parseDefaultRoute("not json"); err == nil {
		t.Fatal("bad JSON was accepted")
	}
}

func TestZeroPacketLoss(t *testing.T) {
	t.Parallel()
	ok := "PING 1.1.1.1 (1.1.1.1): 56 data bytes\n3 packets transmitted, 3 packets received, 0% packet loss\n"
	if !zeroPacketLoss(ok) {
		t.Fatal("zero loss was rejected")
	}
	bad := "3 packets transmitted, 2 packets received, 33% packet loss"
	if zeroPacketLoss(bad) {
		t.Fatal("loss was accepted")
	}
	if zeroPacketLoss("no summary") {
		t.Fatal("missing summary was accepted")
	}
}

func TestDNSAnswered(t *testing.T) {
	t.Parallel()
	good := operationResult{Status: "ok", Output: "Server:\t\t127.0.0.1\nAddress:\t127.0.0.1:53\n\nName:\tone.one.one.one\nAddress 1: 1.1.1.1\n"}
	if !dnsAnswered(good) {
		t.Fatal("a resolved answer was rejected")
	}
	for _, bad := range []operationResult{
		{Status: "error", Output: "Name: one.one.one.one\nAddress 1: 1.1.1.1"},
		{Status: "ok", Output: "*** Can't resolve one.one.one.one"},
		{Status: "ok", Output: "** server can't find one.one.one.one: NXDOMAIN"},
		{Status: "ok", Output: "Server: 127.0.0.1\nAddress: 127.0.0.1:53\n"},
		{Status: "ok", Output: "Server: 127.0.0.1\nAddress: 127.0.0.1:53\n\n;; connection timed out; no servers could be reached\n"},
		{Status: "ok", Output: "Server: 127.0.0.1\nAddress: 127.0.0.1:53\n\nName:\tone.one.one.one\n"},
	} {
		if dnsAnswered(bad) {
			t.Fatalf("bad answer accepted: %q", bad.Output)
		}
	}
}

func TestInternetDownVerdict(t *testing.T) {
	t.Parallel()
	found := triageDefaultRoute{Checked: true, Found: true, Iface: "wan"}
	missing := triageDefaultRoute{Checked: true}
	cases := []struct {
		name  string
		route triageDefaultRoute
		ping  bool
		dns   bool
		code  string
	}{
		{"working", found, true, true, "internet_ok"},
		{"working despite empty route", missing, true, true, "internet_ok"},
		{"no route", missing, false, false, "no_route"},
		{"no internet", found, false, false, "no_internet"},
		{"dns only failing", found, true, false, "dns_failing"},
		{"ping only failing", found, false, true, "partial_internet"},
	}
	for _, tc := range cases {
		if got := internetDownVerdict(tc.route, tc.ping, tc.dns); got.Code != tc.code {
			t.Errorf("%s: code = %q, want %q", tc.name, got.Code, tc.code)
		}
	}
	if got := internetDownVerdict(found, false, false); got.Action == nil {
		t.Error("a failed check should offer a next step")
	}
	if got := internetDownVerdict(found, true, true); got.Severity != "note" {
		t.Errorf("working internet severity = %q", got.Severity)
	}
}

func TestRunInternetDownChecksReportsSteps(t *testing.T) {
	t.Parallel()
	session := fakeTriageSession{results: map[string]operationResult{
		opTriageRouteDump.Name: {Status: "ok", Output: routeWithDefault},
		opTriagePing.Name:      {Status: "ok", Output: "3 packets transmitted, 3 received, 0% packet loss"},
		opTriageDNS.Name:       {Status: "ok", Output: "Name: one.one.one.one\nAddress 1: 1.1.1.1"},
	}}
	steps := map[string]string{}
	verdict := runInternetDownChecks(context.Background(), session, func(key, status, _ string) {
		steps[key] = steps[key] + status + ","
	})
	if verdict.Code != "internet_ok" {
		t.Fatalf("verdict = %+v", verdict)
	}
	for _, key := range []string{"route", "ping", "dns"} {
		if !strings.HasSuffix(steps[key], "ok,") {
			t.Fatalf("step %s = %q", key, steps[key])
		}
	}
}

func TestRunInternetDownChecksFailure(t *testing.T) {
	t.Parallel()
	session := fakeTriageSession{results: map[string]operationResult{
		opTriageRouteDump.Name: {Status: "ok", Output: routeWithoutDefault},
		opTriagePing.Name:      {Status: "error", Error: "unreachable"},
		opTriageDNS.Name:       {Status: "error", Error: "unreachable"},
	}}
	verdict := runInternetDownChecks(context.Background(), session, func(string, string, string) {})
	if verdict.Code != "no_route" {
		t.Fatalf("verdict = %+v", verdict)
	}
}

func TestRunInternetDownChecksRunOutOfTime(t *testing.T) {
	t.Parallel()
	session := fakeTriageSession{results: map[string]operationResult{
		opTriageRouteDump.Name: {Status: "ok", Output: routeWithDefault},
		opTriagePing.Name:      {Status: "ok", Output: "3 packets transmitted, 3 received, 0% packet loss"},
		opTriageDNS.Name:       {Status: "ok", Output: "Name: one.one.one.one\nAddress 1: 1.1.1.1"},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	verdict := runInternetDownChecks(ctx, session, func(string, string, string) {})
	if verdict.Code != "inconclusive" || verdict.Severity != "note" {
		t.Fatalf("verdict = %+v", verdict)
	}
}

func TestDeviceMissingVerdict(t *testing.T) {
	t.Parallel()
	ok := deviceMissingVerdict("Hall AP", true)
	if ok.Code != "device_reachable" || !strings.Contains(ok.Text, "Hall AP") {
		t.Fatalf("reachable = %+v", ok)
	}
	bad := deviceMissingVerdict("Hall AP", false)
	if bad.Code != "device_unreachable" || !strings.Contains(bad.Text, "power") || !strings.Contains(bad.Text, "cable") {
		t.Fatalf("unreachable = %+v", bad)
	}
}

func TestWifiDropsVerdict(t *testing.T) {
	t.Parallel()
	now := time.Now()
	clean := wifiDropsVerdict(nil, now)
	if clean.Code != "wifi_ok" || clean.Severity != "note" {
		t.Fatalf("clean = %+v", clean)
	}
	one := wifiDropsVerdict([]homeWifiTrouble{{
		Label: "Pixel",
		Verdicts: []diagVerdict{
			{Code: "many_drops", Severity: "warning"},
			{Code: "ping_pong", Severity: "note"},
		},
	}}, now)
	if one.Code != "wifi_trouble" || one.Severity != "warning" {
		t.Fatalf("one = %+v", one)
	}
	if !strings.Contains(one.Text, "Pixel") || !strings.Contains(one.Text, "dropped and reconnected often") || !strings.Contains(one.Text, "moved back and forth") {
		t.Fatalf("one text = %q", one.Text)
	}
	two := wifiDropsVerdict([]homeWifiTrouble{
		{Label: "Pixel", Verdicts: []diagVerdict{{Code: "ping_pong", Severity: "note"}}},
		{Label: "TV", Verdicts: []diagVerdict{{Code: "weak_signal", Severity: "warning"}}},
	}, now)
	if !strings.Contains(two.Text, "Pixel (moved back and forth") || !strings.Contains(two.Text, "TV (had weak signal") || two.Severity != "warning" {
		t.Fatalf("two = %+v", two)
	}
	many := []homeWifiTrouble{}
	for _, name := range []string{"A", "B", "C", "D"} {
		many = append(many, homeWifiTrouble{Label: name, Verdicts: []diagVerdict{{Code: "ping_pong", Severity: "note"}}})
	}
	got := wifiDropsVerdict(many, now)
	if !strings.HasPrefix(got.Text, "A (") || !strings.Contains(got.Text, "C (") || !strings.Contains(got.Text, "and 1 more had trouble") {
		t.Fatalf("many text = %q", got.Text)
	}
}

func TestDefaultTriageReachRejectsQuickly(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	// A private address that nothing answers on; the deadline, not an answer, ends this.
	if err := defaultTriageReach(ctx, "192.168.255.254"); err == nil {
		t.Fatal("unreachable address reported success")
	}
}

func TestTriageRegistryCopiesOnPut(t *testing.T) {
	t.Parallel()
	rb, _ := triageRunbookByID("wifi_drops")
	now := time.Now()
	view, err := newTriageRun(rb, "", "", now)
	if err != nil {
		t.Fatal(err)
	}
	var reg triageRegistry
	reg.put(view)
	view.Steps[0].Status = "failed"
	view.Steps[0].Detail = "changed by the caller"
	got, ok := reg.get(view.ID, now)
	if !ok || got.Steps[0].Status != "pending" || got.Steps[0].Detail != "" {
		t.Fatalf("registry shared the caller's steps: %+v", got.Steps)
	}
}

func TestTriageRegistryExpires(t *testing.T) {
	t.Parallel()
	rb, _ := triageRunbookByID("wifi_drops")
	now := time.Now()
	view, err := newTriageRun(rb, "", "", now)
	if err != nil {
		t.Fatal(err)
	}
	if view.ID == "" || len(view.Steps) != 2 {
		t.Fatalf("new run = %+v", view)
	}
	var reg triageRegistry
	reg.put(view)
	reg.update(view.ID, now, func(v *triageRunView) { setTriageStep(v, "history", "ok", "read") })
	got, ok := reg.get(view.ID, now.Add(time.Minute))
	if !ok || got.Steps[0].Status != "ok" {
		t.Fatalf("get = %+v, %v", got, ok)
	}
	if _, ok := reg.get(view.ID, now.Add(triageRunTTL+time.Second)); ok {
		t.Fatal("an expired run was returned")
	}
	if len(reg.runs) != 0 {
		t.Fatalf("expired runs left behind: %d", len(reg.runs))
	}
	// A late update after expiry must not resurrect the run.
	reg.update(view.ID, now.Add(triageRunTTL+time.Second), func(v *triageRunView) { v.Status = "done" })
	if len(reg.runs) != 0 {
		t.Fatal("a late update recreated an expired run")
	}
}

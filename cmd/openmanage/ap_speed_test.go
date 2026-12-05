package main

import (
	"strings"
	"testing"
)

func TestParseIperf(t *testing.T) {
	out := `warning line
{"end":{"sum_sent":{"bits_per_second":9.5e8,"retransmits":3},"sum_received":{"bits_per_second":9.4e8}}}`
	mbps, retr, err := parseIperf(out)
	if err != nil || mbps != 940 || retr != 3 {
		t.Fatalf("got %v %v %v", mbps, retr, err)
	}
	if _, _, err := parseIperf(`{"error":"unable to connect to server"}`); err == nil {
		t.Fatal("iperf error must surface")
	}
	if _, _, err := parseIperf("iperf3: not found"); err == nil {
		t.Fatal("no JSON must fail")
	}
	if _, _, err := parseIperf(`{"end":{"sum_received":{"bits_per_second":0}}}`); err == nil {
		t.Fatal("zero traffic must fail")
	}
}

func TestAPSpeedVerdict(t *testing.T) {
	if v := apSpeedVerdict(mediumWifi, 600, 700); v != "great" {
		t.Fatal(v)
	}
	if v := apSpeedVerdict(mediumWifi, 600, 200); v != "good" {
		t.Fatal(v)
	}
	if v := apSpeedVerdict(mediumWifi, 10, 200); v != "slow" {
		t.Fatal(v)
	}
	if v := apSpeedVerdict(mediumCable, 10, 200); v == "slow" || v == "" {
		t.Fatalf("cable slow must hint: %q", v)
	}
}

func TestAPSpeedCheckAndClaim(t *testing.T) {
	if ok, v := parseAPSpeedCheck("installed\niperf 3.17"); !ok || v != "iperf 3.17" {
		t.Fatal(ok, v)
	}
	if ok, _ := parseAPSpeedCheck("missing"); ok {
		t.Fatal("missing")
	}
	if !apSpeedClaim("a", "b") || apSpeedClaim("b", "c") {
		t.Fatal("claim must be exclusive")
	}
	if !apSpeedClaim("c") {
		t.Fatal("failed claim must release c")
	}
	apSpeedRelease("a", "b", "c")
	if !apSpeedClaim("a") {
		t.Fatal("release")
	}
	apSpeedRelease("a")
}

func TestAPSpeedLinkWord(t *testing.T) {
	if linkWord(mediumCable) != "wired" || linkWord(mediumWifiBackhaul) != "wifi" || linkWord("") != "unknown" {
		t.Fatal("link words")
	}
}

// Stock OpenWrt BusyBox has no `timeout` applet (lab L16 502).
func TestAPSpeedCommandsAvoidTimeoutApplet(t *testing.T) {
	for _, op := range apSpeedOperations {
		for _, w := range strings.Fields(strings.NewReplacer("(", " ", ";", " ", "`", " ").Replace(op.command)) {
			if w == "timeout" {
				t.Errorf("%s uses the BusyBox-less timeout applet", op.Name)
			}
		}
	}
	if !strings.Contains(opAPSpeedServe.command, "iperf3 -s -D") {
		t.Error("server must be daemonised (no -1: up and down are two clients)")
	}
}

func TestAPSpeedPathLink(t *testing.T) {
	t.Parallel()
	l := func(ck, c, pk, p, m string) networkLink {
		return networkLink{ChildKind: ck, ChildID: c, ParentKind: pk, ParentID: p, Medium: m}
	}
	links := []networkLink{
		l(linkDevice, "ap1", linkDevice, "router", mediumCable),
		l(linkDevice, "ap2", linkSwitch, "sw", mediumCable),
		l(linkSwitch, "sw", linkDevice, "router", mediumCable),
		l(linkDevice, "ap3", linkDevice, "ap1", mediumWifiBackhaul),
		l(linkDevice, "ap4", linkSwitch, "swA", mediumCable),
		l(linkDevice, "ap5", linkSwitch, "swB", mediumCable),
		l(linkDevice, "ap6", linkSwitch, "swC", mediumWifiBackhaul),
	}
	for _, c := range []struct{ x, y, want string }{
		{"ap1", "router", "wired"}, {"router", "ap1", "wired"}, {"ap2", "router", "wired"},
		{"ap1", "ap2", "wired"}, {"ap3", "router", "wifi"}, {"ap3", "ap2", "wifi"}, {"ap1", "nobody", "unknown"},
		{"ap4", "ap5", "wired"}, {"ap4", "ap6", "unknown"},
	} {
		if got := apSpeedPathLink(links, c.x, c.y); got != c.want {
			t.Errorf("%s-%s: got %s want %s", c.x, c.y, got, c.want)
		}
	}
}

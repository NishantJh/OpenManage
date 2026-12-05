package main

import (
	"strings"
	"testing"
)

func TestDiagnoseWifiFeeds(t *testing.T) {
	mk := func(clock, route, url, dns, fetch string) string {
		return "@@clock\n" + clock + "\n@@route\n" + route + "\n@@url\n" + url + "\n@@dns\n" + dns + "\n@@fetch\n" + fetch + "\n"
	}
	const u = "https://downloads.openwrt.org/releases/24.10.0/packages/x/base/packages.adb"
	cases := map[string]struct{ out, kind string }{
		"no route":  {mk("2026", "no", u, "fail", "dns"), "no_route"},
		"dns":       {mk("2026", "yes", u, "fail", "dns"), "dns"},
		"404":       {mk("2026", "yes", u, "ok", "404"), "url"},
		"clock":     {mk("1970", "yes", u, "ok", "tls"), "clock"},
		"tls":       {mk("2026", "yes", u, "ok", "tls"), "tls"},
		"no feed":   {mk("2026", "yes", "", "none", "nofeed"), "no_feed"},
		"reachable": {mk("2026", "yes", u, "ok", "ok"), "transient"},
		"unknown":   {mk("2026", "yes", u, "ok", "fail"), "unreachable"},
		"garbage":   {"", "unreachable"},
	}
	for name, c := range cases {
		got := diagnoseWifiFeeds(c.out)
		if got.Kind != c.kind {
			t.Errorf("%s: kind %q, want %q", name, got.Kind, c.kind)
		}
		if msg := wifiFeedProblem(got, "apk", "24.10.0"); !strings.HasSuffix(msg, ".") {
			t.Errorf("%s: message must end in a period: %q", name, msg)
		}
	}
	if h := diagnoseWifiFeeds(mk("2026", "yes", u, "ok", "404")).Host; h != "downloads.openwrt.org" {
		t.Errorf("host %q", h)
	}
}

package main

import "testing"

func TestParseDNSRedirects(t *testing.T) {
	const router = "192.168.1.1"
	for _, c := range []struct {
		name, out string
		want      interceptCause
	}{
		{"cannot read", "", interceptCause{}},
		{"no rule", "@@ok\nchain dstnat_lan {\n", interceptCause{Cause: interceptBeyond}},
		{"fw4 redirect", "@@ok\n\tchain dstnat_lan {\n\t\tmeta nfproto ipv4 tcp dport 53 counter redirect to :53 comment \"!fw4: DNS\"\n", interceptCause{Cause: interceptRouter}},
		{"set of ports", "@@ok\nchain prerouting {\nudp dport { 53, 853 } redirect to :5353\n", interceptCause{Cause: interceptRouter}},
		{"other box", "@@ok\nchain dstnat_lan {\nudp dport 53 counter dnat ip to 192.168.1.5:53\n", interceptCause{Cause: interceptRouter, To: "192.168.1.5"}},
		{"iptables", "@@ok\n-A zone_lan_prerouting -p udp -m udp --dport 53 -j REDIRECT --to-ports 53\n", interceptCause{Cause: interceptRouter}},
		{"forward from the internet", "@@ok\nchain dstnat_wan {\nudp dport 53 dnat to 192.168.1.5:53\n", interceptCause{Cause: interceptBeyond}},
		{"one destination", "@@ok\nchain dstnat_lan {\nip daddr 192.168.1.1 udp dport 53 dnat to 192.168.1.5\n", interceptCause{Cause: interceptBeyond}},
		{"port 5353", "@@ok\nchain dstnat_lan {\nudp dport 5353 redirect to :53\n", interceptCause{Cause: interceptBeyond}},
		{"block, not takeover", "@@ok\nchain forward_lan {\nudp dport 53 drop\n", interceptCause{Cause: interceptBeyond}},
	} {
		if got := parseDNSRedirects(c.out, router); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

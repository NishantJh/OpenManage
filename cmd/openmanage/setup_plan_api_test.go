package main

import "testing"

func TestPickRouterAddressUsesApSubnet(t *testing.T) {
	routers := []string{"192.168.1.1", "192.168.2.1"}
	cfg := uciConfig{"network.lan.ipaddr": "192.168.2.3/24", "network.lan.gateway": "192.168.2.1"}
	if got := pickRouterAddress(cfg, "192.168.2.3", routers); got != "192.168.2.1" {
		t.Fatalf("got %q", got)
	}
	// No router in the subnet and no gateway there: ask, never use a router from another subnet.
	if got := pickRouterAddress(uciConfig{"network.lan.ipaddr": "10.0.0.5/24"}, "10.0.0.5", routers); got != "" {
		t.Fatalf("got %q", got)
	}
	// Own gateway in the subnet wins when no router is enrolled there.
	if got := pickRouterAddress(uciConfig{"network.lan.ipaddr": "10.0.0.5/24", "network.lan.gateway": "10.0.0.1"}, "", routers); got != "10.0.0.1" {
		t.Fatalf("got %q", got)
	}
}

func TestPickRouterAddressNewPrefixWins(t *testing.T) {
	cfg := uciConfig{"network.lan.ipaddr": "10.0.5.3/16"}
	// Old /16 would reach 10.0.1.1; the new /24 must not.
	if got := pickRouterAddress(cfg, "10.0.5.9/24", []string{"10.0.1.1"}); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := pickRouterAddress(cfg, "10.0.5.9/24", []string{"10.0.5.1"}); got != "10.0.5.1" {
		t.Fatalf("got %q", got)
	}
}

func TestApNetworkKeepsPrefix(t *testing.T) {
	cfg := uciConfig{"network.lan.ipaddr": "192.168.2.3/24", "system.@system[0].hostname": "x"}
	p := buildSetupPlan(setupRoleAP, cfg, 1, setupAnswers{Address: "192.168.2.3", GatewayDNS: "192.168.2.1", Name: "x"})
	for _, it := range p.Items {
		if it.Key == "network.lan.ipaddr" {
			t.Fatalf("unchanged address must not be in the plan: %+v", it)
		}
	}
	p = buildSetupPlan(setupRoleAP, cfg, 1, setupAnswers{Address: "192.168.2.9", GatewayDNS: "192.168.2.1", Name: "x"})
	for _, it := range p.Items {
		if it.Key == "network.lan.ipaddr" && it.After != "192.168.2.9/24" {
			t.Fatalf("prefix dropped: %+v", it)
		}
	}
}

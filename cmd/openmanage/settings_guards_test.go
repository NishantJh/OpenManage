package main

import "testing"

func TestAPDHCPGuard(t *testing.T) {
	pool := []configBatchItem{{Setting: "dhcp.lan.start", NewValue: "100"}, {Setting: "dhcp.lan.limit", NewValue: "50"}}
	if apDHCPGuard("access_point", false, pool) == "" {
		t.Fatal("an AP that is not the DHCP host must not change pool allocation")
	}
	if apDHCPGuard("access_point", true, pool) != "" {
		t.Fatal("the DHCP host may change its pools even with the AP role")
	}
	if apDHCPGuard("router", false, pool) != "" {
		t.Fatal("a router may change its pools")
	}
	if apDHCPGuard("access_point", false, []configBatchItem{{Setting: "dhcp.lan.ignore", NewValue: "1"}}) != "" {
		t.Fatal("an AP must still be able to switch its own DHCP off")
	}
	if apDHCPGuard("access_point", false, []configBatchItem{{Setting: "dhcp.lan.ignore", NewValue: "0"}}) == "" {
		t.Fatal("an AP must not switch its DHCP server on")
	}
	if apDHCPGuard("access_point", false, []configBatchItem{{Setting: "dhcp.lan.ignore", Remove: true}}) == "" {
		t.Fatal("removing ignore must not enable DHCP on an AP")
	}
	if apDHCPGuard("access_point", true, []configBatchItem{{Setting: "dhcp.lan.ignore", NewValue: "0"}}) != "" {
		t.Fatal("the DHCP host may switch its server on")
	}
	if apDHCPGuard("access_point", false, []configBatchItem{{Setting: "dhcp.lan.leasetime", NewValue: "12h"}}) != "" {
		t.Fatal("a lease time does not allocate addresses and must stay allowed")
	}
}

func TestUnicastInSubnet(t *testing.T) {
	if unicastInSubnet("192.168.1.2", "255.255.255.0") != "" {
		t.Fatal("a normal host address was rejected")
	}
	if unicastInSubnet("192.168.1.0", "255.255.255.0") == "" {
		t.Fatal("the network address was accepted")
	}
	if unicastInSubnet("192.168.1.255", "255.255.255.0") == "" {
		t.Fatal("the broadcast address was accepted")
	}
	if unicastInSubnet("192.168.1.2", "") != "" {
		t.Fatal("a missing mask must skip the check rather than guess")
	}
}

func TestDHCPPoolRangeGuard(t *testing.T) {
	cfg := uciConfig{
		"dhcp.lan":            "dhcp",
		"dhcp.lan.interface":  "lan",
		"dhcp.lan.start":      "100",
		"dhcp.lan.limit":      "50",
		"network.lan":         "interface",
		"network.lan.ipaddr":  "192.168.1.1",
		"network.lan.netmask": "255.255.255.0",
	}
	if msg := dhcpPoolRangeGuard(cfg, []configBatchItem{{Setting: "dhcp.lan.limit", NewValue: "50"}}); msg != "" {
		t.Fatalf("a pool inside the subnet was rejected: %s", msg)
	}
	if msg := dhcpPoolRangeGuard(cfg, []configBatchItem{{Setting: "dhcp.lan.start", NewValue: "250"}}); msg == "" {
		t.Fatal("a pool past the broadcast address was accepted")
	}
	if msg := dhcpPoolRangeGuard(cfg, []configBatchItem{{Setting: "dhcp.lan.start", NewValue: "1"}}); msg == "" {
		t.Fatal("a pool that includes the router address was accepted")
	}
}

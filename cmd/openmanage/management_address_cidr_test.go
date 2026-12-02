package main

import "testing"

// Real OpenWrt 25.12 AP: network.lan.ipaddr holds a CIDR and there is no netmask option.
var cidrAPConfig = uciConfig{
	"network.lan":         "interface",
	"network.lan.proto":   "static",
	"network.lan.device":  "br-lan",
	"network.lan.ipaddr":  "192.168.2.3/24",
	"network.lan.gateway": "192.168.2.1",
}

func TestWithOldPrefix(t *testing.T) {
	t.Parallel()
	cases := []struct{ old, in, want, msg string }{
		{"192.168.2.3/24", "192.168.2.50", "192.168.2.50/24", ""},
		{"192.168.2.3/24", "192.168.2.50/24", "192.168.2.50/24", ""},
		{"192.168.2.3/24", "10.0.0.5/16", "10.0.0.5/16", ""},
		{"192.168.2.3/16", "192.168.9.9", "192.168.9.9/16", ""},
		{"192.168.2.3", "192.168.2.50", "192.168.2.50", ""},
		{"192.168.2.3/24", "192.168.2.50/33", "", "the address must look like 192.168.2.50 or 192.168.2.50/24"},
		{"192.168.2.3/24", "192.168.2.50/2", "", "the prefix must be between /8 and /30"},
		{"192.168.2.3/24\n10.1.1.3/24", "192.168.2.50", "", "this device has more than one address on this interface; change it on the device for now"},
	}
	for _, c := range cases {
		got, msg := withOldPrefix(c.old, c.in)
		if got != c.want || msg != c.msg {
			t.Errorf("withOldPrefix(%q,%q)=%q,%q want %q,%q", c.old, c.in, got, msg, c.want, c.msg)
		}
	}
}

func TestCIDRManagementMove(t *testing.T) {
	t.Parallel()
	if !interfaceIsManagement(cidrAPConfig, "lan", "192.168.2.3") {
		t.Fatal("CIDR lan must carry the management address")
	}
	merged, _ := withOldPrefix(cidrAPConfig["network.lan.ipaddr"], "192.168.2.50")
	items := []configBatchItem{{Setting: "network.lan.ipaddr", OldValue: "192.168.2.3/24", NewValue: merged}}
	move := batchManagementMove(cidrAPConfig, "192.168.2.3", items)
	if move == nil || move.From != "192.168.2.3" || move.To != "192.168.2.50" {
		t.Fatalf("move = %+v", move)
	}
	// Same address with the prefix is not a move.
	items[0].NewValue = "192.168.2.3/24"
	if batchManagementMove(cidrAPConfig, "192.168.2.3", items) != nil {
		t.Fatal("same address must not move")
	}
}

func TestCIDRUnsafeAddressesStillRefused(t *testing.T) {
	t.Parallel()
	_, mask := splitCIDR("192.168.2.0/24")
	if mask != "255.255.255.0" {
		t.Fatalf("mask = %q", mask)
	}
	if unicastInSubnet("192.168.2.0", mask) == "" || unicastInSubnet("192.168.2.255", mask) == "" {
		t.Fatal("network and broadcast must be refused")
	}
	if unicastInSubnet("192.168.2.50", mask) != "" {
		t.Fatal("host address must pass")
	}
	if isPrivateDeviceIP("8.8.8.8") {
		t.Fatal("public address must be refused")
	}
}

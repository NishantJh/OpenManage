package vlanplan

import (
	"net"
	"testing"
)

func TestStaticIPv4(t *testing.T) {
	cases := []struct {
		name, addr, mask, router, cidr string
		ok                             bool
	}{
		{"netmask", "192.168.1.1", "255.255.255.0", "192.168.1.1", "192.168.1.0/24", true},
		{"prefix", "10.0.0.1/16", "", "10.0.0.1", "10.0.0.0/16", true},
		{"no mask", "192.168.1.1", "", "", "", false},
		{"bad mask", "192.168.1.1", "255.0.255.0", "", "", false},
		{"loopback", "127.0.0.1", "255.0.0.0", "", "", false},
		{"ipv6", "::1", "", "", "", false},
		{"bad address", "nonsense", "255.255.255.0", "", "", false},
	}
	for _, c := range cases {
		router, cidr, ok := staticIPv4(c.addr, c.mask)
		if ok != c.ok || router != c.router || cidr != c.cidr {
			t.Errorf("%s: got (%q, %q, %v), want (%q, %q, %v)", c.name, router, cidr, ok, c.router, c.cidr, c.ok)
		}
	}
}

func TestLanSubnets(t *testing.T) {
	cfg := Config{
		"network.lan":            "interface",
		"network.lan.proto":      "static",
		"network.lan.ipaddr":     "192.168.1.1",
		"network.lan.netmask":    "255.255.255.0",
		"network.wan":            "interface",
		"network.wan.proto":      "dhcp",
		"network.wan.ipaddr":     "203.0.113.2",
		"network.wan.netmask":    "255.255.255.0",
		"network.multi":          "interface",
		"network.multi.proto":    "static",
		"network.multi.ipaddr":   "10.1.0.1\n10.2.0.1",
		"network.multi.netmask":  "255.255.255.0",
		"network.loop":           "interface",
		"network.loop.proto":     "static",
		"network.loop.ipaddr":    "127.0.0.1",
		"network.loop.netmask":   "255.0.0.0",
		"network.notaninterface": "device",
	}
	got := lanSubnets(cfg)
	want := []lanSubnet{
		{Interface: "lan", Router: "192.168.1.1", CIDR: "192.168.1.0/24"},
		{Interface: "multi", Router: "10.1.0.1", CIDR: "10.1.0.0/24"},
		{Interface: "multi", Router: "10.2.0.1", CIDR: "10.2.0.0/24"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d subnets: %+v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("subnet %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseBridgeVLANPorts(t *testing.T) {
	got := ParseBridgeVLANPorts("lan3:u lan1:u* lan2:t bad!port:u")
	want := []PortMode{
		{Port: "lan1", PVID: true},
		{Port: "lan2", Tagged: true},
		{Port: "lan3"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("port %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestValidVLANID(t *testing.T) {
	for _, c := range []struct {
		id int
		ok bool
	}{{0, false}, {1, true}, {4094, true}, {4095, false}} {
		if ValidVLANID(c.id) != c.ok {
			t.Errorf("ValidVLANID(%d) = %v, want %v", c.id, ValidVLANID(c.id), c.ok)
		}
	}
}

func TestDHCPPool(t *testing.T) {
	cases := []struct {
		cidr        string
		start, size int
	}{
		{"192.168.1.0/24", 100, 100},
		{"192.168.1.0/29", 2, 2},
		{"192.168.1.0/30", 2, 0},
	}
	for _, c := range cases {
		_, n, err := net.ParseCIDR(c.cidr)
		if err != nil {
			t.Fatal(err)
		}
		start, size := DHCPPool(n)
		if start != c.start || size != c.size {
			t.Errorf("%s: got (%d, %d), want (%d, %d)", c.cidr, start, size, c.start, c.size)
		}
	}
}

func TestFirstHostAndZoneBlocksValue(t *testing.T) {
	_, n, err := net.ParseCIDR("192.168.20.0/24")
	if err != nil {
		t.Fatal(err)
	}
	if got := FirstHost(n); got != "192.168.20.1" {
		t.Errorf("first host = %q", got)
	}
	for _, c := range []struct {
		value string
		ok    bool
	}{{"", true}, {"reject", true}, {"DROP", true}, {"ACCEPT", false}} {
		if ZoneBlocksValue(c.value) != c.ok {
			t.Errorf("ZoneBlocksValue(%q) = %v, want %v", c.value, ZoneBlocksValue(c.value), c.ok)
		}
	}
}

func TestLANSubnetForms(t *testing.T) {
	cases := map[string]Config{
		"netmask": {"network.lan": "interface", "network.lan.ipaddr": "192.168.2.3", "network.lan.netmask": "255.255.255.0"},
		"cidr":    {"network.lan": "interface", "network.lan.ipaddr": "192.168.2.3/24"},
		"list":    {"network.lan": "interface", "network.lan.ipaddr": "192.168.2.3/24\n10.0.0.1/8"},
	}
	for name, cfg := range cases {
		n := LANSubnet(cfg)
		if n == nil || n.String() != "192.168.2.0/24" {
			t.Errorf("%s: got %v", name, n)
		}
	}
	if LANSubnet(Config{"network.lan": "interface", "network.lan.ipaddr": "192.168.2.3"}) != nil {
		t.Error("no mask should be nil")
	}
}

func TestPinMovedDHCPClientsRefusesDUID(t *testing.T) {
	cfg := Config{"network.lan.proto": "dhcp", "network.globals.dhcp_default_duid": "0004abcd"}
	if pinMovedDHCPClients(cfg, []string{"lan"}, "aa:bb:cc:00:11:22", false) == "" {
		t.Fatal("DUID client must be refused")
	}
	cfg = Config{"network.lan.proto": "dhcp"}
	if pinMovedDHCPClients(cfg, []string{"lan"}, "aa:bb:cc:00:11:22", false) != "" || cfg["network.lan.clientid"] != "01aabbcc001122" {
		t.Fatalf("plain client must be pinned: %v", cfg)
	}
}

func TestPinMovedDHCPClientsReservedDUID(t *testing.T) {
	cfg := Config{"network.lan.proto": "dhcp", "network.globals.dhcp_default_duid": "0004abcd"}
	if msg := pinMovedDHCPClients(cfg, []string{"lan"}, "aa:bb:cc:00:11:22", true); msg != "" {
		t.Fatalf("reserved DUID client must pass: %s", msg)
	}
	if cfg["network.lan.macaddr"] != "aa:bb:cc:00:11:22" || cfg["network.lan.clientid"] != "" {
		t.Fatalf("pin must keep the MAC and no client id: %v", cfg)
	}
}

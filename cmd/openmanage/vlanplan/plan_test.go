package vlanplan

import (
	"net"
	"reflect"
	"testing"
)

func TestFindVLANPreset(t *testing.T) {
	for _, key := range []string{"guest", "iot", "cameras", "custom"} {
		p, ok := findVLANPreset(key)
		if !ok || p.Key != key {
			t.Errorf("findVLANPreset(%q) = %+v, %v", key, p, ok)
		}
	}
	if _, ok := findVLANPreset("nope"); ok {
		t.Error("unknown preset should not be found")
	}
}

func TestHasBlocker(t *testing.T) {
	if HasBlocker(nil) {
		t.Error("nil findings should not block")
	}
	if HasBlocker([]Finding{{Severity: "warning"}}) {
		t.Error("a warning should not block")
	}
	if !HasBlocker([]Finding{{Severity: "note"}, {Severity: "blocker"}}) {
		t.Error("a blocker should block")
	}
}

func TestExistingGuestNetworkAndDeviceHasVLAN(t *testing.T) {
	router := &Input{Net: NetworkInfo{Networks: []Network{{Name: "lan"}, {Name: "guest2"}}}}
	if got := existingGuestNetwork(router); got != "guest2" {
		t.Errorf("existingGuestNetwork = %q, want guest2", got)
	}
	if got := existingGuestNetwork(&Input{Net: NetworkInfo{Networks: []Network{{Name: "lan"}}}}); got != "" {
		t.Errorf("existingGuestNetwork without guest = %q", got)
	}
	info := NetworkInfo{VLANs: []VLAN{{ID: 30}, {ID: 40}}}
	if !DeviceHasVLAN(info, 30) || DeviceHasVLAN(info, 50) {
		t.Error("DeviceHasVLAN mismatch")
	}
}

func TestNetworksOverlap(t *testing.T) {
	_, a, _ := net.ParseCIDR("192.168.1.0/24")
	_, b, _ := net.ParseCIDR("192.168.1.128/25")
	_, c, _ := net.ParseCIDR("192.168.2.0/24")
	if !networksOverlap(a, b) {
		t.Error("a /25 inside a /24 should overlap")
	}
	if networksOverlap(a, c) {
		t.Error("different /24s should not overlap")
	}
}

func TestSubnetForID(t *testing.T) {
	cases := []struct {
		id   int
		want string
	}{
		{1, "192.168.1.0/24"},
		{30, "192.168.30.0/24"},
		{255, "192.168.255.0/24"},
		{256, "10.1.0.0/24"},
		{300, "10.1.44.0/24"},
	}
	for _, c := range cases {
		if got := SubnetForID(c.id).String(); got != c.want {
			t.Errorf("SubnetForID(%d) = %q, want %q", c.id, got, c.want)
		}
	}
}

func TestParseVLANSubnet(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"192.168.20.0/24", "192.168.20.0/24", true},
		{"10.0.0.0/8", "10.0.0.0/8", true},
		{"192.168.20.0/29", "192.168.20.0/29", true},
		{"192.168.20.0/7", "", false},
		{"192.168.20.0/30", "", false},
		{"8.8.8.0/24", "", false},
		{"::1/64", "", false},
		{"nonsense", "", false},
	}
	for _, c := range cases {
		n, msg := parseVLANSubnet(c.in)
		if (msg == "") != c.ok {
			t.Errorf("parseVLANSubnet(%q) msg = %q, want ok=%v", c.in, msg, c.ok)
			continue
		}
		if c.ok && n.String() != c.want {
			t.Errorf("parseVLANSubnet(%q) = %q, want %q", c.in, n.String(), c.want)
		}
	}
}

func TestParseVLANAddress(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"", "", true},
		{"192.168.1.5", "192.168.1.5", true},
		{"10.0.0.5", "10.0.0.5", true},
		{"8.8.8.8", "", false},
		{"::1", "", false},
		{"nonsense", "", false},
	}
	for _, c := range cases {
		got, msg := parseVLANAddress(c.in)
		if (msg == "") != c.ok || got != c.want {
			t.Errorf("parseVLANAddress(%q) = (%q, %q), want (%q, ok=%v)", c.in, got, msg, c.want, c.ok)
		}
	}
}

func TestNormalizeVLANServiceTargets(t *testing.T) {
	got, msg := normalizeVLANServiceTargets([]ServiceTarget{
		{Address: "192.168.1.5"},
		{Address: "192.168.1.5", Port: 53},
		{Address: "192.168.1.5", Port: 53},
		{Address: "192.168.1.6", Port: 5353},
	}, 53)
	if msg != "" {
		t.Fatalf("unexpected error: %s", msg)
	}
	want := []ServiceTarget{{Address: "192.168.1.5", Port: 53}, {Address: "192.168.1.6", Port: 5353}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("normalizeVLANServiceTargets = %+v, want %+v", got, want)
	}
	if _, msg := normalizeVLANServiceTargets([]ServiceTarget{{Address: "8.8.8.8"}}, 53); msg == "" {
		t.Error("public address should be refused")
	}
	if _, msg := normalizeVLANServiceTargets([]ServiceTarget{{Address: "192.168.1.5", Port: 70000}}, 53); msg == "" {
		t.Error("bad port should be refused")
	}
	tooMany := make([]ServiceTarget, 9)
	for i := range tooMany {
		tooMany[i] = ServiceTarget{Address: "192.168.1.5", Port: 1000 + i}
	}
	if _, msg := normalizeVLANServiceTargets(tooMany, 53); msg == "" {
		t.Error("more than eight servers should be refused")
	}
}

func TestParseVLANPortList(t *testing.T) {
	cases := []struct {
		in   string
		want []int
		ok   bool
	}{
		{"", []int{554}, true},
		{"554", []int{554}, true},
		{"554, 8554", []int{554, 8554}, true},
		{"1 2 3", []int{1, 2, 3}, true},
		{"0", nil, false},
		{"70000", nil, false},
		{"1 2 3 4 5 6 7 8 9", nil, false},
	}
	for _, c := range cases {
		got, msg := parseVLANPortList(c.in)
		if (msg == "") != c.ok {
			t.Errorf("parseVLANPortList(%q) msg = %q, want ok=%v", c.in, msg, c.ok)
			continue
		}
		if c.ok && !reflect.DeepEqual(got, c.want) {
			t.Errorf("parseVLANPortList(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestParseVLANExtraPinholes(t *testing.T) {
	got, msg := parseVLANExtraPinholes("192.168.1.50:8123, 192.168.1.50:5353/udp\n192.168.1.50:8123")
	if msg != "" {
		t.Fatalf("unexpected error: %s", msg)
	}
	want := []ExtraPinhole{
		{Address: "192.168.1.50", Port: 8123, Proto: "tcp"},
		{Address: "192.168.1.50", Port: 5353, Proto: "udp"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseVLANExtraPinholes = %+v, want %+v", got, want)
	}
	for _, bad := range []string{"8.8.8.8:53", "192.168.1.50:0", "192.168.1.50:8123/sctp", "nonsense"} {
		if _, msg := parseVLANExtraPinholes(bad); msg == "" {
			t.Errorf("parseVLANExtraPinholes(%q) should fail", bad)
		}
	}
}

func TestNetmaskAndPrefix(t *testing.T) {
	if got := netmaskString(net.CIDRMask(24, 32)); got != "255.255.255.0" {
		t.Errorf("netmaskString = %q", got)
	}
	if got := netmaskString(nil); got != "255.255.255.0" {
		t.Errorf("netmaskString(nil) = %q", got)
	}
	_, n, _ := net.ParseCIDR("192.168.1.0/24")
	if got := prefixLen(n); got != 24 {
		t.Errorf("prefixLen = %d", got)
	}
}

func TestContainsToken(t *testing.T) {
	if !containsToken([]string{"a", "b"}, "b") {
		t.Error("b should be found")
	}
	if containsToken([]string{"a", "b"}, "c") {
		t.Error("c should not be found")
	}
}

func TestBridgeHelpers(t *testing.T) {
	cfg := Config{
		"network.lan":          "interface",
		"network.lan.proto":    "static",
		"network.lan.device":   "br-lan",
		"network.old":          "interface",
		"network.old.proto":    "static",
		"network.old.ifname":   "br-lan",
		"network.none":         "interface",
		"network.none.proto":   "none",
		"network.none.device":  "br-lan",
		"network.off":          "interface",
		"network.off.proto":    "static",
		"network.off.device":   "br-lan",
		"network.off.disabled": "1",
	}
	if got := BareBridgeInterfaces(cfg, "br-lan"); !reflect.DeepEqual(got, []string{"lan", "old"}) {
		t.Errorf("BareBridgeInterfaces = %v", got)
	}
	if bridgeHasVLANSections(cfg, "br-lan") {
		t.Error("no bridge-vlan section yet")
	}
	moved := moveBareBridgeInterfaces(cfg, "br-lan")
	if !reflect.DeepEqual(moved, []string{"lan", "old"}) {
		t.Errorf("moveBareBridgeInterfaces = %v", moved)
	}
	if cfg["network.lan.device"] != "br-lan.1" || cfg["network.old.device"] != "br-lan.1" {
		t.Errorf("interfaces not moved: %+v", cfg)
	}
	if _, ok := cfg["network.old.ifname"]; ok {
		t.Error("legacy ifname should be removed")
	}

	filtered := Config{
		"network.lan":          "interface",
		"network.lan.proto":    "static",
		"network.lan.device":   "br-lan",
		"network.vlan1":        "bridge-vlan",
		"network.vlan1.device": "br-lan",
	}
	if !bridgeHasVLANSections(filtered, "br-lan") {
		t.Error("bridge-vlan section should be found")
	}
	if got := moveBareBridgeInterfaces(filtered, "br-lan"); got != nil {
		t.Errorf("filtered bridge should not move interfaces, got %v", got)
	}
}

func TestBridgeVLANPortToken(t *testing.T) {
	cases := []struct {
		mode PortMode
		want string
	}{
		{PortMode{Port: "lan1", Tagged: true, PVID: true}, "lan1:t*"},
		{PortMode{Port: "lan2"}, "lan2:u"},
		{PortMode{Port: "lan3", PVID: true}, "lan3:*"},
		{PortMode{Port: "lan4", Tagged: true}, "lan4:t"},
	}
	for _, c := range cases {
		if got := bridgeVLANPortToken(c.mode); got != c.want {
			t.Errorf("bridgeVLANPortToken(%+v) = %q, want %q", c.mode, got, c.want)
		}
	}
}

func TestZoneHelpers(t *testing.T) {
	fw := FirewallInfo{
		Zones: []FirewallZone{
			{Section: "z0", Name: "lan", Networks: []string{"lan"}},
			{Section: "z1", Name: "guest", Networks: []string{"guest"}},
		},
	}
	if got := zoneOfNetwork(fw, "guest", "lan"); got != "guest" {
		t.Errorf("zoneOfNetwork = %q, want guest", got)
	}
	if got := zoneOfNetwork(fw, "iot", "lan"); got != "lan" {
		t.Errorf("zoneOfNetwork fallback = %q, want lan", got)
	}
	if z := zoneForNetwork(fw, "guest"); z == nil || z.Name != "guest" {
		t.Errorf("zoneForNetwork = %+v", z)
	}
	if z := zoneForNetwork(fw, "iot"); z != nil {
		t.Errorf("zoneForNetwork unknown = %+v", z)
	}
}

func TestParseFirewallConfig(t *testing.T) {
	cfg := Config{
		"firewall.@zone[0]":            "zone",
		"firewall.@zone[0].name":       "lan",
		"firewall.@zone[0].network":    "lan",
		"firewall.@forwarding[0]":      "forwarding",
		"firewall.@forwarding[0].src":  "lan",
		"firewall.@forwarding[0].dest": "wan",
	}
	fw := ParseFirewallConfig(cfg)
	if len(fw.Zones) != 1 || fw.Zones[0].Name != "lan" || !reflect.DeepEqual(fw.Zones[0].Networks, []string{"lan"}) {
		t.Errorf("zones = %+v", fw.Zones)
	}
	if !fw.Forwardings["lan\x00wan"] {
		t.Errorf("forwardings = %+v", fw.Forwardings)
	}
}

func TestSectionHelpers(t *testing.T) {
	cfg := Config{"network.lan": "interface", "network.vlan30": "bridge-vlan"}
	if !SectionExists(cfg, "network", "lan") {
		t.Error("lan should exist")
	}
	if SectionExists(cfg, "network", "wan") {
		t.Error("wan should not exist")
	}
	if got := FreeSectionName(cfg, "network", "vlan30"); got != "vlan30_2" {
		t.Errorf("FreeSectionName = %q, want vlan30_2", got)
	}
	if got := FreeSectionName(cfg, "network", "vlan31"); got != "vlan31" {
		t.Errorf("FreeSectionName = %q, want vlan31", got)
	}
	if got, ok := FindInterface(cfg, "lan"); !ok || got != "lan" {
		t.Errorf("FindInterface = %q, %v", got, ok)
	}
	if _, ok := FindInterface(cfg, "vlan30"); ok {
		t.Error("bridge-vlan is not an interface")
	}
	clone := CloneUCI(cfg)
	clone["network.lan"] = "changed"
	if cfg["network.lan"] != "interface" {
		t.Error("CloneUCI must not share the map")
	}
}

func TestPortHelpers(t *testing.T) {
	ports := map[string]bool{"lan2": true, "lan1": true}
	if got := taggedPorts(ports); got != "lan1:t\nlan2:t" {
		t.Errorf("taggedPorts = %q", got)
	}
	if got := portNames(ports); !reflect.DeepEqual(got, []string{"lan1", "lan2"}) {
		t.Errorf("portNames = %v", got)
	}
}

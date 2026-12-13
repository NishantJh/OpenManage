package main

import (
	"strings"
	"testing"
)

// impactFixture builds a typical device: a bridge with ports, a static LAN with the
// management address, an optional PPPoE WAN and firewall, and one SSH listener.
func impactFixture(kind string) uciConfig {
	cfg := uciConfig{
		"network.lan": "interface", "network.lan.proto": "static", "network.lan.device": "br-lan",
		"network.lan.ipaddr": "192.168.2.1/24",
		"network.brlan":      "device", "network.brlan.name": "br-lan", "network.brlan.type": "bridge",
		"network.brlan.ports":   "lan1 lan2 lan3",
		"dropbear.@dropbear[0]": "dropbear", "dropbear.@dropbear[0].Interface": "lan", "dropbear.@dropbear[0].Port": "22",
	}
	switch kind {
	case "router": // NanoPi style: PPPoE WAN, firewall with lan/wan zones
		cfg["network.wan"], cfg["network.wan.proto"], cfg["network.wan.device"] = "interface", "pppoe", "wan"
		cfg["firewall.zl"], cfg["firewall.zl.name"], cfg["firewall.zl.network"], cfg["firewall.zl.input"] = "zone", "lan", "lan", "ACCEPT"
		cfg["firewall.zw"], cfg["firewall.zw.name"], cfg["firewall.zw.network"], cfg["firewall.zw.input"] = "zone", "wan", "wan", "REJECT"
	case "dhcp-ap": // AP whose address comes by DHCP: no ipaddr in the export
		delete(cfg, "network.lan.ipaddr")
		cfg["network.lan.proto"] = "dhcp"
	case "uplink": // client-mode Wi-Fi uplink
		cfg["wireless.radio0"] = "wifi-device"
		cfg["wireless.up"], cfg["wireless.up.mode"], cfg["wireless.up.network"], cfg["wireless.up.device"] = "wifi-iface", "sta", "lan", "radio0"
	}
	return cfg
}

func edit(config, section, typ, option, value string) configBatchItem {
	return configBatchItem{Op: "edit_section", Config: config, Section: section, SectionType: typ, Values: map[string]string{option: value}}
}

func set(setting, v string) configBatchItem { return configBatchItem{Setting: setting, NewValue: v} }

func TestManagementImpactRefusals(t *testing.T) {
	const addr = "192.168.2.1"
	for _, c := range []struct {
		name, kind string
		items      []configBatchItem
		want       string // "" = allowed
	}{
		{"disable management interface", "router", []configBatchItem{edit("network", "lan", "interface", "disabled", "1")}, "remove or disable"},
		{"delete management interface", "router", []configBatchItem{{Op: "delete_section", Config: "network", Section: "lan", SectionType: "interface"}}, "cannot be removed"},
		{"empty the management bridge", "router", []configBatchItem{{Op: "edit_section", Config: "network", Section: "brlan", SectionType: "device", Values: map[string]string{"ports": ""}}}, "no ports"},
		{"delete the management bridge", "router", []configBatchItem{{Op: "delete_section", Config: "network", Section: "brlan", SectionType: "device"}}, "still used"},
		{"delete every SSH listener", "router", []configBatchItem{{Op: "delete_section", Config: "dropbear", Section: "@dropbear[0]", SectionType: "dropbear"}}, "every SSH listener"},
		{"last SSH listener off", "router", []configBatchItem{edit("dropbear", "@dropbear[0]", "dropbear", "enable", "0")}, "last SSH listener"},
		{"SSH moves to another network", "router", []configBatchItem{set("dropbear.interface", "guest")}, "does not exist"},
		{"lan zone stops accepting input", "router", []configBatchItem{{Op: "edit_section", Config: "firewall", Section: "zl", SectionType: "zone", Values: map[string]string{"input": "REJECT"}}}, "block SSH"},
		{"lan zone loses the lan network", "router", []configBatchItem{{Op: "edit_section", Config: "firewall", Section: "zl", SectionType: "zone", Values: map[string]string{"network": "guest"}}}, "block SSH"},
		{"reject rule for SSH", "router", []configBatchItem{{Op: "add_section", Config: "firewall", SectionType: "rule", Values: map[string]string{"src": "lan", "proto": "tcp", "dest_port": "22", "target": "REJECT"}}}, "block SSH"},
		{"switch the uplink off", "uplink", []configBatchItem{edit("wireless", "radio0", "wifi-device", "disabled", "1")}, "Wi-Fi link"},
		{"dhcp ap loses SSH listener", "dhcp-ap", []configBatchItem{edit("dropbear", "@dropbear[0]", "dropbear", "enable", "0")}, "last SSH listener"},
		// Allowed, but management class.
		{"move the management address", "router", []configBatchItem{set("network.lan.ipaddr", "192.168.9.1/24")}, ""},
		{"accept rule keeps SSH open", "router", []configBatchItem{{Op: "edit_section", Config: "firewall", Section: "zl", SectionType: "zone", Values: map[string]string{"input": "REJECT"}}, {Op: "add_section", Config: "firewall", SectionType: "rule", Values: map[string]string{"src": "lan", "proto": "tcp", "dest_port": "22", "target": "ACCEPT"}}}, ""},
		{"wan change is fine", "router", []configBatchItem{set("network.wan.proto", "dhcp")}, ""},
		{"remove one bridge port", "router", []configBatchItem{{Op: "edit_section", Config: "network", Section: "brlan", SectionType: "device", Values: map[string]string{"ports": "lan1 lan2"}}}, ""},
	} {
		got := managementImpact(impactFixture(c.kind), c.items, addr, nil)
		if (c.want == "") != (got.Refuse == "") || !strings.Contains(got.Refuse, c.want) {
			t.Errorf("%s: refuse %q, want %q", c.name, got.Refuse, c.want)
		}
	}
}

func TestManagementImpactDHCPAddressUsesLan(t *testing.T) {
	cfg := impactFixture("dhcp-ap")
	res := managementImpact(cfg, []configBatchItem{{Op: "delete_section", Config: "network", Section: "lan", SectionType: "interface"}}, "192.168.2.30", nil)
	if !strings.Contains(res.Refuse, "cannot be removed") {
		t.Fatalf("a DHCP management interface must be found through lan: %q", res.Refuse)
	}
}

func TestManagementImpactFindsInterfaceBySubnet(t *testing.T) {
	cfg := impactFixture("router")
	// The device is managed at .50, inside lan's /24 but not its own address (an alias).
	res := managementImpact(cfg, []configBatchItem{edit("network", "lan", "interface", "disabled", "1")}, "192.168.2.50", nil)
	if !strings.Contains(res.Refuse, "remove or disable") {
		t.Fatalf("subnet match: %q", res.Refuse)
	}
}

func TestManagementImpactClassAndClients(t *testing.T) {
	cfg := impactFixture("router")
	res := managementImpact(cfg, []configBatchItem{set("network.lan.ipaddr", "192.168.9.1/24")}, "192.168.2.1", nil)
	if !res.Management || !res.ClientsReconnect || len(res.Reasons) == 0 {
		t.Fatalf("address move: %+v", res)
	}
	res = managementImpact(cfg, []configBatchItem{set("network.wan.proto", "dhcp")}, "192.168.2.1", nil)
	if res.Management || res.ClientsReconnect {
		t.Fatalf("a WAN change must not be management class: %+v", res)
	}
	res = managementImpact(cfg, []configBatchItem{edit("dropbear", "@dropbear[0]", "dropbear", "Port", "2222")}, "192.168.2.1", nil)
	if !res.Management {
		t.Fatalf("SSH change is management class: %+v", res)
	}
}

func TestManagementImpactAddressClash(t *testing.T) {
	cfg := impactFixture("router")
	taken := map[string]string{"192.168.2.40": "Living room AP"}
	res := managementImpact(cfg, []configBatchItem{set("network.lan.ipaddr", "192.168.2.40/24")}, "192.168.2.1", taken)
	if !strings.Contains(res.Refuse, "Living room AP") {
		t.Fatalf("clash: %q", res.Refuse)
	}
	// Keeping its own address is not a clash.
	taken["192.168.2.1"] = "this device"
	if res := managementImpact(cfg, []configBatchItem{set("network.lan.ipaddr", "192.168.2.1/16")}, "192.168.2.1", taken); res.Refuse != "" {
		t.Fatalf("own address: %q", res.Refuse)
	}
	cfg["network.lan.ipaddr"] = "192.168.2.1/24\n192.168.2.2/24"
	if res := managementImpact(cfg, []configBatchItem{set("network.lan.ipaddr", "192.168.2.1/24\n192.168.2.9/24")}, "192.168.2.1", nil); !strings.Contains(res.Refuse, "one address") {
		t.Fatalf("multi-IP list: %q", res.Refuse)
	}
}

func TestManagementImpactKeepsAccessGuard(t *testing.T) {
	res := managementImpact(impactFixture("router"), []configBatchItem{set("dropbear.interface", "wan")}, "192.168.2.1", nil)
	if !strings.Contains(res.Refuse, "internet side") {
		t.Fatalf("accessGuard folded in: %q", res.Refuse)
	}
}

func TestNetworkSectionGuard(t *testing.T) {
	cfg := impactFixture("router")
	cfg["network.guest"], cfg["network.guest.proto"], cfg["network.guest.device"] = "interface", "static", "br-guest"
	cfg["network.guest.ipaddr"] = "192.168.20.1/24"
	cfg["network.brguest"], cfg["network.brguest.name"], cfg["network.brguest.type"], cfg["network.brguest.ports"] = "device", "br-guest", "bridge", "lan4"
	cfg["wireless.g0"], cfg["wireless.g0.network"], cfg["wireless.g0.ssid"], cfg["wireless.g0.mode"] = "wifi-iface", "guest", "Guests", "ap"
	del := func(sec, typ string) configBatchItem {
		return configBatchItem{Op: "delete_section", Config: "network", Section: sec, SectionType: typ}
	}
	add := func(sec string, vals map[string]string) configBatchItem {
		return configBatchItem{Op: "add_section", Config: "network", Section: sec, SectionType: "interface", Values: vals}
	}
	for _, c := range []struct {
		name  string
		items []configBatchItem
		want  string
	}{
		{"add a valid network", []configBatchItem{add("iot", map[string]string{"proto": "static", "ipaddr": "192.168.30.1/24", "device": "br-iot"})}, ""},
		{"bad name", []configBatchItem{add("My Net", nil)}, "short lower-case name"},
		{"duplicate name", []configBatchItem{add("guest", nil)}, "already has"},
		{"static without address", []configBatchItem{add("iot", map[string]string{"proto": "static"})}, "needs that address"},
		{"delete network used by Wi-Fi", []configBatchItem{del("guest", "interface")}, "Wi-Fi network Guests"},
		{"delete the management network", []configBatchItem{del("lan", "interface")}, "cannot be removed"},
		{"delete bridge in use", []configBatchItem{del("brguest", "device")}, "still used by network guest"},
		{"move management address by section edit", []configBatchItem{edit("network", "lan", "interface", "ipaddr", "192.168.9.1/24")}, "address fields"},
		{"edit management mtu", []configBatchItem{edit("network", "lan", "interface", "mtu", "1400")}, ""},
		{"edit guest address", []configBatchItem{edit("network", "guest", "interface", "ipaddr", "192.168.21.1/24")}, ""},
		{"bridge ports change", []configBatchItem{edit("network", "brguest", "device", "ports", "lan4 lan3")}, ""},
	} {
		got := managementImpact(cfg, c.items, "192.168.2.1", nil)
		if (c.want == "") != (got.Refuse == "") || !strings.Contains(got.Refuse, c.want) {
			t.Errorf("%s: refuse %q, want %q", c.name, got.Refuse, c.want)
		}
	}
}

func TestDeleteNetworkAfterZoneEditInSameBatch(t *testing.T) {
	cfg := impactFixture("router")
	cfg["network.wan2"], cfg["network.wan2.proto"] = "interface", "dhcp"
	cfg["firewall.zw"], cfg["firewall.zw.name"], cfg["firewall.zw.network"] = "zone", "wan", "wan wan2"
	delNet := configBatchItem{Op: "delete_section", Config: "network", Section: "wan2", SectionType: "interface"}
	zone := edit("firewall", "zw", "zone", "network", "wan")
	if got := managementImpact(cfg, []configBatchItem{delNet}, "192.168.2.1", nil); !strings.Contains(got.Refuse, "still used by") {
		t.Fatalf("delete alone must refuse: %q", got.Refuse)
	}
	if got := managementImpact(cfg, []configBatchItem{zone, delNet}, "192.168.2.1", nil); got.Refuse != "" {
		t.Fatalf("zone edit first must allow the delete: %q", got.Refuse)
	}
	if got := managementImpact(cfg, []configBatchItem{delNet, zone}, "192.168.2.1", nil); !strings.Contains(got.Refuse, "still used by") {
		t.Fatalf("delete before zone edit must refuse: %q", got.Refuse)
	}
}

func TestFirewallZoneGuard(t *testing.T) {
	cfg := impactFixture("router")
	cfg["network.guest"], cfg["network.guest.proto"] = "interface", "none"
	cfg["firewall.fw1"], cfg["firewall.fw1.src"], cfg["firewall.fw1.dest"] = "forwarding", "lan", "wan"
	zadd := func(id string, vals map[string]string) configBatchItem {
		return configBatchItem{Op: "add_section", Config: "firewall", Section: id, SectionType: "zone", Values: vals}
	}
	zdel := func(sec string) configBatchItem {
		return configBatchItem{Op: "delete_section", Config: "firewall", Section: sec, SectionType: "zone"}
	}
	for _, c := range []struct {
		name  string
		items []configBatchItem
		want  string
	}{
		{"add a zone for a free network", []configBatchItem{zadd("zg", map[string]string{"name": "guest", "network": "guest", "input": "REJECT"})}, ""},
		{"bad name", []configBatchItem{zadd("zg", map[string]string{"name": "1 bad zone name!", "network": "guest"})}, "short name"},
		{"duplicate name", []configBatchItem{zadd("zg", map[string]string{"name": "lan"})}, "already has a firewall zone"},
		{"unknown network", []configBatchItem{zadd("zg", map[string]string{"name": "guest", "network": "nope"})}, "does not have"},
		{"network already in a zone", []configBatchItem{zadd("zg", map[string]string{"name": "guest", "network": "wan"})}, "two zones"},
		{"move a network between zones in one batch", []configBatchItem{
			edit("firewall", "zw", "zone", "network", ""),
			zadd("zg", map[string]string{"name": "guest", "network": "wan"})}, ""},
		{"delete zone with forwarding", []configBatchItem{zdel("zw")}, "still used"},
		{"delete the management zone", []configBatchItem{zdel("zl")}, "block SSH"},
		{"rename zone with forwarding", []configBatchItem{edit("firewall", "zl", "zone", "name", "home")}, "cannot be renamed"},
		{"close the management zone", []configBatchItem{edit("firewall", "zl", "zone", "input", "REJECT")}, "block SSH"},
	} {
		got := managementImpact(cfg, c.items, "192.168.2.1", nil)
		if (c.want == "") != (got.Refuse == "") || !strings.Contains(got.Refuse, c.want) {
			t.Errorf("%s: refuse %q, want %q", c.name, got.Refuse, c.want)
		}
	}
}

// A stored export names an anonymous section by position, a section operation by the real
// cfgXXXXXX ID. The zone guards must see the existing zones through the real IDs.
func TestFirewallZoneGuardAnonymousSections(t *testing.T) {
	cfg := impactFixture("router")
	for k := range cfg {
		if strings.HasPrefix(k, "firewall.") {
			delete(cfg, k)
		}
	}
	cfg["network.wan6"], cfg["network.wan6.proto"] = "interface", "dhcpv6"
	cfg["firewall.@zone[0]"], cfg["firewall.@zone[0].name"] = "zone", "lan"
	cfg["firewall.@zone[0].network"], cfg["firewall.@zone[0].input"] = "lan", "ACCEPT"
	cfg["firewall.@zone[1]"], cfg["firewall.@zone[1].name"] = "zone", "wan"
	cfg["firewall.@zone[1].network"], cfg["firewall.@zone[1].input"] = "wan wan6", "REJECT"
	cfg["firewall.@forwarding[0]"], cfg["firewall.@forwarding[0].src"], cfg["firewall.@forwarding[0].dest"] = "forwarding", "lan", "wan"
	live := map[string][]uciConfigSection{"firewall": {
		{ID: "cfg03dc81", Type: "zone", Anonymous: true},
		{ID: "cfg04dc81", Type: "zone", Anonymous: true},
		{ID: "cfg05dc81", Type: "forwarding", Anonymous: true},
	}}
	run := func(items ...configBatchItem) string {
		return managementImpact(cfg, positionalSectionItems(items, live), "192.168.2.1", nil).Refuse
	}
	if got := run(configBatchItem{Op: "delete_section", Config: "firewall", Section: "cfg04dc81", SectionType: "zone"}); !strings.Contains(got, "still used") {
		t.Errorf("delete wan zone: %q", got)
	}
	if got := run(edit("firewall", "cfg04dc81", "zone", "name", "outside")); !strings.Contains(got, "cannot be renamed") {
		t.Errorf("rename wan zone: %q", got)
	}
	if got := run(edit("firewall", "cfg04dc81", "zone", "network", "wan wan6 lan")); got == "" {
		t.Errorf("lan in two zones: %q", got)
	}
	if got := run(edit("firewall", "cfg03dc81", "zone", "input", "REJECT")); !strings.Contains(got, "block SSH") {
		t.Errorf("lan input refuse: %q", got)
	}
	if got := run(edit("firewall", "cfg04dc81", "zone", "mtu_fix", "1")); got != "" {
		t.Errorf("harmless edit refused: %q", got)
	}
}

func TestSameSectionValue(t *testing.T) {
	for _, c := range []struct {
		opt, want, got string
		ok             bool
	}{
		{"network", "wan wan6", "wan\nwan6", true},
		{"network", "wan", "wan\nwan6", false},
		{"ports", "lan1 lan2", "lan1\nlan2", true},
		{"name", "a", "a", true},
		{"name", "a", "b", false},
	} {
		if sameSectionValue(c.opt, c.want, c.got) != c.ok {
			t.Errorf("%+v", c)
		}
	}
}

func TestClientsReconnectSkipsEmptyNewBridge(t *testing.T) {
	empty := configBatchItem{Op: "add_section", Config: "network", SectionType: "device", Values: map[string]string{"name": "br-x", "type": "bridge"}}
	if clientsReconnect(uciConfig{}, []configBatchItem{empty}) {
		t.Fatal("an empty new bridge must not make clients reconnect")
	}
	withPorts := empty
	withPorts.Values = map[string]string{"name": "br-x", "type": "bridge", "ports": "lan1"}
	if !clientsReconnect(uciConfig{}, []configBatchItem{withPorts}) {
		t.Fatal("a bridge with ports must")
	}
}

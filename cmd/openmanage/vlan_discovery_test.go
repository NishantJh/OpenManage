package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNetworkTopologyIsAdminOnly(t *testing.T) {
	t.Parallel()
	for role, want := range map[string]int{"operator": http.StatusForbidden, "readonly": http.StatusForbidden} {
		req := httptest.NewRequest("GET", "/api/network/topology", nil)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
		rec := httptest.NewRecorder()
		(&app{}).getNetworkTopology(rec, req)
		if rec.Code != want {
			t.Errorf("%s: status %d want %d", role, rec.Code, want)
		}
	}
	rec := httptest.NewRecorder()
	(&app{}).getNetworkTopology(rec, httptest.NewRequest("GET", "/api/network/topology", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous: status %d want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestVLANOperationsAreReadOnly(t *testing.T) {
	t.Parallel()
	for _, op := range []operation{vlanObservationOperation, settingsExportOperation} {
		if op.Class != operationRead || op.Audit != auditBestEffort || op.Timeout <= 0 || op.OutputLimit <= 0 {
			t.Fatalf("%s: bad operation: %#v", op.Name, op)
		}
		for _, bad := range []string{"uci set", "uci commit", "uci apply", "reboot", "restart", "rm ", "opkg", "apk "} {
			if strings.Contains(op.command, bad) {
				t.Errorf("%s must stay read-only, found %q", op.Name, bad)
			}
		}
	}
	if settingsExportOperation.Roles[0] != "admin" {
		t.Fatalf("configuration export must stay admin-only: %v", settingsExportOperation.Roles)
	}
}

const vlanRouterOutput = `release 25.12.6
kind br-lan bridge
link br-lan up 0
kind lan1 ethernet
link lan1 up 1000
kind lan2 ethernet
link lan2 up 1000
kind phy0-ap0 wifi
link phy0-ap0 up 0
kind eth0 conduit
link eth0 up 1000
neigh 192.168.1.10 aa:bb:cc:00:00:10
neigh 2001:db8::1 aa:bb:cc:00:00:11
neigh 192.168.1.99 00:00:00:00:00:00
route 192.168.1.0/24
route 10.8.0.0/24
route default
route not-a-cidr
brport br-lan lan1 1
brport br-lan lan2 2
brport br-lan phy0-ap0 3
fdb br-lan AA:BB:CC:00:00:10 02 00
fdb br-lan 01:00:5e:00:00:01 01 00
garbage
`

func TestParseVLANObservation(t *testing.T) {
	t.Parallel()
	obs := parseVLANObservation(vlanRouterOutput)
	if obs.Release != "25.12.6" {
		t.Fatalf("release %q", obs.Release)
	}
	if obs.Kinds["eth0"] != "conduit" || obs.Kinds["phy0-ap0"] != "wifi" || obs.Kinds["br-lan"] != "bridge" {
		t.Fatalf("kinds %#v", obs.Kinds)
	}
	if obs.MemberBridge["lan2"] != "br-lan" || obs.MemberBridge["br-lan"] != "" || obs.MemberBridge["eth0"] != "" {
		t.Fatalf("members %#v", obs.MemberBridge)
	}
	if l := obs.Links["lan2"]; !l.Up || l.SpeedMbps != 1000 {
		t.Fatalf("lan2 link %#v", l)
	}
	if obs.Neighbours["192.168.1.10"] != "aa:bb:cc:00:00:10" {
		t.Fatalf("neighbours %#v", obs.Neighbours)
	}
	if _, ok := obs.Neighbours["2001:db8::1"]; ok {
		t.Fatal("IPv6 neighbours are not read from /proc/net/arp")
	}
	if _, ok := obs.Neighbours["192.168.1.99"]; ok {
		t.Fatal("an incomplete ARP entry must be skipped")
	}
	if obs.FDB["aa:bb:cc:00:00:10"] != "lan2" {
		t.Fatalf("fdb %#v", obs.FDB)
	}
	if strings.Join(obs.Routes, ",") != "10.8.0.0/24,192.168.1.0/24" {
		t.Fatalf("routes %#v", obs.Routes)
	}
	if _, ok := obs.FDB["01:00:5e:00:00:01"]; ok {
		t.Fatal("multicast MACs must be skipped")
	}
}

func TestParseVLANObservationRejectsOddNames(t *testing.T) {
	t.Parallel()
	obs := parseVLANObservation("release bad release with spaces\nkind ../etc wifi\nlink ../../x up 10\nneigh not-an-ip aa:bb:cc:dd:ee:ff\nfdb notabridge AA:BB:CC:DD:EE:FF 01 00\n")
	if obs.Release != "" || len(obs.Kinds) != 0 || len(obs.Links) != 0 || len(obs.Neighbours) != 0 || len(obs.FDB) != 0 {
		t.Fatalf("unexpected parse: %#v", obs)
	}
}

// M2: duplicate MAC skips conduit ports, prefers ethernet over wifi, then name order.
func TestParseVLANObservationDuplicateMACPrecedence(t *testing.T) {
	t.Parallel()
	out := strings.Join([]string{
		"kind eth0 conduit",
		"kind ap0 wifi",
		"kind phy0-ap0 wifi",
		"kind lan1 ethernet",
		"brport br-lan eth0 1",
		"brport br-lan ap0 2",
		"brport br-lan phy0-ap0 3",
		"brport br-lan lan1 4",
		// MAC1 seen on conduit, wifi (ap0 sorts before lan1!), phy0-ap0, and ethernet lan1 -> lan1 wins.
		"fdb br-lan aa:bb:cc:00:00:01 01 00",
		"fdb br-lan aa:bb:cc:00:00:01 02 00",
		"fdb br-lan aa:bb:cc:00:00:01 03 00",
		"fdb br-lan aa:bb:cc:00:00:01 04 00",
		// MAC2 seen only on conduit -> skipped.
		"fdb br-lan aa:bb:cc:00:00:02 01 00",
		// MAC3 seen on conduit and wifi -> phy0-ap0 wins.
		"fdb br-lan aa:bb:cc:00:00:03 01 00",
		"fdb br-lan aa:bb:cc:00:00:03 03 00",
	}, "\n")
	obs := parseVLANObservation(out)
	if obs.FDB["aa:bb:cc:00:00:01"] != "lan1" {
		t.Fatalf("MAC1 = %q, want lan1 (all %#v)", obs.FDB["aa:bb:cc:00:00:01"], obs.FDB)
	}
	if _, seen := obs.FDB["aa:bb:cc:00:00:02"]; seen {
		t.Fatalf("conduit-only MAC2 should be skipped: %#v", obs.FDB)
	}
	if obs.FDB["aa:bb:cc:00:00:03"] != "phy0-ap0" {
		t.Fatalf("MAC3 = %q, want phy0-ap0 (all %#v)", obs.FDB["aa:bb:cc:00:00:03"], obs.FDB)
	}
}

const vlanRouterConfig = `package network

config interface 'loopback'
	option device 'lo'
	option proto 'static'
	option ipaddr '127.0.0.1'
	option netmask '255.0.0.0'

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'
	list ports 'lan2'

config bridge-vlan
	option device 'br-lan'
	option vlan '1'
	list ports 'lan1:u*'
	list ports 'lan2:u*'

config bridge-vlan
	option device 'br-lan'
	option vlan '20'
	list ports 'lan2:t'

config interface 'lan'
	option device 'br-lan.1'
	option proto 'static'
	option ipaddr '192.168.1.1'

config interface 'wan'
	option ifname 'eth1'
	option proto 'dhcp'

config interface 'guest'
	option device 'br-lan.20'
	option proto 'none'
	option disabled '1'
`

func TestParseNetworkConfigDSA(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(vlanRouterConfig)
	if err != nil {
		t.Fatal(err)
	}
	info := parseNetworkConfig(cfg)
	if info.Swconfig || !info.HasVLANS {
		t.Fatalf("switch flags: %#v", info)
	}
	if info.Bridge != "br-lan" {
		t.Fatalf("bridge %q", info.Bridge)
	}
	if got := strings.Join(info.BridgePorts, ","); got != "lan1,lan2" {
		t.Fatalf("bridge ports %q", got)
	}
	if len(info.VLANs) != 2 || info.VLANs[0].ID != 1 || info.VLANs[1].ID != 20 {
		t.Fatalf("vlans %#v", info.VLANs)
	}
	if p := info.VLANs[0].Ports[0]; p.Port != "lan1" || p.Tagged || !p.PVID {
		t.Fatalf("vlan 1 lan1 %#v", p)
	}
	if p := info.VLANs[1].Ports[0]; p.Port != "lan2" || !p.Tagged || p.PVID {
		t.Fatalf("vlan 20 lan2 %#v", p)
	}
	if len(info.Networks) != 3 {
		t.Fatalf("networks %#v", info.Networks)
	}
	if info.Networks[0].Name != "guest" || !info.Networks[0].Disabled {
		t.Fatalf("guest %#v", info.Networks[0])
	}
	if info.Networks[1].Name != "lan" || info.Networks[1].Device != "br-lan.1" {
		t.Fatalf("lan %#v", info.Networks[1])
	}
	if info.Networks[2].Name != "wan" || info.Networks[2].Device != "eth1" {
		t.Fatalf("wan %#v", info.Networks[2])
	}
}

func TestParseNetworkConfigSwconfig(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(`package network

config switch
	option name 'switch0'
	option reset '1'
	option enable_vlan '1'

config switch_vlan
	option device 'switch0'
	option vlan '1'
	option ports '0 1 2 5t'

config switch_vlan
	option device 'switch0'
	option vlan '20'
	option ports '3 5t'

config interface 'lan'
	option proto 'static'
	option ifname 'eth0.1'
`)
	if err != nil {
		t.Fatal(err)
	}
	info := parseNetworkConfig(cfg)
	if !info.Swconfig || !info.HasVLANS || len(info.VLANs) != 2 {
		t.Fatalf("info %#v", info)
	}
	if p := info.VLANs[0].Ports[2]; p.Port != "2" || p.Tagged {
		t.Fatalf("untagged port %#v", p)
	}
	if p := info.VLANs[0].Ports[3]; p.Port != "5" || !p.Tagged {
		t.Fatalf("tagged port %#v", p)
	}
	if info.Networks[0].Device != "eth0.1" {
		t.Fatalf("ifname fallback %#v", info.Networks[0])
	}
}

func TestVersionSupportsVLAN(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"25.12.6": true, "24.10.0": true, "23.05.5": true, "23.5": true,
		"22.03.7": false, "21.02.0": false, "SNAPSHOT": true, "": true, "unreadable": true,
	}
	for release, want := range cases {
		if got := versionSupportsVLAN(release); got != want {
			t.Errorf("versionSupportsVLAN(%q)=%v want %v", release, got, want)
		}
	}
}

func TestParseNetworkConfigPicksLANBridge(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(`package network

config device
	option name 'br-guest'
	option type 'bridge'
	list ports 'lan3'

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'

config bridge-vlan
	option device 'br-guest'
	option vlan '20'
	list ports 'lan3:u*'

config bridge-vlan
	option device 'br-lan'
	option vlan '1'
	list ports 'lan1:u*'
`)
	if err != nil {
		t.Fatal(err)
	}
	info := parseNetworkConfig(cfg)
	if info.Bridge != "br-lan" {
		t.Fatalf("bridge %q", info.Bridge)
	}
	if got := strings.Join(info.BridgePorts, ","); got != "lan1" {
		t.Fatalf("LAN ports must not mix in another bridge: %q", got)
	}
}

func TestCheckManagementVLAN(t *testing.T) {
	t.Parallel()
	base, err := parseUCIExport(vlanRouterConfig)
	if err != nil {
		t.Fatal(err)
	}
	if got := checkManagementVLAN(parseNetworkConfig(base)); got != "" {
		t.Fatalf("complete VLAN 1 should pass: %q", got)
	}
	broken, err := parseUCIExport(`package network

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'
	list ports 'lan2'

config bridge-vlan
	option device 'br-lan'
	option vlan '20'
	list ports 'lan2:t'
`)
	if err != nil {
		t.Fatal(err)
	}
	if got := checkManagementVLAN(parseNetworkConfig(broken)); got == "" {
		t.Fatal("a missing VLAN 1 must warn")
	}
}

func vlanTestInputs() []vlanDeviceInput {
	routerCfg, _ := parseUCIExport(vlanRouterConfig)
	return []vlanDeviceInput{
		{
			ID: "router-id", Name: "Router", Address: "192.168.1.1", Role: "router", MAC: "aa:bb:cc:00:00:01",
			Reachable: true, Obs: parseVLANObservation(vlanRouterOutput), Cfg: parseNetworkConfig(routerCfg),
			PortLabels: map[string]string{"lan2": "Living room TV"},
		},
		{
			ID: "ap-id", Name: "Attic AP", Address: "192.168.1.10", Role: "access_point",
			MAC:       "aa:bb:cc:00:00:10",
			Reachable: true,
			Obs: parseVLANObservation(`release 24.10.0
kind br-lan bridge
link br-lan up 0
kind lan1 ethernet
link lan1 up 1000
kind eth0 conduit
link eth0 up 1000
brport br-lan lan1 1
fdb br-lan AA:BB:CC:00:00:01 01 00
`),
			Cfg: parseNetworkConfig(func() uciConfig {
				cfg, _ := parseUCIExport(`package network

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'

config interface 'lan'
	option device 'br-lan'
	option proto 'static'
`)
				return cfg
			}()),
		},
		{ID: "off-id", Name: "Garage AP", Address: "192.168.1.20", Role: "access_point", Reachable: false, Reason: vlanReasonNoSSH},
	}
}

func TestBuildVLANTopology(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	top := buildVLANTopology(vlanTestInputs(), now)
	if len(top.Devices) != 3 || len(top.Links) != 2 {
		t.Fatalf("devices=%d links=%d", len(top.Devices), len(top.Links))
	}
	if !top.CheckedAt.Equal(now) {
		t.Fatalf("checked at %v", top.CheckedAt)
	}
	var router, ap, off *vlanTopologyDevice
	for i := range top.Devices {
		switch top.Devices[i].DeviceID {
		case "router-id":
			router = &top.Devices[i]
		case "ap-id":
			ap = &top.Devices[i]
		case "off-id":
			off = &top.Devices[i]
		}
	}
	if router == nil || ap == nil || off == nil {
		t.Fatalf("missing device: %#v", top.Devices)
	}
	if router.Status != "ready" || router.Switch != "dsa" || router.Release != "25.12.6" {
		t.Fatalf("router %#v", router)
	}
	if len(router.Ports) != 3 {
		t.Fatalf("router ports %#v", router.Ports)
	}
	lan2 := router.Ports[1]
	if lan2.Name != "lan2" || !lan2.Present || !lan2.Up || lan2.SpeedMbps != 1000 {
		t.Fatalf("lan2 %#v", lan2)
	}
	if lan2.Label != "Living room TV" {
		t.Fatalf("lan2 note = %q", lan2.Label)
	}
	if len(lan2.VLANs) != 2 || lan2.VLANs[0].ID != 1 || !lan2.VLANs[1].Tagged {
		t.Fatalf("lan2 vlans %#v", lan2.VLANs)
	}
	if ap.Status != "ready" || ap.Switch != "dsa" {
		t.Fatalf("ap %#v", ap)
	}
	if off.Status != "unreadable" || off.Reason != vlanReasonNoSSH {
		t.Fatalf("offline %#v", off)
	}
	if top.Warnings != nil {
		t.Fatalf("a router is enrolled, no warning expected: %v", top.Warnings)
	}
	var apLink *vlanTopologyLink
	for i := range top.Links {
		if top.Links[i].DeviceID == "ap-id" {
			apLink = &top.Links[i]
		}
		if top.Links[i].DeviceID == "router-id" {
			t.Fatalf("the router must not get an uplink: %#v", top.Links[i])
		}
	}
	if apLink == nil || apLink.BehindDeviceName != "Router" || apLink.Port != "lan2" || apLink.Kind != "wired" || apLink.MACHint != "aa:bb:cc:••:••:••" {
		t.Fatalf("ap link %#v", apLink)
	}
}

func TestBuildVLANTopologyWirelessBackhaulAndUnknownLink(t *testing.T) {
	t.Parallel()
	inputs := []vlanDeviceInput{
		{
			ID: "r", Name: "Router", Address: "192.168.1.1", Role: "router", Reachable: true,
			Obs: parseVLANObservation(`release 25.12.6
kind br-lan bridge
kind phy1-ap0 wifi
neigh 192.168.1.30 aa:bb:cc:00:00:30
neigh 192.168.1.31 aa:bb:cc:00:00:31
brport br-lan phy1-ap0 3
fdb br-lan AA:BB:CC:00:00:30 03 00
`),
			Cfg: parseNetworkConfig(uciConfig{"network.lan": "interface", "network.lan.proto": "static"}),
		},
		{ID: "mesh", Name: "Mesh AP", Address: "192.168.1.30", Role: "access_point", MAC: "aa:bb:cc:00:00:30", Reachable: false},
		{ID: "lost", Name: "Lost AP", Address: "192.168.1.31", Role: "access_point", MAC: "aa:bb:cc:00:00:31", Reachable: false},
	}
	top := buildVLANTopology(inputs, time.Now())
	kinds := map[string]string{}
	notes := map[string]string{}
	for _, l := range top.Links {
		kinds[l.DeviceID], notes[l.DeviceID] = l.Kind, l.Note
	}
	if kinds["mesh"] != "wifi" || !strings.Contains(notes["mesh"], "Wireless backhaul") {
		t.Fatalf("mesh link %#v", top.Links)
	}
	if kinds["lost"] != "unknown" || notes["lost"] == "" {
		t.Fatalf("lost link %#v", top.Links)
	}
}

func TestBuildVLANTopologyUnsupportedDevices(t *testing.T) {
	t.Parallel()
	swcfg, _ := parseUCIExport(`package network

config switch
	option name 'switch0'

config switch_vlan
	option device 'switch0'
	option vlan '1'
	option ports '0 1 2 5t'
`)
	oldcfg, _ := parseUCIExport(`package network

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'
`)
	inputs := []vlanDeviceInput{
		{
			ID: "sw", Name: "Old Switch", Address: "192.168.1.2", Role: "access_point", Reachable: true,
			Obs: parseVLANObservation("release 24.10.0\nkind br-lan bridge\nlink br-lan up 0\n"), Cfg: parseNetworkConfig(swcfg),
		},
		{
			ID: "old", Name: "Old AP", Address: "192.168.1.3", Role: "access_point", Reachable: true,
			Obs: parseVLANObservation("release 22.03.7\nkind br-lan bridge\nlink br-lan up 0\n"), Cfg: parseNetworkConfig(oldcfg),
		},
		{
			ID: "nolAN", Name: "Odd Device", Address: "192.168.1.4", Role: "access_point", Reachable: true,
			Obs: parseVLANObservation("release 25.12.6\n"), Cfg: networkConfigInfo{},
		},
	}
	top := buildVLANTopology(inputs, time.Now())
	byID := map[string]vlanTopologyDevice{}
	for _, d := range top.Devices {
		byID[d.DeviceID] = d
	}
	if d := byID["sw"]; d.Status != "unsupported" || d.Reason != vlanReasonSw || d.Switch != "swconfig" {
		t.Fatalf("swconfig device %#v", d)
	}
	if d := byID["old"]; d.Status != "unsupported" || d.Reason != vlanReasonOld {
		t.Fatalf("old device %#v", d)
	}
	if d := byID["nolAN"]; d.Status != "unsupported" || d.Reason != vlanReasonNoLAN {
		t.Fatalf("unknown device %#v", d)
	}
	if len(top.Warnings) != 1 || !strings.Contains(top.Warnings[0], "router") {
		t.Fatalf("router warning %#v", top.Warnings)
	}
}

func TestBuildVLANTopologyWarnsWhenNoVLAN1(t *testing.T) {
	t.Parallel()
	cfg, _ := parseUCIExport(`package network

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'

config bridge-vlan
	option device 'br-lan'
	option vlan '20'
	list ports 'lan1:t'
`)
	inputs := []vlanDeviceInput{{
		ID: "r", Name: "Router", Address: "192.168.1.1", Role: "router", Reachable: true,
		Obs: parseVLANObservation("release 25.12.6\nkind br-lan bridge\nkind eth0 conduit\nlink br-lan up 0\nlink lan1 up 1000\nbrport br-lan lan1 1\n"),
		Cfg: parseNetworkConfig(cfg),
	}}
	top := buildVLANTopology(inputs, time.Now())
	if len(top.Devices) != 1 || len(top.Devices[0].Warnings) == 0 {
		t.Fatalf("expected a management-VLAN warning: %#v", top.Devices)
	}
}

// With bridge-vlan sections, an addressed interface left on the bare bridge is flagged.
func TestCheckManagementVLANIgnoresVLANsOnOtherBridges(t *testing.T) {
	t.Parallel()
	// Filtering is per bridge: a VLAN on br-guest does not mean br-lan filters, so an
	// address on the bare br-lan is not the lockout shape and must not be flagged as one.
	cfg, err := parseUCIExport(`package network

config device
	option name 'br-guest'
	option type 'bridge'
	list ports 'lan3'

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'

config bridge-vlan
	option device 'br-guest'
	option vlan '30'
	list ports 'lan3:u*'

config interface 'lan'
	option device 'br-lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'
`)
	if err != nil {
		t.Fatal(err)
	}
	if got := checkManagementVLAN(parseNetworkConfig(cfg)); strings.Contains(got, "without a VLAN") {
		t.Fatalf("a VLAN on another bridge must not flag br-lan: %q", got)
	}
}

func TestCheckManagementVLANFlagsBareBridgeAddress(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(strings.Replace(vlanRouterConfig, "option device 'br-lan.1'", "option device 'br-lan'", 1))
	if err != nil {
		t.Fatal(err)
	}
	got := checkManagementVLAN(parseNetworkConfig(cfg))
	if !strings.Contains(got, "without a VLAN") {
		t.Fatalf("bare bridge address not flagged: %q", got)
	}
	if vlan1Ready(cfg, parseNetworkConfig(cfg)) {
		t.Fatal("VLAN 1 must not be ready while the address is on the bare bridge")
	}
}

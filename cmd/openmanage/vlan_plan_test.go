package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/vlanplan"
)

const vlanPlanRouterConfig = `package network

config interface 'loopback'
	option device 'lo'
	option proto 'static'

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

config interface 'lan'
	option device 'br-lan.1'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'

config interface 'wan'
	option device 'eth1'
	option proto 'dhcp'

package firewall

config zone
	option name 'lan'
	list network 'lan'

config zone
	option name 'wan'
	list network 'wan'

config forwarding
	option src 'lan'
	option dest 'wan'
`

const vlanPlanAPConfig = `package network

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'

config bridge-vlan
	option device 'br-lan'
	option vlan '1'
	list ports 'lan1:u*'

config interface 'lan'
	option device 'br-lan.1'
	option proto 'static'
	option ipaddr '192.168.1.10'
	option netmask '255.255.255.0'
`

const vlanPlanAPObservation = `release 24.10.0
kind br-lan bridge
link br-lan up 0
kind lan1 ethernet
link lan1 up 1000
kind eth0 conduit
link eth0 up 1000
neigh 192.168.1.1 aa:bb:cc:00:00:01
brport br-lan lan1 1
fdb br-lan AA:BB:CC:00:00:01 01 00
route 192.168.1.0/24
`

func vlanPlanTestInputs() []vlanPlanInput {
	routerCfg, err := parseUCIExport(vlanPlanRouterConfig)
	if err != nil {
		panic(err)
	}
	apCfg, err := parseUCIExport(vlanPlanAPConfig)
	if err != nil {
		panic(err)
	}
	return []vlanPlanInput{
		{
			ID: "router-id", Name: "Router", Address: "192.168.1.1", Role: "router", MAC: "aa:bb:cc:00:00:01", Reachable: true,
			Obs: parseVLANObservation(vlanRouterOutput), Cfg: routerCfg,
			Net: parseNetworkConfig(routerCfg), Firewall: parseFirewallConfig(routerCfg),
		},
		{
			ID: "ap-id", Name: "Attic AP", Address: "192.168.1.10", Role: "access_point", MAC: "aa:bb:cc:00:00:10", Reachable: true,
			Obs: parseVLANObservation(vlanPlanAPObservation), Cfg: apCfg,
			Net: parseNetworkConfig(apCfg), Firewall: parseFirewallConfig(apCfg),
		},
	}
}

func planChange(changes []configChange, path string) (configChange, bool) {
	for _, c := range changes {
		if c.Path == path {
			return c, true
		}
	}
	return configChange{}, false
}

func TestBuildVLANPlanGuestRouterAndAP(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	plan, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "guest"}, now)
	if msg != "" {
		t.Fatal(msg)
	}
	if plan.Name != "guest" || plan.VLANID != 20 || plan.Subnet != "192.168.20.0/24" || plan.Gateway != "192.168.20.1" {
		t.Fatalf("plan %#v", plan)
	}
	if !plan.AutoID || !plan.AutoNet || !plan.ReadOnly {
		t.Fatalf("flags %#v", plan)
	}
	if hasBlocker(plan.Findings) {
		t.Fatalf("unexpected blockers: %#v", plan.Findings)
	}
	if len(plan.Devices) != 2 || len(plan.Switches) != 1 {
		t.Fatalf("devices=%d switches=%d", len(plan.Devices), len(plan.Switches))
	}
	router := plan.Devices[0]
	if router.Role != "router" || router.Status != "ready" {
		t.Fatalf("router plan %#v", router)
	}
	checks := map[string]string{
		"network.vlan20":         "bridge-vlan",
		"network.vlan20.ports":   "lan2:t",
		"network.guest":          "interface",
		"network.guest.device":   "br-lan.20",
		"network.guest.ipaddr":   "192.168.20.1",
		"dhcp.guest":             "dhcp",
		"dhcp.guest.interface":   "guest",
		"firewall.guest":         "zone",
		"firewall.guest.name":    "guest",
		"firewall.fwd_guest_wan": "forwarding",
		"firewall.guest_dhcp":    "rule",
		"firewall.guest_dns":     "rule",
	}
	for path, want := range checks {
		c, ok := planChange(router.Changes, path)
		if !ok || c.New != want {
			t.Fatalf("router change %s = %#v (found %v), want %q", path, c, ok, want)
		}
	}
	ap := plan.Devices[1]
	if ap.Role != "access_point" || ap.Status != "ready" {
		t.Fatalf("ap plan %#v", ap)
	}
	if c, ok := planChange(ap.Changes, "network.vlan20.ports"); !ok || c.New != "lan1:t" {
		t.Fatalf("ap trunk %#v", c)
	}
	if c, ok := planChange(ap.Changes, "network.guest.device"); !ok || c.New != "br-lan.20" {
		t.Fatalf("ap interface %#v", c)
	}
	if c, ok := planChange(ap.Changes, "network.guest.proto"); !ok || c.New != "none" {
		t.Fatalf("ap proto %#v", c)
	}
	sw := plan.Switches[0]
	if sw.RouterPort != "lan2" || sw.APPort != "lan1" || sw.VLANID != 20 || len(sw.Steps) == 0 {
		t.Fatalf("switch instructions %#v", sw)
	}
	steps := strings.Join(sw.Steps, " ")
	for _, want := range []string{"Hybrid", "VLAN 1", "native VLAN"} {
		if !strings.Contains(steps, want) {
			t.Errorf("switch checklist missing %q: %v", want, sw.Steps)
		}
	}
	// The LAN, its DHCP and the management address are untouched.
	for _, path := range []string{"network.lan", "network.lan.ipaddr", "dhcp.lan"} {
		if _, ok := planChange(router.Changes, path); ok {
			t.Fatalf("plan must not change %s", path)
		}
	}
}

func TestBuildVLANPlanSkipsUsedIDAndSubnet(t *testing.T) {
	t.Parallel()
	inputs := vlanPlanTestInputs()
	// Add an existing VLAN 20 on the router and a route that covers the next candidate.
	inputs[0].Cfg["network.vlan20"] = "bridge-vlan"
	inputs[0].Cfg["network.vlan20.device"] = "br-lan"
	inputs[0].Cfg["network.vlan20.vlan"] = "20"
	inputs[0].Cfg["network.vlan20.ports"] = "lan2:t"
	inputs[0].Net = parseNetworkConfig(inputs[0].Cfg)
	inputs[0].Obs.Routes = append(inputs[0].Obs.Routes, "192.168.30.0/24")

	plan, msg := buildVLANPlan(inputs, vlanPlanRequest{Preset: "guest"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if plan.VLANID != 40 || plan.Subnet != "192.168.40.0/24" {
		t.Fatalf("id suggestion %d %s", plan.VLANID, plan.Subnet)
	}

	used := 20
	blocked, msg := buildVLANPlan(inputs, vlanPlanRequest{Preset: "guest", VLANID: &used}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	found := false
	for _, f := range blocked.Findings {
		if f.Code == "vlan_in_use" && f.Severity == "blocker" {
			found = true
		}
	}
	if !found || len(blocked.Devices) != 0 {
		t.Fatalf("expected a VLAN-in-use blocker: %#v", blocked)
	}
}

func TestBuildVLANPlanSubnetClash(t *testing.T) {
	t.Parallel()
	plan, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "guest", Subnet: "192.168.1.0/24"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	found := false
	for _, f := range plan.Findings {
		if f.Code == "subnet_clash" && f.Severity == "blocker" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a subnet clash: %#v", plan.Findings)
	}
}

func TestBuildVLANPlanNameSuffixAndGuestNote(t *testing.T) {
	t.Parallel()
	inputs := vlanPlanTestInputs()
	inputs[0].Cfg["network.guest"] = "interface"
	inputs[0].Cfg["network.guest.proto"] = "static"
	inputs[0].Net = parseNetworkConfig(inputs[0].Cfg)
	plan, msg := buildVLANPlan(inputs, vlanPlanRequest{Preset: "guest"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if plan.Name != "guest2" {
		t.Fatalf("name %q", plan.Name)
	}
	found := false
	for _, f := range plan.Findings {
		if f.Code == "existing_guest" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected an existing-guest note: %#v", plan.Findings)
	}
}

func TestBuildVLANPlanRouterOnly(t *testing.T) {
	t.Parallel()
	inputs := vlanPlanTestInputs()[:1]
	plan, msg := buildVLANPlan(inputs, vlanPlanRequest{Preset: "guest"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if len(plan.Devices) != 1 || len(plan.Switches) != 0 {
		t.Fatalf("plan %#v", plan)
	}
	router := plan.Devices[0]
	if c, ok := planChange(router.Changes, "network.dev_guest"); !ok || c.New != "device" {
		t.Fatalf("separate bridge %#v", c)
	}
	if c, ok := planChange(router.Changes, "network.guest.device"); !ok || c.New != "br-guest" {
		t.Fatalf("interface device %#v", c)
	}
	if _, ok := planChange(router.Changes, "network.vlan20"); ok {
		t.Fatal("router-only plan must not add a tagged VLAN")
	}
	found := false
	for _, f := range plan.Findings {
		if f.Code == "router_only" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a router-only note: %#v", plan.Findings)
	}
}

func TestBuildVLANPlanWirelessBackhaulBlocks(t *testing.T) {
	t.Parallel()
	inputs := vlanPlanTestInputs()
	inputs[1].Obs = parseVLANObservation(`release 24.10.0
kind br-lan bridge
link br-lan up 0
kind phy0-ap0 wifi
link phy0-ap0 up 0
neigh 192.168.1.1 aa:bb:cc:00:00:01
brport br-lan phy0-ap0 3
fdb br-lan AA:BB:CC:00:00:01 03 00
`)
	plan, msg := buildVLANPlan(inputs, vlanPlanRequest{Preset: "guest"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	found := false
	for _, f := range plan.Findings {
		if f.Code == "wireless_backhaul" && f.Severity == "blocker" {
			found = true
		}
	}
	if !found || len(plan.Switches) != 0 {
		t.Fatalf("expected a wireless-backhaul blocker: %#v", plan)
	}
}

func TestBuildVLANPlanReusesExistingZone(t *testing.T) {
	t.Parallel()
	inputs := vlanPlanTestInputs()
	inputs[0].Cfg["firewall.guest_zone"] = "zone"
	inputs[0].Cfg["firewall.guest_zone.name"] = "guest"
	inputs[0].Cfg["firewall.guest_zone.network"] = "guest"
	inputs[0].Cfg["firewall.guest_zone.input"] = "REJECT"
	inputs[0].Cfg["firewall.guest_zone.forward"] = "REJECT"
	inputs[0].Firewall = parseFirewallConfig(inputs[0].Cfg)
	plan, msg := buildVLANPlan(inputs, vlanPlanRequest{Preset: "guest"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if _, ok := planChange(plan.Devices[0].Changes, "firewall.guest_zone"); ok {
		t.Fatal("an existing zone with the right network must be reused")
	}
}

func TestZoneBlocksValue(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"", "REJECT", "reject", " DROP ", "drop"} {
		if !vlanplan.ZoneBlocksValue(v) {
			t.Errorf("%q must block", v)
		}
	}
	for _, v := range []string{"ACCEPT", "accept", "pass"} {
		if vlanplan.ZoneBlocksValue(v) {
			t.Errorf("%q must not block", v)
		}
	}
}

// An existing zone that leaves input/forward unset uses the OpenWrt default REJECT; DROP
// is equally safe. Both must stay reusable instead of producing a false blocker.
func TestBuildVLANPlanAcceptsDefaultAndDropZonePolicies(t *testing.T) {
	t.Parallel()
	for _, policies := range [][2]string{{"", ""}, {"DROP", "DROP"}} {
		inputs := vlanPlanTestInputs()
		inputs[0].Cfg["firewall.guest_zone"] = "zone"
		inputs[0].Cfg["firewall.guest_zone.name"] = "guest"
		inputs[0].Cfg["firewall.guest_zone.network"] = "guest"
		if policies[0] != "" {
			inputs[0].Cfg["firewall.guest_zone.input"] = policies[0]
		}
		if policies[1] != "" {
			inputs[0].Cfg["firewall.guest_zone.forward"] = policies[1]
		}
		inputs[0].Firewall = parseFirewallConfig(inputs[0].Cfg)
		plan, msg := buildVLANPlan(inputs, vlanPlanRequest{Preset: "guest"}, time.Now())
		if msg != "" {
			t.Fatal(msg)
		}
		if hasBlocker(plan.Findings) {
			t.Fatalf("policies %q/%q must be safe: %#v", policies[0], policies[1], plan.Findings)
		}
	}
}

// Reusing a zone that does not reject input would expose the router admin pages to the
// new network. The plan must stop instead of silently accepting it.
func TestBuildVLANPlanRejectsUnsafeExistingZone(t *testing.T) {
	t.Parallel()
	inputs := vlanPlanTestInputs()
	inputs[0].Cfg["firewall.guest_zone"] = "zone"
	inputs[0].Cfg["firewall.guest_zone.name"] = "guest"
	inputs[0].Cfg["firewall.guest_zone.network"] = "guest"
	inputs[0].Cfg["firewall.guest_zone.input"] = "ACCEPT"
	inputs[0].Cfg["firewall.guest_zone.forward"] = "ACCEPT"
	inputs[0].Firewall = parseFirewallConfig(inputs[0].Cfg)
	plan, msg := buildVLANPlan(inputs, vlanPlanRequest{Preset: "guest"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if !hasBlocker(plan.Findings) {
		t.Fatalf("expected a firewall-policy blocker: %#v", plan.Findings)
	}
}

func TestBuildVLANPlanRejectsZoneNameConflict(t *testing.T) {
	t.Parallel()
	inputs := vlanPlanTestInputs()
	inputs[0].Cfg["firewall.guest_zone"] = "zone"
	inputs[0].Cfg["firewall.guest_zone.name"] = "guest"
	inputs[0].Cfg["firewall.guest_zone.network"] = "iot"
	inputs[0].Firewall = parseFirewallConfig(inputs[0].Cfg)
	plan, msg := buildVLANPlan(inputs, vlanPlanRequest{Preset: "guest"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if !hasBlocker(plan.Findings) {
		t.Fatalf("expected a zone-name blocker: %#v", plan.Findings)
	}
}

func TestBuildVLANPlanPresetFirewall(t *testing.T) {
	t.Parallel()
	iot, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "iot", HomeAssistantIP: "192.168.1.50"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if c, ok := planChange(iot.Devices[0].Changes, "firewall.iot_ha_mqtt.dest_ip"); !ok || c.New != "192.168.1.50" {
		t.Fatalf("iot pinhole %#v", c)
	}
	if c, ok := planChange(iot.Devices[0].Changes, "firewall.iot_ha_mqtt.dest_port"); !ok || c.New != "1883" {
		t.Fatalf("iot pinhole port %#v", c)
	}
	if _, ok := planChange(iot.Devices[0].Changes, "firewall.fwd_lan_iot"); !ok {
		t.Fatal("IoT must let the LAN reach it")
	}
	if _, ok := planChange(iot.Devices[0].Changes, "firewall.fwd_iot_wan"); !ok {
		t.Fatal("IoT must reach the Internet")
	}
	if _, ok := planChange(iot.Devices[0].Changes, "network.iot.ip6assign"); !ok {
		t.Fatal("the new network must stay IPv4-only")
	}

	cam, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "cameras", NVRIP: "192.168.1.60"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if _, ok := planChange(cam.Devices[0].Changes, "firewall.fwd_cameras_wan"); ok {
		t.Fatal("cameras must not get an Internet forwarding")
	}
	if _, ok := planChange(cam.Devices[0].Changes, "firewall.cameras_ntp"); !ok {
		t.Fatal("cameras need NTP from the router")
	}
	if c, ok := planChange(cam.Devices[0].Changes, "firewall.cameras_nvr_554.dest_ip"); !ok || c.New != "192.168.1.60" {
		t.Fatalf("camera NVR pinhole %#v", c)
	}

	noHA, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "iot"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if _, ok := planChange(noHA.Devices[0].Changes, "firewall.iot_ha_mqtt"); ok {
		t.Fatal("no Home Assistant address must mean no broad LAN pinhole")
	}

	custom, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "custom"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if _, ok := planChange(custom.Devices[0].Changes, "firewall.fwd_custom_wan"); ok {
		t.Fatal("Custom must not allow Internet until the user picks it")
	}
	if _, ok := planChange(custom.Devices[0].Changes, "firewall.custom_ntp"); !ok {
		t.Fatal("every network gets NTP to the router")
	}
	// Custom: the user's own pinholes and the NVR pinhole work; Guest stays locked.
	reach := true
	own, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "custom", LANReach: &reach,
		NVRIP: "192.168.1.60", ExtraPinholes: "192.168.1.50:8123, 192.168.1.51:5353/udp"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if c, ok := planChange(own.Devices[0].Changes, "firewall.custom_nvr_554.dest_ip"); !ok || c.New != "192.168.1.60" {
		t.Fatalf("custom NVR pinhole %#v", c)
	}
	if c, ok := planChange(own.Devices[0].Changes, "firewall.custom_pin_2.proto"); !ok || c.New != "udp" {
		t.Fatalf("custom own pinhole %#v", c)
	}
	if _, ok := planChange(own.Devices[0].Changes, "firewall.fwd_custom_wan"); ok {
		t.Fatal("own pinholes must not open the Internet")
	}
	guestPin, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "guest", ExtraPinholes: "192.168.1.50:8123"}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if _, ok := planChange(guestPin.Devices[0].Changes, "firewall.guest_pin_1"); ok {
		t.Fatal("guest must stay locked: no pinholes")
	}
	for _, bad := range []string{"8.8.8.8:53", "192.168.1.50", "192.168.1.50:99999", "192.168.1.50:80/icmp"} {
		if _, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "custom", ExtraPinholes: bad}, time.Now()); msg == "" {
			t.Fatalf("bad pinhole %q accepted", bad)
		}
	}
	services, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "guest",
		DNSServers:  []vlanServiceTarget{{Address: "192.168.1.10", Port: 53}, {Address: "192.168.1.10", Port: 5353}},
		DHCPServers: []vlanServiceTarget{{Address: "10.0.0.54"}},
	}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	if _, ok := planChange(services.Devices[0].Changes, "firewall.guest_dns_1.dest_port"); !ok {
		t.Fatal("the second DNS port must get its own rule")
	}
	if c, ok := planChange(services.Devices[0].Changes, "firewall.guest_dns_1.dest_port"); ok && c.New != "5353" {
		t.Fatalf("second DNS port %#v", c)
	}
	if !hasCode(services.Findings, "dhcp_relay") {
		t.Fatal("an external DHCP server must warn about a relay")
	}
	if _, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "guest", DNSServers: []vlanServiceTarget{{Address: "8.8.8.8"}}}, time.Now()); !strings.Contains(msg, "private") {
		t.Fatalf("public DNS address: %q", msg)
	}
	if _, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "guest", DNSServers: []vlanServiceTarget{{Address: "192.168.1.10", Port: 70000}}}, time.Now()); !strings.Contains(msg, "ports") {
		t.Fatalf("bad DNS port: %q", msg)
	}
	if _, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "iot", HomeAssistantIP: "8.8.8.8"}, time.Now()); !strings.Contains(msg, "private") {
		t.Fatalf("public pinhole address: %q", msg)
	}
	if _, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "cameras", NVRPorts: "70000"}, time.Now()); !strings.Contains(msg, "ports") {
		t.Fatalf("bad NVR port: %q", msg)
	}
}

func TestBuildVLANPlanGuestIsInternetOnly(t *testing.T) {
	t.Parallel()
	no, yes := false, true
	plan, msg := buildVLANPlan(vlanPlanTestInputs(), vlanPlanRequest{Preset: "guest", Internet: &no, LANReach: &yes, LANReaches: &yes}, time.Now())
	if msg != "" {
		t.Fatal(msg)
	}
	for _, d := range plan.Devices {
		if d.Role != "router" {
			continue
		}
		if _, ok := planChange(d.Changes, "firewall.fwd_guest_wan"); !ok {
			t.Fatal("guest must still reach the Internet")
		}
		if _, ok := planChange(d.Changes, "firewall.fwd_lan_guest"); ok {
			t.Fatal("the LAN must not reach guest")
		}
		if _, ok := planChange(d.Changes, "firewall.fwd_guest_lan"); ok {
			t.Fatal("guest must not reach the LAN")
		}
	}
	if !hasCode(plan.Findings, "guest_locked") {
		t.Fatalf("expected a guest-locked note: %#v", plan.Findings)
	}
}

func TestBuildVLANPlanValidation(t *testing.T) {
	t.Parallel()
	inputs := vlanPlanTestInputs()
	cases := []struct {
		req vlanPlanRequest
		msg string
	}{
		{vlanPlanRequest{Preset: "nope"}, "preset"},
		{vlanPlanRequest{Preset: "guest", Name: "LAN"}, "name"},
		{vlanPlanRequest{Preset: "guest", Name: "bad name"}, "name"},
		{vlanPlanRequest{Preset: "guest", Subnet: "8.8.8.0/24"}, "private"},
		{vlanPlanRequest{Preset: "guest", Subnet: "192.168.20.0/31"}, "prefix"},
		{vlanPlanRequest{Preset: "guest", Subnet: "not-a-subnet"}, "CIDR"},
	}
	for _, c := range cases {
		_, msg := buildVLANPlan(inputs, c.req, time.Now())
		if !strings.Contains(msg, c.msg) {
			t.Errorf("%+v: msg %q does not contain %q", c.req, msg, c.msg)
		}
	}
	bad := 5000
	if _, msg := buildVLANPlan(inputs, vlanPlanRequest{Preset: "guest", VLANID: &bad}, time.Now()); !strings.Contains(msg, "vlan_id") {
		t.Errorf("bad vlan id: %q", msg)
	}
}

func TestVLANPlanPresetsAndPools(t *testing.T) {
	t.Parallel()
	if len(vlanPresets) != 4 {
		t.Fatalf("presets %#v", vlanPresets)
	}
	_, n20, _ := net.ParseCIDR("192.168.20.0/24")
	if start, limit := vlanplan.DHCPPool(n20); start != 100 || limit != 100 {
		t.Fatalf("pool /24 %d %d", start, limit)
	}
	_, n28, _ := net.ParseCIDR("192.168.20.0/28")
	if start, limit := vlanplan.DHCPPool(n28); start < 2 || limit < 1 || start+limit > 14 {
		t.Fatalf("pool /28 %d %d", start, limit)
	}
	if vlanplan.SubnetForID(300).String() != "10.1.44.0/24" {
		t.Fatalf("subnet for 300: %s", vlanplan.SubnetForID(300))
	}
	if vlanplan.FirstHost(n20) != "192.168.20.1" {
		t.Fatalf("gateway %s", vlanplan.FirstHost(n20))
	}
}

func TestParseFirewallConfig(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(vlanPlanRouterConfig)
	if err != nil {
		t.Fatal(err)
	}
	fw := parseFirewallConfig(cfg)
	if len(fw.Zones) != 2 || fw.Zones[0].Name != "lan" || fw.Zones[0].Networks[0] != "lan" {
		t.Fatalf("zones %#v", fw.Zones)
	}
	if !fw.Forwardings["lan\x00wan"] {
		t.Fatalf("forwardings %#v", fw.Forwardings)
	}
}

func TestVLANPlanIsAdminOnly(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"operator", "readonly"} {
		req := httptest.NewRequest("POST", "/api/network/vlan-plan", strings.NewReader(`{"preset":"guest"}`))
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
		rec := httptest.NewRecorder()
		(&app{}).postVLANPlan(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: status %d", role, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	(&app{}).postVLANPlan(rec, httptest.NewRequest("POST", "/api/network/vlan-plan", strings.NewReader(`{}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous: status %d", rec.Code)
	}
}

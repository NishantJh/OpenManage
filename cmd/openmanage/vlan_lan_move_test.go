package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/NishantJh/OpenManage/cmd/openmanage/vlanplan"
)

const vlanBareLanConfig = `package network

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'

config interface 'lan'
	option device 'br-lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'

config interface 'mgmt'
	option device 'br-lan'
	option proto 'static'
	option ipaddr '192.168.2.1'
	option netmask '255.255.255.0'

config interface 'wan'
	option device 'eth1'
	option proto 'dhcp'
`

func bareLanDevice(t *testing.T) vlanPlanInput {
	t.Helper()
	cfg, err := parseUCIExport(vlanBareLanConfig)
	if err != nil {
		t.Fatal(err)
	}
	return vlanPlanInput{Cfg: cfg, Net: parseNetworkConfig(cfg)}
}

func TestPlanVLAN1MovesBareBridgeInterfaces(t *testing.T) {
	t.Parallel()
	in := bareLanDevice(t)
	after := cloneUCI(in.Cfg)
	var d vlanPlanDevice
	vlanplan.PlanVLAN1(vlanplan.Target{Cfg: after, Net: in.Net, Bridge: "br-lan"}, &d)
	for _, name := range []string{"lan", "mgmt"} {
		if after["network."+name+".device"] != "br-lan.1" {
			t.Fatalf("%s not moved: %q", name, after["network."+name+".device"])
		}
	}
	if after["network.wan.device"] != "eth1" {
		t.Fatal("wan must not move")
	}
	if !strings.Contains(strings.Join(d.Summary, "\n"), "Move lan, mgmt to br-lan.1") {
		t.Fatalf("summary %#v", d.Summary)
	}
}

func TestPlanVLAN1LeavesFilteringBridgeAlone(t *testing.T) {
	t.Parallel()
	// A bridge that already filters (VLAN 20, but no VLAN 1) must not have its address
	// moved; only the missing VLAN 1 section is added.
	cfg, err := parseUCIExport(`package network

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'
	list ports 'lan2'

config bridge-vlan
	option device 'br-lan'
	option vlan '20'
	list ports 'lan2:t'

config interface 'lan'
	option device 'br-lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'
`)
	if err != nil {
		t.Fatal(err)
	}
	after := cloneUCI(cfg)
	var d vlanPlanDevice
	vlanplan.PlanVLAN1(vlanplan.Target{Cfg: after, Net: parseNetworkConfig(cfg), Bridge: "br-lan"}, &d)
	if after["network.lan.device"] != "br-lan" {
		t.Fatalf("a bridge that already filters must not be touched: %q", after["network.lan.device"])
	}
	foundVLAN1 := false
	for _, sec := range uciSections(after, "network", "bridge-vlan") {
		if after["network."+sec+".vlan"] == "1" && after["network."+sec+".device"] == "br-lan" {
			foundVLAN1 = true
		}
	}
	if !foundVLAN1 {
		t.Fatal("the missing VLAN 1 section must still be added")
	}
}

func TestPlanVLAN1SkipsAddresslessInterfaces(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(`package network

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'

config interface 'lan'
	option device 'br-lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'

config interface 'mgmt'
	option device 'br-lan'
	option proto 'none'

config interface 'spare'
	option device 'br-lan'
	option proto 'static'
	option ipaddr '192.168.3.1'
	option netmask '255.255.255.0'
	option disabled '1'
`)
	if err != nil {
		t.Fatal(err)
	}
	after := cloneUCI(cfg)
	var d vlanPlanDevice
	vlanplan.PlanVLAN1(vlanplan.Target{Cfg: after, Net: parseNetworkConfig(cfg), Bridge: "br-lan"}, &d)
	if after["network.lan.device"] != "br-lan.1" {
		t.Fatalf("the addressed interface must move: %q", after["network.lan.device"])
	}
	for _, name := range []string{"mgmt", "spare"} {
		if after["network."+name+".device"] != "br-lan" {
			t.Fatalf("%s holds no live address and must not move: %q", name, after["network."+name+".device"])
		}
	}
	if summary := strings.Join(d.Summary, "\n"); !strings.Contains(summary, "Move lan to br-lan.1") || strings.Contains(summary, "mgmt") || strings.Contains(summary, "spare") {
		t.Fatalf("summary must name only the moved interface: %#v", d.Summary)
	}
}

func TestPlanVLAN1MovesLegacyIfname(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(`package network

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'

config interface 'lan'
	option ifname 'br-lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'
`)
	if err != nil {
		t.Fatal(err)
	}
	after := cloneUCI(cfg)
	var d vlanPlanDevice
	vlanplan.PlanVLAN1(vlanplan.Target{Cfg: after, Net: parseNetworkConfig(cfg), Bridge: "br-lan"}, &d)
	if after["network.lan.device"] != "br-lan.1" {
		t.Fatalf("legacy ifname interface not moved: %q", after["network.lan.device"])
	}
	if _, ok := after["network.lan.ifname"]; ok {
		t.Fatal("the legacy ifname option must be dropped once device is set")
	}
}

func TestVLANUndoRefusesWhileAnotherVLANFilters(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(`package network

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'

config bridge-vlan
	option device 'br-lan'
	option vlan '20'
	list ports 'lan1:u*'

config interface 'lan'
	option device 'br-lan.1'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'
`)
	if err != nil {
		t.Fatal(err)
	}
	undoMove := []vlanApplyOp{{Kind: "set_option", Config: "network", Section: "lan", Option: "device", Value: "br-lan"}}
	if got := vlanUndoReverseMove(cfg, undoMove); !strings.Contains(got, "another VLAN") {
		t.Fatalf("a remaining bridge-vlan section must block the reverse move: %q", got)
	}
	// An undo that also removes the remaining section is safe.
	withDelete := append(append([]vlanApplyOp{}, undoMove...), vlanApplyOp{Kind: "delete_section", Config: "network", Section: "@bridge-vlan[0]"})
	if got := vlanUndoReverseMove(cfg, withDelete); got != "" {
		t.Fatalf("undo must pass once it removes the remaining section: %q", got)
	}
	// An address that is still on the bare bridge needs no reverse move at all.
	plain := cloneUCI(cfg)
	plain["network.lan.device"] = "br-lan"
	if got := vlanUndoReverseMove(plain, undoMove); got != "" {
		t.Fatalf("no reverse move needed: %q", got)
	}
}

func TestPlanAPVLANMoveAppliesAndUndoes(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport(vlanBareLanConfig)
	if err != nil {
		t.Fatal(err)
	}
	ap := &vlanPlanInput{ID: "ap", Name: "AP", Role: "access_point", Cfg: cfg, Net: parseNetworkConfig(cfg)}
	var findings []vlanPlanFinding
	plan := planAPVLAN(ap, "guest", 20, map[string]bool{"lan1": true}, &findings)
	if plan.Status != "ready" {
		t.Fatalf("plan %#v", plan)
	}
	c, ok := planChange(plan.Changes, "network.lan.device")
	if !ok || c.Old != "br-lan" || c.New != "br-lan.1" {
		t.Fatalf("lan move missing: %#v", plan.Changes)
	}
	ops, undo, msg := buildVLANApplyOps(plan.Changes)
	if msg != "" {
		t.Fatal(msg)
	}
	work := cloneUCI(cfg)
	before := cloneUCI(work)
	applyOpsForTest(work, ops)
	if !verifyVLANApply(work, ops, "") || work["network.lan.device"] != "br-lan.1" {
		t.Fatal("forward ops did not move lan")
	}
	// A device that changed since the preview no longer matches the stored guard.
	guards := vlanApplyGuards(before, ops)
	stale := cloneUCI(before)
	stale["network.lan.device"] = "br-other"
	if vlanApplyGuardsMatch(stale, guards) {
		t.Fatal("stale lan.device must fail the guard")
	}
	if !vlanApplyGuardsMatch(before, guards) {
		t.Fatal("unchanged device must match the guard")
	}
	applyOpsForTest(work, undo)
	if !reflect.DeepEqual(work, before) {
		t.Fatal("undo did not restore br-lan")
	}
}

func dhcpApCfg() map[string]string {
	return map[string]string{
		"network.lan": "interface", "network.lan.proto": "dhcp", "network.lan.device": "br-lan",
	}
}

func TestPlanVLAN1PinsMACForDHCPClient(t *testing.T) {
	t.Parallel()
	cfg := dhcpApCfg()
	var d vlanPlanDevice
	vlanplan.PlanVLAN1(vlanplan.Target{Cfg: cfg, Net: vlanplan.NetworkInfo{BridgePorts: []string{"lan1"}}, Bridge: "br-lan", MAC: "AA:BB:CC:00:11:22"}, &d)
	if cfg["network.lan.device"] != "br-lan.1" || cfg["network.lan.macaddr"] != "aa:bb:cc:00:11:22" || cfg["network.lan.clientid"] != "01aabbcc001122" {
		t.Fatalf("not pinned: %+v", cfg)
	}
}

func TestPlanVLAN1RefusesDHCPClientWithoutMAC(t *testing.T) {
	t.Parallel()
	cfg := dhcpApCfg()
	var d vlanPlanDevice
	vlanplan.PlanVLAN1(vlanplan.Target{Cfg: cfg, Net: vlanplan.NetworkInfo{BridgePorts: []string{"lan1"}}, Bridge: "br-lan"}, &d)
	if d.Status != "blocked" || d.Reason == "" {
		t.Fatalf("want blocked, got %+v", d)
	}
}

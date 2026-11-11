package main

import (
	"reflect"
	"strings"
	"testing"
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
	in := bareLanDevice(t)
	after := cloneUCI(in.Cfg)
	var d vlanPlanDevice
	planVLAN1(vlanPlanTarget{cfg: after, net: in.Net, bridge: "br-lan"}, &d)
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
	inputs := vlanPlanTestInputs()
	in := &inputs[0]
	after := cloneUCI(in.Cfg)
	after["network.lan.device"] = "br-lan"
	var d vlanPlanDevice
	planVLAN1(vlanPlanTarget{cfg: after, net: in.Net, bridge: "br-lan"}, &d)
	if after["network.lan.device"] != "br-lan" {
		t.Fatalf("a bridge that already filters must not be touched: %q", after["network.lan.device"])
	}
}

func TestPlanAPVLANMoveAppliesAndUndoes(t *testing.T) {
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

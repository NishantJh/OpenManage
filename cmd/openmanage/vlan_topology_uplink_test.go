package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// topoDev builds a reachable device whose forwarding table is fdb (MAC suffix -> port).
func topoDev(id, ip, role string, ports []string, neigh map[string]string, fdb map[string]string) vlanDeviceInput {
	var b strings.Builder
	b.WriteString("release 25.12.6\nkind br-lan bridge\n")
	for i, p := range ports {
		fmt.Fprintf(&b, "kind %s ethernet\nbrport br-lan %s %d\n", p, p, i+1)
	}
	for n, mac := range neigh {
		fmt.Fprintf(&b, "neigh %s %s\n", n, mac)
	}
	for mac, port := range fdb {
		fmt.Fprintf(&b, "fdb br-lan %s 01 00\n", mac)
		_ = port
	}
	obs := parseVLANObservation(b.String())
	for mac, port := range fdb {
		obs.FDB[strings.ToLower(mac)] = port
	}
	return vlanDeviceInput{ID: id, Name: id, Address: ip, Role: role, MAC: neigh[ip], Reachable: true, Obs: obs}
}

const (
	macR  = "aa:00:00:00:00:01"
	macS  = "aa:00:00:00:00:02"
	macS2 = "aa:00:00:00:00:03"
	macA1 = "aa:00:00:00:00:11"
	macA2 = "aa:00:00:00:00:12"
	macA3 = "aa:00:00:00:00:13"
	macD  = "aa:00:00:00:00:14"
)

func behindOf(top vlanTopology, id string) string {
	for _, l := range top.Links {
		if l.DeviceID == id {
			return l.BehindDeviceID
		}
	}
	return "?"
}

// Router -> switch -> three APs. Every AP learns every LAN MAC on its single uplink port, so the old
// "first device that knows the MAC" rule put APs behind sibling APs.
func TestTopologyApsNotBehindSiblingAps(t *testing.T) {
	t.Parallel()
	arp := map[string]string{"192.168.1.1": macR, "192.168.1.2": macS, "192.168.1.11": macA1, "192.168.1.12": macA2, "192.168.1.13": macA3}
	apFDB := map[string]string{macR: "lan1", macS: "lan1", macA1: "lan1", macA2: "lan1", macA3: "lan1"}
	inputs := []vlanDeviceInput{
		topoDev("a1", "192.168.1.11", "access_point", []string{"lan1"}, arp, apFDB),
		topoDev("a2", "192.168.1.12", "access_point", []string{"lan1"}, arp, apFDB),
		topoDev("a3", "192.168.1.13", "access_point", []string{"lan1"}, arp, apFDB),
		topoDev("router", "192.168.1.1", "router", []string{"lan1"}, arp,
			map[string]string{macS: "lan1", macA1: "lan1", macA2: "lan1", macA3: "lan1"}),
		topoDev("sw", "192.168.1.2", "access_point", []string{"p1", "p2", "p3", "p5"}, arp,
			map[string]string{macR: "p5", macA1: "p1", macA2: "p2", macA3: "p3"}),
	}
	top := buildVLANTopology(inputs, time.Now())
	for _, id := range []string{"a1", "a2", "a3"} {
		if got := behindOf(top, id); got != "sw" {
			t.Errorf("%s behind %q, want sw", id, got)
		}
	}
	if got := behindOf(top, "sw"); got != "router" {
		t.Errorf("switch behind %q, want router", got)
	}
}

// A device that is cabled straight to a router port, and a daisy chain, resolve to the nearest parent.
func TestTopologyDirectAndDaisyChain(t *testing.T) {
	t.Parallel()
	arp := map[string]string{"192.168.1.1": macR, "192.168.1.11": macA1, "192.168.1.12": macA2, "192.168.1.14": macD}
	inputs := []vlanDeviceInput{
		topoDev("router", "192.168.1.1", "router", []string{"lan1", "lan2"}, arp,
			map[string]string{macA1: "lan1", macA2: "lan1", macD: "lan2"}),
		// a1 is cabled to the router and has a2 behind it on its second port.
		topoDev("a1", "192.168.1.11", "access_point", []string{"lan1", "lan2"}, arp,
			map[string]string{macR: "lan1", macD: "lan1", macA2: "lan2"}),
		topoDev("a2", "192.168.1.12", "access_point", []string{"lan1"}, arp,
			map[string]string{macR: "lan1", macA1: "lan1", macD: "lan1"}),
		topoDev("direct", "192.168.1.14", "access_point", []string{"lan1"}, arp,
			map[string]string{macR: "lan1", macA1: "lan1", macA2: "lan1"}),
	}
	top := buildVLANTopology(inputs, time.Now())
	want := map[string]string{"a1": "router", "a2": "a1", "direct": "router"}
	for id, w := range want {
		if got := behindOf(top, id); got != w {
			t.Errorf("%s behind %q, want %s", id, got, w)
		}
	}
	for _, l := range top.Links {
		if l.DeviceID == "direct" && l.Port != "lan2" {
			t.Errorf("direct port %q, want lan2", l.Port)
		}
	}
}

// What the user wired wins over forwarding tables, including a switch OpenManage does not manage.
func TestTopologyUserWiringWins(t *testing.T) {
	t.Parallel()
	arp := map[string]string{"192.168.1.1": macR, "192.168.1.11": macA1, "192.168.1.12": macA2}
	a1 := topoDev("a1", "192.168.1.11", "access_point", []string{"lan1"}, arp, map[string]string{macR: "lan1", macA2: "lan1"})
	a2 := topoDev("a2", "192.168.1.12", "access_point", []string{"lan1"}, arp, map[string]string{macR: "lan1"})
	router := topoDev("router", "192.168.1.1", "router", []string{"lan1"}, arp, map[string]string{macA1: "lan1", macA2: "lan1"})
	// Tables say a2 hangs off a1 (a1 lists it on a non-uplink port); the user says router / unmanaged switch.
	a1.Obs.FDB[macA2] = "lan2"
	a1.Obs.Kinds["lan2"] = "ethernet"
	a2.UplinkKind = "router"
	a2.UplinkPort = "lan3"
	top := buildVLANTopology([]vlanDeviceInput{router, a1, a2}, time.Now())
	if got := behindOf(top, "a2"); got != "router" {
		t.Fatalf("router wiring ignored: behind %q", got)
	}
	a2.UplinkKind, a2.UplinkName = "switch", "Desk switch"
	top = buildVLANTopology([]vlanDeviceInput{router, a1, a2}, time.Now())
	for _, l := range top.Links {
		if l.DeviceID == "a2" && (l.BehindDeviceID != "" || !strings.Contains(l.Note, "Desk switch")) {
			t.Fatalf("unmanaged switch wiring ignored: %#v", l)
		}
	}
}

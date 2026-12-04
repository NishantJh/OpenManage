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

// storedLink is a resolver-written row: child device behind parent device's port.
func storedLink(child, parent, port, medium, state string) networkLink {
	return networkLink{ChildKind: linkDevice, ChildID: child, ParentKind: linkDevice, ParentID: parent,
		ParentPort: port, Medium: medium, State: state, Confidence: 60}
}

func linkOf(links []vlanTopologyLink, id string) vlanTopologyLink {
	for _, l := range links {
		if l.DeviceID == id {
			return l
		}
	}
	return vlanTopologyLink{DeviceID: "?"}
}

// The topology page shows the stored rows: router -> switch -> two APs, one wireless AP, one
// conflict row, one user-set unmanaged switch, one device with no row. The router gets no row.
func TestTopologyLinksFromStoredRows(t *testing.T) {
	t.Parallel()
	mk := func(id, role string) vlanDeviceInput {
		return vlanDeviceInput{ID: id, Name: id, Role: role, MAC: macR}
	}
	inputs := []vlanDeviceInput{mk("router", "router"), mk("sw", "access_point"), mk("a1", "access_point"),
		mk("a2", "access_point"), mk("mesh", "access_point"), mk("clash", "access_point"), mk("far", "access_point"), mk("lost", "access_point")}
	rows := []networkLink{
		storedLink("sw", "router", "lan1", mediumCable, linkInferred),
		storedLink("a1", "sw", "p1", mediumCable, linkConfirmed),
		storedLink("a2", "sw", "p2", mediumCable, linkInferred),
		storedLink("mesh", "router", "phy1-ap0", mediumWifiBackhaul, linkInferred),
		storedLink("clash", "router", "lan2", mediumCable, linkConflict),
		{ChildKind: linkDevice, ChildID: "far", ParentKind: linkSwitch, ParentID: "s1", Medium: mediumCable, State: linkConfirmed, Confidence: 100},
		{ChildKind: linkClient, ChildID: "someone", ParentKind: linkDevice, ParentID: "a1", Medium: mediumCable, State: linkInferred},
	}
	links := topologyLinks(inputs, rows, map[string]string{"s1": "Desk switch"})
	if len(links) != 7 {
		t.Fatalf("want 7 rows (no router), got %d: %#v", len(links), links)
	}
	for id, want := range map[string]string{"sw": "router", "a1": "sw", "a2": "sw", "mesh": "router", "clash": "router"} {
		if got := linkOf(links, id).BehindDeviceID; got != want {
			t.Errorf("%s behind %q, want %s", id, got, want)
		}
	}
	if l := linkOf(links, "a1"); l.Port != "p1" || l.Kind != "wired" {
		t.Errorf("a1 = %#v", l)
	}
	if l := linkOf(links, "mesh"); l.Kind != "wifi" || !strings.Contains(l.Note, "Wireless backhaul") {
		t.Errorf("mesh = %#v", l)
	}
	if l := linkOf(links, "clash"); !strings.Contains(l.Note, "disagree") {
		t.Errorf("conflict not shown: %#v", l)
	}
	if l := linkOf(links, "far"); l.BehindDeviceID != "" || !strings.Contains(l.Note, "Desk switch") {
		t.Errorf("unmanaged switch = %#v", l)
	}
	if l := linkOf(links, "lost"); l.Kind != "unknown" || l.Note == "" {
		t.Errorf("no row = %#v", l)
	}
	if linkOf(links, "router").DeviceID != "?" {
		t.Error("the router must not get an uplink")
	}
}

// buildVLANTopology no longer builds links: pages read the stored rows (topologyLinks).
func TestBuildVLANTopologyHasNoOwnLinks(t *testing.T) {
	t.Parallel()
	top := buildVLANTopology([]vlanDeviceInput{topoDev("router", "192.168.1.1", "router", []string{"lan1"}, nil, nil)}, time.Now())
	if len(top.Links) != 0 {
		t.Fatalf("links = %#v", top.Links)
	}
}

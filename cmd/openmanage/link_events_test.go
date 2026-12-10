package main

import (
	"testing"

	"github.com/NishantJh/OpenManage/cmd/openmanage/vlanplan"
)

func TestDiffLinkStates(t *testing.T) {
	mk := func(links map[string]vlanLinkState) vlanObservation {
		kinds := map[string]string{}
		for n := range links {
			kinds[n] = "ethernet"
		}
		kinds["phy0-ap0"] = "wifi"
		links["phy0-ap0"] = vlanLinkState{Up: true}
		return vlanObservation{Kinds: kinds, Links: links}
	}
	prev := mk(map[string]vlanLinkState{"lan1": {Up: true, SpeedMbps: 1000}, "lan2": {Up: false}, "lan3": {Up: true, SpeedMbps: 100}, "lan5": {Up: true}})
	next := mk(map[string]vlanLinkState{"lan1": {Up: false}, "lan2": {Up: true, SpeedMbps: 100}, "lan3": {Up: true, SpeedMbps: 1000}, "lan4": {Up: true}})
	next.Links["phy0-ap0"] = vlanLinkState{Up: false}
	got := diffLinkStates(prev, next)
	if len(got) != 3 || got[0].Port != "lan1" || got[0].Up || got[1].Port != "lan2" || !got[1].Up || got[2].Port != "lan3" || got[2].SpeedMbps != 1000 {
		t.Fatalf("unexpected events: %+v", got)
	}
	if len(diffLinkStates(prev, prev)) != 0 {
		t.Fatal("same read must not change")
	}
}

func TestBuildWANPorts(t *testing.T) {
	in := vlanDeviceInput{}
	in.Cfg.Bridge = "br-lan"
	in.Cfg.Networks = append(in.Cfg.Networks,
		vlanplan.Network{Name: "lan", Device: "br-lan", Proto: "static"},
		vlanplan.Network{Name: "wan", Device: "wan", Proto: "dhcp"},
		vlanplan.Network{Name: "wan2", Device: "lan4", Proto: "dhcp"},
		vlanplan.Network{Name: "wg0", Device: "", Proto: "wireguard"})
	in.Obs.Kinds = map[string]string{"wan": "ethernet", "lan4": "ethernet", "br-lan": "bridge"}
	in.Obs.Links = map[string]vlanLinkState{"wan": {Up: true, SpeedMbps: 2500}, "lan4": {Up: false}}
	lan := []vlanTopologyPort{{Name: "lan4"}}
	got := buildWANPorts(in, lan)
	if len(got) != 1 || got[0].Name != "wan" || got[0].SpeedMbps != 2500 || !got[0].Up {
		t.Fatalf("want only the wan port outside the LAN bridge: %+v", got)
	}
}

func TestBuildVPNIfaces(t *testing.T) {
	in := vlanDeviceInput{}
	in.Obs.Links = map[string]vlanLinkState{"tailscale0": {Up: true}, "wg0": {}, "wan": {Up: true}, "br-lan": {Up: true}}
	got := buildVPNIfaces(in)
	if len(got) != 2 || got[0].Name != "tailscale0" || got[0].Kind != "tailscale" || got[1].Name != "wg0" || got[1].Kind != "wireguard" {
		t.Fatalf("unexpected: %+v", got)
	}
}

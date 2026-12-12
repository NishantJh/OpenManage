package main

import (
	"encoding/json"
	"testing"
)

func TestComputeLinkHops(t *testing.T) {
	t.Run("chain and cap at 8", func(t *testing.T) {
		inputs := []vlanDeviceInput{{ID: "r", Name: "Router", Role: "router"}}
		links := []networkLink{}
		prev := "r"
		for i := 1; i <= 10; i++ {
			id := "d" + string(rune('0'+i))
			if i == 10 {
				id = "d10"
			}
			inputs = append(inputs, vlanDeviceInput{ID: id, Name: id, Role: "access_point"})
			links = append(links, networkLink{
				ChildKind:  linkDevice,
				ChildID:    id,
				ParentKind: linkDevice,
				ParentID:   prev,
				Medium:     mediumCable,
				State:      linkConfirmed,
			})
			prev = id
		}
		hops := computeLinkHops(inputs, links)
		if hops["d1"] != 1 || hops["d2"] != 2 || hops["d8"] != 8 || hops["d9"] != 8 || hops["d10"] != 8 {
			t.Fatalf("unexpected hops: %+v", hops)
		}
		if _, ok := hops["r"]; ok {
			t.Fatalf("router should not have a hop entry: %+v", hops)
		}
	})

	t.Run("cycle safe", func(t *testing.T) {
		inputs := []vlanDeviceInput{
			{ID: "r", Name: "Router", Role: "router"},
			{ID: "a", Name: "AP A", Role: "access_point"},
			{ID: "b", Name: "AP B", Role: "access_point"},
		}
		links := []networkLink{
			{ChildKind: linkDevice, ChildID: "a", ParentKind: linkDevice, ParentID: "b", Medium: mediumCable, State: linkInferred},
			{ChildKind: linkDevice, ChildID: "b", ParentKind: linkDevice, ParentID: "a", Medium: mediumCable, State: linkInferred},
		}
		hops := computeLinkHops(inputs, links)
		if len(hops) != 0 {
			t.Fatalf("cyclic nodes must have no hops, got %+v", hops)
		}
	})

	t.Run("orphan and AP-only", func(t *testing.T) {
		apOnly := []vlanDeviceInput{
			{ID: "a", Name: "AP A", Role: "access_point"},
			{ID: "b", Name: "AP B", Role: "access_point"},
		}
		links := []networkLink{
			{ChildKind: linkDevice, ChildID: "b", ParentKind: linkDevice, ParentID: "a", Medium: mediumCable, State: linkConfirmed},
		}
		if hops := computeLinkHops(apOnly, links); len(hops) != 0 {
			t.Fatalf("AP-only mode must have no router hops, got %+v", hops)
		}

		withRouter := append([]vlanDeviceInput{{ID: "r", Name: "Router", Role: "router"}}, apOnly...)
		if hops := computeLinkHops(withRouter, links); len(hops) != 0 {
			t.Fatalf("orphan chain not reaching router must have no hops, got %+v", hops)
		}
	})
}

func TestTopologyLinksSpeedAndNullJSON(t *testing.T) {
	inputs := []vlanDeviceInput{
		{
			ID:   "r",
			Name: "Main Router",
			Role: "router",
			Obs: vlanObservation{
				Links: map[string]vlanLinkState{
					"lan1": {Up: true, SpeedMbps: 1000},
					"lan2": {Up: true, SpeedMbps: 0},
				},
			},
		},
		{ID: "ap1", Name: "Hall AP", Role: "access_point"},
		{ID: "ap2", Name: "Office AP", Role: "access_point"},
		{ID: "ap3", Name: "Mesh AP", Role: "access_point"},
		{ID: "ap4", Name: "Unknown AP", Role: "access_point"},
	}
	links := []networkLink{
		{ChildKind: linkDevice, ChildID: "ap1", ParentKind: linkDevice, ParentID: "r", ParentPort: "lan1", Medium: mediumCable, State: linkConfirmed},
		{ChildKind: linkDevice, ChildID: "ap2", ParentKind: linkDevice, ParentID: "r", ParentPort: "lan2", Medium: mediumCable, State: linkConfirmed},
		{ChildKind: linkDevice, ChildID: "ap3", ParentKind: linkDevice, ParentID: "ap1", Medium: mediumWifiBackhaul, State: linkInferred},
	}
	out := topologyLinksWithRates(inputs, links, nil, map[string]int{"ap3": 866})
	byID := map[string]vlanTopologyLink{}
	for _, l := range out {
		byID[l.DeviceID] = l
	}
	if byID["ap1"].SpeedMbps == nil || *byID["ap1"].SpeedMbps != 1000 || byID["ap1"].Hops == nil || *byID["ap1"].Hops != 1 || byID["ap1"].Medium != "cable" {
		t.Fatalf("ap1 mismatch: %+v", byID["ap1"])
	}
	if byID["ap2"].SpeedMbps != nil {
		t.Fatalf("ap2 zero speed must serialize as null, got %+v", *byID["ap2"].SpeedMbps)
	}
	if byID["ap3"].SpeedMbps == nil || *byID["ap3"].SpeedMbps != 866 || byID["ap3"].Hops == nil || *byID["ap3"].Hops != 2 || byID["ap3"].Medium != "wifi_backhaul" {
		t.Fatalf("ap3 mismatch: %+v", byID["ap3"])
	}
<<<<<<< HEAD
	if byID["ap4"].SpeedMbps != nil || byID["ap4"].Hops != nil || byID["ap4"].Duplex != nil {
		t.Fatalf("ap4 unknown link must have nil speed/hops/duplex: %+v", byID["ap4"])
=======
	if byID["ap4"].SpeedMbps != nil || byID["ap4"].Hops != nil {
		t.Fatalf("ap4 unknown link must have nil speed/hops: %+v", byID["ap4"])
>>>>>>> origin/main
	}
	raw, err := json.Marshal(byID["ap2"])
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if v, ok := m["speed_mbps"]; !ok || v != nil {
		t.Fatalf("expected speed_mbps: null in JSON, got %s", raw)
	}
<<<<<<< HEAD
	if v, ok := m["duplex"]; !ok || v != nil {
		t.Fatalf("expected duplex: null in JSON, got %s", raw)
	}
=======
>>>>>>> origin/main
}

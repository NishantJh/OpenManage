package main

import "testing"

// LM3: unplug_ready is computed from a re-probe after every node applied, not from each node's
// first verify (node 1 is verified before its peer exists).

func TestMeshUnplugReadyAfterBothNodes(t *testing.T) {
	probes := map[string]meshPeerProbe{
		"ap1": {Peers: 1, FramesSeen: 10},
		"ap2": {Peers: 1, FramesSeen: 12},
	}
	if !meshUnplugReady(probes, []string{"ap1", "ap2"}) {
		t.Fatal("both nodes with a peer must allow the unplug")
	}
	// Node 1 had 0 peers at its own verify; the re-probe is what counts.
	if !meshUnplugReady(map[string]meshPeerProbe{
		"ap1": {Peers: 1, FramesSeen: 3},
		"ap2": {Peers: 1, FramesSeen: 4},
	}, []string{"ap1", "ap2"}) {
		t.Fatal("a peer seen only at the re-probe must allow the unplug")
	}
	if meshUnplugReady(map[string]meshPeerProbe{"ap1": {Peers: 1, FramesSeen: 3}}, []string{"ap1", "ap2"}) {
		t.Fatal("a missing node probe must keep the unplug off")
	}
	if meshUnplugReady(map[string]meshPeerProbe{"ap1": {Peers: 0, FramesSeen: 3}, "ap2": {Peers: 1, FramesSeen: 3}}, []string{"ap1", "ap2"}) {
		t.Fatal("a node with no peer must keep the unplug off")
	}
	if meshUnplugReady(map[string]meshPeerProbe{"ap1": {Peers: 1}, "ap2": {Peers: 1}}, []string{"ap1", "ap2"}) {
		t.Fatal("a node with no frames must keep the unplug off")
	}
	if meshUnplugReady(nil, nil) {
		t.Fatal("no nodes must not allow the unplug")
	}
}

// A node applied before its peer existed carries "did not come up"; the re-probe must clear it.
func TestApplyMeshReprobeClearsStaleDetail(t *testing.T) {
	results := []meshApplyNodeResult{
		{DeviceID: "r", Detail: "The link did not come up; the wired configuration is still in place."},
		{DeviceID: "a"},
	}
	probes := map[string]meshPeerProbe{"r": {Peers: 1, FramesSeen: 4}, "a": {Peers: 1, FramesSeen: 4}}
	if !applyMeshReprobe(results, probes, []string{"r", "a"}) {
		t.Fatal("want ready")
	}
	for _, r := range results {
		if !r.UnplugReady || r.Detail != "" || r.MeshPeers != 1 {
			t.Fatalf("node %s = %+v", r.DeviceID, r)
		}
	}
	probes["a"] = meshPeerProbe{}
	if applyMeshReprobe(results, probes, []string{"r", "a"}) || results[1].Detail == "" || results[0].Detail != "" {
		t.Fatalf("down peer: %+v", results)
	}
}

func TestOwnMACPrefersProbe(t *testing.T) {
	if ownMAC("aa:aa:aa:aa:aa:01", "aa:aa:aa:aa:aa:02") != "aa:aa:aa:aa:aa:02" || ownMAC("x", "") != "x" {
		t.Fatal("ownMAC")
	}
}

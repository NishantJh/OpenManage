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

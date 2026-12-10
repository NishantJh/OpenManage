package main

import (
	"reflect"
	"strings"
	"testing"
)

func meshNode(id, name, pkg, version string) nodePackages {
	return nodePackages{DeviceID: id, Name: name, Wpad: pkg, Version: version, Known: true}
}

func TestMeshWpadCheck(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		nodes      []nodePackages
		wantReady  bool
		wantStates []string
		wantTarget string
		wantBuild  string
		wantSwap   bool
		wantMsgSub string
	}{
		{
			name:       "empty",
			nodes:      nil,
			wantReady:  false,
			wantStates: nil,
			wantMsgSub: "Add the devices",
		},
		{
			name:       "single full mesh node still not ready",
			nodes:      []nodePackages{meshNode("a", "Living room", "wpad-mesh-mbedtls", "2025.01.1")},
			wantReady:  false,
			wantStates: []string{"ok"},
			wantTarget: "wpad-mesh-mbedtls",
			wantBuild:  "2025.01.1",
			wantMsgSub: "at least two devices",
		},
		{
			name: "two matching wpad-mesh-mbedtls",
			nodes: []nodePackages{
				meshNode("a", "Living room", "wpad-mesh-mbedtls", "2025.01.1"),
				meshNode("b", "Upstairs", "wpad-mesh-mbedtls", "2025.01.1"),
			},
			wantReady:  true,
			wantStates: []string{"ok", "ok"},
			wantTarget: "wpad-mesh-mbedtls",
			wantBuild:  "2025.01.1",
			wantMsgSub: "All mesh nodes run wpad-mesh-mbedtls 2025.01.1.",
		},
		{
			name: "basic first then full mesh node classifies full as ok",
			nodes: []nodePackages{
				meshNode("a", "Living room", "wpad-basic-mbedtls", "2025.01.1"),
				meshNode("b", "Upstairs", "wpad-mesh-mbedtls", "2025.01.1"),
			},
			wantReady:  false,
			wantStates: []string{"basic_or_mini", "ok"},
			wantTarget: "wpad-mesh-mbedtls",
			wantBuild:  "2025.01.1",
			wantSwap:   true,
			wantMsgSub: " must change to wpad-mesh-mbedtls before the mesh starts.",
		},
		{
			name: "non-mesh full wpad-mbedtls rejected for mesh",
			nodes: []nodePackages{
				meshNode("a", "Living room", "wpad-mbedtls", "2025.01.1"),
				meshNode("b", "Upstairs", "wpad-mbedtls", "2025.01.1"),
			},
			wantReady:  false,
			wantStates: []string{"basic_or_mini", "basic_or_mini"},
			wantTarget: "wpad-mesh-mbedtls",
			wantSwap:   true,
			wantMsgSub: " must change to wpad-mesh-mbedtls before the mesh starts.",
		},
		{
			name: "same mesh package different versions",
			nodes: []nodePackages{
				meshNode("a", "Living room", "wpad-mesh-mbedtls", "2025.01.1"),
				meshNode("b", "Upstairs", "wpad-mesh-mbedtls", "2025.02.1"),
			},
			wantReady:  false,
			wantStates: []string{"ok", "mixed_build"},
			wantTarget: "wpad-mesh-mbedtls",
			wantBuild:  "2025.01.1",
			wantMsgSub: "Upstairs has wpad-mesh-mbedtls 2025.02.1",
		},
		{
			name: "same upstream different packaging revision is ready",
			nodes: []nodePackages{
				meshNode("a", "Router", "wpad-mesh-openssl", "2025.08.26~ca266cc2-r7"),
				meshNode("b", "AP", "wpad-mesh-openssl", "2025.08.26~ca266cc2-r9"),
			},
			wantReady:  true,
			wantStates: []string{"ok", "ok"},
			wantTarget: "wpad-mesh-openssl",
			wantBuild:  "2025.08.26~ca266cc2",
			wantMsgSub: "All mesh nodes run wpad-mesh-openssl 2025.08.26~ca266cc2.",
		},
		{
			name: "mixed SSL libraries auto-pick wolfssl on a tie",
			nodes: []nodePackages{
				meshNode("a", "Living room", "wpad-mesh-mbedtls", "2025.01.1"),
				meshNode("b", "Upstairs", "wpad-mesh-wolfssl", "2025.01.1"),
			},
			wantReady:  false,
			wantStates: []string{"mixed_build", "ok"},
			wantTarget: "wpad-mesh-wolfssl",
			wantBuild:  "2025.01.1",
			wantSwap:   true,
			wantMsgSub: " must change to wpad-mesh-wolfssl before the mesh starts.",
		},
		{
			name: "two basic nodes with different SSL libs auto-pick openssl",
			nodes: []nodePackages{
				meshNode("a", "Living room", "wpad-basic-mbedtls", "2025.01.1"),
				meshNode("b", "Upstairs", "wpad-basic-openssl", "2025.01.1"),
			},
			wantReady:  false,
			wantStates: []string{"basic_or_mini", "basic_or_mini"},
			wantTarget: "wpad-mesh-openssl",
			wantSwap:   true,
			wantMsgSub: " must change to wpad-mesh-openssl before the mesh starts.",
		},
		{
			name: "basic node with different SSL lib than full node auto-switches",
			nodes: []nodePackages{
				meshNode("a", "Living room", "wpad-basic-mbedtls", "2025.01.1"),
				meshNode("b", "Upstairs", "wpad-mesh-openssl", "2025.01.1"),
			},
			wantReady:  false,
			wantStates: []string{"basic_or_mini", "ok"},
			wantTarget: "wpad-mesh-openssl",
			wantBuild:  "2025.01.1",
			wantSwap:   true,
			wantMsgSub: " must change to wpad-mesh-openssl before the mesh starts.",
		},
		{
			name: "empty version treated as unknown never ready",
			nodes: []nodePackages{
				meshNode("a", "Living room", "wpad-mesh-mbedtls", ""),
				meshNode("b", "Upstairs", "wpad-mesh-mbedtls", ""),
			},
			wantReady:  false,
			wantStates: []string{"unknown", "unknown"},
			wantMsgSub: "Refresh each device",
		},
		{
			name: "one node unknown",
			nodes: []nodePackages{
				meshNode("a", "Living room", "wpad-mesh-mbedtls", "2025.01.1"),
				{DeviceID: "b", Name: "Upstairs"},
			},
			wantReady:  false,
			wantStates: []string{"ok", "unknown"},
			wantTarget: "wpad-mesh-mbedtls",
			wantBuild:  "2025.01.1",
			wantMsgSub: "Upstairs has unknown packages",
		},
		{
			name: "three matching nodes",
			nodes: []nodePackages{
				meshNode("a", "A", "wpad-mesh-openssl", "2025.01.1"),
				meshNode("b", "B", "wpad-mesh-openssl", "2025.01.1"),
				meshNode("c", "C", "wpad-mesh-openssl", "2025.01.1"),
			},
			wantReady:  true,
			wantStates: []string{"ok", "ok", "ok"},
			wantTarget: "wpad-mesh-openssl",
			wantBuild:  "2025.01.1",
			wantMsgSub: "All mesh nodes run wpad-mesh-openssl 2025.01.1.",
		},
		{
			name: "three nodes uses neutral plural message",
			nodes: []nodePackages{
				meshNode("a", "A", "wpad-mesh-openssl", "2025.01.1"),
				meshNode("b", "B", "wpad-mesh-openssl", "2025.01.1"),
				meshNode("c", "C", "wpad-mini", "2025.01.1"),
			},
			wantReady:  false,
			wantStates: []string{"ok", "ok", "basic_or_mini"},
			wantTarget: "wpad-mesh-openssl",
			wantBuild:  "2025.01.1",
			wantSwap:   true,
			wantMsgSub: " must change to wpad-mesh-openssl before the mesh starts.",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := meshWpadCheck(tc.nodes)
			if got.Ready != tc.wantReady {
				t.Fatalf("Ready=%v, want %v (full=%+v)", got.Ready, tc.wantReady, got)
			}
			var gotStates []string
			for _, n := range got.Nodes {
				gotStates = append(gotStates, n.State)
			}
			if !reflect.DeepEqual(gotStates, tc.wantStates) {
				t.Fatalf("states=%v, want %v (full=%+v)", gotStates, tc.wantStates, got)
			}
			if got.Target != tc.wantTarget {
				t.Fatalf("Target=%q, want %q", got.Target, tc.wantTarget)
			}
			if got.TargetBuild != tc.wantBuild {
				t.Fatalf("TargetBuild=%q, want %q", got.TargetBuild, tc.wantBuild)
			}
			if got.AutoSwap != tc.wantSwap {
				t.Fatalf("AutoSwap=%v, want %v", got.AutoSwap, tc.wantSwap)
			}
			if strings.Contains(got.Message, "Pick") {
				t.Fatalf("Message must never ask the user to pick: %q", got.Message)
			}
			if tc.wantMsgSub != "" && !strings.Contains(got.Message, tc.wantMsgSub) {
				t.Fatalf("Message=%q, want substring %q", got.Message, tc.wantMsgSub)
			}
			if tc.wantReady && meshBlockReason(got) != "" {
				t.Fatalf("meshBlockReason=%q, want empty", meshBlockReason(got))
			}
			if !tc.wantReady && meshBlockReason(got) == "" {
				t.Fatalf("meshBlockReason empty for non-ready result")
			}
		})
	}
}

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
		name        string
		nodes       []nodePackages
		wantReady   bool
		wantStates  []string
		wantTarget  string
		wantBuild   string
		wantChoices []string
		wantMsgSub  string
	}{
		{
			name:       "empty",
			nodes:      nil,
			wantReady:  false,
			wantStates: nil,
			wantMsgSub: "Add the access points",
		},
		{
			name:       "single full mesh node still not ready",
			nodes:      []nodePackages{meshNode("a", "Living room", "wpad-mesh-mbedtls", "2025.01.1")},
			wantReady:  false,
			wantStates: []string{"ok"},
			wantTarget: "wpad-mesh-mbedtls",
			wantBuild:  "2025.01.1",
			wantMsgSub: "at least two access points",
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
			wantMsgSub: "Living room has wpad-basic-mbedtls 2025.01.1; Upstairs has wpad-mesh-mbedtls 2025.01.1.",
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
			wantMsgSub: "Both access points must run the same full mesh Wi-Fi package.",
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
			name: "mixed SSL libraries exposes choices instead of auto-picking",
			nodes: []nodePackages{
				meshNode("a", "Living room", "wpad-mesh-mbedtls", "2025.01.1"),
				meshNode("b", "Upstairs", "wpad-mesh-wolfssl", "2025.01.1"),
			},
			wantReady:   false,
			wantStates:  []string{"ok", "mixed_build"},
			wantTarget:  "",
			wantChoices: []string{"wpad-mesh-mbedtls", "wpad-mesh-wolfssl"},
			wantMsgSub:  "Pick one SSL library build for all nodes.",
		},
		{
			name: "two basic nodes with different SSL libs expose choices",
			nodes: []nodePackages{
				meshNode("a", "Living room", "wpad-basic-mbedtls", "2025.01.1"),
				meshNode("b", "Upstairs", "wpad-basic-openssl", "2025.01.1"),
			},
			wantReady:   false,
			wantStates:  []string{"basic_or_mini", "basic_or_mini"},
			wantTarget:  "",
			wantChoices: []string{"wpad-mesh-mbedtls", "wpad-mesh-openssl"},
			wantMsgSub:  "Pick one SSL library build for all nodes.",
		},
		{
			name: "basic node with different SSL lib than full node exposes choices",
			nodes: []nodePackages{
				meshNode("a", "Living room", "wpad-basic-mbedtls", "2025.01.1"),
				meshNode("b", "Upstairs", "wpad-mesh-openssl", "2025.01.1"),
			},
			wantReady:   false,
			wantStates:  []string{"basic_or_mini", "ok"},
			wantTarget:  "",
			wantChoices: []string{"wpad-mesh-mbedtls", "wpad-mesh-openssl"},
			wantMsgSub:  "Pick one SSL library build for all nodes.",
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
			wantMsgSub: "Every mesh access point must run the same full mesh Wi-Fi package.",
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
			if !reflect.DeepEqual(got.TargetChoices, tc.wantChoices) {
				t.Fatalf("TargetChoices=%v, want %v", got.TargetChoices, tc.wantChoices)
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

package main

import "testing"

func meshNode(id, name, pkg, version string) nodePackages {
	return nodePackages{DeviceID: id, Name: name, Wpad: pkg, Version: version, Known: true}
}

func TestMeshWpadCheck(t *testing.T) {
	ok := meshWpadCheck([]nodePackages{
		meshNode("a", "Living room", "wpad-mbedtls", "2025.01.1"),
		meshNode("b", "Upstairs", "wpad-mbedtls", "2025.01.1"),
	})
	if !ok.Ready || ok.Message == "" || len(ok.Nodes) != 2 {
		t.Fatalf("same build = %+v", ok)
	}
	for _, n := range ok.Nodes {
		if n.State != "ok" {
			t.Fatalf("node = %+v", n)
		}
	}

	basic := meshWpadCheck([]nodePackages{
		meshNode("a", "Living room", "wpad-basic-mbedtls", "2025.01.1"),
		meshNode("b", "Upstairs", "wpad-mbedtls", "2025.01.1"),
	})
	if basic.Ready || basic.Nodes[0].State != "basic_or_mini" || basic.Target != "wpad-mbedtls" {
		t.Fatalf("basic = %+v", basic)
	}

	mixedVersion := meshWpadCheck([]nodePackages{
		meshNode("a", "Living room", "wpad-mbedtls", "2025.01.1"),
		meshNode("b", "Upstairs", "wpad-mbedtls", "2025.02.1"),
	})
	if mixedVersion.Ready || mixedVersion.Nodes[1].State != "mixed_build" {
		t.Fatalf("mixed version = %+v", mixedVersion)
	}

	mixedBuild := meshWpadCheck([]nodePackages{
		meshNode("a", "Living room", "wpad-mbedtls", "2025.01.1"),
		meshNode("b", "Upstairs", "wpad-wolfssl", "2025.01.1"),
	})
	if mixedBuild.Ready || mixedBuild.Nodes[1].State != "mixed_build" {
		t.Fatalf("mixed build = %+v", mixedBuild)
	}

	unknown := meshWpadCheck([]nodePackages{
		meshNode("a", "Living room", "wpad-mbedtls", "2025.01.1"),
		{DeviceID: "b", Name: "Upstairs"},
	})
	if unknown.Ready || unknown.Nodes[1].State != "unknown" {
		t.Fatalf("unknown = %+v", unknown)
	}

	three := meshWpadCheck([]nodePackages{
		meshNode("a", "A", "wpad-mesh-openssl", "2025.01.1"),
		meshNode("b", "B", "wpad-mesh-openssl", "2025.01.1"),
		meshNode("c", "C", "wpad-mesh-openssl", "2025.01.1"),
	})
	if !three.Ready {
		t.Fatalf("three nodes = %+v", three)
	}
	if got := meshWpadCheck(nil); got.Ready || got.Message == "" {
		t.Fatalf("empty = %+v", got)
	}
}

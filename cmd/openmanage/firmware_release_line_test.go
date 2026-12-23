package main

import "testing"

// An upgrade must replace the release line the device list and update notices read.
func TestFactsFromManifestReplacesReleaseLine(t *testing.T) {
	recs := factsFromManifest(firmwareManifest{Release: "25.12.7", Description: "OpenWrt 25.12.7 r2-b"})
	if got := recs[0].Fields["release_description"]; got != "OpenWrt 25.12.7 r2-b" {
		t.Fatalf("got %q", got)
	}
}

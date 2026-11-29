package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateMeshApplyGuards(t *testing.T) {
	t.Parallel()
	readyWpad := meshWpadResult{Ready: true}
	mixedWpad := meshWpadResult{Ready: false, Message: "Both access points must run the same full mesh Wi-Fi package."}
	cfgs := map[string]uciConfig{
		"ap1": {"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g", "wireless.radio1.channel": "36"},
		"ap2": {"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g", "wireless.radio1.channel": "36"},
	}
	baseReq := meshApplyRequest{
		DeviceIDs:             []string{"ap1", "ap2"},
		MeshID:                "home-mesh",
		Band:                  "5g",
		Channel:               "36",
		Encryption:            "sae",
		CableConnected:        true,
		AcknowledgeDisconnect: true,
	}

	if _, _, _, msg := validateMeshApply(baseReq, readyWpad, cfgs, nil); msg != "" {
		t.Fatalf("valid mesh request failed: %q", msg)
	}
	if _, _, _, msg := validateMeshApply(baseReq, mixedWpad, cfgs, nil); !strings.Contains(msg, "full mesh Wi-Fi package") {
		t.Fatalf("mixed wpad must be refused, got %q", msg)
	}

	noCable := baseReq
	noCable.CableConnected = false
	if _, _, _, msg := validateMeshApply(noCable, readyWpad, cfgs, nil); !strings.Contains(msg, "Ethernet cable") {
		t.Fatalf("missing cable ack must be refused, got %q", msg)
	}

	noAck := baseReq
	noAck.AcknowledgeDisconnect = false
	if _, _, _, msg := validateMeshApply(noAck, readyWpad, cfgs, nil); !strings.Contains(msg, "acknowledge") {
		t.Fatalf("missing disconnect ack must be refused, got %q", msg)
	}

	dfs := baseReq
	dfs.Channel = "52"
	if _, _, _, msg := validateMeshApply(dfs, readyWpad, cfgs, nil); !strings.Contains(msg, "DFS") {
		t.Fatalf("DFS channel 52 must be refused, got %q", msg)
	}

	nonSAE := baseReq
	nonSAE.Encryption = "psk2"
	if _, _, _, msg := validateMeshApply(nonSAE, readyWpad, cfgs, nil); !strings.Contains(msg, "WPA3 SAE") {
		t.Fatalf("non-SAE mesh must be refused, got %q", msg)
	}

	weak := -80
	if _, _, _, msg := validateMeshApply(baseReq, readyWpad, cfgs, &weak); !strings.Contains(msg, "-75 dBm") {
		t.Fatalf("weak signal <-75 dBm must be refused, got %q", msg)
	}
	if b, ch := defaultMeshBandAndChannel(cfgs, &weak); b != "2g" || ch != "1" {
		t.Fatalf("weak 5G signal <-65 dBm should prefer 2g channel 1, got %s ch %s", b, ch)
	}
}

func TestParseMeshPeerProbeAndRBAC(t *testing.T) {
	t.Parallel()
	probe := parseMeshPeerProbe("@@mesh\niface mesh0\npeer aa:bb:cc:dd:ee:01\nrx 42\ntx 19\n")
	if probe.Iface != "mesh0" || probe.Peers != 1 || probe.FramesSeen != 61 {
		t.Fatalf("unexpected mesh peer probe parse: %+v", probe)
	}
	empty := parseMeshPeerProbe("@@mesh\niface mesh0\n")
	if empty.Peers != 0 || empty.FramesSeen != 0 {
		t.Fatalf("unexpected non-zero peer probe: %+v", empty)
	}

	a := &app{}
	req := httptest.NewRequest(http.MethodPost, "/api/network/mesh/apply", strings.NewReader(`{}`))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u1", Role: "operator"}))
	rec := httptest.NewRecorder()
	a.applyNetworkMesh(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("operator mesh apply returned %d, want 403", rec.Code)
	}
}

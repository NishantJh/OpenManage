package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestValidateMeshApplyNoCable(t *testing.T) {
	t.Parallel()
	wpad := meshWpadResult{Ready: true}
	cfgs := map[string]uciConfig{
		"ap1": {"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g", "wireless.radio1.channel": "36"},
		"ap2": {"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g", "wireless.radio1.channel": "36"},
	}
	sig := -60
	base := meshApplyRequest{
		DeviceIDs: []string{"ap1", "ap2"}, MeshID: "home-mesh", Band: "5g", Channel: "36",
		Encryption: "sae", AcknowledgeDisconnect: true,
		NoCableIDs: []string{"ap2"}, ConfirmNoCable: "home-mesh",
	}
	if _, _, _, msg := validateMeshApply(base, wpad, cfgs, &sig); msg != "" {
		t.Fatalf("valid no-cable request refused: %q", msg)
	}
	cases := map[string]struct {
		mod  func(*meshApplyRequest)
		sig  *int
		want string
	}{
		"all nodes without cable": {func(r *meshApplyRequest) { r.NoCableIDs = []string{"ap1", "ap2"} }, &sig, "at least one access point cabled"},
		"duplicate ids still all": {func(r *meshApplyRequest) { r.NoCableIDs = []string{"ap1", "ap2", "ap2"} }, &sig, "at least one access point cabled"},
		"id not selected":         {func(r *meshApplyRequest) { r.NoCableIDs = []string{"ap9"} }, &sig, "not in the selection"},
		"unknown signal":          {func(*meshApplyRequest) {}, nil, "no signal reading between the access points"},
		"no typed confirm":        {func(r *meshApplyRequest) { r.ConfirmNoCable = "" }, &sig, "type the mesh link ID"},
		"wrong typed confirm":     {func(r *meshApplyRequest) { r.ConfirmNoCable = "other" }, &sig, "type the mesh link ID"},
		"no reconnect ack":        {func(r *meshApplyRequest) { r.AcknowledgeDisconnect = false }, &sig, "acknowledge"},
	}
	for name, c := range cases {
		req := base
		req.NoCableIDs = append([]string{}, base.NoCableIDs...)
		c.mod(&req)
		if _, _, _, msg := validateMeshApply(req, wpad, cfgs, c.sig); !strings.Contains(msg, c.want) {
			t.Errorf("%s: got %q, want %q", name, msg, c.want)
		}
	}
	weak := -80
	if _, _, _, msg := validateMeshApply(base, wpad, cfgs, &weak); !strings.Contains(msg, "too weak") {
		t.Errorf("weak signal must still be refused without a cable, got %q", msg)
	}
	// The cable path is unchanged: no no-cable ids and no cable tick is refused.
	cable := base
	cable.NoCableIDs = nil
	if _, _, _, msg := validateMeshApply(cable, wpad, cfgs, &sig); !strings.Contains(msg, "Ethernet cable") {
		t.Errorf("cable path without the cable tick must be refused, got %q", msg)
	}
}

func TestMeshNoCableOrder(t *testing.T) {
	t.Parallel()
	arm, confirm := meshNoCableOrder([]string{"root", "a", "b"}, []string{"b", "a"})
	if want := []string{"a", "b", "root"}; !reflect.DeepEqual(arm, want) {
		t.Errorf("arm order %v, want %v (no-cable first, request order)", arm, want)
	}
	if want := []string{"root", "a", "b"}; !reflect.DeepEqual(confirm, want) {
		t.Errorf("confirm order %v, want %v (cabled first)", confirm, want)
	}
}

func TestMeshPeerUpNeedsFrames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		p    meshPeerProbe
		want bool
	}{
		{meshPeerProbe{}, false},
		{meshPeerProbe{Peers: 1}, false},
		{meshPeerProbe{FramesSeen: 10}, false},
		{meshPeerProbe{Peers: 1, FramesSeen: 10}, true},
	} {
		if got := meshPeerUp(c.p); got != c.want {
			t.Errorf("meshPeerUp(%+v) = %v", c.p, got)
		}
	}
}

func TestMeshNoSignalReasonRadiosOff(t *testing.T) {
	t.Parallel()
	cfgs := map[string]uciConfig{
		"ap1": {"wireless.radio0": "wifi-device", "wireless.radio0.disabled": "1", "wireless.radio1": "wifi-device", "wireless.radio1.disabled": "1", "system.@system[0].hostname": "Hall-AP"},
		"ap2": {"wireless.radio0": "wifi-device"},
	}
	msg := meshNoSignalReason([]string{"ap1", "ap2"}, cfgs)
	if !strings.Contains(msg, "radios are off on Hall-AP") || strings.Contains(msg, "ap2") {
		t.Fatalf("got %q", msg)
	}
	if msg := meshNoSignalReason([]string{"ap2"}, cfgs); strings.Contains(msg, "radios are off") {
		t.Fatalf("radios on: %q", msg)
	}
}

func TestMeshNoSignalReasonPointsToCheckSignal(t *testing.T) {
	msg := meshNoSignalReason([]string{"a"}, map[string]uciConfig{})
	if !strings.Contains(msg, "Check signal") {
		t.Fatalf("message must name the Check signal button: %q", msg)
	}
}

package connections

import (
	"testing"
	"time"
)

// The fixtures below are the C0 topology fixtures (cmd/openmanage/vlan_topology_uplink_test.go),
// rebuilt as plain observations so the resolver rules can be checked without a database.
const (
	testRouterMAC = "aa:00:00:00:00:01"
	testSwitchMAC = "aa:00:00:00:00:02"
	testSwitch2   = "aa:00:00:00:00:03"
	testAP1MAC    = "aa:00:00:00:00:11"
	testAP2MAC    = "aa:00:00:00:00:12"
	testAP3MAC    = "aa:00:00:00:00:13"
	testClientMAC = "aa:00:00:00:00:20"
)

var testNow = time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)

// dev builds a fresh observation. portKinds names each port and its kind ("" = ethernet).
func dev(id, mac, role string, portKinds map[string]string, fdb map[string]string) Device {
	ports := map[string]string{}
	for name, kind := range portKinds {
		if kind == "" {
			kind = "ethernet"
		}
		ports[name] = kind
	}
	return Device{ID: id, Name: id, Role: role, MAC: mac, Ports: ports, FDB: fdb, ReadAt: testNow}
}

// ports turns "lan1", "wlan0:wifi" into the port kinds map.
func ports(kinds ...string) map[string]string {
	out := map[string]string{}
	for _, k := range kinds {
		name, kind := k, ""
		for j := 0; j < len(k); j++ {
			if k[j] == ':' {
				name, kind = k[:j], k[j+1:]
				break
			}
		}
		out[name] = kind
	}
	return out
}

func TestProbeSourceOnInferredLinks(t *testing.T) {
	router := dev("r", testRouterMAC, "router", ports("lan1", "lan2"), map[string]string{testAP1MAC: "lan2"})
	ap := dev("a1", testAP1MAC, "access_point", ports("lan1"), map[string]string{testRouterMAC: "lan1"})
	router.Source, ap.Source = SourceProbe, SourceProbe
	got := linksByChild(t, Resolve(Input{Now: testNow, Devices: []Device{router, ap}}))
	if l := got["a1"]; l.Source != SourceProbe || l.State != StateInferred {
		t.Fatalf("probe source = %+v", l)
	}
	// A poll leaves the source empty and keeps the existing fdb name.
	polled := linksByChild(t, Resolve(Input{Now: testNow, Devices: []Device{
		dev("r", testRouterMAC, "router", ports("lan1", "lan2"), map[string]string{testAP1MAC: "lan2"}),
		dev("a1", testAP1MAC, "access_point", ports("lan1"), map[string]string{testRouterMAC: "lan1"}),
	}}))
	if l := polled["a1"]; l.Source != SourceFDB {
		t.Fatalf("poll source = %+v", l)
	}
}

func linksByChild(t *testing.T, links []Link) map[string]Link {
	t.Helper()
	out := map[string]Link{}
	for _, l := range links {
		if _, dup := out[l.ChildID]; dup {
			t.Fatalf("two links for child %q: %+v", l.ChildID, links)
		}
		out[l.ChildID] = l
	}
	return out
}

func wantParent(t *testing.T, got map[string]Link, child, kind, parent, port, medium, state string) {
	t.Helper()
	l, ok := got[child]
	if !ok {
		t.Fatalf("%s has no link; links %+v", child, got)
	}
	if l.ParentKind != kind || l.ParentID != parent || l.ParentPort != port || l.Medium != medium || l.State != state {
		t.Errorf("%s = %s %s port %q %s %s, want %s %s port %q %s %s",
			child, l.ParentKind, l.ParentID, l.ParentPort, l.Medium, l.State, kind, parent, port, medium, state)
	}
}

// Router -> switch -> three APs. Every AP learns every LAN MAC on its single uplink port, so
// the old "first device that knows the MAC" rule put APs behind sibling APs (R1).
func TestResolveRouterSwitchThreeAPs(t *testing.T) {
	in := Input{Now: testNow, Devices: []Device{
		dev("a1", testAP1MAC, "access_point", ports("lan1"), map[string]string{
			testRouterMAC: "lan1", testSwitchMAC: "lan1", testAP2MAC: "lan1", testAP3MAC: "lan1"}),
		dev("a2", testAP2MAC, "access_point", ports("lan1"), map[string]string{
			testRouterMAC: "lan1", testSwitchMAC: "lan1", testAP1MAC: "lan1", testAP3MAC: "lan1"}),
		dev("a3", testAP3MAC, "access_point", ports("lan1"), map[string]string{
			testRouterMAC: "lan1", testSwitchMAC: "lan1", testAP1MAC: "lan1", testAP2MAC: "lan1"}),
		dev("router", testRouterMAC, "router", ports("lan1"), map[string]string{
			testSwitchMAC: "lan1", testAP1MAC: "lan1", testAP2MAC: "lan1", testAP3MAC: "lan1"}),
		dev("sw", testSwitchMAC, "access_point", ports("p1", "p2", "p3", "p5"), map[string]string{
			testRouterMAC: "p5", testAP1MAC: "p1", testAP2MAC: "p2", testAP3MAC: "p3"}),
	}}
	got := linksByChild(t, Resolve(in))
	wantParent(t, got, "a1", KindDevice, "sw", "p1", MediumCable, StateInferred)
	wantParent(t, got, "a2", KindDevice, "sw", "p2", MediumCable, StateInferred)
	wantParent(t, got, "a3", KindDevice, "sw", "p3", MediumCable, StateInferred)
	wantParent(t, got, "sw", KindDevice, "router", "lan1", MediumCable, StateInferred)
	if _, ok := got["router"]; ok {
		t.Error("the router got an uplink inside its own LAN")
	}
	if got["a1"].ChildPort != "lan1" {
		t.Errorf("a1 child port %q, want lan1", got["a1"].ChildPort)
	}
}

// Two switches chained: the AP hangs off the second one, not off the router or the first
// switch (R4: switches used to have no uplink).
func TestResolveSwitchChain(t *testing.T) {
	in := Input{Now: testNow, Devices: []Device{
		dev("router", testRouterMAC, "router", ports("lan1"), map[string]string{
			testSwitchMAC: "lan1", testSwitch2: "lan1", testAP1MAC: "lan1"}),
		dev("s1", testSwitchMAC, "access_point", ports("p1", "p2"), map[string]string{
			testRouterMAC: "p1", testSwitch2: "p2", testAP1MAC: "p2"}),
		dev("s2", testSwitch2, "access_point", ports("p1", "p2"), map[string]string{
			testRouterMAC: "p1", testSwitchMAC: "p1", testAP1MAC: "p2"}),
		dev("ap", testAP1MAC, "access_point", ports("lan1"), map[string]string{
			testRouterMAC: "lan1", testSwitchMAC: "lan1", testSwitch2: "lan1"}),
	}}
	got := linksByChild(t, Resolve(in))
	wantParent(t, got, "s2", KindDevice, "s1", "p2", MediumCable, StateInferred)
	wantParent(t, got, "ap", KindDevice, "s2", "p2", MediumCable, StateInferred)
	if got["s2"].ChildPort != "p1" {
		t.Errorf("s2 child port %q, want p1", got["s2"].ChildPort)
	}
}

// One AP cabled straight to a router port, plus a daisy-chained AP behind another AP.
func TestResolveDirectAndDaisyChain(t *testing.T) {
	in := Input{Now: testNow, Devices: []Device{
		dev("router", testRouterMAC, "router", ports("lan1", "lan2"), map[string]string{
			testAP1MAC: "lan1", testAP2MAC: "lan1", testAP3MAC: "lan2"}),
		dev("a1", testAP1MAC, "access_point", ports("lan1", "lan2"), map[string]string{
			testRouterMAC: "lan1", testAP2MAC: "lan2", testAP3MAC: "lan1"}),
		dev("a2", testAP2MAC, "access_point", ports("lan1"), map[string]string{
			testRouterMAC: "lan1", testAP1MAC: "lan1"}),
		dev("direct", testAP3MAC, "access_point", ports("lan1"), map[string]string{
			testRouterMAC: "lan1", testAP1MAC: "lan1", testAP2MAC: "lan1"}),
	}}
	got := linksByChild(t, Resolve(in))
	wantParent(t, got, "a1", KindDevice, "router", "lan1", MediumCable, StateInferred)
	wantParent(t, got, "a2", KindDevice, "a1", "lan2", MediumCable, StateInferred)
	wantParent(t, got, "direct", KindDevice, "router", "lan2", MediumCable, StateInferred)
}

// A wireless backhaul is a device learned on another device's Wi-Fi port (rule 4).
func TestResolveWifiBackhaul(t *testing.T) {
	in := Input{Now: testNow, Devices: []Device{
		dev("router", testRouterMAC, "router", ports("lan1"), map[string]string{
			testAP1MAC: "lan1", testAP2MAC: "lan1"}),
		dev("a1", testAP1MAC, "access_point", ports("lan1", "wlan0:wifi"), map[string]string{
			testRouterMAC: "lan1", testAP2MAC: "wlan0"}),
		dev("a2", testAP2MAC, "access_point", ports("wlan0:wifi"), map[string]string{
			testRouterMAC: "wlan0"}),
	}}
	got := linksByChild(t, Resolve(in))
	wantParent(t, got, "a2", KindDevice, "a1", "wlan0", MediumWifiBackhaul, StateInferred)
	if got["a2"].ChildPort != "wlan0" {
		t.Errorf("a2 child port %q, want its wireless interface", got["a2"].ChildPort)
	}
}

// Two devices on one router port without a named switch: a switch is there, but nobody said
// which. Both rows stay unknown so an ask card can fire (rule 5).
func TestResolveSharedSegmentWithoutSwitch(t *testing.T) {
	base := []Device{
		dev("router", testRouterMAC, "router", ports("lan1", "lan3"), map[string]string{
			testAP1MAC: "lan3", testAP2MAC: "lan3"}),
		dev("a1", testAP1MAC, "access_point", ports("lan1"), map[string]string{testRouterMAC: "lan1"}),
		dev("a2", testAP2MAC, "access_point", ports("lan1"), map[string]string{testRouterMAC: "lan1"}),
	}
	got := linksByChild(t, Resolve(Input{Now: testNow, Devices: base}))
	wantParent(t, got, "a1", KindDevice, "router", "lan3", MediumCable, StateUnknown)
	wantParent(t, got, "a2", KindDevice, "router", "lan3", MediumCable, StateUnknown)
	if got["a1"].Confidence >= ConfidenceBothSides {
		t.Errorf("shared port confidence %d looks certain", got["a1"].Confidence)
	}

	// The same port with a declared switch: both devices attach to it, port unknown.
	in := Input{Now: testNow, Devices: base,
		Confirmed: []Link{{ChildKind: KindSwitch, ChildID: "sw", ParentKind: KindDevice, ParentID: "router", ParentPort: "lan3", Medium: MediumCable, State: StateConfirmed, Source: SourceWiring}}}
	got = linksByChild(t, Resolve(in))
	wantParent(t, got, "a1", KindSwitch, "sw", "", MediumCable, StateInferred)
	wantParent(t, got, "a2", KindSwitch, "sw", "", MediumCable, StateInferred)
	if got["sw"].State != StateConfirmed {
		t.Errorf("the user's switch link lost its confirmed state: %+v", got["sw"])
	}
}

// Confirmed always wins (rule 6). Agreeing evidence keeps it confirmed; contradicting
// evidence turns the row into conflict and keeps the user's parent and port.
func TestResolveConfirmedWinsAndConflict(t *testing.T) {
	confirmed := []Link{
		{ChildKind: KindDevice, ChildID: "a1", ChildPort: "lan1", ParentKind: KindDevice, ParentID: "router", ParentPort: "lan1", Medium: MediumCable, State: StateConfirmed, Source: SourceWiring},
		{ChildKind: KindDevice, ChildID: "a2", ChildPort: "lan1", ParentKind: KindDevice, ParentID: "router", ParentPort: "lan2", Medium: MediumCable, State: StateConfirmed, Source: SourceWiring},
	}
	in := Input{Now: testNow, Confirmed: confirmed, Devices: []Device{
		dev("router", testRouterMAC, "router", ports("lan1", "lan2", "lan5"), map[string]string{
			testAP1MAC: "lan5", testAP2MAC: "lan2"}),
		dev("a1", testAP1MAC, "access_point", ports("lan1"), map[string]string{testRouterMAC: "lan1"}),
		dev("a2", testAP2MAC, "access_point", ports("lan1"), map[string]string{testRouterMAC: "lan1"}),
	}}
	got := linksByChild(t, Resolve(in))
	wantParent(t, got, "a1", KindDevice, "router", "lan1", MediumCable, StateConflict)
	if got["a1"].Confidence != ConfidenceConflict {
		t.Errorf("conflict confidence %d", got["a1"].Confidence)
	}
	wantParent(t, got, "a2", KindDevice, "router", "lan2", MediumCable, StateConfirmed)
	if got["a2"].Confidence != ConfidenceConfirmed {
		t.Errorf("agreed link confidence %d, want 100", got["a2"].Confidence)
	}
	if len(got) != 2 {
		t.Errorf("a confirmed child got a second guessed row: %+v", got)
	}
}

// A confirmed link behind a switch is not contradicted just because no switch row is known on
// the observed port: an empty port means "cannot tell". It must not become conflict on every
// poll (B1).
func TestResolveConfirmedSwitchWithoutUplinkStaysConfirmed(t *testing.T) {
	in := Input{Now: testNow,
		Confirmed: []Link{{ChildKind: KindDevice, ChildID: "a1", ChildPort: "lan1", ParentKind: KindSwitch, ParentID: "sw", ParentPort: "", Medium: MediumCable, State: StateConfirmed, Source: SourceWiring}},
		Devices: []Device{
			dev("router", testRouterMAC, "router", ports("lan1"), map[string]string{testAP1MAC: "lan1"}),
			dev("a1", testAP1MAC, "access_point", ports("lan1"), map[string]string{testRouterMAC: "lan1"}),
		}}
	got := linksByChild(t, Resolve(in))
	wantParent(t, got, "a1", KindSwitch, "sw", "", MediumCable, StateConfirmed)
}

// A switch chain S2 -> S1 is compatible with seeing the AP on S1's parent port: S2 is below
// S1, so the user's answer and the evidence describe the same cable (B1).
func TestResolveConfirmedSwitchDescendantStaysConfirmed(t *testing.T) {
	in := Input{Now: testNow, Confirmed: []Link{
		{ChildKind: KindDevice, ChildID: "a1", ChildPort: "lan1", ParentKind: KindSwitch, ParentID: "s2", Medium: MediumCable, State: StateConfirmed, Source: SourceWiring},
		{ChildKind: KindSwitch, ChildID: "s2", ParentKind: KindSwitch, ParentID: "s1", ParentPort: "p2", Medium: MediumCable, State: StateConfirmed, Source: SourceWiring},
		{ChildKind: KindSwitch, ChildID: "s1", ParentKind: KindDevice, ParentID: "router", ParentPort: "lan1", Medium: MediumCable, State: StateConfirmed, Source: SourceWiring},
	}, Devices: []Device{
		dev("router", testRouterMAC, "router", ports("lan1"), map[string]string{testAP1MAC: "lan1"}),
		dev("a1", testAP1MAC, "access_point", ports("lan1"), map[string]string{testRouterMAC: "lan1"}),
	}}
	got := linksByChild(t, Resolve(in))
	wantParent(t, got, "a1", KindSwitch, "s2", "", MediumCable, StateConfirmed)
	if got["s2"].State != StateConfirmed || got["s1"].State != StateConfirmed {
		t.Fatalf("switch chain became conflict: %+v", got)
	}
}

// A different switch on the observed port, not in the user's chain, is a real contradiction.
func TestResolveConfirmedSwitchDifferentSwitchConflicts(t *testing.T) {
	in := Input{Now: testNow, Confirmed: []Link{
		{ChildKind: KindDevice, ChildID: "a1", ChildPort: "lan1", ParentKind: KindSwitch, ParentID: "s2", Medium: MediumCable, State: StateConfirmed, Source: SourceWiring},
		{ChildKind: KindSwitch, ChildID: "other", ParentKind: KindDevice, ParentID: "router", ParentPort: "lan1", Medium: MediumCable, State: StateConfirmed, Source: SourceWiring},
	}, Devices: []Device{
		dev("router", testRouterMAC, "router", ports("lan1"), map[string]string{testAP1MAC: "lan1"}),
		dev("a1", testAP1MAC, "access_point", ports("lan1"), map[string]string{testRouterMAC: "lan1"}),
	}}
	got := linksByChild(t, Resolve(in))
	wantParent(t, got, "a1", KindSwitch, "s2", "", MediumCable, StateConflict)
}

// Stale evidence is ignored: a confirmed link is kept as confirmed, and a stale guess is not
// invented after the device stopped reporting.
func TestResolveStaleEvidence(t *testing.T) {
	old := testNow.Add(-8 * 24 * time.Hour)
	in := Input{Now: testNow, Confirmed: []Link{
		{ChildKind: KindDevice, ChildID: "a2", ChildPort: "lan1", ParentKind: KindDevice, ParentID: "router", ParentPort: "lan2", Medium: MediumCable, State: StateConfirmed, Source: SourceWiring},
	}, Devices: []Device{
		dev("router", testRouterMAC, "router", ports("lan1", "lan2"), map[string]string{testAP1MAC: "lan1", testAP2MAC: "lan2"}),
		dev("a1", testAP1MAC, "access_point", ports("lan1"), map[string]string{testRouterMAC: "lan1"}),
		dev("a2", testAP2MAC, "access_point", ports("lan1"), map[string]string{testRouterMAC: "lan1"}),
	}}
	for i := range in.Devices {
		in.Devices[i].ReadAt = old
	}
	got := linksByChild(t, Resolve(in))
	if len(got) != 1 {
		t.Fatalf("stale observations produced links: %+v", got)
	}
	wantParent(t, got, "a2", KindDevice, "router", "lan2", MediumCable, StateConfirmed)
}

// A wired client is plugged into the lowest device that learned its MAC (rule 7). On a shared
// port with a switch it is "behind that switch, port unknown".
func TestResolveWiredClients(t *testing.T) {
	in := Input{Now: testNow, Clients: []Client{{ID: "c1", MAC: testClientMAC}, {ID: "c2", MAC: "aa:00:00:00:00:21"}}, Devices: []Device{
		dev("router", testRouterMAC, "router", ports("lan1", "lan4"), map[string]string{
			testAP1MAC: "lan4", testClientMAC: "lan4", "aa:00:00:00:00:21": "lan4"}),
		dev("a1", testAP1MAC, "access_point", ports("lan1", "lan2"), map[string]string{testRouterMAC: "lan1", testClientMAC: "lan2"}),
		dev("a2", testAP2MAC, "access_point", ports("lan1"), map[string]string{testRouterMAC: "lan1"}),
	}}
	got := linksByChild(t, Resolve(in))
	// c1 is seen on a local port of a1 and on the router's port that faces a1; the lower
	// device (a1) wins.
	wantParent(t, got, "c1", KindDevice, "a1", "lan2", MediumCable, StateInferred)
	// c2 shares router lan4 with a1 (no switch named): shared segment, so unknown.
	wantParent(t, got, "c2", KindDevice, "router", "lan4", MediumCable, StateUnknown)
}

// An offline device whose own uplink is known but that no other device saw is a best guess
// under the router, not a certain link.
func TestResolveNoObserverIsBestGuess(t *testing.T) {
	in := Input{Now: testNow, Devices: []Device{
		dev("router", testRouterMAC, "router", ports("lan1"), map[string]string{}),
		dev("a1", testAP1MAC, "access_point", ports("lan1"), map[string]string{testRouterMAC: "lan1"}),
	}}
	got := linksByChild(t, Resolve(in))
	wantParent(t, got, "a1", KindDevice, "router", "", MediumCable, StateInferred)
	if got["a1"].Confidence != ConfidenceBestGuess {
		t.Errorf("confidence %d, want %d", got["a1"].Confidence, ConfidenceBestGuess)
	}
}

// High confidence needs both ends: the parent saw the child and the child saw the router on
// the same uplink. A single-cable fallback (no router MAC in the child's table) is one side.
func TestResolveConfidenceNeedsBothSides(t *testing.T) {
	in := Input{Now: testNow, Devices: []Device{
		dev("router", testRouterMAC, "router", ports("lan1"), map[string]string{testAP1MAC: "lan1"}),
		dev("a1", testAP1MAC, "access_point", ports("lan1"), map[string]string{}),
	}}
	got := linksByChild(t, Resolve(in))
	wantParent(t, got, "a1", KindDevice, "router", "lan1", MediumCable, StateInferred)
	if got["a1"].Confidence != ConfidenceOneSide {
		t.Errorf("confidence %d, want %d when the child has no router row", got["a1"].Confidence, ConfidenceOneSide)
	}
}

// Two mesh nodes see each other on their wireless uplinks. That is not a hierarchy: no
// A-behind-B and B-behind-A pair (S3).
func TestResolveMeshPairHasNoCycle(t *testing.T) {
	in := Input{Now: testNow, Devices: []Device{
		dev("router", testRouterMAC, "router", ports("lan1"), map[string]string{
			testAP1MAC: "lan1", testAP2MAC: "lan1"}),
		dev("a1", testAP1MAC, "access_point", ports("wlan0:wifi"), map[string]string{
			testRouterMAC: "wlan0", testAP2MAC: "wlan0"}),
		dev("a2", testAP2MAC, "access_point", ports("wlan0:wifi"), map[string]string{
			testRouterMAC: "wlan0", testAP1MAC: "wlan0"}),
	}}
	got := linksByChild(t, Resolve(in))
	for _, id := range []string{"a1", "a2"} {
		if l := got[id]; l.ParentID == "a1" || l.ParentID == "a2" {
			t.Fatalf("%s is behind its mesh peer: %+v", id, l)
		}
		if l := got[id]; l.ParentID != "router" {
			t.Fatalf("%s = %+v, want a best guess under the router", id, l)
		}
	}
}

// Lab 2026-12-03: both mesh nodes saw each other on the wireless port. With matching MACs the
// AP still gets a Wi-Fi best-guess link under the router (probe: bridge MAC, not ARP MAC).
func TestResolveMeshPairWithProbeMACWritesWifiLink(t *testing.T) {
	r := dev("router", testRouterMAC, "router", ports("lan1", "phy0-mesh0:wifi"), map[string]string{testAP1MAC: "phy0-mesh0"})
	a := dev("a1", testAP1MAC, "access_point", ports("lan1", "phy0-mesh0:wifi"), map[string]string{testRouterMAC: "phy0-mesh0"})
	r.Source, a.Source = SourceProbe, SourceProbe
	l, ok := linksByChild(t, Resolve(Input{Now: testNow, Devices: []Device{r, a}}))["a1"]
	if !ok || l.ParentID != "router" || l.Medium != MediumWifiBackhaul {
		t.Fatalf("link = %+v ok=%v", l, ok)
	}
}

// Lab 2026-12-03 (retest after #932): both lab devices are access points, none has the router
// role, and the probe tables hold only the other node's bridge MAC. The resolver wrote no
// link at all. The device with the larger table is the implied top; the other gets a link
// below it. With equal tables the first by name is the top, so the answer is stable.
func TestResolveNoRouterRoleProbePairWritesOneLink(t *testing.T) {
	for _, medium := range []string{"", "wifi"} {
		kind := map[string]string{"": "", "wifi": "wifi"}[medium]
		a := dev("a-lab", testAP1MAC, "access_point", ports("lan1", "port0:"+kind), map[string]string{testAP2MAC: "port0"})
		b := dev("b-lab", testAP2MAC, "access_point", ports("lan1", "port0:"+kind), map[string]string{testAP1MAC: "port0"})
		if kind == "" {
			a.Ports["port0"], b.Ports["port0"] = "ethernet", "ethernet"
		}
		a.Source, b.Source = SourceProbe, SourceProbe
		got := linksByChild(t, Resolve(Input{Now: testNow, Devices: []Device{b, a}}))
		if len(got) != 1 {
			t.Fatalf("medium %q: want exactly one link, got %+v", medium, got)
		}
		l, ok := got["b-lab"]
		if !ok || l.ParentID != "a-lab" || l.State != StateInferred || l.Source != SourceProbe || l.Confidence > ConfidenceOneSide {
			t.Fatalf("medium %q: link = %+v ok=%v", medium, l, ok)
		}
		if medium == "wifi" && l.Medium != MediumWifiBackhaul {
			t.Fatalf("medium = %s", l.Medium)
		}
	}
}

// A larger forwarding table marks the top device when no router role exists.
func TestResolveNoRouterRoleLargerTableIsTop(t *testing.T) {
	top := dev("z-top", testAP1MAC, "access_point", ports("lan1", "lan2"), map[string]string{
		testAP2MAC: "lan2", testAP3MAC: "lan2", testClientMAC: "lan1"})
	below := dev("a-below", testAP2MAC, "access_point", ports("lan1", "lan2"), map[string]string{testAP1MAC: "lan1"})
	got := linksByChild(t, Resolve(Input{Now: testNow, Devices: []Device{below, top}}))
	if l := got["a-below"]; l.ParentID != "z-top" {
		t.Fatalf("link = %+v", l)
	}
	if _, bad := got["z-top"]; bad {
		t.Fatalf("top device got a parent: %+v", got["z-top"])
	}
}

// Codex review on #934: no router role and no forwarding evidence (or only stale evidence)
// must not invent a top or a lone-cable parent link.
func TestResolveNoRouterRoleNeedsFreshEvidence(t *testing.T) {
	a := dev("a", testAP1MAC, "access_point", ports("lan1"), map[string]string{})
	b := dev("b", testAP2MAC, "access_point", ports("lan1"), map[string]string{})
	if got := Resolve(Input{Now: testNow, Devices: []Device{a, b}}); len(got) != 0 {
		t.Fatalf("empty tables wrote links: %+v", got)
	}
	a = dev("a", testAP1MAC, "access_point", ports("lan1"), map[string]string{testAP2MAC: "lan1"})
	b = dev("b", testAP2MAC, "access_point", ports("lan1"), map[string]string{testAP1MAC: "lan1"})
	a.ReadAt, b.ReadAt = testNow.Add(-30*24*time.Hour), testNow.Add(-30*24*time.Hour)
	if got := Resolve(Input{Now: testNow, Devices: []Device{a, b}}); len(got) != 0 {
		t.Fatalf("stale tables wrote links: %+v", got)
	}
}

// H4: an offline/stale child still resolves at one-sided confidence when a fresh observer
// above sees its MAC, and never raises a ChildPort conflict from its stale table.
func TestResolveOfflineChildSeenByRouterGetsOneSidedLink(t *testing.T) {
	router := dev("router", testRouterMAC, "router", ports("lan1", "lan2"), map[string]string{testAP1MAC: "lan2"})
	staleAP := dev("ap1", testAP1MAC, "access_point", ports("lan1", "lan2"), map[string]string{testRouterMAC: "lan2"})
	staleAP.ReadAt = testNow.Add(-10 * 24 * time.Hour)

	got := linksByChild(t, Resolve(Input{Now: testNow, Devices: []Device{router, staleAP}}))
	l, ok := got["ap1"]
	if !ok {
		t.Fatalf("stale child got no link: %+v", got)
	}
	if l.ParentID != "router" || l.ParentPort != "lan2" || l.State != StateInferred || l.Confidence != ConfidenceOneSide || l.ChildPort != "" {
		t.Fatalf("stale child link = %+v, want router:lan2 inferred confidence=%d childPort=''", l, ConfidenceOneSide)
	}

	// Confirmed ChildPort is not marked conflict by a stale child's old FDB.
	confirmed := []Link{{
		ChildKind: KindDevice, ChildID: "ap1", ChildPort: "lan1",
		ParentKind: KindDevice, ParentID: "router", ParentPort: "lan2",
		Medium: MediumCable, State: StateConfirmed,
	}}
	gotConf := linksByChild(t, Resolve(Input{Now: testNow, Devices: []Device{router, staleAP}, Confirmed: confirmed}))
	if gotConf["ap1"].State != StateConfirmed {
		t.Fatalf("stale child raised false ChildPort conflict: %+v", gotConf["ap1"])
	}
}

// M3: contradicts checks ChildPort for a fresh child and checks a confirmed switch's own known
// parent when no switch is named on the observed port, while keeping switch chains clean.
func TestResolveContradictsChildPortAndSwitchParent(t *testing.T) {
	router := dev("router", testRouterMAC, "router", ports("lan1", "lan2"), map[string]string{testAP1MAC: "lan2"})
	ap := dev("ap1", testAP1MAC, "access_point", ports("lan1", "lan4"), map[string]string{testRouterMAC: "lan4"})

	// Case 1: ChildPort changed from confirmed lan1 to observed lan4.
	got := linksByChild(t, Resolve(Input{
		Now:     testNow,
		Devices: []Device{router, ap},
		Confirmed: []Link{{
			ChildKind: KindDevice, ChildID: "ap1", ChildPort: "lan1",
			ParentKind: KindDevice, ParentID: "router", ParentPort: "lan2",
			Medium: MediumCable, State: StateConfirmed,
		}},
	}))
	if got["ap1"].State != StateConflict {
		t.Fatalf("ChildPort mismatch = %+v, want conflict", got["ap1"])
	}

	// Case 2: Confirmed AP -> swA, swA -> router:lan1, but fresh router sees AP on lan2 (no switch named on lan2).
	gotSw := linksByChild(t, Resolve(Input{
		Now:     testNow,
		Devices: []Device{router, ap},
		Confirmed: []Link{
			{ChildKind: KindSwitch, ChildID: "swA", ParentKind: KindDevice, ParentID: "router", ParentPort: "lan1", Medium: MediumCable, State: StateConfirmed},
			{ChildKind: KindDevice, ChildID: "ap1", ParentKind: KindSwitch, ParentID: "swA", Medium: MediumCable, State: StateConfirmed},
		},
	}))
	if gotSw["ap1"].State != StateConflict {
		t.Fatalf("switch parent port mismatch = %+v, want conflict", gotSw["ap1"])
	}

	// Case 3: Switch chain Router:lan2 -> swA -> swB -> ap1 stays confirmed (clean).
	gotChain := linksByChild(t, Resolve(Input{
		Now:     testNow,
		Devices: []Device{router, ap},
		Confirmed: []Link{
			{ChildKind: KindSwitch, ChildID: "swA", ParentKind: KindDevice, ParentID: "router", ParentPort: "lan2", Medium: MediumCable, State: StateConfirmed},
			{ChildKind: KindSwitch, ChildID: "swB", ParentKind: KindSwitch, ParentID: "swA", ParentPort: "port4", Medium: MediumCable, State: StateConfirmed},
			{ChildKind: KindDevice, ChildID: "ap1", ParentKind: KindSwitch, ParentID: "swB", Medium: MediumCable, State: StateConfirmed},
		},
	}))
	if gotChain["ap1"].State != StateConfirmed {
		t.Fatalf("switch chain = %+v, want confirmed", gotChain["ap1"])
	}
}

// M5: lowest() is independent of candidate slice order across all permutations of 3 candidates,
// and clientPorts counts only the winning parent rather than inflating upstream ports.
func TestResolveLowestOrderIndependentAndClientPortsCount(t *testing.T) {
	router := dev("router", testRouterMAC, "router", ports("lan1"), map[string]string{
		testSwitchMAC: "lan1", testAP1MAC: "lan1", testClientMAC: "lan1",
	})
	// sw1 sees ap1 (not router) on non-uplink port p2; sw2 sees nothing else (incomplete visibility).
	sw1 := dev("sw1", testSwitchMAC, "access_point", ports("p1", "p2"), map[string]string{
		testRouterMAC: "p1", testAP1MAC: "p2", testClientMAC: "p2",
	})
	ap1 := dev("ap1", testAP1MAC, "access_point", ports("lan1", "lan2"), map[string]string{
		testRouterMAC: "lan1", testClientMAC: "lan2",
	})
	byID := map[string]Device{"router": router, "sw1": sw1, "ap1": ap1}
	uplink := map[string]string{"sw1": "p1", "ap1": "lan1"}
	cands := []observed{
		{parent: router, port: "lan1"},
		{parent: sw1, port: "p2"},
		{parent: ap1, port: "lan2"},
	}
	perms := [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	for _, p := range perms {
		win := lowest([]observed{cands[p[0]], cands[p[1]], cands[p[2]]}, byID, uplink)
		if win.parent.ID != "ap1" || win.port != "lan2" {
			t.Fatalf("perm %v: lowest = %s:%s, want ap1:lan2", p, win.parent.ID, win.port)
		}
	}

	// Client count accuracy: c1 sits behind ap1 (seen by router:lan1 and ap1:lan2) and c2 sits
	// directly on router:lan1 (with ap1 having no MAC so portDevices[router:lan1]==0).
	// router:lan1 has only 1 winning client (c2), so c2 must stay StateInferred (not StateUnknown).
	const client2MAC = "aa:00:00:00:00:21"
	r2 := dev("router", testRouterMAC, "router", ports("lan1"), map[string]string{
		testClientMAC: "lan1", client2MAC: "lan1",
	})
	apNoMAC := dev("ap1", "", "access_point", ports("lan1", "lan2"), map[string]string{
		testRouterMAC: "lan1", testClientMAC: "lan2",
	})
	got := linksByChild(t, Resolve(Input{
		Now:     testNow,
		Devices: []Device{r2, apNoMAC},
		Clients: []Client{{ID: "c1", MAC: testClientMAC}, {ID: "c2", MAC: client2MAC}},
	}))
	wantParent(t, got, "c1", KindDevice, "ap1", "lan2", MediumCable, StateInferred)
	wantParent(t, got, "c2", KindDevice, "router", "lan1", MediumCable, StateInferred)
}

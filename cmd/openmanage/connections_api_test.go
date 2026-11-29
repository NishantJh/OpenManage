package main

import "testing"

func TestLinkFromInput(t *testing.T) {
	t.Parallel()
	l, err := linkFromInput(connectionLinkInput{
		ChildKind: " device ", ChildID: "d2", ChildPort: " lan1 ",
		ParentKind: "switch", ParentID: "s1", ParentPort: " port 4 ",
	}, linkSourceTopology)
	if err != nil {
		t.Fatalf("valid link refused: %v", err)
	}
	if l.ChildPort != "lan1" || l.ParentPort != "port 4" || l.Medium != mediumCable {
		t.Fatalf("not trimmed or defaulted: %+v", l)
	}
	if l.State != linkConfirmed || l.Source != linkSourceTopology {
		t.Fatalf("a user edit must be confirmed: %+v", l)
	}

	if _, err := linkFromInput(connectionLinkInput{ChildKind: linkClient, ChildID: "c1", ParentKind: linkInternet}, ""); err == nil {
		t.Fatal("a client link was accepted; clients stay with the Wi-Fi and usage readers")
	}
	if _, err := linkFromInput(connectionLinkInput{ChildKind: linkDevice, ChildID: "d2", ParentKind: "cloud"}, ""); err == nil {
		t.Fatal("an unknown parent kind was accepted")
	}
	if _, err := linkFromInput(connectionLinkInput{ChildKind: linkDevice, ChildID: "d2", ParentKind: linkDevice, ParentID: "d2"}, ""); err == nil {
		t.Fatal("a node under itself was accepted")
	}
	if _, err := linkFromInput(connectionLinkInput{ChildKind: linkDevice, ChildID: "d2", ParentKind: linkInternet, ParentID: "x", Medium: "coax"}, ""); err == nil {
		t.Fatal("an unknown medium was accepted")
	}

	// Internet is the one parent with no id; a stray id is dropped rather than stored.
	l, err = linkFromInput(connectionLinkInput{ChildKind: linkSwitch, ChildID: "s1", ParentKind: linkInternet, ParentID: "ignored"}, "")
	if err != nil || l.ParentID != "" {
		t.Fatalf("internet parent: %+v, %v", l, err)
	}
}

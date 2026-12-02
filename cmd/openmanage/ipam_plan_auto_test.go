package main

import (
	"testing"
)

func TestPlanAutoReservableOnlyKeepsCurrentAddress(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		p    planProposal
		want bool
	}{
		{"current address inside range", planProposal{IP: "192.168.1.30", CurrentIP: "192.168.1.30"}, true},
		{"would move", planProposal{IP: "192.168.1.31", CurrentIP: "192.168.1.90", Moves: true}, false},
		{"no address", planProposal{CurrentIP: "192.168.1.90", Reason: "no free address"}, false},
		{"empty proposal", planProposal{}, false},
	}
	for _, c := range cases {
		if got := planAutoReservable(c.p); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestPlanAutoCandidatesJoinRoleAndAddressToMAC(t *testing.T) {
	t.Parallel()
	clients := []planClient{
		{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.30", Role: "servers"},
		{MAC: "aa:bb:cc:00:00:02", IP: "192.168.1.90", Role: "iot"},
	}
	proposals := []planProposal{
		{DeviceID: "d1", Role: "servers", CurrentIP: "192.168.1.30", IP: "192.168.1.30", MACHint: "aa:bb:cc:00:00:xx"},
		{DeviceID: "d1", Role: "iot", CurrentIP: "192.168.1.90", IP: "192.168.1.100", Moves: true, MACHint: "aa:bb:cc:00:00:xx"},
		{DeviceID: "d1", Role: "servers", CurrentIP: "192.168.1.31", IP: "", Reason: "no free address"},
		{DeviceID: "d1", Role: "unknown", CurrentIP: "192.168.1.40", IP: "192.168.1.40"},
	}
	got := planAutoCandidates(proposals, clients)
	if len(got) != 1 {
		t.Fatalf("got %d candidates: %+v", len(got), got)
	}
	if got[0].MAC != "aa:bb:cc:00:00:01" || got[0].IP != "192.168.1.30" || got[0].Moves {
		t.Fatalf("candidate = %+v", got[0])
	}
}

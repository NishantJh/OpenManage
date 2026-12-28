package main

import (
	"strings"
	"testing"
	"time"
)

// One machine on cable and Wi-Fi (ARP flux): the cable MAC, reserved elsewhere under the same
// name, also answers for the Wi-Fi lease. That is not two devices fighting for an address.
func TestIPAMOneDeviceOnTwoLinks(t *testing.T) {
	t.Parallel()
	const cable, radio = "aa:bb:cc:00:00:01", "aa:bb:cc:00:00:02"
	v := conflictView(t, conflictCfg, ipamObservation{ObservedAt: time.Now(),
		Leases: []ipamLease{{MAC: radio, IP: "192.168.1.150", Hostname: "Printer"}},
		Neigh:  []ipamNeighbour{{MAC: cable, IP: "192.168.1.20"}, {MAC: radio, IP: "192.168.1.150"}}},
		ipamObsInput{DeviceID: "a1", Name: "ap-1", Obs: ipamObservation{ObservedAt: time.Now(),
			Neigh: []ipamNeighbour{{MAC: cable, IP: "192.168.1.150"}}}})
	k := conflictsByKind(v)
	if len(k[conflictIPMultipleMACs]) != 0 || len(k[conflictDuplicateHostname]) != 0 {
		t.Fatalf("one machine reported as two: %+v", v.Conflicts)
	}
	got := k[conflictOneDeviceTwoLinks]
	if len(got) != 1 || got[0].IP != "192.168.1.150" || got[0].Severity != severityWarning ||
		got[0].Fix == nil || got[0].Fix.Cause != fixTwoLinks || len(got[0].Fix.Options) != 0 {
		t.Fatalf("want one two-links card, got %+v", v.Conflicts)
	}
}

// Different names: still two devices.
func TestIPAMTwoNamesStayAConflict(t *testing.T) {
	t.Parallel()
	const a, b = "aa:bb:cc:00:00:01", "aa:bb:cc:00:00:02"
	v := conflictView(t, conflictCfg, ipamObservation{ObservedAt: time.Now(),
		Leases: []ipamLease{{MAC: b, IP: "192.168.1.150", Hostname: "laptop"}},
		Neigh:  []ipamNeighbour{{MAC: a, IP: "192.168.1.150"}}})
	if len(conflictsByKind(v)[conflictIPMultipleMACs]) != 1 {
		t.Fatalf("conflict lost: %+v", v.Conflicts)
	}
}

// Linux keeps STALE neighbour entries for good on a small network. An old entry for a device
// that now lives at another address is history, not a claim.
func TestIPAMStaleNeighbourOfMovedDeviceIsNoClaim(t *testing.T) {
	t.Parallel()
	const moved, now = "aa:bb:cc:00:00:05", "aa:bb:cc:00:00:06"
	view := func(stale bool, movedElsewhere bool) ipamView {
		leases := []ipamLease{{MAC: now, IP: "192.168.1.150", Hostname: "tv"}}
		if movedElsewhere {
			leases = append(leases, ipamLease{MAC: moved, IP: "192.168.1.151", Hostname: "laptop"})
		}
		return conflictView(t, conflictCfg, ipamObservation{ObservedAt: time.Now(), Leases: leases},
			ipamObsInput{DeviceID: "a1", Name: "ap-1", Obs: ipamObservation{ObservedAt: time.Now(),
				Neigh: []ipamNeighbour{{MAC: moved, IP: "192.168.1.150", Stale: stale}}}})
	}
	if c := conflictsByKind(view(true, true))[conflictIPMultipleMACs]; len(c) != 0 {
		t.Fatalf("old entry counted: %+v", c)
	}
	if c := conflictsByKind(view(false, true))[conflictIPMultipleMACs]; len(c) != 1 {
		t.Fatalf("fresh entry must count: %+v", c)
	}
	// Seen nowhere else: it may be a device with a hand-set address. Keep reporting it.
	if c := conflictsByKind(view(true, false))[conflictIPMultipleMACs]; len(c) != 1 {
		t.Fatalf("unexplained stale entry must count: %+v", c)
	}
}

// An address left with only an old entry is free again, not an "unrecorded device".
func TestIPAMStaleOnlyAddressIsNotListed(t *testing.T) {
	t.Parallel()
	const moved = "aa:bb:cc:00:00:05"
	v := conflictView(t, conflictCfg, ipamObservation{ObservedAt: time.Now(),
		Leases: []ipamLease{{MAC: moved, IP: "192.168.1.151", Hostname: "laptop"}},
		Neigh:  []ipamNeighbour{{MAC: moved, IP: "192.168.1.150", Stale: true}}})
	for _, a := range v.Addresses {
		if a.IP == "192.168.1.150" {
			t.Fatalf("ghost row: %+v %+v", a, v.Conflicts)
		}
	}
}

func TestParseNeighbourState(t *testing.T) {
	t.Parallel()
	s := parseSideTables("##neigh\n" +
		"aa:bb:cc:00:00:01 192.168.1.10 REACHABLE\n" +
		"aa:bb:cc:00:00:01 192.168.1.11 STALE\n" +
		"aa:bb:cc:00:00:02 192.168.1.12 STALE\n")
	obs := buildObservation(s, false, time.Now())
	want := []ipamNeighbour{{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.10"}, {MAC: "aa:bb:cc:00:00:02", IP: "192.168.1.12", Stale: true}}
	if len(obs.Neigh) != 2 || obs.Neigh[0] != want[0] || obs.Neigh[1] != want[1] {
		t.Fatalf("got %+v", obs.Neigh)
	}
}

// A board's cable and Wi-Fi ports have neighbouring factory addresses. One name on both is one
// machine, not a duplicate name, also when the second port is offline.
func TestIPAMSameNameOnNeighbouringMACsIsOneDevice(t *testing.T) {
	t.Parallel()
	// Factory addresses: aa:... would count as private.
	factory := strings.ReplaceAll(conflictCfg, "aa:bb:cc", "00:bb:cc")
	view := func(radio string) ipamView {
		return conflictView(t, factory, ipamObservation{ObservedAt: time.Now(),
			Leases: []ipamLease{{MAC: radio, IP: "192.168.1.150", Hostname: "Printer"}},
			Neigh:  []ipamNeighbour{{MAC: "00:bb:cc:00:00:01", IP: "192.168.1.20"}}})
	}
	if c := conflictsByKind(view("00:bb:cc:00:00:02"))[conflictDuplicateHostname]; len(c) != 0 {
		t.Fatalf("one board reported twice: %+v", c)
	}
	for _, other := range []string{"00:bb:cc:00:00:09", "00:bb:cd:00:00:02"} {
		if c := conflictsByKind(view(other))[conflictDuplicateHostname]; len(c) != 1 {
			t.Fatalf("two devices with one name not reported for %s: %+v", other, c)
		}
	}
}

// Phones change their private address. An old entry under an earlier one on a reserved address
// is history; a fresh entry is a real second user.
func TestIPAMOldPrivateMACOnReservedAddressIsNoClaim(t *testing.T) {
	t.Parallel()
	view := func(other string, stale bool) []ipamConflict {
		v := conflictView(t, conflictCfg, ipamObservation{ObservedAt: time.Now()},
			ipamObsInput{DeviceID: "a1", Name: "ap-1", Obs: ipamObservation{ObservedAt: time.Now(),
				Neigh: []ipamNeighbour{{MAC: other, IP: "192.168.1.20", Stale: stale}}}})
		return conflictsByKind(v)[conflictIPMultipleMACs]
	}
	if c := view("46:1e:88:00:00:05", true); len(c) != 0 {
		t.Fatalf("old private address counted: %+v", c)
	}
	if c := view("46:1e:88:00:00:05", false); len(c) != 1 {
		t.Fatalf("fresh private address must count: %+v", c)
	}
	if c := view("00:11:22:00:00:05", true); len(c) != 1 {
		t.Fatalf("old entry with a factory address must count: %+v", c)
	}
}

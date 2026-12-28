package main

import (
	"testing"
	"time"
)

// Address rows carry the same maker and device-type marks as the Wi-Fi client list.
func TestIPAMRowsCarryVendorAndType(t *testing.T) {
	t.Parallel()
	obs := ipamObservation{ObservedAt: time.Now(), Leases: []ipamLease{
		{MAC: "b8:27:eb:12:34:56", IP: "192.168.1.30", Hostname: "pi"},
		{MAC: "46:11:22:33:44:55", IP: "192.168.1.31", Hostname: "iphone"},
		{MAC: "46:11:22:33:44:66", IP: "192.168.1.32", Hostname: "box7"},
	}}
	v := buildIPAMView(ipamInputs{Observations: []ipamObsInput{{DeviceID: "r1", Name: "main", Obs: obs}}})
	by := func(view ipamView) map[string]ipamAddress {
		m := map[string]ipamAddress{}
		for _, a := range view.Addresses {
			m[a.IP] = a
		}
		return m
	}
	got := by(v)
	if a := got["192.168.1.30"]; a.Vendor != "Raspberry Pi" || a.Type != classifyClientType("pi") {
		t.Errorf("maker from the address prefix: %+v", a)
	}
	if a := got["192.168.1.31"]; a.Vendor != "Apple" || a.Type != clientTypePhone {
		t.Errorf("maker and type from the name: %+v", a)
	}
	if a := got["192.168.1.32"]; a.Vendor != "" {
		t.Errorf("private address must not get a guessed maker: %+v", a)
	}
	// Roles that may not see names get nothing that was derived from one.
	ro := by(ipamForRole(v, "readonly"))
	if a := ro["192.168.1.31"]; a.Vendor != "" || a.Type != "" {
		t.Errorf("readonly leaks name-derived marks: %+v", a)
	}
	if a := ro["192.168.1.30"]; a.Vendor != "Raspberry Pi" || a.Type != "" {
		t.Errorf("readonly keeps the prefix maker only: %+v", a)
	}
}

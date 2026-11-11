package main

import "testing"

// An AP's uplink port learns every address behind the router. Only ports that are known not to be
// the uplink may attribute clients to the AP.
func TestPortClientsAreLocal(t *testing.T) {
	cases := []struct {
		name   string
		role   string
		port   string
		uplink string
		want   bool
	}{
		{"router always local", "router", "lan1", "", true},
		{"ap uplink is not local", "access_point", "lan4", "lan4", false},
		{"ap spare port is local", "access_point", "lan1", "lan4", true},
		{"ap without a known uplink reports none", "access_point", "lan4", "", false},
		{"ap port recorded as uplink but different interface", "access_point", "lan4", "lan1", true},
	}
	for _, c := range cases {
		if got := portClientsAreLocal(c.role, c.port, c.uplink); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

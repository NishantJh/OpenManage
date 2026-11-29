package main

import "testing"

// An AP's uplink port learns every address behind the router. Only ports that are known not to be
// the uplink may attribute clients to the AP.
func TestPortClientsAreLocal(t *testing.T) {
	t.Parallel()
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

// The Usage radio tiles use the same connected-client store as the Map and device page. Clients
// are matched by netdev, with a fallback to the friendly "SSID · band" label; hidden clients and
// wired rows are left alone.
func TestAttachWifiClients(t *testing.T) {
	t.Parallel()
	list := []usageInterface{
		{DeviceID: "d1", Name: "phy0-ap0", Kind: "wifi", Label: "Home · 5 GHz"},
		{DeviceID: "d1", Name: "phy1-ap0", Kind: "wifi", Label: "Home · 2.4 GHz"},
		{DeviceID: "d1", Name: "lan2", Kind: "port"},
	}
	clients := []wifiUsageClient{
		{ID: "a", Name: "Phone", MACHint: "aa:00", DeviceID: "d1", Interface: "phy0-ap0"},
		{ID: "b", Name: "TV", MACHint: "bb:00", DeviceID: "d1", Interface: "wlan1"}, // label fallback
		{ID: "c", Name: "Hidden", MACHint: "cc:00", DeviceID: "d1", Interface: "phy0-ap0", Hidden: true},
	}
	labelOf := func(_, iface string) string {
		if iface == "wlan1" {
			return "Home · 2.4 GHz"
		}
		return ""
	}
	attachWifiClients(list, clients, labelOf)
	if len(list[0].Clients) != 1 || list[0].Clients[0].Name != "Phone" {
		t.Fatalf("5 GHz tile = %+v", list[0].Clients)
	}
	if len(list[1].Clients) != 1 || list[1].Clients[0].Name != "TV" {
		t.Fatalf("2.4 GHz tile (label fallback) = %+v", list[1].Clients)
	}
	if len(list[2].Clients) != 0 {
		t.Fatalf("wired row must be untouched: %+v", list[2].Clients)
	}
}

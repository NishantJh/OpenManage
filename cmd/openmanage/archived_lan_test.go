package main

import "testing"

func TestArchivedLAN(t *testing.T) {
	cfg := []byte("config interface 'loopback'\n\toption ipaddr '127.0.0.1'\n\nconfig interface 'lan'\n\toption proto 'static'\n\tlist ipaddr '192.168.5.1/24'\n\nconfig interface 'wan'\n\toption proto 'dhcp'\n")
	a, p := archivedLAN(cfg)
	if a != "192.168.5.1" || p != "static" {
		t.Fatalf("got %q %q", a, p)
	}
	if r := restorePreviewResult(a, p, "192.168.1.1"); r["address_differs"] != true {
		t.Fatal("expected differs")
	}
	if r := restorePreviewResult(a, p, "192.168.5.1"); r["address_differs"] != false {
		t.Fatal("same address must not warn")
	}
	if r := restorePreviewResult("", "dhcp", "192.168.1.1"); r["address_differs"] != false {
		t.Fatal("dhcp must not warn")
	}
}

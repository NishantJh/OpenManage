package main

import (
	"encoding/hex"
	"testing"
)

func TestOUIVendor(t *testing.T) {
	t.Parallel()
	cases := []struct{ mac, want string }{
		{"00:0d:93:11:22:33", "Apple"},                         // Apple OUI outside the old curated table
		{"dc:a6:32:b1:4f:08", "Raspberry Pi"},                  // Raspberry Pi
		{"dc:a6:32:••:••:••", "Raspberry Pi"},                  // masked hint
		{"00:11:32:aa:bb:cc", "Synology"},                      // another maker outside the old table
		{"c8:5c:e2:70:00:00", "SYNERGY SYSTEMS AND SOLUTIONS"}, // MA-M (28-bit)
		{"8c:1f:64:af:a0:00", "DATA ELECTRONIC DEVICES"},       // MA-S (36-bit)
		{"46:11:22:33:44:55", ""},                              // private/random MAC
		{"nonsense", ""},
	}
	for _, tc := range cases {
		if got := ouiVendor(tc.mac); got != tc.want {
			t.Errorf("ouiVendor(%q) = %q, want %q", tc.mac, got, tc.want)
		}
	}
}

func TestNormalizeVendor(t *testing.T) {
	t.Parallel()
	cases := []struct{ raw, want string }{
		{"Apple, Inc.", "Apple"},
		{"Raspberry Pi Trading Ltd", "Raspberry Pi"},
		{"Samsung Electronics Co.,Ltd", "Samsung"},
		{"Hewlett Packard", "HP"},
		{"Hangzhou Hikvision Digital Technology Co.,Ltd.", "Hikvision"},
		{"Shenzhen Foo Technology Co., Ltd.", "Shenzhen Foo Technology"},
		{"Private", ""},
		{"IEEE Registration Authority", ""},
	}
	for _, tc := range cases {
		if got := normalizeVendor(tc.raw); got != tc.want {
			t.Errorf("normalizeVendor(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestVendorForClientUsesFullOUI(t *testing.T) {
	t.Parallel()
	if typ := classifyClientType("iPhone"); typ != clientTypePhone {
		t.Fatalf("classifyClientType = %q; want phone", typ)
	}
	if vendor := vendorForClient("iPhone", "00:0d:93:••:••:••"); vendor != "Apple" {
		t.Fatalf("vendorForClient = %q; want Apple", vendor)
	}
}

func TestVendorForClientRowUsesSealedFullMAC(t *testing.T) {
	t.Parallel()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	k := []byte("client-key-bytes-0000000000000000")
	id := hex.EncodeToString(k)
	ct, err := sealSecret(key, []byte("8c:1f:64:af:a0:00"), clientAAD(k))
	if err != nil {
		t.Fatal(err)
	}
	if got := vendorForClientRow(key, id, "Unknown", "8c:1f:64:••:••:••", ct); got != "DATA ELECTRONIC DEVICES" {
		t.Fatalf("vendorForClientRow = %q", got)
	}
	if got := vendorForClientRow(nil, id, "Unknown", "8c:1f:64:••:••:••", ct); got != "" {
		t.Fatalf("fallback = %q", got)
	}
}

func TestVendorForClientNameFallback(t *testing.T) {
	t.Parallel()
	private := "46:11:22:••:••:••"
	cases := []struct{ name, mac, want string }{
		{"iPhone", private, "Apple"},
		{"Dads-iPhone", private, "Apple"},
		{"MacBook-Pro", private, "Apple"},
		{"Apple TV", private, "Apple"},
		{"Galaxy S23", private, "Samsung"},
		{"Galaxy Tab S9", private, "Samsung"},
		{"Pixel 8", private, "Google"},
		{"Fire TV Stick", private, "Amazon"},
		{"Roku-Ultra", private, "Roku"},
		{"PlayStation 5", private, "PlayStation"},
		{"Xbox Series X", private, "Xbox"},
		{"Nintendo Switch", private, "Nintendo"},
		{"Philips TV", private, "Philips"},
		{"Philips Hue", private, "Philips Hue"},
		{"TP-Link Kasa", private, "TP-Link"},
		{"D-Link Camera", private, "D-Link"},
		{"shellyplug-1", private, "Shelly"},
		{"esp32-sensor", private, "Espressif"},
		{"Raspberry Pi", private, "Raspberry Pi"},
		{"LivingRoom-TV", private, ""},
		{"DESKTOP-AB12", private, ""},
		{"ESP_1A2B", private, ""},
		{"engineering", private, ""},
		// A known MAC always wins over the name.
		{"iPhone", "dc:a6:32:••:••:••", "Raspberry Pi"},
	}
	for _, tc := range cases {
		if got := vendorForClient(tc.name, tc.mac); got != tc.want {
			t.Errorf("vendorForClient(%q, %q) = %q, want %q", tc.name, tc.mac, got, tc.want)
		}
	}
}

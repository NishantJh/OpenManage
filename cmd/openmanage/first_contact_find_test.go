package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestFirstContactScanHosts(t *testing.T) {
	hosts, err := firstContactScanHosts("192.168.1.0/24")
	if err != nil || len(hosts) != 254 {
		t.Fatalf("hosts = %d, err = %v", len(hosts), err)
	}
	if hosts[0] != "192.168.1.1" || hosts[len(hosts)-1] != "192.168.1.254" {
		t.Fatalf("range = %s .. %s", hosts[0], hosts[len(hosts)-1])
	}
	hosts, err = firstContactScanHosts("10.0.0.0/23")
	if err != nil || len(hosts) != 510 {
		t.Fatalf("/23 hosts = %d, err = %v", len(hosts), err)
	}
	for _, bad := range []string{"10.0.0.0/22", "8.8.8.0/24", "not-a-subnet", "192.168.1.1"} {
		if _, err := firstContactScanHosts(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestParseFirstContactFacts(t *testing.T) {
	out := "##mac\nAA:BB:CC:11:22:33\n" +
		"##hostname\nOM-AP-abcdef\n" +
		"##board\n{\"model\":{\"name\":\"Netgear AX23\"}}\n" +
		"##ubus\n{\"model\":\"ignored\"}\n" +
		"##lease\n{\"ipv4-address\":[{\"address\":\"192.168.1.37\",\"mask\":24}]}\n"
	got := parseFirstContactFacts("192.168.1.1", []byte(out), "SHA256:test")
	if got.MAC != "aa:bb:cc:11:22:33" || got.Hostname != "OM-AP-abcdef" ||
		got.Model != "Netgear AX23" || got.Address != "192.168.1.37" || got.HostKeyFingerprint != "SHA256:test" {
		t.Fatalf("facts = %+v", got)
	}
	// Missing sections are skipped, and a public lease address is not used.
	got = parseFirstContactFacts("192.168.1.1", []byte("##mac\nnot-a-mac\n##lease\n{\"ipv4-address\":[{\"address\":\"8.8.8.8\"}]}\n"), "")
	if got.MAC != "" || got.Address != "192.168.1.1" {
		t.Fatalf("malformed facts = %+v", got)
	}
}

func TestFirstContactFindCache(t *testing.T) {
	var c firstContactFindCache
	c.set("run", []firstContactFound{{MAC: "aa:bb:cc:11:22:33", Address: "192.168.1.37"}})
	if f, ok := c.get("run", "AA:BB:CC:11:22:33"); !ok || f.Address != "192.168.1.37" {
		t.Fatalf("cache = %+v ok=%v", f, ok)
	}
	if _, ok := c.get("run", "aa:bb:cc:00:00:00"); ok {
		t.Fatal("a different MAC must not match")
	}
	if _, ok := c.get("other", "aa:bb:cc:11:22:33"); ok {
		t.Fatal("a different run must not match")
	}
}

func TestFirstContactPCSubnet(t *testing.T) {
	if got := firstContactPCSubnet("192.168.1.50:1234"); got != "192.168.1.0/24" {
		t.Fatalf("subnet = %q", got)
	}
	for _, bad := range []string{"8.8.8.8:1234", "not-an-address", "[::1]:1234"} {
		if got := firstContactPCSubnet(bad); got != "" {
			t.Errorf("%q = %q, want empty", bad, got)
		}
	}
}

func TestFirstContactFindRoutesAreDarkWhileLocked(t *testing.T) {
	if apOnlyUnlocked {
		t.Skip("gate is unlocked; the routes are expected")
	}
	var paths []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		paths = append(paths, pattern)
	})
	for _, p := range paths {
		if strings.Contains(p, "/api/first-contact/find") || strings.Contains(p, "/api/first-contact/adopt") {
			t.Fatalf("locked gate registered %s", p)
		}
	}
}

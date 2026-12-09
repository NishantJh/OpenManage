package main

import (
	"strings"
	"testing"

	"github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"
)

const wgKeyA = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
const wgKeyB = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB="

func TestWireGuardCatalog(t *testing.T) {
	sec, ok := settingscatalog.LookupSection("network", "wireguard_wg0")
	if !ok || !sec.CanAdd {
		t.Fatal("peer section missing")
	}
	good := map[string]string{"description": "phone", "public_key": wgKeyA, "allowed_ips": "10.8.0.2/32", "persistent_keepalive": "25"}
	if msg := settingscatalog.ValidateSectionValues(sec, good); msg != "" {
		t.Fatalf("valid peer refused: %s", msg)
	}
	for name, bad := range map[string]map[string]string{
		"short key": {"description": "p", "public_key": "abc", "allowed_ips": "10.8.0.2/32"},
		"bad ips":   {"description": "p", "public_key": wgKeyA, "allowed_ips": "nope"},
		"bad host":  {"description": "p", "public_key": wgKeyA, "allowed_ips": "10.8.0.2/32", "endpoint_host": "a b;rm"},
		"no key":    {"description": "p", "allowed_ips": "10.8.0.2/32"},
		"keepalive": {"description": "p", "public_key": wgKeyA, "allowed_ips": "10.8.0.2/32", "persistent_keepalive": "70000"},
	} {
		if settingscatalog.ValidateSectionValues(sec, bad) == "" {
			t.Errorf("%s accepted", name)
		}
	}
	for _, o := range sec.Options {
		if strings.Contains(o.Name, "private") || o.Name == "preshared_key" {
			t.Fatalf("secret option %s in catalog", o.Name)
		}
	}
	if msg := validateSectionValuesInput(good); msg != "" {
		t.Fatalf("peer values refused by the input check: %s", msg)
	}
	if validateSectionValuesInput(map[string]string{"private_key": wgKeyA}) == "" || validateSectionValuesInput(map[string]string{"preshared_key": wgKeyA}) == "" {
		t.Fatal("secret keys must stay on the sealed path")
	}
	if !sectionTypeAllowed("network", "wireguard_wg1") || sectionTypeAllowed("network", "wireguard_") {
		t.Fatal("peer types not allow-listed correctly")
	}
	if !routeReplacesDefault("wireguard_wg0", map[string]string{"allowed_ips": "0.0.0.0/0", "route_allowed_ips": "1"}) {
		t.Fatal("full tunnel not flagged")
	}
	if routeReplacesDefault("wireguard_wg0", map[string]string{"allowed_ips": "0.0.0.0/0"}) {
		t.Fatal("no routes should not be flagged")
	}
}

func TestWireGuardGuard(t *testing.T) {
	base := uciConfig{
		"network.wg0": "interface", "network.wg0.proto": "wireguard",
		"network.p1": "wireguard_wg0", "network.p1.public_key": wgKeyA, "network.p1.allowed_ips": "10.8.0.2/32",
	}
	edit := []configBatchItem{{Op: "edit_section", Config: "network", Section: "p1", SectionType: "wireguard_wg0"}}
	if msg := wireguardGuard(base, edit, "192.168.1.1"); msg != "" {
		t.Fatalf("valid state refused: %s", msg)
	}
	dup := uciConfig{}
	for k, v := range base {
		dup[k] = v
	}
	dup["network.p2"] = "wireguard_wg0"
	dup["network.p2.public_key"] = wgKeyA
	if wireguardGuard(dup, edit, "192.168.1.1") == "" {
		t.Fatal("duplicate public key accepted")
	}
	orphan := uciConfig{"network.p1": "wireguard_wg0", "network.p1.public_key": wgKeyB}
	if wireguardGuard(orphan, edit, "192.168.1.1") == "" {
		t.Fatal("peer without tunnel accepted")
	}
	mgmt := uciConfig{}
	for k, v := range base {
		mgmt[k] = v
	}
	mgmt["network.p1.allowed_ips"] = "192.168.1.0/24"
	mgmt["network.p1.route_allowed_ips"] = "1"
	if wireguardGuard(mgmt, edit, "192.168.1.1") == "" {
		t.Fatal("route over the management address accepted")
	}
	mgmt["network.p1.route_allowed_ips"] = "0"
	if msg := wireguardGuard(mgmt, edit, "192.168.1.1"); msg != "" {
		t.Fatalf("no routes refused: %s", msg)
	}
	add := []configBatchItem{{Op: "add_section", Config: "network", Section: "tun", SectionType: "interface", Values: map[string]string{"proto": "wireguard"}}}
	if wireguardGuard(base, add, "") == "" {
		t.Fatal("bad tunnel name accepted")
	}
}

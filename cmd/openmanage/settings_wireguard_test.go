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

func TestWireGuardKeyGeneration(t *testing.T) {
	priv, pub, err := generateWireGuardKey()
	if err != nil {
		t.Fatal(err)
	}
	if !settingscatalog.ValidWireGuardKey(priv) || !settingscatalog.ValidWireGuardKey(pub) || priv == pub {
		t.Fatal("generated key pair is not valid")
	}
	if !validSecretValue("network", "private_key", priv) {
		t.Fatal("generated private key refused by the sealed path")
	}
	priv2, _, _ := generateWireGuardKey()
	if priv == priv2 {
		t.Fatal("two keys are equal")
	}
}

func TestParseStatusWireGuard(t *testing.T) {
	if got := parseStatusWireGuard("NOWG\n"); !got.Checked || got.Installed || len(got.Peers) != 0 {
		t.Fatalf("missing tools misread: %+v", got)
	}
	out := "I\twg0\t" + wgKeyA + "\t51820\n" +
		"P\twg0\t" + wgKeyB + "\t203.0.113.5:51820\t10.8.0.2/32,10.9.0.0/24\t1700000000\t1234\t5678\toff\n" +
		"P\twg0\tbad\t(none)\t(none)\t0\t0\t0\t0\n" +
		"P\twg0\t" + wgKeyA + "\t(none)\t(none)\tx\t0\t0\t0\n" +
		"garbage line\n"
	got := parseStatusWireGuard(out)
	if !got.Installed || len(got.Tunnels) != 1 || len(got.Peers) != 1 {
		t.Fatalf("parsed wrong: %+v", got)
	}
	p := got.Peers[0]
	if p.Received != 1234 || p.Sent != 5678 || p.Handshake != 1700000000 || p.Keepalive != 0 || p.Endpoint != "203.0.113.5:51820" {
		t.Fatalf("peer wrong: %+v", p)
	}
	var back statusWireGuard
	back.Tunnels, back.Peers = []wgTunnelStatus{}, []wgPeerStatus{}
	for _, r := range wireGuardRecords(got) {
		back.addRecord(r.Entity, r.Key, r.Fields)
	}
	if !back.Installed || len(back.Peers) != 1 || back.Peers[0] != p || len(back.Tunnels) != 1 {
		t.Fatalf("records do not round-trip: %+v", back)
	}
	if !strings.Contains(statusWireGuardOperation.command, `print "I\t"$1"\t"$3"\t"$4`) || strings.Contains(statusWireGuardOperation.command, "$2\"\\t\"$3") {
		t.Fatal("the awk filter must not print the private or preshared key columns")
	}
}

func TestWireGuardInstallOperation(t *testing.T) {
	if !opWireGuardInstall.allows(roleAdmin) || opWireGuardInstall.allows(roleOperator) || opWireGuardInstall.Class != operationWrite {
		t.Fatal("the install must be an admin write operation")
	}
	if !strings.Contains(opWireGuardInstall.command, "om_guard wireguard-tools") || !strings.Contains(opWireGuardInstall.command, "om_add wireguard-tools") {
		t.Fatal("the install command must name only the fixed package")
	}
}

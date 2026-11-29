package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

const testSetupPublicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITestKeyMaterialForUnitTestsOnly openmanage"

func TestLuciClickPathsCoverEverySupportedVersion(t *testing.T) {
	have := map[string]bool{}
	for _, p := range luciClickPaths {
		if len(p.Steps) < 4 {
			t.Errorf("%s: click path too short", p.Version)
		}
		have[p.Version] = true
	}
	for _, v := range firstContactVersions {
		if !have[v] {
			t.Errorf("supported version %s has no click path; check it on a device and add it", v)
		}
	}
}

func fcView() ipamView {
	_, n, _ := net.ParseCIDR("192.168.1.0/24")
	return ipamView{
		Subnets:   []ipamSubnet{{CIDR: "192.168.1.0/24", Router: "192.168.1.1", PoolStart: "192.168.1.100", PoolEnd: "192.168.1.200", network: n, poolLo: 0xC0A80164, poolHi: 0xC0A801C8, hasPool: true}},
		Addresses: []ipamAddress{{IP: "192.168.1.2", Sources: []string{"lease"}}},
	}
}

func TestFirstContactAPUsesFreeAddressAndKeepsOrder(t *testing.T) {
	p, st, msg := firstContactFromView(fcView(), firstContactRequest{Role: "ap"})
	if st != 0 {
		t.Fatal(st, msg)
	}
	if p.Address != "192.168.1.3" || p.Gateway != "192.168.1.1" || p.Netmask != "255.255.255.0" {
		t.Fatalf("plan: %+v", p)
	}
	if !p.PCWarning {
		t.Error("home network overlaps 192.168.1.x: PC warning expected")
	}
	lines := strings.Split(p.Block, "\n")
	if !strings.Contains(lines[0], "dhcp.lan.ignore") {
		t.Errorf("DHCP server must go off first: %q", lines[0])
	}
	ip, commit := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "network.lan.ipaddr") {
			ip = i
		}
		if strings.Contains(l, "uci commit network") {
			commit = i
		}
	}
	if ip < 0 || commit < ip {
		t.Errorf("address must be set last, then committed: %v", lines)
	}
	if !strings.HasPrefix(p.SSHCommand, "ssh ") || !strings.Contains(p.SSHCommand, "root@192.168.1.1") {
		t.Errorf("ssh line: %s", p.SSHCommand)
	}
	if !strings.Contains(p.UndoCommand, "network.lan.ipaddr='192.168.1.1'") {
		t.Errorf("undo must restore the fresh address: %s", p.UndoCommand)
	}
}

func TestFirstContactAPAddressChecks(t *testing.T) {
	for _, bad := range []string{"192.168.1.2", "192.168.1.1", "10.0.0.5", "x; reboot", "192.168.1.3'; reboot #"} {
		if _, st, _ := firstContactFromView(fcView(), firstContactRequest{Role: "ap", Address: bad}); st == 0 {
			t.Errorf("address %q must be refused", bad)
		}
	}
	if _, st, msg := firstContactFromView(fcView(), firstContactRequest{Role: "ap", Address: "192.168.1.50"}); st != 0 {
		t.Errorf("free address refused: %s", msg)
	}
}

func TestFirstContactNoStoredNetworkNeedsTypedAnswers(t *testing.T) {
	if _, st, _ := firstContactFromView(ipamView{}, firstContactRequest{Role: "ap"}); st == 0 {
		t.Error("with no stored network and no typed answers the plan must ask")
	}
	p, st, msg := firstContactFromView(ipamView{}, firstContactRequest{Role: "ap", Address: "10.0.0.20", Gateway: "10.0.0.1", Prefix: 24})
	if st != 0 {
		t.Fatal(msg)
	}
	if p.PCWarning {
		t.Error("10.0.0.0/24 does not overlap the fresh device range")
	}
	if _, st, _ := firstContactFromView(ipamView{}, firstContactRequest{Role: "ap", Address: "10.0.1.20", Gateway: "10.0.0.1", Prefix: 24}); st == 0 {
		t.Error("gateway outside the network must be refused")
	}
}

func TestFirstContactRouterKeepsAddressNeedsNoCommand(t *testing.T) {
	p, st, msg := firstContactFromView(ipamView{}, firstContactRequest{Role: "router"})
	if st != 0 {
		t.Fatal(msg)
	}
	if p.NeedsCommand || p.SSHCommand != "" {
		t.Errorf("router at the fresh address needs no command: %+v", p)
	}
	p, _, _ = firstContactFromView(ipamView{}, firstContactRequest{Role: "router", Address: "10.0.0.1", Prefix: 24})
	if !p.NeedsCommand || strings.Contains(p.Block, "dhcp.lan.ignore") || strings.Contains(p.Block, "gateway") {
		t.Errorf("a router keeps its DHCP server and has no gateway: %s", p.Block)
	}
}

func TestFirstContactTargetAndProbe(t *testing.T) {
	for _, bad := range []string{"8.8.8.8", "127.0.0.1", "::1", "host.example", "", "192.168.1.1; id"} {
		if _, err := firstContactTarget(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
	if _, err := firstContactTarget("192.168.1.20"); err != nil {
		t.Error(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback")
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	if err := probeTCP(context.Background(), "127.0.0.1", port, time.Second); err != nil {
		t.Errorf("open port: %v", err)
	}
	l.Close()
	if err := probeTCP(context.Background(), "127.0.0.1", port, time.Second); err == nil {
		t.Error("closed port must fail")
	}
}

func TestFirstContactCheckNamesFailedStep(t *testing.T) {
	old := firstContactPort
	firstContactPort = "1"
	defer func() { firstContactPort = old }()
	steps := firstContactCheck(context.Background(), netip.MustParseAddr("127.0.0.1"))
	if steps[0].OK || steps[0].Reason == "" {
		t.Errorf("failed step needs a reason: %+v", steps[0])
	}
}

func TestFirstContactFollowLines(t *testing.T) {
	lines := firstContactFollowLines(testSetupPublicKey, "OM-AP-abcdef")
	joined := strings.Join(lines, "\n")
	for _, want := range []string{
		"dhcp.lan.ignore='1'", "dhcp.lan.dhcpv6='disabled'", "dhcp.lan.ra='disabled'",
		"dhcp.lan.ndp='disabled'", "network.lan.hostname='OM-AP-abcdef'", "network.lan.proto='dhcp'",
		"uci -q delete network.lan.ipaddr", "uci -q delete network.lan.netmask",
		"uci -q delete network.lan.gateway", "uci -q delete network.lan.dns",
		"uci -q delete network.lan.ip6assign", "Done. Unplug me and plug me into your router.",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q", want)
		}
	}
	if !strings.Contains(joined, testSetupPublicKey) {
		t.Error("the command must install the run's public key")
	}
	if strings.Contains(joined, "PRIVATE KEY") {
		t.Error("a private key must never reach the command")
	}
	proto := strings.Index(joined, "network.lan.proto='dhcp'")
	commit := strings.Index(joined, "uci commit network")
	if proto < 0 || commit < proto {
		t.Errorf("the address change must be last before the commit:\n%s", joined)
	}
	undo := strings.Join(firstContactFollowUndoLines(testSetupPublicKey), "\n")
	if !strings.Contains(undo, "network.lan.proto='static'") ||
		!strings.Contains(undo, "network.lan.ipaddr='192.168.1.1'") ||
		!strings.Contains(undo, "delete network.lan.hostname") ||
		!strings.Contains(undo, testSetupPublicKey) {
		t.Errorf("undo must restore the defaults and remove the setup key:\n%s", undo)
	}
}

func TestFirstContactFollowPlan(t *testing.T) {
	run := firstContactRun{ID: "12345678-1234-1234-1234-123456789abc", PublicKey: testSetupPublicKey, ExpiresAt: time.Now().Add(time.Hour)}
	p := buildFirstContactFollowPlan(run, "yes")
	if p.AddressMode != "follow" || p.SetupRunID != run.ID || p.PCNeedsDisconnect != "yes" || !p.NeedsCommand {
		t.Fatalf("plan = %+v", p)
	}
	if p.Address != "" || p.Gateway != "" || p.Subnet != "" || p.Netmask != "" {
		t.Fatalf("follow mode needs no address, gateway or subnet: %+v", p)
	}
	if !strings.Contains(p.SSHCommand, "root@192.168.1.1") || !strings.Contains(p.Block, testSetupPublicKey) {
		t.Fatalf("command = %q", p.SSHCommand)
	}
	if strings.Contains(p.Block, "PRIVATE KEY") || strings.Contains(p.SSHCommand, "PRIVATE KEY") {
		t.Fatal("a private key reached the plan")
	}
	if p.ExpiresAt == "" {
		t.Fatal("the plan must say when the run expires")
	}
}

func TestFirstContactLockedPlanHasNoNewFields(t *testing.T) {
	p, st, msg := firstContactFromView(fcView(), firstContactRequest{Role: "ap"})
	if st != 0 {
		t.Fatal(st, msg)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"address_mode", "setup_run_id", "expires_at", "pc_needs_disconnect"} {
		if bytes.Contains(raw, []byte(`"`+key+`"`)) {
			t.Errorf("locked plan leaked %s: %s", key, raw)
		}
	}
}

func TestPCNeedsDisconnectHint(t *testing.T) {
	cases := []struct {
		apSubnets []string
		remote    string
		want      string
	}{
		{[]string{"192.168.1.0/24"}, "10.0.0.5:1234", "yes"},
		{[]string{"10.0.0.0/24"}, "192.168.1.5:1234", "no"},
		{nil, "192.168.1.5:1234", "yes"},
		{nil, "10.0.0.5:1234", "no"},
		{nil, "not-an-address", "unknown"},
	}
	for _, c := range cases {
		if got := pcNeedsDisconnectHint(c.apSubnets, c.remote); got != c.want {
			t.Errorf("%v %q = %q, want %q", c.apSubnets, c.remote, got, c.want)
		}
	}
}

func TestFirstContactRunHostname(t *testing.T) {
	if got := firstContactRunHostname("12345678-90ab-cdef-1234-567890abcdef"); got != "OM-AP-123456" {
		t.Fatalf("hostname = %q", got)
	}
}

func TestFirstContactRunSealsAndExpires(t *testing.T) {
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	run, err := a.createFirstContactRun(ctx, "follow")
	if err != nil {
		t.Fatal(err)
	}
	if run.ID == "" || !firstContactPublicKeyPattern.MatchString(run.PublicKey) {
		t.Fatalf("run = %+v", run)
	}
	loaded, privatePEM, err := a.loadFirstContactRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.PublicKey != run.PublicKey {
		t.Fatalf("public key changed: %+v", loaded)
	}
	block, _ := pem.Decode(privatePEM)
	if block == nil {
		t.Fatal("the sealed private key is not PEM")
	}
	key, err := ssh.ParseRawPrivateKey(privatePEM)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	if signer.PublicKey().Type() != ssh.KeyAlgoED25519 {
		t.Fatalf("key type = %s", signer.PublicKey().Type())
	}
	if _, err := a.db.Exec(ctx, `UPDATE first_contact_runs SET expires_at=NOW()-INTERVAL '1 minute' WHERE id=$1`, run.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.loadFirstContactRun(ctx, run.ID); err == nil {
		t.Fatal("an expired run must be refused")
	}
	a.deleteFirstContactRun(ctx, run.ID)
	if _, _, err := a.loadFirstContactRun(ctx, run.ID); err == nil {
		t.Fatal("a deleted run must be refused")
	}
}

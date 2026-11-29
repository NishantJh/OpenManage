package main

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestLuciClickPathsCoverEverySupportedVersion(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	old := firstContactPort
	firstContactPort = "1"
	defer func() { firstContactPort = old }()
	steps := firstContactCheck(context.Background(), netip.MustParseAddr("127.0.0.1"))
	if steps[0].OK || steps[0].Reason == "" {
		t.Errorf("failed step needs a reason: %+v", steps[0])
	}
}

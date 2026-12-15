package main

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestMaintenanceOpsAreFixedAndWriteClass(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, m := range maintenanceOps {
		if seen[m.Name] || m.op.Name != m.Name || m.op.Class != operationWrite || m.op.command == "" {
			t.Fatalf("bad maintenance op %q", m.Name)
		}
		seen[m.Name] = true
	}
	if _, ok := findMaintenanceOp("rm -rf /"); ok {
		t.Fatal("unknown names must not resolve")
	}
}

func TestCheckMaintenanceRequest(t *testing.T) {
	t.Parallel()
	reboot, _ := findMaintenanceOp("reboot")
	wifi, _ := findMaintenanceOp("restart_wifi")
	dns, _ := findMaintenanceOp("restart_dnsmasq")
	cases := []struct {
		name string
		m    maintenanceOp
		role string
		in   maintenanceRequest
		want int
	}{
		{"safe op needs nothing", dns, "operator", maintenanceRequest{}, 0},
		{"wifi needs tickbox", wifi, "operator", maintenanceRequest{}, http.StatusBadRequest},
		{"wifi ticked", wifi, "operator", maintenanceRequest{ConfirmDisruptive: true}, 0},
		{"reboot operator refused", reboot, "operator", maintenanceRequest{ConfirmDisruptive: true, ConfirmName: "ap1"}, http.StatusForbidden},
		{"reboot wrong name", reboot, "admin", maintenanceRequest{ConfirmDisruptive: true, ConfirmName: "x"}, http.StatusBadRequest},
		{"reboot ok", reboot, "admin", maintenanceRequest{ConfirmDisruptive: true, ConfirmName: "ap1"}, 0},
	}
	for _, c := range cases {
		if got, _ := checkMaintenanceRequest(c.m, c.role, "ap1", c.in); got != c.want {
			t.Errorf("%s: got %d want %d", c.name, got, c.want)
		}
	}
}

func TestMaintenanceOpsFollowRunningServices(t *testing.T) {
	t.Parallel()
	services := parseMaintenanceServices("svc firewall up\nsvc wifi up\n")
	names := map[string]bool{}
	for _, m := range maintenanceOpsFor("operator", services) {
		names[m.Name] = true
	}
	if names["restart_dnsmasq"] {
		t.Fatal("an access point without dnsmasq must not offer a DHCP/DNS restart")
	}
	for _, want := range []string{"reload_firewall", "restart_wifi"} {
		if !names[want] {
			t.Fatalf("missing %s for an operator", want)
		}
	}
	if names["reboot"] {
		t.Fatal("reboot is administrator-only")
	}
	services = parseMaintenanceServices("svc dnsmasq up\nsvc firewall up\n")
	names = map[string]bool{}
	for _, m := range maintenanceOpsFor("admin", services) {
		names[m.Name] = true
	}
	if !names["restart_dnsmasq"] {
		t.Fatal("dnsmasq should be offered when it is running")
	}
	if names["restart_wifi"] {
		t.Fatal("wifi must not be offered when no radio service is running")
	}
	if !names["reboot"] {
		t.Fatal("reboot should be offered to administrators")
	}
}

func TestMaintenanceOpRunsFixedCommand(t *testing.T) {
	t.Parallel()
	m, _ := findMaintenanceOp("reload_firewall")
	s := testSession(t, context.Background(), map[string]fakeCommand{m.op.command: {output: ""}})
	if got := s.runWriteFixed(m.op); got.Status != "ok" {
		t.Fatalf("got %#v", got)
	}
}

func TestFirewallReloadNeedsConfirmation(t *testing.T) {
	t.Parallel()
	m, _ := findMaintenanceOp("reload_firewall")
	if got, _ := checkMaintenanceRequest(m, "operator", "ap1", maintenanceRequest{}); got != http.StatusBadRequest {
		t.Fatalf("got %d", got)
	}
}

func TestMaintenanceServiceProbeNeedsLoadedFirewall(t *testing.T) {
	t.Parallel()
	cmd := maintenanceServiceOperation.command
	if !strings.Contains(cmd, "nft list table inet fw4") {
		t.Fatal("firewall must count as up only when its rules are loaded")
	}
	// Init script enabled but firewall off (an access point): the probe prints no firewall line.
	services := parseMaintenanceServices("svc wifi up\n")
	for _, m := range maintenanceOpsFor("admin", services) {
		if m.Name == "reload_firewall" {
			t.Fatal("reload_firewall must not be offered when the firewall is not loaded")
		}
	}
}

func TestFactoryResetNeedsEveryConfirmation(t *testing.T) {
	t.Parallel()
	m, ok := findMaintenanceOp("factory_reset")
	if !ok || !m.Erases || !m.Admin || !m.NeedsName {
		t.Fatalf("factory_reset must be admin, typed-name and erasing: %+v", m)
	}
	full := maintenanceRequest{ConfirmErase: true, ConfirmPhysical: true, ConfirmName: "ap1"}
	cases := []struct {
		name string
		role string
		in   maintenanceRequest
		want int
	}{
		{"operator refused", "operator", full, http.StatusForbidden},
		{"no erase tick", "admin", maintenanceRequest{ConfirmName: "ap1"}, http.StatusBadRequest},
		{"wrong name", "admin", maintenanceRequest{ConfirmErase: true, ConfirmPhysical: true, ConfirmName: "x"}, http.StatusBadRequest},
		{"not at the device", "admin", maintenanceRequest{ConfirmErase: true, ConfirmName: "ap1"}, http.StatusBadRequest},
		{"all confirmed", "admin", full, 0},
	}
	for _, c := range cases {
		if got, _ := checkMaintenanceRequest(m, c.role, "ap1", c.in); got != c.want {
			t.Errorf("%s: got %d want %d", c.name, got, c.want)
		}
	}
}

// Every word must be a shell builtin or stock OpenWrt (firstboot, reboot) or BusyBox sleep.
func TestFactoryResetCommandUsesOnlyStockTools(t *testing.T) {
	t.Parallel()
	m, _ := findMaintenanceOp("factory_reset")
	allowed := map[string]bool{"sleep": true, "firstboot": true, "y": true, "reboot": true, "dev": true, "null": true}
	for _, w := range regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`).FindAllString(m.op.command, -1) {
		if !allowed[w] {
			t.Errorf("factory reset command uses %q", w)
		}
	}
}

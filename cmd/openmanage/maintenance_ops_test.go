package main

import (
	"context"
	"net/http"
	"testing"
)

func TestMaintenanceOpsAreFixedAndWriteClass(t *testing.T) {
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

func TestMaintenanceOpRunsFixedCommand(t *testing.T) {
	m, _ := findMaintenanceOp("reload_firewall")
	s := testSession(t, context.Background(), map[string]fakeCommand{m.op.command: {output: ""}})
	if got := s.runWrite(m.op, struct{}{}); got.Status != "ok" {
		t.Fatalf("got %#v", got)
	}
}

func TestFirewallReloadNeedsConfirmation(t *testing.T) {
	m, _ := findMaintenanceOp("reload_firewall")
	if got, _ := checkMaintenanceRequest(m, "operator", "ap1", maintenanceRequest{}); got != http.StatusBadRequest {
		t.Fatalf("got %d", got)
	}
}

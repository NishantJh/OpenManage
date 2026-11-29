package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Zones are found by type and labelled by name, whatever their order on the device.
func TestFirewallFieldsFollowZoneNames(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"firewall.@defaults[0]":       "defaults",
		"firewall.@defaults[0].input": "REJECT",
		"firewall.@zone[0]":           "zone",
		"firewall.@zone[0].name":      "wan",
		"firewall.@zone[0].forward":   "REJECT",
		"firewall.@zone[1]":           "zone",
		"firewall.@zone[1].name":      "lan",
		"firewall.@zone[1].forward":   "ACCEPT",
		"firewall.guest":              "zone",
		"firewall.guest.name":         "guest",
	}
	labels := map[string]string{}
	for _, f := range firewallFields(cfg) {
		labels[f.Key] = f.Label
	}
	for key, want := range map[string]string{
		"firewall.@zone[0].forward": "wan zone forward",
		"firewall.@zone[1].input":   "lan zone input",
		"firewall.guest.output":     "guest zone output",
	} {
		if labels[key] != want {
			t.Errorf("%s label = %q, want %q", key, labels[key], want)
		}
	}
	if len(labels) != 9 {
		t.Fatalf("got %d zone fields, want 9: %v", len(labels), labels)
	}
	f, ok := settingsField("firewall.@zone[1].forward")
	if !ok || f.SectionType != "zone" || !batchEditableField(f) {
		t.Fatalf("zone forward must be an editable zone field: %+v ok=%v", f, ok)
	}
	if v, exists := readSettingFromConfig(cfg, f); !exists || v != "ACCEPT" {
		t.Fatalf("zone forward read = %q exists=%v", v, exists)
	}
	// A section that is not a zone is refused, even when it has the same option.
	f, ok = settingsField("firewall.@defaults[0].input")
	if ok {
		if _, exists := readSettingFromConfig(cfg, f); exists {
			t.Fatal("a write to a non-zone firewall section must be refused")
		}
	}
	if f, ok := settingsField("firewall.@zone[0].input"); !ok || batchEditableField(f) {
		t.Fatal("zone input stays read-only: it can lock out management")
	}
}

func TestRoamingKeysPinsAndCommunityAreRedacted(t *testing.T) {
	t.Parallel()
	secret := []string{"r0kh", "r1kh", "wps_pin", "ap_pin", "pincode", "community"}
	before, after := uciConfig{"x.s": "t"}, uciConfig{"x.s": "t"}
	for _, name := range secret {
		before["x.s."+name], after["x.s."+name] = "old-"+name, "new-"+name
	}
	changes := diffUCI(before, after)
	if len(changes) != len(secret) {
		t.Fatalf("got %d changes, want %d", len(changes), len(secret))
	}
	for _, c := range changes {
		if !c.Redacted || c.Old != "" || c.New != "" {
			t.Errorf("%s was not redacted in the diff: %+v", c.Path, c)
		}
	}
	for _, section := range groupSettings(after, []byte("01234567890123456789012345678901"))["x"].Sections {
		for _, option := range section.Options {
			if !option.Secret || option.Value != "" {
				t.Errorf("%s was not redacted in the settings view: %+v", option.Name, option)
			}
		}
	}
	// Names that only look secret stay readable.
	for _, name := range []string{"ft_psk_generate_local", "auth_server", "wpa_group_rekey"} {
		f, _ := wirelessField("ap", name)
		if secretOptionName(name) && !f.PlainOption {
			t.Errorf("%s must stay readable", name)
		}
	}
}

// Moving an interface's address is checked against its unchanged DHCP pool.
func TestAddressMoveIsCheckedAgainstThePool(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"dhcp.lan":            "dhcp",
		"dhcp.lan.interface":  "lan",
		"dhcp.lan.start":      "100",
		"dhcp.lan.limit":      "150",
		"network.lan":         "interface",
		"network.lan.ipaddr":  "192.168.1.1",
		"network.lan.netmask": "255.255.255.0",
	}
	move := func(option, value string) []configBatchItem {
		return []configBatchItem{{Setting: "network.lan." + option, NewValue: value}}
	}
	if msg := dhcpPoolRangeGuard(cfg, move("ipaddr", "192.168.1.150")); msg == "" {
		t.Fatal("an address inside the DHCP pool was accepted")
	}
	if msg := dhcpPoolRangeGuard(cfg, move("ipaddr", "192.168.5.1")); msg != "" {
		t.Fatalf("a move to another subnet outside the pool was refused: %s", msg)
	}
	if msg := dhcpPoolRangeGuard(cfg, move("netmask", "255.255.255.128")); msg == "" {
		t.Fatal("a mask that cuts the pool out of the subnet was accepted")
	}
	// A pool that is switched off hands out nothing, so it does not block the move.
	cfg["dhcp.lan.ignore"] = "1"
	if msg := dhcpPoolRangeGuard(cfg, move("ipaddr", "192.168.1.150")); msg != "" {
		t.Fatalf("a switched-off pool blocked the move: %s", msg)
	}
}

func TestRouterMoveNeedsItsOwnAcknowledgement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		role     string
		dhcpHost bool
		move     bool
		want     bool
	}{
		{"router", false, true, true},
		{"access_point", true, true, true},
		{"access_point", false, true, false},
		{"router", true, false, false},
	} {
		if got := routerMoveNeedsAck(tc.role, tc.dhcpHost, tc.move); got != tc.want {
			t.Errorf("routerMoveNeedsAck(%s, %v, %v) = %v", tc.role, tc.dhcpHost, tc.move, got)
		}
	}
	if !strings.Contains(routerMoveMessage, "loses internet") {
		t.Fatal("the refusal must say what happens in plain words")
	}
}

// A claimed batch keeps running when the request that started it is gone.
func TestApplyOutlivesTheRequest(t *testing.T) {
	t.Parallel()
	type k struct{}
	parent, cancel := context.WithCancel(context.WithValue(context.Background(), k{}, "kept"))
	ctx, stop := detachedApplyContext(parent)
	defer stop()
	cancel()
	if ctx.Err() != nil {
		t.Fatal("the apply context ended with the request")
	}
	if ctx.Value(k{}) != "kept" {
		t.Fatal("the apply context lost the request's values")
	}
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > configBatchApplyTimeout {
		t.Fatal("the apply context must keep its own time limit")
	}
}

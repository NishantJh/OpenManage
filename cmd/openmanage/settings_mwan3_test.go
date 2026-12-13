package main

import (
	"strings"
	"testing"

	"github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"
)

func TestMwan3SectionGuard(t *testing.T) {
	cases := []struct {
		typ, section string
		vals         map[string]string
		refuse       bool
	}{
		{"interface", "wan", nil, false},
		{"interface", "wan2", nil, false},
		{"interface", "lan", nil, true},
		{"interface", "Loopback", nil, true},
		{"member", "om_wan_m1_w1", map[string]string{"interface": "wan"}, false},
		{"member", "m", map[string]string{"interface": "lan"}, true},
	}
	for _, c := range cases {
		msg := mwan3SectionGuard(c.typ, c.section, c.vals)
		if (msg != "") != c.refuse {
			t.Errorf("%s %s: got %q, refuse=%v", c.typ, c.section, msg, c.refuse)
		}
	}
	items := []configBatchItem{{Op: "add_section", Config: "mwan3", SectionType: "interface", Section: "lan", Values: map[string]string{"track_ip": "1.1.1.1"}}}
	if msg := sectionGuardMessage("192.168.2.1", items); !strings.Contains(msg, "local network") {
		t.Fatalf("guard did not run for mwan3: %q", msg)
	}
}

func TestMwan3CatalogValidation(t *testing.T) {
	sec, ok := settingscatalog.LookupSection("mwan3", "interface")
	if !ok {
		t.Fatal("mwan3 interface section missing")
	}
	good := map[string]string{"enabled": "1", "family": "ipv4", "track_ip": "1.1.1.1 9.9.9.9 8.8.8.8", "reliability": "2"}
	if msg := settingscatalog.ValidateSectionValues(sec, good); msg != "" {
		t.Fatalf("good values refused: %s", msg)
	}
	bad := map[string]string{"track_ip": "not-an-ip"}
	if msg := settingscatalog.ValidateSectionValues(sec, bad); msg == "" {
		t.Fatal("bad test address accepted")
	}
	pol, _ := settingscatalog.LookupSection("mwan3", "policy")
	if msg := settingscatalog.ValidateSectionValues(pol, map[string]string{"use_member": "om_wan_m1_w1 om_wan2_m2_w1", "last_resort": "unreachable"}); msg != "" {
		t.Fatalf("policy refused: %s", msg)
	}
	if !sectionTypeAllowed("mwan3", "rule") {
		t.Fatal("mwan3 rule not allowed as a section op")
	}
	if _, ok := settingsPackageInstalls["mwan3"]; !ok {
		t.Fatal("mwan3 install entry missing")
	}
}

// A named new network (wan2) added in the same batch as the zone edit that lists it is a known
// network, and a stale name the zone already listed is not judged again.
func TestFirewallZoneGuardNamedNewNetwork(t *testing.T) {
	cfg := impactFixture("router")
	cfg["firewall.zw.network"] = "wan wan6" // wan6 has no network section: stale before the change
	add := configBatchItem{Op: "add_section", Config: "network", Section: "wan2", SectionType: "interface", Values: map[string]string{"proto": "dhcp", "device": "eth1"}}
	zone := edit("firewall", "zw", "zone", "network", "wan wan6 wan2")
	if got := managementImpact(cfg, []configBatchItem{add, zone}, "192.168.2.1", nil).Refuse; got != "" {
		t.Fatalf("named new network refused: %q", got)
	}
	if got := managementImpact(cfg, []configBatchItem{zone}, "192.168.2.1", nil).Refuse; !strings.Contains(got, "wan2") {
		t.Fatalf("a network that does not exist must still be refused: %q", got)
	}
}

// Undoing an edit of a list option (a zone's networks, read back one per line) must give the
// validators words, not newlines.
func TestInvertSectionEditJoinsListOldValues(t *testing.T) {
	it := configBatchItem{
		Op: "edit_section", Config: "firewall", Section: "cfg0a1b2c", SectionType: "zone",
		Values:    map[string]string{"network": "wan wan6 wan2"},
		OldValues: map[string]string{"network": "wan\nwan6"},
	}
	inv, err := invertSectionBatchItem(it)
	if err != nil {
		t.Fatal(err)
	}
	if got := inv.Values["network"]; got != "wan wan6" {
		t.Fatalf("old list not joined by spaces: %q", got)
	}
	if msg := settingscatalog.ValidateSectionOptionValues(mustSection(t, "firewall", "zone"), inv.Values); msg != "" {
		t.Fatalf("validator refused the undo values: %s", msg)
	}
}

func mustSection(t *testing.T, pkg, typ string) settingscatalog.CatalogSection {
	t.Helper()
	sec, ok := settingscatalog.LookupSection(pkg, typ)
	if !ok {
		t.Fatalf("no catalog section %s/%s", pkg, typ)
	}
	return sec
}

func TestMwan3SectionGuardWithConfig(t *testing.T) {
	cfg := impactFixture("router")
	cfg["network.office"] = "interface"
	cfg["network.office.proto"] = "static"
	cfg["network.office.device"] = "eth2"
	cfg["firewall.zoffice"] = "zone"
	cfg["firewall.zoffice.name"] = "office"
	cfg["firewall.zoffice.network"] = "office"
	cfg["network.homebr"] = "interface"
	cfg["network.homebr.proto"] = "static"
	cfg["network.homebr.device"] = "br-lan"
	cfg["network.wan2"] = "interface"
	cfg["network.wan2.proto"] = "dhcp"
	cfg["network.wan2.device"] = "lan3"
	cfg["firewall.zw.network"] = "wan wan2"

	if msg := mwan3SectionGuardWithConfig(cfg, "interface", "office", nil); !strings.Contains(msg, "local network") {
		t.Fatalf("custom LAN zone network was not refused: %q", msg)
	}
	if msg := mwan3SectionGuardWithConfig(cfg, "interface", "homebr", nil); !strings.Contains(msg, "local network") {
		t.Fatalf("br-lan interface was not refused: %q", msg)
	}
	if msg := mwan3SectionGuardWithConfig(cfg, "interface", "wan2", nil); msg != "" {
		t.Fatalf("WAN zone interface wan2 should be allowed: %q", msg)
	}
	items := []configBatchItem{{Op: "add_section", Config: "mwan3", SectionType: "interface", Section: "office", Values: map[string]string{"track_ip": "1.1.1.1"}}}
	if got := managementImpact(cfg, items, "192.168.2.1", nil).Refuse; !strings.Contains(got, "local network") {
		t.Fatalf("managementImpact did not refuse custom LAN mwan3 interface: %q", got)
	}
}

func TestManagementImpactDualWanNotManagement(t *testing.T) {
	cfg := impactFixture("router")
	cfg["network.wan.proto"] = "static"
	cfg["network.wan.ipaddr"] = "192.168.1.214/24"
	cfg["network.wan2"] = "interface"
	cfg["network.wan2.proto"] = "dhcp"
	cfg["network.wan2.device"] = "lan3"

	// Managed over WAN (192.168.1.214): setting metric on wan and adding wan2 to the wan zone
	// do not change the management address or remove wan from its zone.
	items := []configBatchItem{
		edit("network", "wan", "interface", "metric", "10"),
		edit("firewall", "zw", "zone", "network", "wan wan2"),
	}
	res := managementImpact(cfg, items, "192.168.1.214", nil)
	if res.Refuse != "" {
		t.Fatalf("unexpected refusal: %q", res.Refuse)
	}
	if res.Management {
		t.Fatalf("benign metric/zone-append must not flag Management: %+v", res)
	}
}

func TestMwan3SectionOpLabel(t *testing.T) {
	if got := sectionOpLabel("Add", "mwan3", "interface", "wan2"); got != "Add internet connection (wan2)" {
		t.Fatalf("got %q", got)
	}
	if got := sectionOpLabel("Edit", "mwan3", "member", "om_wan_m1_w1"); got != "Edit line entry (om_wan_m1_w1)" {
		t.Fatalf("got %q", got)
	}
	if got := sectionOpLabel("Delete", "mwan3", "policy", "wan_only"); got != "Delete way to use the lines (wan_only)" {
		t.Fatalf("got %q", got)
	}
	if got := sectionOpLabel("Reorder", "mwan3", "rule", ""); got != "Reorder rules" {
		t.Fatalf("got %q", got)
	}
}

func TestParseMwan3Status(t *testing.T) {
	raw := `{"interfaces":{"wan2":{"status":"offline","enabled":true,"running":true,"up":false,"tracking":"active","online":0,"offline":45,"uptime":0},"wan":{"status":"online","enabled":true,"running":true,"up":true,"tracking":"active","online":120,"offline":0,"uptime":3600}}}`
	got := parseMwan3Status(raw)
	if len(got) != 2 {
		t.Fatalf("want 2 interfaces, got %d", len(got))
	}
	if got[0].Name != "wan" || got[0].Status != "online" || !got[0].Up || got[0].OnlineSec != 120 {
		t.Fatalf("unexpected wan status: %+v", got[0])
	}
	if got[1].Name != "wan2" || got[1].Status != "offline" || got[1].Up || got[1].OfflineSec != 45 {
		t.Fatalf("unexpected wan2 status: %+v", got[1])
	}
	if len(parseMwan3Status("")) != 0 || len(parseMwan3Status("not json")) != 0 {
		t.Fatal("invalid output should return empty slice")
	}
}

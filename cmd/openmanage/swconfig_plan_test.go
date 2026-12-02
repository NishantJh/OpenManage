package main

import (
	"net"
	"os"
	"strings"
	"testing"

	"github.com/NishantJh/OpenManage/cmd/openmanage/vlanplan"
)

func swconfigSubnet(t *testing.T, cidr string) *net.IPNet {
	t.Helper()
	_, n, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func swconfigFixture(t *testing.T, name string) vlanPlanInput {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := parseUCIExport(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return vlanPlanInput{ID: "dev1", Name: "Router", Role: "router", Reachable: true,
		Cfg: cfg, Net: parseNetworkConfig(cfg), Firewall: vlanplan.ParseFirewallConfig(cfg)}
}

func swconfigChange(changes []configChange, path string) (configChange, bool) {
	for _, c := range changes {
		if c.Path == path {
			return c, true
		}
	}
	return configChange{}, false
}

func TestSwconfigGenericAth79GoldenPlan(t *testing.T) {
	t.Parallel()
	input := swconfigFixture(t, "swconfig-generic-ath79.txt")
	if !input.Net.Swconfig || input.Net.Bridge != "br-lan" {
		t.Fatalf("fixture not read as swconfig: %+v", input.Net)
	}
	subnet := swconfigSubnet(t, "192.168.20.0/24")
	findings := []vlanPlanFinding{}
	d, ok := vlanplan.PlanSwconfigVLAN(&input, vlanplan.Preset{Key: "guest", Internet: true, Isolation: true},
		"guest", 20, subnet, vlanplan.SwconfigOptions{Chip: "qca8337",
			SwitchName: "switch0", CPUPort: "6", CPUDevice: "eth0", TrunkPorts: []string{"1"},
		}, vlanplan.FirewallOptions{Gateway: "192.168.20.1"}, &findings)
	if !ok || d.Status != "ready" {
		t.Fatalf("plan blocked: %s", d.Reason)
	}
	if c, ok := swconfigChange(d.Changes, "network.vlan20"); !ok || c.New != "switch_vlan" {
		t.Fatalf("no switch_vlan section: %+v", d.Changes)
	}
	if c, ok := swconfigChange(d.Changes, "network.vlan20.ports"); !ok || c.New != "1t 6t" {
		t.Fatalf("ports = %+v, want 1t 6t", c)
	}
	if c, ok := swconfigChange(d.Changes, "network.vlan20.vlan"); !ok || c.New != "0" {
		t.Fatalf("table index = %+v, want the free index 0", c)
	}
	if c, ok := swconfigChange(d.Changes, "network.vlan20.vid"); !ok || c.New != "20" {
		t.Fatalf("vid = %+v, want 20", c)
	}
	if c, ok := swconfigChange(d.Changes, "network.vlan20.device"); !ok || c.New != "switch0" {
		t.Fatalf("device = %+v", c)
	}
	if c, ok := swconfigChange(d.Changes, "network.guest.device"); !ok || c.New != "eth0.20" {
		t.Fatalf("interface device = %+v", c)
	}
	if c, ok := swconfigChange(d.Changes, "network.guest.ipaddr"); !ok || c.New != "192.168.20.1" {
		t.Fatalf("interface address = %+v", c)
	}
	if _, ok := swconfigChange(d.Changes, "dhcp.guest"); !ok {
		t.Fatal("no DHCP pool")
	}
	if _, ok := swconfigChange(d.Changes, "firewall.guest"); !ok {
		t.Fatal("no firewall zone")
	}
	// VLAN 1 is never touched.
	for _, c := range d.Changes {
		if strings.HasPrefix(c.Path, "network.vlan1") {
			t.Fatalf("VLAN 1 changed: %+v", c)
		}
	}
}

func TestSwconfigMT7620GoldenPlan(t *testing.T) {
	t.Parallel()
	input := swconfigFixture(t, "swconfig-mt7620.txt")
	subnet := swconfigSubnet(t, "192.168.30.0/24")
	findings := []vlanPlanFinding{}
	d, ok := vlanplan.PlanSwconfigVLAN(&input, vlanplan.Preset{Key: "iot", Internet: true, LANReach: true, LANReaches: true},
		"iot", 30, subnet, vlanplan.SwconfigOptions{Chip: "mt7620",
			SwitchName: "switch0", CPUPort: "6", CPUDevice: "eth0", TrunkPorts: []string{"2", "3"},
		}, vlanplan.FirewallOptions{Gateway: "192.168.30.1"}, &findings)
	if !ok || d.Status != "ready" {
		t.Fatalf("plan blocked: %s", d.Reason)
	}
	if c, ok := swconfigChange(d.Changes, "network.vlan30.ports"); !ok || c.New != "2t 3t 6t" {
		t.Fatalf("ports = %+v, want 2t 3t 6t", c)
	}
	if c, ok := swconfigChange(d.Changes, "network.vlan30.vid"); !ok || c.New != "30" {
		t.Fatalf("vid = %+v, want 30", c)
	}
	if c, ok := swconfigChange(d.Changes, "network.iot.device"); !ok || c.New != "eth0.30" {
		t.Fatalf("interface device = %+v", c)
	}
}

func TestSwconfigAPPlan(t *testing.T) {
	t.Parallel()
	input := swconfigFixture(t, "swconfig-generic-ath79.txt")
	input.Role = "access_point"
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanAPSwconfigVLAN(&input, "guest", 20, vlanplan.SwconfigOptions{Chip: "qca8337",
		SwitchName: "switch0", CPUPort: "6", CPUDevice: "eth0", TrunkPorts: []string{"1"},
	}, &findings)
	if d.Status != "ready" {
		t.Fatalf("AP plan blocked: %s", d.Reason)
	}
	if c, ok := swconfigChange(d.Changes, "network.vlan20.ports"); !ok || c.New != "1t 6t" {
		t.Fatalf("ports = %+v", c)
	}
	if c, ok := swconfigChange(d.Changes, "network.guest.proto"); !ok || c.New != "none" {
		t.Fatalf("AP interface proto = %+v", c)
	}
	if c, ok := swconfigChange(d.Changes, "network.guest.device"); !ok || c.New != "br-guest" {
		t.Fatalf("AP interface device = %+v", c)
	}
	if c, ok := swconfigChange(d.Changes, "network.dev_guest"); !ok || c.New != "device" {
		t.Fatalf("AP bridge device = %+v", c)
	}
	if c, ok := swconfigChange(d.Changes, "network.dev_guest.ports"); !ok || c.New != "eth0.20" {
		t.Fatalf("AP bridge ports = %+v", c)
	}
}

func TestSwconfigRefusals(t *testing.T) {
	t.Parallel()
	input := swconfigFixture(t, "swconfig-generic-ath79.txt")
	subnet := swconfigSubnet(t, "192.168.20.0/24")
	cases := []struct {
		name string
		opts vlanplan.SwconfigOptions
		want string
	}{
		{"no switch name", vlanplan.SwconfigOptions{Chip: "qca8337", CPUPort: "6", CPUDevice: "eth0"}, "switch name"},
		{"bad cpu port", vlanplan.SwconfigOptions{Chip: "qca8337", SwitchName: "switch0", CPUPort: "x", CPUDevice: "eth0"}, "CPU port"},
		{"no cpu device", vlanplan.SwconfigOptions{Chip: "qca8337", SwitchName: "switch0", CPUPort: "6"}, "network device"},
		{"unknown switch", vlanplan.SwconfigOptions{Chip: "qca8337", SwitchName: "switch9", CPUPort: "6", CPUDevice: "eth0"}, "not found"},
		{"cpu as trunk", vlanplan.SwconfigOptions{Chip: "qca8337", SwitchName: "switch0", CPUPort: "6", CPUDevice: "eth0", TrunkPorts: []string{"6"}}, "CPU port"},
		{"no chip", vlanplan.SwconfigOptions{SwitchName: "switch0", CPUPort: "6", CPUDevice: "eth0"}, "chip could not be read"},
		{"unknown chip", vlanplan.SwconfigOptions{Chip: "foo", SwitchName: "switch0", CPUPort: "6", CPUDevice: "eth0"}, "not supported"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			findings := []vlanPlanFinding{}
			d, ok := vlanplan.PlanSwconfigVLAN(&input, vlanplan.Preset{Key: "guest", Internet: true},
				"guest", 20, subnet, c.opts, vlanplan.FirewallOptions{Gateway: "192.168.20.1"}, &findings)
			if ok || d.Status != "blocked" || !strings.Contains(d.Reason, c.want) {
				t.Fatalf("status=%q reason=%q, want blocked with %q", d.Status, d.Reason, c.want)
			}
		})
	}
	// An existing VLAN and a disabled switch are refused.
	existing := swconfigFixture(t, "swconfig-generic-ath79.txt")
	findings := []vlanPlanFinding{}
	d, ok := vlanplan.PlanSwconfigVLAN(&existing, vlanplan.Preset{Key: "guest", Internet: true},
		"guest", 1, subnet, vlanplan.SwconfigOptions{Chip: "qca8337", SwitchName: "switch0", CPUPort: "6", CPUDevice: "eth0"},
		vlanplan.FirewallOptions{Gateway: "192.168.20.1"}, &findings)
	if ok || !strings.Contains(d.Reason, "already exists") {
		t.Fatalf("existing VLAN: %q", d.Reason)
	}
	disabled := swconfigFixture(t, "swconfig-generic-ath79.txt")
	disabled.Cfg["network.@switch[0].enable_vlan"] = "0"
	findings = []vlanPlanFinding{}
	d, ok = vlanplan.PlanSwconfigVLAN(&disabled, vlanplan.Preset{Key: "guest", Internet: true},
		"guest", 20, subnet, vlanplan.SwconfigOptions{Chip: "qca8337", SwitchName: "switch0", CPUPort: "6", CPUDevice: "eth0"},
		vlanplan.FirewallOptions{Gateway: "192.168.20.1"}, &findings)
	if ok || !strings.Contains(d.Reason, "VLAN support is off") {
		t.Fatalf("disabled switch: %q", d.Reason)
	}
	// An AP with no uplink port is refused.
	ap := swconfigFixture(t, "swconfig-generic-ath79.txt")
	ap.Role = "access_point"
	findings = []vlanPlanFinding{}
	d = vlanplan.PlanAPSwconfigVLAN(&ap, "guest", 20, vlanplan.SwconfigOptions{Chip: "qca8337", SwitchName: "switch0", CPUPort: "6", CPUDevice: "eth0"}, &findings)
	if d.Status != "blocked" || !strings.Contains(d.Reason, "uplink") {
		t.Fatalf("AP without uplink: %q", d.Reason)
	}
}

func TestSwconfigGateKeepsTopologyUnsupported(t *testing.T) {
	t.Parallel()
	if swconfigUnlocked {
		t.Skip("gate is unlocked; the topology may report ready")
	}
	input := vlanDeviceInput{ID: "d", Name: "Old", Reachable: true, Cfg: networkConfigInfo{Swconfig: true, Bridge: "br-lan"}}
	d := buildVLANTopologyDevice(input)
	if d.Status != "unsupported" || d.Reason != vlanReasonSw {
		t.Fatalf("status=%q reason=%q", d.Status, d.Reason)
	}
}

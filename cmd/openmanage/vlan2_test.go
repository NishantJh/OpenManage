package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/NishantJh/OpenManage/cmd/openmanage/vlanplan"
)

// fakeUCI answers the typed UCI operations the VLAN apply engine stages, with the same
// section/option shape an OpenWrt device returns. It is enough to prove an apply and its
// undo read back exactly.
type fakeUCI struct {
	mu  sync.Mutex
	cfg uciConfig
}

func (f *fakeUCI) handle(cmd string, stdin []byte) (string, uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch cmd {
	case opUCIAdd.command:
		var p struct {
			Config string
			Type   string
			Name   string
			Values map[string]any
		}
		_ = json.Unmarshal(stdin, &p)
		base := p.Config + "." + p.Name
		f.cfg[base] = p.Type
		for k, v := range p.Values {
			f.cfg[base+"."+k] = fakeUCIValue(v)
		}
		return `{"section":"` + p.Name + `"}`, 0
	case opUCISet.command:
		var p struct {
			Config  string
			Section string
			Values  map[string]any
		}
		_ = json.Unmarshal(stdin, &p)
		for k, v := range p.Values {
			f.cfg[p.Config+"."+p.Section+"."+k] = fakeUCIValue(v)
		}
		return "{}", 0
	case opUCIDelete.command:
		var p struct {
			Config  string
			Section string
			Option  string
		}
		_ = json.Unmarshal(stdin, &p)
		base := p.Config + "." + p.Section
		if p.Option != "" {
			delete(f.cfg, base+"."+p.Option)
			return "{}", 0
		}
		for path := range f.cfg {
			if path == base || strings.HasPrefix(path, base+".") {
				delete(f.cfg, path)
			}
		}
		return "{}", 0
	case opSessionCreate.command:
		return `{"ubus_rpc_session":"s1"}`, 0
	case opSessionGrant.command, opSessionDestroy.command:
		return "{}", 0
	}
	return "", 127
}

func fakeUCIValue(v any) string {
	switch t := v.(type) {
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			parts = append(parts, fmt.Sprint(item))
		}
		return strings.Join(parts, "\n")
	case []string:
		return strings.Join(t, "\n")
	default:
		return fmt.Sprint(v)
	}
}

func vlan2TestConfig() uciConfig {
	return uciConfig{
		"network.lan": "interface", "network.lan.proto": "static",
		"network.lan.ipaddr": "192.168.1.2", "network.lan.netmask": "255.255.255.0",
		"network.lan.device": "br-lan",
		"network.brlan":      "device", "network.brlan.type": "bridge",
		"network.brlan.name": "br-lan", "network.brlan.ports": "lan1\nlan2",
		"network.iot": "interface", "network.iot.proto": "static", "network.iot.device": "br-lan.30",
		"firewall.@defaults[0]": "defaults",
		"firewall.lan":          "zone", "firewall.lan.name": "lan", "firewall.lan.network": "lan",
		"firewall.iot": "zone", "firewall.iot.name": "iot", "firewall.iot.network": "iot",
		"dhcp.@dnsmasq[0]": "dnsmasq",
		"wireless.radio0":  "wifi-device", "wireless.radio0.band": "2g",
		"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g",
	}
}

func vlan2TestInput(cfg uciConfig) vlanPlanInput {
	return vlanPlanInput{ID: "dev1", Name: "AP1", Role: "access_point", Reachable: true,
		Cfg: cfg, Net: parseNetworkConfig(cfg), Firewall: vlanplan.ParseFirewallConfig(cfg)}
}

func TestVLAN2MDNSPlanAddsReflectorAndRule(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	input := vlan2TestInput(cfg)
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanMDNSReflector(&input, "iot", &findings)
	if d.Status != "ready" {
		t.Fatalf("status = %q (%s)", d.Status, d.Reason)
	}
	changes := map[string]configChange{}
	for _, c := range d.Changes {
		changes[c.Path] = c
	}
	if _, ok := changes["firewall.iot_mdns"]; !ok {
		t.Fatalf("no mDNS firewall rule: %+v", d.Changes)
	}
	for path := range changes {
		if strings.HasPrefix(path, "avahi-daemon") {
			t.Fatalf("the plan must not write a UCI avahi-daemon config: %s", path)
		}
	}
	if lan, dev := vlanplan.MDNSInterfaces(cfg, "iot"); lan != "br-lan" || dev != "br-lan.30" {
		t.Fatalf("interfaces = %q, %q", lan, dev)
	}
}

func TestVLAN2MDNSPlanRefusesMissingNetwork(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	input := vlan2TestInput(cfg)
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanMDNSReflector(&input, "missing", &findings)
	if d.Status != "blocked" || !strings.Contains(d.Reason, "does not exist") {
		t.Fatalf("status = %q reason = %q", d.Status, d.Reason)
	}
}

func TestVLAN2APGuestPlanBuildsZoneAndSSIDs(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	input := vlan2TestInput(cfg)
	subnet, msg := vlanplan.ParseSubnet("192.168.99.0/24")
	if msg != "" {
		t.Fatal(msg)
	}
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanAPGuestZone(&input, vlanplan.APGuestOptions{
		Name: "guest", Subnet: subnet, SSID: "Guests", Encryption: "sae-mixed", WirelessBackhaul: true,
	}, &findings)
	if d.Status != "ready" {
		t.Fatalf("status = %q (%s)", d.Status, d.Reason)
	}
	changes := map[string]configChange{}
	for _, c := range d.Changes {
		changes[c.Path] = c
	}
	for _, path := range []string{
		"network.dev_guest", "network.guest", "dhcp.guest", "firewall.guest",
		"firewall.fwd_guest_lan", "firewall.guest_block_lan", "firewall.guest_block_10",
		"firewall.guest_block_172", "firewall.guest_block_192", "firewall.guest_dhcp",
		"firewall.guest_dns", "firewall.guest_ntp", "firewall.lan.masq",
		"wireless.om_guest_guest_radio0", "wireless.om_guest_guest_radio1",
	} {
		if _, ok := changes[path]; !ok {
			t.Errorf("missing change %s", path)
		}
	}
	if got := changes["firewall.guest_block_lan.target"].New; got != "REJECT" {
		t.Errorf("guest_block_lan target = %q, want REJECT", got)
	}
	if got := changes["firewall.lan.masq"].New; got != "1" {
		t.Errorf("lan masq = %q, want 1", got)
	}
	if got := changes["network.guest.ipaddr"].New; got != "192.168.99.1" {
		t.Errorf("guest gateway = %q", got)
	}
	keys := 0
	for _, c := range d.Changes {
		if c.Redacted {
			keys++
			if !strings.HasSuffix(c.Path, ".key") {
				t.Errorf("redacted change is not a key: %s", c.Path)
			}
		}
	}
	if keys != 2 {
		t.Errorf("redacted key changes = %d, want 2", keys)
	}
}

func TestVLAN2APGuestPlanRefusesWiredUplink(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	input := vlan2TestInput(cfg)
	subnet, _ := vlanplan.ParseSubnet("192.168.99.0/24")
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanAPGuestZone(&input, vlanplan.APGuestOptions{
		Name: "guest", Subnet: subnet, SSID: "Guests", WirelessBackhaul: false,
	}, &findings)
	if d.Status != "blocked" || !strings.Contains(d.Reason, "wired uplink") {
		t.Fatalf("status = %q reason = %q", d.Status, d.Reason)
	}
}

func TestVLAN2APGuestPlanRefusesSubnetOverlap(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	input := vlan2TestInput(cfg)
	subnet, _ := vlanplan.ParseSubnet("192.168.1.0/24")
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanAPGuestZone(&input, vlanplan.APGuestOptions{
		Name: "guest", Subnet: subnet, SSID: "Guests", WirelessBackhaul: true,
	}, &findings)
	if d.Status != "blocked" || !strings.Contains(d.Reason, "overlaps") {
		t.Fatalf("status = %q reason = %q", d.Status, d.Reason)
	}
}

func TestVLAN2APGuestPlanRefusesNameAndSSIDClash(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	cfg["network.guest"] = "interface"
	input := vlan2TestInput(cfg)
	subnet, _ := vlanplan.ParseSubnet("192.168.99.0/24")
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanAPGuestZone(&input, vlanplan.APGuestOptions{
		Name: "guest", Subnet: subnet, SSID: "Guests", WirelessBackhaul: true,
	}, &findings)
	if d.Status != "blocked" || !strings.Contains(d.Reason, "already used") {
		t.Fatalf("name clash: status = %q reason = %q", d.Status, d.Reason)
	}
	cfg = vlan2TestConfig()
	cfg["wireless.w0"] = "wifi-iface"
	cfg["wireless.w0.ssid"] = "Guests"
	input = vlan2TestInput(cfg)
	findings = []vlanPlanFinding{}
	d = vlanplan.PlanAPGuestZone(&input, vlanplan.APGuestOptions{
		Name: "guest", Subnet: subnet, SSID: "Guests", WirelessBackhaul: true,
	}, &findings)
	if d.Status != "blocked" || !strings.Contains(d.Reason, "already exists") {
		t.Fatalf("ssid clash: status = %q reason = %q", d.Status, d.Reason)
	}
}

// stageAndVerify runs the typed operations against the fake device and checks the read-back.
func stageAndVerify(t *testing.T, f *fakeUCI, ops []vlanApplyOp, secret string) {
	t.Helper()
	open := startFakeSSH(t, f.handle)
	sess, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if msg := stageVLANApply(sess, "s1", ops, secret); msg != "" {
		t.Fatalf("stage: %s", msg)
	}
	if !verifyVLANApply(f.cfg, ops, secret) {
		t.Fatalf("read-back did not match the operations")
	}
}

func TestVLAN2MDNSApplyAndUndoOverFakeRouter(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	input := vlan2TestInput(cfg)
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanMDNSReflector(&input, "iot", &findings)
	ops, undo, msg := buildVLANApplyOps(d.Changes)
	if msg != "" {
		t.Fatal(msg)
	}
	f := &fakeUCI{cfg: cloneUCI(cfg)}
	stageAndVerify(t, f, ops, "")
	if f.cfg["firewall.iot_mdns"] != "rule" {
		t.Fatalf("apply did not write the mDNS rule: %+v", f.cfg)
	}
	stageAndVerify(t, f, undo, "")
	if _, ok := f.cfg["firewall.iot_mdns"]; ok {
		t.Fatal("undo left the mDNS rule behind")
	}
}

func TestVLAN2APGuestApplyAndUndoOverFakeRouter(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	input := vlan2TestInput(cfg)
	subnet, _ := vlanplan.ParseSubnet("192.168.99.0/24")
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanAPGuestZone(&input, vlanplan.APGuestOptions{
		Name: "guest", Subnet: subnet, SSID: "Guests", Encryption: "sae-mixed", WirelessBackhaul: true,
	}, &findings)
	plain, secretChanges := splitVLAN2SecretChanges(d.Changes)
	ops, undo, msg := buildVLANApplyOps(plain)
	if msg != "" {
		t.Fatal(msg)
	}
	ops = append(ops, vlan2SecretOps(secretChanges)...)
	f := &fakeUCI{cfg: cloneUCI(cfg)}
	stageAndVerify(t, f, ops, "guest-pass-123")
	if f.cfg["wireless.om_guest_guest_radio0.key"] != "guest-pass-123" {
		t.Fatalf("apply did not write the sealed passphrase: %+v", f.cfg)
	}
	if f.cfg["firewall.lan.masq"] != "1" {
		t.Fatalf("apply did not turn on NAT: %+v", f.cfg)
	}
	stageAndVerify(t, f, undo, "")
	if _, ok := f.cfg["wireless.om_guest_guest_radio0"]; ok {
		t.Fatal("undo left the guest SSID behind")
	}
	if _, ok := f.cfg["network.guest"]; ok {
		t.Fatal("undo left the guest interface behind")
	}
}

func TestVLAN2RoutesAreDarkWhileLocked(t *testing.T) {
	t.Parallel()
	if vlan2Unlocked {
		t.Skip("gate is unlocked; the routes are expected")
	}
	var paths []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		paths = append(paths, pattern)
	})
	for _, p := range paths {
		if strings.Contains(p, "/vlan2/") {
			t.Fatalf("locked gate registered %s", p)
		}
	}
}

func TestVLAN2APGuestUsesRepeaterUplinkZone(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	cfg["network.wwan"] = "interface"
	cfg["network.wwan.proto"] = "dhcp"
	cfg["network.wwan.device"] = "phy0-sta0"
	cfg["firewall.wan"] = "zone"
	cfg["firewall.wan.name"] = "wan"
	cfg["firewall.wan.network"] = "wan wwan"
	input := vlan2TestInput(cfg)
	subnet, _ := vlanplan.ParseSubnet("192.168.99.0/24")
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanAPGuestZone(&input, vlanplan.APGuestOptions{
		Name: "guest", Subnet: subnet, SSID: "Guests", WirelessBackhaul: true,
	}, &findings)
	if d.Status != "ready" {
		t.Fatalf("status = %q (%s)", d.Status, d.Reason)
	}
	changes := map[string]configChange{}
	for _, c := range d.Changes {
		changes[c.Path] = c
	}
	if got := changes["firewall.wan.masq"].New; got != "1" {
		t.Fatalf("wan masq = %q, want 1", got)
	}
	if _, ok := changes["firewall.fwd_guest_wan"]; !ok {
		t.Fatal("no forwarding to the wan zone")
	}
	if got := changes["firewall.guest_block_lan.dest"].New; got != "wan" {
		t.Fatalf("block dest = %q, want wan", got)
	}
}

func TestVLAN2APGuestRefusesMissingServices(t *testing.T) {
	t.Parallel()
	subnet, _ := vlanplan.ParseSubnet("192.168.99.0/24")
	for _, tc := range []struct {
		name string
		del  string
		want string
	}{
		{"dnsmasq switched off", "dhcp.@dnsmasq[0].disabled=1", "switched off"},
		{"no firewall", "firewall.@defaults[0]", "firewall"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := vlan2TestConfig()
			if k, v, ok := strings.Cut(tc.del, "="); ok {
				cfg[k] = v
			} else {
				delete(cfg, tc.del)
			}
			input := vlan2TestInput(cfg)
			findings := []vlanPlanFinding{}
			d := vlanplan.PlanAPGuestZone(&input, vlanplan.APGuestOptions{
				Name: "guest", Subnet: subnet, SSID: "Guests", WirelessBackhaul: true,
			}, &findings)
			if d.Status != "blocked" || !strings.Contains(d.Reason, tc.want) {
				t.Fatalf("status=%q reason=%q, want blocked with %q", d.Status, d.Reason, tc.want)
			}
		})
	}
}

func TestVLAN2FinalStatusKeepsFailedUndoRetryable(t *testing.T) {
	t.Parallel()
	if got := vlan2FinalStatus(false, true); got != "applied" {
		t.Fatalf("apply ok = %q", got)
	}
	if got := vlan2FinalStatus(false, false); got != "failed" {
		t.Fatalf("apply failed = %q", got)
	}
	if got := vlan2FinalStatus(true, true); got != "undone" {
		t.Fatalf("undo ok = %q", got)
	}
	if got := vlan2FinalStatus(true, false); got != "applied" {
		t.Fatalf("failed undo = %q, want applied so it can be retried", got)
	}
}

func TestVLAN2APGuestPreviewRequiresReconnectAck(t *testing.T) {
	t.Parallel()
	a := &app{}
	rec := httptest.NewRecorder()
	a.previewVLAN2APGuest(rec, attentionTestRequest("POST", "/api/network/vlan2/ap-guest/preview", "", "admin",
		`{"ap_device_id":"11111111-1111-1111-1111-111111111111","name":"guest","ssid":"Guests"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestVLAN2APGuestAddsDnsmasqSectionWhenNone(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	delete(cfg, "dhcp.@dnsmasq[0]")
	cfg["dhcp.lan"] = "dhcp"
	cfg["dhcp.lan.ignore"] = "1"
	input := vlan2TestInput(cfg)
	subnet, _ := vlanplan.ParseSubnet("192.168.99.0/24")
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanAPGuestZone(&input, vlanplan.APGuestOptions{
		Name: "guest", Subnet: subnet, SSID: "Guests", Encryption: "sae-mixed", WirelessBackhaul: true,
	}, &findings)
	if d.Status != "ready" {
		t.Fatalf("status = %q (%s)", d.Status, d.Reason)
	}
	said := false
	for _, s := range d.Summary {
		if strings.Contains(s, "dnsmasq") {
			said = true
		}
	}
	if !said {
		t.Fatalf("summary does not mention the dnsmasq section: %v", d.Summary)
	}
	plain, secretChanges := splitVLAN2SecretChanges(d.Changes)
	ops, undo, msg := buildVLANApplyOps(plain)
	if msg != "" {
		t.Fatal(msg)
	}
	ops = append(ops, vlan2SecretOps(secretChanges)...)
	f := &fakeUCI{cfg: cloneUCI(cfg)}
	stageAndVerify(t, f, ops, "guest-pass-123")
	if f.cfg["dhcp.om_dnsmasq"] != "dnsmasq" {
		t.Fatalf("apply did not add the dnsmasq section: %+v", f.cfg)
	}
	stageAndVerify(t, f, undo, "")
	if _, ok := f.cfg["dhcp.om_dnsmasq"]; ok {
		t.Fatal("undo left the dnsmasq section behind")
	}
	if f.cfg["dhcp.lan.ignore"] != "1" {
		t.Fatal("undo changed the LAN DHCP setting")
	}
}

func TestVLAN2APGuestRefusesDnsmasqNotInstalled(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	delete(cfg, "dhcp.@dnsmasq[0]")
	input := vlan2TestInput(cfg)
	subnet, _ := vlanplan.ParseSubnet("192.168.99.0/24")
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanAPGuestZone(&input, vlanplan.APGuestOptions{
		Name: "guest", Subnet: subnet, SSID: "Guests", WirelessBackhaul: true, DnsmasqMissing: true,
	}, &findings)
	if d.Status != "blocked" || !strings.Contains(d.Reason, "not installed") {
		t.Fatalf("status=%q reason=%q", d.Status, d.Reason)
	}
}

func TestVLAN2MDNSPlanSkipsExistingRule(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	cfg["firewall.iot_mdns"] = "rule"
	cfg["firewall.iot_mdns.src"] = "iot"
	cfg["firewall.iot_mdns.proto"] = "udp"
	cfg["firewall.iot_mdns.dest_port"] = "5353"
	cfg["firewall.iot_mdns.target"] = "ACCEPT"
	input := vlan2TestInput(cfg)
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanMDNSReflector(&input, "iot", &findings)
	for _, c := range d.Changes {
		if strings.Contains(c.Path, "iot_mdns_2") {
			t.Fatalf("duplicate rule added: %s", c.Path)
		}
	}
	if len(d.Changes) != 0 {
		t.Fatalf("changes = %d, want 0 (rule already there)", len(d.Changes))
	}
}

func TestVLAN2APGuestDHCPLanUsesAddress(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	delete(cfg, "network.lan.ipaddr")
	delete(cfg, "network.lan.netmask")
	cfg["network.lan.proto"] = "dhcp"
	input := vlan2TestInput(cfg)
	subnet, _ := vlanplan.ParseSubnet("192.168.99.0/24")
	opts := vlanplan.APGuestOptions{Name: "guest", Subnet: subnet, SSID: "Guests", Encryption: "sae-mixed", WirelessBackhaul: true}
	findings := []vlanPlanFinding{}
	if d := vlanplan.PlanAPGuestZone(&input, opts, &findings); d.Status != "blocked" {
		t.Fatalf("no address must stay blocked, got %q", d.Status)
	}
	input.Address = "192.168.2.130"
	findings = []vlanPlanFinding{}
	d := vlanplan.PlanAPGuestZone(&input, opts, &findings)
	if d.Status != "ready" {
		t.Fatalf("status = %q (%s)", d.Status, d.Reason)
	}
}

func TestVLAN2APGuestUplinkPrefersWwan(t *testing.T) {
	t.Parallel()
	cfg := vlan2TestConfig()
	cfg["network.wan"] = "interface"
	cfg["network.wan.proto"] = "dhcp"
	cfg["network.wwan"] = "interface"
	cfg["network.wwan.proto"] = "dhcp"
	cfg["firewall.zwan"] = "zone"
	cfg["firewall.zwan.name"] = "wan"
	cfg["firewall.zwan.network"] = "wan wan6"
	cfg["firewall.zww"] = "zone"
	cfg["firewall.zww.name"] = "wwanz"
	cfg["firewall.zww.network"] = "wwan"
	input := vlan2TestInput(cfg)
	subnet, _ := vlanplan.ParseSubnet("192.168.99.0/24")
	findings := []vlanPlanFinding{}
	d := vlanplan.PlanAPGuestZone(&input, vlanplan.APGuestOptions{Name: "guest", Subnet: subnet, SSID: "G", Encryption: "sae-mixed", WirelessBackhaul: true}, &findings)
	if d.Status != "ready" {
		t.Fatalf("status = %q (%s)", d.Status, d.Reason)
	}
	masq := false
	for _, c := range d.Changes {
		if c.Path == "firewall.zww.masq" {
			masq = true
		}
		if c.Path == "firewall.zwan.masq" {
			t.Fatalf("NAT goes on the unused wan zone, not the wwan zone")
		}
	}
	if !masq {
		t.Fatalf("no NAT on the wwan zone")
	}
}

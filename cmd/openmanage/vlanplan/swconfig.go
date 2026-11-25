package vlanplan

import (
	"fmt"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
)

// V8 swconfig planner (docs/vlans.md). Pure: no database, no SSH. A swconfig device
// keeps its VLANs in `config switch_vlan` sections with numeric ports; the CPU port is
// tagged so the router can route the VLAN. The plan is additive: VLAN 1 is never
// changed, and a new section is only added. The caller turns the changes into typed
// operations and runs the normal Section 3 workflow. Built dark: no lab device yet.

var (
	swconfigNamePattern   = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,32}$`)
	swconfigPortPattern   = regexp.MustCompile(`^[0-9]{1,3}$`)
	swconfigDevicePattern = regexp.MustCompile(`^[A-Za-z0-9_.@-]{1,32}$`)
)

// SwconfigOptions names the switch, the chip and the ports the plan may touch. Ports are
// the numeric switch ports from `uci export network`, not Linux interface names. Chip is
// the switch chip from the stored board facts; an unknown or unsupported chip is refused.
type SwconfigOptions struct {
	SwitchName string
	Chip       string
	CPUPort    string
	CPUDevice  string
	TrunkPorts []string
}

// swconfigSupportedChips are the switch families the planner knows how to address. The
// list is deliberately small: a chip that is not here is refused with a plain reason
// rather than guessed.
var swconfigSupportedChips = map[string]bool{
	"mt7620": true, "mt7621": true, "qca8337": true, "ar8216": true,
	"ar8236": true, "ar8316": true, "b53": true, "rt305x": true,
}

func swconfigChipCheck(chip string) string {
	chip = strings.ToLower(strings.TrimSpace(chip))
	if chip == "" {
		return "The switch chip could not be read, so VLANs are not supported on this device."
	}
	if !swconfigSupportedChips[chip] {
		return fmt.Sprintf("The switch chip %q is not supported for VLANs.", chip)
	}
	return ""
}

// swconfigFreeIndex returns the smallest free switch_vlan table index (0-15) for the
// switch. On rt305x/mt7620 the `vlan` option is a table index, not the VLAN id; the id
// goes in `vid`.
func swconfigFreeIndex(cfg Config, switchName string) (int, bool) {
	used := map[int]bool{}
	for _, sec := range ucicfg.Sections(cfg, "network", "switch_vlan") {
		if ucicfg.CleanValue(cfg["network."+sec+".device"]) != switchName {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimSpace(cfg["network."+sec+".vlan"])); err == nil {
			used[n] = true
		}
	}
	for i := 0; i < 16; i++ {
		if !used[i] {
			return i, true
		}
	}
	return 0, false
}

func validSwconfigPort(port string) bool {
	if !swconfigPortPattern.MatchString(port) {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= 0 && n <= 255
}

// swconfigSwitchSection finds the `config switch` section with this name.
func swconfigSwitchSection(cfg Config, name string) string {
	for _, sec := range ucicfg.Sections(cfg, "network", "switch") {
		if ucicfg.CleanValue(cfg["network."+sec+".name"]) == name {
			return sec
		}
	}
	return ""
}

func swconfigHasVLAN(cfg Config, switchName string, id int) bool {
	for _, sec := range ucicfg.Sections(cfg, "network", "switch_vlan") {
		if ucicfg.CleanValue(cfg["network."+sec+".device"]) != switchName {
			continue
		}
		if vid := strings.TrimSpace(cfg["network."+sec+".vid"]); vid != "" {
			if vid == strconv.Itoa(id) {
				return true
			}
			continue
		}
		if strings.TrimSpace(cfg["network."+sec+".vlan"]) == strconv.Itoa(id) {
			return true
		}
	}
	return false
}

// swconfigPortsToken builds the `ports` value: the CPU port tagged, then every trunk
// port tagged, in numeric order.
func swconfigPortsToken(cpu string, trunks []string) string {
	seen := map[string]bool{cpu: true}
	ports := []string{cpu}
	for _, p := range trunks {
		if !seen[p] {
			seen[p] = true
			ports = append(ports, p)
		}
	}
	sort.SliceStable(ports, func(i, j int) bool {
		a, _ := strconv.Atoi(ports[i])
		b, _ := strconv.Atoi(ports[j])
		return a < b
	})
	tokens := make([]string, 0, len(ports))
	for _, p := range ports {
		tokens = append(tokens, p+"t")
	}
	return strings.Join(tokens, " ")
}

func swconfigValidate(router *Input, opts SwconfigOptions, findings *[]Finding) string {
	if msg := swconfigChipCheck(opts.Chip); msg != "" {
		return msg
	}
	if !swconfigNamePattern.MatchString(opts.SwitchName) {
		return "The switch name could not be read from the device."
	}
	if !validSwconfigPort(opts.CPUPort) {
		return "The switch's CPU port could not be read from the device."
	}
	if !swconfigDevicePattern.MatchString(opts.CPUDevice) {
		return "The CPU port's network device could not be read from the device."
	}
	if swconfigSwitchSection(router.Cfg, opts.SwitchName) == "" {
		return fmt.Sprintf("The switch %q was not found in the network configuration.", opts.SwitchName)
	}
	for _, p := range opts.TrunkPorts {
		if !validSwconfigPort(p) {
			return "A trunk port could not be read from the device."
		}
		if p == opts.CPUPort {
			return "The CPU port cannot also be a trunk port."
		}
	}
	return ""
}

// PlanSwconfigVLAN adds a new VLAN to a swconfig router: a `switch_vlan` section with
// the CPU port tagged, the interface on the CPU port's VLAN device, a DHCP pool and the
// preset firewall rows. VLAN 1 and every existing section are left alone.
func PlanSwconfigVLAN(router *Input, p Preset, name string, id int, subnet *net.IPNet, opts SwconfigOptions, fw FirewallOptions, findings *[]Finding) (Device, bool) {
	d := Device{DeviceID: router.ID, DeviceName: router.Name, Role: "router", Status: "ready", Summary: []string{}, Changes: []Change{}}
	add := func(sev, code, text string) {
		*findings = append(*findings, Finding{Severity: sev, Code: code, DeviceID: router.ID, DeviceName: router.Name, Text: text})
	}
	block := func(text string) (Device, bool) {
		d.Status, d.Reason = "blocked", text
		add("blocker", "swconfig_plan", text)
		return d, false
	}
	if msg := swconfigValidate(router, opts, findings); msg != "" {
		return block(msg)
	}
	switchSec := swconfigSwitchSection(router.Cfg, opts.SwitchName)
	if router.Cfg["network."+switchSec+".enable_vlan"] != "1" {
		return block("VLAN support is off on this switch. Turn it on in the device's network settings first.")
	}
	if swconfigHasVLAN(router.Cfg, opts.SwitchName, id) {
		return block(fmt.Sprintf("VLAN %d already exists on this switch.", id))
	}
	index, ok := swconfigFreeIndex(router.Cfg, opts.SwitchName)
	if !ok {
		return block("The switch has no free VLAN table entry.")
	}
	if _, taken := FindInterface(router.Cfg, name); taken {
		return block(fmt.Sprintf("The network name %q is already used on the router.", name))
	}
	after := CloneUCI(router.Cfg)
	section := FreeSectionName(after, "network", "vlan"+strconv.Itoa(id))
	AddSection(after, "network", section, "switch_vlan", map[string]string{
		"device": opts.SwitchName, "vlan": strconv.Itoa(index), "vid": strconv.Itoa(id),
		"ports": swconfigPortsToken(opts.CPUPort, opts.TrunkPorts),
	})
	d.Summary = append(d.Summary, fmt.Sprintf("Add switch VLAN %d with the CPU port tagged.", id))
	AddSection(after, "network", name, "interface", map[string]string{
		"proto": "static", "device": opts.CPUDevice + "." + strconv.Itoa(id),
		"ipaddr": FirstHost(subnet), "netmask": netmaskString(subnet.Mask), "ip6assign": "0",
	})
	d.Summary = append(d.Summary, fmt.Sprintf("Add interface %s at %s/%d.", name, FirstHost(subnet), prefixLen(subnet)))
	start, limit := DHCPPool(subnet)
	AddSection(after, "dhcp", name, "dhcp", map[string]string{
		"interface": name, "start": strconv.Itoa(start), "limit": strconv.Itoa(limit), "leasetime": "12h",
	})
	d.Summary = append(d.Summary, fmt.Sprintf("Add DHCP pool for %s (start +%d, %d addresses).", name, start, limit))
	planFirewall(after, router.Firewall, p, name, fw, &d)
	d.Changes = ucicfg.Diff(router.Cfg, after)
	if len(d.Changes) == 0 {
		d.Status = "unchanged"
	}
	return d, d.Status != "blocked"
}

// PlanAPSwconfigVLAN tags a new VLAN on a swconfig access point's CPU port and uplink,
// and adds the address-less interface an SSID will attach to.
func PlanAPSwconfigVLAN(ap *Input, name string, id int, opts SwconfigOptions, findings *[]Finding) Device {
	d := Device{DeviceID: ap.ID, DeviceName: ap.Name, Role: "access_point", Status: "ready", Summary: []string{}, Changes: []Change{}}
	add := func(text string) {
		*findings = append(*findings, Finding{Severity: "blocker", Code: "swconfig_ap_plan", DeviceID: ap.ID, DeviceName: ap.Name, Text: text})
	}
	block := func(text string) Device {
		d.Status, d.Reason = "blocked", text
		add(text)
		return d
	}
	if len(opts.TrunkPorts) == 0 {
		return block("No wired uplink port was found on this access point.")
	}
	if msg := swconfigValidate(ap, opts, findings); msg != "" {
		return block(msg)
	}
	switchSec := swconfigSwitchSection(ap.Cfg, opts.SwitchName)
	if ap.Cfg["network."+switchSec+".enable_vlan"] != "1" {
		return block("VLAN support is off on this switch. Turn it on in the device's network settings first.")
	}
	if swconfigHasVLAN(ap.Cfg, opts.SwitchName, id) {
		return block(fmt.Sprintf("VLAN %d already exists on this switch.", id))
	}
	index, ok := swconfigFreeIndex(ap.Cfg, opts.SwitchName)
	if !ok {
		return block("The switch has no free VLAN table entry.")
	}
	if _, taken := FindInterface(ap.Cfg, name); taken {
		return block(fmt.Sprintf("The network name %q is already used on this access point.", name))
	}
	if SectionExists(ap.Cfg, "network", "dev_"+name) {
		return block(fmt.Sprintf("A device section named dev_%s already exists on this access point.", name))
	}
	after := CloneUCI(ap.Cfg)
	section := FreeSectionName(after, "network", "vlan"+strconv.Itoa(id))
	AddSection(after, "network", section, "switch_vlan", map[string]string{
		"device": opts.SwitchName, "vlan": strconv.Itoa(index), "vid": strconv.Itoa(id),
		"ports": swconfigPortsToken(opts.CPUPort, opts.TrunkPorts),
	})
	d.Summary = append(d.Summary, fmt.Sprintf("Add switch VLAN %d with the CPU port and the uplink tagged.", id))
	// The VLAN device is a bridge port, not an interface address: an SSID attaches to a
	// bridge, so the address-less interface sits on br-<name>.
	AddSection(after, "network", "dev_"+name, "device", map[string]string{
		"name": "br-" + name, "type": "bridge", "ports": opts.CPUDevice + "." + strconv.Itoa(id),
	})
	AddSection(after, "network", name, "interface", map[string]string{
		"proto": "none", "device": "br-" + name,
	})
	d.Summary = append(d.Summary, fmt.Sprintf("Add bridge br-%s and interface %s (no address; an SSID attaches in V5).", name, name))
	d.Changes = ucicfg.Diff(ap.Cfg, after)
	if len(d.Changes) == 0 {
		d.Status = "unchanged"
	}
	return d
}

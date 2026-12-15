// Package vlanplan is the pure VLAN planner (code review D5): no database, no SSH.
package vlanplan

import (
	"fmt"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
)

type Config = ucicfg.Config
type Change = ucicfg.Change

// VLAN plan, phase V2 (plan.md Section 10, docs/vlans.md). Read-only: it reads
// every enrolled device live, works out what a new VLAN would need on each one, and
// returns a per-device diff plus the manual switch checklist. Nothing is written and
// nothing is stored. The apply phases (V4/V5) use the same shapes later.
//
// The plan is additive: the existing LAN, its subnet, DHCP, management address and
// SSIDs stay untouched. VLAN 1 is completed before a new VLAN is added, and a new
// interface is only ever created, never moved.

var vlanNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,11}$`)

// Preset is one starting point from the design. Overrides for internet and LAN
// reachability are accepted for the Custom preset (and any preset, for advanced use).
type Preset struct {
	Key         string
	DefaultVLAN int
	DefaultName string
	Internet    bool
	LANReach    bool // the new network may start connections to the LAN
	LANReaches  bool // the LAN may reach the new network
	Isolation   bool
}

var Presets = []Preset{
	{Key: "guest", DefaultVLAN: 20, DefaultName: "guest", Internet: true, Isolation: true},
	{Key: "iot", DefaultVLAN: 30, DefaultName: "iot", Internet: true, LANReach: true, LANReaches: true},
	{Key: "cameras", DefaultVLAN: 40, DefaultName: "cameras", LANReaches: true},
	{Key: "custom", DefaultVLAN: 50, DefaultName: "custom"},
}

type Request struct {
	Preset     string `json:"preset"`
	Name       string `json:"name,omitempty"`
	VLANID     *int   `json:"vlan_id,omitempty"`
	Subnet     string `json:"subnet,omitempty"`
	Internet   *bool  `json:"internet,omitempty"`
	LANReach   *bool  `json:"lan_reach,omitempty"`
	LANReaches *bool  `json:"lan_reaches,omitempty"`
	// Firewall pinhole targets, as in docs/vlans.md "Firewall rules per preset".
	HomeAssistantIP string `json:"home_assistant_ip,omitempty"`
	NVRIP           string `json:"nvr_ip,omitempty"`
	NVRPorts        string `json:"nvr_ports,omitempty"`
	// ExtraPinholes are the user's own LAN targets as "address:port[/tcp|udp]", comma
	// separated (up to eight). Any preset except guest; this is how Custom adds its rules.
	ExtraPinholes         string             `json:"extra_pinholes,omitempty"`
	DNSServers            []ServiceTarget    `json:"dns_servers,omitempty"`
	NTPServers            []ServiceTarget    `json:"ntp_servers,omitempty"`
	DHCPServers           []ServiceTarget    `json:"dhcp_servers,omitempty"`
	AccessPorts           []string           `json:"access_ports,omitempty"`
	AcknowledgeDisconnect bool               `json:"acknowledge_disconnect,omitempty"`
	RouterOnly            bool               `json:"router_only,omitempty"`
	ExtraSubnets          []string           `json:"-"` // stored IPAM/router subnets; filled server-side
	ManualSwitches        []ManualSwitchInfo `json:"-"` // manual managed switches; filled server-side
}

// ManualSwitchInfo is one administrator-entered managed switch from Connections.
// OpenManage never connects or writes to switches.
type ManualSwitchInfo struct {
	Name      string
	Address   string
	PortCount int
	APNames   []string
}

// SwitchRecipeItem is the manual port recipe shown to the administrator.
// Hardware switch behavior is unverified until Path test (V3) passes on that port.
type SwitchRecipeItem struct {
	Name      string   `json:"name"`
	Address   string   `json:"address,omitempty"`
	ModelHint string   `json:"model_hint"`
	Untested  bool     `json:"untested"`
	Warning   string   `json:"warning"`
	Steps     []string `json:"steps"`
}

// ServiceTarget is a user-run DNS, NTP or DHCP server. Port 0 means the protocol
// default (53, 123 or 67). The router stays the default when the list is empty.
type ServiceTarget struct {
	Address string `json:"address"`
	Port    int    `json:"port,omitempty"`
}

type Finding struct {
	Severity   string `json:"severity"` // blocker, warning, note
	Code       string `json:"code"`
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	Text       string `json:"text"`
}

type Device struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Role       string `json:"role"`
	Status     string `json:"status"` // ready, unchanged, blocked
	Reason     string `json:"reason,omitempty"`
	// ReasonCode names a reason the UI offers a one-click fix for ("dhcp_duid": reserve the
	// device's address on the DHCP server). Empty for every other reason.
	ReasonCode string   `json:"reason_code,omitempty"`
	Summary    []string `json:"summary"`
	Changes    []Change `json:"changes"`
}

type SwitchInstruction struct {
	DeviceID       string   `json:"device_id"`
	DeviceName     string   `json:"device_name"`
	RouterDeviceID string   `json:"router_device_id"`
	RouterName     string   `json:"router_name"`
	RouterPort     string   `json:"router_port,omitempty"`
	APPort         string   `json:"ap_port,omitempty"`
	VLANID         int      `json:"vlan_id"`
	Steps          []string `json:"steps"`
}

type Plan struct {
	Preset       string              `json:"preset"`
	Name         string              `json:"name"`
	VLANID       int                 `json:"vlan_id"`
	Subnet       string              `json:"subnet"`
	Gateway      string              `json:"gateway"`
	AutoID       bool                `json:"auto_id"`
	AutoNet      bool                `json:"auto_subnet"`
	ReadOnly     bool                `json:"read_only"`
	CheckedAt    time.Time           `json:"checked_at"`
	Findings     []Finding           `json:"findings"`
	Devices      []Device            `json:"devices"`
	Switches     []SwitchInstruction `json:"switches"`
	SwitchRecipe []SwitchRecipeItem  `json:"switch_recipe,omitempty"`
}

// Input is one device's live read or stored snapshot+observation: V1's
// observation and network parse plus the full configuration (for the diff and firewall).
type Input struct {
	ID         string
	Name       string
	Address    string
	Role       string
	SwitchHint string
	MAC        string // stored device_facts LAN address (connections C9)
	// Reserved: a DHCP server in the plan holds a reservation (MAC, with an IP) for this
	// device. The server then hands the same address whatever client id the device sends.
	Reserved  bool
	Reachable bool
	Reason    string
	Obs       Observation
	Cfg       Config
	Net       NetworkInfo
	Firewall  FirewallInfo
}

type FirewallZone struct {
	Section  string
	Name     string
	Networks []string
}

type FirewallInfo struct {
	Zones       []FirewallZone
	Forwardings map[string]bool // "src\x00dest"
}

func ParseFirewallConfig(cfg Config) FirewallInfo {
	fw := FirewallInfo{Forwardings: map[string]bool{}}
	for _, sec := range ucicfg.Sections(cfg, "firewall", "zone") {
		z := FirewallZone{Section: sec, Name: ucicfg.CleanValue(cfg["firewall."+sec+".name"])}
		z.Networks = ucicfg.Tokens(cfg["firewall."+sec+".network"])
		fw.Zones = append(fw.Zones, z)
	}
	for _, sec := range ucicfg.Sections(cfg, "firewall", "forwarding") {
		src := ucicfg.CleanValue(cfg["firewall."+sec+".src"])
		dest := ucicfg.CleanValue(cfg["firewall."+sec+".dest"])
		if src != "" && dest != "" {
			fw.Forwardings[src+"\x00"+dest] = true
		}
	}
	return fw
}

func findVLANPreset(key string) (Preset, bool) {
	for _, p := range Presets {
		if p.Key == key {
			return p, true
		}
	}
	return Preset{}, false
}

// Build validates the request, suggests an id, name and subnet when they were
// not given, and builds the per-device plan. The returned message is a user-safe
// validation error; a plan with findings is still returned when the network itself is
// not ready.
func Build(devices []Input, req Request, now time.Time, top Topology) (Plan, string) {
	preset, ok := findVLANPreset(req.Preset)
	if !ok {
		return Plan{}, "preset must be guest, iot, cameras or custom"
	}
	if req.Internet != nil {
		preset.Internet = *req.Internet
	}
	if req.LANReach != nil {
		preset.LANReach = *req.LANReach
	}
	if req.LANReaches != nil {
		preset.LANReaches = *req.LANReaches
	}
	// Guest is deliberately fixed: Internet only, no path in either direction.
	if preset.Key == "guest" {
		preset.Internet, preset.LANReach, preset.LANReaches = true, false, false
	}
	haIP, msg := parseVLANAddress(req.HomeAssistantIP)
	if msg != "" {
		return Plan{}, msg
	}
	nvrIP, msg := parseVLANAddress(req.NVRIP)
	if msg != "" {
		return Plan{}, msg
	}
	nvrPorts, msg := parseVLANPortList(req.NVRPorts)
	if msg != "" {
		return Plan{}, msg
	}
	extraPinholes, msg := parseVLANExtraPinholes(req.ExtraPinholes)
	if msg != "" {
		return Plan{}, msg
	}
	if preset.Key == "guest" {
		extraPinholes = nil // Guest stays locked: no path to the LAN.
	}
	dnsServers, msg := normalizeVLANServiceTargets(req.DNSServers, 53)
	if msg != "" {
		return Plan{}, msg
	}
	ntpServers, msg := normalizeVLANServiceTargets(req.NTPServers, 123)
	if msg != "" {
		return Plan{}, msg
	}
	dhcpServers, msg := normalizeVLANServiceTargets(req.DHCPServers, 67)
	if msg != "" {
		return Plan{}, msg
	}
	plan := Plan{
		Preset: preset.Key, ReadOnly: true, CheckedAt: now,
		Findings: []Finding{}, Devices: []Device{}, Switches: []SwitchInstruction{},
	}
	add := func(sev, code, id, name, text string) {
		if len(plan.Findings) >= 100 {
			return
		}
		plan.Findings = append(plan.Findings, Finding{Severity: sev, Code: code, DeviceID: id, DeviceName: name, Text: text})
	}
	if preset.Isolation {
		add("note", "isolation", "", "", "Client isolation is enabled when this network gets its SSID in V4/V5. Wired ports are not isolated; the switch checklist says so.")
	}
	if preset.Key == "guest" && (req.Internet != nil || req.LANReach != nil || req.LANReaches != nil) {
		add("note", "guest_locked", "", "", "Guest is fixed to Internet only: the LAN cannot reach guests and guests cannot reach the LAN.")
	}
	if preset.Key == "iot" && preset.LANReach && haIP == "" {
		add("note", "ha_address", "", "", "Add the Home Assistant address in the plan to get the MQTT, ESPHome and HA pinholes; without it IoT can reach the Internet but not Home Assistant.")
	}
	if preset.Key == "cameras" && preset.LANReach && haIP == "" {
		add("note", "camera_ha_address", "", "", "Add Home Assistant or the tracker address in the plan to let cameras reach it; without it cameras can only reach the NVR/targets you choose.")
	}
	if preset.Key == "cameras" && nvrIP == "" {
		add("note", "nvr_address", "", "", "Add an NVR address if cameras should reach it; no camera-to-LAN pinhole is added by default.")
	}
	if preset.Key == "custom" && !preset.Internet && !preset.LANReach && !preset.LANReaches {
		add("note", "custom_locked", "", "", "Custom starts with only the locked router rows and DNS, DHCP and NTP. Pick Internet or LAN access to add those rules.")
	}
	if preset.Key == "custom" && preset.LANReach && haIP == "" && nvrIP == "" && len(extraPinholes) == 0 {
		add("note", "custom_lan", "", "", "LAN access is limited to pinholes; add the Home Assistant address, an NVR address or your own pinholes to create them. The whole LAN is never opened.")
	}

	// V1 topology supplies readiness and the wired/wireless link verdicts.
	status := map[string]TopologyDevice{}
	for _, d := range top.Devices {
		status[d.DeviceID] = d
	}
	for _, w := range top.Warnings {
		add("warning", "topology", "", "", w)
	}
	for _, d := range top.Devices {
		if d.Status == "ready" {
			continue
		}
		sev := "blocker"
		add(sev, "device_"+d.Status, d.DeviceID, d.DeviceName, d.Reason)
	}

	var router *Input
	var aps []*Input
	for i := range devices {
		d := &devices[i]
		switch d.Role {
		case "router":
			if router == nil {
				router = d
			} else {
				add("blocker", "multiple_routers", d.ID, d.Name, "More than one device is marked as the router. Set one router first.")
			}
		case "access_point":
			aps = append(aps, d)
		default:
			add("warning", "no_role", d.ID, d.Name, "This device has no router or access point role, so it is not included in the plan.")
		}
	}
	if router == nil {
		add("blocker", "no_router", "", "", "No device is marked as the router. Set a device role on the Devices page first.")
		return plan, ""
	}
	if status[router.ID].Status != "ready" {
		return plan, ""
	}

	// Name: explicit, or derived from the preset; a second network gets a suffix so an
	// existing guest network is never touched.
	name := strings.TrimSpace(req.Name)
	autoName := name == ""
	if !autoName {
		if !vlanNamePattern.MatchString(name) || name == "lan" || name == "wan" || name == "loopback" {
			return plan, "name must be 1-12 lowercase letters, digits or underscores, and not lan, wan or loopback"
		}
	}
	if autoName {
		name = preset.DefaultName
		for i := 2; i < 100; i++ {
			if _, taken := FindInterface(router.Cfg, name); !taken {
				break
			}
			name = preset.DefaultName + strconv.Itoa(i)
		}
	}
	plan.Name = name
	if existing := existingGuestNetwork(router); preset.Key == "guest" && existing != "" && autoName {
		add("note", "existing_guest", router.ID, router.Name,
			fmt.Sprintf("The existing guest network %q is left unchanged; this plan creates %q.", existing, name))
	}
	if preset.Key == "guest" && !strings.HasPrefix(name, "guest") {
		add("warning", "guest_prefix", router.ID, router.Name, "Guest QR codes and E4 look for network names starting with guest.")
	}
	if _, taken := FindInterface(router.Cfg, name); taken && !autoName {
		add("blocker", "name_in_use", router.ID, router.Name, fmt.Sprintf("The network name %q is already used on the router.", name))
	}
	if _, taken := FindInterface(router.Cfg, name); taken && autoName {
		add("blocker", "name_in_use", router.ID, router.Name, fmt.Sprintf("No free name was found near %q; choose one.", preset.DefaultName))
	}

	// VLAN id and subnet, with clashes against existing VLANs, static subnets and live routes.
	usedIDs := map[int]bool{}
	for i := range devices {
		for _, v := range devices[i].Net.VLANs {
			usedIDs[v.ID] = true
		}
	}
	autoID := req.VLANID == nil
	id := preset.DefaultVLAN
	if !autoID {
		id = *req.VLANID
		if !ValidVLANID(id) {
			return plan, "vlan_id must be between 1 and 4094"
		}
	}
	if autoID {
		found := false
		for step := 0; step < 400; step++ {
			candidate := id + step*10
			if candidate > 4094 {
				break
			}
			if usedIDs[candidate] {
				continue
			}
			if len(clashes(devices, req.ExtraSubnets, SubnetForID(candidate))) > 0 {
				continue
			}
			id = candidate
			found = true
			break
		}
		if !found {
			add("blocker", "no_free_vlan", "", "", "No free VLAN id and subnet were found near the preset default. Choose an id and subnet.")
		}
	}
	plan.VLANID, plan.AutoID = id, autoID
	if usedIDs[id] {
		for i := range devices {
			if DeviceHasVLAN(devices[i].Net, id) {
				add("blocker", "vlan_in_use", devices[i].ID, devices[i].Name, fmt.Sprintf("VLAN %d already exists on this device.", id))
			}
		}
	}

	var subnet *net.IPNet
	autoNet := strings.TrimSpace(req.Subnet) == ""
	if autoNet {
		subnet = SubnetForID(id)
	} else {
		var msg string
		subnet, msg = parseVLANSubnet(req.Subnet)
		if msg != "" {
			return plan, msg
		}
	}
	plan.Subnet, plan.AutoNet = subnet.String(), autoNet
	plan.Gateway = FirstHost(subnet)
	for _, c := range clashes(devices, req.ExtraSubnets, subnet) {
		add("blocker", "subnet_clash", c.DeviceID, c.DeviceName, c.Text)
	}

	if HasBlocker(plan.Findings) {
		return plan, ""
	}

	// MAC addresses and forwarding-table edges. Routers first, so their ARP table wins.
	macByAddress := map[string]string{}
	ordered := append([]Input(nil), devices...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Role == "router" && ordered[j].Role != "router"
	})
	for i := range ordered {
		for ip, mac := range ordered[i].Obs.Neighbours {
			if _, seen := macByAddress[ip]; !seen {
				macByAddress[ip] = mac
			}
		}
	}
	deviceMAC := map[string]string{}
	for i := range devices {
		// The stored LAN MAC first: a router listed by its WAN address is not in any
		// neighbour table under that address.
		deviceMAC[devices[i].ID] = firstNonEmptyString(strings.ToLower(devices[i].MAC), macByAddress[devices[i].Address])
	}

	type planned struct {
		in   *Input
		role string
	}
	plannedDevices := []planned{{router, "router"}}
	apUplinks := map[string]string{}
	apRouterPorts := map[string]string{}
	if !req.RouterOnly {
		for _, ap := range aps {
			if status[ap.ID].Status != "ready" {
				continue
			}
			routerPort := ""
			if apMAC := deviceMAC[ap.ID]; apMAC != "" {
				if port, ok := router.Obs.FDB[apMAC]; ok {
					routerPort = port
				}
			}
			routerMAC := deviceMAC[router.ID]
			uplink := ""
			if routerMAC != "" {
				if port, ok := ap.Obs.FDB[routerMAC]; ok {
					uplink = port
				}
			}
			if routerPort == "" || uplink == "" {
				add("blocker", "ap_path_unknown", ap.ID, ap.Name, "OpenManage could not match this access point to a port. Use the button here to reach it once, then plan again. Also check the router is listed by its LAN address.")
				continue
			}
			linkKind := ap.Obs.Kinds[uplink]
			if linkKind == "wifi" {
				add("blocker", "wireless_backhaul", ap.ID, ap.Name, "This access point uses a wireless backhaul; tagged VLANs are not reliable over it (V10 covers guest-only later).")
				continue
			}
			if router.Obs.Kinds[routerPort] == "wifi" {
				add("blocker", "wireless_backhaul", ap.ID, ap.Name, "This access point is reached over Wi-Fi; tagged VLANs are not reliable over it.")
				continue
			}
			apUplinks[ap.ID], apRouterPorts[ap.ID] = uplink, routerPort
			plannedDevices = append(plannedDevices, planned{ap, "access_point"})
		}
		if len(aps) > 0 && len(apUplinks) == 0 {
			add("blocker", "no_wired_ap", router.ID, router.Name, "No wired access point can carry the new VLAN. Cable an access point or use the router-only plan.")
			return plan, ""
		}
	}

	// Trunk ports: every port where another planned device's MAC is learned. This
	// covers the router-to-AP link, the AP uplink and any daisy-chained AP.
	tagged := map[string]map[string]bool{}
	for _, d := range plannedDevices {
		tagged[d.in.ID] = map[string]bool{}
	}
	for _, a := range plannedDevices {
		for _, b := range plannedDevices {
			if a.in.ID == b.in.ID {
				continue
			}
			mac := deviceMAC[b.in.ID]
			if mac == "" {
				continue
			}
			port, ok := a.in.Obs.FDB[mac]
			if !ok || a.in.Obs.Kinds[port] == "wifi" {
				continue
			}
			tagged[a.in.ID][port] = true
		}
	}
	routerOnly := len(apUplinks) == 0
	if routerOnly {
		add("note", "router_only", router.ID, router.Name, "No wired access point yet: the plan creates a separate bridge on the router. The SSID is added in V4/V5.")
	}

	// Build each device's change set.
	fwOpts := FirewallOptions{
		HAIP: haIP, NVRIP: nvrIP, NVRPorts: nvrPorts, Extra: extraPinholes,
		DNS: dnsServers, NTP: ntpServers, DHCP: dhcpServers, Gateway: FirstHost(subnet),
		AccessPorts: req.AccessPorts, AcknowledgeDisconnect: req.AcknowledgeDisconnect,
	}
	if len(dhcpServers) > 0 {
		for _, t := range dhcpServers {
			if ip := net.ParseIP(t.Address); ip != nil && !subnet.Contains(ip) {
				add("note", "dhcp_relay", "", "", "DHCP server "+t.Address+" is outside this VLAN's subnet; configure a DHCP relay on the router. OpenManage does not configure relays yet.")
			}
		}
	}
	routerPlan, ok := planRouterVLAN(router, preset, name, id, subnet, tagged[router.ID], routerOnly, fwOpts, &plan.Findings)
	if !ok {
		plan.Devices = append(plan.Devices, routerPlan)
		return plan, ""
	}
	plan.Devices = append(plan.Devices, routerPlan)
	for _, ap := range aps {
		if _, included := apUplinks[ap.ID]; !included {
			continue
		}
		apPlan := PlanAPVLAN(ap, name, id, tagged[ap.ID], &plan.Findings)
		plan.Devices = append(plan.Devices, apPlan)
		if apPlan.Status == "blocked" {
			continue
		}
		steps := []string{
			fmt.Sprintf("On %s, port %s: VLAN 1 untagged, VLAN %d tagged.", router.Name, apRouterPorts[ap.ID], id),
			fmt.Sprintf("On %s, port %s: VLAN 1 untagged, VLAN %d tagged.", ap.Name, apUplinks[ap.ID], id),
			"If a managed switch sits between them, set VLAN " + strconv.Itoa(id) + " tagged on its port to the router and its port to the AP, and keep VLAN 1 untagged.",
			"If the switch offers Access, Trunk and Hybrid port modes, use Hybrid, or a trunk that keeps VLAN 1 untagged as its native VLAN. A Trunk mode that tags VLAN 1 cuts management.",
			"An unmanaged switch normally passes tagged frames; the tagged-path test (V3) proves it per access point. Run it before applying the router step; it cannot run once the VLAN exists.",
		}
		plan.Switches = append(plan.Switches, SwitchInstruction{
			DeviceID: ap.ID, DeviceName: ap.Name, RouterDeviceID: router.ID, RouterName: router.Name,
			RouterPort: apRouterPorts[ap.ID], APPort: apUplinks[ap.ID], VLANID: id, Steps: steps,
		})
	}
	plan.SwitchRecipe = buildSwitchRecipe(id, plan.Switches, req.ManualSwitches)
	plan.Findings = append(plan.Findings, Finding{
		Severity: "note", Code: "ssid_not_planned",
		Text: "SSIDs and passphrases are not part of this plan. They are added only in V4/V5, and existing SSIDs are never changed.",
	})
	return plan, ""
}

func buildSwitchRecipe(vlanID int, switches []SwitchInstruction, manual []ManualSwitchInfo) []SwitchRecipeItem {
	if len(switches) == 0 && len(manual) == 0 {
		return nil
	}
	const untestedWarning = "Untested recipe: OpenManage never writes to managed switches, and this recipe has NOT been verified on real Horaco / SST-WTG4E2S hardware. Do NOT press Save in the switch web UI until Path test (V3) passes."
	stepsFor := func(apLabel string) []string {
		return []string{
			fmt.Sprintf("In VLAN -> 802.1Q VLAN: create VLAN %d.", vlanID),
			fmt.Sprintf("On the router uplink port and the port to %s: keep PVID 1 and VLAN 1 untagged (Hybrid, or Trunk only if it keeps VLAN 1 untagged — never tag VLAN 1 or management stops).", apLabel),
			fmt.Sprintf("Add VLAN %d as Tagged on both the router uplink port and the port to %s.", vlanID, apLabel),
			"Apply/test in switch RAM if supported, then run OpenManage Path test (V3) across that port.",
			"Do NOT press Save / Write Configuration until Path test passes cleanly (then Save so a power cut keeps the VLAN).",
		}
	}
	var out []SwitchRecipeItem
	for _, m := range manual {
		label := "the access point(s)"
		if len(m.APNames) > 0 {
			label = strings.Join(m.APNames, ", ")
		}
		out = append(out, SwitchRecipeItem{
			Name:      m.Name,
			Address:   m.Address,
			ModelHint: "Horaco / SST-WTG4E2S (untested recipe)",
			Untested:  true,
			Warning:   untestedWarning,
			Steps:     stepsFor(label),
		})
	}
	if len(out) == 0 {
		out = append(out, SwitchRecipeItem{
			Name:      "Only if a managed switch sits between the router and the AP (none recorded)",
			ModelHint: "Horaco / SST-WTG4E2S (untested recipe)",
			Untested:  true,
			Warning:   untestedWarning,
			Steps:     stepsFor("each wired access point"),
		})
	}
	return out
}

func HasBlocker(findings []Finding) bool {
	for _, f := range findings {
		if f.Severity == "blocker" {
			return true
		}
	}
	return false
}

// existingGuestNetwork names an interface starting with guest on the router, so the plan
// can leave it alone and say so.
func existingGuestNetwork(router *Input) string {
	for _, iface := range router.Net.Networks {
		if strings.HasPrefix(iface.Name, "guest") {
			return iface.Name
		}
	}
	return ""
}

func DeviceHasVLAN(netInfo NetworkInfo, id int) bool {
	for _, v := range netInfo.VLANs {
		if v.ID == id {
			return true
		}
	}
	return false
}

type clash struct {
	DeviceID, DeviceName, Text string
}

// clashes compares the candidate subnet with every static interface subnet,
// every live route on every device, and any extra stored IPAM subnets.
func clashes(devices []Input, extraSubnets []string, candidate *net.IPNet) []clash {
	var out []clash
	for i := range devices {
		if !devices[i].Reachable {
			continue
		}
		for _, s := range lanSubnets(devices[i].Cfg) {
			n, msg := parseVLANSubnet(s.CIDR)
			if msg != "" || !networksOverlap(candidate, n) {
				continue
			}
			out = append(out, clash{devices[i].ID, devices[i].Name,
				fmt.Sprintf("%s on %s (%s) already uses %s.", s.Interface, devices[i].Name, s.Router, s.CIDR)})
		}
		for _, raw := range devices[i].Obs.Routes {
			_, n, err := net.ParseCIDR(raw)
			if err != nil || !networksOverlap(candidate, n) {
				continue
			}
			out = append(out, clash{devices[i].ID, devices[i].Name,
				fmt.Sprintf("A live route on %s already covers %s.", devices[i].Name, n.String())})
		}
	}
	seenExtra := map[string]bool{}
	for _, raw := range extraSubnets {
		_, n, err := net.ParseCIDR(strings.TrimSpace(raw))
		if err != nil || !networksOverlap(candidate, n) {
			continue
		}
		cidr := n.String()
		if seenExtra[cidr] {
			continue
		}
		seenExtra[cidr] = true
		out = append(out, clash{Text: fmt.Sprintf("Stored network inventory already uses %s.", cidr)})
	}
	return out
}

func networksOverlap(a, b *net.IPNet) bool {
	return a.Contains(b.IP) || b.Contains(a.IP)
}

// SubnetForID keeps the design's 192.168.<id>.0/24 suggestion and falls back to
// 10.x.y.0/24 for ids above 255.
func SubnetForID(id int) *net.IPNet {
	if id >= 1 && id <= 255 {
		_, n, _ := net.ParseCIDR(fmt.Sprintf("192.168.%d.0/24", id))
		return n
	}
	x, y := id/256, id%256
	_, n, _ := net.ParseCIDR(fmt.Sprintf("10.%d.%d.0/24", x, y))
	return n
}

func parseVLANSubnet(raw string) (*net.IPNet, string) {
	ip, n, err := net.ParseCIDR(strings.TrimSpace(raw))
	if err != nil || ip.To4() == nil || n.IP.To4() == nil {
		return nil, "subnet must be an IPv4 network in CIDR form, for example 192.168.20.0/24"
	}
	ones, bits := n.Mask.Size()
	if bits != 32 || ones < 8 || ones > 29 {
		return nil, "subnet must have a prefix between /8 and /29"
	}
	if !ip.IsPrivate() {
		return nil, "subnet must be a private address range"
	}
	n.IP = n.IP.To4()
	return n, ""
}

// parseVLANAddress accepts one private IPv4 address for a pinhole target. Empty means
// "not chosen yet" and is valid.
func parseVLANAddress(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	ip := net.ParseIP(raw)
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
		return "", "pinhole addresses must be private IPv4 addresses"
	}
	return ip.To4().String(), ""
}

// normalizeVLANServiceTargets validates up to eight user-run service servers and fills
// their default port. Duplicates are removed. The list may be empty (router default).
func normalizeVLANServiceTargets(in []ServiceTarget, defaultPort int) ([]ServiceTarget, string) {
	if len(in) == 0 {
		return nil, ""
	}
	if len(in) > 8 {
		return nil, "a service may have at most eight servers"
	}
	seen := map[string]bool{}
	out := make([]ServiceTarget, 0, len(in))
	for _, t := range in {
		ip, msg := parseVLANAddress(t.Address)
		if msg != "" {
			return nil, "service server addresses must be private IPv4 addresses"
		}
		port := t.Port
		if port == 0 {
			port = defaultPort
		}
		if port < 1 || port > 65535 {
			return nil, "service server ports must be between 1 and 65535"
		}
		key := ip + ":" + strconv.Itoa(port)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ServiceTarget{Address: ip, Port: port})
	}
	return out, ""
}

// parseVLANPortList reads an optional comma or space separated port list, defaulting to
// RTSP 554 for the cameras NVR pinhole.
func parseVLANPortList(raw string) ([]int, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []int{554}, ""
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	if len(fields) == 0 || len(fields) > 8 {
		return nil, "a pinhole may have between 1 and 8 ports"
	}
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		p, err := strconv.Atoi(f)
		if err != nil || p < 1 || p > 65535 {
			return nil, "pinhole ports must be numbers between 1 and 65535"
		}
		out = append(out, p)
	}
	return out, ""
}

func FirstHost(n *net.IPNet) string {
	ip := n.IP.To4()
	if ip == nil {
		return ""
	}
	v := uint32(ip[0])<<24 | uint32(ip[1])<<16 | uint32(ip[2])<<8 | uint32(ip[3])
	v++
	return fmt.Sprintf("%d.%d.%d.%d", byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}

func netmaskString(m net.IPMask) string {
	ip := net.IP(m)
	if ip.To4() == nil {
		return "255.255.255.0"
	}
	return ip.To4().String()
}

func DHCPPool(n *net.IPNet) (start, limit int) {
	ones, _ := n.Mask.Size()
	hosts := 1<<(32-ones) - 2
	start = 100
	if start > hosts/2 {
		start = hosts / 4
	}
	if start < 2 {
		start = 2
	}
	limit = hosts - start - 2
	if limit > 100 {
		limit = 100
	}
	if limit < 1 {
		limit = 0
	}
	return start, limit
}

// ZoneBlocksValue reports whether a zone input/forward policy blocks new connections.
// An empty value uses the OpenWrt default (REJECT); REJECT and DROP are both safe.
func ZoneBlocksValue(v string) bool {
	switch strings.ToUpper(strings.TrimSpace(v)) {
	case "", "REJECT", "DROP":
		return true
	}
	return false
}

func containsToken(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

// planRouterVLAN adds the VLAN bridge, interface, DHCP pool and firewall zone. In the
// router-only case it creates a separate bridge instead, because no port needs tagging.
// FirewallOptions carries the user's pinhole and service-server choices into the
// firewall plan. Empty lists keep the router defaults.
type FirewallOptions struct {
	HAIP                  string
	NVRIP                 string
	NVRPorts              []int
	Extra                 []ExtraPinhole
	DNS                   []ServiceTarget
	NTP                   []ServiceTarget
	DHCP                  []ServiceTarget
	Gateway               string
	AccessPorts           []string
	AcknowledgeDisconnect bool
}

func planRouterVLAN(router *Input, p Preset, name string, id int, subnet *net.IPNet, ports map[string]bool, routerOnly bool, opts FirewallOptions, findings *[]Finding) (Device, bool) {
	d := Device{DeviceID: router.ID, DeviceName: router.Name, Role: "router", Status: "ready", Summary: []string{}, Changes: []Change{}}
	after := CloneUCI(router.Cfg)
	before := router.Cfg
	add := func(sev, code, text string) {
		*findings = append(*findings, Finding{Severity: sev, Code: code, DeviceID: router.ID, DeviceName: router.Name, Text: text})
	}
	block := func(text string) (Device, bool) {
		d.Status, d.Reason = "blocked", text
		add("blocker", "router_plan", text)
		return d, false
	}

	bridge := router.Net.Bridge
	if bridge == "" {
		return block("No LAN bridge was found on the router.")
	}
	interfaceDevice := bridge
	useBridgeVLAN := !routerOnly || len(opts.AccessPorts) > 0
	if useBridgeVLAN {
		if len(ports) == 0 && len(opts.AccessPorts) == 0 {
			return block("No trunk port to an access point was found on the router.")
		}
		PlanVLAN1(Target{Cfg: after, Net: router.Net, Bridge: bridge, MAC: router.MAC, Reserved: router.Reserved}, &d)
		if d.Status == "blocked" {
			return block(d.Reason)
		}
		section := FreeSectionName(after, "network", "vlan"+strconv.Itoa(id))
		vlanOpts := map[string]string{"device": bridge, "vlan": strconv.Itoa(id)}
		if len(ports) > 0 {
			vlanOpts["ports"] = taggedPorts(ports)
		}
		AddSection(after, "network", section, "bridge-vlan", vlanOpts)
		if len(ports) > 0 {
			d.Summary = append(d.Summary, fmt.Sprintf("Add bridge VLAN %d tagged on %s.", id, strings.Join(portNames(ports), ", ")))
		}
		PlanAccessPort(Target{Cfg: after, Net: router.Net, Bridge: bridge}, id, ports, opts.AccessPorts, opts.AcknowledgeDisconnect, &d, findings)
		interfaceDevice = bridge + "." + strconv.Itoa(id)
	} else {
		dev := FreeSectionName(after, "network", "dev_"+name)
		AddSection(after, "network", dev, "device", map[string]string{"name": "br-" + name, "type": "bridge"})
		d.Summary = append(d.Summary, fmt.Sprintf("Create a separate bridge br-%s (no port is moved).", name))
		interfaceDevice = "br-" + name
	}

	if SectionExists(after, "network", name) && after["network."+name] != "interface" {
		return block(fmt.Sprintf("A network section named %q already exists on the router.", name))
	}
	if iface, ok := FindInterface(after, name); ok {
		if after["network."+iface+".device"] != interfaceDevice {
			return block(fmt.Sprintf("The interface %q already exists on the router with a different device.", name))
		}
	} else {
		AddSection(after, "network", name, "interface", map[string]string{
			"proto": "static", "device": interfaceDevice, "ipaddr": FirstHost(subnet), "netmask": netmaskString(subnet.Mask),
			"ip6assign": "0",
		})
		d.Summary = append(d.Summary, fmt.Sprintf("Add interface %s at %s/%d.", name, FirstHost(subnet), prefixLen(subnet)))
	}

	if SectionExists(after, "dhcp", name) {
		return block(fmt.Sprintf("The DHCP section %q already exists on the router.", name))
	}
	if z := zoneForNetwork(router.Firewall, name); z != nil && !containsToken(z.Networks, name) {
		return block(fmt.Sprintf("A firewall zone named %q already exists for another network.", name))
	} else if z != nil {
		// Reusing a zone is only safe when it still locks the router settings. An omitted
		// input/forward uses the OpenWrt default (REJECT); REJECT and DROP both block.
		sec := z.Section
		if !ZoneBlocksValue(router.Cfg["firewall."+sec+".input"]) || !ZoneBlocksValue(router.Cfg["firewall."+sec+".forward"]) {
			return block(fmt.Sprintf("The existing firewall zone %q does not block input and forwarding; change it before adding this network.", name))
		}
	}
	start, limit := DHCPPool(subnet)
	AddSection(after, "dhcp", name, "dhcp", map[string]string{
		"interface": name, "start": strconv.Itoa(start), "limit": strconv.Itoa(limit), "leasetime": "12h",
	})
	d.Summary = append(d.Summary, fmt.Sprintf("Add DHCP pool for %s (start +%d, %d addresses).", name, start, limit))

	planFirewall(after, router.Firewall, p, name, opts, &d)

	d.Changes = ucicfg.Diff(before, after)
	if len(d.Changes) == 0 {
		d.Status = "unchanged"
	}
	for _, f := range *findings {
		if f.DeviceID == router.ID && f.Severity == "blocker" {
			d.Status = "blocked"
			d.Reason = f.Text
		}
	}
	return d, d.Status != "blocked"
}

type Target struct {
	Cfg    Config
	Net    NetworkInfo
	Bridge string
	// MAC is the stored LAN address of the device. A DHCP-client interface moved to
	// <bridge>.1 is pinned to it so the lease the server holds keeps matching.
	MAC string
	// Reserved: the DHCP server keeps a MAC reservation for this device, so a changed
	// client id (DUID) cannot change its address.
	Reserved bool
}

// PlanVLAN1 completes VLAN 1 untagged and PVID on every bridge port. A fresh DSA
// bridge has no explicit VLAN sections, so this is usually an addition.
func PlanVLAN1(t Target, d *Device) {
	if len(t.Net.BridgePorts) == 0 {
		return
	}
	existing := ""
	for _, sec := range ucicfg.Sections(t.Cfg, "network", "bridge-vlan") {
		if t.Cfg["network."+sec+".vlan"] == "1" && t.Cfg["network."+sec+".device"] == t.Bridge {
			existing = sec
			break
		}
	}
	byPort := map[string]string{}
	if existing != "" {
		for _, mode := range ParseBridgeVLANPorts(t.Cfg["network."+existing+".ports"]) {
			byPort[mode.Port] = bridgeVLANPortToken(mode)
		}
	}
	for _, port := range t.Net.BridgePorts {
		if _, ok := byPort[port]; !ok {
			byPort[port] = port + ":u*"
		}
	}
	ports := make([]string, 0, len(byPort))
	for port := range byPort {
		ports = append(ports, port)
	}
	sort.Strings(ports)
	tokens := make([]string, 0, len(ports))
	for _, port := range ports {
		tokens = append(tokens, byPort[port])
	}
	want := strings.Join(tokens, "\n")
	if existing == "" {
		// First bridge-vlan on this bridge: filtering turns on and the bridge's own
		// untagged traffic is dropped, so the addressed interfaces move to <bridge>.1.
		moved := moveBareBridgeInterfaces(t.Cfg, t.Bridge)
		if text := pinMovedDHCPClients(t.Cfg, moved, t.MAC, t.Reserved); text != "" {
			d.Status, d.Reason = "blocked", text
			if t.Cfg["network.globals.dhcp_default_duid"] != "" {
				d.ReasonCode = "dhcp_duid"
			}
			return
		}
		section := FreeSectionName(t.Cfg, "network", "vlan1")
		AddSection(t.Cfg, "network", section, "bridge-vlan", map[string]string{
			"device": t.Bridge, "vlan": "1", "ports": want,
		})
		d.Summary = append(d.Summary, "Add VLAN 1 untagged (PVID) on every bridge port.")
		if len(moved) > 0 {
			d.Summary = append(d.Summary, fmt.Sprintf("Move %s to %s.1 (same address; needed once VLAN filtering is on).", strings.Join(moved, ", "), t.Bridge))
		}
		return
	}
	if t.Cfg["network."+existing+".ports"] != want {
		t.Cfg["network."+existing+".ports"] = want
		d.Summary = append(d.Summary, "Complete VLAN 1 on every bridge port (existing port modes are kept).")
	}
}

// bridgeHasVLANSections reports whether any bridge-vlan section targets the bridge.
func bridgeHasVLANSections(cfg Config, bridge string) bool {
	for _, sec := range ucicfg.Sections(cfg, "network", "bridge-vlan") {
		if cfg["network."+sec+".device"] == bridge {
			return true
		}
	}
	return false
}

// BareBridgeInterfaces lists enabled, addressed interface sections whose device (or legacy
// ifname) is the bare bridge. A proto-none or disabled interface holds no address, so moving
// it would change nothing; the discovery warning skips the same set.
func BareBridgeInterfaces(cfg Config, bridge string) []string {
	var out []string
	for _, sec := range ucicfg.Sections(cfg, "network", "interface") {
		if cfg["network."+sec+".disabled"] == "1" {
			continue
		}
		if proto := cfg["network."+sec+".proto"]; proto == "" || proto == "none" {
			continue
		}
		if cfg["network."+sec+".device"] == bridge || cfg["network."+sec+".ifname"] == bridge {
			out = append(out, sec)
		}
	}
	sort.Strings(out)
	return out
}

// moveBareBridgeInterfaces points every addressed interface on the bare bridge at <bridge>.1
// when the bridge has no bridge-vlan section yet. With VLAN filtering on, the bridge's own
// port is VLAN 1 tagged on OpenWrt 25.12, so an address left on the bare bridge stops
// answering. A bridge that already filters is left alone. It returns the moved names.
func moveBareBridgeInterfaces(cfg Config, bridge string) []string {
	if bridge == "" || bridgeHasVLANSections(cfg, bridge) {
		return nil
	}
	moved := BareBridgeInterfaces(cfg, bridge)
	for _, sec := range moved {
		cfg["network."+sec+".device"] = bridge + ".1"
		if cfg["network."+sec+".ifname"] == bridge {
			delete(cfg, "network."+sec+".ifname")
		}
	}
	return moved
}

// pinMovedDHCPClients keeps the DHCP lease of every moved proto=dhcp interface. The
// server matches the lease on the client MAC (or client id), and the new <bridge>.1
// device can carry another MAC, so the old one is pinned with macaddr. An interface that
// already sets macaddr or clientid keeps that. With no known MAC it returns a plain
// reason and the plan is refused rather than risk an address change on the device.
func pinMovedDHCPClients(cfg Config, moved []string, mac string, reserved bool) string {
	mac = strings.ToLower(strings.TrimSpace(mac))
	for _, sec := range moved {
		if cfg["network."+sec+".proto"] != "dhcp" {
			continue
		}
		if cfg["network."+sec+".macaddr"] != "" || cfg["network."+sec+".clientid"] != "" {
			continue
		}
		// With a default DUID (OpenWrt 25.12) the client id is ff + IAID + DUID and the
		// IAID changes with the network device, so a move changes it. It cannot be
		// pinned without the old IAID: refuse rather than risk a new address.
		if cfg["network.globals.dhcp_default_duid"] != "" && !reserved {
			return fmt.Sprintf("This device gets its address by DHCP (%s) with a DUID client id that changes when the address moves to the new bridge device. Give it a fixed address (a reservation or a static address) first.", sec)
		}
		if _, err := net.ParseMAC(mac); err != nil {
			return fmt.Sprintf("This device gets its address by DHCP (%s) and its MAC is not known yet, so the lease could change. Refresh the device and try again.", sec)
		}
		cfg["network."+sec+".macaddr"] = mac
		if cfg["network.globals.dhcp_default_duid"] != "" {
			// Reserved by MAC: the server matches the MAC, so the client id may change.
			continue
		}
		// The server may key the lease on the client id, which the client derives from
		// the device it runs on (hardware type 01 + MAC without a DUID). The new device
		// would send another one, so send the old one explicitly (hex, no colons).
		cfg["network."+sec+".clientid"] = "01" + strings.ReplaceAll(mac, ":", "")
	}
	return ""
}

// bridgeVLANPortToken rewrites one parsed port mode without changing its tagged/PVID
// flags. Existing VLAN 1 modes are preserved; only missing bridge ports get u*.
func bridgeVLANPortToken(mode PortMode) string {
	flags := ""
	if mode.Tagged {
		flags += "t"
	}
	if mode.PVID {
		flags += "*"
	}
	if flags == "" {
		flags = "u"
	}
	return mode.Port + ":" + flags
}

// PlanAPVLAN tags the VLAN on the AP's trunk ports and adds the address-less interface
// that an SSID will attach to in V5.
func PlanAPVLAN(ap *Input, name string, id int, ports map[string]bool, findings *[]Finding) Device {
	d := Device{DeviceID: ap.ID, DeviceName: ap.Name, Role: "access_point", Status: "ready", Summary: []string{}, Changes: []Change{}}
	add := func(text string) {
		*findings = append(*findings, Finding{Severity: "blocker", Code: "ap_plan", DeviceID: ap.ID, DeviceName: ap.Name, Text: text})
	}
	bridge := ap.Net.Bridge
	if bridge == "" {
		d.Status, d.Reason = "blocked", "No LAN bridge was found on this access point."
		add(d.Reason)
		return d
	}
	if len(ports) == 0 {
		d.Status, d.Reason = "blocked", "No wired trunk port was found on this access point."
		add(d.Reason)
		return d
	}
	if DeviceHasVLAN(ap.Net, id) {
		d.Status, d.Reason = "blocked", fmt.Sprintf("VLAN %d already exists on this access point.", id)
		add(d.Reason)
		return d
	}
	after := CloneUCI(ap.Cfg)
	PlanVLAN1(Target{Cfg: after, Net: ap.Net, Bridge: bridge, MAC: ap.MAC, Reserved: ap.Reserved}, &d)
	if d.Status == "blocked" {
		add(d.Reason)
		return d
	}
	section := FreeSectionName(after, "network", "vlan"+strconv.Itoa(id))
	AddSection(after, "network", section, "bridge-vlan", map[string]string{
		"device": bridge, "vlan": strconv.Itoa(id), "ports": taggedPorts(ports),
	})
	d.Summary = append(d.Summary, fmt.Sprintf("Tag VLAN %d on %s.", id, strings.Join(portNames(ports), ", ")))
	target := bridge + "." + strconv.Itoa(id)
	if SectionExists(after, "network", name) && after["network."+name] != "interface" {
		d.Status, d.Reason = "blocked", fmt.Sprintf("A network section named %q already exists on this access point.", name)
		add(d.Reason)
		return d
	}
	if iface, ok := FindInterface(after, name); ok {
		if after["network."+iface+".device"] != target {
			d.Status, d.Reason = "blocked", fmt.Sprintf("The interface %q already exists on this access point with a different device.", name)
			add(d.Reason)
			return d
		}
	} else {
		AddSection(after, "network", name, "interface", map[string]string{"proto": "none", "device": target})
		d.Summary = append(d.Summary, fmt.Sprintf("Add interface %s (no address; an SSID attaches in V5).", name))
	}
	d.Changes = ucicfg.Diff(ap.Cfg, after)
	if len(d.Changes) == 0 {
		d.Status = "unchanged"
	}
	return d
}

// planFirewall adds or reuses the zone, forwardings and the small set of service rules
// the preset needs. Existing rules and forwardings are never modified.
func planFirewall(after Config, fw FirewallInfo, p Preset, name string, opts FirewallOptions, d *Device) {
	zone := zoneForNetwork(fw, name)
	reuse := ""
	if zone != nil {
		for _, n := range zone.Networks {
			if n == name {
				reuse = zone.Section
			}
		}
	}
	if reuse == "" {
		section := FreeSectionName(after, "firewall", name)
		AddSection(after, "firewall", section, "zone", map[string]string{
			"name": name, "input": "REJECT", "output": "ACCEPT", "forward": "REJECT", "network": name,
		})
		d.Summary = append(d.Summary, fmt.Sprintf("Add firewall zone %s (input and forward rejected; router settings locked off).", name))
	}
	// The main LAN and Internet zones are found from the router's own firewall, not
	// assumed: a router may name them differently.
	addForwarding(after, fw, name, zoneOfNetwork(fw, "wan", "wan6"), p.Internet, d)
	if p.LANReaches {
		addForwarding(after, fw, zoneOfNetwork(fw, "lan"), name, true, d)
	}
	addRule(after, name+"_dhcp", map[string]string{"src": name, "proto": "udp", "dest_port": "67", "target": "ACCEPT"}, d,
		"Allow DHCP from the router.")
	addRule(after, name+"_dns", map[string]string{"src": name, "proto": "tcp udp", "dest_port": "53", "target": "ACCEPT"}, d,
		"Allow DNS from the router.")
	addRule(after, name+"_ntp", map[string]string{"src": name, "proto": "udp", "dest_port": "123", "target": "ACCEPT"}, d,
		"Allow NTP from the router.")
	addVLANServiceRules(after, name, "dns", opts.DNS, opts.Gateway, "tcp udp", d)
	addVLANServiceRules(after, name, "ntp", opts.NTP, opts.Gateway, "udp", d)
	addVLANServiceRules(after, name, "dhcp", opts.DHCP, opts.Gateway, "udp", d)
	if p.LANReach {
		// Never open the whole LAN: only the Home Assistant address, on the three ports
		// from the design's "Firewall rules per preset" table.
		if opts.HAIP != "" {
			for _, pin := range []struct{ name, port string }{{"mqtt", "1883"}, {"esphome", "6053"}, {"home_assistant", "8123"}} {
				addRule(after, name+"_ha_"+pin.name, map[string]string{
					"src": name, "dest_ip": opts.HAIP, "proto": "tcp", "dest_port": pin.port, "target": "ACCEPT",
				}, d, fmt.Sprintf("Allow %s to Home Assistant at %s (port %s).", pin.name, opts.HAIP, pin.port))
			}
		}
	}
	// Cameras always get the NVR pinhole when one is chosen. Custom gets it when its
	// "may reach chosen targets" choice is on, like Home Assistant above.
	if (p.Key == "cameras" || (p.Key == "custom" && p.LANReach)) && opts.NVRIP != "" {
		for _, port := range opts.NVRPorts {
			addRule(after, name+"_nvr_"+strconv.Itoa(port), map[string]string{
				"src": name, "dest_ip": opts.NVRIP, "proto": "tcp", "dest_port": strconv.Itoa(port), "target": "ACCEPT",
			}, d, fmt.Sprintf("Allow cameras to the NVR at %s (port %d).", opts.NVRIP, port))
		}
	}
	for i, e := range opts.Extra {
		addRule(after, name+"_pin_"+strconv.Itoa(i+1), map[string]string{
			"src": name, "dest_ip": e.Address, "proto": e.Proto, "dest_port": strconv.Itoa(e.Port), "target": "ACCEPT",
		}, d, fmt.Sprintf("Allow this network to %s (%s port %d).", e.Address, e.Proto, e.Port))
	}
}

// ExtraPinhole is one user-chosen LAN target for a new network.
type ExtraPinhole struct {
	Address string
	Port    int
	Proto   string
}

// parseVLANExtraPinholes reads "address:port[/tcp|udp]" entries, comma or newline
// separated. Empty is valid. Addresses must be private IPv4, so a typo cannot open a
// path to the Internet.
func parseVLANExtraPinholes(raw string) ([]ExtraPinhole, string) {
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' || r == ';' })
	var out []ExtraPinhole
	seen := map[string]bool{}
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		proto := "tcp"
		if i := strings.LastIndex(f, "/"); i >= 0 {
			proto = strings.ToLower(strings.TrimSpace(f[i+1:]))
			f = strings.TrimSpace(f[:i])
		}
		if proto != "tcp" && proto != "udp" {
			return nil, "own pinholes use tcp or udp, like 192.168.1.50:8123/tcp"
		}
		host, portText, ok := strings.Cut(f, ":")
		port, err := strconv.Atoi(strings.TrimSpace(portText))
		if !ok || err != nil || port < 1 || port > 65535 {
			return nil, "own pinholes look like 192.168.1.50:8123 or 192.168.1.50:5353/udp"
		}
		ip, msg := parseVLANAddress(host)
		if msg != "" || ip == "" {
			return nil, "own pinhole addresses must be private IPv4 addresses"
		}
		key := ip + ":" + portText + "/" + proto
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ExtraPinhole{Address: ip, Port: port, Proto: proto})
		if len(out) > 8 {
			return nil, "at most eight own pinholes"
		}
	}
	return out, ""
}

// zoneOfNetwork names the firewall zone that carries one of the given networks, falling
// back to the first network name (the OpenWrt default zone name).
func zoneOfNetwork(fw FirewallInfo, networks ...string) string {
	for _, n := range networks {
		for _, z := range fw.Zones {
			if containsToken(z.Networks, n) {
				return z.Name
			}
		}
	}
	return networks[0]
}

// addVLANServiceRules allows one user-run service server (DNS, NTP or DHCP) on its
// address and port. The router's own rule already covers the gateway, so it is skipped.
func addVLANServiceRules(after Config, name, kind string, targets []ServiceTarget, gateway, proto string, d *Device) {
	for i, t := range targets {
		if t.Address == gateway {
			continue
		}
		addRule(after, name+"_"+kind+"_"+strconv.Itoa(i), map[string]string{
			"src": name, "dest_ip": t.Address, "proto": proto, "dest_port": strconv.Itoa(t.Port), "target": "ACCEPT",
		}, d, fmt.Sprintf("Allow %s to %s at %s:%d.", kind, name, t.Address, t.Port))
	}
}

func zoneForNetwork(fw FirewallInfo, name string) *FirewallZone {
	for i := range fw.Zones {
		if fw.Zones[i].Name == name {
			return &fw.Zones[i]
		}
	}
	for i := range fw.Zones {
		if containsToken(fw.Zones[i].Networks, name) {
			return &fw.Zones[i]
		}
	}
	return nil
}

func addForwarding(after Config, fw FirewallInfo, src, dest string, want bool, d *Device) {
	if !want || fw.Forwardings[src+"\x00"+dest] {
		return
	}
	section := FreeSectionName(after, "firewall", "fwd_"+src+"_"+dest)
	AddSection(after, "firewall", section, "forwarding", map[string]string{"src": src, "dest": dest})
	d.Summary = append(d.Summary, fmt.Sprintf("Allow %s to reach %s.", src, dest))
}

func addRule(after Config, base string, options map[string]string, d *Device, summary string) {
	section := FreeSectionName(after, "firewall", base)
	if _, ok := options["target"]; !ok {
		options["target"] = "ACCEPT"
	}
	AddSection(after, "firewall", section, "rule", options)
	d.Summary = append(d.Summary, summary)
}

func FindInterface(cfg Config, name string) (string, bool) {
	if cfg["network."+name] == "interface" {
		return name, true
	}
	return "", false
}

func CloneUCI(cfg Config) Config {
	out := make(Config, len(cfg))
	for k, v := range cfg {
		out[k] = v
	}
	return out
}

func SectionExists(cfg Config, pkg, name string) bool {
	_, ok := cfg[pkg+"."+name]
	return ok
}

func FreeSectionName(cfg Config, pkg, base string) string {
	if !SectionExists(cfg, pkg, base) {
		return base
	}
	for i := 2; i < 100; i++ {
		name := base + "_" + strconv.Itoa(i)
		if !SectionExists(cfg, pkg, name) {
			return name
		}
	}
	return base + "_x"
}

func AddSection(cfg Config, pkg, name, typ string, options map[string]string) {
	cfg[pkg+"."+name] = typ
	keys := make([]string, 0, len(options))
	for k := range options {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		cfg[pkg+"."+name+"."+k] = options[k]
	}
}

func taggedPorts(ports map[string]bool) string {
	var names []string
	for name := range ports {
		names = append(names, name)
	}
	sort.Strings(names)
	tokens := make([]string, 0, len(names))
	for _, name := range names {
		tokens = append(tokens, name+":t")
	}
	return strings.Join(tokens, "\n")
}

func portNames(ports map[string]bool) []string {
	var names []string
	for name := range ports {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func prefixLen(n *net.IPNet) int {
	ones, _ := n.Mask.Size()
	return ones
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

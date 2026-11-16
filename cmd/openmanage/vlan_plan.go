package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// VLAN plan, phase V2 (plan.md Section 10, docs/vlans.md). Read-only: it reads
// every enrolled device live, works out what a new VLAN would need on each one, and
// returns a per-device diff plus the manual switch checklist. Nothing is written and
// nothing is stored. The apply phases (V4/V5) use the same shapes later.
//
// The plan is additive: the existing LAN, its subnet, DHCP, management address and
// SSIDs stay untouched. VLAN 1 is completed before a new VLAN is added, and a new
// interface is only ever created, never moved.

const (
	vlanPlanBodyLimit = 4 << 10
	vlanPlanTimeout   = 30 * time.Second
	vlanPlanOpTTL     = 10 * time.Second
)

var vlanNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,11}$`)

// vlanPreset is one starting point from the design. Overrides for internet and LAN
// reachability are accepted for the Custom preset (and any preset, for advanced use).
type vlanPreset struct {
	Key         string
	DefaultVLAN int
	DefaultName string
	Internet    bool
	LANReach    bool // the new network may start connections to the LAN
	LANReaches  bool // the LAN may reach the new network
	Isolation   bool
}

var vlanPresets = []vlanPreset{
	{Key: "guest", DefaultVLAN: 20, DefaultName: "guest", Internet: true, Isolation: true},
	{Key: "iot", DefaultVLAN: 30, DefaultName: "iot", Internet: true, LANReach: true, LANReaches: true},
	{Key: "cameras", DefaultVLAN: 40, DefaultName: "cameras", LANReaches: true},
	{Key: "custom", DefaultVLAN: 50, DefaultName: "custom"},
}

type vlanPlanRequest struct {
	Preset     string `json:"preset"`
	Name       string `json:"name,omitempty"`
	VLANID     *int   `json:"vlan_id,omitempty"`
	Subnet     string `json:"subnet,omitempty"`
	Internet   *bool  `json:"internet,omitempty"`
	LANReach   *bool  `json:"lan_reach,omitempty"`
	LANReaches *bool  `json:"lan_reaches,omitempty"`
	// Firewall pinhole targets, as in docs/vlans.md "Firewall rules per preset".
	HomeAssistantIP string              `json:"home_assistant_ip,omitempty"`
	NVRIP           string              `json:"nvr_ip,omitempty"`
	NVRPorts        string              `json:"nvr_ports,omitempty"`
	DNSServers      []vlanServiceTarget `json:"dns_servers,omitempty"`
	NTPServers      []vlanServiceTarget `json:"ntp_servers,omitempty"`
	DHCPServers     []vlanServiceTarget `json:"dhcp_servers,omitempty"`
}

// vlanServiceTarget is a user-run DNS, NTP or DHCP server. Port 0 means the protocol
// default (53, 123 or 67). The router stays the default when the list is empty.
type vlanServiceTarget struct {
	Address string `json:"address"`
	Port    int    `json:"port,omitempty"`
}

type vlanPlanFinding struct {
	Severity   string `json:"severity"` // blocker, warning, note
	Code       string `json:"code"`
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	Text       string `json:"text"`
}

type vlanPlanDevice struct {
	DeviceID   string         `json:"device_id"`
	DeviceName string         `json:"device_name"`
	Role       string         `json:"role"`
	Status     string         `json:"status"` // ready, unchanged, blocked
	Reason     string         `json:"reason,omitempty"`
	Summary    []string       `json:"summary"`
	Changes    []configChange `json:"changes"`
}

type vlanSwitchInstruction struct {
	DeviceID       string   `json:"device_id"`
	DeviceName     string   `json:"device_name"`
	RouterDeviceID string   `json:"router_device_id"`
	RouterName     string   `json:"router_name"`
	RouterPort     string   `json:"router_port,omitempty"`
	APPort         string   `json:"ap_port,omitempty"`
	VLANID         int      `json:"vlan_id"`
	Steps          []string `json:"steps"`
}

type vlanPlan struct {
	Preset    string                  `json:"preset"`
	Name      string                  `json:"name"`
	VLANID    int                     `json:"vlan_id"`
	Subnet    string                  `json:"subnet"`
	Gateway   string                  `json:"gateway"`
	AutoID    bool                    `json:"auto_id"`
	AutoNet   bool                    `json:"auto_subnet"`
	ReadOnly  bool                    `json:"read_only"`
	CheckedAt time.Time               `json:"checked_at"`
	Findings  []vlanPlanFinding       `json:"findings"`
	Devices   []vlanPlanDevice        `json:"devices"`
	Switches  []vlanSwitchInstruction `json:"switches"`
}

// vlanPlanInput is one device's live read: V1's observation and network parse plus
// the full configuration (for the diff and the firewall zones).
type vlanPlanInput struct {
	ID        string
	Name      string
	Address   string
	Role      string
	Reachable bool
	Reason    string
	Obs       vlanObservation
	Cfg       uciConfig
	Net       networkConfigInfo
	Firewall  firewallInfo
}

type firewallZone struct {
	Section  string
	Name     string
	Networks []string
}

type firewallInfo struct {
	Zones       []firewallZone
	Forwardings map[string]bool // "src\x00dest"
}

func parseFirewallConfig(cfg uciConfig) firewallInfo {
	fw := firewallInfo{Forwardings: map[string]bool{}}
	for _, sec := range uciSections(cfg, "firewall", "zone") {
		z := firewallZone{Section: sec, Name: cleanVLANValue(cfg["firewall."+sec+".name"])}
		z.Networks = uciTokens(cfg["firewall."+sec+".network"])
		fw.Zones = append(fw.Zones, z)
	}
	for _, sec := range uciSections(cfg, "firewall", "forwarding") {
		src := cleanVLANValue(cfg["firewall."+sec+".src"])
		dest := cleanVLANValue(cfg["firewall."+sec+".dest"])
		if src != "" && dest != "" {
			fw.Forwardings[src+"\x00"+dest] = true
		}
	}
	return fw
}

func findVLANPreset(key string) (vlanPreset, bool) {
	for _, p := range vlanPresets {
		if p.Key == key {
			return p, true
		}
	}
	return vlanPreset{}, false
}

// buildVLANPlan validates the request, suggests an id, name and subnet when they were
// not given, and builds the per-device plan. The returned message is a user-safe
// validation error; a plan with findings is still returned when the network itself is
// not ready.
func buildVLANPlan(devices []vlanPlanInput, req vlanPlanRequest, now time.Time) (vlanPlan, string) {
	preset, ok := findVLANPreset(req.Preset)
	if !ok {
		return vlanPlan{}, "preset must be guest, iot, cameras or custom"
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
		return vlanPlan{}, msg
	}
	nvrIP, msg := parseVLANAddress(req.NVRIP)
	if msg != "" {
		return vlanPlan{}, msg
	}
	nvrPorts, msg := parseVLANPortList(req.NVRPorts)
	if msg != "" {
		return vlanPlan{}, msg
	}
	dnsServers, msg := normalizeVLANServiceTargets(req.DNSServers, 53)
	if msg != "" {
		return vlanPlan{}, msg
	}
	ntpServers, msg := normalizeVLANServiceTargets(req.NTPServers, 123)
	if msg != "" {
		return vlanPlan{}, msg
	}
	dhcpServers, msg := normalizeVLANServiceTargets(req.DHCPServers, 67)
	if msg != "" {
		return vlanPlan{}, msg
	}
	plan := vlanPlan{
		Preset: preset.Key, ReadOnly: true, CheckedAt: now,
		Findings: []vlanPlanFinding{}, Devices: []vlanPlanDevice{}, Switches: []vlanSwitchInstruction{},
	}
	add := func(sev, code, id, name, text string) {
		if len(plan.Findings) >= 100 {
			return
		}
		plan.Findings = append(plan.Findings, vlanPlanFinding{Severity: sev, Code: code, DeviceID: id, DeviceName: name, Text: text})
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
	if preset.Key == "custom" && preset.LANReach && haIP == "" {
		add("note", "custom_lan", "", "", "LAN access is limited to pinholes; add the Home Assistant address to create them. The whole LAN is never opened.")
	}

	// V1 topology supplies readiness and the wired/wireless link verdicts.
	v1 := make([]vlanDeviceInput, len(devices))
	for i := range devices {
		v1[i] = vlanDeviceInput{
			ID: devices[i].ID, Name: devices[i].Name, Address: devices[i].Address, Role: devices[i].Role,
			Reachable: devices[i].Reachable, Reason: devices[i].Reason, Obs: devices[i].Obs, Cfg: devices[i].Net,
		}
	}
	top := buildVLANTopology(v1, now)
	status := map[string]vlanTopologyDevice{}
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

	var router *vlanPlanInput
	var aps []*vlanPlanInput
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
			if _, taken := findInterface(router.Cfg, name); !taken {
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
	if _, taken := findInterface(router.Cfg, name); taken && !autoName {
		add("blocker", "name_in_use", router.ID, router.Name, fmt.Sprintf("The network name %q is already used on the router.", name))
	}
	if _, taken := findInterface(router.Cfg, name); taken && autoName {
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
		if !validVLANID(id) {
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
			if len(vlanClashes(devices, vlanSubnetForID(candidate))) > 0 {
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
			if deviceHasVLAN(devices[i].Net, id) {
				add("blocker", "vlan_in_use", devices[i].ID, devices[i].Name, fmt.Sprintf("VLAN %d already exists on this device.", id))
			}
		}
	}

	var subnet *net.IPNet
	autoNet := strings.TrimSpace(req.Subnet) == ""
	if autoNet {
		subnet = vlanSubnetForID(id)
	} else {
		var msg string
		subnet, msg = parseVLANSubnet(req.Subnet)
		if msg != "" {
			return plan, msg
		}
	}
	plan.Subnet, plan.AutoNet = subnet.String(), autoNet
	plan.Gateway = firstHost(subnet)
	if len(vlanClashes(devices, subnet)) > 0 {
		for _, c := range vlanClashes(devices, subnet) {
			add("blocker", "subnet_clash", c.DeviceID, c.DeviceName, c.Text)
		}
	}

	if hasBlocker(plan.Findings) {
		return plan, ""
	}

	// MAC addresses and forwarding-table edges. Routers first, so their ARP table wins.
	macByAddress := map[string]string{}
	ordered := append([]vlanPlanInput(nil), devices...)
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
		deviceMAC[devices[i].ID] = macByAddress[devices[i].Address]
	}

	type planned struct {
		in   *vlanPlanInput
		role string
	}
	plannedDevices := []planned{{router, "router"}}
	apUplinks := map[string]string{}
	apRouterPorts := map[string]string{}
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
			add("blocker", "ap_path_unknown", ap.ID, ap.Name, "OpenManage could not match this access point to a port. Ping it once, then plan again.")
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
	fwOpts := vlanFirewallOptions{HAIP: haIP, NVRIP: nvrIP, NVRPorts: nvrPorts, DNS: dnsServers, NTP: ntpServers, DHCP: dhcpServers, Gateway: firstHost(subnet)}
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
		apPlan := planAPVLAN(ap, name, id, tagged[ap.ID], &plan.Findings)
		plan.Devices = append(plan.Devices, apPlan)
		if apPlan.Status == "blocked" {
			continue
		}
		steps := []string{
			fmt.Sprintf("On %s, port %s: VLAN 1 untagged, VLAN %d tagged.", router.Name, apRouterPorts[ap.ID], id),
			fmt.Sprintf("On %s, port %s: VLAN 1 untagged, VLAN %d tagged.", ap.Name, apUplinks[ap.ID], id),
			"If a managed switch sits between them, set VLAN " + strconv.Itoa(id) + " tagged on its port to the router and its port to the AP, and keep VLAN 1 untagged.",
			"If the switch offers Access, Trunk and Hybrid port modes, use Hybrid, or a trunk that keeps VLAN 1 untagged as its native VLAN. A Trunk mode that tags VLAN 1 cuts management.",
			"An unmanaged switch normally passes tagged frames; the tagged-path test (V3) proves it per access point.",
		}
		plan.Switches = append(plan.Switches, vlanSwitchInstruction{
			DeviceID: ap.ID, DeviceName: ap.Name, RouterDeviceID: router.ID, RouterName: router.Name,
			RouterPort: apRouterPorts[ap.ID], APPort: apUplinks[ap.ID], VLANID: id, Steps: steps,
		})
	}
	plan.Findings = append(plan.Findings, vlanPlanFinding{
		Severity: "note", Code: "ssid_not_planned",
		Text: "SSIDs and passphrases are not part of this plan. They are added only in V4/V5, and existing SSIDs are never changed.",
	})
	return plan, ""
}

func hasBlocker(findings []vlanPlanFinding) bool {
	for _, f := range findings {
		if f.Severity == "blocker" {
			return true
		}
	}
	return false
}

// existingGuestNetwork names an interface starting with guest on the router, so the plan
// can leave it alone and say so.
func existingGuestNetwork(router *vlanPlanInput) string {
	for _, iface := range router.Net.Networks {
		if strings.HasPrefix(iface.Name, "guest") {
			return iface.Name
		}
	}
	return ""
}

func deviceHasVLAN(netInfo networkConfigInfo, id int) bool {
	for _, v := range netInfo.VLANs {
		if v.ID == id {
			return true
		}
	}
	return false
}

type vlanClash struct {
	DeviceID, DeviceName, Text string
}

// vlanClashes compares the candidate subnet with every static interface subnet and
// every live route on every device. WAN and VPN routes are covered by the route table.
func vlanClashes(devices []vlanPlanInput, candidate *net.IPNet) []vlanClash {
	var out []vlanClash
	for i := range devices {
		if !devices[i].Reachable {
			continue
		}
		for _, s := range ipamSubnets(devices[i].Cfg) {
			n, msg := parseVLANSubnet(s.CIDR)
			if msg != "" || !networksOverlap(candidate, n) {
				continue
			}
			out = append(out, vlanClash{devices[i].ID, devices[i].Name,
				fmt.Sprintf("%s on %s (%s) already uses %s.", s.Interface, devices[i].Name, s.Router, s.CIDR)})
		}
		for _, raw := range devices[i].Obs.Routes {
			_, n, err := net.ParseCIDR(raw)
			if err != nil || !networksOverlap(candidate, n) {
				continue
			}
			out = append(out, vlanClash{devices[i].ID, devices[i].Name,
				fmt.Sprintf("A live route on %s already covers %s.", devices[i].Name, n.String())})
		}
	}
	return out
}

func networksOverlap(a, b *net.IPNet) bool {
	return a.Contains(b.IP) || b.Contains(a.IP)
}

// vlanSubnetForID keeps the design's 192.168.<id>.0/24 suggestion and falls back to
// 10.x.y.0/24 for ids above 255.
func vlanSubnetForID(id int) *net.IPNet {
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
func normalizeVLANServiceTargets(in []vlanServiceTarget, defaultPort int) ([]vlanServiceTarget, string) {
	if len(in) == 0 {
		return nil, ""
	}
	if len(in) > 8 {
		return nil, "a service may have at most eight servers"
	}
	seen := map[string]bool{}
	out := make([]vlanServiceTarget, 0, len(in))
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
		out = append(out, vlanServiceTarget{Address: ip, Port: port})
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

func firstHost(n *net.IPNet) string {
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

func dhcpPool(n *net.IPNet) (start, limit int) {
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

// zoneBlocksValue reports whether a zone input/forward policy blocks new connections.
// An empty value uses the OpenWrt default (REJECT); REJECT and DROP are both safe.
func zoneBlocksValue(v string) bool {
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
// vlanFirewallOptions carries the user's pinhole and service-server choices into the
// firewall plan. Empty lists keep the router defaults.
type vlanFirewallOptions struct {
	HAIP     string
	NVRIP    string
	NVRPorts []int
	DNS      []vlanServiceTarget
	NTP      []vlanServiceTarget
	DHCP     []vlanServiceTarget
	Gateway  string
}

func planRouterVLAN(router *vlanPlanInput, p vlanPreset, name string, id int, subnet *net.IPNet, ports map[string]bool, routerOnly bool, opts vlanFirewallOptions, findings *[]vlanPlanFinding) (vlanPlanDevice, bool) {
	d := vlanPlanDevice{DeviceID: router.ID, DeviceName: router.Name, Role: "router", Status: "ready", Summary: []string{}, Changes: []configChange{}}
	after := cloneUCI(router.Cfg)
	before := router.Cfg
	add := func(sev, code, text string) {
		*findings = append(*findings, vlanPlanFinding{Severity: sev, Code: code, DeviceID: router.ID, DeviceName: router.Name, Text: text})
	}
	block := func(text string) (vlanPlanDevice, bool) {
		d.Status, d.Reason = "blocked", text
		add("blocker", "router_plan", text)
		return d, false
	}

	bridge := router.Net.Bridge
	if bridge == "" {
		return block("No LAN bridge was found on the router.")
	}
	interfaceDevice := bridge
	if !routerOnly {
		if len(ports) == 0 {
			return block("No trunk port to an access point was found on the router.")
		}
		planVLAN1(vlanPlanTarget{cfg: after, net: router.Net, bridge: bridge}, &d)
		section := freeSectionName(after, "network", "vlan"+strconv.Itoa(id))
		addSection(after, "network", section, "bridge-vlan", map[string]string{
			"device": bridge, "vlan": strconv.Itoa(id), "ports": taggedPorts(ports),
		})
		d.Summary = append(d.Summary, fmt.Sprintf("Add bridge VLAN %d tagged on %s.", id, strings.Join(portNames(ports), ", ")))
		interfaceDevice = bridge + "." + strconv.Itoa(id)
	} else {
		dev := freeSectionName(after, "network", "dev_"+name)
		addSection(after, "network", dev, "device", map[string]string{"name": "br-" + name, "type": "bridge"})
		d.Summary = append(d.Summary, fmt.Sprintf("Create a separate bridge br-%s (no port is moved).", name))
		interfaceDevice = "br-" + name
	}

	if sectionExists(after, "network", name) && after["network."+name] != "interface" {
		return block(fmt.Sprintf("A network section named %q already exists on the router.", name))
	}
	if iface, ok := findInterface(after, name); ok {
		if after["network."+iface+".device"] != interfaceDevice {
			return block(fmt.Sprintf("The interface %q already exists on the router with a different device.", name))
		}
	} else {
		addSection(after, "network", name, "interface", map[string]string{
			"proto": "static", "device": interfaceDevice, "ipaddr": firstHost(subnet), "netmask": netmaskString(subnet.Mask),
			"ip6assign": "0",
		})
		d.Summary = append(d.Summary, fmt.Sprintf("Add interface %s at %s/%d.", name, firstHost(subnet), prefixLen(subnet)))
	}

	if sectionExists(after, "dhcp", name) {
		return block(fmt.Sprintf("The DHCP section %q already exists on the router.", name))
	}
	if z := zoneForNetwork(router.Firewall, name); z != nil && !containsToken(z.Networks, name) {
		return block(fmt.Sprintf("A firewall zone named %q already exists for another network.", name))
	} else if z != nil {
		// Reusing a zone is only safe when it still locks the router settings. An omitted
		// input/forward uses the OpenWrt default (REJECT); REJECT and DROP both block.
		sec := z.Section
		if !zoneBlocksValue(router.Cfg["firewall."+sec+".input"]) || !zoneBlocksValue(router.Cfg["firewall."+sec+".forward"]) {
			return block(fmt.Sprintf("The existing firewall zone %q does not block input and forwarding; change it before adding this network.", name))
		}
	}
	start, limit := dhcpPool(subnet)
	addSection(after, "dhcp", name, "dhcp", map[string]string{
		"interface": name, "start": strconv.Itoa(start), "limit": strconv.Itoa(limit), "leasetime": "12h",
	})
	d.Summary = append(d.Summary, fmt.Sprintf("Add DHCP pool for %s (start +%d, %d addresses).", name, start, limit))

	planFirewall(after, router.Firewall, p, name, opts, &d)

	d.Changes = diffUCI(before, after)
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

type vlanPlanTarget struct {
	cfg    uciConfig
	net    networkConfigInfo
	bridge string
}

// planVLAN1 completes VLAN 1 untagged and PVID on every bridge port. A fresh DSA
// bridge has no explicit VLAN sections, so this is usually an addition.
func planVLAN1(t vlanPlanTarget, d *vlanPlanDevice) {
	if len(t.net.BridgePorts) == 0 {
		return
	}
	existing := ""
	for _, sec := range uciSections(t.cfg, "network", "bridge-vlan") {
		if t.cfg["network."+sec+".vlan"] == "1" && t.cfg["network."+sec+".device"] == t.bridge {
			existing = sec
			break
		}
	}
	byPort := map[string]string{}
	if existing != "" {
		for _, mode := range parseBridgeVLANPorts(t.cfg["network."+existing+".ports"]) {
			byPort[mode.Port] = bridgeVLANPortToken(mode)
		}
	}
	for _, port := range t.net.BridgePorts {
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
		moved := moveBareBridgeInterfaces(t.cfg, t.bridge)
		section := freeSectionName(t.cfg, "network", "vlan1")
		addSection(t.cfg, "network", section, "bridge-vlan", map[string]string{
			"device": t.bridge, "vlan": "1", "ports": want,
		})
		d.Summary = append(d.Summary, "Add VLAN 1 untagged (PVID) on every bridge port.")
		if len(moved) > 0 {
			d.Summary = append(d.Summary, fmt.Sprintf("Move %s to %s.1 (same address; needed once VLAN filtering is on).", strings.Join(moved, ", "), t.bridge))
		}
		return
	}
	if t.cfg["network."+existing+".ports"] != want {
		t.cfg["network."+existing+".ports"] = want
		d.Summary = append(d.Summary, "Complete VLAN 1 on every bridge port (existing port modes are kept).")
	}
}

// bridgeHasVLANSections reports whether any bridge-vlan section targets the bridge.
func bridgeHasVLANSections(cfg uciConfig, bridge string) bool {
	for _, sec := range uciSections(cfg, "network", "bridge-vlan") {
		if cfg["network."+sec+".device"] == bridge {
			return true
		}
	}
	return false
}

// bareBridgeInterfaces lists enabled, addressed interface sections whose device (or legacy
// ifname) is the bare bridge. A proto-none or disabled interface holds no address, so moving
// it would change nothing; the discovery warning skips the same set.
func bareBridgeInterfaces(cfg uciConfig, bridge string) []string {
	var out []string
	for _, sec := range uciSections(cfg, "network", "interface") {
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
func moveBareBridgeInterfaces(cfg uciConfig, bridge string) []string {
	if bridge == "" || bridgeHasVLANSections(cfg, bridge) {
		return nil
	}
	moved := bareBridgeInterfaces(cfg, bridge)
	for _, sec := range moved {
		cfg["network."+sec+".device"] = bridge + ".1"
		if cfg["network."+sec+".ifname"] == bridge {
			delete(cfg, "network."+sec+".ifname")
		}
	}
	return moved
}

// bridgeVLANPortToken rewrites one parsed port mode without changing its tagged/PVID
// flags. Existing VLAN 1 modes are preserved; only missing bridge ports get u*.
func bridgeVLANPortToken(mode vlanPortMode) string {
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

// planAPVLAN tags the VLAN on the AP's trunk ports and adds the address-less interface
// that an SSID will attach to in V5.
func planAPVLAN(ap *vlanPlanInput, name string, id int, ports map[string]bool, findings *[]vlanPlanFinding) vlanPlanDevice {
	d := vlanPlanDevice{DeviceID: ap.ID, DeviceName: ap.Name, Role: "access_point", Status: "ready", Summary: []string{}, Changes: []configChange{}}
	add := func(text string) {
		*findings = append(*findings, vlanPlanFinding{Severity: "blocker", Code: "ap_plan", DeviceID: ap.ID, DeviceName: ap.Name, Text: text})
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
	if deviceHasVLAN(ap.Net, id) {
		d.Status, d.Reason = "blocked", fmt.Sprintf("VLAN %d already exists on this access point.", id)
		add(d.Reason)
		return d
	}
	after := cloneUCI(ap.Cfg)
	planVLAN1(vlanPlanTarget{cfg: after, net: ap.Net, bridge: bridge}, &d)
	section := freeSectionName(after, "network", "vlan"+strconv.Itoa(id))
	addSection(after, "network", section, "bridge-vlan", map[string]string{
		"device": bridge, "vlan": strconv.Itoa(id), "ports": taggedPorts(ports),
	})
	d.Summary = append(d.Summary, fmt.Sprintf("Tag VLAN %d on %s.", id, strings.Join(portNames(ports), ", ")))
	target := bridge + "." + strconv.Itoa(id)
	if sectionExists(after, "network", name) && after["network."+name] != "interface" {
		d.Status, d.Reason = "blocked", fmt.Sprintf("A network section named %q already exists on this access point.", name)
		add(d.Reason)
		return d
	}
	if iface, ok := findInterface(after, name); ok {
		if after["network."+iface+".device"] != target {
			d.Status, d.Reason = "blocked", fmt.Sprintf("The interface %q already exists on this access point with a different device.", name)
			add(d.Reason)
			return d
		}
	} else {
		addSection(after, "network", name, "interface", map[string]string{"proto": "none", "device": target})
		d.Summary = append(d.Summary, fmt.Sprintf("Add interface %s (no address; an SSID attaches in V5).", name))
	}
	d.Changes = diffUCI(ap.Cfg, after)
	if len(d.Changes) == 0 {
		d.Status = "unchanged"
	}
	return d
}

// planFirewall adds or reuses the zone, forwardings and the small set of service rules
// the preset needs. Existing rules and forwardings are never modified.
func planFirewall(after uciConfig, fw firewallInfo, p vlanPreset, name string, opts vlanFirewallOptions, d *vlanPlanDevice) {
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
		section := freeSectionName(after, "firewall", name)
		addSection(after, "firewall", section, "zone", map[string]string{
			"name": name, "input": "REJECT", "output": "ACCEPT", "forward": "REJECT", "network": name,
		})
		d.Summary = append(d.Summary, fmt.Sprintf("Add firewall zone %s (input and forward rejected; router settings locked off).", name))
	}
	addForwarding(after, fw, name, "wan", p.Internet, d)
	if p.LANReaches {
		addForwarding(after, fw, "lan", name, true, d)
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
	if p.Key == "cameras" && opts.NVRIP != "" {
		for _, port := range opts.NVRPorts {
			addRule(after, name+"_nvr_"+strconv.Itoa(port), map[string]string{
				"src": name, "dest_ip": opts.NVRIP, "proto": "tcp", "dest_port": strconv.Itoa(port), "target": "ACCEPT",
			}, d, fmt.Sprintf("Allow cameras to the NVR at %s (port %d).", opts.NVRIP, port))
		}
	}
}

// addVLANServiceRules allows one user-run service server (DNS, NTP or DHCP) on its
// address and port. The router's own rule already covers the gateway, so it is skipped.
func addVLANServiceRules(after uciConfig, name, kind string, targets []vlanServiceTarget, gateway, proto string, d *vlanPlanDevice) {
	for i, t := range targets {
		if t.Address == gateway {
			continue
		}
		addRule(after, name+"_"+kind+"_"+strconv.Itoa(i), map[string]string{
			"src": name, "dest_ip": t.Address, "proto": proto, "dest_port": strconv.Itoa(t.Port), "target": "ACCEPT",
		}, d, fmt.Sprintf("Allow %s to %s at %s:%d.", kind, name, t.Address, t.Port))
	}
}

func zoneForNetwork(fw firewallInfo, name string) *firewallZone {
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

func addForwarding(after uciConfig, fw firewallInfo, src, dest string, want bool, d *vlanPlanDevice) {
	if !want || fw.Forwardings[src+"\x00"+dest] {
		return
	}
	section := freeSectionName(after, "firewall", "fwd_"+src+"_"+dest)
	addSection(after, "firewall", section, "forwarding", map[string]string{"src": src, "dest": dest})
	d.Summary = append(d.Summary, fmt.Sprintf("Allow %s to reach %s.", src, dest))
}

func addRule(after uciConfig, base string, options map[string]string, d *vlanPlanDevice, summary string) {
	section := freeSectionName(after, "firewall", base)
	options["target"] = "ACCEPT"
	addSection(after, "firewall", section, "rule", options)
	d.Summary = append(d.Summary, summary)
}

func findInterface(cfg uciConfig, name string) (string, bool) {
	if cfg["network."+name] == "interface" {
		return name, true
	}
	return "", false
}

func cloneUCI(cfg uciConfig) uciConfig {
	out := make(uciConfig, len(cfg))
	for k, v := range cfg {
		out[k] = v
	}
	return out
}

func sectionExists(cfg uciConfig, pkg, name string) bool {
	_, ok := cfg[pkg+"."+name]
	return ok
}

func freeSectionName(cfg uciConfig, pkg, base string) string {
	if !sectionExists(cfg, pkg, base) {
		return base
	}
	for i := 2; i < 100; i++ {
		name := base + "_" + strconv.Itoa(i)
		if !sectionExists(cfg, pkg, name) {
			return name
		}
	}
	return base + "_x"
}

func addSection(cfg uciConfig, pkg, name, typ string, options map[string]string) {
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

// readVLANPlanDevices reads at most three devices at a time.
func (a *app) readVLANPlanDevices(ctx context.Context, devices []vlanPlanInput) []vlanPlanInput {
	out := append([]vlanPlanInput(nil), devices...)
	const workers = 3
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i := range out {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			out[i] = a.readVLANPlanDevice(ctx, out[i])
		}()
	}
	wg.Wait()
	return out
}

func (a *app) readVLANPlanDevice(ctx context.Context, in vlanPlanInput) vlanPlanInput {
	target, err := a.loadDeviceTarget(ctx, in.ID)
	if err != nil {
		in.Reason = vlanReasonNoSSH
		return in
	}
	session, err := openDeviceSession(ctx, target, vlanPlanOpTTL)
	if err != nil {
		in.Reason = vlanReasonNoSSH
		return in
	}
	defer session.Close()
	obs := session.run(vlanObservationOperation)
	export := session.run(withTimeout(vlanPlanOpTTL, settingsExportOperation))
	if obs.Status != "ok" || export.Status != "ok" {
		in.Reason = vlanReasonUnread
		return in
	}
	a.ingestLiveExport(ctx, ingestSourceRefresh, in.ID, "", false, export.Output)
	cfg, err := parseUCIExport(export.Output)
	if err != nil {
		in.Reason = vlanReasonUnread
		return in
	}
	in.Obs = parseVLANObservation(obs.Output)
	a.ingestPortObservation(ctx, ingestSourceRefresh, in.ID, in.Obs)
	in.Cfg = cfg
	in.Net = parseNetworkConfig(cfg)
	in.Firewall = parseFirewallConfig(cfg)
	in.Reachable = true
	return in
}

// loadVLANPlanInputs lists enrolled devices with a credential. The caller reads them
// live. Returned status is 0 on success.
func (a *app) loadVLANPlanInputs(ctx context.Context) ([]vlanPlanInput, int, string) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, d.address, d.role
		FROM devices d JOIN device_credentials c ON c.device_id=d.id
		ORDER BY d.name`)
	if err != nil {
		return nil, http.StatusInternalServerError, "could not load devices"
	}
	defer rows.Close()
	var devices []vlanPlanInput
	for rows.Next() {
		var d vlanPlanInput
		if err := rows.Scan(&d.ID, &d.Name, &d.Address, &d.Role); err != nil {
			return nil, http.StatusInternalServerError, "could not read devices"
		}
		devices = append(devices, d)
	}
	if rows.Err() != nil {
		return nil, http.StatusInternalServerError, "could not read devices"
	}
	if len(devices) > vlanMaxDevices {
		devices = devices[:vlanMaxDevices]
	}
	return devices, 0, ""
}

// postVLANPlan serves POST /api/network/vlan-plan. Admin only: it reads the full UCI
// export, which can contain WireGuard and Wi-Fi keys. Nothing is stored or written.
func (a *app) postVLANPlan(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation}) {
		return
	}
	var in vlanPlanRequest
	if err := decodeJSONBody(w, r, vlanPlanBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid plan request")
		return
	}
	devices, status, msg := a.loadVLANPlanInputs(r.Context())
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), vlanPlanTimeout)
	defer cancel()
	devices = a.readVLANPlanDevices(ctx, devices)
	plan, msg := buildVLANPlan(devices, in, time.Now().UTC())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

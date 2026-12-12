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

	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
	"github.com/NishantJh/OpenManage/cmd/openmanage/vlanplan"
)

// VLAN discovery, phase V1 (plan.md Section 10, docs/vlans.md). Read-only: each
// enrolled device is asked for the state of its network ports and for `uci export
// network`. Nothing is stored and nothing on a device is changed. The result tells the
// wizard which devices can carry a VLAN, which switch model each one has, which VLANs
// already exist, and which port each access point is plugged into.
//
// The operation prints fixed lines only: `release VERSION`, `kind NAME KIND`,
// `link NAME STATE SPEED`, `neigh IP MAC`, and the bridge forwarding rows that
// parsePortClients already reads (usage_ports.go). No package is needed and no name or
// address is sent to the device.

const (
	vlanReadTimeout   = 20 * time.Second
	vlanOperationTTL  = 10 * time.Second
	vlanMaxPorts      = 64
	vlanMaxVLANs      = 64
	vlanMaxNetworks   = 64
	vlanMaxDevices    = 64
	vlanOutputLimit   = 64 << 10
	vlanReasonUnread  = "OpenManage could not read the network configuration over SSH."
	vlanReasonNoSSH   = "No verified SSH connection could be opened."
	vlanReasonOld     = "OpenWrt 22.03 or older is not supported. Update the firmware first (pillar 2)."
	vlanReasonSw      = "Devices with a swconfig switch are not supported yet (planned V8)."
	vlanReasonNoLAN   = "No LAN bridge or switch was found in the network configuration."
	vlanReasonUnknown = "The OpenWrt version could not be read; VLAN support assumes 23.05 or newer."
)

// vlanObservationOperation reads only sysfs, /proc/net/arp and the bridge forwarding
// table. Port names come from the kernel, not from the browser.
var vlanObservationOperation = withVLANOutput(withTimeout(vlanOperationTTL, readOperation("vlan_observation", "Network ports and neighbours",
	`grep -m1 '^DISTRIB_RELEASE=' /etc/openwrt_release 2>/dev/null | cut -d= -f2- | tr -d "'" | sed 's/^/release /'; `+
		`for d in /sys/class/net/*; do n=${d##*/}; [ "$n" = lo ] && continue; `+
		`if [ -e "$d/dsa/tagging" ]; then k=conduit; `+
		`elif [ -e "$d/wireless" ] || [ -e "$d/phy80211" ]; then k=wifi; `+
		`elif [ -d "$d/bridge" ]; then k=bridge; else k=ethernet; fi; `+
		`echo "kind $n $k"; `+
		`st=$(cat "$d/operstate" 2>/dev/null); sp=$(cat "$d/speed" 2>/dev/null); `+
		`echo "link $n ${st:-unknown} ${sp:-0}"; done; `+
		`awk 'NR>1 && $4 ~ /:/ && $4 != "00:00:00:00:00:00" {print "neigh", $1, $4}' /proc/net/arp 2>/dev/null; `+
		`ip -4 route show 2>/dev/null | awk '{print "route", $1}'; `+
		portClientsScript+`true`)))

// withVLANOutput raises the output limit: the bridge forwarding rows (up to 256 per
// bridge, about 45 bytes each) would exceed the default 8 KiB and fail the whole read.
func withVLANOutput(op operation) operation {
	op.OutputLimit = vlanOutputLimit
	return op
}

type vlanLinkState = vlanplan.LinkState
type vlanObservation = vlanplan.Observation

var (
	vlanReleasePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)
	vlanPortKind       = map[string]bool{"conduit": true, "wifi": true, "bridge": true, "ethernet": true}
)

// parseVLANObservation reads the operation's output. Unknown or malformed lines are
// skipped, so odd firmware cannot fail the page.
func parseVLANObservation(output string) vlanObservation {
	obs := vlanObservation{
		Kinds: map[string]string{}, Links: map[string]vlanLinkState{}, MemberBridge: map[string]string{},
		Neighbours: map[string]string{}, FDB: map[string]string{},
	}
	for _, line := range strings.Split(output, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch {
		case len(f) == 2 && f[0] == "release" && vlanReleasePattern.MatchString(f[1]):
			obs.Release = f[1]
		case len(f) == 4 && f[0] == "brport" && usageIfaceName.MatchString(f[2]) && fdbBridgeName.MatchString(f[1]):
			obs.MemberBridge[f[2]] = f[1]
		case len(f) == 3 && f[0] == "kind" && usageIfaceName.MatchString(f[1]) && vlanPortKind[f[2]]:
			obs.Kinds[f[1]] = f[2]
		case len(f) == 4 && f[0] == "link" && usageIfaceName.MatchString(f[1]):
			speed, err := strconv.Atoi(f[3])
			if err != nil || speed < 0 || speed > 1000000 {
				speed = 0
			}
			obs.Links[f[1]] = vlanLinkState{Up: f[2] == "up", SpeedMbps: speed}
		case len(f) == 3 && f[0] == "neigh":
			if ip := net.ParseIP(f[1]); ip == nil || ip.To4() == nil {
				continue
			}
			if mac, ok := normalizeMAC(f[2]); ok && mac != "00:00:00:00:00:00" {
				obs.Neighbours[f[1]] = mac
			}
		case len(f) == 2 && f[0] == "route":
			if _, n, err := net.ParseCIDR(f[1]); err == nil && n.IP.To4() != nil {
				obs.Routes = append(obs.Routes, n.String())
			}
		}
	}
	obs.Routes = uniqueSorted(obs.Routes)
	// The forwarding table comes from the same rows the Usage page reads. Invert
	// port -> MACs into MAC -> port, skipping conduit ports and preferring ethernet
	// over wifi (then name order) so a duplicate MAC is deterministic.
	ports := parsePortClients(output)
	names := make([]string, 0, len(ports))
	for name := range ports {
		if obs.Kinds[name] == "conduit" {
			continue
		}
		names = append(names, name)
	}
	portPriority := func(name string) int {
		switch obs.Kinds[name] {
		case "ethernet":
			return 0
		case "wifi":
			return 2
		default:
			return 1
		}
	}
	sort.Slice(names, func(i, j int) bool {
		pi, pj := portPriority(names[i]), portPriority(names[j])
		if pi != pj {
			return pi < pj
		}
		return names[i] < names[j]
	})
	for _, name := range names {
		for _, mac := range ports[name] {
			if _, seen := obs.FDB[mac]; !seen {
				obs.FDB[mac] = name
			}
		}
	}
	return obs
}

type vlanPortMode = vlanplan.PortMode

// vlanPortVLAN is the same membership seen from a port, with the VLAN id first.
type vlanPortVLAN struct {
	ID     int  `json:"id"`
	Tagged bool `json:"tagged"`
	PVID   bool `json:"pvid"`
}

type deviceVLAN = vlanplan.VLAN
type vlanNetwork = vlanplan.Network
type networkConfigInfo = vlanplan.NetworkInfo

// parseNetworkConfig reads network interfaces, the LAN bridge and any existing VLANs.
// DSA and swconfig store VLANs in different section types; both are reported so the UI
// can explain what exists even on unsupported hardware.
func parseNetworkConfig(cfg uciConfig) networkConfigInfo {
	var info networkConfigInfo
	types := map[string]string{}
	for path, value := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) == 2 && parts[0] == "network" {
			types[parts[1]] = value
		}
	}
	for _, typ := range types {
		switch typ {
		case "switch", "switch_vlan":
			info.Swconfig = true
		}
	}
	for name, typ := range types {
		switch typ {
		case "bridge-vlan":
			info.HasVLANS = true
			vlanID, err := strconv.Atoi(strings.TrimSpace(cfg["network."+name+".vlan"]))
			if err != nil || !validVLANID(vlanID) {
				continue
			}
			v := deviceVLAN{ID: vlanID, Device: cleanVLANValue(cfg["network."+name+".device"])}
			v.Ports = parseBridgeVLANPorts(cfg["network."+name+".ports"])
			info.VLANs = append(info.VLANs, v)
		case "switch_vlan":
			info.HasVLANS = true
			vlanID, err := strconv.Atoi(strings.TrimSpace(cfg["network."+name+".vlan"]))
			if err != nil || !validVLANID(vlanID) {
				continue
			}
			v := deviceVLAN{ID: vlanID, Device: cleanVLANValue(cfg["network."+name+".device"])}
			v.Ports = parseSwitchVLANPorts(cfg["network."+name+".ports"])
			info.VLANs = append(info.VLANs, v)
		}
	}
	bridgePorts := map[string][]string{}
	for name, typ := range types {
		switch typ {
		case "device":
			if cfg["network."+name+".type"] != "bridge" {
				continue
			}
			if br := cleanVLANValue(cfg["network."+name+".name"]); br != "" {
				bridgePorts[br] = append(bridgePorts[br], uciTokens(cfg["network."+name+".ports"])...)
			}
		case "interface":
			proto := cfg["network."+name+".proto"]
			if proto == "" {
				proto = "none"
			}
			device := cleanVLANValue(firstNonEmpty(cfg["network."+name+".device"], cfg["network."+name+".ifname"]))
			if name == "loopback" || device == "lo" {
				continue // not a VLAN candidate
			}
			iface := vlanNetwork{
				Name: name, Proto: cleanVLANValue(proto),
				Device:   device,
				Disabled: cfg["network."+name+".disabled"] == "1",
			}
			info.Networks = append(info.Networks, iface)
		}
	}
	bridgeNames := make([]string, 0, len(bridgePorts))
	for br := range bridgePorts {
		bridgeNames = append(bridgeNames, br)
	}
	sort.Strings(bridgeNames)
	sort.Slice(info.VLANs, func(i, j int) bool { return info.VLANs[i].ID < info.VLANs[j].ID })
	info.Bridge = pickBridge(bridgeNames, info.VLANs)

	// Start from the widest port list the chosen bridge may carry: its own members,
	// then every port named by a VLAN definition on that bridge.
	info.BridgePorts = append([]string(nil), bridgePorts[info.Bridge]...)
	for _, v := range info.VLANs {
		if !vlanOnBridge(v, info.Bridge) {
			continue
		}
		for _, p := range v.Ports {
			info.BridgePorts = append(info.BridgePorts, p.Port)
		}
	}
	info.BridgePorts = uniqueSorted(info.BridgePorts)
	sort.Slice(info.VLANs, func(i, j int) bool { return info.VLANs[i].ID < info.VLANs[j].ID })
	sort.Slice(info.Networks, func(i, j int) bool { return info.Networks[i].Name < info.Networks[j].Name })
	return info
}

// pickBridge chooses the LAN bridge when a device has more than one: br-lan (the
// management bridge) when present, else the bridge a VLAN section names, else the first
// name in order. A VLAN on another bridge such as br-guest must not take the LAN role.
func pickBridge(names []string, vlans []deviceVLAN) string {
	if len(names) == 0 {
		return ""
	}
	known := map[string]bool{}
	for _, n := range names {
		known[n] = true
	}
	for _, n := range names {
		if n == "br-lan" {
			return n
		}
	}
	for _, v := range vlans {
		if v.Device != "" && known[v.Device] {
			return v.Device
		}
	}
	return names[0]
}

// parseSwitchVLANPorts reads swconfig switch_vlan ports ("0 1 2 5t").
func parseSwitchVLANPorts(value string) []vlanPortMode {
	var out []vlanPortMode
	for _, token := range uciTokens(value) {
		tagged := strings.HasSuffix(token, "t")
		port := strings.TrimSuffix(token, "t")
		if !usageIfaceName.MatchString(port) {
			continue
		}
		out = append(out, vlanPortMode{Port: port, Tagged: tagged})
	}
	return sortPortModes(out)
}

func sortPortModes(in []vlanPortMode) []vlanPortMode {
	sort.Slice(in, func(i, j int) bool { return in[i].Port < in[j].Port })
	return in
}

// uciTokens splits a UCI list value, which parseUCIExport joins with newlines, and
// accepts whitespace too.
func uciTokens(value string) []string {
	return ucicfg.Tokens(value)
}

func cleanVLANValue(s string) string {
	return ucicfg.CleanValue(s)
}

func uniqueSorted(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

// API types. Only the parsed, bounded data leaves the server.

type vlanTopologyPort struct {
	Name      string         `json:"name"`
	Kind      string         `json:"kind"`
	Present   bool           `json:"present"`
	Up        bool           `json:"up"`
	SpeedMbps int            `json:"speed_mbps,omitempty"`
	VLANs     []vlanPortVLAN `json:"vlans,omitempty"`
	Label     string         `json:"label,omitempty"` // optional human note ("Living room TV")
}

type vlanTopologyDevice struct {
	DeviceID        string             `json:"device_id"`
	DeviceName      string             `json:"device_name"`
	Address         string             `json:"address"`
	Role            string             `json:"role"`
	Status          string             `json:"status"` // ready, unsupported, unreadable
	Reason          string             `json:"reason,omitempty"`
	Release         string             `json:"release,omitempty"`
	Switch          string             `json:"switch"` // dsa, swconfig, bridge, unknown
	Bridge          string             `json:"bridge,omitempty"`
	UplinkKind      string             `json:"uplink_kind"`
	UplinkName      string             `json:"uplink_name"`
	UplinkPort      string             `json:"uplink_port"`
	UplinkLocalPort string             `json:"uplink_local_port"`
	Ports           []vlanTopologyPort `json:"ports"`
	// WANPorts are physical ports a network interface uses that are not LAN bridge members
	// (the Internet port). Read-only: the VLAN plan never touches them.
	WANPorts []vlanTopologyPort `json:"wan_ports,omitempty"`
	// VPNIfaces are observed tunnel interfaces (WireGuard, Tailscale, OpenVPN, ZeroTier) with
	// their state, so the Infrastructure view can draw a tunnel UCI does not describe.
	VPNIfaces []vlanTopologyVPN `json:"vpn_ifaces,omitempty"`
	VLANs     []deviceVLAN      `json:"vlans"`
	Networks  []vlanNetwork     `json:"networks"`
	Warnings  []string          `json:"warnings,omitempty"`
	ReadAt    *time.Time        `json:"read_at,omitempty"` // when the stored data was read from the device
	Offline   bool              `json:"offline,omitempty"` // device is offline now; the page shows its last known state
}

type vlanTopologyLink struct {
<<<<<<< HEAD
	DeviceID         string  `json:"device_id"`
	DeviceName       string  `json:"device_name"`
	BehindDeviceID   string  `json:"behind_device_id,omitempty"`
	BehindDeviceName string  `json:"behind_device_name,omitempty"`
	Port             string  `json:"port,omitempty"`
	Kind             string  `json:"kind"` // wired, wifi, unknown
	Medium           string  `json:"medium,omitempty"`
	SpeedMbps        *int    `json:"speed_mbps"`
	Duplex           *string `json:"duplex"`
	Hops             *int    `json:"hops"`
	MACHint          string  `json:"mac_hint,omitempty"`
	Note             string  `json:"note,omitempty"`
=======
	DeviceID         string `json:"device_id"`
	DeviceName       string `json:"device_name"`
	BehindDeviceID   string `json:"behind_device_id,omitempty"`
	BehindDeviceName string `json:"behind_device_name,omitempty"`
	Port             string `json:"port,omitempty"`
	Kind             string `json:"kind"` // wired, wifi, unknown
	Medium           string `json:"medium,omitempty"`
	SpeedMbps        *int   `json:"speed_mbps"`
	Hops             *int   `json:"hops"`
	MACHint          string `json:"mac_hint,omitempty"`
	Note             string `json:"note,omitempty"`
>>>>>>> origin/main
}

type vlanTopology struct {
	CheckedAt time.Time            `json:"checked_at"`
	Devices   []vlanTopologyDevice `json:"devices"`
	Links     []vlanTopologyLink   `json:"links"`
	Warnings  []string             `json:"warnings,omitempty"`
	Source    string               `json:"source,omitempty"` // "store" (no SSH) or "live" (just read)
}

// vlanDeviceInput is one device's read: the fixed observation and, when reachable, its
// parsed network configuration. Reason is a fixed string, never a raw SSH error.
type vlanDeviceInput struct {
	ID              string
	Name            string
	Address         string
	Role            string
	MAC             string // stored device_facts LAN address (C9); never looked up per request
	SwitchHint      string
	UplinkKind      string
	UplinkName      string
	UplinkPort      string
	UplinkLocalPort string
	PortLabels      map[string]string
	Reachable       bool
	Offline         bool      // enrolled device is marked offline (data may be old)
	ReadAt          time.Time // when the data was read from the device; zero when unknown
	Reason          string
	Obs             vlanObservation
	Cfg             networkConfigInfo
}

// buildVLANTopology turns the per-device reads into the page model. Pure: tests call it
// with fixed observations.
func buildVLANTopology(inputs []vlanDeviceInput, now time.Time) vlanTopology {
	out := vlanTopology{CheckedAt: now, Devices: []vlanTopologyDevice{}, Links: []vlanTopologyLink{}}
	if len(inputs) > vlanMaxDevices {
		inputs = inputs[:vlanMaxDevices]
	}
	byName := append([]vlanDeviceInput(nil), inputs...)
	sort.Slice(byName, func(i, j int) bool { return byName[i].Name < byName[j].Name })

	for _, in := range byName {
		out.Devices = append(out.Devices, buildVLANTopologyDevice(in))
	}

	// Links are not built here: topology links come from the stored network_links rows
	// (topologyLinks), the same rows every other page reads.

	hasRouter := false
	for _, d := range out.Devices {
		if d.Role == "router" {
			hasRouter = true
			break
		}
	}
	if !hasRouter && len(out.Devices) > 0 {
		out.Warnings = append(out.Warnings, "No device is marked as the router. Set a device role on the Devices page first.")
	}
	return out
}

func buildVLANTopologyDevice(in vlanDeviceInput) vlanTopologyDevice {
	d := vlanTopologyDevice{
		DeviceID: in.ID, DeviceName: in.Name, Address: in.Address, Role: in.Role,
		UplinkKind: in.UplinkKind, UplinkName: in.UplinkName, UplinkPort: in.UplinkPort, UplinkLocalPort: in.UplinkLocalPort,
		Release: in.Obs.Release, Ports: []vlanTopologyPort{}, VLANs: []deviceVLAN{}, Networks: []vlanNetwork{},
	}
	if !in.Reachable {
		d.Status = "unreadable"
		d.Reason = in.Reason
		if d.Reason == "" {
			d.Reason = vlanReasonUnread
		}
		d.Switch = "unknown"
		return d
	}
	if !in.ReadAt.IsZero() {
		t := in.ReadAt.UTC()
		d.ReadAt = &t
	}
	d.Offline = in.Offline
	if in.Offline && d.ReadAt != nil {
		d.Warnings = append(d.Warnings, "This device did not answer. Showing what it last reported.")
	}
	cfg := in.Cfg
	switch {
	case cfg.Swconfig:
		d.Switch = "swconfig"
	case cfg.HasVLANS || hasConduit(in.Obs):
		d.Switch = "dsa"
	case in.SwitchHint == "dsa" || in.SwitchHint == "swconfig":
		d.Switch = in.SwitchHint
	case cfg.Bridge != "":
		d.Switch = "bridge"
	default:
		d.Switch = "unknown"
	}
	d.Bridge = cfg.Bridge
	d.VLANs = append(d.VLANs, cfg.VLANs...)
	if len(d.VLANs) > vlanMaxVLANs {
		d.VLANs = d.VLANs[:vlanMaxVLANs]
	}
	d.Networks = append(d.Networks, cfg.Networks...)
	if len(d.Networks) > vlanMaxNetworks {
		d.Networks = d.Networks[:vlanMaxNetworks]
	}
	d.Ports = buildVLANTopologyPorts(in)
	d.WANPorts = buildWANPorts(in, d.Ports)
	d.VPNIfaces = buildVPNIfaces(in)

	switch {
	case d.Switch == "swconfig":
		if swconfigUnlocked {
			d.Status, d.Reason = "unsupported", "swconfig support is built but needs a lab device before it is enabled."
		} else {
			d.Status, d.Reason = "unsupported", vlanReasonSw
		}
	case !versionSupportsVLAN(d.Release):
		d.Status, d.Reason = "unsupported", vlanReasonOld
	case d.Switch == "unknown":
		d.Status, d.Reason = "unsupported", vlanReasonNoLAN
	default:
		d.Status = "ready"
	}
	if d.Release == "" {
		d.Warnings = append(d.Warnings, vlanReasonUnknown)
	}
	if d.Switch == "dsa" {
		if warning := checkManagementVLAN(cfg); warning != "" {
			d.Warnings = append(d.Warnings, warning)
		}
	}
	return d
}

// buildVLANTopologyPorts lists the bridge members (switch ports and Wi-Fi interfaces)
// with their link state and VLAN membership. Configured ports are kept when the kernel
// does not report them, so a down bridge still shows what a plan would touch.
func buildVLANTopologyPorts(in vlanDeviceInput) []vlanTopologyPort {
	names := append([]string(nil), in.Cfg.BridgePorts...)
	for name, bridge := range in.Obs.MemberBridge {
		if in.Cfg.Bridge == "" || bridge == in.Cfg.Bridge {
			names = append(names, name)
		}
	}
	names = uniqueSorted(names)
	if len(names) > vlanMaxPorts {
		names = names[:vlanMaxPorts]
	}
	out := make([]vlanTopologyPort, 0, len(names))
	for _, name := range names {
		kind := in.Obs.Kinds[name]
		if kind == "" || kind == "bridge" || kind == "conduit" {
			kind = "ethernet"
		}
		link, present := in.Obs.Links[name]
		p := vlanTopologyPort{Name: name, Kind: kind, Present: present, Up: present && link.Up, SpeedMbps: link.SpeedMbps, Label: in.PortLabels[name]}
		for _, v := range in.Cfg.VLANs {
			if !vlanOnBridge(v, in.Cfg.Bridge) {
				continue
			}
			for _, mode := range v.Ports {
				if mode.Port == name {
					p.VLANs = append(p.VLANs, vlanPortVLAN{ID: v.ID, Tagged: mode.Tagged, PVID: mode.PVID})
					break
				}
			}
		}
		out = append(out, p)
	}
	return out
}

type vlanTopologyVPN struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // wireguard, tailscale, openvpn, zerotier
	Up   bool   `json:"up"`
}

var vpnIfacePatterns = []struct {
	prefix, kind string
}{{"tailscale", "tailscale"}, {"wg", "wireguard"}, {"tun", "openvpn"}, {"tap", "openvpn"}, {"zt", "zerotier"}}

// buildVPNIfaces names observed tunnel interfaces by their well-known kernel name prefix.
func buildVPNIfaces(in vlanDeviceInput) []vlanTopologyVPN {
	var out []vlanTopologyVPN
	for name, link := range in.Obs.Links {
		for _, pat := range vpnIfacePatterns {
			if strings.HasPrefix(name, pat.prefix) {
				// operstate of a tunnel is often "unknown" while it works, so the read maps
				// that to down; the view shows the tunnel without claiming it is online.
				out = append(out, vlanTopologyVPN{Name: name, Kind: pat.kind, Up: link.Up})
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

// buildWANPorts lists observed Ethernet ports that a network interface uses as its device but
// that are not LAN bridge members, so the Internet port shows its link state and speed. It
// reads only stored observations and the parsed network config; it never guesses a port name.
func buildWANPorts(in vlanDeviceInput, lan []vlanTopologyPort) []vlanTopologyPort {
	inLAN := map[string]bool{}
	for _, p := range lan {
		inLAN[p.Name] = true
	}
	seen := map[string]bool{}
	var out []vlanTopologyPort
	for _, n := range in.Cfg.Networks {
		name := n.Device
		if name == "" || inLAN[name] || seen[name] || name == in.Cfg.Bridge || n.Proto == "none" {
			continue
		}
		kind := in.Obs.Kinds[name]
		if kind != "ethernet" {
			continue
		}
		link, present := in.Obs.Links[name]
		seen[name] = true
		out = append(out, vlanTopologyPort{Name: name, Kind: kind, Present: present, Up: present && link.Up, SpeedMbps: link.SpeedMbps, Label: in.PortLabels[name]})
		if len(out) >= 8 {
			break
		}
	}
	return out
}

// vlanOnBridge reports whether a VLAN definition belongs to the chosen LAN bridge.
// A section without a device name is kept for older configurations.
func vlanOnBridge(v deviceVLAN, bridge string) bool {
	return v.Device == "" || bridge == "" || v.Device == bridge
}

func hasConduit(obs vlanObservation) bool {
	for _, kind := range obs.Kinds {
		if kind == "conduit" {
			return true
		}
	}
	return false
}

// versionSupportsVLAN reads the release string ("25.12.6"). An unreadable or SNAPSHOT
// release is not refused; the page warns instead so a lab container still works.
func versionSupportsVLAN(release string) bool {
	if release == "" || strings.EqualFold(release, "SNAPSHOT") {
		return true
	}
	parts := strings.SplitN(release, ".", 3)
	if len(parts) < 2 {
		return true
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return true
	}
	return major > 23 || (major == 23 && minor >= 5)
}

// bridgeFilters reports whether any VLAN definition (bridge-vlan) targets the chosen LAN
// bridge, i.e. whether VLAN filtering is on for that bridge. Filtering is per bridge: a
// bridge-vlan section on br-guest does not affect br-lan.
func bridgeFilters(cfg networkConfigInfo) bool {
	if cfg.Bridge == "" {
		return false
	}
	for _, v := range cfg.VLANs {
		if vlanOnBridge(v, cfg.Bridge) {
			return true
		}
	}
	return false
}

// checkManagementVLAN verifies the additive-only rule: VLAN 1 must stay untagged and
// PVID on every bridge port. A DSA device that violates it is still readable, but the
// plan must repair it before adding anything.
func checkManagementVLAN(cfg networkConfigInfo) string {
	if bridgeFilters(cfg) && !cfg.Swconfig && cfg.Bridge != "" {
		for _, n := range cfg.Networks {
			if n.Device == cfg.Bridge && n.Proto != "none" && !n.Disabled {
				return fmt.Sprintf("This device's address is on %s without a VLAN; it stops answering when VLAN filtering is on. Move %q to %s.1 first.", cfg.Bridge, n.Name, cfg.Bridge)
			}
		}
	}
	expected := append([]string(nil), cfg.BridgePorts...)
	var vlan1 *deviceVLAN
	for i := range cfg.VLANs {
		if !vlanOnBridge(cfg.VLANs[i], cfg.Bridge) {
			continue
		}
		if cfg.VLANs[i].ID == 1 {
			vlan1 = &cfg.VLANs[i]
		}
		for _, p := range cfg.VLANs[i].Ports {
			expected = append(expected, p.Port)
		}
	}
	expected = uniqueSorted(expected)
	if len(expected) == 0 {
		return ""
	}
	if vlan1 == nil {
		if !bridgeFilters(cfg) {
			return "The LAN bridge has no explicit VLANs yet; an untagged VLAN 1 definition would be added first."
		}
		return "VLAN 1 is missing. Management must stay untagged on the default VLAN before a new VLAN is added."
	}
	for _, port := range expected {
		ok := false
		for _, mode := range vlan1.Ports {
			if mode.Port == port && !mode.Tagged && mode.PVID {
				ok = true
				break
			}
		}
		if !ok {
			return "VLAN 1 is not untagged on every port. Management must stay on the untagged default VLAN."
		}
	}
	return ""
}

// getNetworkTopology serves GET /api/network/topology from the store: stored configuration and
// stored port observations, no SSH (device-data S12). A device that was never read says so; a
// device that is offline keeps its last known place with the time it was read.
func (a *app) getNetworkTopology(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation}) {
		return
	}
	devices, status, msg := a.loadVLANTopologyDevices(r.Context())
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	inputs, err := a.fillVLANInputsFromStore(r.Context(), devices)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the stored network state")
		return
	}
	top := buildVLANTopology(inputs, time.Now().UTC())
	top.Links = a.loadTopologyLinks(r.Context(), inputs)
	top.Source = "store"
	writeJSON(w, http.StatusOK, top)
}

// refreshNetworkTopology serves POST /api/network/topology/refresh: "read the devices now". It
// reads every enrolled device live (at most three at a time), keeps what each read saw in the
// store, and answers with the page model built from the store. A device that did not answer keeps
// its last stored data.
func (a *app) refreshNetworkTopology(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation}) {
		return
	}
	devices, status, msg := a.loadVLANTopologyDevices(r.Context())
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), vlanReadTimeout)
	defer cancel()
	read := a.readVLADevices(ctx, devices)
	for i := range devices {
		if !read[i].Reachable {
			devices[i].Offline, devices[i].Reason = true, read[i].Reason // keep its last stored place
		}
	}
	// The poll has stored what it saw: record it as link evidence and resolve the links first,
	// so the answer is not one poll behind. refreshNetworkLinks has its own detached timeout.
	a.refreshNetworkLinks(r.Context())
	inputs, err := a.fillVLANInputsFromStore(r.Context(), devices)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the stored network state")
		return
	}
	top := buildVLANTopology(inputs, time.Now().UTC())
	top.Links = a.loadTopologyLinks(r.Context(), inputs)
	top.Source = "live"
	writeJSON(w, http.StatusOK, top)
}

// readVLADevices reads at most three devices at a time, so a large fleet cannot hold the
// request for one slow device. A failed read is reported with a fixed reason.
func (a *app) readVLADevices(ctx context.Context, devices []vlanDeviceInput) []vlanDeviceInput {
	out := append([]vlanDeviceInput(nil), devices...)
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
			obs, cfg, reason, ok := a.readVLADevice(ctx, out[i].ID)
			out[i].Obs, out[i].Cfg, out[i].Reason, out[i].Reachable = obs, cfg, reason, ok
		}()
	}
	wg.Wait()
	return out
}

// readVLADevice reads one device over one pinned SSH session. It runs the fixed
// observation and the network export, then parses both. Errors are never returned raw.
func (a *app) readVLADevice(ctx context.Context, deviceID string) (vlanObservation, networkConfigInfo, string, bool) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return vlanObservation{}, networkConfigInfo{}, vlanReasonNoSSH, false
	}
	session, err := openDeviceSession(ctx, target, vlanOperationTTL)
	if err != nil {
		return vlanObservation{}, networkConfigInfo{}, vlanReasonNoSSH, false
	}
	defer session.Close()
	obsResult := session.run(vlanObservationOperation)
	// The full export (not only the network package) so the store keeps everything the read saw (S4).
	export := session.run(withTimeout(vlanOperationTTL, settingsExportOperation))
	if obsResult.Status != "ok" || export.Status != "ok" {
		return vlanObservation{}, networkConfigInfo{}, vlanReasonUnread, false
	}
	a.ingestLiveExport(ctx, ingestSourceRefresh, deviceID, "", false, export.Output)
	cfg, err := parseUCIExport(export.Output)
	if err != nil {
		return vlanObservation{}, networkConfigInfo{}, vlanReasonUnread, false
	}
	obs := parseVLANObservation(obsResult.Output)
	a.ingestPortObservation(ctx, ingestSourceRefresh, deviceID, obs)
	return obs, parseNetworkConfig(cfg), "", true
}

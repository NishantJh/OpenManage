package main

import (
	"github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"
	"net"
	"strconv"
	"strings"
)

// sectionGuardMessage refuses the route, rule and port-forward section edits that could
// cut the path OpenManage uses to reach the device or expose the router itself. It runs at
// preview and again at apply, because section operations are invisible to the flat-field
// guards. A message means refuse; "" means allow.
func sectionGuardMessage(address string, items []configBatchItem) string {
	for _, it := range items {
		if !isSectionOpItem(it) || it.Op == "delete_section" || it.Op == "reorder" {
			continue
		}
		vals := it.Values
		if it.Op == "edit_section" && len(it.OldValues) > 0 {
			vals = make(map[string]string, len(it.OldValues)+len(it.Values))
			for k, v := range it.OldValues {
				vals[k] = v
			}
			for k, v := range it.Values {
				vals[k] = v
			}
		}
		switch it.Config + "/" + it.SectionType {
		case "network/route", "network/route6":
			if msg := routeSectionGuard(address, it.SectionType, vals); msg != "" {
				return msg
			}
		case "network/rule", "network/rule6":
			if msg := ruleSectionGuard(address, it.SectionType, vals); msg != "" {
				return msg
			}
		case "firewall/redirect":
			if msg := redirectSectionGuard(address, vals); msg != "" {
				return msg
			}
		case "mwan3/interface", "mwan3/member":
			if msg := mwan3SectionGuard(it.SectionType, it.Section, vals); msg != "" {
				return msg
			}
		}
	}
	return ""
}

// routeSectionGuard refuses a route that would carry the management address away from the
// interface OpenManage uses. A default route is allowed here: it needs the typed device
// name instead, because replacing it is a legitimate (if disruptive) change.
func routeSectionGuard(address, sectionType string, vals map[string]string) string {
	target := strings.TrimSpace(vals["target"])
	netmask := strings.TrimSpace(vals["netmask"])
	if strings.Contains(target, "/") && netmask != "" {
		return "choose either a /prefix in the target or a separate netmask, not both"
	}
	if routeReplacesDefault(sectionType, vals) {
		return ""
	}
	if routeCoversManagement(address, target, netmask) {
		return "this route would send the management address " + address + " elsewhere and could cut this session"
	}
	return ""
}

// ruleSectionGuard refuses a policy rule that moves the management address to another
// routing table for every packet that reaches it.
func ruleSectionGuard(address, sectionType string, vals map[string]string) string {
	lookup := strings.TrimSpace(vals["lookup"])
	if lookup == "" || lookup == "main" || lookup == "254" {
		return ""
	}
	if strings.HasSuffix(sectionType, "6") != strings.Contains(address, ":") {
		return ""
	}
	src := strings.TrimSpace(vals["src"])
	dest := strings.TrimSpace(vals["dest"])
	if (src == "" || routeCoversManagement(address, src, "")) &&
		(dest == "" || routeCoversManagement(address, dest, "")) {
		return "this rule sends traffic for the management address " + address + " to another routing table and could cut this session"
	}
	return ""
}

// reservedRouterPorts are the ports the router itself answers on. A port forward that
// would shadow one of them is refused instead of silently breaking access.
var reservedRouterPorts = map[int]string{
	22:  "SSH",
	53:  "DNS",
	80:  "the web admin",
	443: "the web admin",
}

// redirectSectionGuard refuses a forward to the router's own address, or one whose
// external port would land on a port the router already answers on. The internal port is
// free to be 80/443: that publishes a device without touching the router itself.
func redirectSectionGuard(address string, vals map[string]string) string {
	if dest := strings.TrimSpace(vals["dest_ip"]); dest != "" && dest == address {
		return "a port forward cannot send traffic to the router's own address"
	}
	hit, problem := externalPortConflict(vals["src_dport"])
	if problem != "" {
		return problem
	}
	if hit != 0 {
		return "port " + strconv.Itoa(hit) + " is used by the router itself (" + reservedRouterPorts[hit] + "); choose another port"
	}
	return ""
}

// externalPortConflict reports the first reserved port an external port value covers.
// Values may hold several space-separated ports and ranges. An unreadable value is refused
// rather than allowed: the guard must not fail open.
func externalPortConflict(v string) (int, string) {
	for _, token := range strings.Fields(v) {
		lo, hi, ok := parsePortToken(token)
		if !ok {
			return 0, "the external port value could not be checked; use a port number or range"
		}
		for _, port := range []int{22, 53, 80, 443} { // fixed order: the lowest covered port is reported
			if port >= lo && port <= hi {
				return port, ""
			}
		}
	}
	return 0, ""
}

func parsePortToken(token string) (lo, hi int, ok bool) {
	parts := strings.SplitN(token, "-", 2)
	lo, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || lo < 0 || lo > 65535 || (lo == 0 && len(parts) == 1) {
		return 0, 0, false
	}
	hi = lo
	if len(parts) == 2 {
		hi, err = strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || hi < lo || hi > 65535 {
			return 0, 0, false
		}
	}
	return lo, hi, true
}

// routeCoversManagement reports whether a route target (CIDR, address, or address plus
// netmask) includes the management address.
func routeCoversManagement(address, target, netmask string) bool {
	addr := net.ParseIP(strings.TrimSpace(address))
	target = strings.TrimSpace(target)
	if addr == nil || target == "" {
		return false
	}
	if strings.Contains(target, "/") {
		_, ipnet, err := net.ParseCIDR(target)
		return err == nil && ipnet.Contains(addr)
	}
	ip := net.ParseIP(target)
	if ip == nil {
		return false
	}
	mask := strings.TrimSpace(netmask)
	if mask == "" {
		return ip.Equal(addr)
	}
	m := net.ParseIP(mask)
	if m == nil {
		return ip.Equal(addr)
	}
	// Tolerate both 255.255.255.0 and 24 for the mask.
	if v4 := m.To4(); v4 != nil {
		ones, bits := net.IPMask(v4).Size()
		if bits != 32 || ones < 0 || ones > 32 {
			return ip.Equal(addr)
		}
		return (&net.IPNet{IP: ip.Mask(net.IPMask(v4)), Mask: net.IPMask(v4)}).Contains(addr)
	}
	if n, err := strconv.Atoi(mask); err == nil && n >= 0 && n <= 128 {
		_, ipnet, err := net.ParseCIDR(target + "/" + strconv.Itoa(n))
		return err == nil && ipnet.Contains(addr)
	}
	return ip.Equal(addr)
}

// routeReplacesDefault reports whether an added or edited route takes over the default
// route, which needs the typed device name before it is applied.
func routeReplacesDefault(sectionType string, vals map[string]string) bool {
	if settingscatalog.IsWireGuardPeerType(sectionType) {
		return settingscatalog.WGReplacesDefaultRoute(vals)
	}
	if sectionType != "route" && sectionType != "route6" {
		return false
	}
	target := strings.TrimSpace(vals["target"])
	if target == "" {
		return false
	}
	if strings.Contains(target, "/") {
		_, ipnet, err := net.ParseCIDR(target)
		if err != nil {
			return false
		}
		ones, _ := ipnet.Mask.Size()
		return ones == 0
	}
	if route6 := sectionType == "route6"; route6 {
		if ip := net.ParseIP(target); ip != nil {
			return ip.IsUnspecified()
		}
		return false
	}
	if netmask := strings.TrimSpace(vals["netmask"]); netmask == "0.0.0.0" || netmask == "0" {
		if ip := net.ParseIP(target); ip != nil {
			return ip.IsUnspecified()
		}
	}
	return false
}

func anyDefaultRoute(items []configBatchItem) bool {
	for _, it := range items {
		if it.DefaultRoute {
			return true
		}
	}
	return false
}

// mwan3NotInternet are networks that never carry an internet line. Putting one under mwan3
// would policy-route the local network or the device's own loopback.
var mwan3NotInternet = map[string]bool{"lan": true, "loopback": true, "guest": true}

// mwan3SectionGuard refuses a connection or entry that names a local network as an internet
// line (docs/dev/design/dual-wan.md). The router's own traffic is never policy-routed by
// mwan3, so the management path is not touched by the other options.
func mwan3SectionGuard(sectionType, section string, vals map[string]string) string {
	return mwan3SectionGuardWithConfig(nil, sectionType, section, vals)
}

// mwan3SectionGuardWithConfig checks both the static local-network denylist and the device's
// actual network and firewall state: any interface sitting on a LAN bridge (such as br-lan) or
// belonging only to a non-WAN firewall zone is refused, regardless of its custom name.
func mwan3SectionGuardWithConfig(cfg uciConfig, sectionType, section string, vals map[string]string) string {
	name := strings.TrimSpace(section)
	if sectionType == "member" {
		name = strings.TrimSpace(vals["interface"])
	}
	if name == "" {
		return ""
	}
	if mwan3NotInternet[strings.ToLower(name)] {
		return name + " is a local network, not an internet connection. Pick the network that goes to the internet, such as wan or wan2"
	}
	if len(cfg) == 0 {
		return ""
	}
	// Check whether the interface sits on loopback or a LAN bridge (br-lan / any bridge carried by a non-WAN zone).
	dev := strings.TrimSpace(cfg["network."+name+".device"])
	if dev == "" {
		dev = strings.TrimSpace(cfg["network."+name+".ifname"])
	}
	if dev == "lo" || dev == "br-lan" || cfg["network."+name+".proto"] == "none" {
		return name + " is a local network, not an internet connection. Pick the network that goes to the internet, such as wan or wan2"
	}
	// Check firewall zones: if zones are configured and this network appears in a non-WAN zone
	// (no masquerade and not named wan*) and not in any WAN zone, refuse it.
	inWanZone := false
	inLocalZone := false
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "firewall" || typ != "zone" {
			continue
		}
		zoneName := strings.ToLower(strings.TrimSpace(cfg[path+".name"]))
		isWan := cfg[path+".masq"] == "1" || strings.HasPrefix(zoneName, "wan")
		for _, n := range strings.Fields(cfg[path+".network"]) {
			if n == name {
				if isWan {
					inWanZone = true
				} else {
					inLocalZone = true
				}
			}
		}
	}
	if inLocalZone && !inWanZone {
		return name + " is a local network, not an internet connection. Pick the network that goes to the internet, such as wan or wan2"
	}
	return ""
}

// mwan3ConfigGuard runs mwan3SectionGuardWithConfig against the post-batch configuration so
// custom LAN names are refused while newly created WAN interfaces in the same batch are allowed.
func mwan3ConfigGuard(after uciConfig, items []configBatchItem) string {
	for _, it := range items {
		if !isSectionOpItem(it) || it.Op == "delete_section" || it.Op == "reorder" {
			continue
		}
		if it.Config != "mwan3" || (it.SectionType != "interface" && it.SectionType != "member") {
			continue
		}
		vals := it.Values
		if it.Op == "edit_section" && len(it.OldValues) > 0 {
			vals = make(map[string]string, len(it.OldValues)+len(it.Values))
			for k, v := range it.OldValues {
				vals[k] = v
			}
			for k, v := range it.Values {
				vals[k] = v
			}
		}
		if msg := mwan3SectionGuardWithConfig(after, it.SectionType, it.Section, vals); msg != "" {
			return msg
		}
	}
	return ""
}

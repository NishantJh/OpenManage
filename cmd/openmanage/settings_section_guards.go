package main

import (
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
			if msg := routeSectionGuard(address, vals); msg != "" {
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
		}
	}
	return ""
}

// routeSectionGuard refuses a route that would carry the management address through a
// gateway, which cuts the SSH session that applies the change.
func routeSectionGuard(address string, vals map[string]string) string {
	gateway := strings.TrimSpace(vals["gateway"])
	if gateway == "" || gateway == "0.0.0.0" || gateway == "::" {
		return ""
	}
	if routeCoversManagement(address, vals["target"], vals["netmask"]) {
		return "this route would send the management address " + address + " through another gateway and could cut this session"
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

// redirectSectionGuard refuses a forward to the router's own address, or one that uses a
// port the router already answers on.
func redirectSectionGuard(address string, vals map[string]string) string {
	if dest := strings.TrimSpace(vals["dest_ip"]); dest != "" && dest == address {
		return "a port forward cannot send traffic to the router's own address"
	}
	for _, key := range []string{"src_dport", "dest_port"} {
		for _, port := range portValues(vals[key]) {
			if service, ok := reservedRouterPorts[port]; ok {
				return "port " + strconv.Itoa(port) + " is used by the router itself (" + service + "); choose another port"
			}
		}
	}
	return ""
}

// portValues expands "443" or "8000-8010" into every port it names. The catalog validator
// has already checked the syntax, so an unreadable value yields nothing here.
func portValues(v string) []int {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	loHi := strings.SplitN(v, "-", 2)
	lo, err := strconv.Atoi(strings.TrimSpace(loHi[0]))
	if err != nil {
		return nil
	}
	hi := lo
	if len(loHi) == 2 {
		hi, err = strconv.Atoi(strings.TrimSpace(loHi[1]))
		if err != nil {
			return nil
		}
	}
	if hi < lo || hi-lo > 1024 {
		return nil
	}
	out := make([]int, 0, hi-lo+1)
	for p := lo; p <= hi; p++ {
		out = append(out, p)
	}
	return out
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

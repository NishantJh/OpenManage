package vlanplan

import (
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
)

// ifaceName is the interface-name shape discovery accepts. It is duplicated here so the
// planner can parse a stored bridge-vlan value without importing the main package.
var ifaceName = regexp.MustCompile(`^[A-Za-z0-9_.@-]{1,32}$`)

// ValidVLANID reports whether an id is in the usable 802.1Q range.
func ValidVLANID(id int) bool { return id >= 1 && id <= 4094 }

// ParseBridgeVLANPorts reads DSA bridge-vlan ports ("lan1:u*", "lan2:t", "lan3:u").
// PVID is the trailing "*"; "t" means tagged.
func ParseBridgeVLANPorts(value string) []PortMode {
	var out []PortMode
	for _, token := range ucicfg.Tokens(value) {
		port, flags := token, ""
		if i := strings.IndexByte(token, ':'); i > 0 {
			port, flags = token[:i], token[i+1:]
		}
		if !ifaceName.MatchString(port) {
			continue
		}
		out = append(out, PortMode{
			Port:   port,
			Tagged: strings.Contains(flags, "t"),
			PVID:   strings.Contains(flags, "*"),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}

// lanSubnet is one static IPv4 interface subnet, as the clash check describes it.
type lanSubnet struct {
	Interface, Router, CIDR string
}

// lanSubnets lists the static IPv4 networks in a network config, with the interface and router
// address. It mirrors the CIDR part of the IPAM reader so a plan sees the same subnets; DHCP
// pools are irrelevant to the clash check.
func lanSubnets(cfg Config) []lanSubnet {
	var out []lanSubnet
	for _, iface := range ucicfg.Sections(cfg, "network", "interface") {
		base := "network." + iface + "."
		if cfg[base+"proto"] != "static" {
			continue
		}
		for _, raw := range strings.Split(cfg[base+"ipaddr"], "\n") {
			router, cidr, ok := staticIPv4(strings.TrimSpace(raw), strings.TrimSpace(cfg[base+"netmask"]))
			if !ok {
				continue
			}
			out = append(out, lanSubnet{Interface: iface, Router: router, CIDR: cidr})
		}
	}
	return out
}

// staticIPv4 parses an ipaddr/netmask pair, or an ipaddr with a prefix, into the router
// address and its CIDR. Loopback, IPv6 and non-contiguous masks are rejected.
func staticIPv4(addr, mask string) (router, cidr string, ok bool) {
	var ip net.IP
	var n *net.IPNet
	if strings.Contains(addr, "/") {
		var err error
		if ip, n, err = net.ParseCIDR(addr); err != nil {
			return "", "", false
		}
		n.IP = n.IP.To4()
	} else {
		ip = net.ParseIP(addr)
		m := net.ParseIP(mask).To4()
		if ip == nil || m == nil {
			return "", "", false
		}
		im := net.IPMask(m)
		if ones, bits := im.Size(); bits == 0 || ones == 0 {
			return "", "", false // not a contiguous netmask
		}
		n = &net.IPNet{IP: ip.To4().Mask(im), Mask: im}
	}
	if ip.To4() == nil || n.IP == nil || ip.IsLoopback() {
		return "", "", false
	}
	ones, _ := n.Mask.Size()
	return ip.To4().String(), n.IP.String() + "/" + strconv.Itoa(ones), true
}

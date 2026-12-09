package settingscatalog

import (
	"net"
	"regexp"
	"strings"
)

// L18: zone forwardings, source NAT and IP sets. Typed fields only; every address is parsed.

func init() { sectionList = append(sectionList, firewallExtraSections...) }

var ipsetNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,30}$`)

const maxIPSetEntries = 256

// validIPOrCIDR accepts one IPv4 or IPv6 address, or one network in CIDR form.
func validIPOrCIDR(v string) bool {
	if net.ParseIP(v) != nil {
		return true
	}
	_, _, err := net.ParseCIDR(v)
	return err == nil
}

func checkIPOrCIDR(label string) func(string) string {
	return func(v string) string {
		if !validIPOrCIDR(v) {
			return label + " must be an IP address or a network such as 192.168.1.0/24"
		}
		return ""
	}
}

// checkIPSetEntries takes addresses or networks separated by spaces or new lines.
func checkIPSetEntries(v string) string {
	fields := strings.Fields(v)
	if len(fields) > maxIPSetEntries {
		return "A set holds at most 256 entries here; load longer lists on the device"
	}
	for _, f := range fields {
		if !validIPOrCIDR(f) {
			return "Entries must be IP addresses or networks such as 10.0.0.0/8"
		}
	}
	return ""
}

var ipsetMatchKinds = []string{"src_ip", "dest_ip", "src_net", "dest_net", "src_port", "dest_port", "src_mac"}

func checkIPSetMatch(v string) string {
	for _, f := range strings.Fields(v) {
		ok := false
		for _, m := range ipsetMatchKinds {
			if f == m {
				ok = true
			}
		}
		if !ok {
			return "Match must use: " + strings.Join(ipsetMatchKinds, ", ")
		}
	}
	return ""
}

func checkIPSetName(v string) string {
	if !ipsetNamePattern.MatchString(v) {
		return "Name must start with a letter and use letters, digits, dash or underscore"
	}
	return ""
}

var onOff = map[string]string{"1": "On", "0": "Off"}

var firewallExtraSections = []CatalogSection{
	{
		Page:      "firewall",
		Package:   "firewall",
		Type:      "forwarding",
		Label:     "Zone forwarding",
		Singular:  "forwarding",
		Help:      "Let traffic go from one zone to another, for example lan to wan so your computers reach the internet. Never forward wan to lan: that exposes your network.",
		CanAdd:    true,
		CanDelete: true,
		TitleFrom: "src",
		Level:     "advanced",
		Options: []CatalogOption{
			{Name: "src", Label: "From zone", Help: "Zone the traffic starts in.", Kind: KindEnum, Ref: "firewall/zone", Required: true, Level: "advanced", Restart: "service"},
			{Name: "dest", Label: "To zone", Help: "Zone the traffic may go to.", Kind: KindEnum, Ref: "firewall/zone", Required: true, Level: "advanced", Restart: "service"},
			{Name: "enabled", Label: "On", Help: "Turn off to keep the entry without using it.", Kind: KindBool, Default: "1", Options: []string{"1", "0"}, Words: onOff, Level: "advanced", Restart: "service"},
		},
	},
	{
		Page:      "firewall",
		Package:   "firewall",
		Type:      "nat",
		Label:     "Address translation (NAT)",
		Singular:  "NAT rule",
		Help:      "Change the sender address of traffic that leaves through a zone. Masquerade uses the address the zone has; Source NAT uses the one you choose. Most networks need none: the internet zone already shares its address.",
		CanAdd:    true,
		CanDelete: true,
		TitleFrom: "name",
		Level:     "advanced",
		Options: []CatalogOption{
			{Name: "name", Label: "Name", Help: "Short plain name for this rule.", Kind: KindString, Required: true, Placeholder: "Office via VPN", Level: "advanced", Restart: "service"},
			{Name: "src", Label: "Leaving through zone", Help: "The zone the traffic goes out of.", Kind: KindEnum, Ref: "firewall/zone", Required: true, Default: "wan", Level: "advanced", Restart: "service"},
			{Name: "target", Label: "What to do", Help: "Masquerade: use the zone's own address. Source NAT: use the address below.", Kind: KindEnum, Default: "MASQUERADE", Options: []string{"MASQUERADE", "SNAT"}, Words: map[string]string{"MASQUERADE": "Masquerade", "SNAT": "Source NAT"}, Level: "advanced", Restart: "service"},
			{Name: "snat_ip", Label: "Use this address", Help: "The address to send from. It must belong to this device.", Kind: KindIPv4, Depends: []DependsCond{{Option: "target", In: []string{"SNAT"}}}, Level: "advanced", Restart: "service"},
			{Name: "proto", Label: "Protocol", Help: "Protocols this rule applies to.", Kind: KindEnum, Default: "all", Options: []string{"all", "tcp", "udp", "tcp udp", "icmp"}, Words: map[string]string{"all": "All", "tcp": "TCP", "udp": "UDP", "tcp udp": "TCP and UDP", "icmp": "ICMP"}, Level: "advanced", Restart: "service"},
			{Name: "src_ip", Label: "From address", Help: "Only traffic from this address or network. Leave empty for any.", Kind: KindString, Placeholder: "192.168.1.0/24", Level: "advanced", Restart: "service", Check: checkIPOrCIDR("From address")},
			{Name: "dest_ip", Label: "To address", Help: "Only traffic to this address or network. Leave empty for any.", Kind: KindString, Placeholder: "10.8.0.0/24", Level: "advanced", Restart: "service", Check: checkIPOrCIDR("To address")},
			{Name: "enabled", Label: "On", Help: "Turn off to keep the rule without using it.", Kind: KindBool, Default: "1", Options: []string{"1", "0"}, Words: onOff, Level: "advanced", Restart: "service"},
		},
	},
	{
		Page:      "firewall",
		Package:   "firewall",
		Type:      "ipset",
		Label:     "IP sets",
		Singular:  "IP set",
		Help:      "A named list of addresses a traffic rule can match, for example a list of blocked computers. Up to 256 entries here.",
		CanAdd:    true,
		CanDelete: true,
		TitleFrom: "name",
		Level:     "advanced",
		Options: []CatalogOption{
			{Name: "name", Label: "Name", Help: "Short name used by rules, for example blocked.", Kind: KindString, Required: true, Placeholder: "blocked", Level: "advanced", Restart: "service", Check: checkIPSetName},
			{Name: "family", Label: "Address type", Help: "IPv4 or IPv6 addresses.", Kind: KindEnum, Default: "ipv4", Options: []string{"ipv4", "ipv6"}, Words: map[string]string{"ipv4": "IPv4", "ipv6": "IPv6"}, Level: "advanced", Restart: "service"},
			{Name: "match", Label: "What it matches", Help: "Which part of the traffic is compared with the entries, for example src_ip for the sender.", Kind: KindString, Required: true, Default: "src_ip", Placeholder: "src_ip", Level: "advanced", Restart: "service", Check: checkIPSetMatch},
			{Name: "entry", Label: "Entries", Help: "Addresses or networks, separated by spaces or new lines.", Kind: KindString, Placeholder: "192.168.1.50 10.0.0.0/8", Level: "advanced", Restart: "service", Check: checkIPSetEntries},
		},
	},
}

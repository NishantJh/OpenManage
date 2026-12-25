package settingscatalog

import (
	"regexp"
	"strings"
)

var dhcpKeyPattern = regexp.MustCompile(`^dhcp\.(@?[A-Za-z0-9_-]{1,48}(?:\[[0-9]{1,3}\])?)\.([a-z0-9_]{1,24})$`)

func DHCPFieldByKey(key string) (Field, bool) {
	m := dhcpKeyPattern.FindStringSubmatch(key)
	if m == nil {
		return Field{}, false
	}
	return DHCPField(m[1], m[2])
}

func DHCPField(section, option string) (Field, bool) {
	key := "dhcp." + section + "." + option
	var f Field
	if section == "dnsmasq" || strings.Contains(section, "dnsmasq") {
		switch option {
		case "domain":
			f = StringField(key, "Domain", "dhcp", section, option, RiskSafe, "DNS search domain handed out by dnsmasq.")
		case "local":
			f = StringField(key, "Local domain", "dhcp", section, option, RiskSafe, "Local domain served by dnsmasq.")
		case "rebind_protection":
			f = BoolField(key, "Rebind protection", "dhcp", section, option, RiskDisruptive, "Reject upstream DNS answers that point into the local network.")
		case "server":
			f = ListField(key, "Upstream DNS servers", "dhcp", section, option, RiskDisruptive, "One server per line, optionally with /domain/.", ValidUpstreamDNSServer)
		case "logqueries":
			f = BoolField(key, "Log DNS lookups", "dhcp", section, option, RiskSafe, "Write every DNS lookup to the device log (kept in memory, lost on reboot). Live connections uses it to show website names. The log shows which sites your devices visit.")
		case "cachesize":
			f = IntField(key, "DNS cache size", "dhcp", section, option, 0, 1000000, RiskSafe, "Number of DNS answers dnsmasq caches.")
		default:
			return Field{}, false
		}
	} else {
		switch option {
		case "start":
			f = IntField(key, "DHCP pool start", "dhcp", section, option, 0, 254, RiskDisruptive, "First address of the DHCP pool.")
		case "limit":
			f = IntField(key, "DHCP pool size", "dhcp", section, option, 1, 254, RiskDisruptive, "Number of addresses in the DHCP pool.")
		case "leasetime":
			f = LeaseTimeField(key, "dhcp", section)
		case "ignore":
			f = BoolField(key, "Turn off DHCP server", "dhcp", section, option, RiskDisruptive, "Stop this device handing out addresses on this pool.")
			f.Removable = true
		case "ra", "dhcpv6", "ndp":
			// IPv6 hand-out modes. Setup turns them off on an access point, where the router does it.
			values := []string{"disabled", "server", "relay", "hybrid"}
			if option == "ndp" {
				values = []string{"disabled", "relay", "hybrid"}
			}
			f = EnumField(key, map[string]string{"ra": "IPv6 announcements (RA)", "dhcpv6": "DHCPv6 server", "ndp": "IPv6 neighbour relay"}[option],
				"dhcp", section, option, RiskDisruptive, "disabled stops this device doing it; the router should.", values...)
			f.Removable = true
		case "dhcp_option":
			f = ListField(key, "DHCP options", "dhcp", section, option, RiskDisruptive, "One code,value per line: 3 router, 6 DNS, 15 domain.", ValidDNSOption)
			f.Removable = true
		default:
			return Field{}, false
		}
	}
	f.Group = section
	if strings.Contains(section, "dnsmasq") {
		f.SectionType = "dnsmasq"
	} else {
		f.SectionType = "dhcp"
	}
	return f, true
}

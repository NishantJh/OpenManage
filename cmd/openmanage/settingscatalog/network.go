package settingscatalog

import (
	"net"
	"regexp"
)

var networkInterfaceKeyPattern = regexp.MustCompile(`^network\.([A-Za-z0-9_-]{1,48})\.([a-z0-9_]{1,24})$`)

func NetworkInterfaceFieldByKey(key string) (Field, bool) {
	m := networkInterfaceKeyPattern.FindStringSubmatch(key)
	if m == nil {
		return Field{}, false
	}
	return NetworkInterfaceField(m[1], m[2])
}

// NetworkInterfaceField builds one field for a live network interface. Management-risk
// semantics are conservative: proto and addressing changes always need the typed device
// name, even when the section is not the management address. A different device or bridge
// is disruptive and needs the disruption acknowledgement.
func NetworkInterfaceField(section, option string) (Field, bool) {
	key := "network." + section + "." + option
	var f Field
	switch option {
	case "proto":
		f = EnumField(key, section+" protocol", "network", section, "proto", RiskManagement, "How this interface gets its address.", "static", "dhcp", "pppoe", "none")
	case "ipaddr":
		f = IPv4Field(key, section+" IPv4 address", "network", section, "ipaddr", RiskManagement, "Static IPv4 address of this interface.")
	case "netmask":
		f = IPv4Field(key, section+" netmask", "network", section, "netmask", RiskManagement, "Netmask of this interface.")
	case "gateway":
		f = IPv4Field(key, section+" gateway", "network", section, "gateway", RiskManagement, "Default gateway for this interface.")
	case "device":
		// A different bridge or kernel interface is disruptive, but it is not the address
		// management uses. Address fields stay read-only; this one needs the disruption ack.
		f = StringField(key, section+" device", "network", section, "device", RiskDisruptive, "Kernel interface or bridge this network uses.")
	case "dns":
		f = ListField(key, section+" DNS servers", "network", section, "dns", RiskDisruptive, "One IPv4 address per line.", func(v string) string {
			ip := net.ParseIP(v)
			if ip == nil || ip.To4() == nil {
				return "DNS servers must be IPv4 addresses"
			}
			return ""
		})
	case "mtu":
		f = IntField(key, section+" MTU", "network", section, "mtu", 576, 9000, RiskDisruptive, "Largest packet this interface sends.")
	case "peerdns":
		f = BoolField(key, section+" use peer DNS", "network", section, "peerdns", RiskDisruptive, "Accept DNS servers from the peer.")
	case "ipv6":
		f = BoolField(key, section+" IPv6", "network", section, "ipv6", RiskDisruptive, "Enable IPv6 on this interface.")
	case "username":
		f = StringField(key, section+" PPPoE username", "network", section, "username", RiskDisruptive, "PPPoE account name. The password is not shown or changed here.")
	default:
		return Field{}, false
	}
	f.Group = section
	f.SectionType = "interface"
	return f, true
}

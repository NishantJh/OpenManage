package settingscatalog

import (
	"net"
)

// SharedSettingKeys are the safe keys the fleet profile (plan.md Section 14, S1) may carry.
// They are removable so an undo can restore an option that was absent before the profile.
var SharedSettingKeys = []string{"system.timezone", "system.zonename", "system.ntp.enabled", "system.ntp.server", "dhcp.dnsmasq.domain", "dhcp.dnsmasq.server", "dhcp.lan.leasetime"}

// Pages is the LuCI-like menu. Each page lists the UCI packages it shows and
// the curated fields OpenManage understands; the read-only view also shows every
// other option in those packages, redacted.
var Pages = []Page{
	{
		Key: "interfaces", Label: "Interfaces", Group: "Network", Packages: []string{"network"},
		Fields: []Field{
			EnumField("network.lan.proto", "LAN protocol", "network", "lan", "proto", RiskManagement, "How the LAN interface gets its address.", "static", "dhcp", "pppoe"),
			IPv4Field("network.lan.ipaddr", "LAN IPv4 address", "network", "lan", "ipaddr", RiskManagement, "Static IPv4 address of the LAN interface."),
			IPv4Field("network.lan.netmask", "LAN netmask", "network", "lan", "netmask", RiskManagement, "Netmask of the LAN interface."),
			IPv4Field("network.lan.gateway", "LAN gateway", "network", "lan", "gateway", RiskManagement, "Default gateway for the LAN interface."),
			ListField("network.lan.dns", "LAN DNS servers", "network", "lan", "dns", RiskDisruptive, "One IPv4 address per line.", func(v string) string {
				ip := net.ParseIP(v)
				if ip == nil || ip.To4() == nil {
					return "DNS servers must be IPv4 addresses"
				}
				return ""
			}),
			EnumField("network.wan.proto", "WAN protocol", "network", "wan", "proto", RiskManagement, "How the WAN interface gets its address.", "static", "dhcp", "pppoe"),
			BoolField("network.globals.packet_steering", "Packet steering", "network", "globals", "packet_steering", RiskSafe, "Spread network work over CPU cores on multi-core routers."),
		},
	},
	{
		Key: "dhcp", Label: "DHCP and DNS", Group: "Network", Packages: []string{"dhcp"},
		Fields: []Field{
			StringField("dhcp.dnsmasq.domain", "Domain", "dhcp", "dnsmasq", "domain", RiskSafe, "DNS search domain handed out by dnsmasq."),
			Removable(ListField("dhcp.dnsmasq.server", "Upstream DNS servers", "dhcp", "dnsmasq", "server", RiskDisruptive, "One server per line, optionally with /domain/.", ValidUpstreamDNSServer)),
			IntField("dhcp.lan.start", "Start", "dhcp", "lan", "start", 0, 254, RiskDisruptive, "First address of the DHCP pool."),
			IntField("dhcp.lan.limit", "Limit", "dhcp", "lan", "limit", 1, 254, RiskDisruptive, "Number of addresses in the DHCP pool."),
			Removable(BoolField("dhcp.lan.ignore", "DHCP server off on LAN", "dhcp", "lan", "ignore", RiskDisruptive, "1 stops this device handing out addresses on the LAN, 0 turns it back on.")),
			LeaseTimeField("dhcp.lan.leasetime", "dhcp", "lan"),
		},
	},
	{
		Key: "wireless", Label: "Wireless", Group: "Network", Packages: []string{"wireless"},
		Fields: []Field{},
	},
	{
		Key: "system", Label: "System", Group: "System", Packages: []string{"system", "dropbear"},
		Fields: []Field{
			HostnameField("system.hostname", "Hostname", "system", "@system[0]", "hostname", RiskSafe, "1-63 letters, digits and hyphens; no leading or trailing hyphen."),
			Removable(StringField("system.timezone", "Timezone", "system", "@system[0]", "timezone", RiskSafe, "POSIX timezone string, a common city such as Asia/Kolkata, or a UTC offset such as UTC+5:30.")),
			Removable(StringField("system.zonename", "Zone name", "system", "@system[0]", "zonename", RiskSafe, "IANA zone name, e.g. Asia/Kolkata.")),
			Removable(BoolField("system.ntp.enabled", "NTP enabled", "system", "ntp", "enabled", RiskSafe, "Synchronise the clock over the network.")),
			Removable(ListField("system.ntp.server", "NTP servers", "system", "ntp", "server", RiskSafe, "One hostname or IP per line.", ValidNTPServer)),
			EnumField("dropbear.password_auth", "Password login", "dropbear", "@dropbear[0]", "PasswordAuth", RiskManagement, "Allow password login over SSH. Disabling it can lock out management access.", "on", "off"),
			EnumField("dropbear.root_password_auth", "Root password login", "dropbear", "@dropbear[0]", "RootPasswordAuth", RiskManagement, "Allow root to log in with a password over SSH.", "on", "off"),
			IntField("dropbear.port", "SSH port", "dropbear", "@dropbear[0]", "Port", 1, 65535, RiskManagement, "Port dropbear listens on."),
		},
	},
	{
		// Mount points (L19) are a typed catalog section.
		Key: "storage", Label: "Storage", Group: "System", Packages: []string{"fstab"},
		Fields: []Field{},
	},
	{
		// Lights (L19): one typed catalog section per LED.
		Key: "lights", Label: "Lights", Group: "System", Packages: []string{"system"},
		Fields: []Field{},
	},
	{
		// Static routes and routing rules are edited as typed catalog sections (L16).
		Key: "routes", Label: "Routes", Group: "Network", Packages: []string{"network"},
		Fields: []Field{},
	},
	{
		// Zone fields are built from the live zones by name (firewallFields). Port forwards
		// are a typed catalog section (L18).
		Key: "firewall", Label: "Firewall", Group: "Network", Packages: []string{"firewall"},
		Fields: []Field{
			Removable(BoolField("firewall.@defaults[0].flow_offloading", "Flow offloading", "firewall", "@defaults[0]", "flow_offloading", RiskDisruptive, "Faster routing when no speed shaper is used.")),
			Removable(BoolField("firewall.@defaults[0].flow_offloading_hw", "Hardware flow offloading", "firewall", "@defaults[0]", "flow_offloading_hw", RiskDisruptive, "Hardware fast path; it bypasses the speed shaper.")),
		},
	},
	SQMPage,
	{
		Key: "software", Label: "Software", Group: "Software", Packages: []string{},
		Fields: []Field{},
	},
	{
		Key: "advanced", Label: "Raw UCI", Group: "Advanced", Packages: []string{},
		Fields: []Field{},
	},
}

package settingscatalog

import (
	"net"
	"strconv"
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
		Key: "system", Label: "System", Group: "System", Packages: []string{"system"},
		Fields: []Field{
			HostnameField("system.hostname", "Hostname", "system", "@system[0]", "hostname", RiskSafe, "1-63 letters, digits and hyphens; no leading or trailing hyphen."),
			Removable(StringField("system.timezone", "Timezone", "system", "@system[0]", "timezone", RiskSafe, "POSIX timezone string, a common city such as Asia/Kolkata, or a UTC offset such as UTC+5:30.")),
			Removable(StringField("system.zonename", "Zone name", "system", "@system[0]", "zonename", RiskSafe, "IANA zone name, e.g. Asia/Kolkata.")),
			Removable(BoolField("system.ntp.enabled", "NTP enabled", "system", "ntp", "enabled", RiskSafe, "Synchronise the clock over the network.")),
			Removable(ListField("system.ntp.server", "NTP servers", "system", "ntp", "server", RiskSafe, "One hostname or IP per line.", ValidNTPServer)),
		},
	},
	{
		// L11: SSH and device web page. OpenManage reaches devices over SSH with its own key, so
		// password login can be turned off safely; where SSH listens cannot move to the internet
		// side (accessInterfaceGuard). The SSH port stays read-only: moving it needs the device
		// record updated first. Keys and the device password have their own flows.
		Key: "access", Label: "Access", Group: "System", Packages: []string{"dropbear", "uhttpd"},
		Fields: []Field{
			plain(EnumField("dropbear.password_auth", "Password login", "dropbear", "@dropbear[0]", "PasswordAuth", RiskDisruptive, "Allow password login over SSH. OpenManage uses its own key, so it keeps working when this is off.", "on", "off")),
			plain(EnumField("dropbear.root_password_auth", "Root password login", "dropbear", "@dropbear[0]", "RootPasswordAuth", RiskDisruptive, "Allow the root account to log in with a password over SSH.", "on", "off")),
			IntField("dropbear.port", "SSH port", "dropbear", "@dropbear[0]", "Port", 1, 65535, RiskManagement, "Port SSH listens on. Read-only here: OpenManage connects to this port."),
			Removable(StringField("dropbear.interface", "SSH listens on", "dropbear", "@dropbear[0]", "Interface", RiskDisruptive, "Name of the local network SSH answers on. Never an internet-side network.")),
			Removable(BoolField("dropbear.gatewayports", "SSH remote port forwards", "dropbear", "@dropbear[0]", "GatewayPorts", RiskDisruptive, "Let SSH users open ports for other computers on this device.")),
			Removable(ListField("uhttpd.listen_http", "Web page (HTTP) listens on", "uhttpd", "main", "listen_http", RiskDisruptive, "One address:port per line, for example 192.168.1.1:80. Use the HTTPS card to redirect to HTTPS.", ValidListenAddress)),
			Removable(ListField("uhttpd.listen_https", "Web page (HTTPS) listens on", "uhttpd", "main", "listen_https", RiskDisruptive, "One address:port per line, for example 192.168.1.1:443.", ValidListenAddress)),
			Removable(BoolField("uhttpd.rfc1918_filter", "Block DNS rebinding", "uhttpd", "main", "rfc1918_filter", RiskSafe, "Refuse web page requests that arrive from the internet side with a private address.")),
		},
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

// ValidListenAddress accepts one uhttpd listen entry: IPv4 or [IPv6] or 0.0.0.0, a colon, a port.
func ValidListenAddress(v string) string {
	host, port, err := net.SplitHostPort(v)
	if err != nil {
		return "use address:port, for example 192.168.1.1:80 or [::]:80"
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "the port must be 1-65535"
	}
	if net.ParseIP(host) == nil {
		return "the address must be an IP address, 0.0.0.0 or [::]"
	}
	return ""
}

// plain marks a field whose name only contains a secret word (a flag, not a secret).
func plain(f Field) Field {
	f.PlainOption = true
	return f
}

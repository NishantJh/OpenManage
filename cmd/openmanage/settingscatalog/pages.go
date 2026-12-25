package settingscatalog

import (
	"net"
	"regexp"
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
			NewField("network.lan.ipaddr", "LAN IPv4 address", "network", "lan", "ipaddr", KindIPv4, RiskManagement, "Static IPv4 address of the LAN interface, with or without a prefix (192.168.1.1 or 192.168.1.1/24).", ValidIPv4OrCIDR),
			IPv4Field("network.lan.netmask", "LAN netmask", "network", "lan", "netmask", RiskManagement, "Netmask of the LAN interface."),
			Removable(IPv4Field("network.lan.gateway", "LAN gateway", "network", "lan", "gateway", RiskManagement, "Default gateway for the LAN interface. Remove it when the LAN gets its address by DHCP.")),
			Removable(ListField("network.lan.dns", "LAN DNS servers", "network", "lan", "dns", RiskDisruptive, "One IPv4 address per line.", func(v string) string {
				ip := net.ParseIP(v)
				if ip == nil || ip.To4() == nil {
					return "DNS servers must be IPv4 addresses"
				}
				return ""
			})),
			EnumField("network.wan.proto", "WAN protocol", "network", "wan", "proto", RiskManagement, "How the WAN interface gets its address.", "static", "dhcp", "pppoe"),
			BoolField("network.globals.packet_steering", "Packet steering", "network", "globals", "packet_steering", RiskSafe, "Spread network work over CPU cores on multi-core routers."),
			// L13 global options. Removable so an undo can restore an option that was absent.
			Removable(NewField("network.globals.ula_prefix", "IPv6 private prefix (ULA)", "network", "globals", "ula_prefix", KindString, RiskDisruptive, "A private IPv6 network for this site, for example fd12:3456:789a::/48. Devices on it keep their addresses when the internet provider changes the public prefix.", ValidULAPrefix)),
			Removable(IntField("network.globals.steering_flows", "Packet steering flows", "network", "globals", "steering_flows", 0, 65535, RiskSafe, "How many connections to track for packet steering. 0 uses the default.")),
		},
	},
	{
		Key: "dhcp", Label: "DHCP and DNS", Group: "Network", Packages: []string{"dhcp"},
		Fields: []Field{
			StringField("dhcp.dnsmasq.domain", "Domain", "dhcp", "dnsmasq", "domain", RiskSafe, "DNS search domain handed out by dnsmasq."),
			Removable(ListField("dhcp.dnsmasq.server", "Upstream DNS servers", "dhcp", "dnsmasq", "server", RiskDisruptive, "One server per line, optionally with /domain/.", ValidUpstreamDNSServer)),
			IntField("dhcp.lan.start", "Start", "dhcp", "lan", "start", 0, 254, RiskDisruptive, "First address of the DHCP pool."),
			IntField("dhcp.lan.limit", "Limit", "dhcp", "lan", "limit", 1, 254, RiskDisruptive, "Number of addresses in the DHCP pool."),
			Removable(BoolField("dhcp.lan.ignore", "Turn off DHCP server on LAN", "dhcp", "lan", "ignore", RiskDisruptive, "Stop this device handing out addresses on the LAN.")),
			LeaseTimeField("dhcp.lan.leasetime", "dhcp", "lan"),
			// L15 resolver options. Names and aliases are catalog sections (sections.go).
			Removable(IntField("dhcp.dnsmasq.cachesize", "DNS cache size", "dhcp", "dnsmasq", "cachesize", 0, 10000, RiskSafe, "Number of DNS answers kept. 0 turns the cache off.")),
			Removable(BoolField("dhcp.dnsmasq.rebind_protection", "Rebind protection", "dhcp", "dnsmasq", "rebind_protection", RiskDisruptive, "Reject upstream DNS answers that point into the local network.")),
			Removable(BoolField("dhcp.dnsmasq.domainneeded", "Ignore plain names", "dhcp", "dnsmasq", "domainneeded", RiskSafe, "Do not send names without a dot to the upstream DNS servers.")),
			Removable(BoolField("dhcp.dnsmasq.boguspriv", "Block private reverse lookups", "dhcp", "dnsmasq", "boguspriv", RiskSafe, "Do not send reverse lookups for private addresses upstream.")),
			Removable(BoolField("dhcp.dnsmasq.expandhosts", "Add the domain to local names", "dhcp", "dnsmasq", "expandhosts", RiskSafe, "Append the local domain to plain host names.")),
			Removable(BoolField("dhcp.dnsmasq.logqueries", "Log DNS lookups", "dhcp", "dnsmasq", "logqueries", RiskSafe, "Write every DNS lookup to the device log (kept in memory, lost on reboot). Live connections uses it to show website names. The log shows which sites your devices visit.")),
			Removable(BoolField("dhcp.dnsmasq.authoritative", "Authoritative DHCP", "dhcp", "dnsmasq", "authoritative", RiskDisruptive, "Answer DHCP requests as the only DHCP server on the network.")),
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
			// L10: description and logging.
			Removable(StringField("system.description", "Description", "system", "@system[0]", "description", RiskSafe, "Free text shown next to this device in LuCI.")),
			Removable(NewField("system.log_ip", "Send logs to", "system", "@system[0]", "log_ip", KindString, RiskSafe, "Another computer that collects this device's logs (IP address or name).", validLogHost)),
			Removable(IntField("system.log_port", "Log server port", "system", "@system[0]", "log_port", 1, 65535, RiskSafe, "Port of the log server. 514 is usual.")),
			Removable(EnumField("system.log_proto", "Log protocol", "system", "@system[0]", "log_proto", RiskSafe, "How logs are sent to the log server.", "udp", "tcp")),
			Removable(IntField("system.log_size", "Log buffer size (KiB)", "system", "@system[0]", "log_size", 16, 65536, RiskSafe, "Size of the in-memory log.")),
			Removable(IntField("system.conloglevel", "Console log level", "system", "@system[0]", "conloglevel", 1, 8, RiskSafe, "1 shows only emergencies, 8 shows debug messages.")),
			Removable(IntField("system.cronloglevel", "Scheduled task log level", "system", "@system[0]", "cronloglevel", 0, 9, RiskSafe, "How much the task scheduler writes to the log. 5 is normal.")),
		},
	},
	{
		// L11: SSH and device web page. OpenManage reaches devices over SSH with its own key, so
		// password login can be turned off safely; where SSH listens cannot move to the internet
		// side (accessGuard). The SSH port stays read-only: moving it needs the device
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
		// Scheduled tasks (L20): /etc/crontabs/root, edited by typed operations, not UCI.
		Key: "tasks", Label: "Scheduled tasks", Group: "System", Packages: []string{"system"},
		Fields: []Field{},
	},
	{
		// Startup (L20): the init scripts and /etc/rc.local, edited by typed operations.
		Key: "startup", Label: "Startup", Group: "System", Packages: []string{"system"},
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
	UPnPPage,
	Mwan3Page,
	{
		// Dynamic DNS entries are a typed catalog section (L21). The account password has no
		// field here: it goes through Device secrets.
		Key: "ddns", Label: "Dynamic DNS", Group: "Network", Packages: []string{"ddns"},
		Fields: []Field{},
	},
	{
		// WireGuard tunnels are interfaces (Interfaces page, protocol WireGuard); the peers
		// are typed catalog sections. Keys go through Device secrets.
		Key: "wireguard", Label: "WireGuard", Group: "Network", Packages: []string{"network"},
		Fields: []Field{},
	},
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

// validLogHost accepts an IP address or a dotted host name.
func validLogHost(v string) string {
	if net.ParseIP(v) != nil || ValidNTPServer(v) == "" {
		return ""
	}
	return "Send logs to must be an IP address or a host name"
}

// ValidULAPrefix accepts an IPv6 unique local prefix (fc00::/7) no longer than /64.
func ValidULAPrefix(v string) string {
	ip, n, err := net.ParseCIDR(v)
	if err != nil || ip.To4() != nil {
		return "Use an IPv6 prefix such as fd12:3456:789a::/48"
	}
	if ip[0]&0xfe != 0xfc {
		return "A private IPv6 prefix must start with fd (fc00::/7)"
	}
	if ones, _ := n.Mask.Size(); ones < 7 || ones > 64 {
		return "The prefix length must be between 7 and 64"
	}
	return ""
}

var upnpInterfacePattern = regexp.MustCompile(`^[A-Za-z0-9_.:@-]{1,32}$`)

// UPnPPage is Network > UPnP (L21, miniupnpd). It is shown only when the device has the
// upnpd package. UPnP lets a program on the network open ports on its own, so it ships off:
// the page says so, and secure mode (a client may only open ports for its own address)
// is on unless someone turns it off.
var UPnPPage = Page{
	Key: "upnp", Label: "UPnP and NAT-PMP", Group: "Network", Packages: []string{"upnpd"},
	Fields: []Field{
		Removable(BoolField("upnpd.config.enabled", "UPnP service on", "upnpd", "@upnpd[0]", "enabled", RiskDisruptive, "Let games and apps on your network open ports on this device by themselves. Leave off unless a program needs it.")),
		Removable(BoolField("upnpd.config.enable_upnp", "Allow UPnP", "upnpd", "@upnpd[0]", "enable_upnp", RiskDisruptive, "Answer UPnP requests (used by most games and consoles).")),
		Removable(BoolField("upnpd.config.enable_natpmp", "Allow NAT-PMP", "upnpd", "@upnpd[0]", "enable_natpmp", RiskDisruptive, "Answer NAT-PMP and PCP requests (used by some Apple and torrent apps).")),
		Removable(BoolField("upnpd.config.secure_mode", "Secure mode", "upnpd", "@upnpd[0]", "secure_mode", RiskDisruptive, "Keep on: a computer may then only open ports that lead to itself. Off lets any program forward ports to any device.")),
		Removable(BoolField("upnpd.config.log_output", "Write to log", "upnpd", "@upnpd[0]", "log_output", RiskSafe, "Add each opened or closed port to the system log.")),
		Removable(NewField("upnpd.config.internal_iface", "Network it serves", "upnpd", "@upnpd[0]", "internal_iface", KindString, RiskDisruptive, "The local network UPnP answers on, usually lan. Never an internet-side network.", func(v string) string {
			if !upnpInterfacePattern.MatchString(v) {
				return "Network it serves must be a network name such as lan"
			}
			if v == "wan" || v == "wan6" {
				return "UPnP must not answer on the internet side"
			}
			return ""
		})),
		Removable(IntField("upnpd.config.port", "Service port", "upnpd", "@upnpd[0]", "port", 1024, 65535, RiskDisruptive, "Port the UPnP service listens on. 5000 is usual.")),
		Removable(IntField("upnpd.config.download", "Download speed it reports (kbit/s)", "upnpd", "@upnpd[0]", "download", 0, 10000000, RiskSafe, "Speed shown to programs that ask. Does not limit traffic.")),
		Removable(IntField("upnpd.config.upload", "Upload speed it reports (kbit/s)", "upnpd", "@upnpd[0]", "upload", 0, 10000000, RiskSafe, "Speed shown to programs that ask. Does not limit traffic.")),
	},
}

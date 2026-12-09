package settingscatalog

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

// DependsCond shows or requires an option only when another option in the same section
// has one of the listed values (docs/settings-full.md 6.2, L7).
type DependsCond struct {
	Option string   `json:"option"`
	In     []string `json:"in"`
}

// OwnerLink points a catalog section to its owning workflow instead of duplicating tables
// (Addresses for static leases, Wi-Fi > Networks for SSIDs, Connections > VLANs for bridge VLANs).
type OwnerLink struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	Help  string `json:"help"`
}

// CatalogOption describes one field inside a CatalogSection.
type CatalogOption struct {
	Name        string            `json:"name"`
	Label       string            `json:"label"`
	Help        string            `json:"help"`
	Kind        Kind              `json:"kind"` // string|enum|bool|int|port|portRange|ipv4|ipv6|cidr|mac|host|duration|list|ref
	Required    bool              `json:"required,omitempty"`
	Placeholder string            `json:"placeholder,omitempty"`
	Default     string            `json:"default,omitempty"`
	Options     []string          `json:"options,omitempty"`
	Words       map[string]string `json:"words,omitempty"`
	Ref         string            `json:"ref,omitempty"` // e.g. "firewall/zone", "network/interface"
	Depends     []DependsCond     `json:"depends,omitempty"`
	Level       string            `json:"level,omitempty"`   // "simple" | "advanced" | "expert"
	Restart     string            `json:"restart,omitempty"` // "none" | "service" | "wifi" | "interface"
	Min         *int              `json:"min,omitempty"`
	Max         *int              `json:"max,omitempty"`
	// Check is an extra server-side rule (not sent to the browser).
	Check func(string) string `json:"-"`
}

// CatalogSection describes one UCI section type rendered by generic L7 SectionForm/SectionList.
type CatalogSection struct {
	Page      string `json:"page"`
	Package   string `json:"package"`
	Type      string `json:"type"`
	Label     string `json:"label"`
	Singular  string `json:"singular"`
	Help      string `json:"help"`
	CanAdd    bool   `json:"can_add"`
	CanDelete bool   `json:"can_delete"`
	Ordered   bool   `json:"ordered"`
	TitleFrom string `json:"title_from"`
	// NameLabel, when set, makes the add form ask for the section name (a network needs one:
	// "guest", "lan2"). The name is sent as the new section's ID.
	NameLabel string          `json:"name_label,omitempty"`
	NameHelp  string          `json:"name_help,omitempty"`
	Level     string          `json:"level"`
	OwnerLink *OwnerLink      `json:"owner_link,omitempty"`
	Options   []CatalogOption `json:"options"`
}

var ip6hintPattern = regexp.MustCompile(`^[0-9a-fA-F]{1,8}$`)

// ZoneNamePattern is what a firewall zone name may be: short, so fw4 can build its chain names.
var ZoneNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,10}$`)

// wgNotTunnelDepends hides options a WireGuard tunnel does not use (port, bridge, IPv6 prefix).
var wgNotTunnelDepends = []DependsCond{{Option: "proto", In: []string{"static", "dhcp", "dhcpv6", "pppoe", "none"}}}

var sectionList = []CatalogSection{
	{
		Page:      "firewall",
		Package:   "firewall",
		Type:      "rule",
		Label:     "Traffic rules",
		Singular:  "rule",
		Help:      "Allow, block or reject traffic between firewall zones in order from top to bottom.",
		CanAdd:    true,
		CanDelete: true,
		Ordered:   true,
		TitleFrom: "name",
		Level:     "advanced",
		Options: []CatalogOption{
			{
				Name:        "name",
				Label:       "Rule name",
				Help:        "Short plain name for this rule.",
				Kind:        KindString,
				Required:    true,
				Placeholder: "Allow SSH from LAN",
				Level:       "advanced",
				Restart:     "service",
			},
			{
				Name:    "enabled",
				Label:   "Rule enabled",
				Help:    "Turn a rule off temporarily without deleting it.",
				Kind:    KindBool,
				Default: "1",
				Options: []string{"1", "0"},
				Words:   map[string]string{"1": "On", "0": "Off"},
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "src",
				Label:   "From zone",
				Help:    "Incoming firewall zone.",
				Kind:    KindEnum,
				Ref:     "firewall/zone",
				Default: "wan",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "dest",
				Label:   "To zone",
				Help:    "Destination zone (leave Default for traffic ending at the router itself).",
				Kind:    KindEnum,
				Ref:     "firewall/zone",
				Default: "",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "proto",
				Label:   "Protocol",
				Help:    "Network protocols matched by this rule.",
				Kind:    KindEnum,
				Default: "tcp",
				Options: []string{"tcp", "udp", "tcp udp", "icmp", "all"},
				Words: map[string]string{
					"tcp":     "TCP",
					"udp":     "UDP",
					"tcp udp": "TCP and UDP",
					"icmp":    "Ping (ICMP)",
					"all":     "Any protocol",
				},
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:        "dest_port",
				Label:       "Destination port",
				Help:        "Single port (e.g. 80) or range (e.g. 8000-8010) for TCP/UDP traffic.",
				Kind:        "portRange",
				Placeholder: "443",
				Depends:     []DependsCond{{Option: "proto", In: []string{"tcp", "udp", "tcp udp"}}},
				Level:       "advanced",
				Restart:     "service",
			},
			{
				Name:    "target",
				Label:   "Action",
				Help:    "What happens when a packet matches this rule.",
				Kind:    KindEnum,
				Default: "ACCEPT",
				Options: []string{"ACCEPT", "REJECT", "DROP"},
				Words: map[string]string{
					"ACCEPT": "Allow",
					"REJECT": "Refuse cleanly",
					"DROP":   "Drop silently",
				},
				Level:   "advanced",
				Restart: "service",
			},
		},
	},
	{
		Page:      "dhcp",
		Package:   "dhcp",
		Type:      "host",
		Label:     "Static address reservations",
		Singular:  "reservation",
		Help:      "Fixed IP reservations are managed in Addresses so free-IP checks and conflicts stay consistent.",
		Level:     "advanced",
		OwnerLink: &OwnerLink{Label: "Manage in Addresses", Path: "/addresses?tab=reservations", Help: "Add, edit or remove fixed IP reservations in Addresses."},
	},
	{
		Page:      "dhcp",
		Package:   "dhcp",
		Type:      "domain",
		Label:     "Local host names",
		Singular:  "host name",
		Help:      "Give a name on your network to an address, so devices can be reached by name.",
		CanAdd:    true,
		CanDelete: true,
		TitleFrom: "name",
		Level:     "advanced",
		Options: []CatalogOption{
			{Name: "name", Label: "Name", Help: "Host name, for example printer.lan.", Kind: KindString, Required: true, Placeholder: "printer.lan", Level: "advanced", Restart: "service"},
			{Name: "ip", Label: "Address", Help: "IPv4 address this name points to.", Kind: KindIPv4, Required: true, Placeholder: "192.168.1.20", Level: "advanced", Restart: "service"},
		},
	},
	{
		Page:      "dhcp",
		Package:   "dhcp",
		Type:      "cname",
		Label:     "Name aliases",
		Singular:  "alias",
		Help:      "Make one name point to another name, for example nas.lan to server.lan.",
		CanAdd:    true,
		CanDelete: true,
		TitleFrom: "cname",
		Level:     "advanced",
		Options: []CatalogOption{
			{Name: "cname", Label: "Alias", Help: "The extra name.", Kind: KindString, Required: true, Placeholder: "nas.lan", Level: "advanced", Restart: "service"},
			{Name: "target", Label: "Points to", Help: "The existing name it should lead to.", Kind: KindString, Required: true, Placeholder: "server.lan", Level: "advanced", Restart: "service"},
		},
	},
	{
		Page:      "storage",
		Package:   "fstab",
		Type:      "mount",
		Label:     "Mount points",
		Singular:  "mount point",
		Help:      "Attach a USB drive or partition at a folder. A wrong entry can stop the device from booting cleanly, so system folders are refused.",
		CanAdd:    true,
		CanDelete: true,
		TitleFrom: "target",
		Level:     "advanced",
		Options: []CatalogOption{
			{Name: "target", Label: "Folder", Help: "Where the drive appears, for example /mnt/usb.", Kind: KindString, Required: true, Placeholder: "/mnt/usb", Level: "advanced", Restart: "service", Check: ValidMountTarget},
			{Name: "uuid", Label: "Drive ID (UUID)", Help: "Preferred: the UUID of the partition, as shown by block info.", Kind: KindString, Placeholder: "1234-ABCD", Level: "advanced", Restart: "service"},
			{Name: "device", Label: "Device", Help: "Used only when there is no UUID, for example /dev/sda1.", Kind: KindString, Placeholder: "/dev/sda1", Level: "advanced", Restart: "service", Check: validMountDevice},
			{Name: "fstype", Label: "File system", Help: "Leave empty to detect it.", Kind: KindEnum, Options: []string{"ext4", "vfat", "ntfs", "exfat", "btrfs", "f2fs"}, Level: "advanced", Restart: "service"},
			{Name: "options", Label: "Options", Help: "Mount options, for example rw,noatime.", Kind: KindString, Level: "advanced", Restart: "service", Check: validMountOptions},
			{Name: "enabled", Label: "Mount at boot", Help: "Turn off to keep the entry without using it.", Kind: KindBool, Default: "1", Options: []string{"1", "0"}, Words: map[string]string{"1": "On", "0": "Off"}, Level: "advanced", Restart: "service"},
		},
	},
	{
		Page:      "ddns",
		Package:   "ddns",
		Type:      "service",
		Label:     "Dynamic DNS",
		Singular:  "dynamic DNS entry",
		Help:      "Keep a name such as home.example.net pointing at this network when the internet address changes. The account password is not shown or typed here: set it with Device secrets (Settings > System), which seals it and never shows it again.",
		CanAdd:    true,
		CanDelete: true,
		TitleFrom: "domain",
		NameLabel: "Entry name",
		NameHelp:  "A short lower-case name: letters, digits and underscore, for example myddns.",
		Level:     "advanced",
		Options: []CatalogOption{
			{Name: "enabled", Label: "Update this entry", Help: "Turn off to keep the entry without updating.", Kind: KindBool, Default: "0", Options: []string{"1", "0"}, Words: map[string]string{"1": "On", "0": "Off"}, Level: "advanced", Restart: "service"},
			{Name: "service_name", Label: "Provider", Help: "The provider name from the ddns-scripts list, for example duckdns.org or cloudflare.com-v4.", Kind: KindString, Required: true, Placeholder: "duckdns.org", Level: "advanced", Restart: "service", Check: validDDNSProvider},
			{Name: "domain", Label: "Domain to update", Help: "The name that should follow this network's address.", Kind: KindString, Required: true, Placeholder: "home.example.net", Level: "advanced", Restart: "service", Check: validDDNSHost},
			{Name: "lookup_host", Label: "Name to check", Help: "The name used to see whether the address already matches. Usually the same as the domain.", Kind: KindString, Placeholder: "home.example.net", Level: "advanced", Restart: "service", Check: validDDNSHost},
			{Name: "username", Label: "Account name", Help: "The user name or token name at the provider. The password goes in Device secrets.", Kind: KindString, Level: "advanced", Restart: "service", Check: validDDNSUsername},
			{Name: "use_ipv6", Label: "Address type", Help: "Which kind of internet address to publish.", Kind: KindEnum, Default: "0", Options: []string{"0", "1"}, Words: map[string]string{"0": "IPv4", "1": "IPv6"}, Level: "advanced", Restart: "service"},
			{Name: "ip_source", Label: "Where the address comes from", Help: "Network: a network on this device (use for a normal internet line). Web: ask an outside site what address you appear to have (use behind another router). Interface: a named port.", Kind: KindEnum, Default: "network", Options: []string{"network", "web", "interface"}, Words: map[string]string{"network": "A network on this device", "web": "Ask a web site", "interface": "A named port"}, Level: "advanced", Restart: "service"},
			{Name: "ip_network", Label: "Network", Help: "The network that holds the internet address, usually wan.", Kind: KindEnum, Ref: "network/interface", Default: "wan", Depends: []DependsCond{{Option: "ip_source", In: []string{"network"}}}, Level: "advanced", Restart: "service"},
			{Name: "ip_interface", Label: "Port", Help: "The port name, for example eth1 or pppoe-wan.", Kind: KindString, Placeholder: "eth1", Depends: []DependsCond{{Option: "ip_source", In: []string{"interface"}}}, Level: "advanced", Restart: "service", Check: validDDNSInterface},
			{Name: "check_interval", Label: "Check every", Help: "How often to look for an address change.", Kind: KindInt, Default: "10", Min: intPtr(1), Max: intPtr(1440), Level: "advanced", Restart: "service"},
			{Name: "check_unit", Label: "Check unit", Help: "Unit for the check interval.", Kind: KindEnum, Default: "minutes", Options: []string{"minutes", "hours"}, Words: map[string]string{"minutes": "Minutes", "hours": "Hours"}, Level: "advanced", Restart: "service"},
			{Name: "force_interval", Label: "Force an update every", Help: "Update even when nothing changed, so the provider does not expire the name. 72 hours is usual.", Kind: KindInt, Default: "72", Min: intPtr(1), Max: intPtr(8760), Level: "advanced", Restart: "service"},
			{Name: "force_unit", Label: "Force unit", Help: "Unit for the forced update.", Kind: KindEnum, Default: "hours", Options: []string{"hours", "days"}, Words: map[string]string{"hours": "Hours", "days": "Days"}, Level: "advanced", Restart: "service"},
		},
	},
	{
		Page:      "lights",
		Package:   "system",
		Type:      "led",
		Label:     "Lights",
		Singular:  "light",
		Help:      "What each light on the device shows. Choose Off to turn a light off; it stays off after a restart.",
		CanAdd:    false,
		CanDelete: false,
		TitleFrom: "name",
		Level:     "advanced",
		Options: []CatalogOption{
			{Name: "name", Label: "Name", Help: "Plain name of this light.", Kind: KindString, Level: "advanced", Restart: "none"},
			{Name: "trigger", Label: "Shows", Help: "When the light is on.", Kind: KindEnum, Options: []string{"none", "default-on", "heartbeat", "netdev", "timer", "usbport", "phy0tpt", "phy1tpt"}, Words: map[string]string{"none": "Off", "default-on": "Always on", "heartbeat": "Heartbeat blink", "netdev": "Network activity", "timer": "Slow blink", "usbport": "USB drive plugged in", "phy0tpt": "Wi-Fi 1 traffic", "phy1tpt": "Wi-Fi 2 traffic"}, Level: "advanced", Restart: "none"},
			{Name: "default", Label: "On at start", Help: "Whether the light is on before the device finishes starting.", Kind: KindBool, Options: []string{"1", "0"}, Words: map[string]string{"1": "On", "0": "Off"}, Level: "advanced", Restart: "none"},
		},
	},
	{
		Page:      "wireless",
		Package:   "wireless",
		Type:      "wifi-iface",
		Label:     "Wi-Fi networks",
		Singular:  "network",
		Help:      "Network names and passwords are managed on the Wi-Fi page so every AP stays in sync.",
		Level:     "advanced",
		OwnerLink: &OwnerLink{Label: "Manage in Wi-Fi", Path: "/wifi", Help: "Edit Wi-Fi networks, schedules and passwords on the Wi-Fi page."},
	},
	{
		Page:      "interfaces",
		Package:   "network",
		Type:      "bridge-vlan",
		Label:     "Bridge VLANs",
		Singular:  "VLAN",
		Help:      "Switch ports and VLANs are planned, tested and rolled back together under Connections.",
		Level:     "advanced",
		OwnerLink: &OwnerLink{Label: "Manage in Connections", Path: "/network/plan", Help: "Configure VLANs and port mappings under Connections."},
	},
	{
		Page:      "firewall",
		Package:   "firewall",
		Type:      "zone",
		Label:     "Zones",
		Singular:  "zone",
		Help:      "A zone groups networks that share firewall rules. Each network belongs to one zone. The zone OpenManage manages this device through must keep letting it in.",
		CanAdd:    true,
		CanDelete: true,
		TitleFrom: "name",
		Level:     "advanced",
		Options: []CatalogOption{
			{
				Name:        "name",
				Label:       "Name",
				Help:        "Short name, for example guest. Up to 11 letters, digits, dash or underscore.",
				Kind:        KindString,
				Required:    true,
				Placeholder: "guest",
				Level:       "advanced",
				Restart:     "service",
				Check: func(v string) string {
					if !ZoneNamePattern.MatchString(v) {
						return "zone name must start with a letter and be 1 to 11 letters, digits, dash or underscore"
					}
					return ""
				},
			},
			{
				Name:        "network",
				Label:       "Networks in this zone",
				Help:        "Network names separated by spaces, for example lan guest. A network can be in one zone only.",
				Kind:        KindString,
				Placeholder: "lan",
				Level:       "advanced",
				Restart:     "service",
			},
			{
				Name:    "input",
				Label:   "Traffic to this device",
				Help:    "What happens to traffic from this zone aimed at the device itself.",
				Kind:    KindEnum,
				Options: []string{"ACCEPT", "REJECT", "DROP"},
				Words:   map[string]string{"ACCEPT": "Allow", "REJECT": "Refuse (tell the sender)", "DROP": "Drop quietly"},
				Default: "REJECT",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "output",
				Label:   "Traffic from this device",
				Help:    "What happens to traffic the device sends into this zone.",
				Kind:    KindEnum,
				Options: []string{"ACCEPT", "REJECT", "DROP"},
				Words:   map[string]string{"ACCEPT": "Allow", "REJECT": "Refuse (tell the sender)", "DROP": "Drop quietly"},
				Default: "ACCEPT",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "forward",
				Label:   "Traffic between networks in this zone",
				Help:    "What happens to traffic that goes from one network of this zone to another.",
				Kind:    KindEnum,
				Options: []string{"ACCEPT", "REJECT", "DROP"},
				Words:   map[string]string{"ACCEPT": "Allow", "REJECT": "Refuse (tell the sender)", "DROP": "Drop quietly"},
				Default: "REJECT",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "masq",
				Label:   "Share one internet address (NAT)",
				Help:    "On for the zone that faces the internet.",
				Kind:    KindBool,
				Default: "0",
				Options: []string{"0", "1"},
				Words:   map[string]string{"0": "No", "1": "Yes"},
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "mtu_fix",
				Label:   "Fix packet size (MSS clamping)",
				Help:    "On for the zone that faces the internet when some sites hang.",
				Kind:    KindBool,
				Default: "0",
				Options: []string{"0", "1"},
				Words:   map[string]string{"0": "No", "1": "Yes"},
				Level:   "expert",
				Restart: "service",
			},
		},
	},
	{
		Page:      "interfaces",
		Package:   "network",
		Type:      "interface",
		Label:     "Networks",
		Singular:  "network",
		Help:      "Add or remove a network (LAN, guest, second WAN). The network OpenManage manages this device through cannot be removed or moved here; use its address fields above.",
		CanAdd:    true,
		CanDelete: true,
		TitleFrom: "proto",
		NameLabel: "Network name",
		NameHelp:  "A short lower-case name: letters, digits and underscore, at most 15, starting with a letter. For example guest or lan2.",
		Level:     "advanced",
		Options: []CatalogOption{
			{
				Name:     "proto",
				Label:    "How it gets an address",
				Help:     "Static: you choose the address. DHCP: another device gives it. PPPoE: internet login (set the password in the guided setup). Unmanaged: the device leaves it alone.",
				Kind:     KindEnum,
				Required: true,
				Options:  []string{"static", "dhcp", "dhcpv6", "pppoe", "wireguard", "none"},
				Words:    map[string]string{"static": "Fixed address", "dhcp": "From a DHCP server", "dhcpv6": "IPv6 from the provider", "pppoe": "PPPoE login", "wireguard": "WireGuard tunnel", "none": "Unmanaged"},
				Default:  "static",
				Level:    "advanced",
				Restart:  "interface",
			},
			{
				Name:        "device",
				Depends:     wgNotTunnelDepends,
				Label:       "Port or bridge",
				Help:        "The port or bridge this network uses, for example br-guest or eth1.",
				Kind:        KindString,
				Placeholder: "br-lan",
				Level:       "advanced",
				Restart:     "interface",
			},
			{
				Name:        "ipaddr",
				Label:       "Address",
				Help:        "Address with prefix, for example 192.168.20.1/24.",
				Kind:        "cidr",
				Placeholder: "192.168.20.1/24",
				Depends:     []DependsCond{{Option: "proto", In: []string{"static"}}},
				Level:       "advanced",
				Restart:     "interface",
			},
			{
				Name:    "gateway",
				Label:   "Gateway",
				Help:    "Next hop for a fixed-address network. Leave empty on a local network.",
				Kind:    KindIPv4,
				Depends: []DependsCond{{Option: "proto", In: []string{"static"}}},
				Level:   "advanced",
				Restart: "interface",
			},
			{
				Name:    "username",
				Label:   "PPPoE username",
				Help:    "The password is never entered here.",
				Kind:    KindString,
				Depends: []DependsCond{{Option: "proto", In: []string{"pppoe"}}},
				Level:   "advanced",
				Restart: "interface",
			},
			wgListenPortOption,
			wgAddressesOption,
			{
				Name:    "ip6assign",
				Depends: wgNotTunnelDepends,
				Label:   "IPv6 prefix to hand out",
				Help:    "Size of the IPv6 block this network gets from the provider's prefix, for example 64. Leave empty for no IPv6 on this network.",
				Kind:    KindInt,
				Min:     intPtr(1),
				Max:     intPtr(64),
				Level:   "advanced",
				Restart: "interface",
			},
			{
				Name:        "ip6hint",
				Depends:     wgNotTunnelDepends,
				Label:       "IPv6 subnet number",
				Help:        "Hexadecimal number that picks which block of the prefix this network uses, for example 1a.",
				Kind:        KindString,
				Placeholder: "1a",
				Level:       "expert",
				Restart:     "interface",
				Check: func(v string) string {
					if !ip6hintPattern.MatchString(v) {
						return "IPv6 subnet number must be 1 to 8 hexadecimal digits"
					}
					return ""
				},
			},
			{
				Name:    "ip6addr",
				Label:   "IPv6 address",
				Help:    "Fixed IPv6 address with prefix, for example 2001:db8::1/64.",
				Kind:    "ipv6cidr",
				Depends: []DependsCond{{Option: "proto", In: []string{"static"}}},
				Level:   "advanced",
				Restart: "interface",
			},
			{
				Name:    "ip6gw",
				Label:   "IPv6 gateway",
				Help:    "Next hop for a fixed-address network.",
				Kind:    "ipv6",
				Depends: []DependsCond{{Option: "proto", In: []string{"static"}}},
				Level:   "advanced",
				Restart: "interface",
			},
			{
				Name:    "reqprefix",
				Label:   "IPv6 prefix to ask for",
				Help:    "auto lets the provider decide; no asks for none; a number asks for that prefix size.",
				Kind:    KindEnum,
				Options: []string{"auto", "no", "48", "52", "56", "60", "62", "64"},
				Words:   map[string]string{"auto": "Provider decides", "no": "None"},
				Depends: []DependsCond{{Option: "proto", In: []string{"dhcpv6"}}},
				Level:   "advanced",
				Restart: "interface",
			},
			{
				Name:    "reqaddress",
				Label:   "IPv6 address request",
				Help:    "try asks for an address and goes on without one; force needs one; none asks for none.",
				Kind:    KindEnum,
				Options: []string{"try", "force", "none"},
				Words:   map[string]string{"try": "Ask, go on without", "force": "Must get one", "none": "Do not ask"},
				Depends: []DependsCond{{Option: "proto", In: []string{"dhcpv6"}}},
				Level:   "advanced",
				Restart: "interface",
			},
			{
				Name:    "metric",
				Label:   "Priority",
				Help:    "Lower numbers are preferred when several networks reach the internet.",
				Kind:    KindInt,
				Level:   "expert",
				Restart: "interface",
			},
			{
				Name:    "mtu",
				Label:   "MTU",
				Help:    "Largest packet size. Leave empty unless your provider says otherwise.",
				Kind:    KindInt,
				Min:     intPtr(576),
				Max:     intPtr(9000),
				Level:   "expert",
				Restart: "interface",
			},
			{
				Name:    "disabled",
				Label:   "Turned off",
				Help:    "Keep the network but bring it down.",
				Kind:    KindBool,
				Default: "0",
				Options: []string{"0", "1"},
				Words:   map[string]string{"0": "No", "1": "Yes"},
				Level:   "advanced",
				Restart: "interface",
			},
		},
	},
	{
		Page:      "interfaces",
		Package:   "network",
		Type:      "device",
		Label:     "Ports and bridges",
		Singular:  "bridge",
		Help:      "Group ports into a bridge, or set a port's size and address. Switch VLANs stay under Connections.",
		CanAdd:    true,
		CanDelete: true,
		TitleFrom: "name",
		Level:     "advanced",
		Options: []CatalogOption{
			{
				Name:        "name",
				Label:       "Name",
				Help:        "For example br-guest.",
				Kind:        KindString,
				Required:    true,
				Placeholder: "br-guest",
				Level:       "advanced",
				Restart:     "interface",
			},
			{
				Name:    "type",
				Label:   "Kind",
				Help:    "A bridge joins several ports into one network.",
				Kind:    KindEnum,
				Options: []string{"bridge", "8021q", "macvlan"},
				Words:   map[string]string{"bridge": "Bridge", "8021q": "VLAN on a port", "macvlan": "Second address on a port"},
				Default: "bridge",
				Level:   "advanced",
				Restart: "interface",
			},
			{
				Name:        "ports",
				Label:       "Ports",
				Help:        "Ports in the bridge, separated by spaces.",
				Kind:        KindString,
				Placeholder: "lan3 lan4",
				Level:       "advanced",
				Restart:     "interface",
			},
			{
				Name:    "mtu",
				Label:   "MTU",
				Help:    "Largest packet size. Leave empty unless you know you need it.",
				Kind:    KindInt,
				Min:     intPtr(576),
				Max:     intPtr(9000),
				Level:   "expert",
				Restart: "interface",
			},
		},
	},
	{
		Page:      "routes",
		Package:   "network",
		Type:      "route",
		Label:     "Static IPv4 routes",
		Singular:  "route",
		Help:      "Send traffic for one network to a specific gateway. Routes are tried in order.",
		CanAdd:    true,
		CanDelete: true,
		Ordered:   true,
		TitleFrom: "target",
		Level:     "advanced",
		Options: []CatalogOption{
			{
				Name:     "interface",
				Label:    "Interface",
				Help:     "Interface this route uses.",
				Kind:     KindEnum,
				Ref:      "network/interface",
				Required: true,
				Level:    "advanced",
				Restart:  "service",
			},
			{
				Name:        "target",
				Label:       "Target network",
				Help:        "Destination address or network, for example 192.168.2.0/24 or a single address.",
				Kind:        KindString,
				Required:    true,
				Placeholder: "192.168.2.0/24",
				Level:       "advanced",
				Restart:     "service",
			},
			{
				Name:    "netmask",
				Label:   "Netmask",
				Help:    "Old-style netmask, used only when the target has no /prefix.",
				Kind:    KindIPv4,
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "gateway",
				Label:   "Gateway",
				Help:    "Next hop address. Leave empty for a directly connected network.",
				Kind:    KindIPv4,
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "metric",
				Label:   "Metric",
				Help:    "Lower numbers are tried first.",
				Kind:    KindInt,
				Default: "0",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "disabled",
				Label:   "Disabled",
				Help:    "Keep the route but stop using it.",
				Kind:    KindBool,
				Default: "0",
				Options: []string{"0", "1"},
				Words:   map[string]string{"0": "No", "1": "Yes"},
				Level:   "advanced",
				Restart: "service",
			},
		},
	},
	{
		Page:      "routes",
		Package:   "network",
		Type:      "route6",
		Label:     "Static IPv6 routes",
		Singular:  "route",
		Help:      "Send IPv6 traffic for one network to a specific gateway.",
		CanAdd:    true,
		CanDelete: true,
		Ordered:   true,
		TitleFrom: "target",
		Level:     "advanced",
		Options: []CatalogOption{
			{
				Name:     "interface",
				Label:    "Interface",
				Help:     "Interface this route uses.",
				Kind:     KindEnum,
				Ref:      "network/interface",
				Required: true,
				Level:    "advanced",
				Restart:  "service",
			},
			{
				Name:        "target",
				Label:       "Target network",
				Help:        "Destination IPv6 network, for example 2001:db8:1::/64.",
				Kind:        KindString,
				Required:    true,
				Placeholder: "2001:db8:1::/64",
				Level:       "advanced",
				Restart:     "service",
			},
			{
				Name:    "gateway",
				Label:   "Gateway",
				Help:    "Next hop IPv6 address.",
				Kind:    "ipv6",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "metric",
				Label:   "Metric",
				Help:    "Lower numbers are tried first.",
				Kind:    KindInt,
				Default: "0",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "disabled",
				Label:   "Disabled",
				Help:    "Keep the route but stop using it.",
				Kind:    KindBool,
				Default: "0",
				Options: []string{"0", "1"},
				Words:   map[string]string{"0": "No", "1": "Yes"},
				Level:   "advanced",
				Restart: "service",
			},
		},
	},
	{
		Page:      "routes",
		Package:   "network",
		Type:      "rule",
		Label:     "IPv4 routing rules",
		Singular:  "rule",
		Help:      "Choose which routing table a packet uses, by source, destination or incoming interface.",
		CanAdd:    true,
		CanDelete: true,
		Ordered:   true,
		TitleFrom: "lookup",
		Level:     "advanced",
		Options: []CatalogOption{
			{
				Name:    "in",
				Label:   "From interface",
				Help:    "Only packets arriving on this interface match.",
				Kind:    KindEnum,
				Ref:     "network/interface",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "out",
				Label:   "To interface",
				Help:    "Only packets leaving on this interface match.",
				Kind:    KindEnum,
				Ref:     "network/interface",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:        "src",
				Label:       "Source address",
				Help:        "Source address or network to match.",
				Kind:        KindString,
				Placeholder: "192.168.1.0/24",
				Level:       "advanced",
				Restart:     "service",
			},
			{
				Name:        "dest",
				Label:       "Destination address",
				Help:        "Destination address or network to match.",
				Kind:        KindString,
				Placeholder: "0.0.0.0/0",
				Level:       "advanced",
				Restart:     "service",
			},
			{
				Name:     "lookup",
				Label:    "Routing table",
				Help:     "Table to use, for example main or a number you created.",
				Kind:     KindString,
				Required: true,
				Default:  "main",
				Level:    "advanced",
				Restart:  "service",
			},
			{
				Name:    "priority",
				Label:   "Priority",
				Help:    "Lower numbers are checked first.",
				Kind:    KindInt,
				Default: "1000",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "disabled",
				Label:   "Disabled",
				Help:    "Keep the rule but stop using it.",
				Kind:    KindBool,
				Default: "0",
				Options: []string{"0", "1"},
				Words:   map[string]string{"0": "No", "1": "Yes"},
				Level:   "advanced",
				Restart: "service",
			},
		},
	},
	{
		Page:      "routes",
		Package:   "network",
		Type:      "rule6",
		Label:     "IPv6 routing rules",
		Singular:  "rule",
		Help:      "Choose which IPv6 routing table a packet uses.",
		CanAdd:    true,
		CanDelete: true,
		Ordered:   true,
		TitleFrom: "lookup",
		Level:     "advanced",
		Options: []CatalogOption{
			{
				Name:    "in",
				Label:   "From interface",
				Help:    "Only packets arriving on this interface match.",
				Kind:    KindEnum,
				Ref:     "network/interface",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "out",
				Label:   "To interface",
				Help:    "Only packets leaving on this interface match.",
				Kind:    KindEnum,
				Ref:     "network/interface",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:        "src",
				Label:       "Source address",
				Help:        "Source IPv6 address or network to match.",
				Kind:        KindString,
				Placeholder: "2001:db8::/64",
				Level:       "advanced",
				Restart:     "service",
			},
			{
				Name:        "dest",
				Label:       "Destination address",
				Help:        "Destination IPv6 address or network to match.",
				Kind:        KindString,
				Placeholder: "::/0",
				Level:       "advanced",
				Restart:     "service",
			},
			{
				Name:     "lookup",
				Label:    "Routing table",
				Help:     "Table to use, for example main or a number you created.",
				Kind:     KindString,
				Required: true,
				Default:  "main",
				Level:    "advanced",
				Restart:  "service",
			},
			{
				Name:    "priority",
				Label:   "Priority",
				Help:    "Lower numbers are checked first.",
				Kind:    KindInt,
				Default: "1000",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "disabled",
				Label:   "Disabled",
				Help:    "Keep the rule but stop using it.",
				Kind:    KindBool,
				Default: "0",
				Options: []string{"0", "1"},
				Words:   map[string]string{"0": "No", "1": "Yes"},
				Level:   "advanced",
				Restart: "service",
			},
		},
	},
	{
		Page:      "firewall",
		Package:   "firewall",
		Type:      "redirect",
		Label:     "Port forwards",
		Singular:  "port forward",
		Help:      "Send a port from the internet to a device on your network.",
		CanAdd:    true,
		CanDelete: true,
		Ordered:   true,
		TitleFrom: "name",
		Level:     "advanced",
		Options: []CatalogOption{
			{
				Name:        "name",
				Label:       "Name",
				Help:        "Short plain name, for example Game server.",
				Kind:        KindString,
				Required:    true,
				Placeholder: "Game server",
				Level:       "advanced",
				Restart:     "service",
			},
			{
				Name:    "proto",
				Label:   "Protocol",
				Help:    "Protocol this forward accepts.",
				Kind:    KindEnum,
				Default: "tcp",
				Options: []string{"tcp", "udp", "tcp udp"},
				Words:   map[string]string{"tcp": "TCP", "udp": "UDP", "tcp udp": "TCP and UDP"},
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "src",
				Label:   "From zone",
				Help:    "Zone the traffic arrives from, usually wan.",
				Kind:    KindEnum,
				Ref:     "firewall/zone",
				Default: "wan",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:        "src_dport",
				Label:       "External port",
				Help:        "Port on the internet side: one port (25565) or a range (8000-8010).",
				Kind:        "portRange",
				Required:    true,
				Placeholder: "25565",
				Level:       "advanced",
				Restart:     "service",
			},
			{
				Name:    "dest",
				Label:   "To zone",
				Help:    "Zone of the device inside your network, usually lan.",
				Kind:    KindEnum,
				Ref:     "firewall/zone",
				Default: "lan",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:        "dest_ip",
				Label:       "Device address",
				Help:        "IPv4 address of the device that receives the traffic.",
				Kind:        KindIPv4,
				Required:    true,
				Placeholder: "192.168.1.50",
				Level:       "advanced",
				Restart:     "service",
			},
			{
				Name:    "dest_port",
				Label:   "Device port",
				Help:    "Port on the device. Leave empty to use the external port.",
				Kind:    "portRange",
				Level:   "advanced",
				Restart: "service",
			},
			{
				Name:    "enabled",
				Label:   "Enabled",
				Help:    "Turn the forward off without deleting it.",
				Kind:    KindBool,
				Default: "1",
				Options: []string{"0", "1"},
				Words:   map[string]string{"0": "Off", "1": "On"},
				Level:   "advanced",
				Restart: "service",
			},
		},
	},
}

// Sections returns copies of all catalog sections served via /api/config-schema.
func Sections() []CatalogSection {
	out := make([]CatalogSection, len(sectionList))
	for i, s := range sectionList {
		out[i] = s
		out[i].Options = append([]CatalogOption(nil), s.Options...)
	}
	return out
}

// LookupSection finds one catalog section by UCI package and section type.
func LookupSection(pkg, secType string) (CatalogSection, bool) {
	for _, s := range sectionList {
		if s.Package == pkg && s.Type == secType {
			return s, true
		}
	}
	return CatalogSection{}, false
}

// OptionVisible reports whether all Depends conditions for opt are satisfied by values.
func OptionVisible(opt CatalogOption, values map[string]string) bool {
	for _, cond := range opt.Depends {
		cur := values[cond.Option]
		matched := false
		for _, want := range cond.In {
			if cur == want {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

var sectionValuePlainPattern = regexp.MustCompile(`^[A-Za-z0-9 ._:/()-]{1,128}$`)

func validPortNumber(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n >= 1 && n <= 65535
}

func validPortOrRange(s string) bool {
	if s == "" {
		return true
	}
	for _, part := range strings.Fields(s) {
		if a, b, ok := strings.Cut(part, "-"); ok {
			p1, e1 := strconv.Atoi(a)
			p2, e2 := strconv.Atoi(b)
			if e1 != nil || e2 != nil || p1 < 1 || p2 > 65535 || p1 > p2 {
				return false
			}
		} else if !validPortNumber(part) {
			return false
		}
	}
	return true
}

// ValidateSectionValues enforces required options, Depends visibility, and per-option syntax
// for add_section / section edits matching a catalog section.
func ValidateSectionValues(sec CatalogSection, values map[string]string) string {
	if sec.OwnerLink != nil {
		return fmt.Sprintf("%s must be edited in %s", sec.Label, sec.OwnerLink.Label)
	}
	if sec.Package == "firewall" && sec.Type == "forwarding" && values["src"] != "" && values["src"] == values["dest"] {
		return "Choose two different zones; traffic inside one zone is set on the zone itself"
	}
	byName := make(map[string]CatalogOption, len(sec.Options))
	for _, opt := range sec.Options {
		byName[opt.Name] = opt
	}
	for _, opt := range sec.Options {
		if !OptionVisible(opt, values) {
			continue
		}
		v := strings.TrimSpace(values[opt.Name])
		if opt.Required && v == "" {
			return opt.Label + " is required"
		}
		if v == "" {
			continue
		}
		if msg := validateCatalogOptionValue(opt, v); msg != "" {
			return msg
		}
	}
	for name, val := range values {
		opt, ok := byName[name]
		if !ok {
			if !sectionValuePlainPattern.MatchString(val) && val != "" {
				return "option " + name + " contains unsupported characters"
			}
			continue
		}
		if !OptionVisible(opt, values) && val != "" {
			return fmt.Sprintf("%s only applies when its condition is selected", opt.Label)
		}
	}
	return ""
}

// ValidateSectionOptionValues checks only the options a caller supplies, without requiring
// the rest of the section: an edit may set one value and leave the others as they are.
func ValidateSectionOptionValues(sec CatalogSection, values map[string]string) string {
	byName := make(map[string]CatalogOption, len(sec.Options))
	for _, opt := range sec.Options {
		byName[opt.Name] = opt
	}
	for name, val := range values {
		opt, ok := byName[name]
		if !ok {
			if val != "" && !sectionValuePlainPattern.MatchString(val) {
				return "option " + name + " contains unsupported characters"
			}
			continue
		}
		if val == "" {
			continue
		}
		if msg := validateCatalogOptionValue(opt, val); msg != "" {
			return msg
		}
	}
	return ""
}

func validateCatalogOptionValue(opt CatalogOption, v string) string {
	if opt.Name == "ports" {
		v = strings.Join(strings.Fields(v), " ") // one port per line or space-separated
	}
	if opt.Check != nil {
		return opt.Check(v)
	}
	switch opt.Kind {
	case KindEnum:
		if len(opt.Options) > 0 {
			for _, o := range opt.Options {
				if o == v {
					return ""
				}
			}
			return opt.Label + " has an unsupported choice"
		}
		if !HostnamePattern.MatchString(v) && !sectionValuePlainPattern.MatchString(v) {
			return opt.Label + " contains invalid characters"
		}
	case KindBool:
		if v != "0" && v != "1" {
			return opt.Label + " must be On or Off"
		}
	case "port":
		if !validPortNumber(v) {
			return opt.Label + " must be a port number between 1 and 65535"
		}
	case "portRange":
		if !validPortOrRange(v) {
			return opt.Label + " must be a port (e.g. 443) or range (e.g. 8000-8010)"
		}
	case KindIPv4:
		if ip := net.ParseIP(v); ip == nil || ip.To4() == nil {
			return opt.Label + " must be a valid IPv4 address"
		}
	case "ipv6":
		if ip := net.ParseIP(v); ip == nil || ip.To4() != nil {
			return opt.Label + " must be a valid IPv6 address"
		}
	case "ipv6cidr":
		if ip, _, err := net.ParseCIDR(v); err != nil || ip.To4() != nil {
			return opt.Label + " must be an IPv6 address with prefix (for example 2001:db8::1/64)"
		}
	case "cidr":
		if _, _, err := net.ParseCIDR(v); err != nil {
			return opt.Label + " must be valid CIDR notation (for example 192.168.1.0/24)"
		}
	case KindInt:
		n, err := strconv.Atoi(v)
		if err != nil {
			return opt.Label + " must be a whole number"
		}
		if opt.Min != nil && n < *opt.Min {
			return fmt.Sprintf("%s must be at least %d", opt.Label, *opt.Min)
		}
		if opt.Max != nil && n > *opt.Max {
			return fmt.Sprintf("%s must be at most %d", opt.Label, *opt.Max)
		}
	default:
		if !sectionValuePlainPattern.MatchString(v) {
			return opt.Label + " contains invalid characters"
		}
	}
	return ""
}

// protectedMountTargets are folders a mount must never cover.
var protectedMountTargets = []string{"/", "/overlay", "/rom", "/etc", "/bin", "/sbin", "/lib", "/usr", "/var", "/tmp", "/proc", "/sys", "/dev", "/root", "/www", "/boot"}

// ValidMountTarget refuses folders that would hide the running system.
func ValidMountTarget(v string) string {
	const problem = "folder must be an absolute path such as /mnt/usb, and cannot be a system folder"
	if !strings.HasPrefix(v, "/") || strings.Contains(v, "..") || !sectionValuePlainPattern.MatchString(v) {
		return problem
	}
	clean := strings.TrimRight(v, "/")
	if clean == "" {
		return problem
	}
	for _, p := range protectedMountTargets {
		if clean == p || (p != "/" && strings.HasPrefix(clean, p+"/") && p != "/var" && p != "/tmp") {
			return problem
		}
	}
	return ""
}

func validMountDevice(v string) string {
	if !strings.HasPrefix(v, "/dev/") || !sectionValuePlainPattern.MatchString(v) {
		return "device must look like /dev/sda1"
	}
	return ""
}

var mountOptionsPattern = regexp.MustCompile(`^[A-Za-z0-9_=,.-]{1,128}$`)

func validMountOptions(v string) string {
	if !mountOptionsPattern.MatchString(v) {
		return "options may only hold letters, digits and , = . _ -"
	}
	return ""
}

var (
	ddnsProviderPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	ddnsUsernamePattern  = regexp.MustCompile(`^[A-Za-z0-9._@+:-]{1,128}$`)
	ddnsHostPattern      = regexp.MustCompile(`^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)*[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	ddnsInterfacePattern = regexp.MustCompile(`^[A-Za-z0-9_.:@-]{1,32}$`)
)

func validDDNSProvider(v string) string {
	if !ddnsProviderPattern.MatchString(v) {
		return "Provider must be a name such as duckdns.org"
	}
	return ""
}

func validDDNSHost(v string) string {
	if len(v) > 253 || !ddnsHostPattern.MatchString(v) {
		return "Enter a host name such as home.example.net"
	}
	return ""
}

func validDDNSUsername(v string) string {
	if !ddnsUsernamePattern.MatchString(v) {
		return "Account name may use letters, digits and . _ @ + : -"
	}
	return ""
}

func validDDNSInterface(v string) string {
	if !ddnsInterfacePattern.MatchString(v) {
		return "Port must be a port name such as eth1"
	}
	return ""
}

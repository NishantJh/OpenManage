package main

import (
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The settings schema registry describes every UCI option OpenManage can show and,
// later, change. The browser renders forms from GET /api/config-schema; the server
// re-validates every value before a change is previewed. Fields outside this
// registry can only be edited through the admin raw editor (not yet implemented).

type settingKind string

const (
	kindString   settingKind = "string"
	kindEnum     settingKind = "enum"
	kindBool     settingKind = "bool"
	kindInt      settingKind = "int"
	kindHostname settingKind = "hostname"
	kindIPv4     settingKind = "ipv4"
	kindList     settingKind = "list"
	kindSecret   settingKind = "secret"
)

// riskClass says how disruptive a change to this field is. Disruptive changes need
// an explicit opt-in when applied; management-class changes additionally need typed
// device-name confirmation and a reachability preflight, because they can cut the
// path OpenManage uses to reach the device.
type riskClass string

const (
	riskSafe       riskClass = "safe"
	riskDisruptive riskClass = "disruptive"
	riskManagement riskClass = "management"
)

type settingField struct {
	Key            string      `json:"key"`
	Label          string      `json:"label"`
	Kind           settingKind `json:"kind"`
	Editable       bool        `json:"editable"`
	Options        []string    `json:"options,omitempty"`
	Min            *int        `json:"min,omitempty"`
	Max            *int        `json:"max,omitempty"`
	Secret         bool        `json:"secret"`
	UnlockRequired bool        `json:"unlock_required"`
	// Group names the UCI section a per-device field belongs to (wireless interfaces).
	Group string `json:"group,omitempty"`
	// SectionType, when set, must match the live section type before the field is
	// readable or writable. It stops a field from silently landing on another section type.
	SectionType string    `json:"-"`
	Risk        riskClass `json:"risk"`
	// Removable means a batch may delete the option (restore "absent"), not only set it.
	// Only the roaming-profile options are removable, so an undo can restore a missing value.
	Removable bool `json:"-"`
	// Management marks address fields on the interface that carries the management path.
	// Only these need the typed device name and a verified reconnect at the new address.
	Management bool `json:"management,omitempty"`
	// PlainOption exempts a field from the secret-name heuristic when its name merely
	// contains a trigger word (ft_psk_generate_local is a flag, not a passphrase).
	PlainOption bool   `json:"-"`
	Help        string `json:"help"`
	Config      string `json:"config"`
	Section     string `json:"section"`
	Option      string `json:"option"`
	// validate returns a problem, or "" when the value is acceptable. It is not
	// serialized; the browser only sees the metadata above.
	validate func(string) string
}

type settingsPage struct {
	Key      string         `json:"key"`
	Label    string         `json:"label"`
	Group    string         `json:"group"`
	Packages []string       `json:"packages"`
	Fields   []settingField `json:"fields"`
}

func intPtr(v int) *int { return &v }

func field(key, label, config, section, option string, kind settingKind, risk riskClass, help string, validate func(string) string) settingField {
	return settingField{Key: key, Label: label, Kind: kind, Risk: risk, Help: help, Config: config, Section: section, Option: option, validate: validate}
}

func enumField(key, label, config, section, option string, risk riskClass, help string, options ...string) settingField {
	f := field(key, label, config, section, option, kindEnum, risk, help, func(v string) string {
		for _, o := range options {
			if v == o {
				return ""
			}
		}
		return label + " must be one of " + strings.Join(options, ", ")
	})
	f.Options = append([]string(nil), options...)
	return f
}

func stringField(key, label, config, section, option string, risk riskClass, help string) settingField {
	return field(key, label, config, section, option, kindString, risk, help, func(v string) string {
		if len(v) > 1024 || strings.ContainsAny(v, "\x00\r\n") {
			return label + " must be at most 1024 characters and cannot contain line breaks"
		}
		return ""
	})
}

func ssidField(key, label, config, section, option string, risk riskClass, help string) settingField {
	f := field(key, label, config, section, option, kindString, risk, help, func(v string) string {
		if len(v) < 1 || len(v) > 32 || strings.IndexFunc(v, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			return "SSID must be 1-32 bytes and cannot contain control characters"
		}
		return ""
	})
	return requireUnlock(f)
}

// requireUnlock marks a field whose existing value may only be changed after an explicit unlock.
func requireUnlock(f settingField) settingField {
	f.UnlockRequired = true
	return f
}

// leaseTimePattern is a dnsmasq lease time: whole seconds, or a whole number of s, m, h, d or w.
var leaseTimePattern = regexp.MustCompile(`^[1-9][0-9]{0,8}[smhdw]?$`)

// validLeaseTime refuses text dnsmasq would not start with, and leases under two minutes
// (dnsmasq's own floor), so a typo cannot stop DHCP for the whole network.
func validLeaseTime(v string) string {
	const problem = "lease time must be a whole number followed by m, h, d or w (for example 12h), at least 2 minutes, or 'infinite'"
	if v == "infinite" {
		return ""
	}
	if !leaseTimePattern.MatchString(v) {
		return problem
	}
	unit := map[byte]int{'s': 1, 'm': 60, 'h': 3600, 'd': 86400, 'w': 604800}
	seconds, digits := 1, v
	if mult, ok := unit[v[len(v)-1]]; ok {
		seconds, digits = mult, v[:len(v)-1]
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n*seconds < 120 {
		return problem
	}
	return ""
}

func leaseTimeField(key, config, section string) settingField {
	return field(key, "Lease time", config, section, "leasetime", kindString, riskDisruptive, "How long a device keeps its address, e.g. 12h.", validLeaseTime)
}

// countryCodes are the ISO 3166-1 alpha-2 codes, plus "00" (the world regulatory domain).
var countryCodes = strings.Fields(`00 AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ
	CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR
	GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP
	KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ
	NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW
	SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ
	UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW`)

func channelField(key, label, config, section, option string, risk riskClass, help string) settingField {
	return field(key, label, config, section, option, kindString, risk, help, func(v string) string {
		if v == "auto" {
			return ""
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 233 || strconv.Itoa(n) != v {
			return "channel must be 'auto' or a number from 1 to 233"
		}
		return ""
	})
}

func intField(key, label, config, section, option string, min, max int, risk riskClass, help string) settingField {
	f := field(key, label, config, section, option, kindInt, risk, help, func(v string) string {
		n, err := strconv.Atoi(v)
		if err != nil || n < min || n > max || strconv.Itoa(n) != v {
			return label + " must be a whole number between " + strconv.Itoa(min) + " and " + strconv.Itoa(max)
		}
		return ""
	})
	f.Min, f.Max = intPtr(min), intPtr(max)
	return f
}

func boolField(key, label, config, section, option string, risk riskClass, help string) settingField {
	return field(key, label, config, section, option, kindBool, risk, help, func(v string) string {
		if v != "0" && v != "1" {
			return label + " must be 0 or 1"
		}
		return ""
	})
}

func hostnameField(key, label, config, section, option string, risk riskClass, help string) settingField {
	return field(key, label, config, section, option, kindHostname, risk, help, func(v string) string {
		if !hostnamePattern.MatchString(v) {
			return "hostname must be 1-63 letters, digits and hyphens, and cannot start or end with a hyphen"
		}
		return ""
	})
}

func ipv4Field(key, label, config, section, option string, risk riskClass, help string) settingField {
	return field(key, label, config, section, option, kindIPv4, risk, help, func(v string) string {
		ip := net.ParseIP(v)
		if ip == nil || ip.To4() == nil {
			return label + " must be an IPv4 address"
		}
		return ""
	})
}

func listField(key, label, config, section, option string, risk riskClass, help string, item func(string) string) settingField {
	return field(key, label, config, section, option, kindList, risk, help, func(v string) string {
		lines := strings.Split(v, "\n")
		if len(lines) > maxListEntries {
			return label + " can have at most " + strconv.Itoa(maxListEntries) + " entries"
		}
		seen := map[string]bool{}
		for _, line := range lines {
			if line == "" {
				return label + " needs at least one entry and cannot contain blank lines"
			}
			if seen[line] {
				return label + " lists " + line + " more than once"
			}
			seen[line] = true
			if msg := item(line); msg != "" {
				return msg
			}
		}
		return ""
	})
}

// maxListEntries bounds an edited list option, such as NTP servers.
const maxListEntries = 8

// validNTPServer accepts a dotted hostname (each label a valid hostname) or an IP address.
func validNTPServer(v string) string {
	if net.ParseIP(v) != nil {
		return ""
	}
	if len(v) <= 253 {
		ok := true
		for _, label := range strings.Split(v, ".") {
			if !hostnamePattern.MatchString(label) {
				ok = false
				break
			}
		}
		if ok {
			return ""
		}
	}
	return "NTP servers must be hostnames or IP addresses"
}

// sharedSettingKeys are the safe keys the fleet profile (plan.md Section 14, S1) may carry.
// They are removable so an undo can restore an option that was absent before the profile.
var sharedSettingKeys = []string{"system.timezone", "system.zonename", "system.ntp.enabled", "system.ntp.server", "dhcp.dnsmasq.domain", "dhcp.dnsmasq.server", "dhcp.lan.leasetime"}

// settingsPages is the LuCI-like menu. Each page lists the UCI packages it shows and
// the curated fields OpenManage understands; the read-only view also shows every
// other option in those packages, redacted.
var settingsPages = []settingsPage{
	{
		Key: "interfaces", Label: "Interfaces", Group: "Network", Packages: []string{"network"},
		Fields: []settingField{
			enumField("network.lan.proto", "LAN protocol", "network", "lan", "proto", riskManagement, "How the LAN interface gets its address.", "static", "dhcp", "pppoe"),
			ipv4Field("network.lan.ipaddr", "LAN IPv4 address", "network", "lan", "ipaddr", riskManagement, "Static IPv4 address of the LAN interface."),
			ipv4Field("network.lan.netmask", "LAN netmask", "network", "lan", "netmask", riskManagement, "Netmask of the LAN interface."),
			ipv4Field("network.lan.gateway", "LAN gateway", "network", "lan", "gateway", riskManagement, "Default gateway for the LAN interface."),
			listField("network.lan.dns", "LAN DNS servers", "network", "lan", "dns", riskDisruptive, "One IPv4 address per line.", func(v string) string {
				ip := net.ParseIP(v)
				if ip == nil || ip.To4() == nil {
					return "DNS servers must be IPv4 addresses"
				}
				return ""
			}),
			enumField("network.wan.proto", "WAN protocol", "network", "wan", "proto", riskManagement, "How the WAN interface gets its address.", "static", "dhcp", "pppoe"),
		},
	},
	{
		Key: "dhcp", Label: "DHCP and DNS", Group: "Network", Packages: []string{"dhcp"},
		Fields: []settingField{
			stringField("dhcp.dnsmasq.domain", "Domain", "dhcp", "dnsmasq", "domain", riskSafe, "DNS search domain handed out by dnsmasq."),
			removable(listField("dhcp.dnsmasq.server", "Upstream DNS servers", "dhcp", "dnsmasq", "server", riskDisruptive, "One server per line, optionally with /domain/.", validUpstreamDNSServer)),
			intField("dhcp.lan.start", "Start", "dhcp", "lan", "start", 0, 254, riskDisruptive, "First address of the DHCP pool."),
			intField("dhcp.lan.limit", "Limit", "dhcp", "lan", "limit", 1, 254, riskDisruptive, "Number of addresses in the DHCP pool."),
			removable(boolField("dhcp.lan.ignore", "DHCP server off on LAN", "dhcp", "lan", "ignore", riskDisruptive, "1 stops this device handing out addresses on the LAN, 0 turns it back on.")),
			leaseTimeField("dhcp.lan.leasetime", "dhcp", "lan"),
		},
	},
	{
		Key: "wireless", Label: "Wireless", Group: "Network", Packages: []string{"wireless"},
		Fields: []settingField{},
	},
	{
		Key: "system", Label: "System", Group: "System", Packages: []string{"system", "dropbear"},
		Fields: []settingField{
			hostnameField("system.hostname", "Hostname", "system", "@system[0]", "hostname", riskSafe, "1-63 letters, digits and hyphens; no leading or trailing hyphen."),
			removable(stringField("system.timezone", "Timezone", "system", "@system[0]", "timezone", riskSafe, "POSIX timezone string, a common city such as Asia/Kolkata, or a UTC offset such as UTC+5:30.")),
			removable(stringField("system.zonename", "Zone name", "system", "@system[0]", "zonename", riskSafe, "IANA zone name, e.g. Asia/Kolkata.")),
			removable(boolField("system.ntp.enabled", "NTP enabled", "system", "ntp", "enabled", riskSafe, "Synchronise the clock over the network.")),
			removable(listField("system.ntp.server", "NTP servers", "system", "ntp", "server", riskSafe, "One hostname or IP per line.", validNTPServer)),
			enumField("dropbear.password_auth", "Password login", "dropbear", "@dropbear[0]", "PasswordAuth", riskManagement, "Allow password login over SSH. Disabling it can lock out management access.", "on", "off"),
			enumField("dropbear.root_password_auth", "Root password login", "dropbear", "@dropbear[0]", "RootPasswordAuth", riskManagement, "Allow root to log in with a password over SSH.", "on", "off"),
			intField("dropbear.port", "SSH port", "dropbear", "@dropbear[0]", "Port", 1, 65535, riskManagement, "Port dropbear listens on."),
		},
	},
	{
		// Zone fields are built from the live zones by name (firewallFields).
		Key: "firewall", Label: "Firewall", Group: "Network", Packages: []string{"firewall"},
		Fields: []settingField{},
	},
	{
		Key: "software", Label: "Software", Group: "Software", Packages: []string{},
		Fields: []settingField{},
	},
	{
		Key: "advanced", Label: "Raw UCI", Group: "Advanced", Packages: []string{},
		Fields: []settingField{},
	},
}

// getConfigSchema serves the settings schema to the browser. It is metadata only;
// nothing here can change a device.
func (a *app) getConfigSchema(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_config_schema") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	pages := make([]settingsPage, len(settingsPages))
	for i, page := range settingsPages {
		pages[i] = page
		pages[i].Fields = append([]settingField(nil), page.Fields...)
		for j := range pages[i].Fields {
			pages[i].Fields[j].Editable = canDo(user.Role, "edit_settings_fields") && batchEditableField(pages[i].Fields[j])
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"pages": pages})
}

// batchEditableField is deliberately narrower than the read-only schema. Secret
// fields stay locked pending encrypted changeset storage, while management-path
// fields need a separate typed-confirmation and reachability workflow.
func batchEditableField(f settingField) bool {
	looksSecret := !f.PlainOption && (secretOption.MatchString(f.Option) || secretOption.MatchString(f.Key))
	if f.validate == nil || f.Secret || f.Risk == riskManagement || looksSecret {
		return false
	}
	switch f.Kind {
	case kindString, kindEnum, kindBool, kindInt, kindHostname, kindIPv4:
		return true
	case kindList:
		// NTP lists cannot affect clients; the upstream DNS list is allowed only with its
		// strict IP/domain validator and the disruption acknowledgement.
		return f.Risk == riskSafe || (f.Config == "dhcp" && f.Option == "server")
	default:
		return false
	}
}

// addressEditableField allows the address options that can move a device. The engine only
// accepts them on the interface carrying the management address, and only with the typed
// device name. Protocol and device changes stay read-only.
func addressEditableField(f settingField) bool {
	if f.Config != "network" || f.Risk != riskManagement || f.Secret || f.validate == nil {
		return false
	}
	switch f.Option {
	case "ipaddr", "netmask", "gateway":
		return true
	}
	return false
}

func settingsField(key string) (settingField, bool) {
	for _, page := range settingsPages {
		for _, f := range page.Fields {
			if f.Key == key {
				return f, true
			}
		}
	}
	if f, ok := wirelessFieldByKey(key); ok {
		return f, true
	}
	if f, ok := networkInterfaceFieldByKey(key); ok {
		return f, true
	}
	if f, ok := firewallFieldByKey(key); ok {
		return f, true
	}
	return dhcpFieldByKey(key)
}

// Firewall zones are found by their type and shown by their name, never by position: the
// order of zones differs between devices and changes when a zone is added.
var firewallKeyPattern = regexp.MustCompile(`^firewall\.(@zone\[[0-9]{1,3}\]|[A-Za-z0-9_-]{1,48})\.(input|output|forward)$`)

func firewallFieldByKey(key string) (settingField, bool) {
	m := firewallKeyPattern.FindStringSubmatch(key)
	if m == nil {
		return settingField{}, false
	}
	return firewallZoneField(m[1], m[2], ""), true
}

// firewallZoneField builds one policy field of a zone. The section must be a zone on the
// device before the field is read or written.
func firewallZoneField(section, option, zoneName string) settingField {
	label, risk := "Zone "+option, riskManagement
	if zoneName != "" {
		label = zoneName + " zone " + option
	}
	help := map[string]string{
		"input":   "Default policy for traffic entering this zone.",
		"output":  "Default policy for traffic leaving this zone.",
		"forward": "Default policy for traffic forwarded through this zone.",
	}[option]
	if option == "forward" {
		risk = riskDisruptive
	}
	f := enumField("firewall."+section+"."+option, label, "firewall", section, option, risk, help, "ACCEPT", "REJECT", "DROP")
	f.SectionType = "zone"
	return f
}

// firewallFields lists the policy fields of every live zone, labelled with the zone's name.
func firewallFields(cfg uciConfig) []settingField {
	var zones []string
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) == 2 && parts[0] == "firewall" && typ == "zone" {
			zones = append(zones, parts[1])
		}
	}
	sort.Slice(zones, func(i, j int) bool { return naturalLess(zones[i], zones[j]) })
	var out []settingField
	for _, zone := range zones {
		name := cfg["firewall."+zone+".name"]
		if name == "" {
			name = zone
		}
		for _, option := range []string{"input", "output", "forward"} {
			out = append(out, firewallZoneField(zone, option, name))
		}
	}
	return out
}

// Wi-Fi settings belong to named or anonymous sections that differ per device, so the
// fields are built from the section name instead of a fixed list. The section's
// existence and type are checked against the live configuration before any write.
var wirelessKeyPattern = regexp.MustCompile(`^wireless\.(@?[A-Za-z0-9_-]{1,48}(?:\[[0-9]{1,3}\])?)\.([a-z0-9_]{1,24})$`)

func wirelessFieldByKey(key string) (settingField, bool) {
	m := wirelessKeyPattern.FindStringSubmatch(key)
	if m == nil {
		return settingField{}, false
	}
	return wirelessField(m[1], m[2])
}

func wirelessField(section, option string) (settingField, bool) {
	key := "wireless." + section + "." + option
	var f settingField
	switch option {
	case "ssid":
		f = ssidField(key, "SSID", "wireless", section, option, riskDisruptive, "Network name broadcast by this interface.")
		f.SectionType = "wifi-iface"
	case "encryption":
		f = requireUnlock(enumField(key, "Encryption", "wireless", section, option, riskDisruptive, "Wireless security mode. Changing it makes every client rejoin.", "psk2", "psk2+ccmp", "psk-mixed", "sae", "sae-mixed"))
		f.SectionType = "wifi-iface"
	case "disabled":
		f = boolField(key, "Interface disabled", "wireless", section, option, riskDisruptive, "1 turns this network off, 0 turns it on.")
		f.SectionType = "wifi-iface"
		f.Removable = true // a mesh-off fix undo restores "unset"
	case "wds":
		f = boolField(key, "WDS (wireless bridging)", "wireless", section, option, riskDisruptive, "1 lets other access points link to this one over Wi-Fi.")
		f.SectionType = "wifi-iface"
	case "hidden":
		f = boolField(key, "Hidden network", "wireless", section, option, riskDisruptive, "1 stops the SSID being broadcast.")
		f.SectionType = "wifi-iface"
		f.Removable = true
	case "isolate":
		f = boolField(key, "Client isolation", "wireless", section, option, riskDisruptive, "1 stops clients on this network talking to each other.")
		f.SectionType = "wifi-iface"
		f.Removable = true
	case "network":
		f = stringField(key, "Network", "wireless", section, option, riskDisruptive, "The network interface this Wi-Fi network is attached to.")
		f.SectionType = "wifi-iface"
	case "wmm":
		f = boolField(key, "WMM", "wireless", section, option, riskDisruptive, "1 enables Wi-Fi multimedia quality-of-service.")
		f.SectionType = "wifi-iface"
		f.Removable = true
	case "dtim_period":
		f = intField(key, "DTIM period", "wireless", section, option, 1, 255, riskDisruptive, "Beacon interval multiplier for power-saving clients.")
		f.SectionType = "wifi-iface"
		f.Removable = true
	case "max_inactivity":
		f = intField(key, "Maximum inactivity", "wireless", section, option, 0, 86400, riskDisruptive, "Seconds before an idle client is disconnected; 0 uses the driver default.")
		f.SectionType = "wifi-iface"
		f.Removable = true
	case "txpower":
		f = intField(key, "Transmit power", "wireless", section, option, 0, 30, riskDisruptive, "Radio transmit power in dBm; 0 uses the driver default.")
		f.SectionType = "wifi-device"
		f.Removable = true
	case "ieee80211w":
		f = enumField(key, "Management frame protection (802.11w)", "wireless", section, option, riskDisruptive, "0 off, 1 optional (older phones still join), 2 required.", "0", "1", "2")
		f.SectionType = "wifi-iface"
		f.Removable = true // a best-practice fix undo restores "unset"
	case "channel":
		f = channelField(key, "Channel", "wireless", section, option, riskDisruptive, "Radio channel, or 'auto'.")
		f.SectionType = "wifi-device"
	case "htmode":
		f = enumField(key, "HT mode", "wireless", section, option, riskDisruptive, "802.11 mode of the radio.", "HT20", "HT40", "VHT20", "VHT40", "VHT80", "HE20", "HE40", "HE80")
		f.SectionType = "wifi-device"
		f.Removable = true
	case "country":
		f = enumField(key, "Country code", "wireless", section, option, riskDisruptive,
			"Two-letter ISO country code for the radio.", countryCodes...)
		f.SectionType = "wifi-device"
		f.Removable = true
	case "ieee80211r", "ieee80211k", "bss_transition", "ft_over_ds", "ft_psk_generate_local":
		f = roamingBoolField(key, option, section)
	case "mobility_domain":
		f = field(key, "Mobility domain", "wireless", section, option, kindString, riskDisruptive,
			"Four hexadecimal characters; must be identical on every access point offering the network.", func(v string) string {
				if !mobilityDomainPattern.MatchString(v) {
					return "mobility domain must be exactly four hexadecimal characters"
				}
				return ""
			})
		f.SectionType = "wifi-iface"
		f.Removable = true
	case "reassociation_deadline":
		f = intField(key, "Reassociation deadline", "wireless", section, option, 1000, 65535, riskDisruptive, "Fast-roaming reassociation window in time units (1000 is the default).")
		f.SectionType = "wifi-iface"
		f.Removable = true
	default:
		return settingField{}, false
	}
	f.Group = section
	return f, true
}

var mobilityDomainPattern = regexp.MustCompile(`^[0-9a-fA-F]{4}$`)

var roamingBoolLabels = map[string]string{
	"ieee80211r": "Fast roaming (802.11r)", "ieee80211k": "Neighbour reports (802.11k)",
	"bss_transition": "Network steering (802.11v)", "ft_over_ds": "Fast roaming over the distribution system",
	"ft_psk_generate_local": "Derive fast-roaming keys locally",
}

// roamingBoolField is a UCI boolean on a wifi-iface. It accepts UCI's own spellings so an
// original value such as "true" can be restored exactly by an undo.
func roamingBoolField(key, option, section string) settingField {
	label := roamingBoolLabels[option]
	f := field(key, label, "wireless", section, option, kindBool, riskDisruptive, label+".", func(v string) string {
		if _, ok := uciBoolValue(v); !ok {
			return label + " must be 0 or 1"
		}
		return ""
	})
	f.SectionType = "wifi-iface"
	f.Removable = true
	f.PlainOption = option == "ft_psk_generate_local"
	return f
}

// uciBoolValue parses UCI boolean spellings.
func uciBoolValue(v string) (bool, bool) {
	switch strings.ToLower(v) {
	case "1", "true", "on", "yes", "enabled":
		return true, true
	case "0", "false", "off", "no", "disabled":
		return false, true
	}
	return false, false
}

// detectDNSService reports which local DNS/DHCP services the configuration runs.
func detectDNSService(cfg uciConfig) (dnsmasqSection, odhcpdSection string) {
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "dhcp" {
			continue
		}
		if typ == "dnsmasq" || parts[1] == "dnsmasq" {
			dnsmasqSection = parts[1]
		}
		if typ == "odhcpd" || parts[1] == "odhcpd" {
			odhcpdSection = parts[1]
		}
	}
	return dnsmasqSection, odhcpdSection
}

var dhcpKeyPattern = regexp.MustCompile(`^dhcp\.(@?[A-Za-z0-9_-]{1,48}(?:\[[0-9]{1,3}\])?)\.([a-z0-9_]{1,24})$`)

func dhcpFieldByKey(key string) (settingField, bool) {
	m := dhcpKeyPattern.FindStringSubmatch(key)
	if m == nil {
		return settingField{}, false
	}
	return dhcpField(m[1], m[2])
}

func validDNSOption(v string) string {
	parts := strings.SplitN(v, ",", 2)
	if len(parts) != 2 || parts[1] == "" {
		return "use code,value, e.g. 6,192.168.1.10"
	}
	switch parts[0] {
	case "3":
		if ip := net.ParseIP(parts[1]); ip == nil || ip.To4() == nil {
			return "DHCP option 3 needs an IPv4 router address"
		}
	case "6":
		for _, server := range strings.Split(parts[1], ",") {
			if ip := net.ParseIP(strings.TrimSpace(server)); ip == nil {
				return "DHCP option 6 needs DNS server addresses"
			}
		}
	case "15":
		if strings.ContainsAny(parts[1], " \t/") {
			return "DHCP option 15 needs a domain name"
		}
	default:
		return "only DHCP options 3 (router), 6 (DNS) and 15 (domain) can be shared"
	}
	return ""
}

func validUpstreamDNSServer(v string) string {
	value := strings.TrimSpace(v)
	host := value
	if strings.HasPrefix(value, "/") {
		parts := strings.Split(value, "/")
		if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
			return "use /domain/server, e.g. /example.com/192.0.2.53"
		}
		host = parts[2]
	} else if strings.Contains(value, "/") {
		parts := strings.SplitN(value, "/", 2)
		if parts[0] == "" || parts[1] == "" {
			return "use domain/server, e.g. example.com/192.0.2.53"
		}
		host = parts[0]
	}
	if net.ParseIP(host) == nil {
		return "upstream DNS servers must be IP addresses"
	}
	return ""
}

func dhcpField(section, option string) (settingField, bool) {
	key := "dhcp." + section + "." + option
	var f settingField
	if section == "dnsmasq" || strings.Contains(section, "dnsmasq") {
		switch option {
		case "domain":
			f = stringField(key, "Domain", "dhcp", section, option, riskSafe, "DNS search domain handed out by dnsmasq.")
		case "local":
			f = stringField(key, "Local domain", "dhcp", section, option, riskSafe, "Local domain served by dnsmasq.")
		case "rebind_protection":
			f = boolField(key, "Rebind protection", "dhcp", section, option, riskDisruptive, "Reject upstream DNS answers that point into the local network.")
		case "server":
			f = listField(key, "Upstream DNS servers", "dhcp", section, option, riskDisruptive, "One server per line, optionally with /domain/.", validUpstreamDNSServer)
		case "cachesize":
			f = intField(key, "DNS cache size", "dhcp", section, option, 0, 1000000, riskSafe, "Number of DNS answers dnsmasq caches.")
		default:
			return settingField{}, false
		}
	} else {
		switch option {
		case "start":
			f = intField(key, "DHCP pool start", "dhcp", section, option, 0, 254, riskDisruptive, "First address of the DHCP pool.")
		case "limit":
			f = intField(key, "DHCP pool size", "dhcp", section, option, 1, 254, riskDisruptive, "Number of addresses in the DHCP pool.")
		case "leasetime":
			f = leaseTimeField(key, "dhcp", section)
		case "ignore":
			f = boolField(key, "DHCP server off", "dhcp", section, option, riskDisruptive, "1 stops this device handing out addresses on this pool.")
			f.Removable = true
		case "dhcp_option":
			f = listField(key, "DHCP options", "dhcp", section, option, riskDisruptive, "One code,value per line: 3 router, 6 DNS, 15 domain.", validDNSOption)
			f.Removable = true
		default:
			return settingField{}, false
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

// dhcpFields lists dnsmasq and pool fields from the live configuration.
func dhcpFields(cfg uciConfig) []settingField {
	dnsmasqSection, _ := detectDNSService(cfg)
	var out []settingField
	if dnsmasqSection != "" {
		for _, option := range []string{"domain", "local", "rebind_protection", "server", "cachesize"} {
			if f, ok := dhcpField(dnsmasqSection, option); ok {
				out = append(out, f)
			}
		}
	}
	var pools []string
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) == 2 && parts[0] == "dhcp" && typ == "dhcp" {
			pools = append(pools, parts[1])
		}
	}
	sort.Strings(pools)
	for _, pool := range pools {
		for _, option := range []string{"start", "limit", "leasetime", "ignore", "dhcp_option"} {
			if f, ok := dhcpField(pool, option); ok {
				out = append(out, f)
			}
		}
	}
	return out
}

var networkInterfaceKeyPattern = regexp.MustCompile(`^network\.([A-Za-z0-9_-]{1,48})\.([a-z0-9_]{1,24})$`)

func networkInterfaceFieldByKey(key string) (settingField, bool) {
	m := networkInterfaceKeyPattern.FindStringSubmatch(key)
	if m == nil {
		return settingField{}, false
	}
	return networkInterfaceField(m[1], m[2])
}

// networkInterfaceField builds one field for a live network interface. Management-risk
// semantics are conservative: proto and addressing changes always need the typed device
// name, even when the section is not the management address. A different device or bridge
// is disruptive and needs the disruption acknowledgement.
func networkInterfaceField(section, option string) (settingField, bool) {
	key := "network." + section + "." + option
	var f settingField
	switch option {
	case "proto":
		f = enumField(key, section+" protocol", "network", section, "proto", riskManagement, "How this interface gets its address.", "static", "dhcp", "pppoe", "none")
	case "ipaddr":
		f = ipv4Field(key, section+" IPv4 address", "network", section, "ipaddr", riskManagement, "Static IPv4 address of this interface.")
	case "netmask":
		f = ipv4Field(key, section+" netmask", "network", section, "netmask", riskManagement, "Netmask of this interface.")
	case "gateway":
		f = ipv4Field(key, section+" gateway", "network", section, "gateway", riskManagement, "Default gateway for this interface.")
	case "device":
		// A different bridge or kernel interface is disruptive, but it is not the address
		// management uses. Address fields stay read-only; this one needs the disruption ack.
		f = stringField(key, section+" device", "network", section, "device", riskDisruptive, "Kernel interface or bridge this network uses.")
	case "dns":
		f = listField(key, section+" DNS servers", "network", section, "dns", riskDisruptive, "One IPv4 address per line.", func(v string) string {
			ip := net.ParseIP(v)
			if ip == nil || ip.To4() == nil {
				return "DNS servers must be IPv4 addresses"
			}
			return ""
		})
	case "mtu":
		f = intField(key, section+" MTU", "network", section, "mtu", 576, 9000, riskDisruptive, "Largest packet this interface sends.")
	case "peerdns":
		f = boolField(key, section+" use peer DNS", "network", section, "peerdns", riskDisruptive, "Accept DNS servers from the peer.")
	case "ipv6":
		f = boolField(key, section+" IPv6", "network", section, "ipv6", riskDisruptive, "Enable IPv6 on this interface.")
	case "username":
		f = stringField(key, section+" PPPoE username", "network", section, "username", riskDisruptive, "PPPoE account name. The password is not shown or changed here.")
	default:
		return settingField{}, false
	}
	f.Group = section
	f.SectionType = "interface"
	return f, true
}

// interfaceIsManagement reports whether changing this interface can cut the SSH path used
// to manage the device. A static address is matched directly; a DHCP LAN interface has no
// ipaddr in the export, so it is treated as the management path instead of guessing.
func interfaceIsManagement(cfg uciConfig, section, managementAddress string) bool {
	if managementAddress == "" {
		return false
	}
	path := "network." + section
	if containsAddressValue(cfg[path+".ipaddr"], managementAddress) {
		return true
	}
	return section == "lan" && cfg[path+".proto"] == "dhcp"
}

// interfaceFields builds editable fields for every live network interface. Address fields
// on the management interface are marked Management: the batch engine requires the typed
// device name and verifies a reconnect at the new address before confirming. The interface
// protocol and device stay read-only on the management path, because DHCP or a different
// bridge cannot be verified at a known address.
func interfaceFields(cfg uciConfig, managementAddress string) []settingField {
	var sections []string
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) == 2 && parts[0] == "network" && typ == "interface" {
			sections = append(sections, parts[1])
		}
	}
	sort.Strings(sections)
	var out []settingField
	for _, section := range sections {
		path := "network." + section
		management := interfaceIsManagement(cfg, section, managementAddress)
		add := func(option string) {
			if f, ok := networkInterfaceField(section, option); ok {
				out = append(out, f)
			}
		}
		if management {
			// Protocol stays visible but read-only: it cannot be verified at a known address.
			// Device/bridge is not listed, because it would be batch-editable and could cut
			// the management path.
			add("proto")
			if cfg[path+".proto"] == "static" {
				for _, option := range []string{"ipaddr", "netmask", "gateway"} {
					if f, ok := networkInterfaceField(section, option); ok {
						f.Management = true
						out = append(out, f)
					}
				}
			}
		} else {
			add("proto")
			add("ipaddr")
			add("netmask")
			add("gateway")
			if f, ok := networkInterfaceField(section, "device"); ok {
				out = append(out, asChoice(f, networkDeviceNames(cfg)))
			}
		}
		add("dns")
		add("mtu")
		add("peerdns")
		add("ipv6")
		if cfg[path+".proto"] == "pppoe" {
			add("username")
		}
	}
	return out
}

// wirelessFields lists the Wi-Fi fields present on one device: radio settings for every
// wifi-device and network settings for every access-point wifi-iface.
func wirelessFields(cfg uciConfig) []settingField {
	var sections []string
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) == 2 && parts[0] == "wireless" && (typ == "wifi-device" || typ == "wifi-iface") {
			sections = append(sections, parts[1])
		}
	}
	sort.Slice(sections, func(i, j int) bool { return naturalLess(sections[i], sections[j]) })
	var out []settingField
	for _, section := range sections {
		path := "wireless." + section
		if cfg[path] == "wifi-device" {
			for _, option := range []string{"channel", "htmode", "country", "txpower"} {
				if f, ok := wirelessField(section, option); ok {
					out = append(out, f)
				}
			}
			continue
		}
		if mode := cfg[path+".mode"]; mode != "" && mode != "ap" {
			continue
		}
		for _, option := range []string{"ssid", "encryption", "disabled", "hidden", "isolate", "network", "wmm", "dtim_period", "max_inactivity", "ieee80211r", "ieee80211k", "bss_transition"} {
			if f, ok := wirelessField(section, option); ok {
				if option == "network" {
					f = asChoice(f, networkInterfaceNames(cfg))
				}
				out = append(out, f)
			}
		}
	}
	return out
}

// asChoice shows a free-text field as a choice of the values that exist on this device. The
// guards refuse anything else at preview and again at apply.
func asChoice(f settingField, options []string) settingField {
	if len(options) > 0 {
		f.Kind, f.Options = kindEnum, options
	}
	return f
}

// naturalLess orders "@wifi-iface[2]" before "@wifi-iface[10]".
func naturalLess(a, b string) bool {
	ia, ib := strings.LastIndex(a, "["), strings.LastIndex(b, "[")
	if ia > 0 && ib > 0 && a[:ia] == b[:ib] {
		na, ea := strconv.Atoi(strings.TrimSuffix(a[ia+1:], "]"))
		nb, eb := strconv.Atoi(strings.TrimSuffix(b[ib+1:], "]"))
		if ea == nil && eb == nil {
			return na < nb
		}
	}
	return a < b
}

// removable marks a field so a batch may delete the option (restore "absent").
func removable(f settingField) settingField {
	f.Removable = true
	return f
}

package settingscatalog

import (
	"net"
	"regexp"
	"strconv"
	"strings"
)

func NewField(key, label, config, section, option string, kind Kind, risk Risk, help string, Validate func(string) string) Field {
	return Field{Key: key, Label: label, Kind: kind, Risk: risk, Help: help, Config: config, Section: section, Option: option, Validate: Validate}
}

func EnumField(key, label, config, section, option string, risk Risk, help string, options ...string) Field {
	f := NewField(key, label, config, section, option, KindEnum, risk, help, func(v string) string {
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

func StringField(key, label, config, section, option string, risk Risk, help string) Field {
	return NewField(key, label, config, section, option, KindString, risk, help, func(v string) string {
		if len(v) > 1024 || strings.ContainsAny(v, "\x00\r\n") {
			return label + " must be at most 1024 characters and cannot contain line breaks"
		}
		return ""
	})
}

func SSIDField(key, label, config, section, option string, risk Risk, help string) Field {
	f := NewField(key, label, config, section, option, KindString, risk, help, func(v string) string {
		if len(v) < 1 || len(v) > 32 || strings.IndexFunc(v, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			return "SSID must be 1-32 bytes and cannot contain control characters"
		}
		return ""
	})
	return RequireUnlock(f)
}

// RequireUnlock marks a field whose existing value may only be changed after an explicit unlock.
func RequireUnlock(f Field) Field {
	f.UnlockRequired = true
	return f
}

// leaseTimePattern is a dnsmasq lease time: whole seconds, or a whole number of s, m, h, d or w.
var leaseTimePattern = regexp.MustCompile(`^[1-9][0-9]{0,8}[smhdw]?$`)

// ValidLeaseTime refuses text dnsmasq would not start with, and leases under two minutes
// (dnsmasq's own floor), so a typo cannot stop DHCP for the whole network.
func ValidLeaseTime(v string) string {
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

func LeaseTimeField(key, config, section string) Field {
	return NewField(key, "Lease time", config, section, "leasetime", KindString, RiskDisruptive, "How long a device keeps its address, e.g. 12h.", ValidLeaseTime)
}

// CountryCodes are the ISO 3166-1 alpha-2 codes, plus "00" (the world regulatory domain).
var CountryCodes = strings.Fields(`00 AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ
	CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR
	GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP
	KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ
	NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW
	SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ
	UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW`)

func ChannelField(key, label, config, section, option string, risk Risk, help string) Field {
	return NewField(key, label, config, section, option, KindString, risk, help, func(v string) string {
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

func IntField(key, label, config, section, option string, min, max int, risk Risk, help string) Field {
	f := NewField(key, label, config, section, option, KindInt, risk, help, func(v string) string {
		n, err := strconv.Atoi(v)
		if err != nil || n < min || n > max || strconv.Itoa(n) != v {
			return label + " must be a whole number between " + strconv.Itoa(min) + " and " + strconv.Itoa(max)
		}
		return ""
	})
	f.Min, f.Max = intPtr(min), intPtr(max)
	return f
}

func BoolField(key, label, config, section, option string, risk Risk, help string) Field {
	return NewField(key, label, config, section, option, KindBool, risk, help, func(v string) string {
		if v != "0" && v != "1" {
			return label + " must be 0 or 1"
		}
		return ""
	})
}

func HostnameField(key, label, config, section, option string, risk Risk, help string) Field {
	return NewField(key, label, config, section, option, KindHostname, risk, help, func(v string) string {
		if !HostnamePattern.MatchString(v) {
			return "hostname must be 1-63 letters, digits and hyphens, and cannot start or end with a hyphen"
		}
		return ""
	})
}

func IPv4Field(key, label, config, section, option string, risk Risk, help string) Field {
	return NewField(key, label, config, section, option, KindIPv4, risk, help, func(v string) string {
		ip := net.ParseIP(v)
		if ip == nil || ip.To4() == nil {
			return label + " must be an IPv4 address"
		}
		return ""
	})
}

// ValidIPv4OrCIDR accepts 192.168.1.1 or 192.168.1.1/24; OpenWrt 25.12 stores the second form.
func ValidIPv4OrCIDR(v string) string {
	addr, bits, hasPrefix := strings.Cut(v, "/")
	ip := net.ParseIP(addr)
	if ip == nil || ip.To4() == nil {
		return "LAN IPv4 address must be an IPv4 address, for example 192.168.1.1 or 192.168.1.1/24"
	}
	if hasPrefix {
		if n, err := strconv.Atoi(bits); err != nil || n < 1 || n > 30 {
			return "LAN IPv4 address prefix must be between 1 and 30"
		}
	}
	return ""
}

func ListField(key, label, config, section, option string, risk Risk, help string, item func(string) string) Field {
	return NewField(key, label, config, section, option, KindList, risk, help, func(v string) string {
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

// ValidNTPServer accepts a dotted hostname (each label a valid hostname) or an IP address.
func ValidNTPServer(v string) string {
	if net.ParseIP(v) != nil {
		return ""
	}
	if len(v) <= 253 {
		ok := true
		for _, label := range strings.Split(v, ".") {
			if !HostnamePattern.MatchString(label) {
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

func ValidDNSOption(v string) string {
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

func ValidUpstreamDNSServer(v string) string {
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

// AsChoice shows a free-text field as a choice of the values that exist on this device. The
// guards refuse anything else at preview and again at apply.
func AsChoice(f Field, options []string) Field {
	if len(options) > 0 {
		f.Kind, f.Options = KindEnum, options
	}
	return f
}

// NaturalLess orders "@wifi-iface[2]" before "@wifi-iface[10]".
func NaturalLess(a, b string) bool {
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

// Removable marks a field so a batch may delete the option (restore "absent").
func Removable(f Field) Field {
	f.Removable = true
	return f
}

// HostnamePattern is a device or host name: 1-63 letters, digits and hyphens, no hyphen at either end.
var HostnamePattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

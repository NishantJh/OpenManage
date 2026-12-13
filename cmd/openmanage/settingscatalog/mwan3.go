package settingscatalog

import (
	"net"
	"regexp"
	"strings"
)

// Dual WAN (plan.md 29, docs/dev/design/dual-wan.md). The mwan3 package keeps one interface
// section per internet connection (named like the netifd interface), members that give each a
// metric and weight, policies that list members, and rules that pick a policy.

// Mwan3OwnedPrefix starts the name of every member and policy OpenManage writes.
const Mwan3OwnedPrefix = "om_"

var mwan3NamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,31}$`)

func checkMwan3Name(v string) string {
	if !mwan3NamePattern.MatchString(v) {
		return "Use letters, digits and underscore, starting with a letter, up to 32 characters"
	}
	return ""
}

// checkMwan3TrackHost accepts one or more IP addresses (v4 or v6), separated by spaces.
func checkMwan3TrackHost(v string) string {
	f := strings.Fields(v)
	if len(f) == 0 || len(f) > 8 {
		return "Give 1 to 8 internet addresses to test, separated by spaces"
	}
	for _, e := range f {
		if net.ParseIP(e) == nil {
			return "Each test address must be an IP address such as 1.1.1.1"
		}
	}
	return ""
}

func checkMwan3Names(v string) string {
	f := strings.Fields(v)
	if len(f) == 0 || len(f) > 16 {
		return "Pick 1 to 16 entries"
	}
	for _, e := range f {
		if msg := checkMwan3Name(e); msg != "" {
			return msg
		}
	}
	return ""
}

var mwan3Sections = []CatalogSection{
	{
		Page: "mwan3", Package: "mwan3", Type: "interface", Label: "Internet connections", Singular: "internet connection",
		Help:      "Each internet line the router can use. The name must be the network's own name, such as wan or wan2. The router tests each line by pinging the addresses below.",
		CanAdd:    true,
		CanDelete: true,
		TitleFrom: "",
		NameLabel: "Network name",
		NameHelp:  "The existing network this line uses, for example wan or wan2.",
		Level:     "advanced",
		Options: []CatalogOption{
			{Name: "enabled", Label: "Watch this line", Help: "Off keeps the line out of failover and balancing.", Kind: KindBool, Default: "1", Options: []string{"1", "0"}, Words: map[string]string{"1": "On", "0": "Off"}, Level: "advanced", Restart: "service"},
			{Name: "family", Label: "Address type", Help: "Which kind of internet address this line carries.", Kind: KindEnum, Default: "ipv4", Options: []string{"ipv4", "ipv6"}, Words: map[string]string{"ipv4": "IPv4", "ipv6": "IPv6"}, Level: "advanced", Restart: "service"},
			{Name: "track_ip", Label: "Test addresses", Help: "Internet addresses pinged to see if the line works. Use several, from different providers.", Kind: KindList, Required: true, Placeholder: "1.1.1.1 9.9.9.9 8.8.8.8", Level: "advanced", Restart: "service", Check: checkMwan3TrackHost},
			{Name: "reliability", Label: "Tests that must answer", Help: "How many test addresses must answer for the line to count as up. 2 of 3 is usual: one lost ping never switches the line.", Kind: KindInt, Default: "2", Min: intPtr(1), Max: intPtr(8), Level: "advanced", Restart: "service"},
			{Name: "count", Label: "Pings per test", Help: "Pings sent to each address every time.", Kind: KindInt, Default: "1", Min: intPtr(1), Max: intPtr(10), Level: "expert", Restart: "service"},
			{Name: "timeout", Label: "Wait for an answer (s)", Help: "Seconds to wait for each ping.", Kind: KindInt, Default: "2", Min: intPtr(1), Max: intPtr(30), Level: "expert", Restart: "service"},
			{Name: "interval", Label: "Test every (s)", Help: "Seconds between tests.", Kind: KindInt, Default: "5", Min: intPtr(1), Max: intPtr(300), Level: "expert", Restart: "service"},
			{Name: "down", Label: "Failed tests to mark down", Help: "Failed tests in a row before the line counts as down.", Kind: KindInt, Default: "3", Min: intPtr(1), Max: intPtr(20), Level: "expert", Restart: "service"},
			{Name: "up", Label: "Good tests to mark up", Help: "Good tests in a row before the line counts as up again.", Kind: KindInt, Default: "3", Min: intPtr(1), Max: intPtr(20), Level: "expert", Restart: "service"},
		},
	},
	{
		Page: "mwan3", Package: "mwan3", Type: "member", Label: "Line order", Singular: "line entry",
		Help:      "Puts a line at a rank (metric) with a share (weight). Lower rank is used first. Equal ranks share traffic by weight.",
		CanAdd:    true,
		CanDelete: true,
		TitleFrom: "interface",
		NameLabel: "Entry name",
		NameHelp:  "A short name. OpenManage's own entries start with om_.",
		Level:     "expert",
		Options: []CatalogOption{
			{Name: "interface", Label: "Internet connection", Help: "One of the connections above.", Kind: KindEnum, Ref: "mwan3/interface", Required: true, Level: "expert", Restart: "service", Check: checkMwan3Name},
			{Name: "metric", Label: "Rank", Help: "1 is used first. A higher rank is a backup.", Kind: KindInt, Default: "1", Min: intPtr(1), Max: intPtr(1000), Level: "expert", Restart: "service"},
			{Name: "weight", Label: "Share", Help: "Relative share of traffic when several lines have the same rank.", Kind: KindInt, Default: "1", Min: intPtr(1), Max: intPtr(1000), Level: "expert", Restart: "service"},
		},
	},
	{
		Page: "mwan3", Package: "mwan3", Type: "policy", Label: "Ways to use the lines", Singular: "way to use the lines",
		Help:      "A policy lists line entries. Backup only: primary at rank 1, backup at rank 2. Use both: both at rank 1.",
		CanAdd:    true,
		CanDelete: true,
		TitleFrom: "",
		NameLabel: "Policy name",
		NameHelp:  "A short name. OpenManage's own policies start with om_.",
		Level:     "expert",
		Options: []CatalogOption{
			{Name: "use_member", Label: "Line entries", Help: "Entries from Line order, separated by spaces.", Kind: KindList, Required: true, Level: "expert", Restart: "service", Check: checkMwan3Names},
			{Name: "last_resort", Label: "If every line is down", Help: "What happens to traffic when no line works.", Kind: KindEnum, Default: "unreachable", Options: []string{"unreachable", "blackhole", "default"}, Words: map[string]string{"unreachable": "Refuse it", "blackhole": "Drop it quietly", "default": "Use the normal route"}, Level: "expert", Restart: "service"},
		},
	},
	{
		Page: "mwan3", Package: "mwan3", Type: "rule", Label: "Rules", Singular: "rule",
		Help:      "Picks which policy handles which traffic. Rules are checked from top to bottom. The default rules cover everything not matched above.",
		CanAdd:    true,
		CanDelete: true,
		Ordered:   true,
		TitleFrom: "",
		NameLabel: "Rule name",
		NameHelp:  "A short name, for example work_laptop.",
		Level:     "expert",
		Options: []CatalogOption{
			{Name: "use_policy", Label: "Policy", Help: "The way to use the lines for this traffic.", Kind: KindEnum, Ref: "mwan3/policy", Required: true, Level: "expert", Restart: "service", Check: checkMwan3Name},
			{Name: "src_ip", Label: "From address", Help: "Only traffic from this address or network, for example 192.168.1.50 or 192.168.1.0/24.", Kind: KindString, Level: "expert", Restart: "service", Check: func(v string) string {
				if net.ParseIP(v) != nil {
					return ""
				}
				if _, _, err := net.ParseCIDR(v); err == nil {
					return ""
				}
				return "From address must be an IP address or network"
			}},
			{Name: "dest_ip", Label: "To address", Help: "Only traffic to this address or network. 0.0.0.0/0 means everywhere.", Kind: KindString, Level: "expert", Restart: "service", Check: func(v string) string {
				if net.ParseIP(v) != nil {
					return ""
				}
				if _, _, err := net.ParseCIDR(v); err == nil {
					return ""
				}
				return "To address must be an IP address or network"
			}},
			{Name: "proto", Label: "Protocol", Help: "Only this protocol.", Kind: KindEnum, Default: "all", Options: []string{"all", "tcp", "udp", "icmp"}, Words: map[string]string{"all": "Any", "tcp": "TCP", "udp": "UDP", "icmp": "Ping"}, Level: "expert", Restart: "service"},
			{Name: "dest_port", Label: "To port", Help: "Only this port or range. Needs TCP or UDP.", Kind: "portRange", Level: "expert", Restart: "service", Depends: []DependsCond{{Option: "proto", In: []string{"tcp", "udp"}}}},
			{Name: "sticky", Label: "Keep a connection on one line", Help: "Keeps repeat connections from one device to one site on the same line. Needed by sites that dislike a changing address.", Kind: KindBool, Default: "0", Options: []string{"1", "0"}, Words: map[string]string{"1": "On", "0": "Off"}, Level: "expert", Restart: "service"},
		},
	},
}

func init() {
	sectionList = append(sectionList, mwan3Sections...)
}

// Mwan3Page is Network > Internet backup (dual WAN). Shown only when the device has mwan3.
var Mwan3Page = Page{
	Key: "mwan3", Label: "Internet backup", Group: "Network", Packages: []string{"mwan3"},
	Fields: []Field{},
}

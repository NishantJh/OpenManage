package settingscatalog

import "slices"

// Levels decide what a form shows first and what goes in its closed "Fine-tune" section.
// Everything not listed here is simple. web/src/settings/fineTune.json is the same list for the
// browser's demo mode; TestFineTuneMatchesBrowser keeps the two equal.
const (
	LevelSimple   = "simple"
	LevelAdvanced = "advanced"
)

// fineFields lists Fine-tune options of the settings page fields, by UCI package.
var fineFields = map[string][]string{
	"wireless": {"wds", "hidden", "isolate", "network", "wmm", "dtim_period", "max_inactivity", "txpower", "ieee80211w", "wpa_psk_file", "htmode", "ieee80211r", "ieee80211k", "bss_transition", "ft_over_ds", "ft_psk_generate_local", "mobility_domain", "reassociation_deadline"},
	"network":  {"packet_steering", "ula_prefix", "steering_flows", "device", "mtu", "peerdns", "ipv6"},
	"dhcp":     {"cachesize", "rebind_protection", "domainneeded", "boguspriv", "expandhosts", "logqueries", "authoritative", "ra", "dhcpv6", "ndp", "dhcp_option"},
	"system":   {"server", "description", "log_ip", "log_port", "log_proto", "log_size", "conloglevel", "cronloglevel"},
	"dropbear": {"GatewayPorts", "Interface"},
	"uhttpd":   {"listen_http", "listen_https", "rfc1918_filter"},
	"sqm":      {"qdisc", "script", "linklayer", "overhead"},
	"upnpd":    {"enable_upnp", "enable_natpmp", "log_output", "internal_iface", "port", "download", "upload"},
	"firewall": {"flow_offloading_hw", "input", "output", "forward"},
}

// fineSections lists whole section lists that sit in the page's Fine-tune.
var fineSections = []string{"dhcp/host", "wireless/wifi-iface", "network/bridge-vlan", "network/interface", "network/device", "firewall/zone", "firewall/redirect", "firewall/forwarding", "firewall/nat", "firewall/ipset", "mwan3/interface", "mwan3/member", "mwan3/policy", "mwan3/rule"}

// fineOptions lists Fine-tune options of the section add and edit forms, by package/type.
var fineOptions = map[string][]string{
	"fstab/mount":           {"fstype", "options"},
	"ddns/service":          {"lookup_host", "use_ipv6", "ip_source", "ip_network", "ip_interface", "check_interval", "check_unit", "force_interval", "force_unit"},
	"system/led":            {"default"},
	"firewall/zone":         {"masq", "mtu_fix"},
	"network/interface":     {"listen_port", "ip6assign", "ip6hint", "ip6addr", "ip6gw", "reqprefix", "reqaddress", "metric", "mtu"},
	"network/device":        {"mtu"},
	"network/route":         {"metric", "disabled"},
	"network/route6":        {"metric", "disabled"},
	"network/rule":          {"out", "priority", "disabled"},
	"network/rule6":         {"out", "priority", "disabled"},
	"firewall/redirect":     {"src", "dest"},
	"firewall/nat":          {"proto", "src_ip", "dest_ip"},
	"firewall/ipset":        {"family"},
	"mwan3/interface":       {"family", "reliability", "count", "timeout", "interval", "down", "up"},
	"mwan3/policy":          {"last_resort"},
	"mwan3/rule":            {"sticky"},
	"network/wireguard_wg0": {"endpoint_host", "endpoint_port", "persistent_keepalive", "route_allowed_ips"},
	"network/wireguard_wg1": {"endpoint_host", "endpoint_port", "persistent_keepalive", "route_allowed_ips"},
	"network/wireguard_wg2": {"endpoint_host", "endpoint_port", "persistent_keepalive", "route_allowed_ips"},
	"network/wireguard_wg3": {"endpoint_host", "endpoint_port", "persistent_keepalive", "route_allowed_ips"},
}

func level(fine bool) string {
	if fine {
		return LevelAdvanced
	}
	return LevelSimple
}

// TagFields sets the level of page fields, in place.
func TagFields(fields []Field) []Field {
	for i := range fields {
		fields[i].Level = level(slices.Contains(fineFields[fields[i].Config], fields[i].Option))
	}
	return fields
}

func tagSection(s *CatalogSection) {
	key := s.Package + "/" + s.Type
	s.Level = level(slices.Contains(fineSections, key))
	for i := range s.Options {
		s.Options[i].Level = level(slices.Contains(fineOptions[key], s.Options[i].Name))
	}
}

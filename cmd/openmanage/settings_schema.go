package main

import (
	"net/http"
	"sort"
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"
)

// The settings schema now lives in the settingscatalog package (docs/settings-full.md 6.2).
// This file is the adapter: it builds fields from a live configuration, serves the schema,
// and decides which fields a batch may edit.

// getConfigSchema serves the settings schema to the browser. It is metadata only;
// nothing here can change a device.
func (a *app) getConfigSchema(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_config_schema") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	pages := make([]settingsPage, 0, len(settingsPages))
	for _, page := range settingsPages {
		if !settingsPageVisible(page) {
			continue
		}
		p := page
		p.Fields = nil
		for _, f := range page.Fields {
			if !settingsFieldVisible(f) {
				continue
			}
			f.Editable = canDo(user.Role, "edit_settings_fields") && batchEditableField(f)
			p.Fields = append(p.Fields, f)
		}
		settingscatalog.TagFields(p.Fields)
		pages = append(pages, p)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pages":    pages,
		"sections": settingscatalog.Sections(),
	})
}

// settingsPageVisible hides a page from the settings editor while its feature is dark.
// The catalog still resolves its fields, so the guided flows can write them.
func settingsPageVisible(p settingsPage) bool {
	return p.Key != "sqm" || sqmUnlocked
}

// settingsFieldVisible hides the fields added for the dark guided flows from the editor.
// settingsField still finds them for the batch engine.
func settingsFieldVisible(f settingField) bool {
	switch f.Key {
	case "network.globals.packet_steering":
		return routerSetupUnlocked
	case "firewall.@defaults[0].flow_offloading", "firewall.@defaults[0].flow_offloading_hw":
		return sqmUnlocked
	}
	return true
}

// batchEditableField is deliberately narrower than the read-only schema. Secret
// fields stay locked pending encrypted changeset storage, while management-path
// fields need a separate typed-confirmation and reachability workflow.
func batchEditableField(f settingField) bool {
	looksSecret := !f.PlainOption && (secretOption.MatchString(f.Option) || secretOption.MatchString(f.Key))
	if f.Validate == nil || f.Secret || f.Risk == riskManagement || looksSecret {
		return false
	}
	switch f.Kind {
	case kindString, kindEnum, kindBool, kindInt, kindHostname, kindIPv4:
		return true
	case kindList:
		// NTP lists cannot affect clients; the upstream DNS list is allowed only with its
		// strict IP/domain validator and the disruption acknowledgement.
		// The upstream DNS list needs the disruption acknowledgement and a strict validator.
		return f.Risk == riskSafe || (f.Config == "dhcp" && f.Option == "server") || (f.Config == "uhttpd" && (f.Option == "listen_http" || f.Option == "listen_https"))
	default:
		return false
	}
}

// addressEditableField allows the address options that can move a device. The engine only
// accepts them on the interface carrying the management address, and only with the typed
// device name. Protocol and device changes stay read-only.
func addressEditableField(f settingField) bool {
	if f.Config != "network" || f.Secret || f.Validate == nil {
		return false
	}
	switch f.Option {
	case "ipaddr", "netmask", "gateway":
		return f.Risk == riskManagement
	case "dns":
		// The interface's own DNS servers travel with a move to a new address (setup).
		return f.Kind == kindList
	}
	return false
}

func settingsField(key string) (settingField, bool) { return settingscatalog.Lookup(key) }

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
			out = append(out, settingscatalog.FirewallZoneField(zone, option, name))
		}
	}
	return out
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

// dhcpFields lists dnsmasq and pool fields from the live configuration.
func dhcpFields(cfg uciConfig) []settingField {
	dnsmasqSection, _ := detectDNSService(cfg)
	var out []settingField
	if dnsmasqSection != "" {
		for _, option := range []string{"domain", "local", "rebind_protection", "server", "cachesize", "logqueries"} {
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
	// Global network options (L13) live in the one `globals` section, not on an interface.
	// They show only when the device has that section, under their own "Global options" tab.
	if _, ok := cfg["network.globals"]; ok {
		for _, key := range []string{"network.globals.ula_prefix", "network.globals.steering_flows"} {
			if f, ok := settingsField(key); ok {
				f.Group = "globals"
				out = append(out, f)
			}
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

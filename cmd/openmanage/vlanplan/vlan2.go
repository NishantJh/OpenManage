package vlanplan

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
)

// VLAN phase 2 planners (docs/vlans.md V9 and V10). Pure: no database, no SSH. The
// caller turns the returned changes into typed operations and runs the normal Section 3
// workflow. Both planners are opt-in and never start on their own.

// ValidNetworkName is the same rule the V2 plan uses for a new network name.
func ValidNetworkName(name string) bool {
	return vlanNamePattern.MatchString(name) && name != "lan" && name != "wan" && name != "loopback"
}

// ParseSubnet validates a private IPv4 subnet in CIDR form for the phase 2 planners.
func ParseSubnet(raw string) (*net.IPNet, string) { return parseVLANSubnet(raw) }

// LANSubnet reads the router or access point LAN interface's IPv4 subnet. It is used to
// keep the AP-local guest zone from overlapping the home network and to block it.
func LANSubnet(cfg Config) *net.IPNet {
	for _, sec := range ucicfg.Sections(cfg, "network", "interface") {
		if sec != "lan" {
			continue
		}
		// ipaddr may be "a.b.c.d" plus netmask, CIDR ("a.b.c.d/24"), or a list of either.
		for _, raw := range strings.Split(cfg["network."+sec+".ipaddr"], "\n") {
			_, cidr, ok := staticIPv4(strings.TrimSpace(raw), strings.TrimSpace(cfg["network."+sec+".netmask"]))
			if !ok {
				continue
			}
			if _, n, err := net.ParseCIDR(cidr); err == nil {
				return n
			}
		}
		return nil
	}
	return nil
}

// wifiRadioSections lists the enabled Wi-Fi radios, lowest band first, so a guest SSID
// lands on every radio in a stable order.
func wifiRadioSections(cfg Config) []string {
	order := map[string]int{"2g": 0, "5g": 1, "6g": 2}
	type ranked struct {
		section string
		rank    int
	}
	var out []ranked
	for _, sec := range ucicfg.Sections(cfg, "wireless", "wifi-device") {
		if cfg["wireless."+sec+".disabled"] == "1" {
			continue
		}
		band := strings.ToLower(strings.TrimSpace(cfg["wireless."+sec+".band"]))
		if band == "" {
			// Older firmware uses hwmode instead of band.
			switch strings.ToLower(strings.TrimSpace(cfg["wireless."+sec+".hwmode"])) {
			case "11a":
				band = "5g"
			case "11g", "11b":
				band = "2g"
			}
		}
		rank, ok := order[band]
		if !ok {
			continue
		}
		out = append(out, ranked{sec, rank})
	}
	// Stable insertion sort keeps the device's own order within one band.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].rank < out[j-1].rank; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	sections := make([]string, 0, len(out))
	for _, r := range out {
		sections = append(sections, r.section)
	}
	return sections
}

// MDNSInterfaces returns the LAN device and the named network's device, the two
// interfaces the reflector may use. Either is empty when it cannot be read.
func MDNSInterfaces(cfg Config, name string) (lanDev, netDev string) {
	lanDev = ucicfg.CleanValue(cfg["network.lan.device"])
	if lanDev == "" {
		lanDev = ucicfg.CleanValue(cfg["network.lan.ifname"])
	}
	return lanDev, ucicfg.CleanValue(cfg["network."+name+".device"])
}

// PlanMDNSReflector adds the opt-in mDNS reflector (V9) for one existing network: a
// firewall rule that lets the network's multicast reach the router, and the avahi
// reflector (a file edit done by the caller) for the LAN and the new network. It never installs a package;
// the plan says to install avahi-nodbus-daemon from the package catalog first. Nothing starts until
// the administrator applies this preview.
func PlanMDNSReflector(router *Input, name string, findings *[]Finding) Device {
	d := Device{DeviceID: router.ID, DeviceName: router.Name, Role: "router", Status: "ready", Summary: []string{}, Changes: []Change{}}
	add := func(sev, code, text string) {
		*findings = append(*findings, Finding{Severity: sev, Code: code, DeviceID: router.ID, DeviceName: router.Name, Text: text})
	}
	block := func(text string) Device {
		d.Status, d.Reason = "blocked", text
		add("blocker", "mdns_plan", text)
		return d
	}
	if _, ok := FindInterface(router.Cfg, name); !ok {
		return block(fmt.Sprintf("The network %q does not exist on the router.", name))
	}
	lanDev, netDev := MDNSInterfaces(router.Cfg, name)
	if lanDev == "" || netDev == "" {
		return block("The interface names for the main network and " + name + " could not be read.")
	}
	after := CloneUCI(router.Cfg)
	if mdnsRuleExists(router.Cfg, name) {
		d.Summary = append(d.Summary, "The mDNS firewall rule for "+name+" is already there.")
	} else {
		addRule(after, name+"_mdns", map[string]string{
			"src": name, "proto": "udp", "dest_port": "5353", "target": "ACCEPT",
		}, &d, fmt.Sprintf("Allow mDNS (5353/udp) from %s to the router so the reflector can answer.", name))
	}

	// avahi-daemon is the reflector. It has no UCI config on OpenWrt: the caller edits
	// /etc/avahi/avahi-daemon.conf as a file (see MDNSInterfaces), so only the firewall
	// rule is a UCI change here.
	d.Summary = append(d.Summary, "Turn on the avahi mDNS reflector for "+lanDev+" and "+netDev+" (edits /etc/avahi/avahi-daemon.conf).")
	add("note", "mdns_package", "Install avahi-nodbus-daemon on the router first. It needs no D-Bus, which the full avahi-daemon build requires and some OpenWrt releases fail to start. The two conflict, so install only one. The reflector is off until this preview is applied.")
	add("note", "mdns_warning", "Casting and printer discovery may cross networks once the reflector is on. It is off by default and can be undone.")
	d.Changes = ucicfg.Diff(router.Cfg, after)
	if len(d.Changes) == 0 {
		d.Status = "unchanged"
	}
	return d
}

// dnsmasqEnabled reports a DHCP server that is not switched off. The guest pool needs it.
func dnsmasqEnabled(cfg Config) bool {
	for _, sec := range ucicfg.Sections(cfg, "dhcp", "dnsmasq") {
		if cfg["dhcp."+sec+".disabled"] != "1" {
			return true
		}
	}
	return false
}

// dnsmasqSections counts the dnsmasq sections in the DHCP config. A plain access point
// often has the package installed but no section at all.
func dnsmasqSections(cfg Config) int {
	return len(ucicfg.Sections(cfg, "dhcp", "dnsmasq"))
}

// firewallEnabled reports a firewall defaults section that is not switched off.
func firewallEnabled(cfg Config) bool {
	for _, sec := range ucicfg.Sections(cfg, "firewall", "defaults") {
		if cfg["firewall."+sec+".disabled"] != "1" {
			return true
		}
	}
	return false
}

// uplinkZoneForAP finds the network the AP uses to reach the internet and the firewall
// zone that carries it. A bridged AP uses its LAN; a repeater uses wwan/wan. The guest
// forwarding, NAT and block rules all target this zone, never a hardcoded "lan".
func uplinkZoneForAP(ap *Input) (name, section string, ok bool) {
	uplink := ""
	// A wireless backhaul uses wwan; a stock, unused wan must not win over it.
	for _, sec := range ucicfg.Sections(ap.Cfg, "network", "interface") {
		if sec == "wwan" {
			uplink = sec
			break
		}
	}
	for _, sec := range ucicfg.Sections(ap.Cfg, "network", "interface") {
		if uplink != "" {
			break
		}
		proto := ap.Cfg["network."+sec+".proto"]
		if sec == "wan" || sec == "wan6" || sec == "wwan" || proto == "pppoe" {
			uplink = sec
			break
		}
		if proto == "dhcp" && ap.Cfg["network."+sec+".device"] != ap.Net.Bridge {
			uplink = sec
			break
		}
	}
	if uplink == "" && (ap.Cfg["network.lan.proto"] == "static" || ap.Cfg["network.lan.proto"] == "dhcp") {
		uplink = "lan"
	}
	if uplink == "" {
		return "", "", false
	}
	for _, z := range ap.Firewall.Zones {
		if containsToken(z.Networks, uplink) {
			return z.Name, z.Section, true
		}
	}
	for _, z := range ap.Firewall.Zones {
		if z.Name == uplink {
			return z.Name, z.Section, true
		}
	}
	return "", "", false
}

// APGuestOptions carries the administrator's choices for the AP-local guest zone (V10).
type APGuestOptions struct {
	Name             string
	Subnet           *net.IPNet
	SSID             string
	Encryption       string
	WirelessBackhaul bool
	// DnsmasqMissing is true only when the package list is known and has no dnsmasq.
	// Unknown (false) lets the plan add a section when none exists.
	DnsmasqMissing bool
}

// PlanAPGuestZone builds an AP-local guest zone for an access point on a wireless
// backhaul: an address-less guest bridge, a gateway interface, a DHCP pool, NAT on the
// AP's LAN zone, a firewall zone that blocks the home LAN, and one guest SSID per radio.
// A wired access point is refused: it should use the normal VLAN guest network.
func PlanAPGuestZone(ap *Input, opts APGuestOptions, findings *[]Finding) Device {
	d := Device{DeviceID: ap.ID, DeviceName: ap.Name, Role: "access_point", Status: "ready", Summary: []string{}, Changes: []Change{}}
	add := func(sev, code, text string) {
		*findings = append(*findings, Finding{Severity: sev, Code: code, DeviceID: ap.ID, DeviceName: ap.Name, Text: text})
	}
	block := func(text string) Device {
		d.Status, d.Reason = "blocked", text
		add("blocker", "ap_guest_plan", text)
		return d
	}
	if !opts.WirelessBackhaul {
		return block("This access point has a wired uplink. Use the normal VLAN guest network instead of an AP-local guest zone.")
	}
	if !ValidNetworkName(opts.Name) {
		return block("Choose a network name of 1-12 lowercase letters, digits or underscores.")
	}
	if opts.Subnet == nil {
		return block("Choose a private IPv4 subnet for the guest network.")
	}
	lan := LANSubnet(ap.Cfg)
	if lan == nil {
		// A normal access point takes its LAN address by DHCP, so the UCI file has none.
		// Use the address OpenManage reaches it at; the prefix is not known, so assume /24.
		if ip := net.ParseIP(strings.TrimSpace(ap.Address)); ip != nil && ip.To4() != nil && ap.Cfg["network.lan.proto"] == "dhcp" {
			lan = &net.IPNet{IP: ip.To4().Mask(net.CIDRMask(24, 32)), Mask: net.CIDRMask(24, 32)}
			add("note", "ap_lan_assumed", fmt.Sprintf("The access point gets its LAN address by DHCP. Guests are kept away from %s (a /24 around %s); if your home network is larger, give the access point a fixed address first.", lan, ap.Address))
		}
	}
	if lan == nil {
		return block("The access point's LAN address could not be read, so the guest zone cannot be kept away from the home network.")
	}
	addDnsmasq := false
	switch {
	case opts.DnsmasqMissing:
		return block("The DHCP server (dnsmasq) is not installed on this access point, so guests cannot get an address. Install dnsmasq from the package catalog first.")
	case dnsmasqSections(ap.Cfg) == 0:
		// Normal for a plain AP: the package is there but has no section yet.
		addDnsmasq = true
	case !dnsmasqEnabled(ap.Cfg):
		return block("The DHCP server (dnsmasq) is switched off on this access point, so guests cannot get an address.")
	}
	if !firewallEnabled(ap.Cfg) {
		return block("The firewall is off on this access point, so the guest zone cannot be kept away from the home network.")
	}
	uplinkName, uplinkSection, ok := uplinkZoneForAP(ap)
	if !ok {
		return block("The access point's uplink network or firewall zone could not be found, so the guest zone cannot be kept away from the home network.")
	}
	if networksOverlap(opts.Subnet, lan) {
		return block(fmt.Sprintf("The guest subnet %s overlaps the access point's LAN subnet %s.", opts.Subnet, lan))
	}
	if _, taken := FindInterface(ap.Cfg, opts.Name); taken {
		return block(fmt.Sprintf("The network name %q is already used on this access point.", opts.Name))
	}
	if SectionExists(ap.Cfg, "network", "dev_"+opts.Name) {
		return block(fmt.Sprintf("A device section named dev_%s already exists on this access point.", opts.Name))
	}
	radios := wifiRadioSections(ap.Cfg)
	if len(radios) == 0 {
		return block("This access point reports no Wi-Fi radios.")
	}
	for _, radio := range radios {
		section := "om_guest_" + opts.Name + "_" + radio
		if SectionExists(ap.Cfg, "wireless", section) {
			return block(fmt.Sprintf("A Wi-Fi section named %s already exists on this access point.", section))
		}
	}
	for _, sec := range ucicfg.Sections(ap.Cfg, "wireless", "wifi-iface") {
		if ap.Cfg["wireless."+sec+".ssid"] == opts.SSID {
			return block(fmt.Sprintf("The SSID %q already exists on this access point.", opts.SSID))
		}
	}

	after := CloneUCI(ap.Cfg)
	if addDnsmasq {
		AddSection(after, "dhcp", "om_dnsmasq", "dnsmasq", map[string]string{
			"domainneeded": "1", "localise_queries": "1", "rebind_protection": "1", "localservice": "1",
		})
		d.Summary = append(d.Summary, "Add a DHCP server (dnsmasq) section. This access point had none, so guests could not get an address. Undo removes it.")
		add("note", "ap_guest_dnsmasq", "This access point has no DHCP server section yet. The plan adds one so guests get an address; the main network keeps its current DHCP setting.")
	}
	// The bridge itself has no address; the interface on it is the guest gateway.
	AddSection(after, "network", "dev_"+opts.Name, "device", map[string]string{"name": "br-" + opts.Name, "type": "bridge"})
	d.Summary = append(d.Summary, "Create an address-less guest bridge br-"+opts.Name+".")
	AddSection(after, "network", opts.Name, "interface", map[string]string{
		"proto": "static", "device": "br-" + opts.Name, "ipaddr": FirstHost(opts.Subnet),
		"netmask": netmaskString(opts.Subnet.Mask), "ip6assign": "0",
	})
	d.Summary = append(d.Summary, fmt.Sprintf("Give the guest zone the gateway %s.", FirstHost(opts.Subnet)))
	start, limit := DHCPPool(opts.Subnet)
	AddSection(after, "dhcp", opts.Name, "dhcp", map[string]string{
		"interface": opts.Name, "start": strconv.Itoa(start), "limit": strconv.Itoa(limit), "leasetime": "12h",
	})
	d.Summary = append(d.Summary, "Add a DHCP pool for guests on the access point.")
	AddSection(after, "firewall", opts.Name, "zone", map[string]string{
		"name": opts.Name, "input": "REJECT", "output": "ACCEPT", "forward": "REJECT", "network": opts.Name,
	})
	addForwarding(after, ap.Firewall, opts.Name, uplinkName, true, &d)
	// The forwarding reaches the internet through the uplink, so every private network
	// behind it must be blocked explicitly. Rules are evaluated before forwardings.
	for _, b := range []struct{ name, cidr, text string }{
		{"lan", lan.String(), "Block guests from reaching the home network."},
		{"10", "10.0.0.0/8", "Block guests from reaching other private networks (10.0.0.0/8)."},
		{"172", "172.16.0.0/12", "Block guests from reaching other private networks (172.16.0.0/12)."},
		{"192", "192.168.0.0/16", "Block guests from reaching other private networks (192.168.0.0/16)."},
	} {
		addRule(after, opts.Name+"_block_"+b.name, map[string]string{
			"src": opts.Name, "dest": uplinkName, "dest_ip": b.cidr, "target": "REJECT",
		}, &d, b.text)
	}
	addRule(after, opts.Name+"_dhcp", map[string]string{"src": opts.Name, "proto": "udp", "dest_port": "67", "target": "ACCEPT"}, &d,
		"Allow DHCP from the access point.")
	addRule(after, opts.Name+"_dns", map[string]string{"src": opts.Name, "proto": "tcp udp", "dest_port": "53", "target": "ACCEPT"}, &d,
		"Allow DNS from the access point.")
	addRule(after, opts.Name+"_ntp", map[string]string{"src": opts.Name, "proto": "udp", "dest_port": "123", "target": "ACCEPT"}, &d,
		"Allow NTP from the access point.")
	// NAT on the AP's uplink zone: guest traffic leaves through the wireless backhaul.
	after["firewall."+uplinkSection+".masq"] = "1"
	d.Summary = append(d.Summary, "Turn on NAT on the access point's uplink zone (double NAT).")

	encryption := opts.Encryption
	if encryption == "" {
		encryption = "sae-mixed"
	}
	for _, radio := range radios {
		section := "om_guest_" + opts.Name + "_" + radio
		AddSection(after, "wireless", section, "wifi-iface", map[string]string{
			"device": radio, "mode": "ap", "ssid": opts.SSID, "network": opts.Name,
			"encryption": encryption, "isolate": "1",
		})
		d.Summary = append(d.Summary, "Add the guest SSID "+opts.SSID+" on "+radio+".")
	}
	d.Changes = ucicfg.Diff(ap.Cfg, after)
	// The passphrase is never part of the diff or the stored plan. The caller adds one
	// redacted change per SSID and supplies the sealed value only while staging.
	for _, radio := range radios {
		d.Changes = append(d.Changes, Change{
			Path: "wireless.om_guest_" + opts.Name + "_" + radio + ".key", Kind: "added", Redacted: true,
		})
	}
	add("note", "ap_guest_plain", "Guests on this access point use their own subnet and NAT. There is no fast roaming for guests between access points, and the guest traffic is double NATed.")
	return d
}

// mdnsRuleExists reports whether the firewall already has the 5353/udp accept rule from
// this network, so a second preview does not stack a duplicate (iot_mdns_2).
func mdnsRuleExists(cfg Config, network string) bool {
	for _, sec := range ucicfg.Sections(cfg, "firewall", "rule") {
		p := "firewall." + sec + "."
		if cfg[p+"src"] == network && cfg[p+"dest_port"] == "5353" && cfg[p+"proto"] == "udp" && cfg[p+"target"] == "ACCEPT" && cfg[p+"dest"] == "" {
			return true
		}
	}
	return false
}

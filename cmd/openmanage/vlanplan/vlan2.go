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
		ip := net.ParseIP(ucicfg.CleanValue(cfg["network."+sec+".ipaddr"]))
		mask := net.ParseIP(ucicfg.CleanValue(cfg["network."+sec+".netmask"]))
		if ip == nil || ip.To4() == nil || mask == nil || mask.To4() == nil {
			return nil
		}
		m := net.IPMask(mask.To4())
		return &net.IPNet{IP: ip.To4().Mask(m), Mask: m}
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

// PlanMDNSReflector adds the opt-in mDNS reflector (V9) for one existing network: a
// firewall rule that lets the network's multicast reach the router, and the umdns
// instance that listens on the LAN and the new network. It never installs a package;
// the plan says to install umdns from the package catalog first. Nothing starts until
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
	after := CloneUCI(router.Cfg)
	addRule(after, name+"_mdns", map[string]string{
		"src": name, "proto": "udp", "dest_port": "5353", "target": "ACCEPT",
	}, &d, fmt.Sprintf("Allow mDNS (5353/udp) from %s to the router so the reflector can answer.", name))

	// umdns keeps one instance section with a network list. Add the new network next to
	// the LAN; an existing list is never replaced.
	section := ""
	for _, sec := range ucicfg.Sections(after, "umdns", "umdns") {
		section = sec
		break
	}
	if section == "" {
		AddSection(after, "umdns", "instance", "umdns", map[string]string{
			"disabled": "0", "network": "lan\n" + name,
		})
		d.Summary = append(d.Summary, "Turn on the mDNS reflector (umdns) for the main network and "+name+".")
	} else {
		nets := ucicfg.Tokens(after["umdns."+section+".network"])
		if !containsToken(nets, name) {
			nets = append(nets, name)
			after["umdns."+section+".network"] = strings.Join(nets, "\n")
			d.Summary = append(d.Summary, "Add "+name+" to the mDNS reflector (umdns).")
		}
		if after["umdns."+section+".disabled"] == "1" {
			after["umdns."+section+".disabled"] = "0"
			d.Summary = append(d.Summary, "Turn the mDNS reflector back on.")
		}
	}
	add("note", "mdns_package", "Install umdns from the package catalog on the router first (Updates > Packages). The reflector is off until this preview is applied.")
	add("note", "mdns_warning", "Casting and printer discovery may cross networks once the reflector is on. It is off by default and can be undone.")
	d.Changes = ucicfg.Diff(router.Cfg, after)
	if len(d.Changes) == 0 {
		d.Status = "unchanged"
	}
	return d
}

// APGuestOptions carries the administrator's choices for the AP-local guest zone (V10).
type APGuestOptions struct {
	Name             string
	Subnet           *net.IPNet
	SSID             string
	Encryption       string
	WirelessBackhaul bool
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
		return block("The access point's LAN address could not be read, so the guest zone cannot be kept away from the home network.")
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
	lanZone := zoneForNetwork(ap.Firewall, "lan")
	if lanZone == nil {
		return block("No LAN firewall zone was found on this access point.")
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
	addForwarding(after, ap.Firewall, opts.Name, "lan", true, &d)
	// The forwarding reaches the internet through the home router, so the home LAN must
	// be blocked explicitly. Rules are evaluated before forwardings.
	addRule(after, opts.Name+"_block_lan", map[string]string{
		"src": opts.Name, "dest": "lan", "dest_ip": lan.String(), "target": "REJECT",
	}, &d, "Block guests from reaching the home network.")
	addRule(after, opts.Name+"_dhcp", map[string]string{"src": opts.Name, "proto": "udp", "dest_port": "67", "target": "ACCEPT"}, &d,
		"Allow DHCP from the access point.")
	addRule(after, opts.Name+"_dns", map[string]string{"src": opts.Name, "proto": "tcp udp", "dest_port": "53", "target": "ACCEPT"}, &d,
		"Allow DNS from the access point.")
	addRule(after, opts.Name+"_ntp", map[string]string{"src": opts.Name, "proto": "udp", "dest_port": "123", "target": "ACCEPT"}, &d,
		"Allow NTP from the access point.")
	// NAT on the AP's LAN zone: guest traffic leaves through the wireless backhaul.
	after["firewall."+lanZone.Section+".masq"] = "1"
	d.Summary = append(d.Summary, "Turn on NAT on the access point's LAN zone (double NAT).")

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

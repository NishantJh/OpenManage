package main

import (
	"context"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"
)

// One-button setup, slice OB0 (docs/one-button-setup.md sections 3, 4 and 6). Pure code: given a
// stored device config and a few answers it builds the plan a person reviews. It reads nothing
// live and writes nothing; applying a plan is a later slice (OB1) through the settings batch
// engine. Every value has a rule with a plain reason. No secret is ever an input, so none can be
// in a plan: password items say where the secret comes from at apply time.

const (
	setupRoleAP     = "ap"
	setupRoleRouter = "router"
	setupFresh      = "fresh"
	setupAdopt      = "adopt"

	// Shown in the plan in place of a secret. The sealed path fills the real value at apply.
	setupSealedNote = "set from the sealed path when you apply"
)

// setupItem is one planned change, shaped like a Slice T settings item plus the reason and the
// package it needs. Key is the full UCI path (package.section.option).
type setupItem struct {
	Key     string `json:"key"`
	Group   string `json:"group"`
	Label   string `json:"label"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Reason  string `json:"reason"`
	Package string `json:"package,omitempty"`
	Sealed  bool   `json:"sealed,omitempty"` // the value comes from the sealed path, never from the plan
}

type setupPlan struct {
	Role    string         `json:"role"`
	Mode    string         `json:"mode"` // fresh or adopt
	Items   []setupItem    `json:"items"`
	Skipped []templateSkip `json:"skipped"`
	Needs   []string       `json:"needs"`   // answers still missing
	Blocked []string       `json:"blocked"` // reasons nothing can be applied yet
	Notes   []string       `json:"notes"`   // plain lines shown with the plan
	Kept    []templateSkip `json:"kept"`    // what is deliberately left alone
}

// setupAnswers holds what the person typed. There is no password field on purpose.
type setupAnswers struct {
	Country       string          `json:"country"`
	SSID          string          `json:"ssid"`
	Name          string          `json:"name"`           // hostname and room label
	Timezone      string          `json:"timezone"`       // POSIX zone string
	ZoneName      string          `json:"zone_name"`      // for example Europe/London
	Address       string          `json:"address"`        // management or LAN address from the IPAM plan
	GatewayDNS    string          `json:"gateway_dns"`    // the router's address, for an access point
	Channel24     string          `json:"channel_24"`     // optional override of the 2.4 GHz channel
	Channel5      string          `json:"channel_5"`      // optional override of the 5 GHz channel
	SecondAPNear  bool            `json:"second_ap_near"` // another AP can be heard: use 40 MHz on 5 GHz
	WANType       string          `json:"wan_type"`       // router: dhcp, pppoe or static
	WANUsername   string          `json:"wan_username"`   // router, PPPoE: the login name; the password is sealed
	LANNetmask    string          `json:"lan_netmask"`
	DHCPStart     string          `json:"dhcp_start"`
	DHCPLimit     string          `json:"dhcp_limit"`
	CPUCores      int             `json:"cpu_cores"`      // router: from stored facts
	SQMChosen     bool            `json:"sqm_chosen"`     // router: keeps flow offloading off
	FullWpad      bool            `json:"full_wpad"`      // wpad supports 11k/11v/11r
	Mesh          bool            `json:"mesh"`           // this AP will join a mesh; all nodes need one full wpad
	UplinkInWAN   bool            `json:"uplink_in_wan"`  // an AP cabled into its WAN port
	UplinkChecked bool            `json:"uplink_checked"` // false: the check has not been made
	WifiAbsent    bool            `json:"-"`              // the user hides Wi-Fi for this device; set from the device row
	NoRoam        map[string]bool `json:"-"`              // networks marked "Never add roaming"
}

// wifiPlanned says whether setup may touch Wi-Fi at all. It does not when the user marked the device
// as having no (used) Wi-Fi, or when the device is already set up (adopt mode) and none of its
// access-point networks is switched on: enabling or rewriting a network someone switched off is
// never setup's call.
func (b *planBuilder) wifiPlanned(in setupAnswers) bool {
	if in.WifiAbsent {
		return false
	}
	if b.plan.Mode == setupFresh {
		return true
	}
	return len(apNetworks(b.cfg)) > 0 || len(apNetworksOrAll(b.cfg)) == 0
}

// lanAddress returns the first LAN address and its netmask. OpenWrt 25.12 stores ipaddr as a
// list of CIDR entries ('192.168.1.1/24'); older builds use a plain address plus netmask.
func lanAddress(cfg uciConfig) (addr, mask string) {
	raw := strings.TrimSpace(strings.Split(cfg["network.lan.ipaddr"], "\n")[0])
	mask = strings.TrimSpace(cfg["network.lan.netmask"])
	if i := strings.Index(raw, "/"); i >= 0 {
		if bits, err := strconv.Atoi(raw[i+1:]); err == nil && bits >= 0 && bits <= 32 {
			mask = prefixNetmask(bits)
		}
		raw = raw[:i]
	}
	return raw, mask
}

// isFreshDevice applies the fingerprint of section 6.1: hostname OpenWrt, Wi-Fi off or named
// OpenWrt, no user-installed packages. The LAN address is not compared: a device moved by the
// prepare helper is still fresh. A device whose config lacks the LAN address or the system
// section is never called fresh.
func isFreshDevice(cfg uciConfig, userPackages int) bool {
	if cfg["system.@system[0].hostname"] != "OpenWrt" {
		return false
	}
	if addr, _ := lanAddress(cfg); addr == "" {
		return false
	}
	if userPackages > 0 {
		return false
	}
	for _, name := range uciSections(cfg, "wireless", "wifi-iface") {
		p := "wireless." + name + "."
		if cfg[p+"disabled"] != "1" && cfg[p+"ssid"] != "" && cfg[p+"ssid"] != "OpenWrt" {
			return false
		}
	}
	return true
}

// apNetworks lists the access-point networks of a config that are switched on and named.
func apNetworks(cfg uciConfig) []string {
	var out []string
	for _, name := range uciSections(cfg, "wireless", "wifi-iface") {
		p := "wireless." + name + "."
		if m := cfg[p+"mode"]; m != "" && m != "ap" {
			continue
		}
		if cfg[p+"ssid"] != "" && cfg[p+"disabled"] != "1" {
			out = append(out, name)
		}
	}
	return out
}

type planBuilder struct {
	cfg  uciConfig
	plan *setupPlan
}

func (b *planBuilder) set(group, label, key, want, reason string) {
	if b.cfg[key] == want {
		return
	}
	b.plan.Items = append(b.plan.Items, setupItem{Key: key, Group: group, Label: label, Before: b.cfg[key], After: want, Reason: reason})
}

func (b *planBuilder) sealed(group, label, key, reason string) {
	b.plan.Items = append(b.plan.Items, setupItem{Key: key, Group: group, Label: label, After: setupSealedNote, Reason: reason, Sealed: true})
}

func (b *planBuilder) keep(label, reason string) {
	b.plan.Kept = append(b.plan.Kept, templateSkip{Label: label, Reason: reason})
}

// buildSetupPlan is the rule table in code form. role is "ap" or "router"; unknown roles give a
// plan that is blocked. In adopt mode existing enabled Wi-Fi networks are kept as they are.
func buildSetupPlan(role string, cfg uciConfig, userPackages int, in setupAnswers) setupPlan {
	plan := setupPlan{Role: role, Mode: setupAdopt, Items: []setupItem{}, Skipped: []templateSkip{}, Needs: []string{}, Blocked: []string{}, Notes: []string{}, Kept: []templateSkip{}}
	if isFreshDevice(cfg, userPackages) {
		plan.Mode = setupFresh
	}
	b := &planBuilder{cfg: cfg, plan: &plan}
	switch role {
	case setupRoleAP:
		b.accessPoint(in)
	case setupRoleRouter:
		b.router(in)
	default:
		plan.Blocked = append(plan.Blocked, "Unknown role: setup covers access points and routers.")
	}
	b.system(in)
	b.alwaysKept()
	return plan
}

func (b *planBuilder) system(in setupAnswers) {
	host, changed := setupHostname(in.Name)
	if cur := b.cfg["system.@system[0].hostname"]; b.plan.Mode == setupAdopt && cur != "" && cur != "OpenWrt" {
		b.keep("Device name "+cur, "Already named; setup never renames a device.")
		host = cur
	}
	if host == "" {
		b.plan.Needs = append(b.plan.Needs, "name")
	} else {
		reason := "Becomes the host name and the room label."
		if changed {
			reason = "A host name may only use letters, digits and hyphens, so \"" + strings.TrimSpace(in.Name) + "\" is written as " + host + "."
		}
		b.set("System", "Device name", "system.@system[0].hostname", host, reason)
	}
	if in.Timezone != "" {
		b.set("System", "Time zone", "system.@system[0].timezone", in.Timezone, "From your browser, so logs and schedules show your time.")
	}
	if in.ZoneName != "" {
		b.set("System", "Time zone name", "system.@system[0].zonename", in.ZoneName, "Goes with the time zone setting.")
	}
}

func (b *planBuilder) alwaysKept() {
	b.keep("Existing Wi-Fi names and passwords", "Never changed by setup.")
	b.keep("Mesh and client-mode interfaces, VLANs, firewall rules", "Not part of setup.")
	b.keep("Firmware", "Setup never installs firmware.")
}

func (b *planBuilder) accessPoint(in setupAnswers) {
	if in.UplinkChecked && in.UplinkInWAN {
		b.plan.Blocked = append(b.plan.Blocked, "Move the cable to a LAN port. In the WAN port the device acts as a second router.")
	}
	if !in.UplinkChecked {
		b.plan.Notes = append(b.plan.Notes, "The uplink port has not been checked yet: the cable to your network must be in a LAN port.")
	}
	if b.wifiPlanned(in) {
		b.radios(in)
		b.networks(in)
		b.roaming(in)
	} else {
		b.wifiSkipped()
	}
	b.apNetwork(in)
}

func (b *planBuilder) wifiSkipped() {
	b.keep("Wi-Fi", "Not used on this device, so setup leaves it as it is.")
}

// radios sets country, channels and widths per radio from the band rules (section 4.2).
func (b *planBuilder) radios(in setupAnswers) {
	if len(uciSections(b.cfg, "wireless", "wifi-device")) == 0 {
		b.plan.Skipped = append(b.plan.Skipped, templateSkip{Label: "Wi-Fi radios", Reason: "This device has no Wi-Fi radio."})
		return
	}
	if in.Country == "" {
		b.plan.Needs = append(b.plan.Needs, "country")
	}
	for _, name := range uciSections(b.cfg, "wireless", "wifi-device") {
		p := "wireless." + name + "."
		band := radioBand(b.cfg, "wireless."+name)
		if in.Country != "" {
			b.set("Wi-Fi radio "+name, "Country", p+"country", in.Country, "The law sets radio power and channels per country.")
		}
		b.set("Wi-Fi radio "+name, "Radio", p+"disabled", "0", "A fresh radio ships off.")
		switch band {
		case "2g":
			ch := in.Channel24
			if ch == "" {
				ch = "1"
			}
			b.set("Wi-Fi radio "+name, "Channel", p+"channel", ch, "Channels 1, 6 and 11 do not overlap.")
			b.set("Wi-Fi radio "+name, "Width", p+"htmode", htmodeFor(b.cfg["wireless."+name+".htmode"], band, 20), "40 MHz on 2.4 GHz hurts neighbours and speed. The Wi-Fi generation the radio already uses is kept.")
		case "5g":
			ch := in.Channel5
			if ch == "" {
				ch = "36"
			}
			w := 80
			if in.SecondAPNear {
				w = 40
			}
			width := htmodeFor(b.cfg["wireless."+name+".htmode"], band, w)
			b.set("Wi-Fi radio "+name, "Channel", p+"channel", ch, "A channel without radar rules (no DFS), so clients are not dropped.")
			b.set("Wi-Fi radio "+name, "Width", p+"htmode", width, "80 MHz is fastest; 40 MHz leaves room for a second access point.")
		default:
			b.plan.Skipped = append(b.plan.Skipped, templateSkip{Label: "Radio " + name, Reason: "Band not recognised, so no channel is chosen. 6 GHz stays off in this version."})
		}
	}
}

// htmodeFor picks a channel width without lowering the Wi-Fi generation. OpenWrt writes the
// radio's best mode when it detects the hardware (HE on Wi-Fi 6, VHT on Wi-Fi 5, HT on Wi-Fi 4),
// so the current htmode prefix is the device's own capability. Only the width changes. With no
// readable current mode the old defaults apply: HT on 2.4 GHz, VHT on 5 GHz.
func htmodeFor(current, band string, width int) string {
	cur := strings.ToUpper(strings.TrimSpace(current))
	family := ""
	for _, f := range []string{"EHT", "HE", "VHT", "HT"} {
		if strings.HasPrefix(cur, f) {
			if rest := cur[len(f):]; rest != "" && rest[0] >= '0' && rest[0] <= '9' {
				family = f
				break
			}
		}
	}
	if family == "" {
		family = "HT"
		if band == "5g" {
			family = "VHT"
		}
	}
	if family == "HT" && width > 40 {
		width = 40
	}
	return family + strconv.Itoa(width)
}

// networks creates the home Wi-Fi on a fresh device. In adopt mode it keeps what exists.
func (b *planBuilder) networks(in setupAnswers) {
	existing := apNetworksOrAll(b.cfg)
	if b.plan.Mode == setupAdopt && len(existing) > 0 {
		b.keep("Wi-Fi networks already on this device", "Adopt mode: shown and kept; only missing items are added.")
		return
	}
	if in.SSID == "" {
		b.plan.Needs = append(b.plan.Needs, "ssid")
		return
	}
	for _, name := range uciSections(b.cfg, "wireless", "wifi-iface") {
		p := "wireless." + name + "."
		if m := b.cfg[p+"mode"]; m != "" && m != "ap" {
			continue
		}
		g := "Wi-Fi network " + name
		b.set(g, "Network name", p+"ssid", in.SSID, "The name your devices will see.")
		b.set(g, "Security", p+"encryption", "psk2+ccmp", "WPA2 works on old and new devices; WPA3-only breaks some clients.")
		b.set(g, "Network", p+"disabled", "0", "A fresh network ships off.")
		b.sealed(g, "Password", p+"key", "Generated and shown once, or typed by you; never kept in the plan.")
	}
}

// roaming turns on 11k and 11v when wpad can do them, and leaves 11r off for one access point.
func (b *planBuilder) roaming(in setupAnswers) {
	if len(apNetworksOrAll(b.cfg)) == 0 {
		return // no network to tune, so no package hint either
	}
	if !in.FullWpad {
		b.plan.Notes = append(b.plan.Notes, "Fast-roaming options need a full wpad package. Setup still works without; the Wi-Fi package upgrade is a separate click.")
		return
	}
	for _, name := range apNetworksOrAll(b.cfg) {
		p := "wireless." + name + "."
		if b.plan.Mode == setupAdopt && b.cfg[p+"disabled"] == "1" {
			continue // a network someone switched off stays untouched
		}
		ssid := b.cfg[p+"ssid"]
		if b.plan.Mode != setupAdopt && in.SSID != "" {
			ssid = in.SSID // a fresh device is renamed to this first
		}
		if in.NoRoam[ssid] {
			continue
		}
		g := "Wi-Fi network " + name
		b.set(g, "Neighbour reports (11k)", p+"ieee80211k", "1", "Helps phones pick a better access point.")
		b.set(g, "Steering hints (11v)", p+"bss_transition", "1", "Lets the network suggest a better access point.")
		b.set(g, "Fast roaming (11r)", p+"ieee80211r", "0", "11r does nothing with one access point and breaks some old clients; it is turned on across access points later.")
	}
}

func apNetworksOrAll(cfg uciConfig) []string {
	var out []string
	for _, name := range uciSections(cfg, "wireless", "wifi-iface") {
		if m := cfg["wireless."+name+".mode"]; m == "" || m == "ap" {
			out = append(out, name)
		}
	}
	return out
}

// apNetwork makes an access point a plain bridge: no address handout, router as gateway and DNS.
func (b *planBuilder) apNetwork(in setupAnswers) {
	g := "Network"
	b.set(g, "Hand out addresses (IPv4)", "dhcp.lan.ignore", "1", "The router hands out addresses; a second server breaks the network.")
	b.set(g, "Announce IPv6", "dhcp.lan.ra", "disabled", "An access point that announces IPv6 breaks clients as badly as a second DHCP server.")
	b.set(g, "IPv6 address handout", "dhcp.lan.dhcpv6", "disabled", "Same reason: the router does this.")
	b.set(g, "IPv6 neighbour relay", "dhcp.lan.ndp", "disabled", "Same reason: the router does this.")
	if b.cfg["network.lan.proto"] == "dhcp" {
		// Follow mode (the easy AP wizard): the router hands this AP its address and gateway, so
		// there is nothing to set and no address to ask for. Writing a static address here would
		// fail ("not static") and break the follow setup.
		b.plan.Notes = append(b.plan.Notes, "This access point takes its address from the router, so setup leaves the address, gateway and DNS alone.")
		return
	}
	if in.Address == "" {
		b.plan.Needs = append(b.plan.Needs, "address")
	} else {
		addr := in.Address
		if merged, msg := withOldPrefix(b.cfg["network.lan.ipaddr"], addr); msg == "" {
			addr = merged // keep the device's own prefix; a bare address must not drop it
		}
		b.set(g, "Address", "network.lan.ipaddr", addr, "From your address plan, so it never clashes.")
	}
	if in.GatewayDNS == "" {
		b.plan.Needs = append(b.plan.Needs, "router")
		return
	}
	b.set(g, "Gateway", "network.lan.gateway", in.GatewayDNS, "Without it the device cannot reach time servers or install packages.")
	b.set(g, "DNS", "network.lan.dns", in.GatewayDNS, "Names are looked up through your router.")
}

// router builds the first-router plan (section 6): WAN type, LAN and DHCP range, speed settings.
func (b *planBuilder) router(in setupAnswers) {
	g := "Internet"
	switch in.WANType {
	case "dhcp", "":
		b.set(g, "Internet type", "network.wan.proto", "dhcp", "Automatic: the provider hands out the address.")
	case "pppoe":
		b.set(g, "Internet type", "network.wan.proto", "pppoe", "Your provider uses a login.")
		if in.WANUsername == "" {
			b.plan.Needs = append(b.plan.Needs, "pppoe_username")
		} else {
			b.set(g, "Login name", "network.wan.username", in.WANUsername, "From your provider.")
		}
		b.sealed(g, "Login password", "network.wan.password", "From your provider; never kept in the plan.")
	case "static":
		b.plan.Needs = append(b.plan.Needs, "static_wan")
		b.plan.Notes = append(b.plan.Notes, "Fixed address: ask for the address, mask, gateway and DNS before this can be planned.")
	default:
		b.plan.Blocked = append(b.plan.Blocked, "Unknown internet type.")
	}
	l := "Home network"
	if in.Address == "" {
		b.plan.Needs = append(b.plan.Needs, "address")
	} else {
		addr, cidr := in.Address, false
		if strings.Contains(b.cfg["network.lan.ipaddr"], "/") {
			// 25.12 keeps ipaddr as a CIDR list with no netmask: a bare address would drop the prefix.
			if ones, ok := netmaskOnes(in.LANNetmask); ok && !strings.Contains(addr, "/") {
				addr, cidr = addr+"/"+strconv.Itoa(ones), true
			} else if merged, msg := withOldPrefix(b.cfg["network.lan.ipaddr"], addr); msg == "" {
				addr = merged
			}
		}
		if wanClash(b.cfg, in.Address, in.LANNetmask) {
			b.plan.Blocked = append(b.plan.Blocked, "The home network address "+in.Address+" is inside the internet (WAN) network. Pick another address range.")
		}
		b.set(l, "Router address", "network.lan.ipaddr", addr, "From your address plan.")
		if cidr {
			in.LANNetmask = ""
		}
	}
	if in.LANNetmask != "" {
		b.set(l, "Netmask", "network.lan.netmask", in.LANNetmask, "From your address plan.")
	}
	if in.DHCPStart != "" {
		b.set(l, "First address handed out", "dhcp.lan.start", in.DHCPStart, "From the address pool suggestion.")
	}
	if in.DHCPLimit != "" {
		b.set(l, "Addresses handed out", "dhcp.lan.limit", in.DHCPLimit, "From the address pool suggestion.")
	}
	if in.CPUCores > 1 {
		b.set("Speed", "Spread network work over cores", "network.globals.packet_steering", "1", "Faster routing on devices with more than one core.")
	}
	if in.SQMChosen {
		b.set("Speed", "Hardware flow offloading", "firewall.@defaults[0].flow_offloading", "0", "Offloading bypasses the speed shaper; this is the trade-off of smooth internet.")
	} else {
		b.set("Speed", "Flow offloading", "firewall.@defaults[0].flow_offloading", "1", "Faster routing when no speed shaper is used.")
	}
	b.plan.Notes = append(b.plan.Notes, "The device password is made at apply time and shown once.")
	b.keep("Firewall defaults and SSH on the home network only", "Nothing is opened to the internet.")
	if in.Country != "" || len(uciSections(b.cfg, "wireless", "wifi-device")) > 0 {
		if b.wifiPlanned(in) {
			b.radios(in)
			b.networks(in)
			b.roaming(in)
		} else {
			b.wifiSkipped()
		}
	}
}

// networkProfile is what the stored configs of the existing access points agree on (section 5).
type networkProfile struct {
	SSIDs      []string // sorted, unique
	Encryption string
	Country    string
	Timezone   string
	DNS        string
	Gateway    string
	Roaming11k bool
	Roaming11v bool
	Roaming11r bool
}

// isGuestSection says whether a wifi-iface is a guest network: the shared guest card's own
// sections, or one on a guest network interface.
func isGuestSection(cfg uciConfig, name string) bool {
	if strings.HasPrefix(name, guestSectionPrefix) {
		return true
	}
	for _, n := range strings.Fields(cfg["wireless."+name+".network"]) {
		if guestNetworkPattern.MatchString(n) {
			return true
		}
	}
	return false
}

// homeNetworks is apNetworks without guest networks: a guest network stays on the access
// points it was put on, so it is never offered to a new one.
func homeNetworks(cfg uciConfig) []string {
	var out []string
	for _, n := range apNetworks(cfg) {
		if !isGuestSection(cfg, n) {
			out = append(out, n)
		}
	}
	return out
}

// deriveNetworkProfile votes across the stored configs of the enrolled access points. It returns
// the winning value of each field and one plain line for every field the devices disagree on, so
// the caller can ask the person to pick a source access point or fix the difference first.
func deriveNetworkProfile(cfgs []uciConfig) (networkProfile, []string) {
	var p networkProfile
	var conflicts []string
	vote := func(label string, get func(uciConfig) string) string {
		counts := map[string]int{}
		for _, c := range cfgs {
			if v := get(c); v != "" {
				counts[v]++
			}
		}
		best, n := "", 0
		for v, c := range counts {
			if c > n || (c == n && v < best) {
				best, n = v, c
			}
		}
		if len(counts) > 1 {
			conflicts = append(conflicts, "Access points disagree on "+label+".")
		}
		return best
	}
	ssids := map[string]bool{}
	for _, c := range cfgs {
		for _, n := range homeNetworks(c) {
			ssids[c["wireless."+n+".ssid"]] = true
		}
	}
	for s := range ssids {
		p.SSIDs = append(p.SSIDs, s)
	}
	sort.Strings(p.SSIDs)
	firstNet := func(c uciConfig, option string) string {
		nets := homeNetworks(c)
		if len(nets) == 0 {
			return ""
		}
		return c["wireless."+nets[0]+"."+option]
	}
	p.Encryption = vote("Wi-Fi security", func(c uciConfig) string { return firstNet(c, "encryption") })
	p.Country = vote("country", func(c uciConfig) string {
		for _, r := range uciSections(c, "wireless", "wifi-device") {
			if v := c["wireless."+r+".country"]; v != "" {
				return v
			}
		}
		return ""
	})
	p.Timezone = vote("time zone", func(c uciConfig) string { return c["system.@system[0].timezone"] })
	p.DNS = vote("DNS", func(c uciConfig) string { return c["network.lan.dns"] })
	p.Gateway = vote("gateway", func(c uciConfig) string { return c["network.lan.gateway"] })
	p.Roaming11k = vote("neighbour reports", func(c uciConfig) string { return firstNet(c, "ieee80211k") }) == "1"
	p.Roaming11v = vote("steering hints", func(c uciConfig) string { return firstNet(c, "bss_transition") }) == "1"
	p.Roaming11r = vote("fast roaming", func(c uciConfig) string { return firstNet(c, "ieee80211r") }) == "1"
	return p, conflicts
}

// setupHostname turns the name a person typed ("Hall AP 2") into a valid host name ("hall-ap-2"):
// letters and digits stay, spaces, dots and underscores become hyphens, anything else is dropped,
// hyphens are collapsed and trimmed, and the result is cut to 63 characters. changed says the
// result differs from what was typed. An empty result means no usable name was given.
func setupHostname(name string) (host string, changed bool) {
	name = strings.TrimSpace(name)
	if settingscatalog.HostnamePattern.MatchString(name) {
		return name, false // already a valid host name: keep it exactly as typed
	}
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			dash = false
		case r == ' ' || r == '-' || r == '_' || r == '.':
			if b.Len() > 0 && !dash {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	host = strings.Trim(b.String(), "-")
	if len(host) > 63 {
		host = strings.Trim(host[:63], "-")
	}
	return host, host != name
}

// deviceWifiAbsent reads the user's "hide Wi-Fi" flag; a read error counts as not set.
func (a *app) deviceWifiAbsent(ctx context.Context, id string) bool {
	var absent bool
	if a.db.QueryRow(ctx, `SELECT wifi_absent FROM devices WHERE id=$1`, id).Scan(&absent) != nil {
		return false
	}
	return absent
}

// netmaskOnes converts a dotted netmask to its prefix length.
func netmaskOnes(mask string) (int, bool) {
	ip := net.ParseIP(strings.TrimSpace(mask)).To4()
	if ip == nil {
		return 0, false
	}
	ones, bits := net.IPMask(ip).Size()
	return ones, bits == 32 && ones >= 8 && ones <= 30
}

// wanClash reports whether the planned LAN address lies inside a static WAN network of the
// stored config. A DHCP or PPPoE WAN address is not in the config, so this only catches the
// static case; the suggestion itself never comes from the WAN interface.
func wanClash(cfg uciConfig, addr, mask string) bool {
	wanAddr := strings.TrimSpace(strings.Split(cfg["network.wan.ipaddr"], "\n")[0])
	if wanAddr == "" || cfg["network.wan.proto"] != "static" {
		return false
	}
	w, ok := parseSubnet(wanAddr, cfg["network.wan.netmask"])
	if !ok || w.network == nil {
		return false
	}
	ip := net.ParseIP(strings.TrimSpace(strings.Split(addr, "/")[0]))
	return ip != nil && w.network.Contains(ip)
}

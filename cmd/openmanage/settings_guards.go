package main

import (
	"encoding/binary"
	"net"
	"sort"
	"strconv"
	"strings"
)

// Typed safety guards that apply to every batch, including the ones internal runners build.

// apDHCPGuard rejects DHCP pool allocation on an access point that is not the DHCP host.
// Such a device can still switch its own DHCP off (ignore) and set DNS fields.
func apDHCPGuard(role string, dhcpHost bool, items []configBatchItem) string {
	if role == "router" || dhcpHost {
		return ""
	}
	for _, item := range items {
		f, ok := settingsField(item.Setting)
		if !ok || f.Config != "dhcp" {
			continue
		}
		switch f.Option {
		case "start", "limit", "dhcp_option":
			return "this device is an access point and does not hand out leases; change DHCP pools on the router"
		case "ignore":
			if item.NewValue == "0" || item.Remove {
				return "this device is an access point and must keep its DHCP server off; enable DHCP on the router"
			}
		}
	}
	return ""
}

// dhcpPoolRangeGuard keeps a changed pool inside its interface subnet and away from the
// interface's own address, so a bad start/limit cannot lock out the router.
func dhcpPoolRangeGuard(cfg uciConfig, items []configBatchItem) string {
	type pool struct {
		section, iface string
		start, limit   int
		hasStart       bool
		hasLimit       bool
	}
	pools := map[string]*pool{}
	changed := map[string]string{}
	for _, item := range items {
		changed[item.Setting] = item.NewValue
		f, ok := settingsField(item.Setting)
		if !ok || f.Config != "dhcp" {
			continue
		}
		if f.Option != "start" && f.Option != "limit" {
			continue
		}
		value, err := strconv.Atoi(item.NewValue)
		if err != nil {
			continue
		}
		p := pools[f.Section]
		if p == nil {
			p = &pool{section: f.Section, iface: cfg["dhcp."+f.Section+".interface"]}
			pools[f.Section] = p
		}
		if f.Option == "start" {
			p.start, p.hasStart = value, true
		} else {
			p.limit, p.hasLimit = value, true
		}
	}
	// An address or mask change is checked against every active pool on that interface, even
	// when the pool itself is not in the batch: the new address must not land inside it.
	for _, item := range items {
		f, ok := settingsField(item.Setting)
		if !ok || f.Config != "network" || (f.Option != "ipaddr" && f.Option != "netmask") {
			continue
		}
		for path, typ := range cfg {
			parts := strings.Split(path, ".")
			if len(parts) != 2 || parts[0] != "dhcp" || typ != "dhcp" || pools[parts[1]] != nil {
				continue
			}
			if cfg[path+".interface"] != f.Section || cfg[path+".ignore"] == "1" {
				continue
			}
			pools[parts[1]] = &pool{section: parts[1], iface: f.Section}
		}
	}
	for _, p := range pools {
		if p.iface == "" {
			continue
		}
		ipValue := cfg["network."+p.iface+".ipaddr"]
		maskValue := cfg["network."+p.iface+".netmask"]
		if v, ok := changed["network."+p.iface+".ipaddr"]; ok {
			ipValue = v
		}
		if v, ok := changed["network."+p.iface+".netmask"]; ok {
			maskValue = v
		}
		// First address only; a CIDR address ("192.168.1.1/24") carries its own mask.
		subnet, ok := parseSubnet(firstAddressValue(ipValue), strings.TrimSpace(maskValue))
		if !ok {
			continue
		}
		ones, _ := subnet.network.Mask.Size()
		if ones >= 31 {
			continue
		}
		ip := net.ParseIP(subnet.Router).To4()
		mask := subnet.network.Mask
		// The pool is judged as start+limit together. A value not in this batch comes from
		// the device (an unset option uses the dnsmasq default), so a one-field change is
		// still checked against the other one.
		if !p.hasStart {
			value, ok := parseUCIInt(cfg["dhcp."+p.section+".start"], defaultPoolStart)
			if !ok {
				continue
			}
			p.start = value
		}
		if !p.hasLimit {
			value, ok := parseUCIInt(cfg["dhcp."+p.section+".limit"], defaultPoolLimit)
			if !ok {
				continue
			}
			p.limit = value
		}
		network := binary.BigEndian.Uint32(ip.Mask(mask))
		first := network + uint32(p.start)
		last := first + uint32(p.limit) - 1
		broadcast := network + (1 << uint(32-ones)) - 1
		router := binary.BigEndian.Uint32(ip)
		if p.start < 1 || p.limit < 1 || last >= broadcast || (router >= first && router <= last) {
			return "the DHCP pool must stay inside this interface's subnet and must not include the router's own address"
		}
	}
	return ""
}

// networkInterfaceNames lists the device's network interfaces (network sections of type
// interface), sorted.
func networkInterfaceNames(cfg uciConfig) []string {
	var out []string
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) == 2 && parts[0] == "network" && typ == "interface" {
			out = append(out, parts[1])
		}
	}
	sort.Strings(out)
	return out
}

// networkDeviceNames lists the kernel interfaces and bridges the device's network config
// already names: every interface's device, every `config device` name and every bridge port,
// sorted.
func networkDeviceNames(cfg uciConfig) []string {
	seen := map[string]bool{}
	for path, v := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 3 || parts[0] != "network" {
			continue
		}
		typ := cfg["network."+parts[1]]
		if (typ == "interface" && parts[2] == "device") || (typ == "device" && (parts[2] == "name" || parts[2] == "ports" || parts[2] == "ifname")) {
			for _, name := range strings.Fields(v) {
				seen[name] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// existingNamesGuard keeps two free-text links pointing at something that exists on the
// device: a Wi-Fi network's `network` must name network interfaces, and an interface's
// `device` must be a kernel interface or bridge the network config already names. A typo in
// either takes the network or the interface down.
func existingNamesGuard(cfg uciConfig, items []configBatchItem) string {
	for _, item := range items {
		if item.Remove {
			continue
		}
		f, ok := settingsField(item.Setting)
		if !ok {
			continue
		}
		switch {
		case f.Config == "wireless" && f.Option == "network":
			names := strings.Fields(item.NewValue)
			if len(names) == 0 {
				return "choose the network this Wi-Fi network is attached to"
			}
			for _, name := range names {
				if cfg["network."+name] != "interface" {
					return "this device has no network called \"" + name + "\"; choose one of: " + strings.Join(networkInterfaceNames(cfg), ", ")
				}
			}
		case f.Config == "network" && f.Option == "device":
			known := networkDeviceNames(cfg)
			found := false
			for _, name := range known {
				found = found || name == item.NewValue
			}
			if !found {
				return "this device has no interface or bridge called \"" + item.NewValue + "\"; choose one of: " + strings.Join(known, ", ")
			}
		}
	}
	return ""
}

// radioBandGuard keeps a radio's channel and width inside its band. A batch that changes one
// is checked against the other's new or live value. An unknown band is not judged.
func radioBandGuard(cfg uciConfig, items []configBatchItem) string {
	changed := map[string]string{}
	radios := map[string]bool{}
	for _, item := range items {
		f, ok := settingsField(item.Setting)
		if !ok || f.Config != "wireless" || (f.Option != "channel" && f.Option != "htmode") {
			continue
		}
		radios[f.Section] = true
		if !item.Remove {
			changed[f.Section+"."+f.Option] = item.NewValue
		}
	}
	for radio := range radios {
		band := radioBand(cfg, "wireless."+radio)
		value := func(option string) string {
			if v, ok := changed[radio+"."+option]; ok {
				return v
			}
			return cfg["wireless."+radio+"."+option]
		}
		if _, ok := changed[radio+".channel"]; ok {
			if msg := channelFitsBand(band, value("channel")); msg != "" {
				return msg
			}
		}
		if _, ok := changed[radio+".htmode"]; ok {
			if width := htmodeWidth(value("htmode")); band == "2g" && width > 40 {
				return "a 2.4 GHz radio can only use 20 or 40 MHz wide channels"
			}
		}
	}
	return ""
}

// channelFitsBand says why a channel number cannot be used on a band, or "".
func channelFitsBand(band, channel string) string {
	n, err := strconv.Atoi(channel)
	if err != nil {
		return "" // "auto": the radio picks
	}
	switch band {
	case "2g":
		if n < 1 || n > 14 {
			return "a 2.4 GHz radio uses channels 1 to 14"
		}
	case "5g":
		if n < 36 || n > 177 {
			return "a 5 GHz radio uses channels 36 to 177"
		}
	case "6g":
		if n < 1 || n > 233 {
			return "a 6 GHz radio uses channels 1 to 233"
		}
	}
	return ""
}

// htmodeWidth reads the channel width in MHz from an htmode such as VHT80 or HE40 (0: unknown).
func htmodeWidth(htmode string) int {
	digits := strings.TrimLeft(htmode, "ABCDEFGHIJKLMNOPQRSTUVWXYZ")
	n, _ := strconv.Atoi(strings.TrimRight(digits, "+-"))
	return n
}

// settingsGuardMessage runs every typed guard for a device. The management-path guards
// (accessGuard and the rest of L4) run in managementImpact, which also knows the address.
func settingsGuardMessage(role string, dhcpHost bool, cfg uciConfig, items []configBatchItem) string {
	if msg := apDHCPGuard(role, dhcpHost, items); msg != "" {
		return msg
	}
	if msg := existingNamesGuard(cfg, items); msg != "" {
		return msg
	}
	if msg := radioBandGuard(cfg, items); msg != "" {
		return msg
	}
	return dhcpPoolRangeGuard(cfg, items)
}

// wifiSecurityGuard refuses WPA3 (SAE / SAE-mixed), open-encrypted (OWE), required PMF
// (ieee80211w=2), or 802.11v bss_transition=1 when the stored package inventory is
// -mini, -basic, or unknown (#786 fail-closed). It also refuses writing bss_transition=0
// (which crashes wpad-basic radios) and prevents switching an open/OWE interface to PSK/SAE
// without a passphrase.
//
// staged lists, per Wi-Fi section, a passphrase that is written in the same batch (setup
// supplies one for each new network): such a section has its key, so it may leave open mode.
func wifiSecurityGuard(wpad hostapdVariant, cfg uciConfig, items []configBatchItem, staged ...map[string]string) string {
	for _, item := range items {
		f, ok := settingsField(item.Setting)
		if !ok || f.Config != "wireless" {
			continue
		}
		if f.Option == "bss_transition" && !item.Remove {
			v := strings.TrimSpace(item.NewValue)
			if v == "0" || strings.EqualFold(v, "false") || strings.EqualFold(v, "off") {
				if wpad != variantFull {
					return "do not write bss_transition=0 on limited or unconfirmed wpad builds (remove the option instead)"
				}
			}
			if (v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "on")) && wpad != variantFull {
				if wpad == variantUnknown {
					return "network steering (802.11v) cannot be enabled until this device's Wi-Fi package is read; refresh the device first"
				}
				return "network steering (802.11v) needs a full wpad package (such as wpad-mbedtls or wpad-openssl). Upgrade the Wi-Fi package first."
			}
			continue
		}
		if item.Remove {
			continue
		}
		if f.Option == "ieee80211w" && strings.TrimSpace(item.NewValue) == "2" && wpad != variantFull {
			if wpad == variantUnknown {
				return "required management frame protection (ieee80211w=2) cannot be enabled until this device's Wi-Fi package is read; refresh the device first"
			}
			return "required management frame protection (ieee80211w=2) needs a full wpad package"
		}
		if f.Option != "encryption" {
			continue
		}
		next := strings.ToLower(strings.TrimSpace(item.NewValue))
		switch next {
		case "sae", "sae-mixed", "owe":
			if wpad == variantUnknown {
				return "WPA3 and open-encrypted (OWE) cannot be enabled because this device's Wi-Fi package is unknown; refresh the device first."
			}
			if wpad == variantMini || wpad == variantBasic {
				return "WPA3 and open-encrypted (OWE) need a full wpad package (such as wpad-mbedtls or wpad-openssl). Upgrade the Wi-Fi package first."
			}
		}
		cur := strings.ToLower(strings.TrimSpace(cfg["wireless."+f.Section+".encryption"]))
		if (cur == "" || cur == "none" || cur == "owe") && next != "" && next != "none" && next != "owe" {
			hasKey := strings.TrimSpace(cfg["wireless."+f.Section+".key"]) != "" ||
				strings.TrimSpace(cfg["wireless."+f.Section+".sae_password"]) != ""
			for _, m := range staged {
				if strings.TrimSpace(m[f.Section]) != "" {
					hasKey = true
				}
			}
			if !hasKey {
				return "switching from open or OWE to a password-protected mode needs a passphrase; set one on the device first"
			}
		}
	}
	return ""
}

// wanSideNetworks lists the networks that sit in a firewall zone named wan (or whose own
// name starts with wan), so SSH can never be bound to the internet side.
func wanSideNetworks(cfg uciConfig) map[string]bool {
	out := map[string]bool{}
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) == 2 && parts[0] == "network" && typ == "interface" && strings.HasPrefix(strings.ToLower(parts[1]), "wan") {
			out[parts[1]] = true
		}
		if len(parts) == 2 && parts[0] == "firewall" && typ == "zone" && strings.EqualFold(cfg[path+".name"], "wan") {
			for _, n := range strings.Fields(cfg[path+".network"]) {
				out[n] = true
			}
		}
	}
	return out
}

// accessGuard (L11) keeps SSH off the internet side and on a network that exists. Removing
// the SSH interface would make dropbear listen everywhere, so it is refused too. Web page
// listeners must stay on local addresses.
func accessGuard(cfg uciConfig, items []configBatchItem) string {
	wan := wanSideNetworks(cfg)
	for _, item := range items {
		f, ok := settingsField(item.Setting)
		if !ok {
			continue
		}
		if f.Config == "dropbear" && f.Option == "Interface" {
			if item.Remove {
				return "SSH must keep a local network to listen on; removing it would open SSH on every network, including the internet side"
			}
			for _, name := range strings.Fields(item.NewValue) {
				if wan[name] {
					return "SSH cannot listen on the internet side (" + name + ")"
				}
				if cfg["network."+name] != "interface" {
					return "SSH listens on a network that does not exist on this device: " + name
				}
			}
			if strings.TrimSpace(item.NewValue) == "" {
				return "choose the local network SSH listens on"
			}
		}
		if f.Config == "uhttpd" && (f.Option == "listen_http" || f.Option == "listen_https") {
			if !item.Remove {
				for _, line := range strings.Split(item.NewValue, "\n") {
					host, _, _ := net.SplitHostPort(strings.TrimSpace(line))
					if ip := net.ParseIP(host); ip != nil && !ip.IsUnspecified() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
						return "the web page can only listen on local addresses; " + host + " is a public address"
					}
				}
			}
		}
	}
	return ""
}

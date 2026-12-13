package main

import (
	"context"
	"net"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"
)

// L4: the computed lockout check. managementImpact reads the device's live configuration
// (the store copy of `uci export`), applies the batch to a copy, and compares the path
// OpenManage uses to reach the device before and after. It replaces guessing from one field
// at a time: any batch that cuts the path is refused with a plain reason, and any batch that
// touches the path is marked management class (typed device name, no one-click Undo).
//
// It is generic: the management interface is found from the address OpenManage connects to
// (static address or CIDR in any subnet, or the LAN interface when the address comes by DHCP),
// the bridge from the interface's device, the firewall zone from the zone's network list, and
// the SSH listeners from dropbear, so DSA, swconfig, PPPoE, DHCP and Wi-Fi-uplink devices all
// use the same rules. The fixed rules from accessGuard (SSH off the internet side) run here too.

// managementImpactResult is what the analyzer decides for one batch.
type managementImpactResult struct {
	// Refuse is a plain reason the batch cuts the management path; "" means allowed.
	Refuse string
	// Management marks a batch that touches the management path: it needs the typed device name.
	Management bool
	// ClientsReconnect marks a batch that makes connected clients reconnect: it needs the
	// client tick even when no single field carries the disruptive risk.
	ClientsReconnect bool
	// Reasons are the plain lines the review shows ("moves the address this device is managed at").
	Reasons []string
}

// managementImpact analyses a batch. address is the address OpenManage connects to. taken maps
// addresses already used by enrolled devices, the server and stored leases to a plain name; a
// nil map skips the clash check.
func managementImpact(cfg uciConfig, items []configBatchItem, address string, taken map[string]string) managementImpactResult {
	var res managementImpactResult
	if msg := accessGuard(cfg, items); msg != "" {
		res.Refuse = msg
		return res
	}
	before := lockoutFacts(cfg, address, nil)
	if msg := networkSectionGuard(cfg, items, before); msg != "" {
		res.Refuse = msg
		return res
	}
	after := applyBatchToConfig(cfg, items)
	post := lockoutFacts(after, address, before.ifaces)

	if msg := lockoutRefusal(before, post); msg != "" {
		res.Refuse = msg
		return res
	}
	if msg := firewallZoneGuard(cfg, after, items); msg != "" {
		res.Refuse = msg
		return res
	}
	if msg := mwan3ConfigGuard(after, items); msg != "" {
		res.Refuse = msg
		return res
	}
	if msg := wireguardGuard(after, items, address); msg != "" {
		res.Refuse = msg
		return res
	}
	if msg := addressClashGuard(cfg, after, items, address, taken); msg != "" {
		res.Refuse = msg
		return res
	}
	res.Management, res.Reasons = managementTouch(cfg, items, before)
	res.ClientsReconnect = clientsReconnect(cfg, items)
	if res.ClientsReconnect {
		res.Reasons = append(res.Reasons, "devices on this network reconnect")
	}
	return res
}

// pathFacts is the management path read from one configuration.
type pathFacts struct {
	address string
	// ifaces are the network interfaces that carry the management address.
	ifaces []string
	// devices are the kernel devices (ports, bridges) those interfaces sit on; bridges are the
	// ones defined by a `config device` that still has ports.
	devices []string
	bridges []string
	// zones are the firewall zones holding those interfaces; zonesExist says the firewall
	// is configured at all.
	zones      []string
	zonesExist bool
	// sshOpen is whether SSH from the management network can reach the device.
	sshOpen   bool
	sshReason string
	// dropbear state.
	dropbearCount int
	dropbearOn    int
	// listensOnPath is whether an enabled SSH listener accepts the management interfaces.
	listensOnPath bool
	// uplink is a Wi-Fi client section carrying the management interface, if any.
	uplink string
	// uplinkUp is whether that uplink and its radio are enabled.
	uplinkUp bool
}

// lockoutFacts reads the path. When ifaces is nil the management interfaces are found from the
// address; otherwise those named interfaces are followed (so a moved address is still the same
// interface), dropping any that no longer exist or are disabled.
func lockoutFacts(cfg uciConfig, address string, ifaces []string) pathFacts {
	f := pathFacts{address: address}
	if ifaces == nil {
		f.ifaces = managementInterfaces(cfg, address)
	} else {
		for _, n := range ifaces {
			if cfg["network."+n] == "interface" && cfg["network."+n+".disabled"] != "1" {
				f.ifaces = append(f.ifaces, n)
			}
		}
	}
	f.devices, f.bridges = interfaceDevices(cfg, f.ifaces)
	f.zones, f.zonesExist = managementZones(cfg, f.ifaces)
	f.dropbearCount, f.dropbearOn, f.listensOnPath = dropbearState(cfg, f.ifaces)
	f.sshOpen, f.sshReason = sshReachable(cfg, f)
	f.uplink, f.uplinkUp = staUplink(cfg, f.ifaces)
	return f
}

// lockoutRefusal compares the path before and after and returns the first thing a batch newly
// breaks. A path that was already broken is not blamed on the batch.
func lockoutRefusal(before, after pathFacts) string {
	if len(before.ifaces) == 0 {
		return "" // the management interface is unknown; the address guards judge the batch
	}
	for _, name := range before.ifaces {
		found := false
		for _, n := range after.ifaces {
			found = found || n == name
		}
		if !found {
			return "this would remove or disable the network (" + name + ") OpenManage uses to manage this device"
		}
	}
	for _, bridge := range before.bridges {
		still, live := false, false
		for _, d := range after.devices {
			still = still || d == bridge
		}
		for _, b := range after.bridges {
			live = live || b == bridge
		}
		if still && !live {
			return "this would leave " + bridge + ", the bridge OpenManage manages this device through, with no ports"
		}
	}
	if before.dropbearCount > 0 && after.dropbearCount == 0 {
		return "this would delete every SSH listener, so OpenManage could not reach the device"
	}
	if before.dropbearOn > 0 && after.dropbearOn == 0 {
		return "this would turn off the last SSH listener, so OpenManage could not reach the device"
	}
	if before.listensOnPath && !after.listensOnPath && after.dropbearOn > 0 {
		return "SSH would no longer listen on the network OpenManage manages this device through"
	}
	if before.sshOpen && !after.sshOpen {
		return "the firewall would block SSH from the network OpenManage manages this device through (" + after.sshReason + ")"
	}
	if before.uplink != "" && before.uplinkUp && (after.uplink == "" || !after.uplinkUp) {
		return "this device is managed over its Wi-Fi link to the network; this would switch that link off"
	}
	return ""
}

// managementInterfaces finds the interfaces that carry the management address: a static
// address or CIDR that names it, or an address inside the interface's subnet. A DHCP LAN
// interface has no address in the export, so `lan` stands in for it.
func managementInterfaces(cfg uciConfig, address string) []string {
	if address == "" {
		return nil
	}
	addr := net.ParseIP(address)
	var out []string
	for _, name := range networkInterfaceNames(cfg) {
		path := "network." + name
		if cfg[path+".disabled"] == "1" {
			continue
		}
		if containsAddressValue(cfg[path+".ipaddr"], address) {
			out = append(out, name)
			continue
		}
		if addr == nil || cfg[path+".proto"] != "static" {
			continue
		}
		for _, line := range strings.Split(cfg[path+".ipaddr"], "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if sub, ok := parseSubnet(line, strings.TrimSpace(cfg[path+".netmask"])); ok && sub.network.Contains(addr) {
				out = append(out, name)
				break
			}
		}
	}
	if len(out) == 0 && cfg["network.lan"] == "interface" && cfg["network.lan.proto"] == "dhcp" && cfg["network.lan.disabled"] != "1" {
		out = append(out, "lan")
	}
	return out
}

// interfaceDevices lists the kernel devices the interfaces sit on (the device option and the
// legacy ifname) and which of them are bridges defined with ports.
func interfaceDevices(cfg uciConfig, ifaces []string) (devices, bridges []string) {
	seen := map[string]bool{}
	for _, name := range ifaces {
		for _, opt := range []string{"device", "ifname"} {
			for _, d := range strings.Fields(cfg["network."+name+"."+opt]) {
				if d = strings.TrimPrefix(d, "@"); d != "" {
					seen[d] = true
				}
			}
		}
	}
	for d := range seen {
		devices = append(devices, d)
		if bridgeSection(cfg, d) != "" {
			bridges = append(bridges, d)
		}
	}
	sort.Strings(devices)
	sort.Strings(bridges)
	return devices, bridges
}

// bridgeSection returns the `config device` section that defines a bridge with a port, or "".
func bridgeSection(cfg uciConfig, name string) string {
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "network" || typ != "device" {
			continue
		}
		if cfg[path+".name"] != name || cfg[path+".type"] != "bridge" {
			continue
		}
		if len(strings.Fields(cfg[path+".ports"]+" "+cfg[path+".ifname"])) == 0 {
			continue // a bridge with no ports carries nothing: treat as gone
		}
		return parts[1]
	}
	return ""
}

// managementZones lists the firewall zones that hold the interfaces.
func managementZones(cfg uciConfig, ifaces []string) ([]string, bool) {
	var zones []string
	exist := false
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "firewall" || typ != "zone" {
			continue
		}
		exist = true
		for _, n := range strings.Fields(cfg[path+".network"]) {
			for _, i := range ifaces {
				if n == i {
					zones = append(zones, cfg[path+".name"])
				}
			}
		}
	}
	sort.Strings(zones)
	return zones, exist
}

// dropbearState counts the SSH listeners, how many are on, and whether an enabled one
// accepts connections on the management interfaces (an empty Interface means all).
func dropbearState(cfg uciConfig, ifaces []string) (count, on int, onPath bool) {
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "dropbear" || typ != "dropbear" {
			continue
		}
		count++
		if cfg[path+".enable"] == "0" {
			continue
		}
		on++
		listen := strings.Fields(cfg[path+".Interface"])
		if len(listen) == 0 {
			onPath = true
		}
		for _, l := range listen {
			for _, i := range ifaces {
				if l == i {
					onPath = true
				}
			}
		}
	}
	return count, on, onPath
}

// sshPorts lists the TCP ports the enabled SSH listeners use (22 when unset).
func sshPorts(cfg uciConfig) []int {
	var ports []int
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "dropbear" || typ != "dropbear" || cfg[path+".enable"] == "0" {
			continue
		}
		p := 22
		if n, err := strconv.Atoi(strings.TrimSpace(cfg[path+".Port"])); err == nil && n > 0 {
			p = n
		}
		ports = append(ports, p)
	}
	if len(ports) == 0 {
		ports = []int{22}
	}
	return ports
}

// sshReachable decides whether the firewall lets SSH in from the management network. With no
// firewall configured everything is open. An interface in no zone is dropped by fw4. A zone
// that accepts input is open unless an enabled rule rejects SSH; a closed zone needs an
// enabled accept rule for the SSH port.
func sshReachable(cfg uciConfig, f pathFacts) (bool, string) {
	if !f.zonesExist || len(f.ifaces) == 0 {
		return true, ""
	}
	if len(f.zones) == 0 {
		return false, "the network is in no firewall zone"
	}
	ports := sshPorts(cfg)
	for _, zone := range f.zones {
		policy, accept, reject := "", false, false
		for path, typ := range cfg {
			parts := strings.Split(path, ".")
			if len(parts) != 2 || parts[0] != "firewall" {
				continue
			}
			switch typ {
			case "zone":
				if cfg[path+".name"] == zone {
					policy = strings.ToUpper(cfg[path+".input"])
				}
			case "rule":
				if cfg[path+".enabled"] == "0" || cfg[path+".disabled"] == "1" || cfg[path+".dest"] != "" || cfg[path+".src"] != zone {
					continue
				}
				if p := strings.ToLower(cfg[path+".proto"]); p != "" && p != "all" && !strings.Contains(" "+p+" ", " tcp ") {
					continue
				}
				if !rulePortsCover(cfg[path+".dest_port"], ports) {
					continue
				}
				switch strings.ToUpper(cfg[path+".target"]) {
				case "ACCEPT":
					accept = true
				case "REJECT", "DROP":
					reject = true
				}
			}
		}
		open := policy == "ACCEPT" || policy == ""
		if policy == "" {
			open = true // fw4 default for an unset input policy on a LAN zone is accept
		}
		if reject || (!open && !accept) {
			return false, "zone " + zone + " does not accept SSH"
		}
	}
	return true, ""
}

// rulePortsCover reports whether a rule's destination ports include any SSH port; an empty
// value means every port.
func rulePortsCover(destPort string, ports []int) bool {
	if strings.TrimSpace(destPort) == "" {
		return true
	}
	for _, token := range strings.Fields(destPort) {
		lo, hi, ok := parsePortToken(token)
		if !ok {
			continue
		}
		for _, p := range ports {
			if p >= lo && p <= hi {
				return true
			}
		}
	}
	return false
}

// staUplink finds a Wi-Fi client section (mode sta) attached to a management interface,
// which means the device is managed over its Wi-Fi link, and whether it and its radio are on.
func staUplink(cfg uciConfig, ifaces []string) (string, bool) {
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" || cfg[path+".mode"] != "sta" {
			continue
		}
		attached := false
		for _, n := range strings.Fields(cfg[path+".network"]) {
			for _, i := range ifaces {
				attached = attached || n == i
			}
		}
		if !attached {
			continue
		}
		up := cfg[path+".disabled"] != "1"
		if radio := cfg[path+".device"]; radio != "" && cfg["wireless."+radio+".disabled"] == "1" {
			up = false
		}
		return parts[1], up
	}
	return "", false
}

// applyBatchToConfig returns a copy of cfg with the batch applied: field sets and removes,
// and the section add, delete and edit operations.
func applyBatchToConfig(cfg uciConfig, items []configBatchItem) uciConfig {
	out := make(uciConfig, len(cfg)+len(items))
	for k, v := range cfg {
		out[k] = v
	}
	for i, it := range items {
		if isSectionOpItem(it) {
			prefix := it.Config + "." + it.Section
			switch it.Op {
			case "delete_section":
				for k := range out {
					if k == prefix || strings.HasPrefix(k, prefix+".") {
						delete(out, k)
					}
				}
			case "add_section":
				id := newSectionID(it, i)
				out[it.Config+"."+id] = it.SectionType
				for k, v := range it.Values {
					out[it.Config+"."+id+"."+k] = v
				}
			case "edit_section":
				for k, v := range it.Values {
					if v == "" {
						delete(out, prefix+"."+k)
					} else {
						out[prefix+"."+k] = v
					}
				}
			}
			continue
		}
		f, ok := settingsField(it.Setting)
		if !ok {
			continue
		}
		path := f.Config + "." + f.Section + "." + f.Option
		if it.Remove {
			delete(out, path)
		} else {
			out[path] = it.NewValue
		}
	}
	return out
}

// addressClashGuard refuses a new interface address that another device, the server or a
// stored lease already uses, and a list of several addresses on the management interface.
func addressClashGuard(before, after uciConfig, items []configBatchItem, address string, taken map[string]string) string {
	for _, it := range items {
		var section, value string
		switch {
		case isSectionOpItem(it):
			if it.Config != "network" || it.SectionType != "interface" || it.Op == "delete_section" || it.Op == "reorder" {
				continue
			}
			section, value = it.Section, it.Values["ipaddr"]
		default:
			f, ok := settingsField(it.Setting)
			if !ok || f.Config != "network" || f.Option != "ipaddr" || it.Remove {
				continue
			}
			section, value = f.Section, it.NewValue
		}
		lines := strings.Fields(strings.ReplaceAll(value, "\n", " "))
		if len(lines) == 0 {
			continue
		}
		oldValue := before["network."+section+".ipaddr"]
		isManagement := containsAddressValue(oldValue, address)
		if isManagement && len(lines) > 1 {
			return "the management interface can only have one address when it is changed here; remove the extra addresses first"
		}
		for _, line := range lines {
			ip := line
			if i := strings.IndexByte(ip, '/'); i >= 0 {
				ip = ip[:i]
			}
			if containsAddressValue(oldValue, ip) {
				continue
			}
			if who, ok := taken[ip]; ok {
				return ip + " is already used by " + who
			}
		}
	}
	return ""
}

// managementTouch reports whether the batch touches the management path, with plain reasons.
func managementTouch(cfg uciConfig, items []configBatchItem, path pathFacts) (bool, []string) {
	var reasons []string
	add := func(r string) {
		for _, e := range reasons {
			if e == r {
				return
			}
		}
		reasons = append(reasons, r)
	}
	isMgmtIface := func(name string) bool {
		for _, i := range path.ifaces {
			if i == name {
				return true
			}
		}
		return false
	}
	isMgmtDevice := func(name string) bool {
		for _, d := range path.devices {
			if d == name {
				return true
			}
		}
		return false
	}
	for _, it := range items {
		config, section, option := it.Config, it.Section, ""
		if !isSectionOpItem(it) {
			f, ok := settingsField(it.Setting)
			if !ok {
				continue
			}
			config, section, option = f.Config, f.Section, f.Option
		}
		switch config {
		case "network":
			typ := cfg["network."+section]
			if typ == "" {
				typ = it.SectionType
			}
			if typ == "interface" && isMgmtIface(section) && touchesMgmtInterfaceAddress(it, option) {
				add("changes the network this device is managed through")
			}
			if typ == "device" && isMgmtDevice(cfg["network."+section+".name"]) {
				add("changes the port or bridge this device is managed through")
			}
		case "dropbear":
			add("changes SSH, the way OpenManage reaches this device")
		case "firewall":
			typ := cfg["firewall."+section]
			if typ == "" {
				typ = it.SectionType
			}
			if typ == "zone" {
				for _, n := range strings.Fields(cfg["firewall."+section+".network"]) {
					if isMgmtIface(n) && touchesMgmtFirewallZone(cfg, it, section, option, isMgmtIface) {
						add("changes the firewall zone this device is managed through")
					}
				}
			}
			if typ == "defaults" {
				add("changes the firewall defaults")
			}
		case "wireless":
			if cfg["wireless."+section+".mode"] == "sta" && path.uplink == section {
				add("changes the Wi-Fi link this device is managed over")
			}
		}
	}
	return len(reasons) > 0, reasons
}

// touchesMgmtInterfaceAddress reports whether an edit to a management network interface actually
// changes its address, protocol, device or enabled state (not a benign option like route metric).
func touchesMgmtInterfaceAddress(it configBatchItem, option string) bool {
	isAddrOpt := func(k string) bool {
		switch k {
		case "ipaddr", "netmask", "gateway", "defaultroute", "proto", "device", "ifname", "disabled":
			return true
		}
		return false
	}
	if !isSectionOpItem(it) {
		return isAddrOpt(option)
	}
	if it.Op == "delete_section" {
		return true
	}
	for k := range it.Values {
		if isAddrOpt(k) {
			return true
		}
	}
	return false
}

// touchesMgmtFirewallZone reports whether an edit to a firewall zone holding a management
// interface changes policies or removes a management interface (merely appending another network
// such as wan2 to the zone's network list does not touch how OpenManage reaches the device).
func touchesMgmtFirewallZone(cfg uciConfig, it configBatchItem, section, option string, isMgmtIface func(string) bool) bool {
	if !isSectionOpItem(it) {
		if option != "network" {
			return true
		}
		next := map[string]bool{}
		for _, n := range strings.Fields(it.NewValue) {
			next[n] = true
		}
		for _, n := range strings.Fields(cfg["firewall."+section+".network"]) {
			if isMgmtIface(n) && !next[n] {
				return true
			}
		}
		return false
	}
	if it.Op == "delete_section" {
		return true
	}
	for k, v := range it.Values {
		if k != "network" {
			return true
		}
		next := map[string]bool{}
		for _, n := range strings.Fields(v) {
			next[n] = true
		}
		for _, n := range strings.Fields(cfg["firewall."+section+".network"]) {
			if isMgmtIface(n) && !next[n] {
				return true
			}
		}
	}
	return false
}

// clientsReconnect reports whether the batch makes connected clients reconnect: it touches a
// LAN-side interface or bridge, or a Wi-Fi network clients are on.
func clientsReconnect(cfg uciConfig, items []configBatchItem) bool {
	for _, it := range items {
		config, section, option := it.Config, it.Section, ""
		if !isSectionOpItem(it) {
			f, ok := settingsField(it.Setting)
			if !ok {
				continue
			}
			config, section, option = f.Config, f.Section, f.Option
		}
		switch config {
		case "network":
			typ := cfg["network."+section]
			if typ == "" {
				typ = it.SectionType
			}
			if typ == "device" {
				// A new bridge with no ports carries no clients yet, so nothing reconnects.
				if it.Op == "add_section" && strings.TrimSpace(it.Values["ports"]) == "" {
					continue
				}
				return true
			}
			if typ == "interface" && !strings.HasPrefix(strings.ToLower(section), "wan") && cfg["network."+section+".proto"] != "pppoe" {
				switch option {
				case "", "ipaddr", "netmask", "device", "disabled", "proto", "mtu":
					return true
				}
			}
		case "wireless":
			if cfg["wireless."+section] == "wifi-iface" && cfg["wireless."+section+".mode"] != "sta" {
				switch option {
				case "ssid", "encryption", "network", "disabled", "hidden", "ieee80211w":
					return true
				}
			}
		}
	}
	return false
}

// takenAddresses lists the addresses other things already use, for the clash check: enrolled
// devices, imported leases and this device's own reservations. A failed read returns what it
// has; the check then simply knows less (the device's own firmware still refuses nothing, so
// the preview stays conservative only for what it can see).
func (a *app) takenAddresses(ctx context.Context, deviceID string, cfg uciConfig) map[string]string {
	taken := map[string]string{}
	if rows, err := a.db.Query(ctx, `SELECT address, name FROM devices WHERE id<>$1`, deviceID); err == nil {
		for rows.Next() {
			var addr, name string
			if rows.Scan(&addr, &name) == nil {
				taken[addr] = name
			}
		}
		if rows.Err() != nil {
			clear(taken)
		}
		rows.Close()
	}
	if rows, err := a.db.Query(ctx, `SELECT ip, hostname FROM imported_leases`); err == nil {
		for rows.Next() {
			var ip, host string
			if rows.Scan(&ip, &host) == nil {
				if host == "" {
					host = "a device with a stored lease"
				}
				taken[ip] = host
			}
		}
		if rows.Err() != nil {
			clear(taken)
		}
		rows.Close()
	}
	for path, typ := range cfg {
		if parts := strings.Split(path, "."); len(parts) == 2 && parts[0] == "dhcp" && typ == "host" {
			if ip := cfg[path+".ip"]; ip != "" {
				taken[ip] = "a reserved address on this device"
			}
		}
	}
	return taken
}

// interfaceNamePattern is what netifd accepts for a network name: short, lower case, no dots.
var interfaceNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,14}$`)

// managementMoveOptions are the interface options whose change moves or breaks the address
// OpenManage connects to. They only change through the address fields, which verify a
// reconnect at the new address; a section edit has no such check.
var managementMoveOptions = []string{"ipaddr", "netmask", "gateway", "proto", "device", "ifname"}

// networkSectionGuard (L12/L13) judges adding, editing and deleting network interfaces and
// bridges: a valid new name, no moving the management interface by a section edit, and no
// deleting something another setting still uses (a Wi-Fi network, DHCP pool, firewall zone,
// route, SSH listener, or the interface on a bridge).
func networkSectionGuard(cfg uciConfig, items []configBatchItem, path pathFacts) string {
	isMgmt := func(name string) bool {
		for _, i := range path.ifaces {
			if i == name {
				return true
			}
		}
		return false
	}
	for idx, it := range items {
		if !isSectionOpItem(it) || it.Config != "network" {
			continue
		}
		switch it.SectionType {
		case "interface":
			switch it.Op {
			case "add_section":
				if !interfaceNamePattern.MatchString(it.Section) || it.Section == "loopback" || it.Section == "globals" {
					return "give the new network a short lower-case name (letters, digits, underscore; at most 15)"
				}
				if cfg["network."+it.Section] != "" {
					return "this device already has a network called " + it.Section
				}
				if it.Values["proto"] == "static" && it.Values["ipaddr"] == "" {
					return "a network with a fixed address needs that address"
				}
			case "edit_section":
				if isMgmt(it.Section) {
					for _, opt := range managementMoveOptions {
						if v, ok := it.Values[opt]; ok && v != cfg["network."+it.Section+"."+opt] {
							return "this is the network OpenManage manages the device through; change its address, protocol or port with the address fields so the move is verified"
						}
					}
				}
			case "delete_section":
				if isMgmt(it.Section) {
					return "this is the network OpenManage manages the device through and cannot be removed"
				}
				// Judge on the config as earlier items in this batch leave it, so a zone edit listed
				// before the delete (an Undo, or a basket) clears the reference first.
				if who := interfaceInUse(applyBatchToConfig(cfg, items[:idx]), it.Section); who != "" {
					return "network " + it.Section + " is still used by " + who + "; remove that first"
				}
			}
		case "device":
			if it.Op == "delete_section" || (it.Op == "edit_section" && it.Values["name"] != "" && it.Values["name"] != cfg["network."+it.Section+".name"]) {
				name := cfg["network."+it.Section+".name"]
				for _, iface := range networkInterfaceNames(cfg) {
					if cfg["network."+iface+".device"] == name {
						return name + " is still used by network " + iface + "; move that network first"
					}
				}
			}
			if it.Op == "add_section" || it.Op == "edit_section" {
				for _, name := range []string{it.Values["name"]} {
					if name != "" && !interfaceDeviceName.MatchString(name) {
						return "a bridge name uses letters, digits, dash, dot or underscore (at most 15)"
					}
				}
			}
		}
	}
	return ""
}

var interfaceDeviceName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,14}$`)

// interfaceInUse says what still refers to a network, in plain words, or "".
func interfaceInUse(cfg uciConfig, name string) string {
	var paths []string
	for path := range cfg {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	has := func(list string) bool {
		for _, n := range strings.Fields(list) {
			if n == name {
				return true
			}
		}
		return false
	}
	for _, path := range paths {
		parts := strings.Split(path, ".")
		if len(parts) != 2 {
			continue
		}
		switch cfg[path] {
		case "wifi-iface":
			if has(cfg[path+".network"]) {
				return "Wi-Fi network " + cfg[path+".ssid"]
			}
		case "dhcp":
			if cfg[path+".interface"] == name {
				return "its DHCP server"
			}
		case "zone":
			if has(cfg[path+".network"]) {
				return "firewall zone " + cfg[path+".name"]
			}
		case "route", "route6":
			if cfg[path+".interface"] == name {
				return "a static route"
			}
		case "dropbear":
			if has(cfg[path+".Interface"]) {
				return "SSH"
			}
		}
	}
	return ""
}

// newSectionID is the key a section added by this batch has in the after-state: the real ID
// once it is created, else the name the user gave it (a named section such as wan2), else a
// placeholder by position.
func newSectionID(it configBatchItem, i int) string {
	switch {
	case it.CreatedSection != "":
		return it.CreatedSection
	case it.Section != "":
		return it.Section
	}
	return "new" + strconv.Itoa(i)
}

// firewallZoneGuard (L17) judges adding, editing and deleting firewall zones: a valid unique
// name, only networks that exist, each network in one zone, and no deleting or renaming a
// zone that forwardings, rules or redirects still name. Whether the management network keeps
// its SSH access is judged by the lockout check on the same after-state.
func firewallZoneGuard(before, after uciConfig, items []configBatchItem) string {
	touched := map[string]bool{}
	for i, it := range items {
		if !isSectionOpItem(it) || it.Config != "firewall" || it.SectionType != "zone" || it.Op == "reorder" {
			continue
		}
		id := it.Section
		if it.Op == "add_section" {
			id = newSectionID(it, i)
		}
		oldName := before["firewall."+it.Section+".name"]
		if it.Op == "delete_section" {
			if who := zoneInUse(before, oldName); who != "" {
				return "zone " + oldName + " is still used by " + who + "; remove that first"
			}
			continue
		}
		if it.Op == "edit_section" {
			if nn, ok := it.Values["name"]; ok && nn != oldName {
				if who := zoneInUse(before, oldName); who != "" {
					return "zone " + oldName + " is still used by " + who + "; a zone with rules cannot be renamed here"
				}
			}
		}
		touched[id] = true
		if name := after["firewall."+id+".name"]; !settingscatalog.ZoneNamePattern.MatchString(name) {
			return "give the zone a short name: a letter, then up to 10 letters, digits, dash or underscore"
		}
	}
	if len(touched) == 0 {
		return ""
	}
	owner := map[string]string{}
	names := map[string]string{}
	var ids []string
	for path, typ := range after {
		if parts := strings.Split(path, "."); len(parts) == 2 && parts[0] == "firewall" && typ == "zone" {
			ids = append(ids, parts[1])
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		path := "firewall." + id
		name := after[path+".name"]
		if other, dup := names[name]; dup && name != "" && (touched[id] || touched[other]) {
			return "this device already has a firewall zone called " + name
		}
		names[name] = id
		for _, n := range strings.Fields(after[path+".network"]) {
			// Only a network this change adds to the zone is judged: a stale name the zone
			// already listed before is not this change's problem.
			if touched[id] && after["network."+n] != "interface" && !slices.Contains(strings.Fields(before[path+".network"]), n) {
				return "zone " + name + " lists network " + n + ", which this device does not have"
			}
			if prev, dup := owner[n]; dup && (touched[id] || touched[prev]) {
				return "network " + n + " would be in two zones (" + after["firewall."+prev+".name"] + " and " + name + "); a network belongs to one zone"
			}
			owner[n] = id
		}
	}
	return ""
}

// zoneInUse says what still refers to a zone by name, in plain words, or "".
func zoneInUse(cfg uciConfig, name string) string {
	if name == "" {
		return ""
	}
	var paths []string
	for path := range cfg {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "firewall" {
			continue
		}
		switch cfg[path] {
		case "forwarding":
			if cfg[path+".src"] == name || cfg[path+".dest"] == name {
				return "a forwarding between zones"
			}
		case "rule", "redirect", "nat":
			if cfg[path+".src"] == name || cfg[path+".dest"] == name {
				return "a firewall rule"
			}
		}
	}
	return ""
}

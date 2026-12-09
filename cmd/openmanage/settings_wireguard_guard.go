package main

import (
	"net"
	"regexp"
	"sort"
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"
)

var wgInterfaceNamePattern = regexp.MustCompile(`^wg[0-9]$`)

// wireguardGuard (L21) judges WireGuard tunnels and peers on the state after the batch: a
// tunnel is named wg0 to wg3, a peer belongs to a tunnel that exists, two peers of one tunnel
// never share a public key, and no peer that routes its allowed addresses may swallow the
// management address (that would cut the path OpenManage uses). Replacing the default route is
// not refused here; it is flagged on the item and needs the typed device name.
func wireguardGuard(after uciConfig, items []configBatchItem, address string) string {
	touched := false
	for _, it := range items {
		if !isSectionOpItem(it) || it.Config != "network" {
			continue
		}
		if settingscatalog.IsWireGuardPeerType(it.SectionType) {
			touched = true
		}
		if it.Op == "add_section" && it.SectionType == "interface" && it.Values["proto"] == "wireguard" {
			touched = true
			if !wgInterfaceNamePattern.MatchString(it.Section) {
				return "name a WireGuard tunnel wg0, wg1, wg2 or wg3"
			}
		}
		if it.Op == "delete_section" || it.Op == "edit_section" {
			touched = true
		}
	}
	if !touched {
		return ""
	}
	var paths []string
	for path, typ := range after {
		if parts := strings.Split(path, "."); len(parts) == 2 && parts[0] == "network" && settingscatalog.IsWireGuardPeerType(typ) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	mgmt := net.ParseIP(strings.TrimSpace(address))
	keys := map[string]bool{}
	for _, path := range paths {
		iface := strings.TrimPrefix(after[path], "wireguard_")
		if after["network."+iface] != "interface" || after["network."+iface+".proto"] != "wireguard" {
			return "a WireGuard peer needs the tunnel " + iface + " to exist; remove the peer first or keep the tunnel"
		}
		key := iface + "/" + after[path+".public_key"]
		if after[path+".public_key"] != "" && keys[key] {
			return "two peers of " + iface + " have the same public key"
		}
		keys[key] = true
		if mgmt != nil && after[path+".route_allowed_ips"] == "1" {
			for _, e := range settingscatalog.WGAllowedIPs(after[path+".allowed_ips"]) {
				if _, n, err := net.ParseCIDR(e); err == nil && n.Contains(mgmt) {
					ones, _ := n.Mask.Size()
					if ones > 0 {
						return "the peer's allowed addresses include the address this device is managed through (" + address + "); that traffic would go into the tunnel"
					}
				}
			}
		}
	}
	return ""
}

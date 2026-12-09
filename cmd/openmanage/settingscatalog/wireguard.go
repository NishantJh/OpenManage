package settingscatalog

import (
	"encoding/base64"
	"net"
	"regexp"
	"strconv"
	"strings"
)

// WireGuard (L21, docs/dev/design/wireguard.md). A tunnel is a network interface with proto
// wireguard; its peers are network sections of type wireguard_<interface>. The private and
// preshared keys are never catalog options: they go through the sealed Device secrets path.

// WireGuardMaxTunnels is how many tunnels (wg0 to wg3) the peer lists cover.
const WireGuardMaxTunnels = 4

var wgPeerDescPattern = regexp.MustCompile(`^[A-Za-z0-9 ._-]{1,64}$`)

// IsWireGuardPeerType reports whether a network section type is a WireGuard peer.
func IsWireGuardPeerType(t string) bool {
	return strings.HasPrefix(t, "wireguard_") && len(t) > len("wireguard_")
}

// ValidWireGuardKey accepts a public key: 32 bytes in standard base64 (44 characters).
func ValidWireGuardKey(v string) bool {
	if len(v) != 44 {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(v)
	return err == nil && len(b) == 32
}

func checkWGPublicKey(v string) string {
	if !ValidWireGuardKey(v) {
		return "Public key must be the 44-character key the other end shows"
	}
	return ""
}

// WGAllowedIPs splits an allowed_ips value into its entries.
func WGAllowedIPs(v string) []string { return strings.Fields(v) }

func checkWGAllowedIPs(v string) string {
	f := WGAllowedIPs(v)
	if len(f) == 0 || len(f) > 64 {
		return "Give 1 to 64 addresses or networks, separated by spaces"
	}
	for _, e := range f {
		if !validIPOrCIDR(e) {
			return "Allowed addresses must be IP addresses or networks such as 10.8.0.2/32"
		}
	}
	return ""
}

func checkWGAddresses(v string) string {
	f := strings.Fields(v)
	if len(f) == 0 || len(f) > 8 {
		return "Give 1 to 8 addresses with prefix, such as 10.8.0.1/24"
	}
	for _, e := range f {
		if _, _, err := net.ParseCIDR(e); err != nil {
			return "Tunnel addresses must have a prefix, such as 10.8.0.1/24"
		}
	}
	return ""
}

func checkWGEndpointHost(v string) string {
	if net.ParseIP(v) != nil {
		return ""
	}
	return validDDNSHost(v)
}

func checkWGDescription(v string) string {
	if !wgPeerDescPattern.MatchString(v) {
		return "Name may use letters, digits, space and . _ -"
	}
	return ""
}

// WGReplacesDefaultRoute is true for a peer that sends all traffic through the tunnel:
// route_allowed_ips on and an allowed address of 0.0.0.0/0 or ::/0.
func WGReplacesDefaultRoute(vals map[string]string) bool {
	if vals["route_allowed_ips"] != "1" {
		return false
	}
	for _, e := range WGAllowedIPs(vals["allowed_ips"]) {
		if e == "0.0.0.0/0" || e == "::/0" {
			return true
		}
	}
	return false
}

var wgListenPortOption = CatalogOption{
	Name: "listen_port", Label: "Listen port", Help: "UDP port the tunnel waits on. 51820 is usual. Leave empty on a device that only calls out.",
	Kind: "port", Placeholder: "51820", Depends: []DependsCond{{Option: "proto", In: []string{"wireguard"}}},
	Level: "advanced", Restart: "interface",
}

var wgAddressesOption = CatalogOption{
	Name: "addresses", Label: "Tunnel addresses", Help: "This device's address inside the tunnel, with prefix, for example 10.8.0.1/24. Separate several with spaces. Set the private key in Device secrets (Settings > System).",
	Kind: KindList, Placeholder: "10.8.0.1/24", Depends: []DependsCond{{Option: "proto", In: []string{"wireguard"}}},
	Level: "advanced", Restart: "interface", Check: checkWGAddresses,
}

func wgPeerOptions() []CatalogOption {
	return []CatalogOption{
		{Name: "description", Label: "Name", Help: "A short name for this peer, for example phone.", Kind: KindString, Required: true, Level: "advanced", Restart: "interface", Check: checkWGDescription},
		{Name: "public_key", Label: "Public key", Help: "The peer's public key (not a secret). Each peer on a tunnel needs its own.", Kind: KindString, Required: true, Level: "advanced", Restart: "interface", Check: checkWGPublicKey},
		{Name: "allowed_ips", Label: "Allowed addresses", Help: "Addresses this peer may use, for example 10.8.0.2/32. 0.0.0.0/0 sends all internet traffic through the peer.", Kind: KindList, Required: true, Placeholder: "10.8.0.2/32", Level: "advanced", Restart: "interface", Check: checkWGAllowedIPs},
		{Name: "endpoint_host", Label: "Peer address", Help: "Where to reach the peer: a host name or IP address. Leave empty if the peer calls in.", Kind: KindString, Level: "advanced", Restart: "interface", Check: checkWGEndpointHost},
		{Name: "endpoint_port", Label: "Peer port", Help: "The peer's UDP port.", Kind: "port", Placeholder: "51820", Level: "advanced", Restart: "interface"},
		{Name: "persistent_keepalive", Label: "Keep-alive (seconds)", Help: "Send a packet this often so a peer behind NAT stays reachable. 25 is usual; 0 is off.", Kind: KindInt, Min: intPtr(0), Max: intPtr(65535), Level: "advanced", Restart: "interface"},
		{Name: "route_allowed_ips", Label: "Add routes", Help: "Send traffic for the allowed addresses through the tunnel. With 0.0.0.0/0 this replaces the internet route and needs the device name typed to confirm.", Kind: KindBool, Default: "0", Options: []string{"0", "1"}, Words: map[string]string{"0": "No", "1": "Yes"}, Level: "advanced", Restart: "interface"},
	}
}

func wgPeerSections() []CatalogSection {
	out := make([]CatalogSection, 0, WireGuardMaxTunnels)
	for i := 0; i < WireGuardMaxTunnels; i++ {
		n := "wg" + strconv.Itoa(i)
		out = append(out, CatalogSection{
			Page: "wireguard", Package: "network", Type: "wireguard_" + n,
			Label: "Peers of " + n, Singular: "peer",
			Help:   "Computers, phones or sites that connect through the tunnel " + n + ". Make the tunnel first under Interfaces (protocol WireGuard, name " + n + "), set its private key in Device secrets, then add peers here. Put the tunnel in a firewall zone (Settings > Firewall) or its traffic is blocked. The package wireguard-tools must be installed.",
			CanAdd: true, CanDelete: true, TitleFrom: "description", Level: "advanced",
			Options: wgPeerOptions(),
		})
	}
	return out
}

func init() { sectionList = append(sectionList, wgPeerSections()...) }

package main

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// LLDP neighbours (connections section 7, "Later (LLDP)"; parser only). An opt-in `lldpd` on a
// device can report what is plugged into each port, which is the one thing OpenWrt alone cannot
// tell. Nothing here runs a command, adds a route or touches the UI: the parser and the matcher
// are built and tested so the wiring can come later.

// lldpPeer is one neighbour as `lldpcli -f json show neighbors` described it. Macs holds every
// MAC the peer named in its chassis id and management address; matching uses only those.
type lldpPeer struct {
	LocalPort     string
	ChassisName   string
	ChassisIDType string
	ChassisID     string
	PortID        string
	PortDescr     string
	Macs          []string
}

const (
	maxLLDPPeers = 256
	maxLLDPRunes = 128
)

// lldpText cleans device text and caps it, so a malformed or huge value cannot reach a page.
func lldpText(s string) string {
	s = cleanText(s)
	if utf8.RuneCountInString(s) <= maxLLDPRunes {
		return s
	}
	return string([]rune(s)[:maxLLDPRunes])
}

// parseLLDPNeighbours walks the lldpcli JSON. lldpd emits an object or an array for both
// "interface" and "chassis" depending on how many it holds, so every shape is accepted. Odd
// shapes and invalid JSON give what could be read (or nil), never a panic. Capped at
// maxLLDPPeers.
func parseLLDPNeighbours(jsonText string) []lldpPeer {
	var root any
	if err := json.Unmarshal([]byte(jsonText), &root); err != nil {
		return nil
	}
	doc, _ := root.(map[string]any)
	lldp, _ := doc["lldp"].(map[string]any)
	if lldp == nil {
		return nil
	}
	var peers []lldpPeer
	for _, entry := range lldpInterfaces(lldp["interface"]) {
		for _, n := range lldpObjects(entry.peer) {
			for _, p := range lldpPeersFor(entry.port, n) {
				if len(peers) >= maxLLDPPeers {
					return peers
				}
				peers = append(peers, p)
			}
		}
	}
	return peers
}

// lldpInterfaces flattens "interface" into local port name and neighbour value pairs. Each entry
// is a map from port name to one neighbour object or an array of them.
func lldpInterfaces(v any) []struct {
	port string
	peer any
} {
	var out []struct {
		port string
		peer any
	}
	for _, entry := range lldpObjects(v) {
		for port, peer := range entry {
			out = append(out, struct {
				port string
				peer any
			}{port, peer})
		}
	}
	return out
}

// lldpObjects treats a value as a list of JSON objects: an array becomes its members, a single
// object becomes a one-item list, anything else is ignored (never a panic).
func lldpObjects(v any) []map[string]any {
	switch x := v.(type) {
	case map[string]any:
		return []map[string]any{x}
	case []any:
		var out []map[string]any
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}

// lldpPeersFor builds the peers for one local port and one neighbour entry, one per chassis.
func lldpPeersFor(localPort string, n map[string]any) []lldpPeer {
	port, _ := n["port"].(map[string]any)
	portID := lldpID(port, "id")
	portDescr, _ := port["descr"].(string)
	portBase := lldpPeer{
		LocalPort: lldpText(localPort),
		PortID:    lldpText(portID),
		PortDescr: lldpText(portDescr),
	}
	var out []lldpPeer
	for _, chassisEntry := range lldpObjects(n["chassis"]) {
		for name, chassisValue := range chassisEntry {
			chassis, _ := chassisValue.(map[string]any)
			if chassis == nil {
				continue
			}
			p := portBase
			p.ChassisName = lldpText(name)
			p.ChassisIDType = lldpText(lldpIDType(chassis))
			p.ChassisID = lldpText(lldpID(chassis, "id"))
			if strings.EqualFold(p.ChassisIDType, "mac") {
				if mac, ok := normalizeMAC(p.ChassisID); ok {
					p.ChassisID = mac // stored the same way the matching MACs are
				}
			}
			p.Macs = lldpMacs(chassis)
			out = append(out, p)
		}
	}
	return out
}

// lldpID reads "<field>": {"type": ..., "value": ...} and returns the value.
func lldpID(obj map[string]any, field string) string {
	id, _ := obj[field].(map[string]any)
	if id == nil {
		return ""
	}
	value, _ := id["value"].(string)
	return value
}

func lldpIDType(chassis map[string]any) string {
	id, _ := chassis["id"].(map[string]any)
	if id == nil {
		return ""
	}
	t, _ := id["type"].(string)
	return t
}

// lldpMacs collects the MACs a peer named: its chassis id when that is a MAC, and any
// management address that parses as one. A chassis id of another type (a name, a local token)
// never matches, which is the rule from connections section 7.
func lldpMacs(chassis map[string]any) []string {
	var macs []string
	seen := map[string]bool{}
	add := func(raw string) {
		if mac, ok := normalizeMAC(raw); ok && !seen[mac] {
			seen[mac] = true
			macs = append(macs, mac)
		}
	}
	if strings.EqualFold(lldpIDType(chassis), "mac") {
		add(lldpID(chassis, "id"))
	}
	if mgmt, ok := chassis["mgmt-ip"].(string); ok {
		add(mgmt) // only a MAC-shaped management address is kept by normalizeMAC
	}
	return macs
}

// matchLLDPPeer finds the enrolled device a peer is, from every MAC we know for a device. It
// never matches on the chassis name, and a peer whose MACs point to two devices is ambiguous
// and returns false.
func matchLLDPPeer(peer lldpPeer, known map[string]string) (deviceID string, ok bool) {
	for _, mac := range peer.Macs {
		id, found := known[strings.ToLower(mac)]
		if !found || id == "" {
			continue
		}
		if deviceID != "" && deviceID != id {
			return "", false
		}
		deviceID = id
	}
	return deviceID, deviceID != ""
}

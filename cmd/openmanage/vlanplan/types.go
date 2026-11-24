package vlanplan

// The observation and network shapes come from VLAN discovery. They live here so the pure
// planner can take a device read without importing the main package; the main package aliases
// them, so discovery code is unchanged.

// LinkState is one interface's carrier state.
type LinkState struct {
	Up        bool
	SpeedMbps int
}

// Observation is the bounded fixed-line output discovery parses.
type Observation struct {
	Release      string
	Kinds        map[string]string // interface -> conduit, wifi, bridge, ethernet
	Links        map[string]LinkState
	MemberBridge map[string]string // interface -> the bridge it belongs to
	Neighbours   map[string]string
	FDB          map[string]string // MAC -> the bridge port it was learned on
	Routes       []string          // live IPv4 routes as CIDR, for overlap checks
}

// PortMode is one port's membership in a VLAN.
type PortMode struct {
	Port   string `json:"port"`
	Tagged bool   `json:"tagged"`
	PVID   bool   `json:"pvid"`
}

// VLAN is one existing VLAN with its port membership.
type VLAN struct {
	ID     int        `json:"id"`
	Device string     `json:"device,omitempty"`
	Ports  []PortMode `json:"ports"`
}

// Network is one existing network interface.
type Network struct {
	Name     string `json:"name"`
	Proto    string `json:"proto"`
	Device   string `json:"device,omitempty"`
	Disabled bool   `json:"disabled"`
}

// TopologyDevice is the readiness verdict the VLAN topology supplies for one device.
type TopologyDevice struct {
	DeviceID   string
	DeviceName string
	Status     string // ready, unsupported, unreadable
	Reason     string
}

// Topology is the part of the VLAN topology the plan consumes. The main package builds it
// from `buildVLANTopology`, so this package stays free of discovery code.
type Topology struct {
	Devices  []TopologyDevice
	Warnings []string
}

// PathLink is one hop of the stored router-to-device path (connections C7b): the parent's
// port toward the child and the child's own port. The planner never reads a forwarding table.
type PathLink struct {
	ParentKind string
	ParentID   string
	ParentName string
	ParentPort string
	ChildKind  string
	ChildID    string
	ChildName  string
	ChildPort  string
	Medium     string
	State      string
}

// Link media and states match the network_links vocabulary (docs/connections.md section 2).
const (
	MediumCable        = "cable"
	MediumWifiBackhaul = "wifi_backhaul"

	StateConfirmed = "confirmed"
	StateInferred  = "inferred"
	StateUnknown   = "unknown"
	StateConflict  = "conflict"
)

// NetworkInfo is the parsed part of `uci export network` that discovery and the plan need.
type NetworkInfo struct {
	Swconfig    bool
	HasVLANS    bool
	Bridge      string
	BridgePorts []string
	VLANs       []VLAN
	Networks    []Network
}

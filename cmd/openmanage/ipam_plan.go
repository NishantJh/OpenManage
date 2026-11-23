package main

import (
	"context"
	"net"

	"github.com/NishantJh/OpenManage/cmd/openmanage/addressplan"
	"github.com/jackc/pgx/v5"
)

// IPAM address plan, Ask mode (plan.md Section 11, phase I5). An administrator defines named
// address ranges per DHCP host ("servers" .21-.50) and tags live clients with a role. For
// each tagged client without a reservation, OpenManage proposes an address in the role's
// range. A proposal is only a suggestion: the person accepts it through the normal
// reservation workflow (phase I3), which previews, asks for the client-impact opt-in when a
// connected device would move, applies with rollback and audits. Nothing here writes to a
// device. Auto mode is a later phase. See docs/addresses.md.

const (
	planMaxRolesPerRouter = 12
	planMaxTagsPerRouter  = 500
	planBodyLimit         = 1024
)

type planRole struct {
	Name       string
	Start, End string
	lo, hi     uint32
}

// planClient is a live client of one router that carries a role tag.
type planClient struct {
	MAC, IP, Role string
}

type planProposal struct {
	DeviceID  string `json:"device_id"`
	Role      string `json:"role"`
	CurrentIP string `json:"current_ip"`
	IP        string `json:"ip"`
	MACHint   string `json:"mac_hint"`
	// Moves is true when the proposal differs from the client's current address. Applying
	// it needs the reservation workflow's client-impact opt-in.
	Moves  bool   `json:"moves"`
	Reason string `json:"reason,omitempty"` // set (and IP empty) when no address could be proposed
}

// planPackageSubnets adapts the loaded view to the pure address planner.
func planPackageSubnets(subnets []ipamSubnet) []addressplan.Subnet {
	out := make([]addressplan.Subnet, 0, len(subnets))
	for _, s := range subnets {
		out = append(out, addressplan.Subnet{DeviceID: s.DeviceID, CIDR: s.CIDR, Router: s.Router,
			PoolStart: s.PoolStart, PoolEnd: s.PoolEnd})
	}
	return out
}

func planPackageAddresses(addresses []ipamAddress) []addressplan.Address {
	out := make([]addressplan.Address, 0, len(addresses))
	for _, a := range addresses {
		out = append(out, addressplan.Address{IP: a.IP, NoteOnly: noteOnly(a.Sources)})
	}
	return out
}

func planPackageRoles(roles []planRole) []addressplan.Role {
	out := make([]addressplan.Role, 0, len(roles))
	for _, r := range roles {
		out = append(out, addressplan.Role{Name: r.Name, Start: r.Start, End: r.End, Lo: r.lo, Hi: r.hi})
	}
	return out
}

// validatePlanRole checks a role name and range against the router's subnets.
func validatePlanRole(name, start, end string, subnets []ipamSubnet) (lo, hi uint32, msg string) {
	return addressplan.ValidateRole(name, start, end, planPackageSubnets(subnets))
}

// planRangesOverlap reports the name of an existing role (other than skip) whose range
// intersects [lo, hi].
func planRangesOverlap(roles []planRole, skip string, lo, hi uint32) string {
	return addressplan.RangesOverlap(planPackageRoles(roles), skip, lo, hi)
}

// planProposals proposes a reservation address for each tagged client that has none.
func planProposals(v ipamView, deviceID string, roles []planRole, clients []planClient, reserved map[string]bool) []planProposal {
	pkgClients := make([]addressplan.Client, 0, len(clients))
	for _, c := range clients {
		pkgClients = append(pkgClients, addressplan.Client{MAC: c.MAC, IP: c.IP, Role: c.Role})
	}
	got := addressplan.Proposals(planPackageSubnets(v.Subnets), planPackageAddresses(v.Addresses), deviceID,
		planPackageRoles(roles), pkgClients, reserved)
	out := make([]planProposal, 0, len(got))
	for _, p := range got {
		out = append(out, planProposal{DeviceID: p.DeviceID, Role: p.Role, CurrentIP: p.CurrentIP, IP: p.IP,
			MACHint: p.MACHint, Moves: p.Moves, Reason: p.Reason})
	}
	return out
}

func planTagDigest(key []byte, deviceID, mac string) string {
	return keyedDigest(key, "openmanage:ipam-plan-tag:v1:"+deviceID, mac)
}

// loadPlanRoles reads the stored roles of one router.
func loadPlanRoles(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, deviceID string) ([]planRole, error) {
	rows, err := q.Query(ctx, `SELECT name, range_start, range_end FROM ipam_plan_roles WHERE device_id=$1 ORDER BY name`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []planRole
	for rows.Next() {
		var r planRole
		if err := rows.Scan(&r.Name, &r.Start, &r.End); err != nil {
			return nil, err
		}
		if x, ok := ip4Uint(net.ParseIP(r.Start)); ok {
			r.lo = x
		}
		if x, ok := ip4Uint(net.ParseIP(r.End)); ok {
			r.hi = x
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// planLiveClient is one live client of one router, tagged or not.
type planLiveClient struct {
	MAC, IP, Role, Hostname string
}

// planLiveClientsAll lists the router's live clients: leases first, then neighbour entries from
// the router and from every other polled device (an address may be seen only by an access
// point). Only addresses in one of the router's subnets count, and a MAC is taken from its
// first in-subnet sighting. Role is empty when the client is not tagged; Hostname comes from a
// lease and may be empty.
func planLiveClientsAll(obs []*ipamObservation, subnets []ipamSubnet, tags map[string]string, key []byte, deviceID string) []planLiveClient {
	names := map[string]string{}
	for _, o := range obs {
		if o == nil {
			continue
		}
		for _, l := range o.Leases {
			if l.Hostname != "" {
				names[l.MAC] = l.Hostname
			}
		}
	}
	seen := map[string]bool{}
	var out []planLiveClient
	add := func(mac, ip string) {
		if seen[mac] {
			return
		}
		parsed := net.ParseIP(ip)
		in := false
		for _, s := range subnets {
			if s.network != nil && parsed != nil && s.network.Contains(parsed) {
				in = true
				break
			}
		}
		if !in {
			return
		}
		seen[mac] = true
		role := tags[planTagDigest(key, deviceID, mac)]
		out = append(out, planLiveClient{MAC: mac, IP: ip, Role: role, Hostname: names[mac]})
	}
	for _, o := range obs {
		if o == nil {
			continue
		}
		for _, l := range o.Leases {
			add(l.MAC, l.IP)
		}
	}
	for _, o := range obs {
		if o == nil {
			continue
		}
		for _, n := range o.Neigh {
			add(n.MAC, n.IP)
		}
	}
	return out
}

// planTaggedClients keeps only the clients that carry a role.
func planTaggedClients(all []planLiveClient) []planClient {
	var out []planClient
	for _, c := range all {
		if c.Role != "" {
			out = append(out, planClient{MAC: c.MAC, IP: c.IP, Role: c.Role})
		}
	}
	return out
}

// planLiveClients lists the router's tagged live clients (the input of the proposal list).
func planLiveClients(obs []*ipamObservation, subnets []ipamSubnet, tags map[string]string, key []byte, deviceID string) []planClient {
	return planTaggedClients(planLiveClientsAll(obs, subnets, tags, key, deviceID))
}

func routerSubnets(v ipamView, deviceID string) []ipamSubnet {
	var out []ipamSubnet
	for _, s := range v.Subnets {
		if s.DeviceID == deviceID {
			out = append(out, s)
		}
	}
	return out
}

func isDHCPRouter(v ipamView, deviceID string) bool {
	for _, r := range v.Routers {
		if r.DeviceID == deviceID {
			return true
		}
	}
	return false
}

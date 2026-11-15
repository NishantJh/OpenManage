package main

import (
	"context"
	"net"
	"regexp"
	"sort"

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

var planRoleName = regexp.MustCompile(`^[a-z0-9][a-z0-9 _-]{0,23}$`)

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

// validatePlanRole checks a role name and range against the router's subnets. It returns the
// numeric bounds or a message safe to show. The range must lie in one static subnet of the
// router, on usable host addresses, and must not touch that subnet's DHCP pool: an address in
// the pool may be leased to any client at any time.
func validatePlanRole(name, start, end string, subnets []ipamSubnet) (lo, hi uint32, msg string) {
	if !planRoleName.MatchString(name) {
		return 0, 0, "role name: 1 to 24 lower-case letters, digits, spaces, dashes or underscores"
	}
	a, ok1 := strictIPv4(start)
	b, ok2 := strictIPv4(end)
	if !ok1 || !ok2 {
		return 0, 0, "start and end must be IPv4 addresses"
	}
	lo, _ = ip4Uint(a)
	hi, _ = ip4Uint(b)
	if lo > hi {
		return 0, 0, "start must not be after end"
	}
	for _, s := range subnets {
		if s.network == nil || !s.network.Contains(a) {
			continue
		}
		if !s.network.Contains(b) {
			return 0, 0, "start and end must be in the same subnet"
		}
		netw, _ := ip4Uint(s.network.IP)
		ones, _ := s.network.Mask.Size()
		bcast := netw | ^uint32(0)>>uint(ones)
		if lo <= netw || hi >= bcast {
			return 0, 0, "the range must use host addresses, not the network or broadcast address"
		}
		if s.hasPool && lo <= s.poolHi && hi >= s.poolLo {
			return 0, 0, "the range must not overlap the DHCP pool (" + s.PoolStart + " to " + s.PoolEnd + ")"
		}
		if r, ok := ip4Uint(net.ParseIP(s.Router)); ok && r >= lo && r <= hi {
			return 0, 0, "the range must not contain the router address"
		}
		return lo, hi, ""
	}
	return 0, 0, "the range is not in a subnet of this router"
}

// planRangesOverlap reports the name of an existing role (other than skip) whose range
// intersects [lo, hi].
func planRangesOverlap(roles []planRole, skip string, lo, hi uint32) string {
	for _, r := range roles {
		if r.Name != skip && lo <= r.hi && hi >= r.lo {
			return r.Name
		}
	}
	return ""
}

// planProposals proposes a reservation address for each tagged client that has none. A
// client already inside its role's range is proposed at its current address, which moves
// nothing. Otherwise the first free address in the range is used (the same search as the
// free-address hint); two clients never get the same proposal.
func planProposals(v ipamView, deviceID string, roles []planRole, clients []planClient, reserved map[string]bool) []planProposal {
	byName := map[string]planRole{}
	for _, r := range roles {
		byName[r.Name] = r
	}
	sorted := append([]planClient(nil), clients...)
	// Clients already inside their range come first so a mover never takes their address.
	inRange := func(c planClient) bool {
		r, ok := byName[c.Role]
		cur := ipSortKey(c.IP)
		return ok && cur >= r.lo && cur <= r.hi
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		if a, b := inRange(sorted[i]), inRange(sorted[j]); a != b {
			return a
		}
		return ipSortKey(sorted[i].IP) < ipSortKey(sorted[j].IP)
	})
	work := v
	work.Addresses = append([]ipamAddress(nil), v.Addresses...)
	out := []planProposal{}
	for _, c := range sorted {
		role, ok := byName[c.Role]
		if !ok || reserved[c.MAC] {
			continue
		}
		p := planProposal{DeviceID: deviceID, Role: c.Role, CurrentIP: c.IP, MACHint: maskMAC(c.MAC)}
		if cur, ok := ip4Uint(net.ParseIP(c.IP)); ok && cur >= role.lo && cur <= role.hi {
			p.IP = c.IP
			work.Addresses = append(work.Addresses, ipamAddress{IP: c.IP})
			out = append(out, p)
			continue
		}
		cidr := ""
		for _, s := range v.Subnets {
			if s.DeviceID == deviceID && s.network != nil && s.network.Contains(uintIP(role.lo)) {
				cidr = s.CIDR
				break
			}
		}
		ip, _, errMsg := ipamFreeAddress(work, cidr, role.Start, role.End)
		switch {
		case errMsg != "":
			p.Reason = "the role range no longer matches a subnet of this router"
		case ip == "":
			p.Reason = "no free address is left in the " + role.Name + " range"
		default:
			p.IP, p.Moves = ip, true
			work.Addresses = append(work.Addresses, ipamAddress{IP: ip})
		}
		out = append(out, p)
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

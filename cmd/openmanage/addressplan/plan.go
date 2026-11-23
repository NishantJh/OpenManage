// Package addressplan is the pure IPAM address planner (code review D5): no database, no SSH.
// It takes the subnets, addresses and role tags the handlers already loaded and proposes a
// reservation address for each tagged client. Nothing here writes to a device.
package addressplan

import (
	"encoding/binary"
	"net"
	"regexp"
	"sort"
)

const (
	// FreeScanLimit bounds how many addresses a free-address search looks at.
	FreeScanLimit = 65536

	ReasonFull          = "No free address was found outside the DHCP pool in this range."
	ReasonScanLimit     = "The range is too large to scan; narrow it with from and to."
	ReasonNoUsableRange = "This subnet has no usable host addresses."
)

var roleName = regexp.MustCompile(`^[a-z0-9][a-z0-9 _-]{0,23}$`)

// Subnet is one static IPv4 network on a router, with its DHCP pool when it has one.
type Subnet struct {
	DeviceID  string
	CIDR      string
	Router    string
	PoolStart string
	PoolEnd   string
}

// Address is one address the view already uses. NoteOnly marks an address that exists only as
// a label or note, so it does not stop the free-address search.
type Address struct {
	IP       string
	NoteOnly bool
}

// Role is a named address range on one router. Lo and Hi are the numeric bounds.
type Role struct {
	Name       string
	Start, End string
	Lo, Hi     uint32
}

// Client is a live client of one router that carries a role tag.
type Client struct {
	MAC, IP, Role string
}

// Proposal is one suggested reservation. Moves is true when it differs from the current
// address; applying it needs the reservation workflow's client-impact opt-in.
type Proposal struct {
	DeviceID  string
	Role      string
	CurrentIP string
	IP        string
	MACHint   string
	Moves     bool
	Reason    string
}

func ip4Uint(ip net.IP) (uint32, bool) {
	v4 := ip.To4()
	if v4 == nil {
		return 0, false
	}
	return binary.BigEndian.Uint32(v4), true
}

func uintIP(v uint32) net.IP {
	ip := make(net.IP, 4)
	binary.BigEndian.PutUint32(ip, v)
	return ip
}

// MaskMAC hides the device part of a MAC address.
func MaskMAC(mac string) string {
	if len(mac) < 8 {
		return mac
	}
	return mac[:8] + ": : :"
}

type parsedSubnet struct {
	network        *net.IPNet
	poolLo, poolHi uint32
	hasPool        bool
}

func parse(s Subnet) (parsedSubnet, bool) {
	_, network, err := net.ParseCIDR(s.CIDR)
	if err != nil {
		return parsedSubnet{}, false
	}
	p := parsedSubnet{network: network}
	if a, ok := ip4Uint(net.ParseIP(s.PoolStart)); ok {
		if b, ok := ip4Uint(net.ParseIP(s.PoolEnd)); ok {
			p.poolLo, p.poolHi, p.hasPool = a, b, true
		}
	}
	return p, true
}

// ValidateRole checks a role name and range against the router's subnets. It returns the
// numeric bounds or a message safe to show. The range must lie in one static subnet of the
// router, on usable host addresses, and must not touch that subnet's DHCP pool: an address in
// the pool may be leased to any client at any time.
func ValidateRole(name, start, end string, subnets []Subnet) (lo, hi uint32, msg string) {
	if !roleName.MatchString(name) {
		return 0, 0, "role name: 1 to 24 lower-case letters, digits, spaces, dashes or underscores"
	}
	a, ok1 := parseIPv4(start)
	b, ok2 := parseIPv4(end)
	if !ok1 || !ok2 {
		return 0, 0, "start and end must be IPv4 addresses"
	}
	lo, _ = ip4Uint(a)
	hi, _ = ip4Uint(b)
	if lo > hi {
		return 0, 0, "start must not be after end"
	}
	for _, s := range subnets {
		p, ok := parse(s)
		if !ok || !p.network.Contains(a) {
			continue
		}
		if !p.network.Contains(b) {
			return 0, 0, "start and end must be in the same subnet"
		}
		netw, _ := ip4Uint(p.network.IP)
		ones, _ := p.network.Mask.Size()
		bcast := netw | ^uint32(0)>>uint(ones)
		if lo <= netw || hi >= bcast {
			return 0, 0, "the range must use host addresses, not the network or broadcast address"
		}
		if p.hasPool && lo <= p.poolHi && hi >= p.poolLo {
			return 0, 0, "the range must not overlap the DHCP pool (" + s.PoolStart + " to " + s.PoolEnd + ")"
		}
		if r, ok := ip4Uint(net.ParseIP(s.Router)); ok && r >= lo && r <= hi {
			return 0, 0, "the range must not contain the router address"
		}
		return lo, hi, ""
	}
	return 0, 0, "the range is not in a subnet of this router"
}

// parseIPv4 is strict about dotted-quad input, so "1.2.3" or a name is rejected.
func parseIPv4(raw string) (net.IP, bool) {
	ip := net.ParseIP(raw)
	if ip == nil {
		return nil, false
	}
	v4 := ip.To4()
	if v4 == nil || v4.String() != raw {
		return nil, false
	}
	return v4, true
}

// RangesOverlap reports the name of an existing role (other than skip) whose range intersects
// [lo, hi].
func RangesOverlap(roles []Role, skip string, lo, hi uint32) string {
	for _, r := range roles {
		if r.Name != skip && lo <= r.Hi && hi >= r.Lo {
			return r.Name
		}
	}
	return ""
}

// FreeAddress returns the lowest address in the subnet (optionally limited to from..to) that
// nothing in the view uses. Used means: the network and broadcast address, any router
// address, any address of the list, and anything inside a DHCP pool of this subnet. The
// search deliberately skips the DHCP pool: an address there may be leased to any client at
// any time, so it is not a safe suggestion for a fixed address. It scans at most
// FreeScanLimit addresses. The result is a hint only and nothing is reserved or written.
func FreeAddress(subnets []Subnet, addresses []Address, cidr, from, to string) (ip, reason, errMsg string) {
	var matching []parsedSubnet
	for _, s := range subnets {
		if s.CIDR != cidr {
			continue
		}
		if p, ok := parse(s); ok {
			matching = append(matching, p)
		}
	}
	if len(matching) == 0 {
		return "", "", "unknown subnet"
	}
	n := matching[0].network
	netw, _ := ip4Uint(n.IP)
	ones, _ := n.Mask.Size()
	bcast := netw | ^uint32(0)>>uint(ones)
	lo, hi := netw+1, bcast-1
	bound := func(raw string, dst *uint32) bool {
		if raw == "" {
			return true
		}
		p := net.ParseIP(raw)
		x, ok := ip4Uint(p)
		if !ok || !n.Contains(p) {
			return false
		}
		*dst = x
		return true
	}
	if !bound(from, &lo) || !bound(to, &hi) {
		return "", "", "from and to must be IPv4 addresses inside the subnet"
	}
	if lo > hi {
		return "", "", "from must not be after to"
	}
	if ones > 30 {
		return "", ReasonNoUsableRange, ""
	}
	if lo <= netw {
		lo = netw + 1
	}
	if hi >= bcast {
		hi = bcast - 1
	}
	used := map[uint32]bool{}
	for _, s := range subnets {
		if s.CIDR != cidr {
			continue
		}
		if r, ok := ip4Uint(net.ParseIP(s.Router)); ok {
			used[r] = true
		}
	}
	for _, a := range addresses {
		if a.NoteOnly {
			continue
		}
		if x, ok := ip4Uint(net.ParseIP(a.IP)); ok {
			used[x] = true
		}
	}
	steps := 0
	for x := uint64(lo); x <= uint64(hi); steps++ {
		if steps >= FreeScanLimit {
			return "", ReasonScanLimit, ""
		}
		cur := uint32(x)
		skipped := false
		for _, s := range matching {
			if s.hasPool && cur >= s.poolLo && cur <= s.poolHi {
				x, skipped = uint64(s.poolHi)+1, true
				break
			}
		}
		if skipped {
			continue
		}
		if !used[cur] {
			return uintIP(cur).String(), "", ""
		}
		x++
	}
	return "", ReasonFull, ""
}

// Proposals proposes a reservation address for each tagged client that has none. A client
// already inside its role's range is proposed at its current address, which moves nothing.
// Otherwise the first free address in the range is used (the same search as the free-address
// hint); two clients never get the same proposal.
func Proposals(subnets []Subnet, addresses []Address, deviceID string, roles []Role, clients []Client, reserved map[string]bool) []Proposal {
	byName := map[string]Role{}
	for _, r := range roles {
		byName[r.Name] = r
	}
	sorted := append([]Client(nil), clients...)
	inRange := func(c Client) bool {
		r, ok := byName[c.Role]
		cur, okIP := ip4Uint(net.ParseIP(c.IP))
		return ok && okIP && cur >= r.Lo && cur <= r.Hi
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		if a, b := inRange(sorted[i]), inRange(sorted[j]); a != b {
			return a
		}
		return ipSortKey(sorted[i].IP) < ipSortKey(sorted[j].IP)
	})
	work := append([]Address(nil), addresses...)
	out := []Proposal{}
	for _, c := range sorted {
		role, ok := byName[c.Role]
		if !ok || reserved[c.MAC] {
			continue
		}
		p := Proposal{DeviceID: deviceID, Role: c.Role, CurrentIP: c.IP, MACHint: MaskMAC(c.MAC)}
		if cur, ok := ip4Uint(net.ParseIP(c.IP)); ok && cur >= role.Lo && cur <= role.Hi {
			p.IP = c.IP
			work = append(work, Address{IP: c.IP})
			out = append(out, p)
			continue
		}
		cidr := ""
		for _, s := range subnets {
			if s.DeviceID != deviceID {
				continue
			}
			parsed, ok := parse(s)
			if !ok || !parsed.network.Contains(uintIP(role.Lo)) {
				continue
			}
			cidr = s.CIDR
			break
		}
		ip, _, errMsg := FreeAddress(subnets, work, cidr, role.Start, role.End)
		switch {
		case errMsg != "":
			p.Reason = "the role range no longer matches a subnet of this router"
		case ip == "":
			p.Reason = "no free address is left in the " + role.Name + " range"
		default:
			p.IP, p.Moves = ip, true
			work = append(work, Address{IP: ip})
		}
		out = append(out, p)
	}
	return out
}

func ipSortKey(ip string) uint32 {
	n, _ := ip4Uint(net.ParseIP(ip))
	return n
}

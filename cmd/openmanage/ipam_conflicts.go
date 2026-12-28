package main

import (
	"net"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/NishantJh/OpenManage/cmd/openmanage/addressplan"
)

// Conflict detection and the free-address hint (plan.md Section 11, phases I2 and I2b).
// Everything is derived from the merged view; nothing contacts a device or writes anything.
// Messages are fixed text that name only row IPs, never a hostname or a MAC, so they are safe
// for every role. Masked MAC hints are carried in a separate field.

const (
	conflictIPMultipleMACs    = "ip_multiple_macs"
	conflictMACMultipleRes    = "mac_multiple_reservations"
	conflictUnrecordedClient  = "unrecorded_live_client"
	conflictDuplicateHostname = "duplicate_hostname"
	conflictOutsideSubnets    = "outside_subnets"
	conflictFixedIPInPool     = "fixed_ip_in_pool"
	conflictOneDeviceTwoLinks = "one_device_two_links"

	severityProblem = "problem"
	severityWarning = "warning"
	severityNote    = "note"

	ipamFreeScanLimit        = addressplan.FreeScanLimit
	ipamConflictListedIPsMax = 6

	ipamFreeReasonFull          = addressplan.ReasonFull
	ipamFreeReasonScanLimit     = addressplan.ReasonScanLimit
	ipamFreeReasonNoUsableRange = addressplan.ReasonNoUsableRange
)

type ipamConflict struct {
	Kind     string   `json:"kind"`
	IP       string   `json:"ip,omitempty"`
	Subnet   string   `json:"subnet,omitempty"`
	Severity string   `json:"severity"`
	Message  string   `json:"message"`
	MACHints []string `json:"mac_hints,omitempty"`
	// MACs are the full addresses behind MACHints, in the same order. Administrators only
	// (ipamForRole drops them for every other role).
	MACs []string `json:"macs,omitempty"`
	// IPs lists every address of a duplicate-hostname or duplicate-MAC conflict, for the
	// guided fix and the queue item id.
	IPs []string `json:"ips,omitempty"`

	// Holders say which devices sit behind the address and where they connect (ipam_holders.go).
	// Visible to roles that see names.
	Holders []ipamHolder `json:"holders,omitempty"`

	// Fix is the guided fix (ipam_fix.go). Administrators only.
	Fix *ipamFix `json:"fix,omitempty"`

	num uint32
	mac string // the full MAC of a mac_multiple_reservations conflict; never serialised
}

func maskedSorted(macs map[string]bool) []string {
	list := make([]string, 0, len(macs))
	for m := range macs {
		list = append(list, m)
	}
	sort.Strings(list)
	out := make([]string, len(list))
	for i, m := range list {
		out[i] = maskMAC(m)
	}
	return out
}

func joinIPs(ips []string) string {
	if len(ips) > ipamConflictListedIPsMax {
		return strings.Join(ips[:ipamConflictListedIPsMax], ", ") + " and others"
	}
	return strings.Join(ips, ", ")
}

// rowMACConflict reports whether more than one device plausibly owns the address. A
// reservation listing several MACs (wired and Wi-Fi of one machine) is one owner, also when
// both are live at once. Without a reservation, two live MACs are two claimants.
func rowMACConflict(r *ipamRow) bool {
	union := resUnion(r)
	if len(union) == 0 {
		return len(r.liveMACs) >= 2
	}
	for m := range r.liveMACs {
		if !union[m] {
			return true
		}
	}
	return resDisjoint(r)
}

// rowName is the name the DHCP host knows the address's owner by.
func rowName(r *ipamRow) string {
	if r.resName != "" {
		return r.resName
	}
	return r.leaseName
}

// secondLinks returns the other addresses of one machine whose second interface also answers
// for this address, or nil when the address really has two claimants. A Linux host on cable and
// Wi-Fi in one subnet answers ARP for either address from either interface (ARP flux). Every
// MAC that does not own the address must own another one under the same name.
func secondLinks(r *ipamRow, rows []*ipamRow) []string {
	name := rowName(r)
	owners := resUnion(r)
	for m := range r.leaseMACs {
		owners[m] = true
	}
	if name == "" || len(owners) == 0 || resDisjoint(r) {
		return nil
	}
	var others []string
	for m := range r.liveMACs {
		if owners[m] {
			continue
		}
		found := ""
		for _, o := range rows {
			if o != r && strings.EqualFold(rowName(o), name) && (o.leaseMACs[m] || resUnion(o)[m]) {
				found = o.IP
				break
			}
		}
		if found == "" {
			return nil
		}
		others = append(others, found)
	}
	sort.Strings(others)
	return others
}

// oneBoard reports whether the addresses sharing a name belong to neighbouring factory MACs.
// Cable and Wi-Fi ports of one board (a Raspberry Pi, for example) are numbered that way, so
// one name on both is one machine.
func oneBoard(g []*ipamRow) bool {
	var macs []uint64
	for _, r := range g {
		owners := resUnion(r)
		for m := range r.leaseMACs {
			owners[m] = true
		}
		if len(owners) == 0 {
			return false
		}
		for m := range owners {
			hw, err := net.ParseMAC(m)
			if err != nil || len(hw) != 6 || isPrivateMAC(m) {
				return false
			}
			var n uint64
			for _, b := range hw {
				n = n<<8 | uint64(b)
			}
			macs = append(macs, n)
		}
	}
	slices.Sort(macs)
	for i := 1; i < len(macs); i++ {
		if macs[i]-macs[i-1] != 1 { // 0: one port on two addresses keeps its own card
			return false
		}
	}
	return true
}

// dropMovedStaleClaims removes old neighbour entries of devices that now live elsewhere. Linux
// does not clean up STALE entries on a small network, so an access point can remember a
// device's former address for good. An entry counts as old history only when the address has
// no lease or reservation for that MAC, no device confirms it, and the MAC is known at another
// address. A stale private (randomised) MAC on an address reserved for another device is old
// history too: phones change that address. Any other stale MAC seen nowhere else stays: it
// may have its address set by hand.
func dropMovedStaleClaims(rows map[uint32]*ipamRow, observations []ipamObsInput) {
	confirmed := map[string]map[string]bool{} // ip -> MACs with a current neighbour entry
	stale := map[string]map[string]bool{}     // ip -> MACs with an old neighbour entry
	for _, o := range observations {
		for _, n := range o.Obs.Neigh {
			set := confirmed
			if n.Stale {
				set = stale
			}
			if set[n.IP] == nil {
				set[n.IP] = map[string]bool{}
			}
			set[n.IP][n.MAC] = true
		}
	}
	home := map[string]map[*ipamRow]bool{} // MAC -> addresses it currently holds
	for _, r := range rows {
		held := resUnion(r)
		for m := range r.leaseMACs {
			held[m] = true
		}
		for m := range confirmed[r.IP] {
			held[m] = true
		}
		for m := range held {
			if home[m] == nil {
				home[m] = map[*ipamRow]bool{}
			}
			home[m][r] = true
		}
	}
	for ip, r := range rows {
		reserved, had := resUnion(r), len(r.liveMACs) > 0
		for m := range r.liveMACs {
			if r.leaseMACs[m] || reserved[m] || confirmed[r.IP][m] {
				continue
			}
			moved := len(home[m]) > 0 && !home[m][r]
			rotated := len(reserved) > 0 && isPrivateMAC(m) && stale[r.IP][m]
			if moved || rotated {
				delete(r.liveMACs, m)
				delete(r.macs, m)
			}
		}
		// Nothing but old entries: the address is not in use, so it is not listed as seen.
		if had && len(r.liveMACs) == 0 {
			delete(r.sources, ipamSourceNeighbour)
			if len(r.sources) == 0 {
				delete(rows, ip)
			}
		}
	}
}

func ipSortKey(ip string) uint32 {
	n, _ := ip4Uint(net.ParseIP(ip))
	return n
}

// allExplained reports whether one two-links finding already covers every address of a name.
func allExplained(g []*ipamRow, explained map[string]bool) bool {
	for _, r := range g {
		if !explained[r.IP] {
			return false
		}
	}
	return true
}

// detectIPAMConflicts also sets FixedIP on the rows it classifies (phase I2b). rows must be in
// address order.
func detectIPAMConflicts(rows []*ipamRow, subnetOf map[uint32]*ipamSubnet, res []ipamReservation,
	leaseMACs map[string]bool, polledRouters map[string]bool, subnets []ipamSubnet) []ipamConflict {
	out := []ipamConflict{}
	routerAddr := map[uint32]bool{}
	for _, s := range subnets {
		if n, ok := ip4Uint(net.ParseIP(s.Router)); ok {
			routerAddr[n] = true
		}
	}

	// A MAC reserved in more than one host entry.
	byMAC := map[string][]string{}
	for _, rs := range res {
		seen := map[string]bool{}
		for _, m := range rs.MACs {
			if !seen[m] {
				seen[m] = true
				byMAC[m] = append(byMAC[m], rs.IP)
			}
		}
	}
	macs := make([]string, 0, len(byMAC))
	for m, ips := range byMAC {
		if len(ips) >= 2 {
			macs = append(macs, m)
		}
	}
	sort.Strings(macs)
	for _, m := range macs {
		ips := byMAC[m]
		sort.Slice(ips, func(i, j int) bool { return ipSortKey(ips[i]) < ipSortKey(ips[j]) })
		out = append(out, ipamConflict{Kind: conflictMACMultipleRes, IP: ips[0], Severity: severityProblem,
			Message:  "One device address (MAC) is reserved in more than one DHCP host entry, for: " + joinIPs(ips) + ".",
			MACHints: []string{maskMAC(m)}, MACs: []string{m}, IPs: ips, num: ipSortKey(ips[0]), mac: m})
	}

	names := map[string][]*ipamRow{}
	explained := map[string]bool{} // addresses of one machine with two links
	haveSubnets := len(subnets) > 0
	for _, r := range rows {
		ip := r.IP
		others := []string(nil)
		if rowMACConflict(r) {
			others = secondLinks(r, rows)
		}
		if others != nil {
			explained[ip] = true
			for _, o := range others {
				explained[o] = true
			}
			out = append(out, ipamConflict{Kind: conflictOneDeviceTwoLinks, IP: ip, Subnet: r.Subnet, Severity: severityWarning,
				Message:  ip + " is answered by both connections of one device, probably cable and Wi-Fi. No second device wants it.",
				MACHints: maskedSorted(r.macs), MACs: sortedMACs(r.macs), IPs: append([]string{ip}, others...), num: r.num})
		} else if rowMACConflict(r) {
			c := ipamConflict{Kind: conflictIPMultipleMACs, IP: ip, Subnet: r.Subnet, Severity: severityProblem,
				Message:  ip + " is claimed by more than one device address (MAC).",
				MACHints: maskedSorted(r.macs), MACs: sortedMACs(r.macs), num: r.num}
			if len(r.res) > 0 && !resDisjoint(r) {
				// Already reserved: the router gives the address to the reserved device only, so
				// the other device moves when its lease renews. Worth knowing, not a problem.
				c.Severity = severityWarning
				c.Message = ip + " is reserved for one device, but another device is seen using it."
			}
			out = append(out, c)
		}
		if haveSubnets && r.Subnet == "" && !noteOnly(r.Sources) {
			out = append(out, ipamConflict{Kind: conflictOutsideSubnets, IP: ip, Severity: severityNote,
				Message: ip + " is outside every known subnet.", num: r.num})
		}
		// Only a name from a reservation or a lease counts. A name that comes only from the
		// managed-device list is inventory, not DHCP, and an out-of-date address there must not
		// raise a duplicate-name warning.
		if r.Hostname != "" && (r.resName != "" || r.leaseName != "") {
			key := strings.ToLower(r.Hostname)
			names[key] = append(names[key], r)
		}

		// Phase I2b: an address in a neighbour table on a polled DHCP host's subnet, with no
		// lease, no reservation and no inventory entry, from a MAC that holds no lease anywhere.
		sn := subnetOf[r.num]
		candidate := r.sources[ipamSourceNeighbour] && !r.sources[ipamSourceLease] && !r.sources[ipamSourceReservation] &&
			!r.sources[ipamSourceManaged] && !routerAddr[r.num] && sn != nil && polledRouters[sn.DeviceID]
		if !candidate {
			continue
		}
		heldElsewhere := true // every fixed device here already has a reservation at another address
		for m := range r.liveMACs {
			if !leaseMACs[m] {
				r.FixedIP = true
				if len(byMAC[m]) == 0 {
					heldElsewhere = false
				}
			}
		}
		switch {
		case r.FixedIP && r.InPool:
			msg := ip + " probably keeps its own address because it has no lease or reservation. It is inside the DHCP pool, so the router may still lease it to another device."
			if heldElsewhere {
				msg = ip + " is used by a device that has a reservation for another address, so it is probably set by hand on the device. It is inside the DHCP pool, so the router may still lease it to another device. Set the device to use DHCP, or reserve this address for it instead."
			}
			out = append(out, ipamConflict{Kind: conflictFixedIPInPool, IP: ip, Subnet: r.Subnet, Severity: severityNote,
				Message:  msg,
				MACHints: maskedSorted(r.macs), MACs: sortedMACs(r.macs), num: r.num})
		case !r.FixedIP:
			out = append(out, ipamConflict{Kind: conflictUnrecordedClient, IP: ip, Subnet: r.Subnet, Severity: severityNote,
				Message:  ip + " was seen on the network but has no reservation or lease.",
				MACHints: maskedSorted(r.macs), MACs: sortedMACs(r.macs), num: r.num})
		}
	}

	keys := make([]string, 0, len(names))
	for k, g := range names {
		if len(g) >= 2 && !allExplained(g, explained) && !oneBoard(g) {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return names[keys[i]][0].num < names[keys[j]][0].num })
	for _, k := range keys {
		g := names[k]
		ips := make([]string, len(g))
		for i, r := range g {
			ips[i] = r.IP
		}
		out = append(out, ipamConflict{Kind: conflictDuplicateHostname, IP: g[0].IP, Subnet: g[0].Subnet, Severity: severityWarning,
			Message: "The same hostname is shown on more than one address: " + joinIPs(ips) + ".", IPs: ips, num: g[0].num})
	}

	rank := map[string]int{severityProblem: 0, severityWarning: 1, severityNote: 2}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].Severity] != rank[out[j].Severity] {
			return rank[out[i].Severity] < rank[out[j].Severity]
		}
		if out[i].num != out[j].num {
			return out[i].num < out[j].num
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

// ---- free-address hint -------------------------------------------------------------------

// ipamFreeAddress returns the lowest address in the subnet (optionally limited to from..to)
// that nothing in the view uses. Used means: the network and broadcast address, any router
// address, any row of the address list, and anything inside a DHCP pool of this subnet. The
// search deliberately skips the DHCP pool: an address there may be leased to any client at any
// time, so it is not a safe suggestion for a fixed address. It scans at most ipamFreeScanLimit
// addresses. The result is a hint only and nothing is reserved or written. A non-empty reason
// explains an empty result; errMsg describes invalid input.
func ipamFreeAddress(v ipamView, cidr, from, to string) (ip, reason, errMsg string) {
	return addressplan.FreeAddress(planPackageSubnets(v.Subnets), planPackageAddresses(v.Addresses), cidr, from, to)
}

// ipamFreeAddress serves GET /api/ipam/free?subnet=<cidr>&from=<ip>&to=<ip>. Read-only. The
// suggestion skips the DHCP pool (see ipamFreeAddress) and is never applied anywhere.
func (a *app) ipamFreeAddressHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "ipam_free_address_handler") {
		return
	}
	v, ok := a.loadIPAMView(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	ip, reason, errMsg := ipamFreeAddress(v, strings.TrimSpace(q.Get("subnet")), strings.TrimSpace(q.Get("from")), strings.TrimSpace(q.Get("to")))
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	if ip == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ip": nil, "reason": reason})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ip": ip})
}

package main

import (
	"net"
	"net/http"
	"sort"
	"strings"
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

	severityProblem = "problem"
	severityWarning = "warning"
	severityNote    = "note"

	ipamFreeScanLimit        = 65536
	ipamConflictListedIPsMax = 6

	ipamFreeReasonFull          = "No free address was found outside the DHCP pool in this range."
	ipamFreeReasonScanLimit     = "The range is too large to scan; narrow it with from and to."
	ipamFreeReasonNoUsableRange = "This subnet has no usable host addresses."
)

type ipamConflict struct {
	Kind     string   `json:"kind"`
	IP       string   `json:"ip,omitempty"`
	Subnet   string   `json:"subnet,omitempty"`
	Severity string   `json:"severity"`
	Message  string   `json:"message"`
	MACHints []string `json:"mac_hints,omitempty"`
	// IPs lists every address of a duplicate-hostname conflict, for the guided fix.
	IPs []string `json:"ips,omitempty"`

	num uint32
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
// reservation listing several MACs (wired and Wi-Fi of one machine) is one owner.
func rowMACConflict(r *ipamRow) bool {
	if len(r.liveMACs) >= 2 {
		return true
	}
	union := map[string]bool{}
	for _, g := range r.resMACs {
		for _, m := range g {
			union[m] = true
		}
	}
	if len(union) > 0 {
		for m := range r.liveMACs {
			if !union[m] {
				return true
			}
		}
	}
	for i := range r.resMACs {
		for j := i + 1; j < len(r.resMACs); j++ {
			if len(r.resMACs[i]) == 0 || len(r.resMACs[j]) == 0 {
				continue
			}
			shared := false
			for _, a := range r.resMACs[i] {
				for _, b := range r.resMACs[j] {
					shared = shared || a == b
				}
			}
			if !shared {
				return true
			}
		}
	}
	return false
}

func ipSortKey(ip string) uint32 {
	n, _ := ip4Uint(net.ParseIP(ip))
	return n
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
			MACHints: []string{maskMAC(m)}, num: ipSortKey(ips[0])})
	}

	names := map[string][]*ipamRow{}
	haveSubnets := len(subnets) > 0
	for _, r := range rows {
		ip := r.IP
		if rowMACConflict(r) {
			out = append(out, ipamConflict{Kind: conflictIPMultipleMACs, IP: ip, Subnet: r.Subnet, Severity: severityProblem,
				Message:  ip + " is claimed by more than one device address (MAC).",
				MACHints: maskedSorted(r.macs), num: r.num})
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
		for m := range r.liveMACs {
			if !leaseMACs[m] {
				r.FixedIP = true
			}
		}
		switch {
		case r.FixedIP && r.InPool:
			out = append(out, ipamConflict{Kind: conflictFixedIPInPool, IP: ip, Subnet: r.Subnet, Severity: severityNote,
				Message:  ip + " looks like a fixed address set on the device itself, inside the DHCP pool; the router may lease it to another device.",
				MACHints: maskedSorted(r.macs), num: r.num})
		case !r.FixedIP:
			out = append(out, ipamConflict{Kind: conflictUnrecordedClient, IP: ip, Subnet: r.Subnet, Severity: severityNote,
				Message:  ip + " was seen on the network but has no reservation or lease.",
				MACHints: maskedSorted(r.macs), num: r.num})
		}
	}

	keys := make([]string, 0, len(names))
	for k, g := range names {
		if len(g) >= 2 {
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
	var matching []ipamSubnet
	for _, s := range v.Subnets {
		if s.CIDR == cidr {
			matching = append(matching, s)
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
		return "", ipamFreeReasonNoUsableRange, ""
	}
	if lo <= netw {
		lo = netw + 1
	}
	if hi >= bcast {
		hi = bcast - 1
	}
	used := map[uint32]bool{}
	for _, s := range matching {
		if r, ok := ip4Uint(net.ParseIP(s.Router)); ok {
			used[r] = true
		}
	}
	for _, a := range v.Addresses {
		if noteOnly(a.Sources) {
			continue
		}
		if x, ok := ip4Uint(net.ParseIP(a.IP)); ok {
			used[x] = true
		}
	}
	steps := 0
	for x := uint64(lo); x <= uint64(hi); steps++ {
		if steps >= ipamFreeScanLimit {
			return "", ipamFreeReasonScanLimit, ""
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
	return "", ipamFreeReasonFull, ""
}

// ipamFreeAddress serves GET /api/ipam/free?subnet=<cidr>&from=<ip>&to=<ip>. Read-only. The
// suggestion skips the DHCP pool (see ipamFreeAddress) and is never applied anywhere.
func (a *app) ipamFreeAddressHandler(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin", "operator", "readonly") {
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

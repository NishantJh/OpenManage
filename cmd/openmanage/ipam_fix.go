package main

import (
	"sort"
	"strconv"
)

// Guided fixes for address conflicts (plan.md Section 11). For each conflict the planner names
// a likely cause and lists reservation requests that would settle it. It is pure: it reads
// the merged view only and writes nothing. Every option is an ordinary reservation preview
// request, so the Section 3 workflow (preview, client-impact tickbox, apply, rollback) still
// runs. The planner offers an option only when that preview can succeed as things stand, and
// it knows about existing reservations, so a fix never asks for something already in place.
// Wording lives in the web client, keyed by Cause and Action. Administrators only.

const (
	fixPrivateOnly     = "private_only"      // only random private MACs: old leases, nothing to do
	fixPrivateVsStable = "private_vs_stable" // one real MAC plus private ones
	fixTwoLinks        = "two_links"         // one machine answering on both its connections
	fixSameMaker       = "same_maker"        // same vendor prefix: likely one machine, cable and Wi-Fi
	fixDifferent       = "different_devices" // several real devices
	fixMoving          = "moving"            // a claimant is reserved elsewhere and leaves on renew
	fixReservedOther   = "reserved_other"    // reserved, but another device is seen there
	fixTwoEntries      = "two_entries"       // two host entries for one address
	fixMACTwoEntries   = "mac_two_entries"   // one MAC in two host entries
	fixNameMoving      = "name_moving"       // the device has not moved to its reserved address yet
	fixNameOtherMAC    = "name_other_mac"    // the reserved name shows up with a new MAC
	fixNameTwoLeases   = "name_two_leases"   // the same name on leases only
	fixNameGeneric     = "name_generic"

	fixActionReserve = "reserve" // reserve the address for the chosen device
	fixActionGive    = "give"    // hand a reserved address to the device using it now
	fixActionMerge   = "merge"   // add the device's new MAC to its reservation
	fixActionRename  = "rename"  // give one address its own name (the user types it)
	fixActionRemove  = "remove"  // remove the other host entry
)

// ipamFixOption is one choice on the card. The request fields map one to one onto
// dhcpReservationRequest; the rest only describe the choice.
type ipamFixOption struct {
	Key            string   `json:"key"`
	Action         string   `json:"action"`
	DeviceID       string   `json:"device_id"`
	Op             string   `json:"op"`
	Section        string   `json:"section,omitempty"`
	TargetIP       string   `json:"target_ip,omitempty"`
	TargetMAC      string   `json:"target_mac,omitempty"`
	TargetName     string   `json:"target_name,omitempty"`
	IP             string   `json:"ip,omitempty"`
	Name           string   `json:"name,omitempty"`
	FromIP         string   `json:"from_ip,omitempty"`
	FromIPPrefixes []string `json:"from_ip_prefixes,omitempty"`
	AddMACs        bool     `json:"add_macs,omitempty"`
	MACHints       []string `json:"mac_hints,omitempty"`
	OtherIP        string   `json:"other_ip,omitempty"` // the address the choice gives up or moves from
	Live           bool     `json:"live,omitempty"`     // the device is seen at IP right now
	Lease          bool     `json:"lease,omitempty"`    // ... and holds the DHCP lease for it
}

// ipamFix is the guided fix of one conflict. Recommended is an option key; empty means the
// recommended choice is to leave things alone.
type ipamFix struct {
	Cause       string          `json:"cause"`
	Options     []ipamFixOption `json:"options"`
	Recommended string          `json:"recommended"`
}

// isPrivateMAC reports a locally administered ("random private") MAC: the second hex digit
// of the first byte is 2, 6, a or e.
func isPrivateMAC(mac string) bool {
	if len(mac) < 2 {
		return false
	}
	switch mac[1] {
	case '2', '6', 'a', 'e':
		return true
	}
	return false
}

func sortedMACs(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for m := range set {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// resUnion is every MAC a row's reservations list.
func resUnion(r *ipamRow) map[string]bool {
	union := map[string]bool{}
	for _, e := range r.res {
		for _, m := range e.MACs {
			union[m] = true
		}
	}
	return union
}

// resDisjoint reports two reservations for one address that share no MAC: two owners.
func resDisjoint(r *ipamRow) bool {
	for i := range r.res {
		for j := i + 1; j < len(r.res); j++ {
			if len(r.res[i].MACs) == 0 || len(r.res[j].MACs) == 0 {
				continue
			}
			shared := false
			for _, a := range r.res[i].MACs {
				for _, b := range r.res[j].MACs {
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

type fixPlanner struct {
	rows       map[string]*ipamRow
	subnetOf   map[uint32]*ipamSubnet
	routerAddr map[string]bool
	reservedAt map[string][]ipamReservation // MAC -> host entries listing it
	perIP      map[string]int               // device|ip -> host entries for that address
}

func planIPAMFixes(conflicts []ipamConflict, rows []*ipamRow, subnetOf map[uint32]*ipamSubnet, res []ipamReservation) {
	p := fixPlanner{rows: map[string]*ipamRow{}, subnetOf: subnetOf, routerAddr: map[string]bool{},
		reservedAt: map[string][]ipamReservation{}, perIP: map[string]int{}}
	for _, r := range rows {
		p.rows[r.IP] = r
	}
	for _, s := range subnetOf {
		p.routerAddr[s.Router] = true
	}
	for _, e := range res {
		p.perIP[e.dev+"|"+e.IP]++
		seen := map[string]bool{}
		for _, m := range e.MACs {
			if !seen[m] {
				seen[m] = true
				p.reservedAt[m] = append(p.reservedAt[m], e)
			}
		}
	}
	for i := range conflicts {
		c := &conflicts[i]
		switch c.Kind {
		case conflictIPMultipleMACs:
			if r := p.rows[c.IP]; r != nil {
				c.Fix = p.multipleMACs(r)
			}
		case conflictOneDeviceTwoLinks:
			c.Fix = &ipamFix{Cause: fixTwoLinks, Options: []ipamFixOption{}}
		case conflictMACMultipleRes:
			c.Fix = p.macTwoEntries(c.mac)
		case conflictDuplicateHostname:
			c.Fix = p.duplicateName(c.IPs)
		}
	}
}

// target names an existing host entry for an edit or remove: by section when the snapshot
// knows its real id, else by address when that is the only entry for it on the router.
func (p fixPlanner) target(dev, section, ip string) (sec, targetIP string, ok bool) {
	if uciSectionIDPattern.MatchString(section) {
		return section, "", true
	}
	if p.perIP[dev+"|"+ip] == 1 {
		return "", ip, true
	}
	return "", "", false
}

// editable reports whether an edit of the entry can pass the duplicate checks: none of its
// MACs is also listed by another entry (that is its own conflict, fixed first).
func (p fixPlanner) editable(macs []string) bool {
	for _, m := range macs {
		if len(p.reservedAt[m]) > 1 {
			return false
		}
	}
	return true
}

// addRouter is the DHCP host a new reservation for the row belongs on, or "" when the
// address cannot be reserved (outside every subnet, or a router's own address).
func (p fixPlanner) addRouter(r *ipamRow) string {
	s := p.subnetOf[r.num]
	if s == nil || p.routerAddr[r.IP] {
		return ""
	}
	return s.DeviceID
}

func validLeaseName(name string) string {
	if leaseNamePattern.MatchString(name) {
		return name
	}
	return ""
}

func (p fixPlanner) multipleMACs(r *ipamRow) *ipamFix {
	live := sortedMACs(r.liveMACs)
	if resDisjoint(r) {
		f := &ipamFix{Cause: fixTwoEntries, Options: []ipamFixOption{}}
		if len(r.res) != 2 {
			return f
		}
		for i, keep := range r.res {
			drop := r.res[1-i]
			o := ipamFixOption{Key: "keep" + strconv.Itoa(i), Action: fixActionRemove, DeviceID: drop.Dev, Op: reservationOpRemove,
				IP: r.IP, MACHints: maskedHints(keep.MACs)}
			switch {
			case uciSectionIDPattern.MatchString(drop.Section):
				o.Section = drop.Section
			case len(drop.MACs) == 1:
				// A hand-made entry in the export has no usable section id; its MAC (and name,
				// when two entries share a MAC) tells the live host list which one to remove.
				o.TargetIP, o.TargetMAC, o.TargetName = r.IP, drop.MACs[0], drop.Name
			default:
				continue // two entries for one address can only be told apart by section or MAC
			}
			for _, m := range keep.MACs {
				o.Live = o.Live || r.liveMACs[m]
				o.Lease = o.Lease || r.leaseMACs[m]
			}
			if o.Live && f.Recommended == "" {
				f.Recommended = o.Key
			}
			f.Options = append(f.Options, o)
		}
		return f
	}
	if union := resUnion(r); len(union) > 0 {
		// Reserved already. dnsmasq gives the address to the reserved device only, so the other
		// one moves when its lease renews. The only real choice is to hand the address over.
		f := &ipamFix{Cause: fixReservedOther, Options: []ipamFixOption{}}
		var intruders, prefixes []string
		ok := len(r.res) == 1 && !p.routerAddr[r.IP] && p.editable(r.res[0].MACs)
		seenPrefix := map[string]bool{}
		for _, m := range live {
			if union[m] {
				continue
			}
			intruders = append(intruders, m)
			ok = ok && len(p.reservedAt[m]) == 0
			if !seenPrefix[m[:8]] {
				seenPrefix[m[:8]] = true
				prefixes = append(prefixes, m[:8])
			}
		}
		for _, m := range live {
			ok = ok && !(union[m] && seenPrefix[m[:8]]) // the prefix would also pick the reserved MAC
		}
		if !ok || len(intruders) == 0 || len(intruders) > dhcpMaxMACs {
			return f
		}
		e := r.res[0]
		sec, tip, found := p.target(e.Dev, e.Section, r.IP)
		if !found {
			return f
		}
		o := ipamFixOption{Key: "give", Action: fixActionGive, DeviceID: e.Dev, Op: reservationOpEdit, Section: sec, TargetIP: tip,
			IP: r.IP, Name: e.Name, FromIP: r.IP, FromIPPrefixes: prefixes, MACHints: maskedHints(intruders), Live: true}
		for _, m := range intruders {
			o.Lease = o.Lease || r.leaseMACs[m]
		}
		f.Options = append(f.Options, o)
		return f
	}

	// No reservation yet. A claimant reserved at another address leaves by itself on renew.
	var staying []string
	prefixCount := map[string]int{}
	for _, m := range live {
		prefixCount[m[:8]]++
		if len(p.reservedAt[m]) == 0 {
			staying = append(staying, m)
		}
	}
	if len(staying) <= 1 {
		return &ipamFix{Cause: fixMoving, Options: []ipamFixOption{}}
	}
	var stable []string
	for _, m := range staying {
		if !isPrivateMAC(m) {
			stable = append(stable, m)
		}
	}
	f := &ipamFix{Options: []ipamFixOption{}}
	dev := p.addRouter(r)
	option := func(key string, macs []string, prefix string) {
		if dev == "" {
			return
		}
		o := ipamFixOption{Key: key, Action: fixActionReserve, DeviceID: dev, Op: reservationOpAdd, IP: r.IP, FromIP: r.IP,
			FromIPPrefixes: []string{prefix}, MACHints: maskedHints(macs), Live: true}
		for _, m := range macs {
			o.Lease = o.Lease || r.leaseMACs[m]
		}
		if o.Lease {
			o.Name = validLeaseName(r.leaseName)
		}
		f.Options = append(f.Options, o)
	}
	switch {
	case len(stable) == 0:
		f.Cause = fixPrivateOnly
	case len(stable) == 1 && len(staying) > 1:
		f.Cause = fixPrivateVsStable
		if prefixCount[stable[0][:8]] == 1 {
			option("m0", stable[:1], stable[0][:8])
		}
	case len(prefixCount) == 1 && len(staying) == len(live) && len(live) <= dhcpMaxMACs:
		f.Cause = fixSameMaker
		option("both", live, live[0][:8])
	default:
		f.Cause = fixDifferent
		for i, m := range staying {
			if prefixCount[m[:8]] == 1 { // a shared prefix cannot single out one device
				option("m"+strconv.Itoa(i), []string{m}, m[:8])
			}
		}
	}
	for _, o := range f.Options { // the lease holder when there is one, else the first choice
		if f.Recommended == "" {
			f.Recommended = o.Key
		}
		if o.Lease {
			f.Recommended = o.Key
			break
		}
	}
	return f
}

// macTwoEntries offers to remove one of two host entries that list the same MAC. Only an
// entry holding nothing but that MAC is offered for removal, so no other device loses its
// reservation.
func (p fixPlanner) macTwoEntries(mac string) *ipamFix {
	f := &ipamFix{Cause: fixMACTwoEntries, Options: []ipamFixOption{}}
	entries := p.reservedAt[mac]
	if len(entries) != 2 {
		return f
	}
	// Two identical entries (same address, name and MAC) are one choice: removing either
	// leaves the other, so a single "remove the duplicate" option is offered.
	identical := entries[0].IP == entries[1].IP && entries[0].Name == entries[1].Name && sameStrings(entries[0].MACs, entries[1].MACs)
	for i, keep := range entries {
		if identical && i == 1 {
			break
		}
		drop := entries[1-i]
		if len(drop.MACs) != 1 {
			continue // never remove an entry that also holds another device's MAC
		}
		sec, tip, ok := p.target(drop.dev, drop.Section, drop.IP)
		o := ipamFixOption{Key: "keep" + strconv.Itoa(i), Action: fixActionRemove, DeviceID: drop.dev, Op: reservationOpRemove,
			Section: sec, TargetIP: tip, IP: keep.IP, OtherIP: drop.IP, MACHints: []string{maskMAC(mac)}}
		if !ok {
			o.TargetIP, o.TargetMAC, o.TargetName = drop.IP, mac, drop.Name
		}
		if r := p.rows[keep.IP]; r != nil {
			o.Live, o.Lease = r.liveMACs[mac], r.leaseMACs[mac]
		}
		if o.Live && f.Recommended == "" {
			f.Recommended = o.Key
		}
		f.Options = append(f.Options, o)
	}
	return f
}

func (p fixPlanner) duplicateName(ips []string) *ipamFix {
	var g []*ipamRow
	for _, ip := range ips {
		if r := p.rows[ip]; r != nil {
			g = append(g, r)
		}
	}
	f := &ipamFix{Cause: fixNameTwoLeases, Options: []ipamFixOption{}}
	for _, r := range g {
		if len(r.res) > 0 {
			f.Cause = fixNameGeneric
		}
	}
	if len(g) == 2 {
		for i, a := range g {
			b := g[1-i]
			union := resUnion(a)
			if len(a.res) != 1 || len(b.res) != 0 || len(b.liveMACs) == 0 {
				continue
			}
			inUnion := 0
			for m := range b.liveMACs {
				if union[m] {
					inUnion++
				}
			}
			if inUnion == len(b.liveMACs) {
				// The reserved device itself, still at its old address: it moves on renew.
				return &ipamFix{Cause: fixNameMoving, Options: []ipamFixOption{}}
			}
			bm := sortedMACs(b.liveMACs)
			e := a.res[0]
			sec, tip, ok := p.target(e.Dev, e.Section, a.IP)
			if ok && len(a.liveMACs) == 0 && len(bm) == 1 && inUnion == 0 && len(p.reservedAt[bm[0]]) == 0 &&
				len(e.MACs) > 0 && len(e.MACs) < dhcpMaxMACs && !p.routerAddr[a.IP] && p.editable(e.MACs) {
				f.Cause, f.Recommended = fixNameOtherMAC, "merge"
				f.Options = append(f.Options, ipamFixOption{Key: "merge", Action: fixActionMerge, DeviceID: e.Dev, Op: reservationOpEdit,
					Section: sec, TargetIP: tip, IP: a.IP, Name: e.Name, FromIP: b.IP, AddMACs: true,
					MACHints: maskedHints(bm), OtherIP: b.IP, Live: true, Lease: b.leaseMACs[bm[0]]})
			}
		}
	}
	// Two real devices can share a name: any one address can be given its own.
	for _, r := range g {
		o := ipamFixOption{Key: "rename-" + r.IP, Action: fixActionRename, IP: r.IP, MACHints: maskedHints(sortedMACs(r.macs)),
			Live: len(r.liveMACs) > 0, Lease: len(r.leaseMACs) > 0}
		switch {
		case len(r.res) == 1:
			e := r.res[0]
			sec, tip, ok := p.target(e.Dev, e.Section, r.IP)
			if !ok || p.routerAddr[r.IP] || !p.editable(e.MACs) {
				continue
			}
			o.DeviceID, o.Op, o.Section, o.TargetIP = e.Dev, reservationOpEdit, sec, tip
		case len(r.res) == 0 && len(r.liveMACs) == 1 && len(p.reservedAt[sortedMACs(r.liveMACs)[0]]) == 0 && p.addRouter(r) != "":
			o.DeviceID, o.Op, o.FromIP = p.addRouter(r), reservationOpAdd, r.IP
		default:
			continue
		}
		f.Options = append(f.Options, o)
	}
	return f
}

package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
)

// DHCP pool suggestion (plan.md Section 11, DHCP tidy step 3). For each DHCP pool OpenManage
// proposes one contiguous range that avoids every address something else already holds:
// reservations, fixed addresses, managed devices, the router, address-plan role ranges and
// notes. The range is sized to the live leases plus headroom (never under 16). The
// suggestion is read-only; the person applies it as a pool change through the normal
// reservation workflow (preview, 60 second rollback, read-back), where a live lease that
// would fall outside the new pool needs the client-impact tickbox.

const (
	poolHeadroomMin = 16 // spare addresses added on top of the live leases
	poolMaxPrefix   = 29
	poolMinPrefix   = 16
)

// poolRange is a pool in dnsmasq terms: start offset from the network address, and a count.
type poolRange struct {
	Start string `json:"start"`
	End   string `json:"end"`
	Size  int    `json:"size"`
}

type poolSuggestion struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Interface  string `json:"interface"`
	CIDR       string `json:"cidr"`
	// Status is "suggest" (Suggested is set), "ok" (the current pool already fits) or "none"
	// (Reason says why no pool could be proposed).
	Status    string     `json:"status"`
	Reason    string     `json:"reason,omitempty"`
	Current   poolRange  `json:"current"`
	Suggested *poolRange `json:"suggested,omitempty"`
	StartOff  int        `json:"start_offset,omitempty"`
	Limit     int        `json:"limit,omitempty"`
	Leases    int        `json:"leases"`
	Fixed     int        `json:"fixed"`
	Why       []string   `json:"why"`
	Conflicts []string   `json:"conflicts"`
	// Impact lists live leases that would fall outside the suggested pool.
	Impact []string `json:"impact"`
}

func roundUp10(n int) int { return (n + 9) / 10 * 10 }

// suggestPool is the pure part. addrs are the address rows of this subnet.
func suggestPool(sub ipamSubnet, addrs []ipamAddress, roles []planRole) poolSuggestion {
	out := poolSuggestion{DeviceID: sub.DeviceID, DeviceName: sub.DeviceName, Interface: sub.Interface, CIDR: sub.CIDR,
		Status: "none", Why: []string{}, Conflicts: []string{}, Impact: []string{}}
	if sub.network == nil || !sub.hasPool {
		out.Reason = "This network has no DHCP pool to tidy."
		return out
	}
	ones, _ := sub.network.Mask.Size()
	if ones < poolMinPrefix || ones > poolMaxPrefix {
		out.Reason = "This network size is not supported for pool suggestions."
		return out
	}
	netw, _ := ip4Uint(sub.network.IP)
	first, last := netw+1, (netw|^uint32(0)>>uint(ones))-1
	out.Current = poolRange{Start: uintIP(sub.poolLo).String(), End: uintIP(sub.poolHi).String(), Size: int(sub.poolHi-sub.poolLo) + 1}

	occupied := map[uint32]string{} // address -> short label
	routerNum, hasRouter := ip4Uint(net.ParseIP(sub.Router))
	if hasRouter {
		occupied[routerNum] = "the router"
	}
	var leases []uint32
	for _, a := range addrs {
		v, ok := ip4Uint(net.ParseIP(a.IP))
		if !ok || v < first || v > last {
			continue
		}
		static := false
		for _, s := range a.Sources {
			if s == ipamSourceReservation || s == ipamSourceManaged || s == ipamSourceNote {
				static = true
			}
		}
		if a.FixedIP {
			static = true
		}
		switch {
		case static:
			occupied[v] = a.IP // address only: hostnames are hidden from read-only users
		default:
			for _, s := range a.Sources {
				if s == ipamSourceLease {
					leases = append(leases, v)
					break
				}
			}
		}
	}
	sort.Slice(leases, func(i, j int) bool { return leases[i] < leases[j] })
	out.Leases, out.Fixed = len(leases), len(occupied)
	if hasRouter && occupied[routerNum] == "the router" {
		out.Fixed-- // the router is kept out of the pool too, but it is not a fixed address
	}
	// Role ranges keep their addresses out of the pool but are reported once per range.
	blocked := func(v uint32) bool {
		if _, ok := occupied[v]; ok {
			return true
		}
		for _, r := range roles {
			if v >= r.lo && v <= r.hi {
				return true
			}
		}
		return false
	}

	// What is wrong with the current pool, in plain words.
	var inPool []uint32
	for v := range occupied {
		if v >= sub.poolLo && v <= sub.poolHi {
			inPool = append(inPool, v)
		}
	}
	sort.Slice(inPool, func(i, j int) bool { return inPool[i] < inPool[j] })
	for i, v := range inPool {
		if i == 5 {
			out.Conflicts = append(out.Conflicts, strconv.Itoa(len(inPool)-5)+" more fixed addresses are inside the DHCP pool.")
			break
		}
		if hasRouter && v == routerNum {
			out.Conflicts = append(out.Conflicts, "The router's own address ("+uintIP(v).String()+") is inside the DHCP pool, so it could be handed to another device.")
			continue
		}
		out.Conflicts = append(out.Conflicts, occupied[v]+" is a fixed address inside the DHCP pool, so the router could hand it to another device.")
	}
	rolesInPool := 0
	for _, r := range roles {
		if r.lo <= sub.poolHi && r.hi >= sub.poolLo {
			rolesInPool++
			out.Conflicts = append(out.Conflicts, "The \""+r.Name+"\" range ("+uintIP(r.lo).String()+" to "+uintIP(r.hi).String()+") overlaps the DHCP pool.")
		}
	}
	outside := 0
	for _, v := range leases {
		if v < sub.poolLo || v > sub.poolHi {
			outside++
		}
	}
	if outside > 0 {
		out.Conflicts = append(out.Conflicts, strconv.Itoa(outside)+" device(s) hold addresses from outside the pool.")
	}
	if len(inPool) == 0 && rolesInPool == 0 && outside == 0 && out.Current.Size >= len(leases)+poolHeadroomMin {
		out.Status = "ok"
		return out
	}

	want := roundUp10(len(leases) + max(poolHeadroomMin, len(leases)))
	usable := int(last-first) + 1
	if want > usable {
		out.Reason = "This network has only " + strconv.Itoa(usable) + " usable addresses, too few for a pool of " + strconv.Itoa(want) + "."
		return out
	}
	floorOff := 100
	if usable < 200 {
		floorOff = roundUp10(usable / 3)
	}
	if floorOff < 10 {
		floorOff = 10
	}
	// Scan in uint64: a candidate near the top of the address space must not wrap past the
	// broadcast address, which would make a full subnet look free and loop forever.
	firstN, lastN := uint64(first), uint64(last)
	fits := func(s uint64) bool {
		if s < firstN || s+uint64(want)-1 > lastN {
			return false
		}
		for i := 0; i < want; i++ {
			if blocked(uint32(s + uint64(i))) {
				return false
			}
		}
		return true
	}
	var start uint32
	found := false
	for _, pass := range []struct{ from, step uint64 }{{uint64(netw) + uint64(floorOff), 10}, {uint64(netw) + uint64(floorOff), 1}, {firstN, 1}} {
		for s := pass.from; s+uint64(want)-1 <= lastN && !found; s += pass.step {
			if fits(s) {
				start, found = uint32(s), true
			}
		}
		if found {
			break
		}
	}
	if !found {
		out.Reason = "No free block of " + strconv.Itoa(want) + " addresses was found without touching fixed devices."
		return out
	}
	end := start + uint32(want) - 1
	out.Status = "suggest"
	out.Suggested = &poolRange{Start: uintIP(start).String(), End: uintIP(end).String(), Size: want}
	out.StartOff, out.Limit = int(start-netw), want
	for _, v := range leases {
		if v < start || v > end {
			out.Impact = append(out.Impact, uintIP(v).String())
		}
	}
	out.Why = append(out.Why,
		fmt.Sprintf("%d device(s) have a lease now. The pool has room for %d, so there are spare addresses.", len(leases), want),
		fmt.Sprintf("Addresses below %s stay free for fixed devices.", uintIP(start)),
	)
	return out
}

// GET /api/ipam/pool-suggestions. Read-only, from the saved snapshots and the last client poll.
func (a *app) listPoolSuggestions(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_pool_suggestions") {
		return
	}
	v, ok := a.loadIPAMView(w, r)
	if !ok {
		return
	}
	out, err := a.poolSuggestionsFor(r.Context(), v)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load address plan roles")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"suggestions": out})
}

// poolSuggestionsFor proposes one pool per router network from the store (no device contact).
// Shared by GET /api/ipam/pool-suggestions and the "Check my addresses" queue.
func (a *app) poolSuggestionsFor(ctx context.Context, v ipamView) ([]poolSuggestion, error) {
	out := []poolSuggestion{}
	rolesBy := map[string][]planRole{}
	for _, s := range v.Subnets {
		if !s.hasPool {
			continue
		}
		roles, seen := rolesBy[s.DeviceID]
		if !seen {
			var err error
			if roles, err = loadPlanRoles(ctx, a.db, s.DeviceID); err != nil {
				return nil, err
			}
			rolesBy[s.DeviceID] = roles
		}
		var addrs []ipamAddress
		for _, ad := range v.Addresses {
			if ad.Subnet == s.CIDR {
				addrs = append(addrs, ad)
			}
		}
		out = append(out, suggestPool(s, addrs, roles))
	}
	return out, nil
}

// planPoolSet plans setting a pool to start/limit (offsets from the network address) on the
// live router data. It refuses with a fixed reason when the pool is not in the usual form,
// the range leaves the network, covers the router address or is under autoPoolMinSize.
// Live leases outside the new pool become ClientImpact; fixed addresses inside it a warning.
func planPoolSet(cfg uciConfig, pools []dhcpPoolSection, iface string, start, limit int, obs *ipamObservation) (reservationPlan, string) {
	plan := reservationPlan{Op: reservationOpPool}
	var sub *ipamSubnet
	subs := ipamSubnets(cfg)
	for i := range subs {
		if subs[i].Interface == iface && subs[i].hasPool {
			sub = &subs[i]
			break
		}
	}
	if sub == nil {
		return plan, "that network has no usable DHCP pool on this router"
	}
	sec := poolSectionFor(pools, iface)
	if sec == nil || !poolServes(pools, iface, sec.Section) || sec.Start == 0 {
		return plan, "the router's DHCP pool settings are not in the usual form"
	}
	ones, _ := sub.network.Mask.Size()
	netw, _ := ip4Uint(sub.network.IP)
	first, last := netw+1, (netw|^uint32(0)>>uint(ones))-1
	if ones < poolMinPrefix || ones > poolMaxPrefix || start < 1 || limit < autoPoolMinSize {
		return plan, "the new pool is too small or the network is not supported"
	}
	lo, hi := uint64(netw)+uint64(start), uint64(netw)+uint64(start)+uint64(limit)-1
	if lo < uint64(first) || hi > uint64(last) {
		return plan, "the new pool does not fit inside the network"
	}
	if r, ok := ip4Uint(net.ParseIP(sub.Router)); ok && uint64(r) >= lo && uint64(r) <= hi {
		return plan, "the new pool would include the router's own address"
	}
	for _, res := range ipamReservations(cfg) {
		if ip, ok := ip4Uint(net.ParseIP(res.IP)); ok && uint64(ip) >= lo && uint64(ip) <= hi {
			plan.Warnings = append(plan.Warnings, res.IP+" is reserved inside the new pool. That still works.")
		}
	}
	reserved := map[string]bool{}
	for _, res := range ipamReservations(cfg) {
		for _, m := range res.MACs {
			reserved[m] = true
		}
	}
	if obs == nil {
		plan.ClientImpact = []string{reservationNoLiveDataReason}
	} else {
		for _, l := range obs.Leases {
			ip, ok := ip4Uint(net.ParseIP(l.IP))
			if !ok || !sub.network.Contains(net.ParseIP(l.IP)) || reserved[l.MAC] || (uint64(ip) >= lo && uint64(ip) <= hi) {
				continue
			}
			plan.ClientImpact = append(plan.ClientImpact, l.IP+" has a lease outside the new pool. The device may get a new address when it renews.")
		}
	}
	plan.Section = sec.Section
	plan.Pool = &dhcpPoolChange{Section: sec.Section, Interface: iface, CIDR: sub.CIDR, IP: uintIP(uint32(lo)).String(),
		Old: sec.dhcpPoolValues, New: dhcpPoolValues{Start: start, Limit: limit}}
	if plan.Pool.Old == plan.Pool.New {
		return plan, "the pool already has these values"
	}
	return plan, ""
}

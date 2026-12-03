package main

import (
	"net"
	"sort"
	"time"
)

// Opt-in automatic conflict rule (plan.md Section 11, phase I3b): pure candidate detection
// and the fixed texts. The rule is per DHCP host and off by default. It can only add a
// reservation for the fixed-address device's MAC and IP, or narrow the DHCP pool by one
// address at an edge, and only when no live lease holds the address. Everything that touches
// the database or a device is in ipam_auto_run.go and goes through the I3 workflow.
//
// MACs: a candidate carries the full MAC because the reservation needs it. It is never
// serialised, logged or audited; items and notifications show a masked hint only.

const (
	autoRuleReservation   = "reservation"
	autoRulePoolExclusion = "pool_exclusion"

	// autoObsMaxAge is how old a poll may be and still count. Older data is treated as unknown
	// and the rule does nothing.
	autoObsMaxAge = 15 * time.Minute
	// autoConfirmSightings is the number of separate polls that must show the same fixed
	// address before anything is done, so a transient neighbour entry never triggers a write.
	autoConfirmSightings = 2
	// autoDailyCap is the most automatic changes attempted per router in a rolling day.
	autoDailyCap = 5

	autoStatusConfirming = "confirming"
	autoStatusWaiting    = "waiting"
	autoStatusApplying   = "applying"
	autoStatusApplied    = "applied"
	autoStatusRolledBack = "rolled_back"
	autoStatusFailed     = "failed"
	autoStatusUndoing    = "undoing"
	autoStatusUndone     = "undone"

	autoWaitLease            = "A live DHCP lease holds this address, so nothing was changed. Resolve it by hand."
	autoWaitAmbiguous        = "More than one device is using this address, so nothing was changed. Resolve it by hand."
	autoWaitImpact           = "The change could move a connected device or its effect is unknown, so nothing was changed."
	autoWaitDailyLimit       = "The daily limit of automatic changes for this router was reached, so nothing was changed."
	autoWaitRefused          = "The router's settings did not allow a safe automatic change, so nothing was changed."
	autoWaitNotInPool        = "The address is no longer inside a DHCP pool on the router, so nothing was changed."
	autoWaitLeasesIncomplete = "The router's client or lease list was too long to read completely, so another device or lease on this address cannot be ruled out and nothing was changed."
	autoRetryBusy            = "Another change was running on the router or live data was unavailable; will check again."
)

type autoCandidate struct {
	IP        string
	Subnet    string // CIDR of the router subnet whose pool holds the address
	MAC       string // full MAC of the fixed-address device; never serialised or logged
	LeaseHeld bool   // some MAC holds a live lease on the address
	Ambiguous bool   // more than one device claims the address

	num uint32
}

// findAutoCandidates lists fixed-address devices inside the router's DHCP pools, from the
// router's saved configuration and the latest polls of every device. fresh is false when the
// router has no saved configuration or no recent poll: the caller must then do nothing.
//
// A candidate is an address in a neighbour table of a recent poll that: lies in a pool of
// this router; is not a router, managed-device or reserved address; and belongs to a MAC that
// holds no lease on any DHCP host and is not reserved on this router. This is the I2b
// heuristic plus the requirement that the MAC is not reserved elsewhere on the router. When
// some MAC holds a live lease on the address, or several MACs claim it, the candidate is
// flagged and the rule must not act.
func findAutoCandidates(rt ipamRouterInput, obs []ipamObsInput, managed []ipamManagedInput, now time.Time) (cands []autoCandidate, fresh bool) {
	cands, _, fresh = findAutoCandidatesWhy(rt, obs, managed, now)
	return cands, fresh
}

// autoSkips counts addresses the Addresses page lists as fixed-address devices inside the
// pool that the rule leaves alone, by reason, so the rule card can say why. Counts only.
type autoSkips struct {
	ReservedElsewhere int // the device's MAC already has a reservation on this router, at another address
	OnlyInOlderPoll   int // seen only in a poll older than autoObsMaxAge (the page still shows polls up to 30 minutes old)
}

func findAutoCandidatesWhy(rt ipamRouterInput, obs []ipamObsInput, managed []ipamManagedInput, now time.Time) (cands []autoCandidate, skips autoSkips, fresh bool) {
	if rt.Cfg == nil || rt.Obs == nil || now.Sub(rt.Obs.ObservedAt) > autoObsMaxAge || rt.Obs.ObservedAt.After(now.Add(time.Minute)) {
		return nil, autoSkips{}, false
	}
	var pools []ipamSubnet
	routerAddr := map[uint32]bool{}
	for _, s := range ipamSubnets(rt.Cfg) {
		if n, ok := ip4Uint(net.ParseIP(s.Router)); ok {
			routerAddr[n] = true
		}
		if s.hasPool {
			pools = append(pools, s)
		}
	}
	reservedIP, reservedMAC := map[uint32]bool{}, map[string]bool{}
	for _, res := range ipamReservations(rt.Cfg) {
		if n, ok := ip4Uint(net.ParseIP(res.IP)); ok {
			reservedIP[n] = true
		}
		for _, m := range res.MACs {
			reservedMAC[m] = true
		}
	}
	managedIP := map[uint32]bool{}
	for _, m := range managed {
		if n, ok := ip4Uint(net.ParseIP(m.Address)); ok {
			managedIP[n] = true
		}
	}
	leaseMACs := map[string]bool{}
	leasedIP := map[uint32]bool{}
	neigh := map[uint32]map[string]bool{}
	older := map[uint32]map[string]bool{} // neighbours only an older poll shows
	for _, o := range obs {
		if now.Sub(o.Obs.ObservedAt) > autoObsMaxAge {
			if now.Sub(o.Obs.ObservedAt) <= ipamObsMaxAge {
				for _, n := range o.Obs.Neigh {
					if x, ok := ip4Uint(net.ParseIP(n.IP)); ok {
						if older[x] == nil {
							older[x] = map[string]bool{}
						}
						older[x][n.MAC] = true
					}
				}
			}
			continue
		}
		for _, l := range o.Obs.Leases {
			if n, ok := ip4Uint(net.ParseIP(l.IP)); ok {
				leasedIP[n] = true
			}
			leaseMACs[l.MAC] = true
		}
		for _, n := range o.Obs.Neigh {
			if x, ok := ip4Uint(net.ParseIP(n.IP)); ok {
				if neigh[x] == nil {
					neigh[x] = map[string]bool{}
				}
				neigh[x][n.MAC] = true
			}
		}
	}
	// Pool addresses only an older poll shows: the page lists them, the rule needs fresh data.
	for x, macs := range older {
		if len(neigh[x]) > 0 || reservedIP[x] || managedIP[x] || routerAddr[x] {
			continue
		}
		inPool := false
		for i := range pools {
			if pools[i].network.Contains(uintIP(x)) && x >= pools[i].poolLo && x <= pools[i].poolHi {
				inPool = true
			}
		}
		for m := range macs {
			if inPool && !leaseMACs[m] && !reservedMAC[m] {
				skips.OnlyInOlderPoll++
				break
			}
		}
	}
	ips := make([]uint32, 0, len(neigh))
	for x := range neigh {
		ips = append(ips, x)
	}
	sort.Slice(ips, func(i, j int) bool { return ips[i] < ips[j] })
	for _, x := range ips {
		var sub *ipamSubnet
		for i := range pools {
			if pools[i].network.Contains(uintIP(x)) && x >= pools[i].poolLo && x <= pools[i].poolHi {
				sub = &pools[i]
				break
			}
		}
		if sub == nil || routerAddr[x] || managedIP[x] || reservedIP[x] {
			continue
		}
		var fixed []string
		heldElsewhere := false
		for m := range neigh[x] {
			if leaseMACs[m] {
				continue
			}
			if reservedMAC[m] {
				heldElsewhere = true
				continue
			}
			fixed = append(fixed, m)
		}
		if len(fixed) == 0 {
			if heldElsewhere {
				skips.ReservedElsewhere++
			}
			continue
		}
		sort.Strings(fixed)
		cands = append(cands, autoCandidate{IP: uintIP(x).String(), Subnet: sub.CIDR, MAC: fixed[0],
			LeaseHeld: leasedIP[x], Ambiguous: len(neigh[x]) > 1, num: x})
	}
	return cands, skips, true
}

// otherDHCPHostsFresh reports whether every other DHCP host has a recent poll. Their leases
// decide whether an address or a MAC is in use, so without them the client impact of a
// change is unknown and the rule must do nothing.
func otherDHCPHostsFresh(routers []ipamRouterInput, deviceID string, now time.Time) bool {
	for _, r := range routers {
		if r.DeviceID == deviceID {
			continue
		}
		if r.Obs == nil || now.Sub(r.Obs.ObservedAt) > autoObsMaxAge {
			return false
		}
	}
	return true
}

func autoActionValid(a string) bool { return a == autoRuleReservation || a == autoRulePoolExclusion }

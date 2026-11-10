package main

import (
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
)

// DHCP pool edge changes (plan.md Section 11, phase I3b, action "exclude the address from
// the pool"). The only pool change OpenManage can make is moving one end of a pool by one
// address: dnsmasq's pool is a single range given by the `start` and `limit` options of the
// `dhcp` section, so an address in the middle cannot be excluded without splitting the pool.
// The change is a plan of the existing reservation workflow with Op "pool"; it is staged,
// applied with rollback, read back and confirmed by runReservationOnDevice like a
// reservation. It holds no MAC and no name.

const (
	reservationOpPool = "pool"
	// autoPoolMinSize is the smallest pool an automatic exclusion may leave behind.
	autoPoolMinSize = 16
)

// dhcpPoolValues are the effective start and limit of a pool: an unset option counts as the
// dnsmasq default (100 and 150), so a restore that writes explicit numbers reads back equal.
type dhcpPoolValues struct {
	Start int `json:"start"`
	Limit int `json:"limit"`
}

// dhcpPoolChange is the stored description of a pool edge change. CIDR and Interface pin the
// subnet the offsets were computed for, so a re-addressed LAN makes the change stale.
type dhcpPoolChange struct {
	Section   string         `json:"section"`
	Interface string         `json:"interface"`
	CIDR      string         `json:"cidr"`
	IP        string         `json:"ip"`
	Old       dhcpPoolValues `json:"old"`
	New       dhcpPoolValues `json:"new"`
}

// dhcpPoolSection is one live `dhcp` section of type dhcp.
type dhcpPoolSection struct {
	Section   string
	Interface string
	Ignore    bool
	// Odd marks a section whose pool OpenManage cannot compute exactly: an unreadable start
	// or limit, or a netmask option that moves the pool off the interface's own subnet.
	Odd bool
	dhcpPoolValues
}

// parseDHCPPools reads `ubus call uci get {"config":"dhcp","type":"dhcp"}` output.
func parseDHCPPools(output string) ([]dhcpPoolSection, error) {
	var doc struct {
		Values map[string]map[string]json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal([]byte(output), &doc); err != nil {
		return nil, fmt.Errorf("the device returned unreadable DHCP settings")
	}
	out := make([]dhcpPoolSection, 0, len(doc.Values))
	for id, opts := range doc.Values {
		if !uciSectionIDPattern.MatchString(id) {
			continue
		}
		p := dhcpPoolSection{Section: id, dhcpPoolValues: dhcpPoolValues{Start: defaultPoolStart, Limit: defaultPoolLimit}}
		str := func(k string) string {
			var s string
			_ = json.Unmarshal(opts[k], &s)
			return strings.TrimSpace(s)
		}
		p.Interface, p.Ignore = str("interface"), str("ignore") == "1"
		if n, ok := parseUCIInt(str("start"), defaultPoolStart); ok {
			p.Start = n
		} else {
			p.Odd = true
		}
		if n, ok := parseUCIInt(str("limit"), defaultPoolLimit); ok {
			p.Limit = n
		} else {
			p.Odd = true
		}
		if len(opts["netmask"]) > 0 {
			p.Odd = true
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Section < out[j].Section })
	return out, nil
}

// addDHCPPoolsToConfig puts live pool sections into a uciConfig, so ipamSubnets (the one
// place pool arithmetic lives) can be reused on live data.
func addDHCPPoolsToConfig(cfg uciConfig, pools []dhcpPoolSection) {
	for _, p := range pools {
		base := "dhcp." + p.Section
		cfg[base] = "dhcp"
		cfg[base+".interface"] = p.Interface
		cfg[base+".start"] = strconv.Itoa(p.Start)
		cfg[base+".limit"] = strconv.Itoa(p.Limit)
		if p.Ignore {
			cfg[base+".ignore"] = "1"
		}
	}
}

// poolServes reports whether section is the one usable dhcp section for the interface: it
// serves that interface, is not ignored or odd, and no other dhcp section serves it.
func poolServes(pools []dhcpPoolSection, iface, section string) bool {
	n := 0
	for _, p := range pools {
		if p.Interface == iface {
			n++
		}
	}
	sec := poolSectionFor(pools, iface)
	return n == 1 && sec != nil && sec.Section == section && !sec.Ignore && !sec.Odd
}

// poolSectionFor mirrors applyPool: the first dhcp section for the interface owns the pool.
func poolSectionFor(pools []dhcpPoolSection, iface string) *dhcpPoolSection {
	for i := range pools {
		if pools[i].Interface == iface {
			return &pools[i]
		}
	}
	return nil
}

// planPoolExclusion plans moving one end of the pool past ip. It refuses (a non-empty reason,
// fixed text) when ip is not exactly the first or last address of the pool, when the pool
// would drop below autoPoolMinSize, when the pool is ignored or odd, or when the LAN is not
// a plain static subnet. The caller has already established that no lease holds ip.
func planPoolExclusion(cfg uciConfig, pools []dhcpPoolSection, ip net.IP) (reservationPlan, string) {
	plan := reservationPlan{Op: reservationOpPool}
	v, ok := ip4Uint(ip)
	if !ok {
		return plan, "the address is not an IPv4 address"
	}
	var sub *ipamSubnet
	subs := ipamSubnets(cfg)
	for i := range subs {
		if subs[i].network.Contains(ip) {
			sub = &subs[i]
			break
		}
	}
	if sub == nil || !sub.hasPool || v < sub.poolLo || v > sub.poolHi {
		return plan, "the address is not inside a DHCP pool of this router"
	}
	sec := poolSectionFor(pools, sub.Interface)
	if sec == nil || !poolServes(pools, sub.Interface, sec.Section) || sec.Start == 0 {
		return plan, "the router's DHCP pool settings are not in the usual form"
	}
	lo, hi := sub.poolLo, sub.poolHi
	switch {
	case v == lo && v == hi:
		return plan, "the pool is a single address"
	case v == lo:
		lo++
	case v == hi:
		hi--
	default:
		return plan, "the address is in the middle of the DHCP pool, so excluding it would split the pool; reserve it instead"
	}
	if hi-lo+1 < autoPoolMinSize {
		return plan, "excluding the address would leave the DHCP pool too small"
	}
	netw, _ := ip4Uint(sub.network.IP)
	nu := dhcpPoolValues{Start: int(lo - netw), Limit: int(hi - lo + 1)}
	plan.Section = sec.Section
	plan.Pool = &dhcpPoolChange{Section: sec.Section, Interface: sub.Interface, CIDR: sub.CIDR, IP: ip.String(),
		Old: sec.dhcpPoolValues, New: nu}
	plan.Warnings = []string{"The DHCP pool becomes one address smaller until this is undone."}
	return plan, ""
}

func poolUCIValues(v dhcpPoolValues) map[string]string {
	return map[string]string{"start": strconv.Itoa(v.Start), "limit": strconv.Itoa(v.Limit)}
}

func poolStage(sessionID string, p dhcpPoolChange) (operation, map[string]any) {
	return opUCISet, map[string]any{"ubus_rpc_session": sessionID, "config": "dhcp", "section": p.Section, "values": poolUCIValues(p.New)}
}

// poolCurrent returns the effective values of one section.
func poolCurrent(pools []dhcpPoolSection, section string) (dhcpPoolValues, bool) {
	for _, p := range pools {
		if p.Section == section {
			return p.dhcpPoolValues, true
		}
	}
	return dhcpPoolValues{}, false
}

// poolStale reports whether the live section no longer has the values the plan started from.
func poolStale(pools []dhcpPoolSection, p dhcpPoolChange) bool {
	cur, ok := poolCurrent(pools, p.Section)
	return !ok || cur != p.Old || !poolServes(pools, p.Interface, p.Section)
}

func poolVerified(pools []dhcpPoolSection, p dhcpPoolChange) bool {
	cur, ok := poolCurrent(pools, p.Section)
	return ok && cur == p.New
}

// poolSubnetUnchanged checks that the router still has the LAN the offsets were computed for.
func poolSubnetUnchanged(cfg uciConfig, pools []dhcpPoolSection, p dhcpPoolChange) bool {
	addDHCPPoolsToConfig(cfg, pools)
	for _, s := range ipamSubnets(cfg) {
		if s.Interface == p.Interface && s.CIDR == p.CIDR && s.hasPool {
			return true
		}
	}
	return false
}

// poolRouterInRange reports whether the router's live address of the plan's subnet falls
// inside the planned range. The router may have been re-addressed within the same subnet
// after the preview, and dnsmasq must never hand out its own address.
func poolRouterInRange(cfg uciConfig, pools []dhcpPoolSection, p dhcpPoolChange) bool {
	addDHCPPoolsToConfig(cfg, pools)
	for _, s := range ipamSubnets(cfg) {
		if s.Interface != p.Interface || s.CIDR != p.CIDR || !s.hasPool || s.network == nil {
			continue
		}
		r, ok := ip4Uint(net.ParseIP(s.Router))
		netw, okNet := ip4Uint(s.network.IP)
		if !ok || !okNet {
			return false
		}
		lo := uint64(netw) + uint64(p.New.Start)
		return uint64(r) >= lo && uint64(r) <= lo+uint64(p.New.Limit)-1
	}
	return false
}

// readDHCPPools lists the live dhcp sections of type dhcp over an open session.
func readDHCPPools(s *deviceSession) ([]dhcpPoolSection, error) {
	res := s.runWrite(opUCIGetHosts, map[string]string{"config": "dhcp", "type": "dhcp"})
	if res.Status != "ok" {
		return nil, fmt.Errorf("could not read the DHCP pool settings")
	}
	return parseDHCPPools(res.Output)
}

// runPoolOnDevice is the device side of a pool edge change, after the snapshot and the open
// session of runReservationOnDevice. Same guarantees: stale previews and a changed LAN stop
// before anything is staged, and the shared tail applies with rollback, verifies over a
// fresh session and confirms.
func runPoolOnDevice(deps reservationDeps, session *deviceSession, plan reservationPlan) (string, string) {
	if plan.Pool == nil {
		return "failed", "the pool change is incomplete; nothing was applied"
	}
	pools, err := readDHCPPools(session)
	if err != nil {
		return "failed", "could not read the current DHCP pool settings"
	}
	if poolStale(pools, *plan.Pool) {
		return "failed", "the DHCP pool settings on the device changed since the preview; nothing was applied"
	}
	ires := session.runWrite(opUCIGetInterfaces, map[string]string{"config": "network", "type": "interface"})
	cfg, err := parseNetworkInterfaces(ires.Output)
	if ires.Status != "ok" || err != nil {
		return "failed", "could not read the router's LAN settings; nothing was applied"
	}
	if !poolSubnetUnchanged(cfg, pools, *plan.Pool) {
		return "failed", reservationLANChangedDetail
	}
	if poolRouterInRange(cfg, pools, *plan.Pool) {
		return "failed", "the router's own address is inside the new pool; nothing was applied"
	}
	return applyStagedReservation(deps, session, plan)
}

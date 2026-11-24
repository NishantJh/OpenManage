package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

// DHCP reservations (plan.md Section 11, phase I3): pure validation, planning and client-impact
// logic for add, edit and remove of a UCI dhcp "host" section. Nothing here touches a device
// or the database; dhcp_reservation_changes.go runs the workflow. See docs/addresses.md.

const (
	dhcpReservationSetting = "dhcp.reservation"
	reservationOpAdd       = "add"
	reservationOpEdit      = "edit"
	reservationOpRemove    = "remove"
	dhcpMaxMACs            = 4
	dhcpHostsOutputLimit   = 64 * 1024
	reservationSectionPref = "om_"

	reservationNoLiveDataReason = "Live client data is not available (client tracking is off or has not polled since OpenManage started), so OpenManage cannot tell whether a connected device would be moved."
	reservationLANChangedDetail = "the router's LAN settings changed since the preview; preview again"
)

var uciSectionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

// dhcpHostValues is the part of a host section OpenManage reads and writes. MACs are
// normalised, lower case and sorted.
type dhcpHostValues struct {
	Name string   `json:"name"`
	IP   string   `json:"ip"`
	MACs []string `json:"macs"`
}

// dhcpHost is one live host section, as `ubus call uci get` reports it.
type dhcpHost struct {
	Section string
	dhcpHostValues
}

type dhcpReservationRequest struct {
	Op       string `json:"op"`
	Section  string `json:"section"`
	TargetIP string `json:"target_ip"`
	// TargetMAC picks one of several host entries that share TargetIP, which is how a
	// hand-made entry without a usable section id is edited or removed.
	TargetMAC  string   `json:"target_mac"`
	TargetName string   `json:"target_name"`
	Name       string   `json:"name"`
	MACs       []string `json:"macs"`
	FromIP     string   `json:"from_ip"`
	// FromIPPrefixes optionally narrows from_ip to the MACs that start with one of these
	// three-byte prefixes (aa:bb:cc), so a guided conflict fix can pick the right device(s) when
	// several MACs claim one address. All matching MACs are reserved together.
	FromIPPrefixes []string `json:"from_ip_prefixes"`
	// AddMACs makes an edit keep the reservation's current MACs and add the ones resolved from
	// from_ip: a device that came back with a new MAC (cable and Wi-Fi, or a private address).
	AddMACs                 bool   `json:"add_macs"`
	IP                      string `json:"ip"`
	AcknowledgeClientImpact bool   `json:"acknowledge_client_impact"`
	// Interface, PoolStart and PoolLimit are used only by op "pool": set the interface's DHCP
	// pool to start/limit (offsets from the network address).
	Interface string `json:"interface"`
	PoolStart int    `json:"pool_start"`
	PoolLimit int    `json:"pool_limit"`
	// AcknowledgeDuplicateName lets a name that another reservation already uses through.
	AcknowledgeDuplicateName bool `json:"acknowledge_duplicate_name"`
}

type reservationPlanError struct {
	Status  int
	Code    string
	Message string
	Reasons []string
}

type reservationPlan struct {
	Op           string
	Section      string
	Old, New     *dhcpHostValues
	Pool         *dhcpPoolChange // set only for Op "pool" (phase I3b)
	Warnings     []string
	ClientImpact []string
	// oldCount is how many live entries held exactly the Old values when the remove was
	// applied (set on the device, never stored). Two identical entries make it 2.
	oldCount int
}

func strictIPv4(raw string) (net.IP, bool) {
	ip := net.ParseIP(raw)
	if ip == nil || ip.To4() == nil || ip.To4().String() != raw {
		return nil, false
	}
	return ip.To4(), true
}

// normalizeReservationMACs lower-cases, validates and de-duplicates a MAC list.
func normalizeReservationMACs(raw []string) ([]string, string) {
	if len(raw) < 1 || len(raw) > dhcpMaxMACs {
		return nil, "a reservation needs between 1 and 4 MAC addresses"
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		mac, ok := normalizeMAC(r)
		if !ok {
			return nil, "a MAC address is not valid"
		}
		if seen[mac] {
			return nil, "a MAC address is listed twice"
		}
		seen[mac] = true
		out = append(out, mac)
	}
	sort.Strings(out)
	return out, ""
}

// validateReservationRequest checks syntax only and returns the request with MACs
// normalised. Network-dependent checks happen in planReservation.
func validateReservationRequest(in dhcpReservationRequest) (dhcpReservationRequest, string) {
	in.Name = strings.TrimSpace(in.Name)
	switch in.Op {
	case reservationOpPool:
		if !uciSectionIDPattern.MatchString(in.Interface) || in.PoolStart < 1 || in.PoolStart > 65535 || in.PoolLimit < autoPoolMinSize || in.PoolLimit > 65535 {
			return in, "a pool change needs an interface, a start of at least 1 and at least 16 addresses"
		}
		return in, ""
	case reservationOpAdd, reservationOpEdit, reservationOpRemove:
	default:
		return in, "op must be add, edit, remove or pool"
	}
	if in.Name != "" && !leaseNamePattern.MatchString(in.Name) {
		return in, "the name must be a plain hostname (letters, digits, dot, hyphen, underscore; up to 60 characters)"
	}
	if in.Section != "" && !uciSectionIDPattern.MatchString(in.Section) {
		return in, "invalid section"
	}
	if in.TargetIP != "" {
		if _, ok := strictIPv4(in.TargetIP); !ok {
			return in, "invalid target address"
		}
	}
	if in.TargetMAC != "" {
		if mac, ok := normalizeMAC(in.TargetMAC); !ok {
			return in, "invalid target MAC"
		} else {
			in.TargetMAC = mac
		}
		if in.TargetIP == "" {
			return in, "a target MAC needs the target address too"
		}
	}
	if in.TargetName != "" && (!leaseNamePattern.MatchString(in.TargetName) || in.TargetIP == "") {
		return in, "a target name needs a valid name and the target address"
	}
	if in.Op == reservationOpAdd {
		if in.Section != "" || in.TargetIP != "" {
			return in, "an add request cannot name an existing reservation"
		}
	} else if (in.Section == "") == (in.TargetIP == "") {
		return in, "name the reservation by exactly one of section or target_ip"
	}
	if in.Op == reservationOpRemove {
		if in.Name != "" || len(in.MACs) > 0 || in.FromIP != "" || in.IP != "" {
			return in, "a remove request takes no new values"
		}
		return in, ""
	}
	if _, ok := strictIPv4(in.IP); !ok {
		return in, "ip must be an IPv4 address"
	}
	if in.AddMACs && (in.Op != reservationOpEdit || in.FromIP == "") {
		return in, "add_macs needs an edit with from_ip"
	}
	if len(in.MACs) > 0 && in.FromIP != "" {
		return in, "give either macs or from_ip, not both"
	}
	if len(in.MACs) == 0 && in.FromIP == "" {
		if in.Op == reservationOpEdit {
			return in, "" // keep the reservation's current MAC addresses
		}
		return in, "give either macs or from_ip"
	}
	if in.FromIP != "" {
		if _, ok := strictIPv4(in.FromIP); !ok {
			return in, "from_ip must be an IPv4 address"
		}
		if len(in.FromIPPrefixes) > 4 {
			return in, "too many from_ip_prefixes"
		}
		for i, p := range in.FromIPPrefixes {
			p = strings.ToLower(strings.TrimSpace(p))
			if !macPrefixPattern.MatchString(p) {
				return in, "from_ip_prefixes must look like aa:bb:cc"
			}
			in.FromIPPrefixes[i] = p
		}
		return in, ""
	}
	if len(in.FromIPPrefixes) > 0 {
		return in, "from_ip_prefixes needs from_ip"
	}
	macs, msg := normalizeReservationMACs(in.MACs)
	in.MACs = macs
	return in, msg
}

// resolveMACsFromIP finds the MAC live at an address in the router's observation and, since
// an address may be seen only by an access point, in every other device's observation.
func resolveMACsFromIP(ip string, observations ...*ipamObservation) ([]string, *reservationPlanError) {
	return resolveMACsFromIPPrefixed(ip, nil, observations...)
}

var macPrefixPattern = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){2}$`)

// resolveMACsFromIPPrefixed is resolveMACsFromIP with an optional prefix filter. With prefixes,
// every live MAC at the address that matches one of them is returned (a person chose them, so
// several are fine: one machine on Ethernet and Wi-Fi). Without, exactly one MAC must be live.
func resolveMACsFromIPPrefixed(ip string, prefixes []string, observations ...*ipamObservation) ([]string, *reservationPlanError) {
	set := map[string]bool{}
	seen := false
	for _, obs := range observations {
		if obs == nil {
			continue
		}
		seen = true
		for _, l := range obs.Leases {
			if l.IP == ip {
				set[l.MAC] = true
			}
		}
		for _, n := range obs.Neigh {
			if n.IP == ip {
				set[n.MAC] = true
			}
		}
	}
	if !seen {
		return nil, &reservationPlanError{Status: http.StatusConflict, Message: "no live lease data yet; type the MAC address instead"}
	}
	if len(prefixes) > 0 {
		var out []string
		for m := range set {
			for _, p := range prefixes {
				if strings.HasPrefix(strings.ToLower(m), p) {
					out = append(out, m)
					break
				}
			}
		}
		if len(out) == 0 {
			return nil, &reservationPlanError{Status: http.StatusConflict, Message: "none of the chosen devices is seen at that address now; type the MAC address instead"}
		}
		sort.Strings(out)
		return out, nil
	}
	switch len(set) {
	case 0:
		return nil, &reservationPlanError{Status: http.StatusConflict, Message: "no device is currently seen at that address"}
	case 1:
		for m := range set {
			return []string{m}, nil
		}
	}
	return nil, &reservationPlanError{Status: http.StatusConflict, Message: "more than one device is seen at that address; type the MAC address instead"}
}

// reservationSubnet returns the router subnet that may hold a reserved address, or a problem.
func reservationSubnet(ip net.IP, subnets []ipamSubnet) (*ipamSubnet, string) {
	for i := range subnets {
		s := &subnets[i]
		if s.network == nil || !s.network.Contains(ip) {
			continue
		}
		ones, _ := s.network.Mask.Size()
		if ones > 30 {
			return nil, "that subnet is too small for reservations"
		}
		n, _ := ip4Uint(s.network.IP)
		v, _ := ip4Uint(ip)
		if v == n || v == n|^uint32(0)>>uint(ones) {
			return nil, "the address is the network or broadcast address"
		}
		for _, o := range subnets {
			if o.Router == ip.String() {
				return nil, "the address belongs to the router"
			}
		}
		return s, ""
	}
	return nil, "the address is not inside one of this router's LAN subnets"
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameHostValues(a, b dhcpHostValues) bool {
	return a.Name == b.Name && a.IP == b.IP && sameStrings(a.MACs, b.MACs)
}

// clientImpactForRole words the same reasons for the caller. Administrators get the device's
// name and what they will notice; every other role keeps the address-only text (P7).
func clientImpactForRole(op string, old, nu *dhcpHostValues, obs *ipamObservation, role string) []string {
	if role != roleAdmin {
		return reservationClientImpact(op, old, nu, obs)
	}
	return reservationClientImpactNamed(op, old, nu, obs)
}

// reservationClientImpactNamed is the administrators' version: it names the device where one is
// known and says what may stop working. It never includes a MAC.
func reservationClientImpactNamed(op string, old, nu *dhcpHostValues, obs *ipamObservation) []string {
	if op == reservationOpEdit && old != nil && nu != nil && old.IP == nu.IP && sameStrings(old.MACs, nu.MACs) {
		return nil // a rename moves nothing
	}
	if obs == nil {
		return []string{reservationNoLiveDataReason}
	}
	names := map[string]string{}
	for _, l := range obs.Leases {
		if l.Hostname != "" {
			names[l.MAC] = l.Hostname
		}
	}
	if old != nil && old.Name != "" {
		for _, m := range old.MACs {
			if names[m] == "" {
				names[m] = old.Name
			}
		}
	}
	if nu != nil && nu.Name != "" {
		for _, m := range nu.MACs {
			if names[m] == "" {
				names[m] = nu.Name
			}
		}
	}
	nameAt := func(mac, ip string) string {
		if n := names[mac]; n != "" {
			return n
		}
		if ip != "" {
			return "The device at " + ip
		}
		return "A device"
	}
	liveIPs := map[string]map[string]bool{}
	liveMACs := map[string]map[string]bool{}
	add := func(mac, ip string) {
		if liveIPs[mac] == nil {
			liveIPs[mac] = map[string]bool{}
		}
		if liveMACs[ip] == nil {
			liveMACs[ip] = map[string]bool{}
		}
		liveIPs[mac][ip], liveMACs[ip][mac] = true, true
	}
	for _, l := range obs.Leases {
		add(l.MAC, l.IP)
	}
	for _, n := range obs.Neigh {
		add(n.MAC, n.IP)
	}
	reasons := map[string]bool{}
	notice := "; anything that uses its old address may stop until you update it."
	if old != nil {
		for _, m := range old.MACs {
			for ip := range liveIPs[m] {
				reasons[nameAt(m, ip)+" may get a new address when it renews"+notice] = true
			}
		}
	}
	if nu != nil {
		mine := map[string]bool{}
		for _, m := range nu.MACs {
			mine[m] = true
		}
		for m := range liveMACs[nu.IP] {
			if !mine[m] {
				reasons[nameAt(m, nu.IP)+" is using "+nu.IP+" and may get a different address when it renews."] = true
			}
		}
		for _, m := range nu.MACs {
			for ip := range liveIPs[m] {
				if ip != nu.IP {
					reasons[nameAt(m, ip)+" is at "+ip+" and may move to "+nu.IP+" when it renews"+notice] = true
				}
			}
		}
	}
	if len(reasons) == 0 {
		return nil
	}
	out := make([]string, 0, len(reasons))
	for r := range reasons {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

// reservationClientImpact lists, as fixed sentences naming addresses only, the ways a change
// could move a connected client to another address when it renews.
func reservationClientImpact(op string, old, nu *dhcpHostValues, obs *ipamObservation) []string {
	if op == reservationOpEdit && old != nil && nu != nil && old.IP == nu.IP && sameStrings(old.MACs, nu.MACs) {
		return nil // a rename moves nothing
	}
	if obs == nil {
		// Unknown is not safe: without live data OpenManage cannot rule out moving a client.
		return []string{reservationNoLiveDataReason}
	}
	liveIPs := map[string]map[string]bool{}  // mac -> ips
	liveMACs := map[string]map[string]bool{} // ip -> macs
	add := func(mac, ip string) {
		if liveIPs[mac] == nil {
			liveIPs[mac] = map[string]bool{}
		}
		if liveMACs[ip] == nil {
			liveMACs[ip] = map[string]bool{}
		}
		liveIPs[mac][ip], liveMACs[ip][mac] = true, true
	}
	for _, l := range obs.Leases {
		add(l.MAC, l.IP)
	}
	for _, n := range obs.Neigh {
		add(n.MAC, n.IP)
	}
	reasons := map[string]bool{}
	if old != nil {
		for _, m := range old.MACs {
			for ip := range liveIPs[m] {
				reasons[fmt.Sprintf("The device currently at %s may receive a different address when it renews.", ip)] = true
			}
		}
	}
	if nu != nil {
		mine := map[string]bool{}
		for _, m := range nu.MACs {
			mine[m] = true
		}
		for m := range liveMACs[nu.IP] {
			if !mine[m] {
				reasons[fmt.Sprintf("%s is currently used by another device.", nu.IP)] = true
			}
		}
		for _, m := range nu.MACs {
			for ip := range liveIPs[m] {
				if ip != nu.IP {
					reasons[fmt.Sprintf("A reserved device is currently at %s and may be moved to %s when it renews.", ip, nu.IP)] = true
				}
			}
		}
	}
	out := make([]string, 0, len(reasons))
	for r := range reasons {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

// checkReservationConflicts refuses an address or MAC that another host section already holds.
func checkReservationConflicts(hosts []dhcpHost, skipSection string, nu dhcpHostValues) *reservationPlanError {
	for _, h := range hosts {
		if h.Section == skipSection {
			continue
		}
		if h.IP == nu.IP {
			return &reservationPlanError{Status: http.StatusConflict, Message: "that address is already reserved by another entry"}
		}
		for _, m := range nu.MACs {
			for _, hm := range h.MACs {
				if m == hm {
					return &reservationPlanError{Status: http.StatusConflict, Message: "a MAC address is already reserved by another entry"}
				}
			}
		}
	}
	return nil
}

const reservationDuplicateNameCode = "duplicate_name_ack_required"

// duplicateReservationName reports whether another host section already uses name
// (case-insensitive). An empty name never counts.
func duplicateReservationName(hosts []dhcpHost, skipSection, name string) bool {
	if name == "" {
		return false
	}
	for _, h := range hosts {
		if h.Section != skipSection && strings.EqualFold(h.Name, name) {
			return true
		}
	}
	return false
}

// autoReservationName is the name an automatic add gives: the device's lease hostname when
// it is a plain hostname no other reservation uses, else none (the admin can rename later).
func autoReservationName(hosts []dhcpHost, obs *ipamObservation, mac string) string {
	for _, l := range obs.Leases {
		if l.MAC == mac && leaseNamePattern.MatchString(l.Hostname) && !duplicateReservationName(hosts, "", l.Hostname) {
			return l.Hostname
		}
	}
	return ""
}

func containsMAC(macs []string, mac string) bool {
	for _, m := range macs {
		if m == mac {
			return true
		}
	}
	return false
}

func findReservationTarget(hosts []dhcpHost, req dhcpReservationRequest) (*dhcpHost, *reservationPlanError) {
	var found []*dhcpHost
	for i := range hosts {
		matchesIP := req.TargetIP != "" && hosts[i].IP == req.TargetIP
		if req.TargetMAC != "" {
			matchesIP = matchesIP && containsMAC(hosts[i].MACs, req.TargetMAC)
		}
		if req.TargetName != "" {
			matchesIP = matchesIP && hosts[i].Name == req.TargetName
		}
		if (req.Section != "" && hosts[i].Section == req.Section) || matchesIP {
			found = append(found, &hosts[i])
		}
	}
	switch len(found) {
	case 0:
		return nil, &reservationPlanError{Status: http.StatusConflict, Message: "that reservation was not found on the router; refresh and try again"}
	case 1:
		return found[0], nil
	}
	// Two identical hand-made entries on one address are the same change whichever is removed.
	first := found[0]
	identical := true
	for _, h := range found[1:] {
		if h.IP != first.IP || h.Name != first.Name || !sameStrings(h.MACs, first.MACs) {
			identical = false
			break
		}
	}
	if identical {
		return first, nil
	}
	return nil, &reservationPlanError{Status: http.StatusConflict, Message: "more than one reservation matches; refresh and try again"}
}

// planReservation turns a validated request plus the live host list, the router's subnets and
// its observation into a plan, or a refusal. newSection names the section an add creates.
func planReservation(req dhcpReservationRequest, hosts []dhcpHost, subnets []ipamSubnet, obs *ipamObservation, newSection string, others ...*ipamObservation) (reservationPlan, *reservationPlanError) {
	plan := reservationPlan{Op: req.Op}
	if req.Op != reservationOpAdd {
		target, perr := findReservationTarget(hosts, req)
		if perr != nil {
			return plan, perr
		}
		plan.Section = target.Section
		old := target.dhcpHostValues
		plan.Old = &old
	} else {
		plan.Section = newSection
	}
	if req.Op != reservationOpRemove {
		macs := req.MACs
		if len(macs) == 0 && req.FromIP == "" && plan.Old != nil {
			macs = plan.Old.MACs
		}
		if req.FromIP != "" {
			var perr *reservationPlanError
			if macs, perr = resolveMACsFromIPPrefixed(req.FromIP, req.FromIPPrefixes, append([]*ipamObservation{obs}, others...)...); perr != nil {
				return plan, perr
			}
			if req.AddMACs && plan.Old != nil {
				set := map[string]bool{}
				for _, m := range append(append([]string{}, plan.Old.MACs...), macs...) {
					set[m] = true
				}
				if macs = sortedMACs(set); len(macs) > dhcpMaxMACs {
					return plan, &reservationPlanError{Status: http.StatusConflict, Message: "a reservation can hold at most 4 MAC addresses"}
				}
			}
		}
		ip, _ := strictIPv4(req.IP)
		subnet, msg := reservationSubnet(ip, subnets)
		if subnet == nil {
			return plan, &reservationPlanError{Status: http.StatusUnprocessableEntity, Message: msg}
		}
		nu := dhcpHostValues{Name: req.Name, IP: ip.String(), MACs: macs}
		if perr := checkReservationConflicts(hosts, plan.Section, nu); perr != nil {
			return plan, perr
		}
		if plan.Old != nil && sameHostValues(*plan.Old, nu) {
			return plan, &reservationPlanError{Status: http.StatusConflict, Message: "the reservation already has these values"}
		}
		if duplicateReservationName(hosts, plan.Section, nu.Name) && !req.AcknowledgeDuplicateName && (plan.Old == nil || !strings.EqualFold(plan.Old.Name, nu.Name)) {
			return plan, &reservationPlanError{Status: http.StatusConflict, Code: reservationDuplicateNameCode, Message: "another reservation already uses this name; use a different name or confirm that you want a duplicate"}
		}
		plan.New = &nu
		if v, _ := ip4Uint(ip); subnet.hasPool && v >= subnet.poolLo && v <= subnet.poolHi {
			plan.Warnings = append(plan.Warnings, "This address is inside the DHCP pool. dnsmasq honours the reservation, but it is a common source of confusion.")
		}
	}
	plan.ClientImpact = reservationClientImpact(req.Op, plan.Old, plan.New, obs)
	return plan, nil
}

// parseDHCPHosts reads `ubus call uci get {"config":"dhcp","type":"host"}` output.
func parseDHCPHosts(output string) ([]dhcpHost, error) {
	var doc struct {
		Values map[string]map[string]json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal([]byte(output), &doc); err != nil {
		return nil, fmt.Errorf("the device returned unreadable reservations")
	}
	hosts := make([]dhcpHost, 0, len(doc.Values))
	for id, opts := range doc.Values {
		if !uciSectionIDPattern.MatchString(id) {
			continue
		}
		h := dhcpHost{Section: id, dhcpHostValues: dhcpHostValues{MACs: []string{}}}
		var s string
		if json.Unmarshal(opts["name"], &s) == nil {
			h.Name = s
		}
		if json.Unmarshal(opts["ip"], &s) == nil {
			if ip, ok := strictIPv4(strings.TrimSpace(s)); ok {
				h.IP = ip.String()
			}
		}
		var tokens []string
		if json.Unmarshal(opts["mac"], &s) == nil {
			tokens = strings.Fields(s)
		} else {
			var list []string
			if json.Unmarshal(opts["mac"], &list) == nil {
				for _, item := range list {
					tokens = append(tokens, strings.Fields(item)...)
				}
			}
		}
		for _, t := range tokens {
			if mac, ok := normalizeMAC(t); ok {
				h.MACs = append(h.MACs, mac)
			}
		}
		sort.Strings(h.MACs)
		hosts = append(hosts, h)
	}
	sort.Slice(hosts, func(i, j int) bool { return hosts[i].Section < hosts[j].Section })
	return hosts, nil
}

// dhcpHostListDigest is a keyed digest of the whole host list, so no MAC is recoverable
// from what is stored.
func dhcpHostListDigest(key []byte, hosts []dhcpHost) string {
	sorted := append([]dhcpHost(nil), hosts...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Section < sorted[j].Section })
	var b strings.Builder
	for _, h := range sorted {
		fmt.Fprintf(&b, "%s|%s|%s|%s\n", h.Section, h.Name, strings.Join(h.MACs, ","), h.IP)
	}
	return keyedDigest(key, "openmanage:dhcp-host-list:v1", b.String())
}

// newReservationSection returns an unused "om_" section id with 10 random hex digits.
func newReservationSection(hosts []dhcpHost) (string, error) {
	for range 8 {
		buf := make([]byte, 5)
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		id := reservationSectionPref + hex.EncodeToString(buf)
		taken := false
		for _, h := range hosts {
			taken = taken || h.Section == id
		}
		if !taken {
			return id, nil
		}
	}
	return "", fmt.Errorf("could not choose a section name")
}

func reservationUCIValues(v dhcpHostValues, includeEmptyName bool) map[string]string {
	values := map[string]string{"ip": v.IP, "mac": strings.Join(v.MACs, " ")}
	if v.Name != "" || includeEmptyName {
		values["name"] = v.Name
	}
	return values
}

// reservationStage returns the one staging operation and its exact JSON parameters. Values
// travel as JSON on stdin only, never in command text.
func reservationStage(sessionID string, plan reservationPlan) (operation, map[string]any) {
	switch plan.Op {
	case reservationOpAdd:
		return opUCIAdd, map[string]any{"ubus_rpc_session": sessionID, "config": "dhcp", "type": "host",
			"name": plan.Section, "values": reservationUCIValues(*plan.New, false)}
	case reservationOpEdit:
		return opUCISet, map[string]any{"ubus_rpc_session": sessionID, "config": "dhcp", "section": plan.Section,
			"values": reservationUCIValues(*plan.New, true)}
	}
	return opUCIDelete, map[string]any{"ubus_rpc_session": sessionID, "config": "dhcp", "section": plan.Section}
}

// reservationVerified compares a read-back host list with the plan, exactly. A remove is
// verified by the removed entry's values being gone, not by its section id: anonymous
// sections (made by hand or LuCI) are named by position, so deleting one renumbers the
// ones after it and the old id then points at a different entry (lab 2026-11-21).
func reservationVerified(hosts []dhcpHost, plan reservationPlan) bool {
	if plan.Op == reservationOpRemove && plan.Old != nil && plan.oldCount > 0 {
		// Identical entries renumber into the removed section's id, so count by values:
		// exactly one entry must be gone.
		n := 0
		for _, h := range hosts {
			if sameHostValues(h.dhcpHostValues, *plan.Old) {
				n++
			}
		}
		return n == plan.oldCount-1
	}
	if plan.Op == reservationOpRemove {
		for _, h := range hosts {
			if h.Section == plan.Section && (plan.Old == nil || sameHostValues(h.dhcpHostValues, *plan.Old)) {
				return false
			}
		}
		return true
	}
	for _, h := range hosts {
		if h.Section != plan.Section {
			continue
		}
		return plan.New != nil && sameHostValues(h.dhcpHostValues, *plan.New)
	}
	return false
}

// reservationStale reports whether the live list no longer matches what was previewed: the
// whole host list for an add, the target section's values for an edit or remove.
func reservationStale(hosts []dhcpHost, plan reservationPlan, listDigest string, key []byte) bool {
	if plan.Op == reservationOpAdd {
		return dhcpHostListDigest(key, hosts) != listDigest
	}
	for _, h := range hosts {
		if h.Section == plan.Section {
			return plan.Old == nil || !sameHostValues(h.dhcpHostValues, *plan.Old)
		}
	}
	return true
}

// parseNetworkInterfaces adapts `ubus call uci get {"config":"network","type":"interface"}`
// output to the uciConfig shape ipamSubnets reads (ipaddr as a string or a list).
func parseNetworkInterfaces(output string) (uciConfig, error) {
	var doc struct {
		Values map[string]map[string]json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal([]byte(output), &doc); err != nil {
		return nil, fmt.Errorf("the device returned unreadable network settings")
	}
	cfg := uciConfig{}
	for id, opts := range doc.Values {
		if !uciSectionIDPattern.MatchString(id) {
			continue
		}
		cfg["network."+id] = "interface"
		for _, k := range []string{"proto", "netmask"} {
			var v string
			if json.Unmarshal(opts[k], &v) == nil {
				cfg["network."+id+"."+k] = v
			}
		}
		var one string
		var many []string
		if json.Unmarshal(opts["ipaddr"], &one) == nil {
			cfg["network."+id+".ipaddr"] = one
		} else if json.Unmarshal(opts["ipaddr"], &many) == nil {
			cfg["network."+id+".ipaddr"] = strings.Join(many, "\n")
		}
	}
	return cfg, nil
}

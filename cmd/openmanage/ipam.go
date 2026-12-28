package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"log"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/ucicfg"
)

// Read-only IPAM (plan.md Section 11, phase I1). Everything here is derived from data
// OpenManage already holds: the latest configuration snapshot of each DHCP host (subnets,
// DHCP pools, static reservations) and the lease and neighbour tables the client poll already
// reads. Nothing contacts a device and nothing is written. See docs/addresses.md.

const (
	defaultPoolStart = 100
	defaultPoolLimit = 150
	ipamObsMax       = 256 // per table, matching the cap on the device-side command
)

// Address source labels, in the order they are listed on a row.
const (
	ipamSourceLease       = "lease"
	ipamSourceReservation = "reservation"
	ipamSourceNeighbour   = "neighbour"
	ipamSourceManaged     = "managed_device"
	ipamSourceNote        = "note"     // only a label or note exists for this address (phase I4)
	ipamSourceImported    = "imported" // a name from an imported lease file (AO7)
)

var ipamSourceOrder = []string{ipamSourceLease, ipamSourceReservation, ipamSourceNeighbour, ipamSourceManaged, ipamSourceNote, ipamSourceImported}

// ipamSubnet is one static IPv4 network on a router, with its DHCP pool when it has one.
type ipamSubnet struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Interface  string `json:"interface"`
	Router     string `json:"router_address"`
	CIDR       string `json:"cidr"`
	PoolStart  string `json:"pool_start,omitempty"`
	PoolEnd    string `json:"pool_end,omitempty"`

	network        *net.IPNet
	poolLo, poolHi uint32
	hasPool        bool
}

// ipamReservation is a static DHCP host entry (uci dhcp section of type "host").
type ipamReservation struct {
	Section string // UCI section id, kept for later phases
	Name    string
	MACs    []string // normalised
	IP      string   // IPv4 literal, empty when the entry has none ("ignore" or unset)
	dev     string   // DHCP host that holds the entry (set by buildIPAMView)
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

// uciSections returns the section ids of the given package whose type matches, sorted so the
// output is deterministic.
func uciSections(cfg uciConfig, pkg, typ string) []string {
	return ucicfg.Sections(cfg, pkg, typ)
}

// parseUCIInt reads a small non-negative decimal; ok is false for anything else.
func parseUCIInt(raw string, def int) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > 1<<24 {
		return 0, false
	}
	return n, true
}

// ipamSubnets lists the static IPv4 networks in a router's network config, each with its
// DHCP pool from the matching dhcp section. DHCP-client, loopback and malformed interfaces
// are skipped. When an interface has several addresses the pool belongs to the first.
// apLANSubnet reads one access point's LAN subnet in AP-only mode. It is the source of
// subnets when no managed router hands out addresses; no lease is invented. The Router
// field is the gateway the AP uses, never the AP's own address.
func apLANSubnet(cfg uciConfig, id, name string) (ipamSubnet, bool) {
	var n *net.IPNet
	ipaddr := strings.TrimSpace(strings.Split(cfg["network.lan.ipaddr"], "\n")[0])
	if strings.Contains(ipaddr, "/") {
		_, parsed, err := net.ParseCIDR(ipaddr)
		if err != nil || parsed.IP.To4() == nil {
			return ipamSubnet{}, false
		}
		n = parsed
	} else {
		ip := net.ParseIP(ipaddr)
		mask := net.ParseIP(cfg["network.lan.netmask"])
		if ip == nil || ip.To4() == nil || mask == nil || mask.To4() == nil {
			return ipamSubnet{}, false
		}
		m := net.IPMask(mask.To4())
		n = &net.IPNet{IP: ip.To4().Mask(m), Mask: m}
	}
	router := strings.TrimSpace(cfg["network.lan.gateway"])
	if router != "" {
		if ip := net.ParseIP(router); ip == nil || ip.To4() == nil {
			router = ""
		} else {
			router = ip.To4().String()
		}
	}
	return ipamSubnet{DeviceID: id, DeviceName: name, Interface: "lan", Router: router, CIDR: n.String(), network: n}, true
}

func ipamSubnets(cfg uciConfig) []ipamSubnet {
	var out []ipamSubnet
	for _, iface := range uciSections(cfg, "network", "interface") {
		base := "network." + iface + "."
		if cfg[base+"proto"] != "static" {
			continue
		}
		for i, raw := range strings.Split(cfg[base+"ipaddr"], "\n") {
			s, ok := parseSubnet(strings.TrimSpace(raw), strings.TrimSpace(cfg[base+"netmask"]))
			if !ok {
				continue
			}
			s.Interface = iface
			if i == 0 {
				applyPool(&s, cfg)
			}
			out = append(out, s)
		}
	}
	return out
}

func parseSubnet(addr, mask string) (ipamSubnet, bool) {
	var ip net.IP
	var n *net.IPNet
	if strings.Contains(addr, "/") {
		var err error
		if ip, n, err = net.ParseCIDR(addr); err != nil {
			return ipamSubnet{}, false
		}
		n.IP = n.IP.To4()
	} else {
		ip = net.ParseIP(addr)
		m := net.ParseIP(mask).To4()
		if ip == nil || m == nil {
			return ipamSubnet{}, false
		}
		im := net.IPMask(m)
		if ones, bits := im.Size(); bits == 0 || ones == 0 {
			return ipamSubnet{}, false // not a contiguous netmask
		}
		n = &net.IPNet{IP: ip.To4().Mask(im), Mask: im}
	}
	if ip.To4() == nil || n.IP == nil || ip.IsLoopback() {
		return ipamSubnet{}, false
	}
	ones, _ := n.Mask.Size()
	return ipamSubnet{Router: ip.To4().String(), CIDR: n.IP.String() + "/" + strconv.Itoa(ones), network: n}, true
}

// applyPool fills in the DHCP pool of the first usable dhcp section for the interface, when
// that section is not ignored. dnsmasq counts start and limit from the network address.
func applyPool(s *ipamSubnet, cfg uciConfig) {
	for _, sec := range uciSections(cfg, "dhcp", "dhcp") {
		base := "dhcp." + sec + "."
		if cfg[base+"interface"] != s.Interface {
			continue
		}
		if cfg[base+"ignore"] == "1" {
			return
		}
		start, ok1 := parseUCIInt(cfg[base+"start"], defaultPoolStart)
		limit, ok2 := parseUCIInt(cfg[base+"limit"], defaultPoolLimit)
		ones, _ := s.network.Mask.Size()
		netw, _ := ip4Uint(s.network.IP)
		if !ok1 || !ok2 || limit == 0 || ones > 30 {
			return
		}
		last := netw | ^uint32(0)>>uint(ones) // broadcast
		last--                                // last usable host
		lo := uint64(netw) + uint64(start)
		if start == 0 {
			lo++ // the network address itself is never leased
		}
		hi := lo + uint64(limit) - 1
		if lo > uint64(last) {
			return
		}
		if hi > uint64(last) {
			hi = uint64(last)
		}
		s.poolLo, s.poolHi, s.hasPool = uint32(lo), uint32(hi), true
		s.PoolStart, s.PoolEnd = uintIP(uint32(lo)).String(), uintIP(uint32(hi)).String()
		return
	}
}

// ipamReservations lists the static DHCP host entries of a router's dhcp config. Names must
// be plain hostnames, MACs must parse, and an ip of "ignore" or anything that is not an IPv4
// literal means the entry reserves no address.
func ipamReservations(cfg uciConfig) []ipamReservation {
	var out []ipamReservation
	for _, sec := range uciSections(cfg, "dhcp", "host") {
		base := "dhcp." + sec + "."
		r := ipamReservation{Section: sec}
		if name := strings.TrimSpace(cfg[base+"name"]); leaseNamePattern.MatchString(name) {
			r.Name = name
		}
		for _, raw := range strings.Fields(cfg[base+"mac"]) {
			if mac, ok := normalizeMAC(raw); ok {
				r.MACs = append(r.MACs, mac)
			}
		}
		if ip := net.ParseIP(strings.TrimSpace(cfg[base+"ip"])); ip != nil && ip.To4() != nil {
			r.IP = ip.To4().String()
		}
		out = append(out, r)
	}
	return out
}

// ---- live observations -------------------------------------------------------------------

type ipamLease struct{ MAC, IP, Hostname string }
type ipamNeighbour struct {
	MAC, IP string
	Stale   bool // the kernel has not confirmed this entry lately; it may be history
}

// ipamObservation is what one device's latest client poll saw.
type ipamObservation struct {
	ObservedAt time.Time
	Leases     []ipamLease // only for DHCP hosts
	Neigh      []ipamNeighbour
}

// buildObservation keeps the lease table only when the device is a DHCP host: an access
// point has no authoritative lease file.
func buildObservation(t sideTables, dhcpHost bool, now time.Time) ipamObservation {
	obs := ipamObservation{ObservedAt: now}
	if dhcpHost {
		for mac, ip := range t.LeaseIPs {
			obs.Leases = append(obs.Leases, ipamLease{MAC: mac, IP: ip, Hostname: t.LeaseNames[mac]})
		}
		sort.Slice(obs.Leases, func(i, j int) bool { return obs.Leases[i].MAC < obs.Leases[j].MAC })
		if len(obs.Leases) > ipamObsMax {
			obs.Leases = obs.Leases[:ipamObsMax]
		}
	}
	for mac, ip := range t.Neigh {
		obs.Neigh = append(obs.Neigh, ipamNeighbour{MAC: mac, IP: ip, Stale: t.Stale[mac]})
	}
	sort.Slice(obs.Neigh, func(i, j int) bool { return obs.Neigh[i].MAC < obs.Neigh[j].MAC })
	if len(obs.Neigh) > ipamObsMax {
		obs.Neigh = obs.Neigh[:ipamObsMax]
	}
	return obs
}

// ipamObsMaxAge: polls run every 1 to 10 minutes, so a poll older than this is from a device
// that stopped answering. Its leases and neighbours are no longer trusted for the view.
const ipamObsMaxAge = 30 * time.Minute

func ipamObsStale(o ipamObservation, now time.Time) bool {
	return now.Sub(o.ObservedAt) > ipamObsMaxAge
}

// ipamObservations is the in-memory cache, per device ID. It is lost on restart.
type ipamObservations struct {
	mu   sync.Mutex
	byID map[string]ipamObservation
}

func (c *ipamObservations) set(deviceID string, obs ipamObservation) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byID == nil {
		c.byID = map[string]ipamObservation{}
	}
	c.byID[deviceID] = obs // slices are never modified after this point
}

// others returns every cached observation except one device's.
func (c *ipamObservations) others(deviceID string) []*ipamObservation {
	c.mu.Lock()
	defer c.mu.Unlock()
	ids := make([]string, 0, len(c.byID))
	for id := range c.byID {
		if id != deviceID {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	out := make([]*ipamObservation, 0, len(ids))
	for _, id := range ids {
		o := c.byID[id]
		out = append(out, &o)
	}
	return out
}

func (c *ipamObservations) get(deviceID string) (ipamObservation, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	obs, ok := c.byID[deviceID]
	return obs, ok
}

// leaseState reports whether a MAC has a lease in the latest fresh poll. checked is false
// when no poll with leases is available, so a missing lease is not mistaken for evidence.
func (c *ipamObservations) leaseState(mac string, now time.Time) (checked, known bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, obs := range c.byID {
		if ipamObsStale(obs, now) || len(obs.Leases) == 0 {
			continue
		}
		checked = true
		for _, lease := range obs.Leases {
			if strings.EqualFold(lease.MAC, mac) {
				return true, true
			}
		}
	}
	return checked, false
}

// ---- the merged view ---------------------------------------------------------------------

type ipamRouterInput struct {
	DeviceID, Name string
	CapturedAt     *time.Time
	Cfg            uciConfig // nil when there is no usable snapshot
	Obs            *ipamObservation
}

// ipamObsInput is a live observation from any device (routers and access points alike).
type ipamObsInput struct {
	DeviceID, Name string
	Obs            ipamObservation
}

type ipamManagedInput struct{ DeviceID, Name, Address string }

type ipamInputs struct {
	Routers      []ipamRouterInput // devices marked as DHCP host
	Observations []ipamObsInput
	Managed      []ipamManagedInput
	// APSubnets are the LAN subnets of access points in AP-only mode. They replace the
	// DHCP host snapshot as the source of subnets; no lease is invented.
	APSubnets []ipamSubnet
	// ImportedNames maps an address to a name from an imported lease file (AO7). It is a
	// name source only.
	ImportedNames map[string]string
	// NetworkMode is router or ap_only (AO3). It changes wording and rules, never data.
	NetworkMode string
	Notes       map[string]ipamNoteRequest // label and note by canonical address (phase I4)
	// Attachments is the stored wired place by full MAC (C8): "Plugged into <device>, port <p>"
	// or "Behind <switch>, port unknown".
	Attachments map[string]string
	// Places is where each device (full MAC) connects over Wi-Fi, from the stored client record.
	Places map[string]ipamPlace
	Now    time.Time // zero means time.Now(); set by tests
}

type ipamAddress struct {
	IP       string     `json:"ip"`
	Hostname string     `json:"hostname"`
	MACHint  string     `json:"mac_hint"`
	MACHints []string   `json:"mac_hints,omitempty"`
	Sources  []string   `json:"sources"`
	SeenOn   []string   `json:"seen_on"`
	LastSeen *time.Time `json:"last_seen"`
	Subnet   string     `json:"subnet"`
	InPool   bool       `json:"in_pool"`
	Label    string     `json:"label,omitempty"` // I4, visible to every role
	Note     string     `json:"note,omitempty"`
	FixedIP  bool       `json:"fixed_ip"` // heuristic, see docs/addresses.md (phase I2b)
	// Vendor and Type are the maker and device-type marks, the same ones the Wi-Fi client list
	// shows (the icons next to the name).
	Vendor string `json:"vendor,omitempty"`
	Type   string `json:"type,omitempty"`
	// DeviceGuess says in plain words what the device probably is (from the MAC's maker), and
	// NameSuggestion offers a name for a row that has none. Hints only; see ipam_device_guess.go.
	DeviceGuess    string `json:"device_guess,omitempty"`
	NameSuggestion string `json:"name_suggestion,omitempty"`
	// MACs holds the full MAC addresses of the row. Administrators only: the reservation form
	// shows them so the device can be recognised and named. Everyone else gets hints only.
	MACs []string `json:"macs,omitempty"`
	// ReservationDeviceID is the DHCP host that holds a reservation for this address. It is
	// sent to administrators only, who may change reservations (phase I3).
	ReservationDeviceID string `json:"reservation_device_id,omitempty"`
	// ManagedDeviceID is the enrolled device (not a DHCP host) whose management address this is.
	// It offers the one-click reservation, which reads the MAC from the store, so it works with
	// client tracking off. Administrators only.
	ManagedDeviceID string `json:"managed_device_id,omitempty"`
	// MACNames holds each MAC's own name in MACHints order, set only while two devices claim the
	// address, because the row Hostname is one name for the whole row. Empty string: unnamed.
	MACNames []string `json:"mac_names,omitempty"`
	// MACVendors is each of those MACs' own maker, in the same order.
	MACVendors []string `json:"mac_vendors,omitempty"`
	// Attachment is where a wired client is plugged in, from the connections store (C8). Empty
	// for Wi-Fi and unseen clients.
	Attachment string `json:"attachment,omitempty"`
}

type ipamRouterStatus struct {
	DeviceID           string     `json:"device_id"`
	Name               string     `json:"name"`
	SnapshotCapturedAt *time.Time `json:"snapshot_captured_at"`
	PolledAt           *time.Time `json:"polled_at"`
	HasLeases          bool       `json:"has_leases"`
}

type ipamView struct {
	Subnets   []ipamSubnet       `json:"subnets"`
	Addresses []ipamAddress      `json:"addresses"`
	Routers   []ipamRouterStatus `json:"routers"`
	Conflicts []ipamConflict     `json:"conflicts"`
	Notes     []string           `json:"notes"`
	// NetworkMode is router or ap_only (AO3). In AP-only mode the page says addresses are
	// seen on the network, not leased, and lease-based rules are off.
	NetworkMode string `json:"network_mode"`
	// LiveAsOf is the newest poll behind the live data. LiveStale is true when that poll is
	// older than ipamObsMaxAge (for example just after a restart): the page shows "as of".
	LiveAsOf    *time.Time `json:"live_as_of"`
	LiveStale   bool       `json:"live_stale"`
	WolUnlocked bool       `json:"wol_unlocked,omitempty"`
}

type ipamRow struct {
	ipamAddress
	num          uint32
	sources      map[string]bool
	macs         map[string]bool
	seenOn       map[string]bool
	resName      string
	leaseName    string
	macNames     map[string]string // per MAC: the lease name, or a one-MAC reservation's name
	importedName string
	managedName  string

	// Inputs for conflict detection (ipam_conflicts.go); never serialised.
	liveMACs  map[string]bool // MACs seen in a lease or neighbour table for this address
	leaseMACs map[string]bool // the subset of liveMACs that holds a DHCP lease here
	res       []ipamRowRes    // every reservation for this address
	leased    bool
	resDev    string // DHCP host holding the first reservation for this address
}

func (r *ipamRow) setMACName(mac, name string) {
	name = strings.TrimSpace(name)
	if mac == "" || name == "" || name == "*" {
		return
	}
	if r.macNames == nil {
		r.macNames = map[string]string{}
	}
	if r.macNames[mac] == "" {
		r.macNames[mac] = name
	}
}

// ipamRowRes is one DHCP host entry that reserves a row's address.
type ipamRowRes struct {
	Dev, Section, Name string
	MACs               []string
}

// buildIPAMView merges snapshots, live observations and inventory into one address list.
// Rows carry masked hints plus the full MACs; ipamForRole strips the full ones for everyone
// but administrators.
func buildIPAMView(in ipamInputs) ipamView {
	v := ipamView{Subnets: []ipamSubnet{}, Addresses: []ipamAddress{}, Routers: []ipamRouterStatus{}, Conflicts: []ipamConflict{}, Notes: []string{}, WolUnlocked: wolUnlocked}
	v.NetworkMode = in.NetworkMode
	if v.NetworkMode == "" {
		v.NetworkMode = "router"
	}
	v.Subnets = append(v.Subnets, in.APSubnets...)
	if v.NetworkMode == "ap_only" {
		v.Notes = append(v.Notes, "Your main router is not managed by OpenManage. Addresses are seen on the network, not leased; reservation rules are off.")
	}
	rows := map[uint32]*ipamRow{}
	row := func(ip string) *ipamRow {
		n, ok := ip4Uint(net.ParseIP(ip))
		if !ok {
			return nil
		}
		r := rows[n]
		if r == nil {
			r = &ipamRow{num: n, sources: map[string]bool{}, macs: map[string]bool{}, liveMACs: map[string]bool{}, leaseMACs: map[string]bool{}, seenOn: map[string]bool{}}
			r.IP = uintIP(n).String()
			rows[n] = r
		}
		return r
	}
	touch := func(r *ipamRow, t time.Time) {
		if r.LastSeen == nil || t.After(*r.LastSeen) {
			tt := t
			r.LastSeen = &tt
		}
	}

	missingSnapshot, anyLive := false, false
	var allRes []ipamReservation
	polledRouters := map[string]bool{}
	for _, rt := range in.Routers {
		st := ipamRouterStatus{DeviceID: rt.DeviceID, Name: rt.Name, SnapshotCapturedAt: rt.CapturedAt}
		if rt.Obs != nil {
			t := rt.Obs.ObservedAt
			st.PolledAt, st.HasLeases = &t, len(rt.Obs.Leases) > 0
		}
		v.Routers = append(v.Routers, st)
		if rt.Obs != nil {
			polledRouters[rt.DeviceID] = true
		}
		if rt.Cfg == nil {
			missingSnapshot = true
			continue
		}
		for _, s := range ipamSubnets(rt.Cfg) {
			s.DeviceID, s.DeviceName = rt.DeviceID, rt.Name
			v.Subnets = append(v.Subnets, s)
		}
		for _, res := range ipamReservations(rt.Cfg) {
			if res.IP == "" {
				continue
			}
			r := row(res.IP)
			if r == nil {
				continue
			}
			res.dev = rt.DeviceID
			allRes = append(allRes, res)
			r.res = append(r.res, ipamRowRes{Dev: rt.DeviceID, Section: res.Section, Name: res.Name, MACs: res.MACs})
			if r.resDev == "" {
				r.resDev = rt.DeviceID
			}
			r.sources[ipamSourceReservation] = true
			r.seenOn[rt.Name] = true
			if r.resName == "" {
				r.resName = res.Name
			}
			for _, mac := range res.MACs {
				r.macs[mac] = true
				if len(res.MACs) == 1 && res.Name != "" {
					r.setMACName(mac, res.Name)
				}
			}
		}
	}
	leaseMACs := map[string]bool{}
	for _, o := range in.Observations {
		if !o.Obs.ObservedAt.IsZero() {
			anyLive = true
			if t := o.Obs.ObservedAt; v.LiveAsOf == nil || t.After(*v.LiveAsOf) {
				v.LiveAsOf = &t
			}
		}
		for _, l := range o.Obs.Leases {
			if r := row(l.IP); r != nil {
				r.sources[ipamSourceLease] = true
				r.seenOn[o.Name] = true
				r.macs[l.MAC] = true
				r.liveMACs[l.MAC] = true
				r.leaseMACs[l.MAC] = true
				r.leased = true
				leaseMACs[l.MAC] = true
				if r.leaseName == "" {
					r.leaseName = l.Hostname
				}
				r.setMACName(l.MAC, l.Hostname)
				touch(r, o.Obs.ObservedAt)
			}
		}
		for _, n := range o.Obs.Neigh {
			if r := row(n.IP); r != nil {
				r.sources[ipamSourceNeighbour] = true
				r.seenOn[o.Name] = true
				r.macs[n.MAC] = true
				r.liveMACs[n.MAC] = true
				touch(r, o.Obs.ObservedAt)
			}
		}
	}
	dropMovedStaleClaims(rows, in.Observations)
	isRouterDevice := map[string]bool{}
	for _, rt := range in.Routers {
		isRouterDevice[rt.DeviceID] = true
	}
	for _, m := range in.Managed {
		if r := row(m.Address); r != nil {
			r.sources[ipamSourceManaged] = true
			if r.ManagedDeviceID == "" && !isRouterDevice[m.DeviceID] {
				r.ManagedDeviceID = m.DeviceID
			}
			if r.managedName == "" {
				r.managedName = m.Name
			}
		}
	}

	for ip, n := range in.Notes {
		if r := row(ip); r != nil {
			r.sources[ipamSourceNote] = true
			r.Label, r.Note = n.Label, n.Note
		}
	}

	sort.SliceStable(v.Subnets, func(i, j int) bool {
		a, _ := ip4Uint(v.Subnets[i].network.IP)
		b, _ := ip4Uint(v.Subnets[j].network.IP)
		return a < b
	})
	// Imported lease names (AO7) fill a row that has no better name. They are a name
	// source only: no lease, no reservation and no fixed-IP flag is invented. They are
	// used only in AP-only mode; router mode reads its own leases.
	if in.NetworkMode == "ap_only" {
		for _, r := range rows {
			if name := in.ImportedNames[r.IP]; name != "" {
				r.importedName = name
				r.sources[ipamSourceImported] = true
			}
		}
	}
	order := make([]*ipamRow, 0, len(rows))
	for _, r := range rows {
		order = append(order, r)
	}
	sort.Slice(order, func(i, j int) bool { return order[i].num < order[j].num })
	subnetOf := map[uint32]*ipamSubnet{}
	for _, r := range order {
		a := r.ipamAddress
		switch {
		case r.resName != "":
			a.Hostname = r.resName
		case r.leaseName != "":
			a.Hostname = r.leaseName
		case r.importedName != "":
			a.Hostname = r.importedName
		default:
			a.Hostname = r.managedName
		}
		macs := make([]string, 0, len(r.macs))
		for m := range r.macs {
			macs = append(macs, m)
		}
		sort.Strings(macs)
		a.MACs = macs
		for _, m := range macs {
			a.MACHints = append(a.MACHints, maskMAC(m))
			if a.Attachment == "" {
				a.Attachment = in.Attachments[m]
			}
		}
		if len(a.MACHints) > 0 {
			a.MACHint = a.MACHints[0]
		}
		if len(a.MACHints) < 2 {
			a.MACHints = nil
		} else if rowMACConflict(r) {
			// Two devices share this address: the single row name belongs to one of them. Give
			// each MAC its own name (empty when nothing names it), in MACHints order.
			a.MACNames = make([]string, len(macs))
			for i, m := range macs {
				a.MACNames[i] = r.macNames[m]
			}
		}
		a.Sources = []string{}
		for _, s := range ipamSourceOrder {
			if r.sources[s] {
				a.Sources = append(a.Sources, s)
			}
		}
		a.SeenOn = []string{}
		for n := range r.seenOn {
			a.SeenOn = append(a.SeenOn, n)
		}
		sort.Strings(a.SeenOn)
		bestOnes := -1
		for i := range v.Subnets {
			s := &v.Subnets[i]
			if ones, _ := s.network.Mask.Size(); s.network.Contains(uintIP(r.num)) && ones > bestOnes {
				bestOnes, a.Subnet = ones, s.CIDR
				subnetOf[r.num] = s
			}
			if s.hasPool && r.num >= s.poolLo && r.num <= s.poolHi {
				a.InPool = true
			}
		}
		a.ReservationDeviceID = r.resDev
		r.ipamAddress = a
		v.Addresses = append(v.Addresses, a)
	}
	suggestIPAMNames(v.Addresses)
	v.Conflicts = detectIPAMConflicts(order, subnetOf, allRes, leaseMACs, polledRouters, v.Subnets)
	planIPAMFixes(v.Conflicts, order, subnetOf, allRes)
	attachIPAMHolders(v.Conflicts, v.Addresses, in.Places, in.Attachments)
	for i, r := range order {
		v.Addresses[i].FixedIP = r.FixedIP
	}

	if len(in.Routers) == 0 && v.NetworkMode != "ap_only" {
		v.Notes = append(v.Notes, "No device is marked as the DHCP host, so subnets, reservations and leases are not available. Mark the router that runs DHCP as the DHCP host.")
	}
	if missingSnapshot {
		v.Notes = append(v.Notes, "A DHCP host has no saved configuration snapshot yet. Capture a configuration snapshot to see its subnets and reservations.")
	}
	if !anyLive {
		v.Notes = append(v.Notes, "No live lease data yet. Turn on client tracking in the monitoring settings. The last poll is kept, so the page is filled again after a restart.")
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	if v.LiveAsOf != nil && now.Sub(*v.LiveAsOf) > ipamObsMaxAge {
		v.LiveStale = true
	}
	return v
}

// suggestIPAMNames fills in the device guess of every row and, for rows without a name, a
// name to offer that no other row uses.
func suggestIPAMNames(rows []ipamAddress) {
	taken := map[string]bool{}
	for _, a := range rows {
		taken[strings.ToLower(a.Hostname)] = true
	}
	for i := range rows {
		a := &rows[i]
		markIPAMRow(a)
		name := ""
		for _, m := range a.MACs {
			if g, n := deviceGuess(m); g != "" && (a.DeviceGuess == "" || n != "") {
				a.DeviceGuess, name = g, n // a real maker beats a private-address guess
			}
			if name != "" {
				break
			}
		}
		if a.Hostname != "" || name == "" {
			continue
		}
		for n, try := 2, name; ; n++ {
			if !taken[try] {
				a.NameSuggestion, taken[try] = try, true
				break
			}
			try = name + "-" + strconv.Itoa(n)
		}
	}
}

// markIPAMRow sets the maker and type marks of one row. The reservation or lease name wins
// over the user's note label for the guesses, and the address prefix wins over any name.
func markIPAMRow(a *ipamAddress) {
	name := a.Hostname
	if name == "" {
		name = a.Label
	}
	a.Type = classifyClientType(name)
	if len(a.MACNames) > 0 {
		a.MACVendors = make([]string, len(a.MACNames))
		for i, n := range a.MACNames {
			a.MACVendors[i] = vendorForClient(n, a.MACs[i])
		}
	}
	for _, m := range a.MACs {
		if a.Vendor = ouiVendor(m); a.Vendor != "" {
			return
		}
	}
	a.Vendor = vendorFromName(name)
}

// ipamForRole applies per-role visibility. MACs are masked for everyone; hostnames come
// from clients and are hidden from read-only users. Anything but admin and operator is
// treated as read-only. Full MACs and the guided fixes go to administrators only.
func ipamForRole(v ipamView, role string) ipamView {
	out := v
	out.Addresses = make([]ipamAddress, len(v.Addresses))
	seeMACs, seeNames := canDo(role, "ipam_see_macs"), canDo(role, "ipam_see_names")
	if !seeMACs || !seeNames {
		out.Conflicts = make([]ipamConflict, len(v.Conflicts))
		for i, c := range v.Conflicts {
			if !seeMACs {
				c.Fix = nil // the guided fix is a reservation change: administrators only
				c.MACs = nil
			}
			switch {
			case !seeNames:
				c.Holders = nil // names come from clients: hidden from read-only users
			case !seeMACs:
				hs := append([]ipamHolder(nil), c.Holders...)
				for j := range hs {
					hs[j].DeviceID = "" // the enrolled-device link is for administrators
				}
				c.Holders = hs
			}
			out.Conflicts[i] = c
		}
	}
	for i, a := range v.Addresses {
		if !canDo(role, "ipam_see_macs") {
			a.ReservationDeviceID = ""
			a.ManagedDeviceID = ""
			a.MACs = nil
		}
		if !canDo(role, "ipam_see_names") {
			a.Hostname, a.MACNames, a.MACVendors = "", nil, nil
			a.DeviceGuess, a.NameSuggestion = "", "" // naming hints are for people who can see names
			a.Type, a.Vendor = "", ""                // a name can hint at both: keep only the prefix maker
			if len(v.Addresses[i].MACs) > 0 {
				a.Vendor = ouiVendor(v.Addresses[i].MACs[0])
			}
		}
		out.Addresses[i] = a
	}
	return out
}

// listIPAM serves GET /api/ipam. It decrypts stored snapshots of DHCP hosts but contacts no
// device, writes nothing and logs no addresses, names or snapshot text.
func (a *app) listIPAM(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_i_p_a_m") {
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	v, ok := a.loadIPAMView(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, ipamForRole(v, user.Role))
}

// loadIPAMView gathers the inputs and builds the unfiltered view. On failure it has already
// written the error response.
func (a *app) loadIPAMView(w http.ResponseWriter, r *http.Request) (ipamView, bool) {
	in, status, msg := a.loadIPAMInputs(r.Context())
	if status != 0 {
		writeError(w, status, msg)
		return ipamView{}, false
	}
	return buildIPAMView(in), true
}

// loadIPAMInputs reads the devices, the latest snapshot of each DHCP host and the in-memory
// observations. A non-zero status carries a message that is safe to show.
func (a *app) loadIPAMInputs(ctx context.Context) (ipamInputs, int, string) {
	var in ipamInputs
	if mode, err := a.networkMode(ctx); err == nil {
		in.NetworkMode = mode.Mode
	} else {
		in.NetworkMode = "router"
	}
	key, err := encryptionKey()
	if err != nil {
		return in, http.StatusServiceUnavailable, "server encryption key is not configured"
	}
	notes, nerr := a.loadIPAMNotes(ctx)
	if nerr != nil {
		return in, http.StatusInternalServerError, "could not load notes"
	}
	in.Notes = notes
	in.ImportedNames = map[string]string{}
	if apOnlyUnlocked && in.NetworkMode == "ap_only" {
		if irows, ierr := a.db.Query(ctx, `SELECT ip, hostname FROM imported_leases WHERE hostname <> ''`); ierr == nil {
			for irows.Next() {
				var ip, name string
				if irows.Scan(&ip, &name) == nil {
					in.ImportedNames[ip] = name
				}
			}
			if err := irows.Err(); err != nil {
				log.Printf("ipam imported leases: %v", err)
			}
			irows.Close()
		}
	}
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, d.address, d.dhcp_host FROM devices d ORDER BY d.name, d.id`)
	if err != nil {
		return in, http.StatusInternalServerError, "could not load devices"
	}
	type devRow struct {
		id, name, address string
		dhcpHost          bool
	}
	var devs []devRow
	var routerIDs []string
	for rows.Next() {
		var d devRow
		if err := rows.Scan(&d.id, &d.name, &d.address, &d.dhcpHost); err != nil {
			rows.Close()
			return in, http.StatusInternalServerError, "could not read devices"
		}
		devs = append(devs, d)
		if d.dhcpHost {
			routerIDs = append(routerIDs, d.id)
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return in, http.StatusInternalServerError, "could not read devices"
	}
	configs, status, msg := a.loadStateConfigs(ctx, routerIDs)
	if status != 0 {
		return in, status, msg
	}
	seenAPSubnet := map[string]bool{}
	for _, d := range devs {
		in.Managed = append(in.Managed, ipamManagedInput{DeviceID: d.id, Name: d.name, Address: d.address})
		obs, hasObs := a.ipamObs.get(d.id)
		if hasObs && ipamObsStale(obs, time.Now()) {
			hasObs = false // an old poll must not keep showing conflicts that are already fixed
		}
		if hasObs {
			in.Observations = append(in.Observations, ipamObsInput{DeviceID: d.id, Name: d.name, Obs: obs})
		}
		if !d.dhcpHost {
			if in.NetworkMode == "ap_only" {
				if cfg, _, found, err := a.latestSnapshotConfig(ctx, d.id); err == nil && found {
					s, ok := apLANSubnet(cfg, d.id, d.name)
					if !ok {
						// A DHCP-client AP has no static LAN address; its managed /24 is the
						// subnet it was given.
						if cidr := apDHCPSubnet(cfg, d.address); cidr != "" {
							if _, n, err := net.ParseCIDR(cidr); err == nil {
								s, ok = ipamSubnet{DeviceID: d.id, DeviceName: d.name, Interface: "lan", CIDR: cidr, network: n}, true
							}
						}
					}
					if ok && !seenAPSubnet[s.CIDR] {
						seenAPSubnet[s.CIDR] = true
						in.APSubnets = append(in.APSubnets, s)
					}
				}
			}
			continue
		}
		rt := ipamRouterInput{DeviceID: d.id, Name: d.name}
		if hasObs {
			rt.Obs = &obs
		}
		if sc, ok := configs[d.id]; ok {
			captured := sc.CapturedAt
			rt.CapturedAt = &captured
			rt.Cfg = sc.Cfg
		}
		in.Routers = append(in.Routers, rt)
	}
	// A wired client's place (C8). MACs come from the same live rows and reservations the view
	// already shows; only the keyed hash reaches the store. A failure here must not blank the
	// whole address list: the page simply shows no place.
	atts, aerr := a.loadClientAttachments(ctx)
	if aerr != nil {
		log.Printf("ipam: stored wired places could not be read")
		atts = map[string]clientAttachment{}
	}
	in.Attachments = map[string]string{}
	// A Wi-Fi client's place: the stored client record, no new poll. A failure only drops the
	// place from the finding cards.
	in.Places = map[string]ipamPlace{}
	wifiByID := map[string]wifiClientView{}
	if wcs, werr := a.loadWifiClients(ctx); werr == nil {
		for _, c := range wcs {
			wifiByID[c.ID] = c
		}
	}
	apName := map[string]string{}
	for _, d := range devs {
		apName[d.id] = d.name
	}
	addMAC := func(mac string) {
		if mac == "" {
			return
		}
		if c, ok := wifiByID[hex.EncodeToString(clientKey(key, mac))]; ok {
			in.Places[mac] = wifiPlace(c, apName[c.DeviceID])
		}
		if t := atts[hex.EncodeToString(clientKey(key, mac))]; t.Text != "" {
			in.Attachments[mac] = t.Text
		}
	}
	for _, o := range in.Observations {
		for _, l := range o.Obs.Leases {
			addMAC(l.MAC)
		}
		for _, n := range o.Obs.Neigh {
			addMAC(n.MAC)
		}
	}
	for _, sc := range configs {
		for _, r := range ipamReservations(sc.Cfg) {
			for _, mac := range r.MACs {
				addMAC(mac)
			}
		}
	}
	return in, 0, ""
}

// forget drops a deleted device's observations, so its old leases stop showing in the
// address list and conflict checks.
func (c *ipamObservations) forget(deviceID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.byID, deviceID)
}

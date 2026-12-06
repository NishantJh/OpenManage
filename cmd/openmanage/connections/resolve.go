// Package connections decides what is plugged into what from what the polls saw
// (docs/connections.md section 2, slices C0-C2). It is pure: no database, no SSH and no
// clock of its own, so the resolver rules can be tested as a table.
//
// Callers pass one observation per enrolled device (ports, forwarding table, the MAC the
// device reported, the port the user confirmed) plus the user-set confirmed links. Resolve
// returns one row per node: confirmed rows are copied through (a contradiction turns the state
// into "conflict", never the user's answer), inferred and unknown rows come from the
// forwarding evidence. A declared switch arrives as a confirmed switch row, so no switch list
// is needed here.
package connections

import (
	"sort"
	"strings"
	"time"
)

// Node kinds, media and states are the same closed vocabularies the store uses
// (network_links in docs/connections.md section 2).
const (
	KindDevice   = "device"
	KindSwitch   = "switch"
	KindClient   = "client"
	KindInternet = "internet"

	MediumCable        = "cable"
	MediumWifiBackhaul = "wifi_backhaul"
	MediumWifi         = "wifi"

	StateConfirmed = "confirmed"
	StateInferred  = "inferred"
	StateConflict  = "conflict"
	StateUnknown   = "unknown"

	// PortWifi also comes from the fixed port read. The other kinds (ethernet, conduit,
	// bridge) all count as cable.
	PortWifi = "wifi"

	// SourceFDB is the resolver's own evidence. A confirmed row keeps its user source.
	SourceFDB    = "fdb"
	SourceWiring = "wiring"
	// SourceProbe is a forwarding table read right after an active port probe (C3p). It is
	// fresh, direct evidence, but it is still an inferring source, never a user answer.
	SourceProbe = "probe"
	// SourceLLDP is a direct Layer-2 neighbour report from lldpd (lldpcli).
	SourceLLDP = "lldp"
)

// DefaultStaleAfter keeps a device's forwarding table usable for as long as evidence rows
// are kept (7 days). Older evidence is ignored: a confirmed link is kept, a guess is not.
const DefaultStaleAfter = 7 * 24 * time.Hour

// Confidence steps. Users see words (docs/connections.md section 3), not these numbers.
const (
	ConfidenceConfirmed          = 100
	ConfidenceBothSides          = 85 // parent sees the child and the child sees the router
	ConfidenceSwitchPortUnknown  = 60 // the segment's switch is known, its port is not
	ConfidenceClient             = 55
	ConfidenceOneSide            = 50 // one forwarding table only
	ConfidenceBestGuess          = 40 // no observer, only the child's own uplink
	ConfidenceConflict           = 25
	ConfidenceSharedPortNoSwitch = 20 // several devices share a port, no switch named
)

// Device is one enrolled device as the polls saw it.
type Device struct {
	ID   string
	Name string
	// Role is "router" for the LAN gateway. Every other role is a device below it.
	Role string
	// MAC is the management MAC from the router-first neighbour tables. Empty when unknown.
	MAC string
	// Ports maps a bridge port to its kind (ethernet, conduit, bridge, wifi).
	Ports map[string]string
	// FDB maps a MAC (any case) to the port it was learned on.
	FDB map[string]string
	// ReadAt is when this observation was read. Zero means "just read" (tests, live reads).
	ReadAt time.Time
	// Source is where the forwarding rows came from: "fdb" for a passive poll (the default)
	// or "probe" after an active port probe. It never overrides a user-set link.
	Source string
}

// Client is an enrolled wired client (keyed hash as ID). Wi-Fi clients stay in
// wifi_client_state and are not part of this input.
type Client struct {
	ID  string
	MAC string
}

// Link is one uplink row. Ports are port names, never numbers OpenManage invents.
type Link struct {
	ChildKind  string
	ChildID    string
	ChildPort  string
	ParentKind string
	ParentID   string
	ParentPort string
	Medium     string
	State      string
	Confidence int
	Source     string
}

// Input is one snapshot. Now and StaleAfter exist for the stale-evidence test; production
// passes time.Now and leaves StaleAfter at its default.
type Input struct {
	Devices    []Device
	Clients    []Client
	Confirmed  []Link
	Now        time.Time
	StaleAfter time.Duration
}

// observed is one candidate parent: a device's forwarding table learned a MAC on a port.
type observed struct {
	parent Device
	port   string
	wifi   bool
}

// Resolve applies rules 1-7 of docs/connections.md section 2 and returns every link, sorted
// by child kind then id, so the store can upsert a stable list.
func Resolve(in Input) []Link {
	now := in.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	staleAfter := in.StaleAfter
	if staleAfter <= 0 {
		staleAfter = DefaultStaleAfter
	}

	// Rule 1: the device MAC comes from the neighbour tables (router first, resolved by the
	// caller); here it is simply part of the device. Devices are sorted so output is stable.
	devices := make([]Device, len(in.Devices))
	for i, d := range in.Devices {
		devices[i] = normalizeDevice(d)
	}
	sort.SliceStable(devices, func(i, j int) bool {
		if devices[i].Name != devices[j].Name {
			return devices[i].Name < devices[j].Name
		}
		return devices[i].ID < devices[j].ID
	})
	impliedTop := impliedTopID(devices, in.Confirmed, now.Add(-staleAfter))
	byID := make(map[string]Device, len(devices))
	var router *Device
	for i := range devices {
		if devices[i].ID == impliedTop {
			devices[i].Role = "router"
		}
		d := devices[i]
		byID[d.ID] = d
		if router == nil && d.Role == "router" {
			r := d
			router = &r
		}
	}
	routerMAC := ""
	if router != nil {
		routerMAC = router.MAC
	}
	fresh := make(map[string]bool, len(devices))
	for _, d := range devices {
		fresh[d.ID] = d.ReadAt.IsZero() || !d.ReadAt.Before(now.Add(-staleAfter))
	}

	// Rule 2: the port a device reaches the LAN through. A confirmed child_port wins, then
	// the port where the device learned the router's MAC. One lone cable is the last resort
	// (an AP with one port), matching the old topology rule.
	confirmedPort := map[string]string{}
	for _, l := range in.Confirmed {
		if l.ChildPort != "" {
			confirmedPort[key(l.ChildKind, l.ChildID)] = l.ChildPort
		}
	}
	uplink := map[string]string{}
	uplinkWifi := map[string]bool{}
	observedUplink := map[string]string{}
	for _, d := range devices {
		if d.Role == "router" {
			continue
		}
		if fresh[d.ID] {
			port, wifi := uplinkPort(d, confirmedPort[key(KindDevice, d.ID)], routerMAC)
			uplink[d.ID] = port
			uplinkWifi[d.ID] = wifi
			obsPort, _ := uplinkPort(d, "", routerMAC)
			observedUplink[d.ID] = obsPort
		} else if cp := confirmedPort[key(KindDevice, d.ID)]; cp != "" {
			uplink[d.ID] = cp
			uplinkWifi[d.ID] = d.Ports[cp] == PortWifi
		}
	}

	// Rule 3: a parent is a device that learned the child's MAC on a port that is not its own
	// uplink. Several candidates form a chain; the lowest one wins. Freshness is required on
	// the observer p, not on the child x, so an offline/stale child still gets a one-sided link
	// when a fresh observer above sees its MAC.
	deviceCandidates := map[string][]observed{}
	for _, x := range devices {
		if x.Role == "router" || x.MAC == "" {
			continue
		}
		for _, p := range devices {
			if p.ID == x.ID || !fresh[p.ID] {
				continue
			}
			port, ok := p.FDB[x.MAC]
			if !ok {
				continue
			}
			if p.Role != "router" && p.Ports[port] != PortWifi {
				up := uplink[p.ID]
				if up == "" || up == port {
					continue // unknown uplink, or learned from above: proves nothing
				}
			}
			if p.Ports[port] == PortWifi && fresh[x.ID] && meshMirror(x, p, uplink[x.ID]) {
				// A two-node Wi-Fi mesh pair sees each other on its wireless uplink. Accepting
				// both directions would make a cycle (each behind the other); accept neither and
				// fall back to the router, where the missing BSSID read (section 7) will settle it.
				continue
			}
			deviceCandidates[x.ID] = append(deviceCandidates[x.ID], observed{parent: p, port: port, wifi: p.Ports[port] == PortWifi})
		}
	}
	chosen := map[string]observed{}
	for id, cands := range deviceCandidates {
		chosen[id] = lowest(cands, byID, uplink)
	}

	// Rule 5 needs two facts: a confirmed switch on a parent port, and how many devices sit
	// on that port.
	switchAt := map[string]string{}
	for _, l := range in.Confirmed {
		if l.ChildKind == KindSwitch && l.ParentKind == KindDevice && l.ParentPort != "" {
			switchAt[key(l.ParentID, l.ParentPort)] = l.ChildID
		}
	}
	portDevices := map[string]int{}
	for _, o := range chosen {
		portDevices[key(o.parent.ID, o.port)]++
	}

	confirmed := map[string]Link{}
	for _, l := range in.Confirmed {
		confirmed[key(l.ChildKind, l.ChildID)] = l
	}

	var out []Link
	// Rule 3/4/5: every non-router device gets the parent the forwarding evidence shows. A
	// confirmed row is never replaced by a guess.
	for _, x := range devices {
		if x.Role == "router" {
			continue
		}
		if _, ok := confirmed[key(KindDevice, x.ID)]; ok {
			continue
		}
		o, ok := chosen[x.ID]
		if !ok {
			// Nobody above saw this device. Its own fresh uplink says it is on the LAN, but not
			// which port: a best guess under the router, ask later.
			if !fresh[x.ID] || router == nil || uplink[x.ID] == "" {
				continue
			}
			medium := MediumCable
			if uplinkWifi[x.ID] {
				medium = MediumWifiBackhaul
			}
			out = append(out, Link{
				ChildKind: KindDevice, ChildID: x.ID, ChildPort: uplink[x.ID],
				ParentKind: KindDevice, ParentID: router.ID, Medium: medium,
				State: StateInferred, Confidence: ConfidenceBestGuess, Source: evidenceSource(x),
			})
			continue
		}
		k := key(o.parent.ID, o.port)
		switch {
		case switchAt[k] != "":
			out = append(out, Link{
				ChildKind: KindDevice, ChildID: x.ID, ChildPort: uplink[x.ID],
				ParentKind: KindSwitch, ParentID: switchAt[k], ParentPort: "", Medium: MediumCable,
				State: StateInferred, Confidence: ConfidenceSwitchPortUnknown, Source: evidenceSource(o.parent),
			})
		case portDevices[k] >= 2:
			// Several enrolled devices on one port: a switch is certainly there, but nobody
			// named it. Keep the observable port and mark it unknown so an ask card can fire.
			out = append(out, Link{
				ChildKind: KindDevice, ChildID: x.ID, ChildPort: uplink[x.ID],
				ParentKind: KindDevice, ParentID: o.parent.ID, ParentPort: o.port, Medium: MediumCable,
				State: StateUnknown, Confidence: ConfidenceSharedPortNoSwitch, Source: evidenceSource(o.parent),
			})
		default:
			medium, confidence := MediumCable, ConfidenceOneSide
			if o.wifi {
				medium = MediumWifiBackhaul
			}
			if fresh[x.ID] && bothSidesAgree(x, uplink[x.ID], routerMAC) {
				confidence = ConfidenceBothSides
			}
			out = append(out, Link{
				ChildKind: KindDevice, ChildID: x.ID, ChildPort: uplink[x.ID],
				ParentKind: KindDevice, ParentID: o.parent.ID, ParentPort: o.port, Medium: medium,
				State: StateInferred, Confidence: confidence, Source: evidenceSource(o.parent),
			})
		}
	}

	// Rule 7: a wired client is plugged into the lowest device that learned its MAC on a
	// non-uplink port. A shared port means "behind that switch, port unknown".
	clientChosen := map[string]observed{}
	clientPorts := map[string]int{}
	for _, c := range in.Clients {
		if c.MAC == "" {
			continue
		}
		mac := strings.ToLower(c.MAC)
		var cands []observed
		for _, p := range devices {
			if !fresh[p.ID] {
				continue
			}
			port, ok := p.FDB[mac]
			if !ok {
				continue
			}
			if p.Role != "router" && p.Ports[port] != PortWifi {
				up := uplink[p.ID]
				if up == "" || up == port {
					continue
				}
			}
			cands = append(cands, observed{parent: p, port: port, wifi: p.Ports[port] == PortWifi})
		}
		if len(cands) == 0 {
			continue
		}
		win := lowest(cands, byID, uplink)
		clientChosen[c.ID] = win
		clientPorts[key(win.parent.ID, win.port)]++
	}
	clientIDs := make([]string, 0, len(clientChosen))
	for id := range clientChosen {
		clientIDs = append(clientIDs, id)
	}
	sort.Strings(clientIDs)
	for _, id := range clientIDs {
		if _, ok := confirmed[key(KindClient, id)]; ok {
			continue
		}
		o := clientChosen[id]
		k := key(o.parent.ID, o.port)
		switch {
		case switchAt[k] != "":
			out = append(out, Link{
				ChildKind: KindClient, ChildID: id,
				ParentKind: KindSwitch, ParentID: switchAt[k], ParentPort: "", Medium: MediumCable,
				State: StateInferred, Confidence: ConfidenceSwitchPortUnknown, Source: evidenceSource(o.parent),
			})
		case portDevices[k]+clientPorts[k] >= 2:
			out = append(out, Link{
				ChildKind: KindClient, ChildID: id,
				ParentKind: KindDevice, ParentID: o.parent.ID, ParentPort: o.port, Medium: MediumCable,
				State: StateUnknown, Confidence: ConfidenceSharedPortNoSwitch, Source: evidenceSource(o.parent),
			})
		default:
			medium := MediumCable
			if o.wifi {
				medium = MediumWifi
			}
			out = append(out, Link{
				ChildKind: KindClient, ChildID: id,
				ParentKind: KindDevice, ParentID: o.parent.ID, ParentPort: o.port, Medium: medium,
				State: StateInferred, Confidence: ConfidenceClient, Source: evidenceSource(o.parent),
			})
		}
	}

	// Rule 6: confirmed always wins. A contradiction between fresh evidence and a confirmed
	// row becomes "conflict" on that row (the user's parent and ports stay); it never
	// silently rewrites the answer and it never creates a second row for the same child.
	for _, l := range in.Confirmed {
		l.State, l.Confidence = StateConfirmed, ConfidenceConfirmed
		if l.Source == "" {
			l.Source = SourceWiring
		}
		switch l.ChildKind {
		case KindDevice:
			if o, ok := chosen[l.ChildID]; ok && contradicts(l, o, switchAt, confirmed, fresh[l.ChildID], observedUplink[l.ChildID]) {
				l.State, l.Confidence = StateConflict, ConfidenceConflict
			}
		case KindClient:
			if o, ok := clientChosen[l.ChildID]; ok && contradicts(l, o, switchAt, confirmed, false, "") {
				l.State, l.Confidence = StateConflict, ConfidenceConflict
			}
		}
		out = append(out, l)
	}

	if impliedTop != "" {
		// The top was chosen by this resolver, not named by the user: never claim more than a
		// one-sided sighting, so the Connections ask card stays reachable.
		for i := range out {
			if out[i].State != StateConfirmed && out[i].ParentID == impliedTop && out[i].Confidence > ConfidenceOneSide {
				out[i].Confidence = ConfidenceOneSide
			}
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ChildKind != out[j].ChildKind {
			return out[i].ChildKind < out[j].ChildKind
		}
		return out[i].ChildID < out[j].ChildID
	})
	return out
}

// impliedTopID picks the top device when no enrolled device has the router role (a lab or an
// access-point-only network enrolled without the gateway). Without it no device has a known
// uplink and no link is ever written (lab 2026-12-03, after #932). The device whose
// forwarding table is largest sees the most of the LAN; ties go to the first by name and id,
// so the answer is stable. Only devices with a fresh, non-empty forwarding table count, so two
// devices that saw nothing never imply a top. A device the user confirmed as a child is never
// the top. Returns
// "" when a router exists or fewer than two devices exist.
func impliedTopID(devices []Device, confirmed []Link, staleBefore time.Time) string {
	if len(devices) < 2 {
		return ""
	}
	child := map[string]bool{}
	for _, l := range confirmed {
		if l.ChildKind == KindDevice {
			child[l.ChildID] = true
		}
	}
	best := -1
	for i, d := range devices {
		if d.Role == "router" {
			return ""
		}
		if child[d.ID] || len(d.FDB) == 0 || (!d.ReadAt.IsZero() && d.ReadAt.Before(staleBefore)) {
			continue // no fresh forwarding evidence: nothing to rank
		}
		if best < 0 || len(d.FDB) > len(devices[best].FDB) {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return devices[best].ID
}

// evidenceSource names where an observation came from. A poll leaves Source empty and is
// "fdb"; the active port probe sets "probe".
func evidenceSource(d Device) string {
	if d.Source == "" {
		return SourceFDB
	}
	return d.Source
}

// normalizeDevice lower-cases MAC keys so forwarding rows and neighbour tables compare
// without depending on the device's own case.
func normalizeDevice(d Device) Device {
	d.MAC = strings.ToLower(strings.TrimSpace(d.MAC))
	fdb := make(map[string]string, len(d.FDB))
	for mac, port := range d.FDB {
		fdb[strings.ToLower(mac)] = port
	}
	d.FDB = fdb
	ports := make(map[string]string, len(d.Ports))
	for name, kind := range d.Ports {
		ports[name] = kind
	}
	d.Ports = ports
	return d
}

// uplinkPort applies rule 2. wifi reports whether that port is a wireless interface.
func uplinkPort(d Device, confirmed, routerMAC string) (string, bool) {
	if confirmed != "" {
		return confirmed, d.Ports[confirmed] == PortWifi
	}
	if routerMAC != "" {
		if port, ok := d.FDB[routerMAC]; ok {
			return port, d.Ports[port] == PortWifi
		}
	}
	cabled := ""
	for name, kind := range d.Ports {
		if kind != "ethernet" && kind != "conduit" {
			continue
		}
		if cabled != "" {
			return "", false // several cables: cannot tell which one faces the LAN
		}
		cabled = name
	}
	return cabled, false
}

// lowest picks the deepest candidate independently of slice order: each candidate is scored by
// how many other candidates it sees on a non-uplink port (0 = deepest). Ties break by
// non-router over router, then smaller forwarding table, then device ID.
func lowest(cands []observed, byID map[string]Device, uplink map[string]string) observed {
	seesCount := func(idx int) int {
		dev := byID[cands[idx].parent.ID]
		n := 0
		for j := range cands {
			if j == idx {
				continue
			}
			other := byID[cands[j].parent.ID]
			if other.MAC == "" {
				continue
			}
			port, ok := dev.FDB[other.MAC]
			if !ok {
				continue
			}
			if dev.Role != "router" && dev.Ports[port] != PortWifi {
				up := uplink[dev.ID]
				if up == "" || up == port {
					continue
				}
			}
			n++
		}
		return n
	}
	bestIdx := 0
	bestSees := seesCount(0)
	for i := 1; i < len(cands); i++ {
		s := seesCount(i)
		if s != bestSees {
			if s < bestSees {
				bestIdx, bestSees = i, s
			}
			continue
		}
		bestDev, cDev := byID[cands[bestIdx].parent.ID], byID[cands[i].parent.ID]
		if (bestDev.Role == "router") != (cDev.Role == "router") {
			if cDev.Role != "router" {
				bestIdx, bestSees = i, s
			}
			continue
		}
		if len(cDev.FDB) != len(bestDev.FDB) {
			if len(cDev.FDB) < len(bestDev.FDB) {
				bestIdx, bestSees = i, s
			}
			continue
		}
		if cDev.ID < bestDev.ID {
			bestIdx, bestSees = i, s
		}
	}
	return cands[bestIdx]
}

// bothSidesAgree reports rule 3 from the child's side too: the child learned the router's MAC
// on exactly the port it uses as its uplink. A single-cable fallback (no router MAC in the
// child's table) is only one side of the evidence and stays a lower-confidence guess.
func bothSidesAgree(x Device, uplink, routerMAC string) bool {
	if uplink == "" || routerMAC == "" {
		return false
	}
	port, ok := x.FDB[routerMAC]
	return ok && port == uplink
}

// meshMirror reports whether p is the device x already reaches on x's wireless uplink. Two
// mesh nodes see each other on their wireless uplinks; that edge is not a hierarchy, so the
// resolver rejects both directions instead of making a cycle. The missing BSSID read
// (docs/connections.md section 7) will name the root later.
func meshMirror(x, p Device, uplink string) bool {
	if uplink == "" || x.Ports[uplink] != PortWifi || p.MAC == "" {
		return false
	}
	port, ok := x.FDB[p.MAC]
	return ok && port == uplink
}

// contradicts reports whether fresh evidence disagrees with a confirmed row. A confirmed
// link with no current evidence is not a contradiction: the device may simply be offline.
// A fresh child whose observed uplink port disagrees with a confirmed ChildPort is a conflict.
// For a switch parent, if no switch is named on the observed port we still check whether the
// confirmed switch itself has a known device parent/port that disagrees with the observed one.
func contradicts(l Link, o observed, switchAt map[string]string, confirmed map[string]Link, childFresh bool, childObsUplink string) bool {
	if childFresh && l.ChildPort != "" && childObsUplink != "" && !strings.EqualFold(l.ChildPort, childObsUplink) {
		return true
	}
	switch l.ParentKind {
	case KindDevice:
		if o.parent.ID != l.ParentID {
			return true
		}
		if switchAt[key(o.parent.ID, o.port)] != "" {
			return true // the user said direct, the evidence says through a switch
		}
		if l.ParentPort != "" && o.port != "" && !strings.EqualFold(l.ParentPort, o.port) {
			return true
		}
		return false
	case KindSwitch:
		observed := switchAt[key(o.parent.ID, o.port)]
		if observed == "" {
			if swDev, swPort, ok := switchRootDevice(confirmed, l.ParentID); ok {
				if swDev != o.parent.ID {
					return true
				}
				if swPort != "" && o.port != "" && !strings.EqualFold(swPort, o.port) {
					return true
				}
			}
			return false // no switch named on the observed port and switch parent not contradictory
		}
		if observed == l.ParentID {
			return false
		}
		// The user's switch may sit below the observed switch (a chain); that still fits the
		// same cable. A sibling or higher switch does not.
		return !switchBelow(confirmed, l.ParentID, observed)
	case KindInternet:
		return true
	}
	return false
}

// switchRootDevice walks confirmed switch links upward to find the device and port a switch
// ultimately attaches to.
func switchRootDevice(confirmed map[string]Link, switchID string) (deviceID, port string, ok bool) {
	id := switchID
	for i := 0; i < 64; i++ {
		l, found := confirmed[key(KindSwitch, id)]
		if !found {
			return "", "", false
		}
		if l.ParentKind == KindDevice {
			return l.ParentID, l.ParentPort, true
		}
		if l.ParentKind != KindSwitch || l.ParentID == "" || l.ParentID == id {
			return "", "", false
		}
		id = l.ParentID
	}
	return "", "", false
}

// switchBelow walks the user's confirmed switch chain from childID upward and reports whether
// it reaches ancestorID. A depth bound stops a bad row from looping.
func switchBelow(confirmed map[string]Link, childID, ancestorID string) bool {
	id := childID
	for i := 0; i < 64; i++ {
		if id == ancestorID {
			return true
		}
		l, ok := confirmed[key(KindSwitch, id)]
		if !ok || l.ParentKind != KindSwitch {
			return false
		}
		id = l.ParentID
	}
	return false
}

func key(a, b string) string { return a + "\x00" + b }

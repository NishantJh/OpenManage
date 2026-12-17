package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// "Check my DHCP" (plan.md Section 11): a read-only review of one DHCP host's reservations.
// It returns one card per problem, each with plain words and a recommended fix that the page
// sends, one card at a time, through the normal reservation preview, apply and rollback
// workflow. Nothing here contacts a device or writes anything. Cards carry the UCI section id
// and IP, never a full MAC.

const (
	checkDuplicateIP   = "duplicate_ip"
	checkDuplicateMAC  = "duplicate_mac"
	checkOutsideLAN    = "outside_lan"
	checkNoName        = "no_name"
	checkDuplicateName = "duplicate_name"
	checkRoleMismatch  = "role_mismatch"
	checkInPool        = "in_pool"
	checkStale         = "stale"

	checkDefaultStaleDays = 60
	checkMinStaleDays     = 7
	checkMaxStaleDays     = 730
	checkMaxCards         = 60
)

// dhcpCheckFix is a request for POST /api/devices/{id}/dhcp-reservations/preview. For an edit
// the MAC list is omitted, which keeps the reservation's current MACs.
type dhcpCheckFix struct {
	Label   string `json:"label"`
	Op      string `json:"op"`
	Section string `json:"section"`
	IP      string `json:"ip,omitempty"`
	Name    string `json:"name,omitempty"`
	// TargetIP, TargetMAC and TargetName name an entry made by hand (LuCI), whose section id
	// is a position (@host[n]) the preview refuses; they replace Section for such an entry.
	TargetIP   string `json:"target_ip,omitempty"`
	TargetMAC  string `json:"target_mac,omitempty"`
	TargetName string `json:"target_name,omitempty"`
	// NeedsName is true when the page must ask for the name before previewing.
	NeedsName bool `json:"needs_name,omitempty"`
}

type dhcpCheckCard struct {
	Kind    string `json:"kind"`
	Key     string `json:"key"` // UCI section id (or target address) this card is about
	Title   string `json:"title"`
	Message string `json:"message"`
	IP      string `json:"ip"`
	// Holders say which device sits at IP and where it connects (ipam_holders.go).
	Holders []ipamHolder   `json:"holders,omitempty"`
	Fixes   []dhcpCheckFix `json:"fixes"` // first is the recommended one; empty means advice only
}

type dhcpCheckInput struct {
	Router    ipamRouterInput
	View      ipamView
	Roles     []planRole
	Tags      map[string]string    // keyed digest of a MAC -> role name
	Key       []byte               // encryption key, for tag and last-seen digests
	Seen      map[string]time.Time // last seen by macSeenKey
	TrackedAt *time.Time           // when last-seen tracking began
	Live      map[string]bool      // MACs live right now on any device
	Hostnames map[string]string    // MAC -> lease hostname
	StaleDays int                  // 0 turns the stale check off
	Now       time.Time
}

func resLabel(r ipamReservation) string {
	if r.Name != "" {
		return r.Name + " (" + r.IP + ")"
	}
	return r.IP
}

func removeFix(r ipamReservation, label string) dhcpCheckFix {
	return dhcpCheckFix{Label: label, Op: reservationOpRemove, Section: r.Section}
}

// reservationUnseen reports whether none of the reservation's devices has been seen for days
// days. A device with no record counts as unseen only once tracking itself is that old.
func reservationUnseen(r ipamReservation, key []byte, seen map[string]time.Time, live map[string]bool, trackedAt *time.Time, days int, now time.Time) bool {
	if days <= 0 || trackedAt == nil || len(r.MACs) == 0 {
		return false
	}
	limit := now.Add(-time.Duration(days) * 24 * time.Hour)
	trackedLong := !trackedAt.After(limit)
	for _, m := range r.MACs {
		if live[m] {
			return false
		}
		if t, ok := seen[macSeenKey(key, m)]; ok {
			if t.After(limit) {
				return false
			}
		} else if !trackedLong {
			return false // no record, and tracking is too young to know
		}
	}
	return true
}

func lastOctetName(name, ip string) string {
	i := strings.LastIndex(ip, ".")
	cand := name + "-" + ip[i+1:]
	if len(cand) > 60 {
		cand = name[:60-len(ip[i+1:])-1] + "-" + ip[i+1:]
	}
	return cand
}

// buildDHCPCheck reviews the reservations of in.Router. Order: problems that break things
// first, then naming, then address placement, then stale devices.
func buildDHCPCheck(in dhcpCheckInput) []dhcpCheckCard {
	cards := []dhcpCheckCard{}
	rt := in.Router
	if rt.Cfg == nil {
		return cards
	}
	var subnets []ipamSubnet
	for _, s := range in.View.Subnets {
		if s.DeviceID == rt.DeviceID {
			subnets = append(subnets, s)
		}
	}
	var res []ipamReservation
	for _, r := range ipamReservations(rt.Cfg) {
		if r.IP != "" {
			res = append(res, r)
		}
	}
	work := in.View // addresses already proposed in this check are not offered twice
	work.Addresses = append([]ipamAddress(nil), in.View.Addresses...)
	flagged := map[string]bool{} // sections that already have a card
	add := func(c dhcpCheckCard, sections ...string) {
		cards = append(cards, c)
		for _, s := range sections {
			flagged[s] = true
		}
	}
	subnetOf := func(ip string) *ipamSubnet {
		p := net.ParseIP(ip)
		for i := range subnets {
			if subnets[i].network != nil && subnets[i].network.Contains(p) {
				return &subnets[i]
			}
		}
		return nil
	}
	freeIn := func(cidr, from, to string) string {
		ip, _, errMsg := ipamFreeAddress(work, cidr, from, to)
		if errMsg != "" || ip == "" {
			return ""
		}
		work.Addresses = append(work.Addresses, ipamAddress{IP: ip})
		return ip
	}

	// 1. The same address reserved twice.
	byIP := map[string][]ipamReservation{}
	for _, r := range res {
		byIP[r.IP] = append(byIP[r.IP], r)
	}
	ips := make([]string, 0, len(byIP))
	for ip, g := range byIP {
		if len(g) >= 2 {
			ips = append(ips, ip)
		}
	}
	sort.Slice(ips, func(i, j int) bool { return ipSortKey(ips[i]) < ipSortKey(ips[j]) })
	for _, ip := range ips {
		g := byIP[ip]
		c := dhcpCheckCard{Kind: checkDuplicateIP, IP: ip, Title: "Two devices share " + ip,
			Message: "Two reservations give " + ip + " to different devices, so only one of them gets it. Keep the one you want and remove the other."}
		var secs []string
		for _, r := range g {
			c.Fixes = append(c.Fixes, removeFix(r, "Remove "+resLabel(r)))
			secs = append(secs, r.Section)
		}
		add(c, secs...)
	}

	// 2. One device reserved twice.
	byMAC := map[string][]ipamReservation{}
	for _, r := range res {
		seen := map[string]bool{}
		for _, m := range r.MACs {
			if !seen[m] {
				seen[m] = true
				byMAC[m] = append(byMAC[m], r)
			}
		}
	}
	macs := make([]string, 0, len(byMAC))
	for m, g := range byMAC {
		if len(g) >= 2 {
			macs = append(macs, m)
		}
	}
	sort.Strings(macs)
	for _, m := range macs {
		g := byMAC[m]
		covered := true
		for _, r := range g {
			covered = covered && flagged[r.Section]
		}
		if covered {
			continue
		}
		c := dhcpCheckCard{Kind: checkDuplicateMAC, IP: g[0].IP, Title: "One device has more than one address",
			Message: "The same device (" + maskMAC(m) + ") is reserved more than once. It can only use one address. Keep the one you want and remove the others."}
		var secs []string
		for _, r := range g {
			c.Fixes = append(c.Fixes, removeFix(r, "Remove "+resLabel(r)))
			secs = append(secs, r.Section)
		}
		add(c, secs...)
	}

	// 3. Address outside every network of this device.
	if len(subnets) > 0 {
		for _, r := range res {
			if flagged[r.Section] || subnetOf(r.IP) != nil {
				continue
			}
			add(dhcpCheckCard{Kind: checkOutsideLAN, IP: r.IP, Title: resLabel(r) + " is outside your network",
				Message: r.IP + " is not in any network this device serves, so the reservation does nothing. Removing it is safe.",
				Fixes:   []dhcpCheckFix{removeFix(r, "Remove it")}}, r.Section)
		}
	}

	// Not seen for a long time. Found before naming so a dead device is not renamed first, but
	// listed last.
	staleCards := []dhcpCheckCard{}
	if in.StaleDays > 0 && in.TrackedAt != nil {
		for _, r := range res {
			if flagged[r.Section] || !reservationUnseen(r, in.Key, in.Seen, in.Live, in.TrackedAt, in.StaleDays, in.Now) {
				continue
			}
			staleCards = append(staleCards, dhcpCheckCard{Kind: checkStale, IP: r.IP, Title: resLabel(r) + " has not been seen for " + strconv.Itoa(in.StaleDays) + " days",
				Message: "This device has not been on the network for at least " + strconv.Itoa(in.StaleDays) + " days. If it is gone for good, removing the reservation frees " + r.IP + ". If you still own it, skip.",
				Fixes:   []dhcpCheckFix{removeFix(r, "Remove it")}})
			flagged[r.Section] = true
		}
	}

	// 4. Reservations without a name.
	taken := map[string]bool{}
	for _, r := range res {
		if r.Name != "" {
			taken[strings.ToLower(r.Name)] = true
		}
	}
	for _, r := range res {
		if r.Name != "" || flagged[r.Section] {
			continue
		}
		name := ""
		for _, m := range r.MACs {
			if h := in.Hostnames[m]; leaseNamePattern.MatchString(h) && !taken[strings.ToLower(h)] {
				name = h
				break
			}
		}
		fix := dhcpCheckFix{Label: "Give it a name", Op: reservationOpEdit, Section: r.Section, IP: r.IP, NeedsName: true}
		msg := r.IP + " has no name. Names make the list easy to read. Type one to continue."
		if name != "" {
			taken[strings.ToLower(name)] = true
			fix = dhcpCheckFix{Label: "Name it " + name, Op: reservationOpEdit, Section: r.Section, IP: r.IP, Name: name}
			msg = r.IP + " has no name. The device calls itself " + name + ", so that is the suggested name."
		}
		add(dhcpCheckCard{Kind: checkNoName, IP: r.IP, Title: r.IP + " has no name", Message: msg, Fixes: []dhcpCheckFix{fix}})
	}

	// 5. The same name on more than one reservation.
	byName := map[string][]ipamReservation{}
	for _, r := range res {
		if r.Name != "" {
			byName[strings.ToLower(r.Name)] = append(byName[strings.ToLower(r.Name)], r)
		}
	}
	names := make([]string, 0, len(byName))
	for n, g := range byName {
		if len(g) >= 2 {
			names = append(names, n)
		}
	}
	sort.Slice(names, func(i, j int) bool { return ipSortKey(byName[names[i]][0].IP) < ipSortKey(byName[names[j]][0].IP) })
	for _, n := range names {
		for _, r := range byName[n][1:] {
			if flagged[r.Section] {
				continue
			}
			nu := lastOctetName(r.Name, r.IP)
			add(dhcpCheckCard{Kind: checkDuplicateName, IP: r.IP, Title: "The name " + r.Name + " is used twice",
				Message: r.Name + " is on " + byName[n][0].IP + " and on " + r.IP + ". Two devices with one name get confusing. Suggested new name for the second: " + nu + ".",
				Fixes:   []dhcpCheckFix{{Label: "Rename it " + nu, Op: reservationOpEdit, Section: r.Section, IP: r.IP, Name: nu}}})
		}
	}

	// 6. Tagged device outside its role's address range.
	if len(in.Tags) > 0 {
		for _, r := range res {
			if flagged[r.Section] {
				continue
			}
			role := ""
			for _, m := range r.MACs {
				if name, ok := in.Tags[planTagDigest(in.Key, rt.DeviceID, m)]; ok {
					role = name
					break
				}
			}
			var pr *planRole
			for i := range in.Roles {
				if in.Roles[i].Name == role {
					pr = &in.Roles[i]
				}
			}
			cur := ipSortKey(r.IP)
			if pr == nil || (cur >= pr.lo && cur <= pr.hi) {
				continue
			}
			c := dhcpCheckCard{Kind: checkRoleMismatch, IP: r.IP, Title: resLabel(r) + " is outside its " + role + " range"}
			cidr := ""
			for _, s := range subnets {
				if s.network != nil && s.network.Contains(uintIP(pr.lo)) {
					cidr = s.CIDR
				}
			}
			if ip := freeIn(cidr, pr.Start, pr.End); cidr != "" && ip != "" {
				c.Message = "You marked this device as " + role + ", whose addresses are " + pr.Start + " to " + pr.End + ". It is on " + r.IP + ". Suggested move: " + ip + ". The device switches when it next renews, so you will be asked to confirm."
				c.Fixes = []dhcpCheckFix{{Label: "Move it to " + ip, Op: reservationOpEdit, Section: r.Section, IP: ip, Name: r.Name}}
			} else {
				c.Message = "You marked this device as " + role + ", whose addresses are " + pr.Start + " to " + pr.End + ", but it is on " + r.IP + " and no free address is left in that range. Free one up or widen the range."
			}
			add(c, r.Section)
		}
	}

	// 7. Reservation inside the DHCP pool.
	for _, r := range res {
		sn := subnetOf(r.IP)
		if flagged[r.Section] || sn == nil || !sn.hasPool {
			continue
		}
		if n := ipSortKey(r.IP); n < sn.poolLo || n > sn.poolHi {
			continue
		}
		c := dhcpCheckCard{Kind: checkInPool, IP: r.IP, Title: resLabel(r) + " is in the shared range",
			Message: r.IP + " is inside the range the router hands out to anyone (" + sn.PoolStart + " to " + sn.PoolEnd + "). It works, but it is easy to mix up."}
		if ip := freeIn(sn.CIDR, "", ""); ip != "" {
			c.Message += " Suggested move: " + ip + ". The device switches when it next renews, so you will be asked to confirm."
			c.Fixes = []dhcpCheckFix{{Label: "Move it to " + ip, Op: reservationOpEdit, Section: r.Section, IP: ip, Name: r.Name}}
		}
		add(c, r.Section)
	}

	cards = append(cards, staleCards...)
	if len(cards) > checkMaxCards {
		cards = cards[:checkMaxCards]
	}
	targetAnonymousFixes(cards, res)
	assignDHCPCheckKeys(cards)
	return cards
}

// dhcpFixKey names one fix target: the real UCI section id, or the target address of an
// anonymous (LuCI) entry the preview cannot address by section.
func dhcpFixKey(f dhcpCheckFix) string {
	if f.Section != "" {
		return f.Section
	}
	return "ip:" + f.TargetIP
}

// assignDHCPCheckKeys keys every card by its whole sorted fix set, so cards whose fix sets
// overlap ({A,B}, {A}, {B}) do not share a queue item or a Skip choice (P10). The key is
// bounded because it also travels in the queue item id.
func assignDHCPCheckKeys(cards []dhcpCheckCard) {
	for i := range cards {
		if len(cards[i].Fixes) == 0 {
			cards[i].Key = ""
			continue
		}
		keys := make([]string, 0, len(cards[i].Fixes))
		for _, f := range cards[i].Fixes {
			keys = append(keys, dhcpFixKey(f))
		}
		sort.Strings(keys)
		cards[i].Key = boundedKey(keys)
	}
}

// boundedKey joins short names with commas. A long set becomes a short digest so a queue item
// id stays well under the 300 character limit of a saved Skip choice.
func boundedKey(parts []string) string {
	joined := strings.Join(parts, ",")
	if len(joined) <= 160 {
		return joined
	}
	sum := sha256.Sum256([]byte(joined))
	return "sha256:" + hex.EncodeToString(sum[:12])
}

// targetAnonymousFixes rewrites fixes that name an anonymous host entry by position
// (@host[n]) to name it by its values, which is how the preview finds such entries.
func targetAnonymousFixes(cards []dhcpCheckCard, res []ipamReservation) {
	bySection := map[string]ipamReservation{}
	for _, r := range res {
		bySection[r.Section] = r
	}
	for i := range cards {
		for j := range cards[i].Fixes {
			f := &cards[i].Fixes[j]
			r, ok := bySection[f.Section]
			if !strings.HasPrefix(f.Section, "@") || !ok || r.IP == "" || len(r.MACs) == 0 {
				continue
			}
			f.Section, f.TargetIP, f.TargetMAC, f.TargetName = "", r.IP, r.MACs[0], r.Name
		}
	}
}

// getDHCPCheck serves GET /api/devices/{id}/dhcp-check?stale_days=N (administrators only).
func (a *app) getDHCPCheck(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_d_h_c_p_check") {
		return
	}
	days := checkDefaultStaleDays
	if raw := r.URL.Query().Get("stale_days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || (n != 0 && (n < checkMinStaleDays || n > checkMaxStaleDays)) {
			writeError(w, http.StatusBadRequest, "stale_days must be 0 (off) or between "+strconv.Itoa(checkMinStaleDays)+" and "+strconv.Itoa(checkMaxStaleDays))
			return
		}
		days = n
	}
	ctx := r.Context()
	in, status, msg := a.loadIPAMInputs(ctx)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	id := r.PathValue("id")
	var rt *ipamRouterInput
	for i := range in.Routers {
		if in.Routers[i].DeviceID == id {
			rt = &in.Routers[i]
		}
	}
	if rt == nil || rt.Cfg == nil {
		writeError(w, http.StatusConflict, "this device is not a DHCP host with a saved snapshot yet")
		return
	}
	cards, tracked, status, msg := a.dhcpCheckFor(ctx, in, *rt, days)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cards": cards, "stale_days": days, "stale_ready": tracked != nil && !tracked.After(time.Now().Add(-time.Duration(days)*24*time.Hour))})
}

// dhcpCheckFor builds the "Check my DHCP" cards of one DHCP host from the store. A non-zero
// status carries a message that is safe to show. Shared by GET .../dhcp-check and the single
// "Check my addresses" queue (ipam_queue.go).
func (a *app) dhcpCheckFor(ctx context.Context, in ipamInputs, rt ipamRouterInput, days int) ([]dhcpCheckCard, *time.Time, int, string) {
	key, err := encryptionKey()
	if err != nil {
		return nil, nil, http.StatusServiceUnavailable, "server encryption key is not configured"
	}
	id := rt.DeviceID
	roles, err := loadPlanRoles(ctx, a.db, id)
	if err != nil {
		return nil, nil, http.StatusInternalServerError, "could not load the address plan"
	}
	tags, err := a.loadPlanTags(ctx, id)
	if err != nil {
		return nil, nil, http.StatusInternalServerError, "could not load the address plan"
	}
	seen, tracked, err := a.loadMACsSeen(ctx)
	if err != nil {
		return nil, nil, http.StatusInternalServerError, "could not load last-seen data"
	}
	live, hostnames := map[string]bool{}, map[string]string{}
	for _, o := range in.Observations {
		for _, l := range o.Obs.Leases {
			live[l.MAC] = true
			if l.Hostname != "" {
				hostnames[l.MAC] = l.Hostname
			}
		}
		for _, n := range o.Obs.Neigh {
			live[n.MAC] = true
		}
	}
	view := buildIPAMView(in)
	cards := buildDHCPCheck(dhcpCheckInput{Router: rt, View: view, Roles: roles, Tags: tags, Key: key,
		Seen: seen, TrackedAt: tracked, Live: live, Hostnames: hostnames, StaleDays: days, Now: time.Now()})
	for i := range cards {
		if cards[i].IP != "" {
			cards[i].Holders = holdersAt([]string{cards[i].IP}, view.Addresses, in.Places, in.Attachments)
		}
	}
	return cards, tracked, 0, ""
}

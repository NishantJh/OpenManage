package main

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// fixLab is a pretend router for the guided-fix logic tests: its live host entries, what the
// last poll saw, and nothing else. A fix option is run exactly as the server would run it:
// request -> validate -> planReservation -> the host list changes -> the view is rebuilt.
type fixLab struct {
	t     *testing.T
	hosts []dhcpHost
	anon  map[string]bool // sections the snapshot shows without a name (made in LuCI)
	obs   ipamObservation
	added int
}

const (
	labStable  = "b8:27:eb:00:00:01" // a real (vendor) MAC
	labStable2 = "dc:a6:32:00:00:02"
	labPrivate = "46:11:22:00:00:03" // a random private MAC
	labTwinA   = "00:11:32:00:00:0a" // same maker as labTwinB
	labTwinB   = "00:11:32:00:00:0b"
)

func newFixLab(t *testing.T) *fixLab {
	return &fixLab{t: t, anon: map[string]bool{}, obs: ipamObservation{ObservedAt: time.Now()}}
}

func (l *fixLab) host(section, name, ip string, macs ...string) *fixLab {
	l.hosts = append(l.hosts, dhcpHost{Section: section, dhcpHostValues: dhcpHostValues{Name: name, IP: ip, MACs: macs}})
	return l
}

func (l *fixLab) lease(mac, ip, name string) *fixLab {
	l.obs.Leases = append(l.obs.Leases, ipamLease{MAC: mac, IP: ip, Hostname: name})
	return l
}

func (l *fixLab) neigh(mac, ip string) *fixLab {
	l.obs.Neigh = append(l.obs.Neigh, ipamNeighbour{MAC: mac, IP: ip})
	return l
}

// gone drops a MAC from the live tables: the device left or took another address.
func (l *fixLab) gone(mac string) {
	var leases []ipamLease
	for _, x := range l.obs.Leases {
		if x.MAC != mac {
			leases = append(leases, x)
		}
	}
	var neigh []ipamNeighbour
	for _, x := range l.obs.Neigh {
		if x.MAC != mac {
			neigh = append(neigh, x)
		}
	}
	l.obs.Leases, l.obs.Neigh = leases, neigh
}

func (l *fixLab) cfgText() string {
	var b strings.Builder
	b.WriteString("package network\nconfig interface 'lan'\n\toption proto 'static'\n\toption ipaddr '192.168.1.1'\n\toption netmask '255.255.255.0'\n" +
		"package dhcp\nconfig dhcp 'lan'\n\toption interface 'lan'\n\toption start '100'\n\toption limit '50'\n")
	for _, h := range l.hosts {
		if l.anon[h.Section] {
			b.WriteString("config host\n")
		} else {
			b.WriteString("config host '" + h.Section + "'\n")
		}
		if h.Name != "" {
			b.WriteString("\toption name '" + h.Name + "'\n")
		}
		for _, m := range h.MACs {
			b.WriteString("\tlist mac '" + m + "'\n")
		}
		b.WriteString("\toption ip '" + h.IP + "'\n")
	}
	return b.String()
}

func (l *fixLab) view() ipamView {
	l.t.Helper()
	obs := l.obs
	return buildIPAMView(ipamInputs{
		Routers:      []ipamRouterInput{{DeviceID: "r1", Name: "main", Cfg: mustCfg(l.t, l.cfgText()), Obs: &obs}},
		Observations: []ipamObsInput{{DeviceID: "r1", Name: "main", Obs: obs}},
		Managed:      []ipamManagedInput{{DeviceID: "r1", Name: "main", Address: "192.168.1.1"}},
	})
}

// try previews an option the way the API does and returns the plan or the refusal.
func (l *fixLab) try(o ipamFixOption, name string) (reservationPlan, string) {
	l.t.Helper()
	if o.DeviceID != "r1" {
		return reservationPlan{}, "option names device " + o.DeviceID
	}
	req, msg := validateReservationRequest(o.request(name))
	if msg != "" {
		return reservationPlan{}, "invalid request: " + msg
	}
	obs := l.obs
	plan, perr := planReservation(req, l.hosts, ipamSubnets(mustCfg(l.t, l.cfgText())), &obs, "om_lab"+strconv.Itoa(l.added))
	if perr != nil {
		return plan, perr.Message
	}
	return plan, ""
}

// apply runs an option and changes the router's host list as the device would.
func (l *fixLab) apply(o ipamFixOption, name string) reservationPlan {
	l.t.Helper()
	plan, msg := l.try(o, name)
	if msg != "" {
		l.t.Fatalf("option %s (%s) was refused: %s", o.Key, o.Action, msg)
	}
	var out []dhcpHost
	for _, h := range l.hosts {
		switch {
		case h.Section != plan.Section:
			out = append(out, h)
		case plan.Op == reservationOpEdit:
			out = append(out, dhcpHost{Section: h.Section, dhcpHostValues: *plan.New})
		}
	}
	if plan.Op == reservationOpAdd {
		out = append(out, dhcpHost{Section: plan.Section, dhcpHostValues: *plan.New})
		l.added++
	}
	l.hosts = out
	return plan
}

func findConflict(v ipamView, kind, ip string) *ipamConflict {
	for i := range v.Conflicts {
		if v.Conflicts[i].Kind == kind && v.Conflicts[i].IP == ip {
			return &v.Conflicts[i]
		}
	}
	return nil
}

func (l *fixLab) conflict(kind, ip, cause string) *ipamConflict {
	l.t.Helper()
	c := findConflict(l.view(), kind, ip)
	if c == nil || c.Fix == nil {
		l.t.Fatalf("no %s with a fix for %s: %+v", kind, ip, l.view().Conflicts)
	}
	if c.Fix.Cause != cause {
		l.t.Fatalf("%s %s cause = %s, want %s", kind, ip, c.Fix.Cause, cause)
	}
	return c
}

func (l *fixLab) clear(kind, ip string) {
	l.t.Helper()
	if c := findConflict(l.view(), kind, ip); c != nil {
		l.t.Fatalf("%s for %s is still reported: %+v", kind, ip, c)
	}
}

func fixOption(t *testing.T, f *ipamFix, key string) ipamFixOption {
	t.Helper()
	for _, o := range f.Options {
		if o.Key == key {
			return o
		}
	}
	t.Fatalf("no option %q in %+v", key, f.Options)
	return ipamFixOption{}
}

// A phone's stale private MAC and a real device on one address: reserve it for the real one.
// The warning that stays must not offer a fix that fails, and clears when the phone leaves.
func TestFixPrivateVsStable(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).lease(labStable, "192.168.1.72", "pi").neigh(labPrivate, "192.168.1.72")
	c := l.conflict(conflictIPMultipleMACs, "192.168.1.72", fixPrivateVsStable)
	if c.Severity != severityProblem || len(c.Fix.Options) != 1 || c.Fix.Recommended != c.Fix.Options[0].Key {
		t.Fatalf("fix = %+v", c.Fix)
	}
	plan := l.apply(c.Fix.Options[0], "")
	if plan.Op != reservationOpAdd || plan.New.Name != "pi" || !sameStrings(plan.New.MACs, []string{labStable}) {
		t.Fatalf("plan = %+v new %+v", plan, plan.New)
	}
	if len(plan.ClientImpact) == 0 {
		t.Fatal("the other device on the address must be named as client impact")
	}
	// Still two devices there, but now it is reserved: a warning, not a problem.
	c = l.conflict(conflictIPMultipleMACs, "192.168.1.72", fixReservedOther)
	if c.Severity != severityWarning || c.Fix.Recommended != "" {
		t.Fatalf("after the fix: %+v fix %+v", c, c.Fix)
	}
	for _, o := range c.Fix.Options {
		if _, msg := l.try(o, ""); msg != "" {
			t.Fatalf("option %s offered after the fix is refused: %s", o.Key, msg)
		}
	}
	l.gone(labPrivate)
	l.clear(conflictIPMultipleMACs, "192.168.1.72")
}

// Cable and Wi-Fi of one machine: one reservation with both MACs ends the conflict at once.
func TestFixSameMakerClearsAtOnce(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).lease(labTwinA, "192.168.1.60", "nas").neigh(labTwinB, "192.168.1.60")
	c := l.conflict(conflictIPMultipleMACs, "192.168.1.60", fixSameMaker)
	plan := l.apply(fixOption(t, c.Fix, c.Fix.Recommended), "")
	if !sameStrings(plan.New.MACs, []string{labTwinA, labTwinB}) {
		t.Fatalf("macs = %v", plan.New.MACs)
	}
	l.clear(conflictIPMultipleMACs, "192.168.1.60")
}

func TestFixDifferentDevicesRecommendsLeaseHolder(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).neigh(labStable, "192.168.1.61").lease(labStable2, "192.168.1.61", "tv")
	c := l.conflict(conflictIPMultipleMACs, "192.168.1.61", fixDifferent)
	if len(c.Fix.Options) != 2 {
		t.Fatalf("options = %+v", c.Fix.Options)
	}
	rec := fixOption(t, c.Fix, c.Fix.Recommended)
	if !rec.Lease || rec.MACHints[0] != maskMAC(labStable2) || rec.Name != "tv" {
		t.Fatalf("recommended = %+v", rec)
	}
	for _, o := range c.Fix.Options { // every choice must preview
		if _, msg := l.try(o, ""); msg != "" {
			t.Fatalf("option %s refused: %s", o.Key, msg)
		}
	}
	// Pick the other one: the address goes to it, and the old holder is the one to move.
	for _, o := range c.Fix.Options {
		if o.Key != c.Fix.Recommended {
			if plan := l.apply(o, ""); !sameStrings(plan.New.MACs, []string{labStable}) || plan.New.Name != "" {
				t.Fatalf("plan.New = %+v", plan.New)
			}
		}
	}
	l.conflict(conflictIPMultipleMACs, "192.168.1.61", fixReservedOther)
	l.gone(labStable2)
	l.clear(conflictIPMultipleMACs, "192.168.1.61")
}

func TestFixNothingToDoCases(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).lease("46:00:00:00:00:01", "192.168.1.62", "phone").neigh("4a:00:00:00:00:02", "192.168.1.62")
	if c := l.conflict(conflictIPMultipleMACs, "192.168.1.62", fixPrivateOnly); len(c.Fix.Options) != 0 {
		t.Fatalf("private only: %+v", c.Fix)
	}
	// One claimant has a reservation elsewhere: it leaves when it renews.
	l = newFixLab(t).host("om_1", "tv", "192.168.1.20", labStable).lease(labStable, "192.168.1.63", "tv").neigh(labStable2, "192.168.1.63")
	if c := l.conflict(conflictIPMultipleMACs, "192.168.1.63", fixMoving); len(c.Fix.Options) != 0 {
		t.Fatalf("moving: %+v", c.Fix)
	}
	// Reserved, and the other device has its own reservation: nothing to hand over.
	l = newFixLab(t).host("om_1", "tv", "192.168.1.20", labStable).host("om_2", "nas", "192.168.1.21", labStable2).
		lease(labStable, "192.168.1.20", "tv").neigh(labStable2, "192.168.1.20")
	if c := l.conflict(conflictIPMultipleMACs, "192.168.1.20", fixReservedOther); len(c.Fix.Options) != 0 {
		t.Fatalf("reserved, other reserved elsewhere: %+v", c.Fix)
	}
}

// The reserved device is not there and another one is: leave it, or hand the address over.
func TestFixReservedOtherGive(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).host("cfg0a1b2c", "printer", "192.168.1.20", labStable).lease(labStable2, "192.168.1.20", "printer")
	l.anon["cfg0a1b2c"] = true // made in LuCI: only reachable by address
	c := l.conflict(conflictIPMultipleMACs, "192.168.1.20", fixReservedOther)
	if c.Severity != severityWarning || c.Fix.Recommended != "" || len(c.Fix.Options) != 1 {
		t.Fatalf("conflict = %+v fix %+v", c, c.Fix)
	}
	o := c.Fix.Options[0]
	if o.Action != fixActionGive || o.TargetIP != "192.168.1.20" || o.Section != "" {
		t.Fatalf("option = %+v", o)
	}
	if plan := l.apply(o, ""); !sameStrings(plan.New.MACs, []string{labStable2}) || plan.New.Name != "printer" {
		t.Fatalf("plan.New = %+v", plan.New)
	}
	l.clear(conflictIPMultipleMACs, "192.168.1.20")
}

// A reservation that lists both MACs of one machine is one owner, also with both live.
func TestReservedForBothLiveIsNoConflict(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).host("om_1", "nas", "192.168.1.40", labTwinA, labTwinB).lease(labTwinA, "192.168.1.40", "nas").neigh(labTwinB, "192.168.1.40")
	l.clear(conflictIPMultipleMACs, "192.168.1.40")
}

func TestFixTwoEntriesForOneAddress(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).host("om_1", "a", "192.168.1.30", labStable).host("om_2", "b", "192.168.1.30", labStable2).lease(labStable2, "192.168.1.30", "b")
	c := l.conflict(conflictIPMultipleMACs, "192.168.1.30", fixTwoEntries)
	if c.Severity != severityProblem || len(c.Fix.Options) != 2 {
		t.Fatalf("conflict = %+v fix %+v", c, c.Fix)
	}
	rec := fixOption(t, c.Fix, c.Fix.Recommended)
	if rec.Section != "om_1" || !rec.Live { // keep the live one: remove the other entry
		t.Fatalf("recommended = %+v", rec)
	}
	l.apply(rec, "")
	l.clear(conflictIPMultipleMACs, "192.168.1.30")
}

// Two host entries made by hand in LuCI (anonymous sections) for one address must get both
// choices too, and the live lease holder must be the default one to keep.
func TestFixTwoHandMadeEntriesForOneAddress(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).host("cfg0a1b2c", "a", "192.168.1.30", labStable).
		host("cfg0a1b2d", "b", "192.168.1.30", labStable2).
		lease(labStable2, "192.168.1.30", "b")
	l.anon["cfg0a1b2c"], l.anon["cfg0a1b2d"] = true, true
	c := l.conflict(conflictIPMultipleMACs, "192.168.1.30", fixTwoEntries)
	if len(c.Fix.Options) != 2 || c.Fix.Recommended == "" {
		t.Fatalf("fix = %+v", c.Fix)
	}
	rec := fixOption(t, c.Fix, c.Fix.Recommended)
	if rec.Section != "" || rec.TargetMAC != labStable || !rec.Live { // remove the entry with no live lease
		t.Fatalf("recommended = %+v", rec)
	}
	if _, msg := l.try(rec, ""); msg != "" {
		t.Fatalf("removal refused: %s", msg)
	}
	l.apply(rec, "")
	l.clear(conflictIPMultipleMACs, "192.168.1.30")
}

// Two hand-made entries listing the same MAC for the same address are two entries; remove one.
func TestFixSameMacTwoHandMadeEntries(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).host("cfg0a1b2c", "a", "192.168.1.30", labStable).
		host("cfg0a1b2d", "b", "192.168.1.30", labStable)
	l.anon["cfg0a1b2c"], l.anon["cfg0a1b2d"] = true, true
	c := l.conflict(conflictMACMultipleRes, "192.168.1.30", fixMACTwoEntries)
	if len(c.Fix.Options) != 2 {
		t.Fatalf("fix = %+v", c.Fix)
	}
	if _, msg := l.try(c.Fix.Options[0], ""); msg != "" {
		t.Fatalf("removal refused: %s", msg)
	}
}

func TestFixMACInTwoEntries(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).host("om_1", "old", "192.168.1.30", labStable).host("om_2", "new", "192.168.1.31", labStable).lease(labStable, "192.168.1.31", "new")
	c := l.conflict(conflictMACMultipleRes, "192.168.1.30", fixMACTwoEntries)
	rec := fixOption(t, c.Fix, c.Fix.Recommended)
	if rec.IP != "192.168.1.31" || rec.OtherIP != "192.168.1.30" || rec.Section != "om_1" {
		t.Fatalf("recommended = %+v", rec)
	}
	for _, o := range c.Fix.Options {
		if _, msg := l.try(o, ""); msg != "" {
			t.Fatalf("option %s refused: %s", o.Key, msg)
		}
	}
	l.apply(rec, "")
	l.clear(conflictMACMultipleRes, "192.168.1.30")
	// An entry that also holds another device's MAC is never offered for removal.
	l = newFixLab(t).host("om_1", "old", "192.168.1.30", labStable, labStable2).host("om_2", "new", "192.168.1.31", labStable)
	c = l.conflict(conflictMACMultipleRes, "192.168.1.30", fixMACTwoEntries)
	if len(c.Fix.Options) != 1 || c.Fix.Options[0].Section != "om_2" {
		t.Fatalf("options = %+v", c.Fix.Options)
	}
}

// Reserved at .50, still holding its old lease at .137: nothing to do.
func TestFixNameMoving(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).host("om_1", "tv", "192.168.1.50", labStable).lease(labStable, "192.168.1.137", "tv")
	if c := l.conflict(conflictDuplicateHostname, "192.168.1.50", fixNameMoving); len(c.Fix.Options) != 0 {
		t.Fatalf("fix = %+v", c.Fix)
	}
	l.gone(labStable)
	l.lease(labStable, "192.168.1.50", "tv")
	l.clear(conflictDuplicateHostname, "192.168.1.50")
}

// The reserved device came back with a new MAC and sits in the pool: add the MAC to its
// reservation, then it moves to the reserved address on renew.
func TestFixNameOtherMACMerge(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).host("om_1", "tv", "192.168.1.50", labStable).lease(labPrivate, "192.168.1.137", "tv")
	c := l.conflict(conflictDuplicateHostname, "192.168.1.50", fixNameOtherMAC)
	if c.Fix.Recommended != "merge" {
		t.Fatalf("fix = %+v", c.Fix)
	}
	for _, o := range c.Fix.Options {
		if _, msg := l.try(o, "tv-2"); msg != "" {
			t.Fatalf("option %s refused: %s", o.Key, msg)
		}
	}
	plan := l.apply(fixOption(t, c.Fix, "merge"), "")
	if !sameStrings(plan.New.MACs, []string{labPrivate, labStable}) || plan.New.IP != "192.168.1.50" || plan.New.Name != "tv" {
		t.Fatalf("plan.New = %+v", plan.New)
	}
	if len(plan.ClientImpact) == 0 {
		t.Fatal("moving the device to its reserved address needs the client-impact tickbox")
	}
	l.conflict(conflictDuplicateHostname, "192.168.1.50", fixNameMoving) // until it renews
	l.gone(labPrivate)
	l.lease(labPrivate, "192.168.1.50", "tv")
	if v := l.view(); len(v.Conflicts) != 0 {
		t.Fatalf("conflicts after the device moved: %+v", v.Conflicts)
	}
}

// Two real devices with one name: giving either its own name ends the warning.
func TestFixRenameEitherAddress(t *testing.T) {
	t.Parallel()
	for _, pick := range []string{"192.168.1.110", "192.168.1.111"} {
		l := newFixLab(t).lease(labStable, "192.168.1.110", "esp").lease(labStable2, "192.168.1.111", "esp")
		c := l.conflict(conflictDuplicateHostname, "192.168.1.110", fixNameTwoLeases)
		if c.Fix.Recommended != "" || len(c.Fix.Options) != 2 {
			t.Fatalf("fix = %+v", c.Fix)
		}
		plan := l.apply(fixOption(t, c.Fix, "rename-"+pick), "esp-kitchen")
		if plan.Op != reservationOpAdd || plan.New.IP != pick || plan.New.Name != "esp-kitchen" || len(plan.ClientImpact) != 0 {
			t.Fatalf("plan = %+v new %+v", plan, plan.New)
		}
		l.clear(conflictDuplicateHostname, "192.168.1.110")
	}
	// A reserved row is renamed by editing its entry; the MAC stays.
	l := newFixLab(t).host("cfg0a1b2c", "esp", "192.168.1.20", labStable).lease(labStable, "192.168.1.20", "esp").lease(labStable2, "192.168.1.111", "esp")
	l.anon["cfg0a1b2c"] = true
	c := l.conflict(conflictDuplicateHostname, "192.168.1.20", fixNameGeneric)
	plan := l.apply(fixOption(t, c.Fix, "rename-192.168.1.20"), "esp-hall")
	if plan.Op != reservationOpEdit || !sameStrings(plan.New.MACs, []string{labStable}) || len(plan.ClientImpact) != 0 {
		t.Fatalf("plan = %+v new %+v", plan, plan.New)
	}
	l.clear(conflictDuplicateHostname, "192.168.1.20")
}

// Whatever the network looks like, a choice on a card must never be one the preview refuses.
func TestEveryOfferedFixPreviews(t *testing.T) {
	t.Parallel()
	macs := []string{labStable, labStable2, labPrivate, labTwinA, labTwinB}
	ips := []string{"192.168.1.1", "192.168.1.20", "192.168.1.21", "192.168.1.120"}
	names := []string{"tv", "tv", "nas"}
	n := 0
	// Every way to place two reservations and three live sightings on a few addresses.
	for seed := 0; seed < 4000; seed++ {
		x := seed
		next := func(mod int) int { v := x % mod; x /= mod; return v }
		l := newFixLab(t)
		for i := 0; i < 2; i++ {
			if k := next(6); k < 5 {
				sec := "om_" + strconv.Itoa(i)
				l.host(sec, names[i], ips[1+next(3)], macs[k])
				l.anon[sec] = next(2) == 0
			}
		}
		for i := 0; i < 3; i++ {
			if k := next(6); k < 5 {
				if ip := ips[next(4)]; next(2) == 0 {
					dup := false
					for _, e := range l.obs.Leases {
						dup = dup || e.MAC == macs[k] || e.IP == ip // one lease per MAC and per address
					}
					if !dup {
						l.lease(macs[k], ip, names[i])
					}
				} else {
					l.neigh(macs[k], ip)
				}
			}
		}
		for _, c := range l.view().Conflicts {
			if c.Fix == nil {
				continue
			}
			if c.Fix.Recommended != "" {
				fixOption(t, c.Fix, c.Fix.Recommended)
			}
			for _, o := range c.Fix.Options {
				name := ""
				if o.Action == fixActionRename {
					name = "fresh-name"
				}
				n++
				if _, msg := l.try(o, name); msg != "" {
					t.Fatalf("seed %d: %s %s offers %s (%s) but the preview refuses it: %s\nhosts %+v\nobs %+v", seed, c.Kind, c.IP, o.Key, o.Action, msg, l.hosts, l.obs)
				}
			}
		}
	}
	if n < 500 {
		t.Fatalf("only %d options were exercised", n)
	}
}

func TestFixAndFullMACsAreAdminOnly(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).lease(labStable, "192.168.1.72", "pi").neigh(labPrivate, "192.168.1.72")
	v := l.view()
	for _, role := range []string{"operator", "readonly"} {
		out := ipamForRole(v, role)
		for _, c := range out.Conflicts {
			if c.Fix != nil {
				t.Fatalf("%s got a fix: %+v", role, c)
			}
		}
		for _, a := range out.Addresses {
			if len(a.MACs) != 0 {
				t.Fatalf("%s got full MACs: %+v", role, a)
			}
		}
	}
	admin := ipamForRole(v, "admin")
	if c := findConflict(admin, conflictIPMultipleMACs, "192.168.1.72"); c == nil || c.Fix == nil {
		t.Fatalf("admin has no fix: %+v", admin.Conflicts)
	}
	if c := findConflict(v, conflictIPMultipleMACs, "192.168.1.72"); c.Fix == nil {
		t.Fatal("stripping the fix for another role changed the shared view")
	}
	for _, a := range admin.Addresses {
		if a.IP == "192.168.1.72" && !sameStrings(a.MACs, []string{labPrivate, labStable}) {
			t.Fatalf("admin MACs = %v", a.MACs)
		}
	}
}

func TestAddMACsRequest(t *testing.T) {
	t.Parallel()
	if _, msg := validateReservationRequest(dhcpReservationRequest{Op: reservationOpAdd, IP: "192.168.1.20", FromIP: "192.168.1.120", AddMACs: true}); msg == "" {
		t.Fatal("add_macs on an add must be refused")
	}
	if _, msg := validateReservationRequest(dhcpReservationRequest{Op: reservationOpEdit, TargetIP: "192.168.1.20", IP: "192.168.1.20", AddMACs: true}); msg == "" {
		t.Fatal("add_macs without from_ip must be refused")
	}
	l := newFixLab(t).host("om_1", "big", "192.168.1.20", "aa:bb:cc:00:00:01", "aa:bb:cc:00:00:02", "aa:bb:cc:00:00:03", "aa:bb:cc:00:00:04").lease(labStable, "192.168.1.120", "big")
	o := ipamFixOption{DeviceID: "r1", Op: reservationOpEdit, Section: "om_1", IP: "192.168.1.20", Name: "big", FromIP: "192.168.1.120", AddMACs: true}
	if _, msg := l.try(o, ""); !strings.Contains(msg, "at most 4") {
		t.Fatalf("a fifth MAC must be refused, got %q", msg)
	}
}

// Two identical entries (same name, address and MAC) are one choice: remove the duplicate.
func TestFixIdenticalDuplicateOffersOneOption(t *testing.T) {
	t.Parallel()
	l := newFixLab(t).host("cfg0a1b2c", "a", "192.168.1.30", labStable).
		host("cfg0a1b2d", "a", "192.168.1.30", labStable)
	l.anon["cfg0a1b2c"], l.anon["cfg0a1b2d"] = true, true
	c := l.conflict(conflictMACMultipleRes, "192.168.1.30", fixMACTwoEntries)
	if len(c.Fix.Options) != 1 {
		t.Fatalf("fix = %+v", c.Fix)
	}
	if _, msg := l.try(c.Fix.Options[0], ""); msg != "" {
		t.Fatalf("removal refused: %s", msg)
	}
}

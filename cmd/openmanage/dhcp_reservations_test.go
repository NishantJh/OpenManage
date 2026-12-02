package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

const reservationTestExport = `package network

config interface 'lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'

package dhcp

config dhcp 'lan'
	option interface 'lan'
	option start '100'
	option limit '50'
`

func reservationTestSubnets(t *testing.T) []ipamSubnet {
	t.Helper()
	cfg, err := parseUCIExport(reservationTestExport)
	if err != nil {
		t.Fatal(err)
	}
	return ipamSubnets(cfg)
}

func hostFixture() []dhcpHost {
	return []dhcpHost{
		{Section: "cfg0a1b2c", dhcpHostValues: dhcpHostValues{Name: "printer", IP: "192.168.1.20", MACs: []string{"aa:bb:cc:00:00:01"}}},
		{Section: "nas", dhcpHostValues: dhcpHostValues{Name: "nas", IP: "192.168.1.21", MACs: []string{"aa:bb:cc:00:00:02", "aa:bb:cc:00:00:03"}}},
	}
}

func TestValidateReservationRequest(t *testing.T) {
	t.Parallel()
	ok := dhcpReservationRequest{Op: "add", IP: "192.168.1.30", MACs: []string{"AA:BB:CC:00:00:09"}, Name: "cam"}
	got, msg := validateReservationRequest(ok)
	if msg != "" || got.MACs[0] != "aa:bb:cc:00:00:09" {
		t.Fatalf("valid request: %q %v", msg, got.MACs)
	}
	for name, mut := range map[string]func(*dhcpReservationRequest){
		"unknown op":       func(r *dhcpReservationRequest) { r.Op = "set" },
		"bad name":         func(r *dhcpReservationRequest) { r.Name = "bad name;rm" },
		"no ip":            func(r *dhcpReservationRequest) { r.IP = "" },
		"ipv6":             func(r *dhcpReservationRequest) { r.IP = "fe80::1" },
		"non canonical ip": func(r *dhcpReservationRequest) { r.IP = "192.168.001.30" },
		"no mac":           func(r *dhcpReservationRequest) { r.MACs = nil },
		"mac and from_ip":  func(r *dhcpReservationRequest) { r.FromIP = "192.168.1.31" },
		"bad mac":          func(r *dhcpReservationRequest) { r.MACs = []string{"zz"} },
		"dup mac":          func(r *dhcpReservationRequest) { r.MACs = []string{"aa:bb:cc:00:00:09", "AA-BB-CC-00-00-09"} },
		"five macs": func(r *dhcpReservationRequest) {
			r.MACs = []string{"aa:bb:cc:00:00:01", "aa:bb:cc:00:00:02", "aa:bb:cc:00:00:03", "aa:bb:cc:00:00:04", "aa:bb:cc:00:00:05"}
		},
		"add with section": func(r *dhcpReservationRequest) { r.Section = "cfg0a1b2c" },
	} {
		r := ok
		mut(&r)
		if _, msg := validateReservationRequest(r); msg == "" {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, msg := validateReservationRequest(dhcpReservationRequest{Op: "edit", IP: "192.168.1.30", FromIP: "192.168.1.31"}); msg == "" {
		t.Error("edit without a target accepted")
	}
	if _, msg := validateReservationRequest(dhcpReservationRequest{Op: "edit", Section: "a", TargetIP: "192.168.1.20", IP: "192.168.1.30", FromIP: "192.168.1.31"}); msg == "" {
		t.Error("edit with two targets accepted")
	}
	if _, msg := validateReservationRequest(dhcpReservationRequest{Op: "edit", Section: "a;b", IP: "192.168.1.30", FromIP: "192.168.1.31"}); msg == "" {
		t.Error("section with shell characters accepted")
	}
	if _, msg := validateReservationRequest(dhcpReservationRequest{Op: "remove", Section: "nas"}); msg != "" {
		t.Errorf("remove: %s", msg)
	}
	if _, msg := validateReservationRequest(dhcpReservationRequest{Op: "remove", Section: "nas", IP: "192.168.1.5"}); msg == "" {
		t.Error("remove with values accepted")
	}
}

func TestPlanReservationRefusals(t *testing.T) {
	t.Parallel()
	subnets := reservationTestSubnets(t)
	hosts := hostFixture()
	add := func(ip string, macs ...string) dhcpReservationRequest {
		return dhcpReservationRequest{Op: "add", IP: ip, MACs: macs}
	}
	for _, tc := range []struct {
		name   string
		req    dhcpReservationRequest
		status int
	}{
		{"outside subnets", add("10.9.9.9", "aa:bb:cc:00:00:09"), http.StatusUnprocessableEntity},
		{"network address", add("192.168.1.0", "aa:bb:cc:00:00:09"), http.StatusUnprocessableEntity},
		{"broadcast", add("192.168.1.255", "aa:bb:cc:00:00:09"), http.StatusUnprocessableEntity},
		{"router address", add("192.168.1.1", "aa:bb:cc:00:00:09"), http.StatusUnprocessableEntity},
		{"ip already reserved", add("192.168.1.20", "aa:bb:cc:00:00:09"), http.StatusConflict},
		{"mac already reserved", add("192.168.1.30", "aa:bb:cc:00:00:03"), http.StatusConflict},
		{"edit unknown section", dhcpReservationRequest{Op: "edit", Section: "nope", IP: "192.168.1.30", MACs: []string{"aa:bb:cc:00:00:09"}}, http.StatusConflict},
		{"remove unknown ip", dhcpReservationRequest{Op: "remove", TargetIP: "192.168.1.99"}, http.StatusConflict},
		{"edit no change", dhcpReservationRequest{Op: "edit", Section: "cfg0a1b2c", Name: "printer", IP: "192.168.1.20", MACs: []string{"aa:bb:cc:00:00:01"}}, http.StatusConflict},
		{"from_ip without data", dhcpReservationRequest{Op: "add", IP: "192.168.1.30", FromIP: "192.168.1.120"}, http.StatusConflict},
	} {
		req, msg := validateReservationRequest(tc.req)
		if msg != "" {
			t.Fatalf("%s: validation %s", tc.name, msg)
		}
		if _, perr := planReservation(req, hosts, subnets, nil, "om_0000000000"); perr == nil || perr.Status != tc.status {
			t.Errorf("%s: got %+v, want status %d", tc.name, perr, tc.status)
		}
	}
	// An edit without MACs keeps the current ones; an add must name a MAC.
	keep, _ := validateReservationRequest(dhcpReservationRequest{Op: "edit", TargetIP: "192.168.1.21", IP: "192.168.1.31"})
	if plan, perr := planReservation(keep, hosts, subnets, nil, ""); perr != nil || len(plan.New.MACs) != 2 || plan.Section != "nas" {
		t.Fatalf("keep MACs: %+v %v", plan, perr)
	}
	if _, msg := validateReservationRequest(dhcpReservationRequest{Op: "add", IP: "192.168.1.30"}); msg == "" {
		t.Error("add without a MAC accepted")
	}
	// An edit may keep its own address and MAC.
	req, _ := validateReservationRequest(dhcpReservationRequest{Op: "edit", Section: "cfg0a1b2c", Name: "label-printer", IP: "192.168.1.20", MACs: []string{"aa:bb:cc:00:00:01"}})
	plan, perr := planReservation(req, hosts, subnets, nil, "")
	if perr != nil || plan.Old.Name != "printer" || plan.New.Name != "label-printer" || plan.Section != "cfg0a1b2c" {
		t.Fatalf("rename: %+v %v", plan, perr)
	}
}

func TestPlanReservationPoolWarningAndFromIP(t *testing.T) {
	t.Parallel()
	subnets := reservationTestSubnets(t)
	obs := &ipamObservation{Leases: []ipamLease{{MAC: "aa:bb:cc:00:00:09", IP: "192.168.1.120", Hostname: "laptop"}},
		Neigh: []ipamNeighbour{{MAC: "aa:bb:cc:00:00:09", IP: "192.168.1.120"}, {MAC: "aa:bb:cc:00:00:0a", IP: "192.168.1.130"}, {MAC: "aa:bb:cc:00:00:0b", IP: "192.168.1.130"}}}
	req, _ := validateReservationRequest(dhcpReservationRequest{Op: "add", IP: "192.168.1.120", FromIP: "192.168.1.120", Name: "laptop"})
	plan, perr := planReservation(req, nil, subnets, obs, "om_aabbccddee")
	if perr != nil {
		t.Fatal(perr)
	}
	if !reflect.DeepEqual(plan.New.MACs, []string{"aa:bb:cc:00:00:09"}) || len(plan.ClientImpact) != 0 {
		t.Fatalf("from_ip plan = %+v", plan)
	}
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "inside the DHCP pool") {
		t.Fatalf("warnings = %v", plan.Warnings)
	}
	req, _ = validateReservationRequest(dhcpReservationRequest{Op: "add", IP: "192.168.1.40", FromIP: "192.168.1.130"})
	if _, perr = planReservation(req, nil, subnets, obs, "om_aabbccddee"); perr == nil || !strings.Contains(perr.Message, "more than one") {
		t.Fatalf("two MACs at one address: %v", perr)
	}
}

func TestReservationClientImpact(t *testing.T) {
	t.Parallel()
	obs := &ipamObservation{
		Leases: []ipamLease{{MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.150"}},
		Neigh:  []ipamNeighbour{{MAC: "aa:bb:cc:00:00:07", IP: "192.168.1.60"}},
	}
	printer := &dhcpHostValues{Name: "p", IP: "192.168.1.20", MACs: []string{"aa:bb:cc:00:00:01"}}
	// (a) edit or remove while the reserved MAC is live elsewhere.
	if got := reservationClientImpact(reservationOpRemove, printer, nil, obs); len(got) != 1 || !strings.Contains(got[0], "192.168.1.150") {
		t.Fatalf("remove: %v", got)
	}
	moved := &dhcpHostValues{Name: "p", IP: "192.168.1.21", MACs: printer.MACs}
	if got := reservationClientImpact(reservationOpEdit, printer, moved, obs); len(got) < 1 {
		t.Fatalf("edit: %v", got)
	}
	// A rename moves nothing.
	renamed := &dhcpHostValues{Name: "q", IP: printer.IP, MACs: printer.MACs}
	if got := reservationClientImpact(reservationOpEdit, printer, renamed, obs); len(got) != 0 {
		t.Fatalf("rename: %v", got)
	}
	// (b) the new address is in use by a MAC outside the reservation.
	other := &dhcpHostValues{IP: "192.168.1.60", MACs: []string{"aa:bb:cc:00:00:09"}}
	if got := reservationClientImpact(reservationOpAdd, nil, other, obs); len(got) != 1 || !strings.Contains(got[0], "192.168.1.60 is currently used by another device") {
		t.Fatalf("add b: %v", got)
	}
	// (c) a reserved MAC is live at a different address.
	cmove := &dhcpHostValues{IP: "192.168.1.30", MACs: []string{"aa:bb:cc:00:00:07"}}
	if got := reservationClientImpact(reservationOpAdd, nil, cmove, obs); len(got) != 1 || !strings.Contains(got[0], "192.168.1.60") || !strings.Contains(got[0], "192.168.1.30") {
		t.Fatalf("add c: %v", got)
	}
	// Reserving a device at the address it already has moves nothing.
	same := &dhcpHostValues{IP: "192.168.1.60", MACs: []string{"aa:bb:cc:00:00:07"}}
	if got := reservationClientImpact(reservationOpAdd, nil, same, obs); len(got) != 0 {
		t.Fatalf("add same: %v", got)
	}
	// Unknown live data fails safe, except for a pure rename.
	for name, got := range map[string][]string{
		"add":     reservationClientImpact(reservationOpAdd, nil, cmove, nil),
		"remove":  reservationClientImpact(reservationOpRemove, printer, nil, nil),
		"edit ip": reservationClientImpact(reservationOpEdit, printer, moved, nil),
	} {
		if len(got) != 1 || got[0] != reservationNoLiveDataReason {
			t.Errorf("no observation, %s: %v", name, got)
		}
	}
	if got := reservationClientImpact(reservationOpEdit, printer, renamed, nil); got != nil {
		t.Fatalf("no observation, rename: %v", got)
	}
	for _, r := range reservationClientImpact(reservationOpRemove, printer, nil, obs) {
		if strings.Contains(r, "aa:bb") {
			t.Fatalf("reason names a MAC: %s", r)
		}
	}
}

func TestReservationClientImpactNamesByRole(t *testing.T) {
	t.Parallel()
	obs := &ipamObservation{Leases: []ipamLease{{
		MAC: "aa:bb:cc:00:00:01", IP: "192.168.1.30", Hostname: "printer",
	}}}
	old := &dhcpHostValues{Name: "printer", IP: "192.168.1.30", MACs: []string{"aa:bb:cc:00:00:01"}}
	nu := &dhcpHostValues{Name: "printer", IP: "192.168.1.40", MACs: old.MACs}
	admin := clientImpactForRole(reservationOpEdit, old, nu, obs, roleAdmin)
	if len(admin) == 0 || !strings.Contains(strings.Join(admin, " "), "printer") {
		t.Fatalf("admin reasons do not name the device: %v", admin)
	}
	readonly := clientImpactForRole(reservationOpEdit, old, nu, obs, roleReadonly)
	base := reservationClientImpact(reservationOpEdit, old, nu, obs)
	if strings.Join(readonly, " ") != strings.Join(base, " ") {
		t.Fatalf("readonly text changed: %v", readonly)
	}
	for _, r := range append(append([]string{}, admin...), readonly...) {
		if strings.Contains(r, "aa:bb") {
			t.Fatalf("reason names a MAC: %s", r)
		}
	}
}

func TestParseDHCPHostsStringAndListMACs(t *testing.T) {
	t.Parallel()
	hosts, err := parseDHCPHosts(`{"values":{
		"cfg0a1b2c":{".anonymous":true,".type":"host",".name":"cfg0a1b2c","name":"printer","mac":"AA:BB:CC:00:00:01 aa:bb:cc:00:00:02","ip":"192.168.1.20"},
		"om_0011223344":{".type":"host","mac":["aa:bb:cc:00:00:03"],"ip":"192.168.1.22"},
		"bad id!":{"ip":"192.168.1.9"}}}`)
	if err != nil || len(hosts) != 2 {
		t.Fatalf("%v %+v", err, hosts)
	}
	if hosts[0].Section != "cfg0a1b2c" || len(hosts[0].MACs) != 2 || hosts[0].IP != "192.168.1.20" || hosts[1].Name != "" || hosts[1].MACs[0] != "aa:bb:cc:00:00:03" {
		t.Fatalf("hosts = %+v", hosts)
	}
	if hosts, err = parseDHCPHosts(`{}`); err != nil || len(hosts) != 0 {
		t.Fatalf("empty: %v %v", hosts, err)
	}
	if _, err = parseDHCPHosts(`nope`); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestReservationStageParamsAreExactJSON(t *testing.T) {
	t.Parallel()
	marshal := func(op operation, params map[string]any) string {
		if op.Class != operationWrite || op.Roles[0] != "admin" {
			t.Fatalf("%s is not an admin write op", op.Name)
		}
		b, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		return op.Name + " " + string(b)
	}
	add := reservationPlan{Op: "add", Section: "om_0011223344", New: &dhcpHostValues{Name: "cam", IP: "192.168.1.30", MACs: []string{"aa:bb:cc:00:00:09", "aa:bb:cc:00:00:0a"}}}
	op, p := reservationStage("sid", add)
	if got, want := marshal(op, p), `uci_add {"config":"dhcp","name":"om_0011223344","type":"host","ubus_rpc_session":"sid","values":{"ip":"192.168.1.30","mac":"aa:bb:cc:00:00:09 aa:bb:cc:00:00:0a","name":"cam"}}`; got != want {
		t.Fatalf("add:\n got %s\nwant %s", got, want)
	}
	edit := reservationPlan{Op: "edit", Section: "cfg0a1b2c", New: &dhcpHostValues{IP: "192.168.1.30", MACs: []string{"aa:bb:cc:00:00:09"}}}
	op, p = reservationStage("sid", edit)
	if got, want := marshal(op, p), `uci_set {"config":"dhcp","section":"cfg0a1b2c","ubus_rpc_session":"sid","values":{"ip":"192.168.1.30","mac":"aa:bb:cc:00:00:09","name":""}}`; got != want {
		t.Fatalf("edit:\n got %s\nwant %s", got, want)
	}
	op, p = reservationStage("sid", reservationPlan{Op: "remove", Section: "cfg0a1b2c"})
	if got, want := marshal(op, p), `uci_delete {"config":"dhcp","section":"cfg0a1b2c","ubus_rpc_session":"sid"}`; got != want {
		t.Fatalf("remove:\n got %s\nwant %s", got, want)
	}
	// Hostile text stays inside JSON values; the command text is fixed and has no values.
	evil := reservationPlan{Op: "add", Section: "om_0011223344", New: &dhcpHostValues{Name: `x";reboot;"`, IP: "192.168.1.30", MACs: []string{"aa:bb:cc:00:00:09"}}}
	op, _ = reservationStage("sid", evil)
	if strings.Contains(op.command, "reboot") || strings.Count(op.command, "$") != 1 {
		t.Fatalf("command = %q", op.command)
	}
	for _, o := range []operation{opUCIAdd, opUCIDelete, opUCIGetHosts} {
		found := false
		for _, c := range changeOperations {
			found = found || c.Name == o.Name
		}
		if !found {
			t.Errorf("%s missing from changeOperations", o.Name)
		}
	}
}

func TestReservationStaleness(t *testing.T) {
	t.Parallel()
	key := []byte("0123456789abcdef0123456789abcdef")
	hosts := hostFixture()
	digest := dhcpHostListDigest(key, hosts)
	addPlan := reservationPlan{Op: "add", Section: "om_0011223344"}
	if reservationStale(hosts, addPlan, digest, key) {
		t.Fatal("unchanged list reported stale")
	}
	changed := hostFixture()
	changed[1].IP = "192.168.1.99"
	if !reservationStale(changed, addPlan, digest, key) {
		t.Fatal("changed list not stale for add")
	}
	if digest == dhcpHostListDigest(key, nil) || strings.Contains(digest, "aa:bb") {
		t.Fatal("digest is not keyed or leaks MACs")
	}
	old := hosts[0].dhcpHostValues
	edit := reservationPlan{Op: "edit", Section: "cfg0a1b2c", Old: &old}
	if reservationStale(changed, edit, "", key) {
		t.Fatal("unrelated change made an edit stale")
	}
	changed[0].IP = "192.168.1.77"
	if !reservationStale(changed, edit, "", key) {
		t.Fatal("changed section not stale")
	}
	if !reservationStale(hosts[1:], edit, "", key) {
		t.Fatal("missing section not stale")
	}
}

func TestReservationVerified(t *testing.T) {
	t.Parallel()
	hosts := hostFixture()
	nu := dhcpHostValues{Name: "printer", IP: "192.168.1.20", MACs: []string{"aa:bb:cc:00:00:01"}}
	if !reservationVerified(hosts, reservationPlan{Op: "edit", Section: "cfg0a1b2c", New: &nu}) {
		t.Fatal("matching section not verified")
	}
	nu.IP = "192.168.1.21"
	if reservationVerified(hosts, reservationPlan{Op: "edit", Section: "cfg0a1b2c", New: &nu}) {
		t.Fatal("mismatch verified")
	}
	if reservationVerified(hosts, reservationPlan{Op: "add", Section: "om_0011223344", New: &nu}) {
		t.Fatal("missing added section verified")
	}
	if !reservationVerified(hosts, reservationPlan{Op: "remove", Section: "om_0011223344"}) || reservationVerified(hosts, reservationPlan{Op: "remove", Section: "nas"}) {
		t.Fatal("remove verification wrong")
	}
}

func TestNewReservationSectionName(t *testing.T) {
	t.Parallel()
	id, err := newReservationSection(hostFixture())
	if err != nil || !strings.HasPrefix(id, "om_") || len(id) != 13 || strings.ToLower(id) != id || !uciSectionIDPattern.MatchString(id) {
		t.Fatalf("id = %q err %v", id, err)
	}
}

func TestReservationEndpointsRequireAdmin(t *testing.T) {
	t.Parallel()
	id := "550e8400-e29b-41d4-a716-446655440000"
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		method  string
		body    string
	}{
		{"preview", (&app{}).previewDHCPReservation, http.MethodPost, `{"op":"remove","section":"nas"}`},
		{"apply", (&app{}).applyDHCPReservation, http.MethodPost, ""},
		{"list", (&app{}).listDHCPReservationChanges, http.MethodGet, ""},
	} {
		for _, role := range []string{"operator", "readonly"} {
			req := httptest.NewRequest(tc.method, "/api/x", strings.NewReader(tc.body))
			req.SetPathValue("id", id)
			req.SetPathValue("change", "1")
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
			rec := httptest.NewRecorder()
			tc.handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s/%s: status %d", tc.name, role, rec.Code)
			}
		}
	}
}

func TestIPAMReservationDeviceOnlyForAdmins(t *testing.T) {
	t.Parallel()
	v := ipamView{Addresses: []ipamAddress{{IP: "192.168.1.20", Hostname: "printer", ReservationDeviceID: "dev"}}}
	if got := ipamForRole(v, "admin").Addresses[0]; got.ReservationDeviceID != "dev" || got.Hostname != "printer" {
		t.Fatalf("admin: %+v", got)
	}
	if got := ipamForRole(v, "operator").Addresses[0]; got.ReservationDeviceID != "" || got.Hostname != "printer" {
		t.Fatalf("operator: %+v", got)
	}
	if got := ipamForRole(v, "readonly").Addresses[0]; got.ReservationDeviceID != "" || got.Hostname != "" {
		t.Fatalf("readonly: %+v", got)
	}
}

func TestReservationAuditDetailsCarryNoNameOrFullMAC(t *testing.T) {
	t.Parallel()
	st := reservationStored{Op: "add", Section: "om_0011223344", NewIP: "192.168.1.30", NewHints: []string{maskMAC("aa:bb:cc:00:00:09")},
		ClientImpact: []string{"x"}, Acknowledged: true}
	raw, _ := json.Marshal(reservationAuditDetails(7, st, map[string]any{"detail": "applied"}))
	text := string(raw)
	if strings.Contains(text, "aa:bb:cc:00:00:09") || strings.Contains(text, "name") || !strings.Contains(text, `"client_impact":true`) {
		t.Fatalf("audit details = %s", text)
	}
}

func TestResolveFromIPAcrossDevices(t *testing.T) {
	t.Parallel()
	subnets := reservationTestSubnets(t)
	router := &ipamObservation{}
	ap := &ipamObservation{Neigh: []ipamNeighbour{{MAC: "aa:bb:cc:00:00:0c", IP: "192.168.1.70"}, {MAC: "aa:bb:cc:00:00:0d", IP: "192.168.1.71"}}}
	other := &ipamObservation{Neigh: []ipamNeighbour{{MAC: "aa:bb:cc:00:00:0e", IP: "192.168.1.71"}}}
	req, _ := validateReservationRequest(dhcpReservationRequest{Op: "add", IP: "192.168.1.70", FromIP: "192.168.1.70"})
	plan, perr := planReservation(req, nil, subnets, router, "om_aabbccddee", ap, other)
	if perr != nil || !reflect.DeepEqual(plan.New.MACs, []string{"aa:bb:cc:00:00:0c"}) {
		t.Fatalf("AP-only neighbour: %+v %v", plan, perr)
	}
	req, _ = validateReservationRequest(dhcpReservationRequest{Op: "add", IP: "192.168.1.71", FromIP: "192.168.1.71"})
	if _, perr = planReservation(req, nil, subnets, router, "om_aabbccddee", ap, other); perr == nil || !strings.Contains(perr.Message, "more than one") {
		t.Fatalf("conflicting MACs across devices: %v", perr)
	}
	// Without the router's own data the impact check cannot run, so the opt-in is required.
	plan, perr = planReservation(req, nil, subnets, nil, "om_aabbccddee", ap)
	if perr != nil || len(plan.ClientImpact) == 0 {
		t.Fatalf("nil router observation: %+v %v", plan, perr)
	}
}

func TestParseNetworkInterfaces(t *testing.T) {
	t.Parallel()
	cfg, err := parseNetworkInterfaces(`{"values":{"lan":{"proto":"static","ipaddr":["192.168.5.1/24","10.1.1.1/24"]},"wan":{"proto":"dhcp"},"loopback":{"proto":"static","ipaddr":"127.0.0.1","netmask":"255.0.0.0"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if subs := ipamSubnets(cfg); len(subs) != 2 || subs[0].CIDR != "192.168.5.0/24" {
		t.Fatalf("subnets = %+v", subs)
	}
}

func TestPlanReservationDuplicateName(t *testing.T) {
	t.Parallel()
	subs := reservationTestSubnets(t)
	add := dhcpReservationRequest{Op: reservationOpAdd, IP: "192.168.1.30", Name: "Printer", MACs: []string{"aa:bb:cc:00:00:09"}}
	_, perr := planReservation(add, hostFixture(), subs, nil, "om_1")
	if perr == nil || perr.Code != reservationDuplicateNameCode || perr.Status != http.StatusConflict {
		t.Fatalf("want duplicate-name refusal, got %+v", perr)
	}
	add.AcknowledgeDuplicateName = true
	if _, perr = planReservation(add, hostFixture(), subs, nil, "om_1"); perr != nil && perr.Code == reservationDuplicateNameCode {
		t.Fatalf("override refused: %+v", perr)
	}
	// Renaming a reservation to its own name is not a duplicate.
	if duplicateReservationName(hostFixture(), "cfg0a1b2c", "printer") {
		t.Fatal("own name counted as duplicate")
	}
	if duplicateReservationName(hostFixture(), "", "") {
		t.Fatal("empty name counted as duplicate")
	}
}

func TestAutoReservationName(t *testing.T) {
	t.Parallel()
	obs := &ipamObservation{Leases: []ipamLease{
		{MAC: "aa:bb:cc:00:00:11", IP: "192.168.1.40", Hostname: "laptop"},
		{MAC: "aa:bb:cc:00:00:12", IP: "192.168.1.41", Hostname: "printer"},
		{MAC: "aa:bb:cc:00:00:13", IP: "192.168.1.42", Hostname: "bad name!"},
	}}
	cases := map[string]string{"aa:bb:cc:00:00:11": "laptop", "aa:bb:cc:00:00:12": "", "aa:bb:cc:00:00:13": "", "aa:bb:cc:00:00:99": ""}
	for mac, want := range cases {
		if got := autoReservationName(hostFixture(), obs, mac); got != want {
			t.Errorf("%s: got %q want %q", mac, got, want)
		}
	}
}

// Deleting an anonymous host section renumbers the ones after it, so the removed id can
// point at a different entry afterwards; that must still count as removed.
func TestReservationVerifiedRemoveRenumbered(t *testing.T) {
	t.Parallel()
	gone := dhcpHostValues{IP: "192.168.2.52", MACs: []string{"aa:bb:cc:00:00:02"}}
	other := dhcpHostValues{IP: "192.168.2.53", MACs: []string{"aa:bb:cc:00:00:03"}}
	plan := reservationPlan{Op: "remove", Section: "cfg08fe63", Old: &gone}
	if !reservationVerified([]dhcpHost{{Section: "cfg08fe63", dhcpHostValues: other}}, plan) {
		t.Fatal("renumbered id pointing at another entry must verify")
	}
	if !reservationVerified(nil, plan) {
		t.Fatal("missing section must verify")
	}
	if reservationVerified([]dhcpHost{{Section: "cfg08fe63", dhcpHostValues: gone}}, plan) {
		t.Fatal("entry still present must not verify")
	}
}

// Removing one of two identical anonymous entries: the second renumbers into the removed
// section's id with the same values, so the read-back must count by values.
func TestReservationVerifiedIdenticalRemove(t *testing.T) {
	t.Parallel()
	v := dhcpHostValues{Name: "a", IP: "192.168.1.30", MACs: []string{"aa:bb:cc:00:00:01"}}
	plan := reservationPlan{Op: "remove", Section: "cfg0a1b2c", Old: &v, oldCount: 2}
	one := []dhcpHost{{Section: "cfg0a1b2c", dhcpHostValues: v}}
	if !reservationVerified(one, plan) {
		t.Fatal("one remaining identical entry not verified")
	}
	two := []dhcpHost{{Section: "cfg0a1b2c", dhcpHostValues: v}, {Section: "cfg0a1b2d", dhcpHostValues: v}}
	if reservationVerified(two, plan) {
		t.Fatal("nothing removed but verified")
	}
	if reservationVerified(nil, plan) {
		t.Fatal("both removed but verified")
	}
}

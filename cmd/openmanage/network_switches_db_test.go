package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// C6: a switch's own "plugged into" link is a normal confirmed link, and a name that is not in
// the inventory is refused, so a typo cannot create a phantom switch.

func TestSwitchUplinkWritesThroughSetLinkAndRejectsTypos(t *testing.T) {
	t.Parallel()
	a, _ := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	var hall, garage string
	if err := a.db.QueryRow(context.Background(), `INSERT INTO network_switches(name) VALUES('Hall switch') RETURNING id::text`).Scan(&hall); err != nil {
		t.Fatal(err)
	}
	if err := a.db.QueryRow(context.Background(), `INSERT INTO network_switches(name) VALUES('Garage switch') RETURNING id::text`).Scan(&garage); err != nil {
		t.Fatal(err)
	}
	patch := func(id, body string) (int, networkSwitch) {
		t.Helper()
		req := attentionTestRequest(http.MethodPatch, "/api/network/switches/"+id, user, "admin", body)
		req.SetPathValue("id", id)
		rec := httptest.NewRecorder()
		a.updateNetworkSwitch(rec, req)
		var out networkSwitch
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	// "Plugged into Hall switch, port 4": a confirmed switch-to-switch link.
	code, got := patch(garage, `{"uplink_kind":"switch","uplink_name":"Hall switch","uplink_port":"4"}`)
	if code != http.StatusOK {
		t.Fatalf("patch: %d", code)
	}
	if got.UplinkKind != "switch" || got.UplinkName != "Hall switch" || got.UplinkPort != "4" {
		t.Fatalf("response uplink = %+v", got)
	}
	link, ok := linkFor(t, a, linkSwitch, garage)
	if !ok || link.ParentKind != linkSwitch || link.ParentID != hall || link.ParentPort != "4" {
		t.Fatalf("link = %+v, ok %v", link, ok)
	}
	// A typo has no switch row: refused, no link, no phantom switch.
	before := linkCount(t, a.db, `TRUE`)
	if code, _ := patch(garage, `{"uplink_kind":"switch","uplink_name":"Hll switch"}`); code != http.StatusBadRequest {
		t.Fatalf("typo uplink: %d, want 400", code)
	}
	if linkCount(t, a.db, `TRUE`) != before {
		t.Fatal("refused patch changed a link")
	}
	var n int
	if err := a.db.QueryRow(context.Background(), `SELECT COUNT(*) FROM network_switches`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("switch rows = %d, err %v", n, err)
	}
	// The router is always a valid parent, and the list shows it.
	if code, _ := patch(garage, `{"uplink_kind":"router","uplink_port":"eth3"}`); code != http.StatusOK {
		t.Fatalf("router uplink: %d", code)
	}
	list := httptest.NewRecorder()
	a.listNetworkSwitches(list, attentionTestRequest(http.MethodGet, "/api/network/switches", user, "admin", ""))
	if list.Code != http.StatusOK {
		t.Fatalf("list: %d %s", list.Code, list.Body)
	}
	var switches []networkSwitch
	if err := json.Unmarshal(list.Body.Bytes(), &switches); err != nil {
		t.Fatal(err)
	}
	for _, s := range switches {
		if s.ID == garage && (s.UplinkKind != "router" || s.UplinkLocalPort != "" || s.UplinkPort != "eth3") {
			t.Fatalf("garage in list = %+v", s)
		}
	}
	var details string
	if err := a.db.QueryRow(context.Background(), `SELECT details::text FROM audit_events
		WHERE action='network.switch.update' AND resource_id=$1 ORDER BY id DESC LIMIT 1`, garage).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(details, `"uplink_kind": "router"`) || !strings.Contains(details, `"uplink_port": "eth3"`) {
		t.Fatalf("update audit did not record the link: %s", details)
	}
	// A switch cannot be plugged into itself.
	if code, _ := patch(garage, `{"uplink_kind":"switch","uplink_name":"Garage switch"}`); code != http.StatusBadRequest {
		t.Fatalf("self uplink: %d, want 400", code)
	}
}

// A notes-only edit must not touch the switch's link, and must not promote a resolver row.
func TestSwitchNotesOnlyEditLeavesLink(t *testing.T) {
	t.Parallel()
	a, ids := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	var confirmed, inferred string
	if err := a.db.QueryRow(context.Background(), `INSERT INTO network_switches(name) VALUES('Confirmed switch') RETURNING id::text`).Scan(&confirmed); err != nil {
		t.Fatal(err)
	}
	if err := a.db.QueryRow(context.Background(), `INSERT INTO network_switches(name) VALUES('Inferred switch') RETURNING id::text`).Scan(&inferred); err != nil {
		t.Fatal(err)
	}
	insertTestLink(t, a, networkLink{ChildKind: linkSwitch, ChildID: confirmed, ParentKind: linkDevice,
		ParentID: ids["router"], ParentPort: "eth1", Source: linkSourceWiring})
	if _, err := a.db.Exec(context.Background(), `INSERT INTO network_links
		(child_kind,child_id,parent_kind,parent_id,parent_port,state,confidence,source)
		VALUES('switch',$1,'device',$2,'eth2','inferred',40,'fdb')`, inferred, ids["router"]); err != nil {
		t.Fatal(err)
	}
	patch := func(id, body string) int {
		t.Helper()
		req := attentionTestRequest(http.MethodPatch, "/api/network/switches/"+id, user, "admin", body)
		req.SetPathValue("id", id)
		rec := httptest.NewRecorder()
		a.updateNetworkSwitch(rec, req)
		return rec.Code
	}
	if code := patch(confirmed, `{"notes":"by the stairs"}`); code != http.StatusOK {
		t.Fatalf("notes patch: %d", code)
	}
	if link, _ := linkFor(t, a, linkSwitch, confirmed); link.State != linkConfirmed ||
		link.ParentKind != linkDevice || link.ParentPort != "eth1" {
		t.Fatalf("confirmed link changed: %+v", link)
	}
	if code := patch(inferred, `{"notes":"by the door"}`); code != http.StatusOK {
		t.Fatalf("notes patch: %d", code)
	}
	if link, _ := linkFor(t, a, linkSwitch, inferred); link.State != linkInferred || link.ParentPort != "eth2" {
		t.Fatalf("inferred link was promoted: %+v", link)
	}
	list := httptest.NewRecorder()
	a.listNetworkSwitches(list, attentionTestRequest(http.MethodGet, "/api/network/switches", user, "admin", ""))
	var switches []networkSwitch
	if err := json.Unmarshal(list.Body.Bytes(), &switches); err != nil {
		t.Fatal(err)
	}
	for _, s := range switches {
		if s.ID == inferred && s.UplinkKind != "auto" {
			t.Fatalf("inferred link shown as user-set: %+v", s)
		}
	}
}

// Names are unique case-insensitively, so a name always names one switch.
func TestSwitchNameIsUnique(t *testing.T) {
	t.Parallel()
	a, _ := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	create := func(body string) int {
		t.Helper()
		rec := httptest.NewRecorder()
		a.createNetworkSwitch(rec, attentionTestRequest(http.MethodPost, "/api/network/switches", user, "admin", body))
		return rec.Code
	}
	if code := create(`{"name":"Hall switch"}`); code != http.StatusCreated {
		t.Fatalf("first create: %d", code)
	}
	if code := create(`{"name":"hall SWITCH"}`); code != http.StatusBadRequest {
		t.Fatalf("duplicate create: %d, want 400", code)
	}
	var garage string
	if err := a.db.QueryRow(context.Background(), `INSERT INTO network_switches(name) VALUES('Garage switch') RETURNING id::text`).Scan(&garage); err != nil {
		t.Fatal(err)
	}
	req := attentionTestRequest(http.MethodPatch, "/api/network/switches/"+garage, user, "admin", `{"name":"Hall switch"}`)
	req.SetPathValue("id", garage)
	rec := httptest.NewRecorder()
	a.updateNetworkSwitch(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate rename: %d, want 400", rec.Code)
	}
}

// Putting a switch under its own child is refused on the switch form too.
func TestSwitchPatchRefusesLoop(t *testing.T) {
	t.Parallel()
	a, _ := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	var aSwitch, bSwitch string
	if err := a.db.QueryRow(context.Background(), `INSERT INTO network_switches(name) VALUES('A switch') RETURNING id::text`).Scan(&aSwitch); err != nil {
		t.Fatal(err)
	}
	if err := a.db.QueryRow(context.Background(), `INSERT INTO network_switches(name) VALUES('B switch') RETURNING id::text`).Scan(&bSwitch); err != nil {
		t.Fatal(err)
	}
	insertTestLink(t, a, networkLink{ChildKind: linkSwitch, ChildID: aSwitch, ParentKind: linkSwitch,
		ParentID: bSwitch, Source: linkSourceWiring})
	req := attentionTestRequest(http.MethodPatch, "/api/network/switches/"+bSwitch, user, "admin",
		`{"uplink_kind":"switch","uplink_name":"A switch"}`)
	req.SetPathValue("id", bSwitch)
	rec := httptest.NewRecorder()
	a.updateNetworkSwitch(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("loop patch: %d, want 400", rec.Code)
	}
	if _, ok := linkFor(t, a, linkSwitch, bSwitch); ok {
		t.Fatal("loop patch wrote a link")
	}
}

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// C6: a switch's own "plugged into" link is a normal confirmed link, and a name that is not in
// the inventory is refused, so a typo cannot create a phantom switch.

func TestSwitchUplinkWritesThroughSetLinkAndRejectsTypos(t *testing.T) {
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
	// A switch cannot be plugged into itself.
	if code, _ := patch(garage, `{"uplink_kind":"switch","uplink_name":"Garage switch"}`); code != http.StatusBadRequest {
		t.Fatalf("self uplink: %d, want 400", code)
	}
}

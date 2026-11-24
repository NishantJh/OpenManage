package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func claimIDs(qs []claimQuestion) string {
	var k []string
	for _, q := range qs {
		k = append(k, q.Kind)
	}
	return strings.Join(k, ",")
}

func TestCheckClaims(t *testing.T) {
	ap := claimFacts{Name: "Hall", HasConfig: true, ClaimedRole: true,
		Interfaces: []map[string]string{{"section": "lan", "proto": "dhcp"}},
		Subnets:    []map[string]string{{"interface": "lan", "ignore": "1"}}}
	router := claimFacts{Name: "Main", HasConfig: true, ClaimedRole: true,
		Interfaces: []map[string]string{{"section": "lan", "proto": "static"}, {"section": "wan", "proto": "pppoe"}},
		Subnets:    []map[string]string{{"interface": "lan"}, {"interface": "wan", "ignore": "1"}}}
	cases := []struct {
		name string
		f    claimFacts
		set  func(*claimFacts)
		want string
	}{
		{"router claim, AP evidence", ap, func(f *claimFacts) { f.Role = "router" }, "role"},
		{"AP claim, AP evidence", ap, func(f *claimFacts) { f.Role = "access_point" }, ""},
		{"AP claim, router evidence", router, func(f *claimFacts) { f.Role = "access_point"; f.DHCPHost = true }, "role"},
		{"router claim, router evidence", router, func(f *claimFacts) { f.Role = "router"; f.DHCPHost = true }, ""},
		{"serves claimed, ignored in config", ap, func(f *claimFacts) { f.Role = "access_point"; f.DHCPHost = true }, "dhcp_host"},
		{"serves not claimed, serving", router, func(f *claimFacts) { f.Role = "router" }, "dhcp_host"},
		{"no Wi-Fi claimed, radios found", ap, func(f *claimFacts) { f.Role = "access_point"; f.WifiAbsent = true; f.Radios = 2 }, "wifi_absent"},
		{"no Wi-Fi claimed, none found", ap, func(f *claimFacts) { f.Role = "access_point"; f.WifiAbsent = true }, ""},
		{"no claim made", ap, func(f *claimFacts) { f.Role = "router"; f.ClaimedRole = false }, ""},
		{"no records yet", claimFacts{Name: "New", Role: "router", ClaimedRole: true}, func(f *claimFacts) {}, ""},
		{"cabled but Wi-Fi uplink", claimFacts{Name: "Loft", ClaimedWires: true, UplinkKind: "switch",
			Observed: observedUplink{Known: true, Medium: mediumWifiBackhaul, Port: "lan1"}}, func(f *claimFacts) {}, "wiring"},
		{"port differs", claimFacts{Name: "Loft", ClaimedWires: true, UplinkKind: "switch", LocalPort: "lan2",
			Observed: observedUplink{Known: true, Medium: mediumCable, Port: "lan1"}}, func(f *claimFacts) {}, "wiring"},
		{"port same", claimFacts{Name: "Loft", ClaimedWires: true, UplinkKind: "switch", LocalPort: "lan1",
			Observed: observedUplink{Known: true, Medium: mediumCable, Port: "lan1"}}, func(f *claimFacts) {}, ""},
		{"wiring never probed", claimFacts{Name: "Loft", ClaimedWires: true, UplinkKind: "switch", LocalPort: "lan2"}, func(f *claimFacts) {}, ""},
	}
	for _, c := range cases {
		f := c.f
		c.set(&f)
		if got := claimIDs(checkClaims("d1", f)); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

const claimAPExport = "package network\n\nconfig interface 'lan'\n\toption proto 'dhcp'\n\npackage dhcp\n\nconfig dhcp 'lan'\n\toption interface 'lan'\n\toption ignore '1'\n\npackage wireless\n\nconfig wifi-device 'radio0'\n\toption type 'mac80211'\n\toption band '5g'\n\npackage system\n\nconfig system\n\toption hostname 'ap'\n"

func TestClaimCheckAnswers(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourcePoll, deviceID, "", false, claimAPExport); fail != nil {
		t.Fatalf("ingest: %v", fail)
	}
	// No claim made yet: nothing to ask.
	if qs, err := a.openClaimQuestions(ctx); err != nil || len(qs) != 0 {
		t.Fatalf("unclaimed: %v %v", qs, err)
	}
	// The user says router, serves DHCP, no Wi-Fi: three disagreements, asked one at a time.
	tx, _ := db.Begin(ctx)
	_, _ = tx.Exec(ctx, `UPDATE devices SET role='router', dhcp_host=TRUE, wifi_absent=TRUE WHERE id=$1`, deviceID)
	if err := setUserFact(ctx, tx, ufDeviceClaim, deviceID, userID, false); err != nil {
		t.Fatal(err)
	}
	_ = tx.Commit(ctx)
	qs, err := a.openClaimQuestions(ctx)
	if err != nil || claimIDs(qs) != "role,dhcp_host,wifi_absent" {
		t.Fatalf("questions: %v %v", claimIDs(qs), err)
	}
	rec := httptest.NewRecorder()
	a.getClaimChecks(rec, attentionTestRequest(http.MethodGet, "/api/claim-checks", userID, "admin", ""))
	if !strings.Contains(rec.Body.String(), `"count":3`) || !strings.Contains(rec.Body.String(), `"kind":"role"`) {
		t.Fatalf("get: %s", rec.Body.String())
	}
	answer := func(role string, q claimQuestion, choice string) int {
		body := `{"device_id":"` + q.DeviceID + `","kind":"` + q.Kind + `","signature":"` + q.Signature + `","choice":"` + choice + `"}`
		rec := httptest.NewRecorder()
		a.answerClaimCheck(rec, attentionTestRequest(http.MethodPost, "/api/claim-checks/answer", userID, role, body))
		return rec.Code
	}
	// Keep mine: nothing changes, the question goes quiet, the answer is audited and in the ledger.
	if code := answer("admin", qs[0], "mine"); code != http.StatusNoContent {
		t.Fatalf("keep: %d", code)
	}
	var role string
	_ = db.QueryRow(ctx, `SELECT role FROM devices WHERE id=$1`, deviceID).Scan(&role)
	if role != "router" {
		t.Fatalf("keep changed the role to %s", role)
	}
	if qs2, _ := a.openClaimQuestions(ctx); claimIDs(qs2) != "dhcp_host,wifi_absent" {
		t.Fatalf("after keep: %s", claimIDs(qs2))
	}
	var n int
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_events WHERE action='device.claim_check' AND resource_id=$1`, deviceID).Scan(&n)
	if n != 1 {
		t.Fatalf("audit rows = %d", n)
	}
	// A stale signature is refused.
	stale := qs[1]
	stale.Signature = "old"
	if code := answer("admin", stale, "devices"); code != http.StatusConflict {
		t.Fatalf("stale: %d", code)
	}
	// Use what the devices show for the other two.
	if code := answer("admin", qs[1], "devices"); code != http.StatusNoContent {
		t.Fatalf("use dhcp: %d", code)
	}
	if code := answer("admin", qs[2], "devices"); code != http.StatusNoContent {
		t.Fatalf("use wifi: %d", code)
	}
	var dhcp, absent bool
	_ = db.QueryRow(ctx, `SELECT dhcp_host, wifi_absent FROM devices WHERE id=$1`, deviceID).Scan(&dhcp, &absent)
	if dhcp || absent {
		t.Fatalf("devices answer not applied: dhcp=%v absent=%v", dhcp, absent)
	}
	if qs3, _ := a.openClaimQuestions(ctx); len(qs3) != 0 {
		t.Fatalf("left: %s", claimIDs(qs3))
	}
	// The kept claim asks again only when the evidence changes: now the claim itself changes.
	tx, _ = db.Begin(ctx)
	_, _ = tx.Exec(ctx, `UPDATE devices SET role='router' WHERE id=$1`, deviceID)
	_ = tx.Commit(ctx)
	if qs4, _ := a.openClaimQuestions(ctx); claimIDs(qs4) != "" {
		t.Fatalf("same claim and evidence asked again: %s", claimIDs(qs4))
	}
	tx, _ = db.Begin(ctx)
	_, _ = tx.Exec(ctx, `UPDATE devices SET role='access_point' WHERE id=$1`, deviceID)
	_ = tx.Commit(ctx)
	if qs5, _ := a.openClaimQuestions(ctx); len(qs5) != 0 {
		t.Fatalf("matching claim asked: %s", claimIDs(qs5))
	}
}

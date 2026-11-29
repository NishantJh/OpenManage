package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildIPAMViewLabelsAndNotes(t *testing.T) {
	t.Parallel()
	v := buildIPAMView(ipamInputs{
		Managed: []ipamManagedInput{{DeviceID: "d1", Name: "AP1", Address: "192.168.1.2"}},
		Notes: map[string]ipamNoteRequest{
			"192.168.1.2":  {Label: "attic AP"},
			"192.168.1.77": {Note: "spare, keep free"},
		},
	})
	byIP := map[string]ipamAddress{}
	for _, a := range v.Addresses {
		byIP[a.IP] = a
	}
	if a := byIP["192.168.1.2"]; a.Label != "attic AP" || a.Note != "" || len(a.Sources) != 2 {
		t.Fatalf("managed row = %+v", a)
	}
	if a := byIP["192.168.1.77"]; a.Note != "spare, keep free" || len(a.Sources) != 1 || a.Sources[0] != "note" {
		t.Fatalf("note-only row = %+v", a)
	}
}

func TestCleanNoteText(t *testing.T) {
	t.Parallel()
	if s, ok := cleanNoteText("  hi  ", 60, false); !ok || s != "hi" {
		t.Fatalf("got %q %v", s, ok)
	}
	if _, ok := cleanNoteText("a\nb", 60, false); ok {
		t.Fatal("newline allowed in label")
	}
	if s, ok := cleanNoteText("a\nb", 500, true); !ok || s != "a\nb" {
		t.Fatalf("got %q %v", s, ok)
	}
	if _, ok := cleanNoteText("a\x00b", 500, true); ok {
		t.Fatal("NUL allowed")
	}
	if _, ok := cleanNoteText(strings.Repeat("x", 61), 60, false); ok {
		t.Fatal("too long allowed")
	}
}

func TestPutIPAMNote(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	var uid string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role) VALUES('notes-admin','x','admin') RETURNING id::text`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	put := func(ip, body, role string) *httptest.ResponseRecorder {
		req := userRequest(http.MethodPut, "/api/ipam/notes/"+ip, body, role)
		req.SetPathValue("ip", ip)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: uid, Role: role}))
		rec := httptest.NewRecorder()
		a.putIPAMNote(rec, req)
		return rec
	}
	if rec := put("192.168.1.9", `{"label":"x"}`, "operator"); rec.Code != http.StatusForbidden {
		t.Fatalf("operator = %d", rec.Code)
	}
	for _, ip := range []string{"nope", "::1", "300.1.1.1"} {
		if rec := put(ip, `{"label":"x"}`, "admin"); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d", ip, rec.Code)
		}
	}
	if rec := put("192.168.1.9", `{"label":"`+strings.Repeat("x", 61)+`"}`, "admin"); rec.Code != http.StatusBadRequest {
		t.Fatalf("long label = %d", rec.Code)
	}
	if rec := put("192.168.1.9", `{"label":"printer","note":"office, shelf 2"}`, "admin"); rec.Code != http.StatusOK {
		t.Fatalf("save = %d %s", rec.Code, rec.Body.String())
	}
	rec := httptest.NewRecorder()
	a.listIPAM(rec, userRequest(http.MethodGet, "/api/ipam", "", "readonly"))
	var v ipamView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ad := range v.Addresses {
		if ad.IP == "192.168.1.9" && ad.Label == "printer" && ad.Note == "office, shelf 2" {
			found = true
		}
	}
	if !found {
		t.Fatalf("note missing for readonly: %s", rec.Body.String())
	}
	var audits int
	var details string
	if err := a.db.QueryRow(ctx, `SELECT count(*), COALESCE(max(details::text),'') FROM audit_events WHERE action='ipam.note.update' AND resource_id='192.168.1.9'`).Scan(&audits, &details); err != nil {
		t.Fatal(err)
	}
	if audits != 1 || strings.Contains(details, "printer") || strings.Contains(details, "shelf") {
		t.Fatalf("audit = %d %s", audits, details)
	}
	if rec := put("192.168.1.9", `{"label":" ","note":""}`, "admin"); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d", rec.Code)
	}
	var n int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM ipam_notes WHERE ip='192.168.1.9'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("remaining = %d %v", n, err)
	}
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='ipam.note.delete'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("delete audit = %d %v", n, err)
	}
}

func TestNoteOnlyRowsDoNotAffectChecks(t *testing.T) {
	t.Parallel()
	cfg, err := parseUCIExport("package network\n\nconfig interface 'lan'\n\toption proto 'static'\n\toption ipaddr '192.168.1.1'\n\toption netmask '255.255.255.0'\n")
	if err != nil {
		t.Fatal(err)
	}
	in := ipamInputs{
		Routers: []ipamRouterInput{{DeviceID: "r", Name: "R", Cfg: cfg}},
		Notes:   map[string]ipamNoteRequest{"192.168.1.50": {Note: "spare"}, "10.9.9.9": {Note: "elsewhere"}},
	}
	v := buildIPAMView(in)
	for _, c := range v.Conflicts {
		if c.IP == "10.9.9.9" || c.IP == "192.168.1.50" {
			t.Fatalf("conflict for note-only row: %+v", c)
		}
	}
	ip, _, _ := ipamFreeAddress(v, "192.168.1.0/24", "192.168.1.50", "192.168.1.50")
	if ip != "192.168.1.50" {
		t.Fatalf("free = %q", ip)
	}
}

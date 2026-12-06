package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The reach route reads the store only: floor plan, placements, stored radio bands, calibration.
// These tests need a disposable PostgreSQL (OPENMANAGE_TEST_DATABASE_URL); they skip otherwise.
func TestFloorPlanReachRoute(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	for _, rec := range []struct{ id, band string }{
		{ids["AP1"], "5g"},
		{ids["AP2"], "2g"},
	} {
		if _, err := a.db.Exec(ctx, `INSERT INTO device_records(device_id,category,entity,key,fields,source,read_at)
			VALUES($1,'wifi','radio','radio0',$2,'test',now())`, rec.id, `{"band":"`+rec.band+`"}`); err != nil {
			t.Fatal(err)
		}
	}
	layout := `{"rooms":[{"id":"a","name":"Living room","x":0,"y":0,"w":6,"h":4,"walls":{"n":"glass","e":"brick"}},
		{"id":"b","name":"Kitchen","x":6,"y":0,"w":4,"h":4}],
		"placements":[{"device_id":"` + ids["AP1"] + `","x":3,"y":2},{"device_id":"` + ids["AP2"] + `","x":8,"y":2}]}`
	if _, err := a.db.Exec(ctx, `UPDATE floor_plan SET layout=$1 WHERE id=TRUE`, []byte(layout)); err != nil {
		t.Fatal(err)
	}

	call := func(role, query string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/floor-plan/reach"+query, nil)
		if role != "" {
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
		}
		rec := httptest.NewRecorder()
		a.floorPlanReach(rec, req)
		return rec
	}

	rec := call("readonly", "?band=5")
	if rec.Code != http.StatusOK {
		t.Fatalf("5 GHz status %d: %s", rec.Code, rec.Body)
	}
	var got reachResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Band != "5" || len(got.APs) != 1 || got.APs[0].DeviceID != ids["AP1"] {
		t.Fatalf("5 GHz result = %+v", got)
	}
	if got.Floors["strong"] != coverageGoodDBM || got.Floors["usable"] != coverageFairDBM || got.Floors["weak"] != coverageWeakDBM {
		t.Fatalf("floors = %v", got.Floors)
	}
	for _, name := range []string{"strong", "usable", "weak"} {
		if len(got.APs[0].Rays[name]) != reachRayCount {
			t.Fatalf("%s rays = %d", name, len(got.APs[0].Rays[name]))
		}
	}
	if len(rec.Body.Bytes()) > 100*1024 {
		t.Fatalf("response is %d bytes", rec.Body.Len())
	}

	rec = call("admin", "?band=2.4")
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("2.4 GHz: %d %s", rec.Code, rec.Body)
	}
	if got.Band != "2.4" || len(got.APs) != 1 || got.APs[0].DeviceID != ids["AP2"] {
		t.Fatalf("2.4 GHz result = %+v", got)
	}

	if rec := call("admin", "?band=9"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad band status %d", rec.Code)
	}
	if rec := call("viewer", "?band=5"); rec.Code != http.StatusForbidden {
		t.Fatalf("role without the permission: %d", rec.Code)
	}
	if rec := call("", "?band=5"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated: %d", rec.Code)
	}
}

func TestFloorPlanReachExcludesWifiAbsentAndDisabledRadios(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `UPDATE devices SET wifi_absent=TRUE WHERE id=$1`, ids["AP2"]); err != nil {
		t.Fatal(err)
	}
	for _, rec := range []struct{ id, fields string }{
		{ids["AP1"], `{"band":"5g"}`},
		{ids["AP2"], `{"band":"5g"}`},
		{ids["AP3"], `{"band":"5g","disabled":"1"}`},
	} {
		if _, err := a.db.Exec(ctx, `INSERT INTO device_records(device_id,category,entity,key,fields,source,read_at)
			VALUES($1,'wifi','radio','radio0',$2,'test',now())`, rec.id, rec.fields); err != nil {
			t.Fatal(err)
		}
	}
	layout := `{"rooms":[{"id":"a","name":"Living room","x":0,"y":0,"w":10,"h":4}],
		"placements":[{"device_id":"` + ids["AP1"] + `","x":2,"y":2},{"device_id":"` + ids["AP2"] + `","x":5,"y":2},{"device_id":"` + ids["AP3"] + `","x":8,"y":2}]}`
	if _, err := a.db.Exec(ctx, `UPDATE floor_plan SET layout=$1 WHERE id=TRUE`, []byte(layout)); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/floor-plan/reach?band=5", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: "admin"}))
	rec := httptest.NewRecorder()
	a.floorPlanReach(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("5 GHz status %d: %s", rec.Code, rec.Body)
	}
	var got reachResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.APs) != 1 || got.APs[0].DeviceID != ids["AP1"] {
		t.Fatalf("got APs = %+v, want only AP1 (%s)", got.APs, ids["AP1"])
	}

	// Only AP1 + AP2 (wifi_absent) placed: floorPlanReadAPSignals skips AP2, so < 2 APs remain.
	layout2 := `{"rooms":[{"id":"a","name":"Living room","x":0,"y":0,"w":10,"h":4}],
		"placements":[{"device_id":"` + ids["AP1"] + `","x":2,"y":2},{"device_id":"` + ids["AP2"] + `","x":5,"y":2}]}`
	if _, err := a.db.Exec(ctx, `UPDATE floor_plan SET layout=$1 WHERE id=TRUE`, []byte(layout2)); err != nil {
		t.Fatal(err)
	}
	req2 := httptest.NewRequest(http.MethodPost, "/api/floor-plan/reach/readings", bytes.NewBufferString(`{"scan":false}`))
	req2 = req2.WithContext(context.WithValue(req2.Context(), userContextKey, authUser{ID: "u", Role: "admin"}))
	rec2 := httptest.NewRecorder()
	a.floorPlanReadAPSignals(rec2, req2)
	if rec2.Code != http.StatusConflict {
		t.Fatalf("read signals status %d: %s, want 409", rec2.Code, rec2.Body)
	}
}

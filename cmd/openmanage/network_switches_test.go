package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNetworkSwitchCRUD(t *testing.T) {
	db := newEnrollmentTestDB(t)
	_, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	admin := authUser{ID: userID, Username: "admin", Role: "admin"}
	call := func(handler http.HandlerFunc, method, body string, user authUser, id string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/network/switches", strings.NewReader(body))
		if id != "" {
			req.SetPathValue("id", id)
		}
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, user))
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec
	}

	rec := call(a.createNetworkSwitch, http.MethodPost,
		`{"name":"Garage switch","address":"192.168.1.20","port_count":8,"notes":"Unmanaged 8-port switch."}`, admin, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	var created networkSwitch
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" || created.Name != "Garage switch" || created.PortCount != 8 {
		t.Fatalf("created = %+v %v", created, err)
	}

	rec = call(a.listNetworkSwitches, http.MethodGet, "", authUser{ID: userID, Role: "readonly"}, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"Garage switch"`) {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}

	rec = call(a.updateNetworkSwitch, http.MethodPatch, `{"name":"Garage rack","port_count":16}`, admin, created.ID)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"Garage rack"`) || !strings.Contains(rec.Body.String(), `"port_count":16`) {
		t.Fatalf("update = %d %s", rec.Code, rec.Body.String())
	}

	var actions int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM audit_events
		WHERE action IN ('network.switch.create','network.switch.update','network.switch.delete')`).Scan(&actions); err != nil || actions != 2 {
		t.Fatalf("audit events = %d %v", actions, err)
	}

	rec = call(a.deleteNetworkSwitch, http.MethodDelete, "", admin, created.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	rec = call(a.listNetworkSwitches, http.MethodGet, "", admin, "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("list after delete = %d %s", rec.Code, rec.Body.String())
	}
	if rec = call(a.deleteNetworkSwitch, http.MethodDelete, "", admin, created.ID); rec.Code != http.StatusNotFound {
		t.Fatalf("second delete = %d, want 404", rec.Code)
	}
}

func TestNetworkSwitchValidationAndAuth(t *testing.T) {
	db := newEnrollmentTestDB(t)
	_, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	admin := authUser{ID: userID, Username: "admin", Role: "admin"}
	create := func(body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/network/switches", strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, admin))
		rec := httptest.NewRecorder()
		a.createNetworkSwitch(rec, req)
		return rec.Code
	}
	for _, body := range []string{
		`{"name":""}`,
		`{"name":"` + strings.Repeat("a", 65) + `"}`,
		`{"name":"Garage","address":"not a host name"}`,
		`{"name":"Garage","port_count":129}`,
		`{"name":"Garage","notes":"` + strings.Repeat("a", 501) + `"}`,
	} {
		if code := create(body); code != http.StatusBadRequest {
			t.Errorf("create %s = %d, want 400", body, code)
		}
	}

	operator := authUser{ID: userID, Username: "operator", Role: "operator"}
	req := httptest.NewRequest(http.MethodPost, "/api/network/switches", strings.NewReader(`{"name":"Garage"}`))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, operator))
	rec := httptest.NewRecorder()
	a.createNetworkSwitch(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("operator create = %d, want 403", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/network/switches", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, operator))
	rec = httptest.NewRecorder()
	a.listNetworkSwitches(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("operator list = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	a.listNetworkSwitches(rec, httptest.NewRequest(http.MethodGet, "/api/network/switches", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous list = %d, want 401", rec.Code)
	}
}

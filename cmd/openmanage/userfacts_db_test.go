package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A user edit records who and when, bumps the state version, and shows up in the snapshot.
// Removing the thing drops the ledger row.
func TestUserEditsReachLedgerAndSnapshot(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	before := a.stateVersion(ctx)

	put := func(body string) {
		t.Helper()
		req := attentionTestRequest(http.MethodPut, "/api/ipam/notes/192.168.1.9", userID, "admin", body)
		req.SetPathValue("ip", "192.168.1.9")
		rec := httptest.NewRecorder()
		a.putIPAMNote(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("put note: %d %s", rec.Code, rec.Body)
		}
	}
	put(`{"label":"printer","note":"shelf 2"}`)
	if a.stateVersion(ctx) <= before {
		t.Fatal("state_version did not move")
	}
	st, err := a.loadNetworkState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var found *userFactView
	for i := range st.UserFacts {
		if st.UserFacts[i].Kind == ufIPAMNote && st.UserFacts[i].Key == "192.168.1.9" {
			found = &st.UserFacts[i]
		}
	}
	if found == nil || found.UpdatedBy != "admin" || found.UpdatedAt.IsZero() {
		t.Fatalf("user_facts = %+v", st.UserFacts)
	}

	// Clearing the note removes the thing, so the ledger row goes.
	put(`{"label":"","note":""}`)
	st, err = a.loadNetworkState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range st.UserFacts {
		if f.Kind == ufIPAMNote {
			t.Fatalf("ledger row kept after removal: %+v", f)
		}
	}

	// A claim about a device (role) is recorded under the device.
	req := attentionTestRequest(http.MethodPatch, "/api/devices/x/role", userID, "admin", `{"role":"access_point"}`)
	req.SetPathValue("id", deviceID)
	rec := httptest.NewRecorder()
	a.updateDeviceRole(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("role: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM user_facts WHERE kind=$1 AND key=$2`, ufDeviceClaim, deviceID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("claim row = %d %v", n, err)
	}

	// A failed write leaves no ledger row and does not move the version.
	v := a.stateVersion(ctx)
	bad := attentionTestRequest(http.MethodPut, "/api/ipam/notes/nope", userID, "admin", `{"label":"x"}`)
	bad.SetPathValue("ip", "nope")
	rec = httptest.NewRecorder()
	a.putIPAMNote(rec, bad)
	if rec.Code != http.StatusBadRequest || a.stateVersion(ctx) != v {
		t.Fatalf("bad write: %d version %d->%d", rec.Code, v, a.stateVersion(ctx))
	}
}

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Only an applied run that was not undone feeds the before/after comparison.
func TestLearnedLoadsAppliedRunsNotUndone(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	_, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ctx := context.Background()
	var kept, undone int64
	for _, q := range []struct {
		ssid string
		id   *int64
	}{{"Kept", &kept}, {"Undone", &undone}} {
		if err := db.QueryRow(ctx, `INSERT INTO roaming_profile_runs (kind,ssid,status,created_by,finished_at)
			VALUES('apply',$1,'applied',$2,NOW()) RETURNING id`, q.ssid, userID).Scan(q.id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO roaming_profile_runs (kind,ssid,status,source_run_id,created_by,finished_at)
		VALUES('undo','Undone','applied',$1,$2,NOW())`, undone, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO roaming_profile_runs (kind,ssid,status,created_by) VALUES('apply','Preview','previewed',$1)`, userID); err != nil {
		t.Fatal(err)
	}
	in, err := a.loadLearnedInput(ctx, advBase)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Applied) != 1 || in.Applied[0].ID != kept {
		t.Fatalf("applied runs: %+v", in.Applied)
	}
}

func TestLearnedEndpointNeedsRole(t *testing.T) {
	t.Parallel()
	a := &app{}
	w := httptest.NewRecorder()
	a.wifiRoamingLearned(w, httptest.NewRequest("GET", "/api/wifi/roaming-learned", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("code %d", w.Code)
	}
}

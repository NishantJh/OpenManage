package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// An outside change is listed as unreviewed, "Keep it" reviews it, the attention card goes
// away, the state version moves, and our own change is listed as reviewed.
func TestDeviceChangesListAndKeepIt(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	a.ingestOutsideChange(ctx, deviceID, configCheck{Stamp: "s1", Export: ingestWifiBase})
	a.ingestOutsideChange(ctx, deviceID, configCheck{Stamp: "s2", Export: ingestWifiNew})

	list := func(role, query string) []deviceChangeView {
		t.Helper()
		req := attentionTestRequest(http.MethodGet, "/api/device-changes"+query, userID, role, "")
		rec := httptest.NewRecorder()
		a.listDeviceChanges(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("list %s: %d %s", role, rec.Code, rec.Body)
		}
		var out struct {
			Changes []deviceChangeView `json:"changes"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Changes
	}
	got := list("readonly", "?device_id="+deviceID)
	if len(got) == 0 || !got[0].Outside || got[0].Reviewed || !strings.Contains(got[0].Summary, "NewIoT") || got[0].Source != ingestSourceOutsideChange {
		t.Fatalf("changes = %+v", got)
	}
	if len(list("admin", "?limit=1")) != 1 {
		t.Fatal("limit not applied")
	}
	rec := httptest.NewRecorder()
	a.listDeviceChanges(rec, attentionTestRequest(http.MethodGet, "/api/device-changes?limit=0", userID, "admin", ""))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad limit: %d", rec.Code)
	}

	before := a.stateVersion(ctx)
	keep := func(role string) *httptest.ResponseRecorder {
		req := attentionTestRequest(http.MethodPost, "/api/devices/x/changes/keep", userID, role, "")
		req.SetPathValue("id", deviceID)
		rec := httptest.NewRecorder()
		a.keepOutsideChanges(rec, req)
		return rec
	}
	if r := keep("operator"); r.Code != http.StatusForbidden {
		t.Fatalf("operator keep: %d", r.Code)
	}
	if r := keep("admin"); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"acknowledged":1`) {
		t.Fatalf("keep: %d %s", r.Code, r.Body)
	}
	got = list("admin", "?device_id="+deviceID)
	if !got[0].Reviewed || !got[0].Outside {
		t.Fatalf("after keep: %+v", got[0])
	}
	if items, err := a.attentionDriftItems(ctx, time.Now()); err != nil || len(items) != 0 {
		t.Fatalf("card still there: %v %v", items, err)
	}
	if a.stateVersion(ctx) <= before {
		t.Fatal("state version did not move")
	}
	// Second Keep it is a no-op.
	if r := keep("admin"); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"acknowledged":0`) {
		t.Fatalf("second keep: %d %s", r.Code, r.Body)
	}
}

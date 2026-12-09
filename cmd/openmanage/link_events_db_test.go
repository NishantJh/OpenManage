package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Needs OPENMANAGE_TEST_DATABASE_URL (newWifiTestApp skips without it).
func TestLinkEventsRecordedFromReads(t *testing.T) {
	a, _ := newConnectionTestApp(t)
	ctx := context.Background()
	var id string
	if err := a.db.QueryRow(ctx, `SELECT id::text FROM devices WHERE name='Main router'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	read := func(up bool, speed int) vlanObservation {
		return vlanObservation{
			Kinds: map[string]string{"lan1": "ethernet"}, Links: map[string]vlanLinkState{"lan1": {Up: up, SpeedMbps: speed}},
			MemberBridge: map[string]string{}, Neighbours: map[string]string{}, FDB: map[string]string{},
		}
	}
	a.ingestPortObservation(ctx, ingestSourceRefresh, id, read(true, 1000)) // baseline
	a.ingestPortObservation(ctx, ingestSourceRefresh, id, read(true, 1000)) // same
	a.ingestPortObservation(ctx, ingestSourceRefresh, id, read(false, 0))
	a.ingestPortObservation(ctx, ingestSourceRefresh, id, read(true, 100))
	userID := connectionTestUser(t, a, "admin")
	rec := httptest.NewRecorder()
	a.listLinkEvents(rec, attentionTestRequest(http.MethodGet, "/api/network/link-events", userID, "admin", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var out struct{ Events []linkEvent }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Events) != 2 || !out.Events[0].Up || out.Events[0].SpeedMbps != 100 || out.Events[1].Up || out.Events[1].DeviceName != "Main router" {
		t.Fatalf("want newest-first up@100 then down, got %+v", out.Events)
	}
}

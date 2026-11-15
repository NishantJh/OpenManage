package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOptimizeSettingsMatch(t *testing.T) {
	cfg := uciConfig{"wireless.radio0.channel": "36", "wireless.radio0.txpower": "18"}
	changes := []advisorRadioItem{
		{Setting: "wireless.radio0.channel", OldValue: "36"},
		{Setting: "wireless.radio0.txpower", OldValue: "18"},
	}
	if !optimizeSettingsMatch(cfg, changes) {
		t.Fatal("matching values were rejected")
	}
	changes[1].OldValue = "15"
	if optimizeSettingsMatch(cfg, changes) {
		t.Fatal("a changed value was accepted")
	}
	if !optimizeSettingsMatch(cfg, []advisorRadioItem{{Setting: "wireless.radio0.disabled", OldValue: ""}}) {
		t.Fatal("an absent option should match an empty old value")
	}
}

func TestRunWifiOptimizeItemsAllApplied(t *testing.T) {
	items := []optimizeApplyItem{{ID: 1, Kind: "roaming"}, {ID: 2, Kind: "channel"}, {ID: 3, Kind: "power"}}
	settles := 0
	seen := []int64{}
	results := []optimizeApplyResult{}
	status, _ := runWifiOptimizeItems(context.Background(), items,
		func(_ context.Context, item optimizeApplyItem, _ bool) (string, string, int64) {
			seen = append(seen, item.ID)
			return "applied", "ok", 0
		},
		func(context.Context) error { settles++; return nil },
		func(r optimizeApplyResult) { results = append(results, r) })
	if status != "applied" || settles != 2 || len(results) != 3 {
		t.Fatalf("status=%q settles=%d results=%d", status, settles, len(results))
	}
	if seen[0] != 1 || seen[1] != 2 || seen[2] != 3 {
		t.Fatalf("order = %v", seen)
	}
}

func TestRunWifiOptimizeItemsStopsOnFailure(t *testing.T) {
	items := []optimizeApplyItem{{ID: 1, Kind: "roaming"}, {ID: 2, Kind: "channel"}, {ID: 3, Kind: "power"}}
	settles := 0
	results := []optimizeApplyResult{}
	status, detail := runWifiOptimizeItems(context.Background(), items,
		func(_ context.Context, item optimizeApplyItem, _ bool) (string, string, int64) {
			if item.ID == 2 {
				return "failed", "device refused", 9
			}
			return "applied", "ok", 0
		},
		func(context.Context) error { settles++; return nil },
		func(r optimizeApplyResult) { results = append(results, r) })
	if status != "partially_applied" || settles != 1 || detail == "" {
		t.Fatalf("status=%q settles=%d detail=%q", status, settles, detail)
	}
	if len(results) != 3 || results[2].Status != "skipped" || !strings.Contains(results[2].Detail, "Not attempted") {
		t.Fatalf("remaining result = %+v", results)
	}
	if results[1].BatchID != 9 {
		t.Fatalf("batch id = %d", results[1].BatchID)
	}
}

func TestRunWifiOptimizeItemsSkipsChangedAfterWrite(t *testing.T) {
	items := []optimizeApplyItem{{ID: 1, Kind: "roaming"}, {ID: 2, Kind: "channel"}, {ID: 3, Kind: "power"}}
	writtenAt := map[int64]bool{}
	settles := 0
	status, _ := runWifiOptimizeItems(context.Background(), items,
		func(_ context.Context, item optimizeApplyItem, written bool) (string, string, int64) {
			writtenAt[item.ID] = written
			if item.ID == 2 {
				return "skipped", "device changed", 0
			}
			return "applied", "ok", 0
		},
		func(context.Context) error { settles++; return nil },
		func(optimizeApplyResult) {})
	if status != "partially_applied" || writtenAt[1] || !writtenAt[2] || !writtenAt[3] {
		t.Fatalf("status=%q written=%v", status, writtenAt)
	}
	if settles != 1 {
		t.Fatalf("settles = %d, want 1 (after the first applied item)", settles)
	}
}

func TestOptimizePreflight(t *testing.T) {
	items := []optimizeApplyItem{{Kind: "channel", DeviceID: "d1", DeviceName: "Hall AP",
		Changes: []advisorRadioItem{{Setting: "wireless.radio0.channel", OldValue: "36"}}}}
	read := func(context.Context, string) (uciConfig, error) {
		return uciConfig{"wireless.radio0.channel": "36"}, nil
	}
	if detail, ok := optimizePreflightWith(context.Background(), items, read); !ok {
		t.Fatalf("matching config refused: %s", detail)
	}
	changed := func(context.Context, string) (uciConfig, error) {
		return uciConfig{"wireless.radio0.channel": "44"}, nil
	}
	if detail, ok := optimizePreflightWith(context.Background(), items, changed); ok || !strings.Contains(detail, "Hall AP") {
		t.Fatalf("mismatch = %q, %v", detail, ok)
	}
	unreachable := func(context.Context, string) (uciConfig, error) { return nil, errors.New("no route") }
	if detail, ok := optimizePreflightWith(context.Background(), items, unreachable); ok || !strings.Contains(detail, "Could not read") {
		t.Fatalf("read error = %q, %v", detail, ok)
	}
}

func TestRunRoamingEntriesSettlesBetweenAPs(t *testing.T) {
	entries := []roamingEntry{
		{DeviceID: "a", DeviceName: "Hall AP", Status: entryReady},
		{DeviceID: "b", DeviceName: "Loft AP", Status: entryReady},
	}
	settles := 0
	apply := func(_ context.Context, e roamingEntry) (string, string) { return "applied", "" }
	status, _ := runRoamingEntriesSettle(context.Background(), entries, apply, func([]roamingEntry) {}, func(context.Context) error {
		settles++
		return nil
	})
	if status != "applied" || settles != 1 {
		t.Fatalf("status=%q settles=%d", status, settles)
	}
}

func TestIsWifiOptimizeApply(t *testing.T) {
	yes := httptest.NewRequest(http.MethodPost, "/api/wifi/optimize/12/apply", nil)
	if !isWifiOptimizeApply(yes) {
		t.Fatal("apply path was not recognized")
	}
	no := httptest.NewRequest(http.MethodPost, "/api/wifi/optimize/12/apply/x", nil)
	if isWifiOptimizeApply(no) {
		t.Fatal("a longer path was recognized as apply")
	}
}

func TestOptimizeApplyValidation(t *testing.T) {
	call := func(body, role string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/wifi/optimize/1/apply", strings.NewReader(body))
		req.SetPathValue("id", "1")
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: testUserID, Role: role}))
		rec := httptest.NewRecorder()
		(&app{}).applyWifiOptimize(rec, req)
		return rec
	}
	if rec := call(`{"items":[1]}`, "admin"); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing ack = %d", rec.Code)
	}
	if rec := call(`{"items":[],"acknowledge_disconnect":true}`, "admin"); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty items = %d", rec.Code)
	}
	if rec := call(`{"items":[1],"acknowledge_disconnect":true}`, "readonly"); rec.Code != http.StatusForbidden {
		t.Fatalf("readonly = %d", rec.Code)
	}
	undo := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/wifi/optimize/1/undo", strings.NewReader(body))
		req.SetPathValue("id", "1")
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: testUserID, Role: "admin"}))
		rec := httptest.NewRecorder()
		(&app{}).undoWifiOptimize(rec, req)
		return rec
	}
	if rec := undo(`{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("undo without ack = %d", rec.Code)
	}
	acRunning.Store(true)
	defer acRunning.Store(false)
	if rec := undo(`{"acknowledge_disconnect":true}`); rec.Code != http.StatusConflict {
		t.Fatalf("undo while auto channel runs = %d", rec.Code)
	}
}

func TestOptimizeApplyClaimMarksUnselected(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	a := &app{db: db}
	var runID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_optimize_runs(status,expires_at)
		VALUES('previewed',NOW() + INTERVAL '10 minutes') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	var first, second int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_optimize_items(run_id,position,kind,ssid,changes,notice,status)
		VALUES($1,1,'roaming','Home','[]','notice','planned') RETURNING id`, runID).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO wifi_optimize_items(run_id,position,kind,ssid,changes,notice,status)
		VALUES($1,2,'roaming','Guest','[]','notice','planned') RETURNING id`, runID).Scan(&second); err != nil {
		t.Fatal(err)
	}
	status, msg := a.claimOptimizeApply(ctx, runID, []int64{first}, "")
	if status != 0 {
		t.Fatalf("claim: %d %s", status, msg)
	}
	var runStatus, firstStatus, secondStatus string
	if err := db.QueryRow(ctx, `SELECT status FROM wifi_optimize_runs WHERE id=$1`, runID).Scan(&runStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT status FROM wifi_optimize_items WHERE id=$1`, first).Scan(&firstStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT status FROM wifi_optimize_items WHERE id=$1`, second).Scan(&secondStatus); err != nil {
		t.Fatal(err)
	}
	if runStatus != "applying" || firstStatus != "planned" || secondStatus != "skipped" {
		t.Fatalf("run=%s first=%s second=%s", runStatus, firstStatus, secondStatus)
	}
	if status, _ := a.claimOptimizeApply(ctx, runID, []int64{first}, ""); status != http.StatusConflict {
		t.Fatalf("second claim = %d", status)
	}
}

func TestOptimizeChangeRunning(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	if a.optimizeChangeRunning(ctx) {
		t.Fatal("empty database reported a running change")
	}
	if _, err := db.Exec(ctx, `INSERT INTO wifi_optimize_runs(status,started_at,expires_at)
		VALUES('applying',NOW(),NOW() + INTERVAL '10 minutes')`); err != nil {
		t.Fatal(err)
	}
	if !a.optimizeChangeRunning(ctx) {
		t.Fatal("an applying run was not seen")
	}
	if _, err := db.Exec(ctx, `UPDATE wifi_optimize_runs SET started_at=NOW() - INTERVAL '2 hours'`); err != nil {
		t.Fatal(err)
	}
	if a.optimizeChangeRunning(ctx) {
		t.Fatal("a stale applying run still blocks changes")
	}
}

func TestOptimizeChildRoamingRunsShareExpiry(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	var roamingID, runID int64
	if err := db.QueryRow(ctx, `INSERT INTO roaming_profile_runs(kind,ssid,status,created_at)
		VALUES('apply','Home','previewed',NOW() - INTERVAL '30 minutes') RETURNING id`).Scan(&roamingID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO wifi_optimize_runs(status,expires_at)
		VALUES('previewing',NOW() + INTERVAL '10 minutes') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	if err := a.finishOptimizePreview(ctx, runID, []optimizePlannedItem{{
		Kind: "roaming", SSID: "Home", RoamingRunID: &roamingID,
		Changes: []advisorRadioItem{{Setting: "ieee80211r", NewValue: "1"}}, Notice: "notice",
	}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	var age float64
	if err := db.QueryRow(ctx, `SELECT EXTRACT(EPOCH FROM (NOW()-created_at)) FROM roaming_profile_runs WHERE id=$1`, roamingID).Scan(&age); err != nil {
		t.Fatal(err)
	}
	if age > 120 {
		t.Fatalf("child roaming run age = %.0fs, want a fresh window", age)
	}
}

func TestOptimizeUndoFailureKeepsItemApplied(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	var runID, itemID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_optimize_runs(status,started_at,expires_at)
		VALUES('undoing',NOW(),NOW() + INTERVAL '10 minutes') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO wifi_optimize_items(run_id,position,kind,ssid,changes,notice,status)
		VALUES($1,1,'channel','','[]','notice','applied') RETURNING id`, runID).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	a.runWifiOptimizeUndo(runID, "")
	var itemStatus, runStatus string
	if err := db.QueryRow(ctx, `SELECT status FROM wifi_optimize_items WHERE id=$1`, itemID).Scan(&itemStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT status FROM wifi_optimize_runs WHERE id=$1`, runID).Scan(&runStatus); err != nil {
		t.Fatal(err)
	}
	if itemStatus != "applied" || runStatus != "failed" {
		t.Fatalf("item=%s run=%s, want applied/failed", itemStatus, runStatus)
	}
}

func TestOptimizeUndoWithNothingApplied(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	var runID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_optimize_runs(status,started_at,expires_at)
		VALUES('undoing',NOW(),NOW() + INTERVAL '10 minutes') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	a.runWifiOptimizeUndo(runID, "")
	var status, detail string
	if err := db.QueryRow(ctx, `SELECT status,detail FROM wifi_optimize_runs WHERE id=$1`, runID).Scan(&status, &detail); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || !strings.Contains(detail, "nothing left") {
		t.Fatalf("run = %s %q", status, detail)
	}
}

func TestOptimizeReaperFailsStaleApply(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	var runID int64
	if err := db.QueryRow(ctx, `INSERT INTO wifi_optimize_runs(status,started_at,expires_at)
		VALUES('applying',NOW() - INTERVAL '120 minutes',NOW() + INTERVAL '10 minutes') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	if err := reapWifiOptimizeRuns(ctx, db); err != nil {
		t.Fatal(err)
	}
	view, err := a.loadOptimizeRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != "failed" || !strings.Contains(view.Detail, "interrupted") {
		t.Fatalf("view = %+v", view)
	}
}

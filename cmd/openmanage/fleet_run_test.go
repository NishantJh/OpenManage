package main

import (
	"net/http"
	"testing"
)

func TestFindFleetUndoSource(t *testing.T) {
	t.Parallel()
	yes, no := true, false
	blocked := "A newer run is still in effect."
	runs := []fleetRunRef{
		{ID: 1, Kind: "apply", CanUndo: &no, Blocked: &blocked},
		{ID: 2, Kind: "apply", CanUndo: &yes},
		{ID: 3, Kind: "undo", CanUndo: &no},
	}
	ref := func(r fleetRunRef) fleetRunRef { return r }
	cases := []struct {
		name    string
		runID   int64
		code    int
		message string
	}{
		{name: "ready", runID: 2},
		{name: "blocked", runID: 1, code: http.StatusConflict, message: blocked},
		{name: "undo run", runID: 3, code: http.StatusNotFound, message: "run not found"},
		{name: "missing", runID: 9, code: http.StatusNotFound, message: "run not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, code, msg := findFleetUndoSource(runs, tc.runID, ref, "run not found", "nothing to undo")
			if code != tc.code || msg != tc.message {
				t.Fatalf("got (%d, %q), want (%d, %q)", code, msg, tc.code, tc.message)
			}
		})
	}
}

func TestFindFleetUndoSourceFallsBackWhenNothingChanged(t *testing.T) {
	t.Parallel()
	no := false
	runs := []fleetRunRef{{ID: 1, Kind: "apply", CanUndo: &no}}
	_, code, msg := findFleetUndoSource(runs, 1, func(r fleetRunRef) fleetRunRef { return r }, "run not found", "nothing to undo")
	if code != http.StatusConflict || msg != "nothing to undo" {
		t.Fatalf("got (%d, %q), want (%d, %q)", code, msg, http.StatusConflict, "nothing to undo")
	}
}

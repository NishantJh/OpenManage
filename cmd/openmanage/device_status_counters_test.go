package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// fw4 can answer with no named counters. The read must return an empty list, not null, so
// the Status tab can show its plain "no counters" line.
func TestStatusSnapshotEmptySlicesMarshalAsArrays(t *testing.T) {
	t.Parallel()
	snap := statusSnapshot{Routes: []statusRoute{}, Counters: []string{}}
	snap.Processes.Rows = []string{}
	b, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`"routes":null`, `"counters":null`, `"rows":null`} {
		if strings.Contains(string(b), bad) {
			t.Fatalf("snapshot has %s: %s", bad, b)
		}
	}
	if got := parseStatusCounters(""); got == nil || len(got) != 0 {
		t.Fatalf("empty counters = %#v", got)
	}
	if got := parseStatusRoutes(""); got == nil || len(got) != 0 {
		t.Fatalf("empty routes = %#v", got)
	}
	if got := parseStatusProcesses(""); got.Rows == nil || len(got.Rows) != 0 {
		t.Fatalf("empty processes = %#v", got)
	}
}

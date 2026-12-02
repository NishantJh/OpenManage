package main

import (
	"encoding/json"
	"testing"
)

func rawPrefs(t *testing.T, s string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCheckUIPrefs(t *testing.T) {
	t.Parallel()
	if _, msg := checkUIPrefs(rawPrefs(t, `{"simple_mode":false,"pins":["home","devices"],"home_order":["home"],"home_hidden":["usage"],"table_cols":{"devices":["name","status"]}}`)); msg != "" {
		t.Fatalf("valid prefs refused: %s", msg)
	}
	bad := []string{
		`{"pins":"home"}`,
		`{"pins":["Home"]}`,
		`{"pins":["ok",1]}`,
		`{"table_cols":["name"]}`,
		`{"table_cols":{"Devices":["name"]}}`,
		`{"table_cols":{"devices":["name with space"]}}`,
		`{"other":1}`,
		`{"simple_mode":"yes"}`,
	}
	for _, body := range bad {
		if _, msg := checkUIPrefs(rawPrefs(t, body)); msg == "" {
			t.Errorf("%s: expected refusal", body)
		}
	}
}

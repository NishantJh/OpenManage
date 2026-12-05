package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestNormalizeJSONFillsNilListsAndMaps(t *testing.T) {
	type inner struct {
		Items []string          `json:"items"`
		Tags  map[string]string `json:"tags"`
	}
	type outer struct {
		Name   string            `json:"name"`
		Items  []int             `json:"items"`
		Tags   map[string]string `json:"tags"`
		Inner  inner             `json:"inner"`
		Ptr    *inner            `json:"ptr"`
		When   time.Time         `json:"when"`
		Binary []byte            `json:"binary"`
	}
	in := outer{Name: "x", When: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)}
	b, err := json.Marshal(normalizeJSON(in))
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	for _, want := range []string{`"items":[]`, `"tags":{}`, `"inner":{"items":[],"tags":{}}`, `"ptr":null`, `"binary":null`} {
		if !strings.Contains(got, want) {
			t.Errorf("normalized JSON missing %s: %s", want, got)
		}
	}
	if !strings.Contains(got, `"when":"2026-12-05T12:00:00Z"`) {
		t.Errorf("time.Time must keep its own encoding: %s", got)
	}
}

func TestNormalizeJSONKeepsNonNilLists(t *testing.T) {
	type row struct {
		Items []string `json:"items"`
	}
	b, err := json.Marshal(normalizeJSON(row{Items: []string{"a"}}))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"items":["a"]}` {
		t.Errorf("got %s", b)
	}
}

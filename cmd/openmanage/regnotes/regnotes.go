// Package regnotes holds the cited, owner-reviewed radar-region notes for countries whose
// upstream regulatory database has DFS-flagged rules but no radar region (dfs-global Layer 4).
// The list changes only by pull request. Only entries with state "verified" offer a fix.
package regnotes

import (
	_ "embed"
	"encoding/json"
)

//go:embed regnotes.json
var raw []byte

// Note is one reviewed country entry.
type Note struct {
	Country      string `json:"country"`
	Name         string `json:"name"`
	Region       string `json:"region"` // ETSI, FCC or JP
	State        string `json:"state"`  // proposed, verified or upstream
	Rule         string `json:"rule"`
	RuleURL      string `json:"rule_url"`
	RegionSource string `json:"region_source"`
	TPC          string `json:"tpc"`
	Reviewer     string `json:"reviewer"`
	Reviewed     string `json:"reviewed"`
	Upstream     string `json:"upstream"`
}

var notes = mustLoad()

func mustLoad() map[string]Note {
	var list []Note
	if err := json.Unmarshal(raw, &list); err != nil {
		panic("regnotes.json: " + err.Error())
	}
	out := make(map[string]Note, len(list))
	for _, n := range list {
		out[n.Country] = n
	}
	return out
}

// Verified returns the verified note for a country, if any. Anything else offers no fix.
func Verified(country string) (Note, bool) {
	n, ok := notes[country]
	if !ok || n.State != "verified" {
		return Note{}, false
	}
	return n, true
}

// All returns every note, for tests.
func All() []Note {
	out := make([]Note, 0, len(notes))
	for _, n := range notes {
		out = append(out, n)
	}
	return out
}

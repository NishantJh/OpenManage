package advisor

import (
	"testing"
	"time"
)

func TestChannelsOverlap(t *testing.T) {
	cases := []struct {
		band string
		a, b int
		want bool
	}{
		{"2g", 1, 5, true},
		{"2g", 1, 6, false},
		{"2g", 1, 7, false},
		{"5g", 36, 40, false},
		{"5g", 36, 36, true},
		{"6g", 37, 37, true},
	}
	for _, c := range cases {
		if got := ChannelsOverlap(c.band, c.a, c.b); got != c.want {
			t.Errorf("ChannelsOverlap(%q, %d, %d) = %v, want %v", c.band, c.a, c.b, got, c.want)
		}
	}
}

func TestDFSChannel(t *testing.T) {
	cases := []struct {
		band string
		ch   int
		want bool
	}{
		{"5g", 36, false}, {"5g", 52, true}, {"5g", 100, true},
		{"5g", 149, false}, {"2g", 52, false},
	}
	for _, c := range cases {
		if got := DFSChannel(c.band, c.ch); got != c.want {
			t.Errorf("DFSChannel(%q, %d) = %v, want %v", c.band, c.ch, got, c.want)
		}
	}
}

func TestRound1AndKeys(t *testing.T) {
	if Round1(1.25) != 1.3 || Round1(1.24) != 1.2 {
		t.Errorf("Round1 = %v, %v", Round1(1.25), Round1(1.24))
	}
	if got := Keys(map[string]int{"b": 2, "a": 1}); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("Keys = %#v", got)
	}
}

func TestAnalyzeEmptyKeepsArrays(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	rep := Analyze(Input{}, now)
	if rep.Types == nil || rep.Suggestions == nil {
		t.Fatalf("types and suggestions must be non-nil: %+v", rep)
	}
	if rep.HoursSeen != 0 {
		t.Fatalf("unexpected report: %+v", rep)
	}
}

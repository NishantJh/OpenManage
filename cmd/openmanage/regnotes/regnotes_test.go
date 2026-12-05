package regnotes

import "testing"

func TestEveryNoteIsCitedAndReviewed(t *testing.T) {
	for _, n := range notes {
		if len(n.Country) != 2 || n.Rule == "" || n.RuleURL == "" || n.RegionSource == "" || n.Reviewer == "" || n.Reviewed == "" {
			t.Errorf("note %q is missing a citation or review: %+v", n.Country, n)
		}
		if n.Region != "ETSI" && n.Region != "FCC" && n.Region != "JP" {
			t.Errorf("note %q has region %q", n.Country, n.Region)
		}
	}
}

func TestIndiaIsVerifiedEtsiAndOthersHaveNoFix(t *testing.T) {
	n, ok := Verified("IN")
	if !ok || n.Region != "ETSI" {
		t.Fatalf("IN note = %+v, %v", n, ok)
	}
	if _, ok := Verified("US"); ok {
		t.Fatal("a country without a note must offer no fix")
	}
}

package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTruncateKeepsCharactersWhole(t *testing.T) {
	got := truncate("aé", 2) // é is two bytes, so only "a" fits
	if got != "a" || !utf8.ValidString(got) {
		t.Fatalf("truncate = %q", got)
	}
	if truncate("abc", 5) != "abc" || truncate("abcdef", 3) != "abc" {
		t.Fatal("plain cut wrong")
	}
}

func TestOneSSIDValidator(t *testing.T) {
	for _, ok := range []string{"Home", "Café", strings.Repeat("a", 32)} {
		if !validSSID(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", strings.Repeat("a", 33), "a\x00b", "a\x7fb", "a\u0085b", "\xff"} {
		if validSSID(bad) {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestPlural(t *testing.T) {
	if plural(1, "hour", "hours") != "1 hour" || plural(3, "hour", "hours") != "3 hours" {
		t.Fatal("plural wrong")
	}
}

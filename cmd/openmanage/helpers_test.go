package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTruncateKeepsCharactersWhole(t *testing.T) {
	t.Parallel()
	got := truncate("aé", 2) // é is two bytes, so only "a" fits
	if got != "a" || !utf8.ValidString(got) {
		t.Fatalf("truncate = %q", got)
	}
	if truncate("abc", 5) != "abc" || truncate("abcdef", 3) != "abc" {
		t.Fatal("plain cut wrong")
	}
}

func TestOneSSIDValidator(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	if plural(1, "hour", "hours") != "1 hour" || plural(3, "hour", "hours") != "3 hours" {
		t.Fatal("plural wrong")
	}
}

func TestDecodeJSONBodyAllowEmpty(t *testing.T) {
	t.Parallel()
	decode := func(body string, opts ...bodyOption) error {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		var dst struct{ A int }
		return decodeJSONBody(httptest.NewRecorder(), r, 100, &dst, opts...)
	}
	if decode("") == nil {
		t.Error("empty body should fail by default")
	}
	if err := decode("", allowEmpty); err != nil {
		t.Errorf("empty body with allowEmpty: %v", err)
	}
	if decode(`{"A":1}{}`, allowEmpty) == nil || decode(`{"B":1}`, allowEmpty) == nil {
		t.Error("trailing data and unknown fields must still fail")
	}
}

func TestPathDeviceID(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.SetPathValue("id", "nope")
	w := httptest.NewRecorder()
	if _, ok := pathDeviceID(w, r); ok || w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: ok=%v code=%d", ok, w.Code)
	}
	r.SetPathValue("id", "123e4567-e89b-12d3-a456-426614174000")
	if id, ok := pathDeviceID(httptest.NewRecorder(), r); !ok || id == "" {
		t.Fatal("good id refused")
	}
}

func TestActionsForFollowsPermissionTable(t *testing.T) {
	t.Parallel()
	admin, ro := actionsFor(roleAdmin), actionsFor(roleReadonly)
	has := func(list []string, a string) bool {
		for _, x := range list {
			if x == a {
				return true
			}
		}
		return false
	}
	if !has(admin, "list_users") || has(ro, "list_users") {
		t.Fatal("list_users must be admin only")
	}
	if len(ro) == 0 || len(ro) >= len(admin) {
		t.Fatalf("readonly %d, admin %d", len(ro), len(admin))
	}
	for i := 1; i < len(admin); i++ {
		if admin[i-1] >= admin[i] {
			t.Fatal("not sorted")
		}
	}
}

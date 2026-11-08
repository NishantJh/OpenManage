package main

import (
	"strings"
	"testing"
	"time"
)

func TestNewGuestKey(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		k, err := newGuestKey()
		if err != nil {
			t.Fatal(err)
		}
		if len(k) != guestPassKeyLen {
			t.Fatalf("key length = %d", len(k))
		}
		for _, c := range k {
			if !strings.ContainsRune(guestPassAlphabet, c) {
				t.Fatalf("key %q has a character outside the alphabet", k)
			}
		}
		if seen[k] {
			t.Fatalf("duplicate key %q", k)
		}
		seen[k] = true
	}
}

func TestParseGuestLifetime(t *testing.T) {
	ok := []string{"10m", "45m", "2h", "6h", "90m"}
	for _, v := range ok {
		if _, msg := parseGuestLifetime(v); msg != "" {
			t.Errorf("%q: %s", v, msg)
		}
	}
	bad := []string{"", "9m", "59s", "6h1m", "7h", "tomorrow", "-1h"}
	for _, v := range bad {
		if _, msg := parseGuestLifetime(v); msg == "" {
			t.Errorf("%q was accepted", v)
		}
	}
}

func TestParseGuestIfaceMap(t *testing.T) {
	out := `{"radio0":{"up":true,"interfaces":[{"section":"guest2g","ifname":"phy0-guest"},{"ifname":"phy0-ap0"}]},
		"radio1":{"interfaces":[{"section":"guest5g","ifname":"phy1-guest"}]}}`
	m := parseGuestIfaceMap(out)
	if m["guest2g"] != "phy0-guest" || m["guest5g"] != "phy1-guest" {
		t.Fatalf("map = %+v", m)
	}
	if _, ok := m[""]; ok || len(m) != 2 {
		t.Fatalf("unexpected entries: %+v", m)
	}
	if got := parseGuestIfaceMap("not json"); got != nil {
		t.Fatalf("invalid JSON = %+v", got)
	}
}

func TestGuestPassKeyStatus(t *testing.T) {
	now := time.Now()
	removed := now.Add(-time.Minute)
	if got := guestPassKeyStatus(now.Add(time.Hour), &removed, now); got != "removed" {
		t.Errorf("removed = %q", got)
	}
	if got := guestPassKeyStatus(now.Add(-time.Minute), nil, now); got != "expired" {
		t.Errorf("expired = %q", got)
	}
	if got := guestPassKeyStatus(now.Add(time.Hour), nil, now); got != "active" {
		t.Errorf("active = %q", got)
	}
}

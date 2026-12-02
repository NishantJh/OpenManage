package main

import "testing"

func TestSharedWifiKeyRoundTrip(t *testing.T) {
	t.Parallel()
	key := sharedWifiKey("Home Wi-Fi", "5g")
	ssid, band, ok := parseSharedWifiKey(key)
	if !ok || ssid != "Home Wi-Fi" || band != "5g" {
		t.Fatalf("got %q %q %v", ssid, band, ok)
	}
	if _, _, ok := parseSharedWifiKey("wifi-network:bad:9g"); ok {
		t.Fatal("invalid band accepted")
	}
}

func TestSharedWifiWinner(t *testing.T) {
	t.Parallel()
	profiles := []sharedWifiProfile{
		{Key: "k", ScopeKind: scopeAll},
		{Key: "k", ScopeKind: scopeRole, ScopeRef: "ap", Encryption: "sae"},
		{Key: "k", ScopeKind: scopeRole, ScopeRef: "router"},
	}
	if w := sharedWifiWinner(profiles, "k", "ap", "d1"); w == nil || w.ScopeKind != scopeRole || w.Encryption != "sae" {
		t.Fatalf("role scope must win for an access point: %+v", w)
	}
	if w := sharedWifiWinner(profiles, "k", "router", "d1"); w == nil || w.ScopeRef != "router" {
		t.Fatalf("router role scope must win: %+v", w)
	}
	if w := sharedWifiWinner(profiles, "other", "ap", "d1"); w != nil {
		t.Fatalf("unknown key must not resolve: %+v", w)
	}
}

func TestSharedWifiFingerprint(t *testing.T) {
	t.Parallel()
	key := []byte("01234567890123456789012345678901")
	a := sharedWifiFingerprint(key, "correct-horse")
	if a != sharedWifiFingerprint(key, "correct-horse") {
		t.Fatal("same passphrase must fingerprint the same")
	}
	if a == sharedWifiFingerprint(key, "other-horse") {
		t.Fatal("different passphrase must not match")
	}
	if a == sharedWifiFingerprint([]byte("another-key-012345678901234567"), "correct-horse") {
		t.Fatal("fingerprint must depend on the key")
	}
}

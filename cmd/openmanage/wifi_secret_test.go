package main

import (
	"strings"
	"testing"
)

func TestWifiPassphraseValidation(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"12345678", strings.Repeat("a", 63), "spaces and symbols !@#"} {
		if !validWifiPassphrase(ok) {
			t.Errorf("rejected %q", ok)
		}
	}
	for _, bad := range []string{"", "1234567", strings.Repeat("a", 64), "line\nbreak", "ümlaut123"} {
		if validWifiPassphrase(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestGeneratedWifiPassphrase(t *testing.T) {
	t.Parallel()
	for i := 0; i < 20; i++ {
		s, err := generateWifiPassphrase()
		if err != nil {
			t.Fatal(err)
		}
		if len(s) != 20 {
			t.Fatalf("length %d", len(s))
		}
		for _, c := range s {
			if !strings.ContainsRune(wifiSecretPassphraseAlphabet, c) {
				t.Fatalf("character %q outside alphabet", c)
			}
		}
	}
}

func TestWifiSecretOptions(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{
		"wireless.home": "wifi-iface", "wireless.home.mode": "ap", "wireless.home.ssid": "Home",
		"wireless.home.encryption": "psk2", "wireless.home.key": "old-passphrase",
		"wireless.sae": "wifi-iface", "wireless.sae.ssid": "SAE", "wireless.sae.encryption": "sae",
		"wireless.sae.sae_password": "sae-old-pass",
		"wireless.mixed":            "wifi-iface", "wireless.mixed.ssid": "Mixed", "wireless.mixed.encryption": "sae-mixed",
		"wireless.mixed.key": "same-pass", "wireless.mixed.sae_password": "same-pass",
		"wireless.bad": "wifi-iface", "wireless.bad.ssid": "Bad", "wireless.bad.encryption": "wpa2",
	}
	if _, options, current, reason := wifiSecretOptions(cfg, "home"); reason != "" || len(options) != 1 || options[0] != "key" || current["key"] != "old-passphrase" {
		t.Fatalf("psk: %v %v %v %s", options, current, reason, reason)
	}
	if _, options, _, reason := wifiSecretOptions(cfg, "sae"); reason != "" || len(options) != 1 || options[0] != "sae_password" {
		t.Fatalf("sae: %v %s", options, reason)
	}
	if _, options, _, reason := wifiSecretOptions(cfg, "mixed"); reason != "" || len(options) != 2 {
		t.Fatalf("mixed: %v %s", options, reason)
	}
	if _, _, _, reason := wifiSecretOptions(cfg, "bad"); reason == "" {
		t.Fatal("unsupported encryption must be refused")
	}
	if _, _, _, reason := wifiSecretOptions(cfg, "missing"); reason == "" {
		t.Fatal("missing section must be refused")
	}
	cfg["wireless.home.wpa_psk_file"] = "/etc/hostapd/guest.keys"
	if _, _, _, reason := wifiSecretOptions(cfg, "home"); !strings.Contains(reason, "key file") {
		t.Fatalf("key-file network must be refused, got %q", reason)
	}
	cfg["wireless.mixed.sae_password"] = "different"
	if _, _, _, reason := wifiSecretOptions(cfg, "mixed"); reason == "" {
		t.Fatal("different sae-mixed passwords must be refused")
	}
}

func TestWifiSecretCiphertext(t *testing.T) {
	t.Parallel()
	key := []byte("01234567890123456789012345678901")
	plain := []byte("correct-horse-battery")
	ct, err := sealSecret(key, plain, wifiSecretAAD("new", "dev-1", 7))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ct), string(plain)) {
		t.Fatal("ciphertext contains plaintext")
	}
	got, err := openSecret(key, ct, wifiSecretAAD("new", "dev-1", 7))
	if err != nil || string(got) != string(plain) {
		t.Fatalf("open = %q %v", got, err)
	}
	if _, err := openSecret(key, ct, wifiSecretAAD("old", "dev-1", 7)); err == nil {
		t.Fatal("wrong AAD must fail")
	}
}

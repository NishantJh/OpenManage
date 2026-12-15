package main

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNewGuestKey(t *testing.T) {
	t.Parallel()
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

func TestGuestPassChatCaption(t *testing.T) {
	t.Parallel()
	expires := time.Date(2026, 11, 20, 18, 30, 0, 0, time.UTC)
	ap := guestAP{SSID: "Guests", wifiType: "WPA", passphrase: "K4HJ2MNPQRSTUVWX"}
	caption := guestPassChatCaption(ap, expires, false)
	if !strings.Contains(caption, "Works until Fri 20 Nov 18:30 UTC") || strings.Contains(caption, "Password:") {
		t.Fatalf("caption = %q", caption)
	}
	withText := guestPassChatCaption(ap, expires, true)
	if !strings.Contains(withText, "Password: K4HJ2MNPQRSTUVWX") {
		t.Fatalf("caption with text = %q", withText)
	}
}

func TestParseGuestLifetime(t *testing.T) {
	t.Parallel()
	ok := []string{"10m", "45m", "2h", "6h", "90m", "24h", "168h", "720h"}
	for _, v := range ok {
		if _, msg := parseGuestLifetime(v); msg != "" {
			t.Errorf("%q: %s", v, msg)
		}
	}
	bad := []string{"", "9m", "59s", "721h", "tomorrow", "-1h", "0h"}
	for _, v := range bad {
		if _, msg := parseGuestLifetime(v); msg == "" {
			t.Errorf("%q was accepted", v)
		}
	}
}

func TestParseGuestIfaceMap(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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

func TestGuestPassChatIDHash(t *testing.T) {
	t.Parallel()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	if got := guestPassChatIDHash(key, "   "); got != nil {
		t.Fatalf("empty chat id = %x, want nil", got)
	}
	h1 := guestPassChatIDHash(key, "-1001234567890")
	h2 := guestPassChatIDHash(key, " -1001234567890 ")
	if len(h1) != 32 || string(h1) != string(h2) {
		t.Fatalf("hash not deterministic: %x vs %x", h1, h2)
	}
	if string(h1) == string(clientKey(key, "-1001234567890")) {
		t.Fatal("chat_id_hash must be domain-separated from wifi clientKey")
	}
}

func TestGuestExpiryBackoffOneRetry(t *testing.T) {
	var m sync.Map
	now := time.Now()
	if !guestExpiryDue(&m, "d", now) {
		t.Fatal("first attempt must run")
	}
	guestExpiryFailed(&m, "d", now)
	if guestExpiryDue(&m, "d", now.Add(time.Minute)) {
		t.Fatal("must not retry every minute")
	}
	if !guestExpiryDue(&m, "d", now.Add(guestExpiryRetryAfter+time.Second)) {
		t.Fatal("one later retry expected")
	}
	guestExpiryFailed(&m, "d", now.Add(guestExpiryRetryAfter))
	if guestExpiryDue(&m, "d", now.Add(24*time.Hour)) {
		t.Fatal("no retries after the second failure")
	}
}

func TestGuestKeyOpsNeverRestartWifi(t *testing.T) {
	src, err := os.ReadFile("guest_pass_keys.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "wifi down") {
		t.Fatal("guest keys must reload hostapd only, never restart Wi-Fi")
	}
}

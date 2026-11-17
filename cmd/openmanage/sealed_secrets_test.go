package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"reflect"
	"testing"
)

// fakeKey is the only key used anywhere in this file: 32 identical bytes, never a real key.
var fakeKey = bytes.Repeat([]byte{7}, 32)

// setFakeKey points the encryption key at the fake env key and the key file at an empty
// temporary directory, so a real key file on this machine can never be picked up.
func setFakeKey(t *testing.T) {
	t.Helper()
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(fakeKey))
	t.Setenv("OPENMANAGE_DATA_DIR", t.TempDir())
}

func setOtherFakeKey(t *testing.T) {
	t.Helper()
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)))
}

func TestChatSecretSealOpen(t *testing.T) {
	setFakeKey(t)
	const id = "11111111-1111-1111-1111-111111111111"
	in := chatSecret{BotToken: "1234567890:AAAA_fake_fake_fake_fake_fake", ChatID: "@fakehome"}

	t.Run("round trip", func(t *testing.T) {
		ct, err := sealChatSecret(id, in)
		if err != nil {
			t.Fatalf("sealChatSecret failed: %v", err)
		}
		got, err := openChatSecret(id, ct)
		if err != nil {
			t.Fatalf("openChatSecret failed: %v", err)
		}
		if !reflect.DeepEqual(got, in) {
			t.Fatal("round trip did not return the original secret")
		}
	})
	t.Run("open with another id fails", func(t *testing.T) {
		ct, err := sealChatSecret(id, in)
		if err != nil {
			t.Fatalf("sealChatSecret failed: %v", err)
		}
		if _, err := openChatSecret("22222222-2222-2222-2222-222222222222", ct); err == nil {
			t.Fatal("opening a chat secret with another id must fail")
		}
	})
	t.Run("flipped ciphertext byte fails", func(t *testing.T) {
		ct, err := sealChatSecret(id, in)
		if err != nil {
			t.Fatalf("sealChatSecret failed: %v", err)
		}
		ct[len(ct)-1] ^= 0xff
		if _, err := openChatSecret(id, ct); err == nil {
			t.Fatal("opening a chat secret with a flipped ciphertext byte must fail")
		}
	})
	t.Run("different key fails", func(t *testing.T) {
		ct, err := sealChatSecret(id, in)
		if err != nil {
			t.Fatalf("sealChatSecret failed: %v", err)
		}
		setOtherFakeKey(t)
		if _, err := openChatSecret(id, ct); err == nil {
			t.Fatal("opening a chat secret with a different key must fail")
		}
	})
	t.Run("two seals give different ciphertext", func(t *testing.T) {
		a, err := sealChatSecret(id, in)
		if err != nil {
			t.Fatalf("first sealChatSecret failed: %v", err)
		}
		b, err := sealChatSecret(id, in)
		if err != nil {
			t.Fatalf("second sealChatSecret failed: %v", err)
		}
		if bytes.Equal(a, b) {
			t.Fatal("two seals of the same chat secret must differ (random nonce)")
		}
	})
}

func TestGuestPassKeySealOpen(t *testing.T) {
	setFakeKey(t)
	const id = "33333333-3333-3333-3333-333333333333"
	const in = "fake-guest-key-value"

	t.Run("round trip", func(t *testing.T) {
		ct, err := sealGuestPassKey(id, in)
		if err != nil {
			t.Fatalf("sealGuestPassKey failed: %v", err)
		}
		got, err := openGuestPassKey(id, ct)
		if err != nil {
			t.Fatalf("openGuestPassKey failed: %v", err)
		}
		if got != in {
			t.Fatal("round trip did not return the original key")
		}
	})
	t.Run("open with another id fails", func(t *testing.T) {
		ct, err := sealGuestPassKey(id, in)
		if err != nil {
			t.Fatalf("sealGuestPassKey failed: %v", err)
		}
		if _, err := openGuestPassKey("44444444-4444-4444-4444-444444444444", ct); err == nil {
			t.Fatal("opening a guest pass key with another id must fail")
		}
	})
	t.Run("flipped ciphertext byte fails", func(t *testing.T) {
		ct, err := sealGuestPassKey(id, in)
		if err != nil {
			t.Fatalf("sealGuestPassKey failed: %v", err)
		}
		ct[len(ct)-1] ^= 0xff
		if _, err := openGuestPassKey(id, ct); err == nil {
			t.Fatal("opening a guest pass key with a flipped ciphertext byte must fail")
		}
	})
	t.Run("different key fails", func(t *testing.T) {
		ct, err := sealGuestPassKey(id, in)
		if err != nil {
			t.Fatalf("sealGuestPassKey failed: %v", err)
		}
		setOtherFakeKey(t)
		if _, err := openGuestPassKey(id, ct); err == nil {
			t.Fatal("opening a guest pass key with a different key must fail")
		}
	})
	t.Run("two seals give different ciphertext", func(t *testing.T) {
		a, err := sealGuestPassKey(id, in)
		if err != nil {
			t.Fatalf("first sealGuestPassKey failed: %v", err)
		}
		b, err := sealGuestPassKey(id, in)
		if err != nil {
			t.Fatalf("second sealGuestPassKey failed: %v", err)
		}
		if bytes.Equal(a, b) {
			t.Fatal("two seals of the same guest pass key must differ (random nonce)")
		}
	})
}

func TestBotChatIDSealOpen(t *testing.T) {
	setFakeKey(t)
	const id = "55555555-5555-5555-5555-555555555555"
	const in = "-1001234567890"

	t.Run("round trip", func(t *testing.T) {
		ct, err := sealBotChatID(id, in)
		if err != nil {
			t.Fatalf("sealBotChatID failed: %v", err)
		}
		got, err := openBotChatID(id, ct)
		if err != nil {
			t.Fatalf("openBotChatID failed: %v", err)
		}
		if got != in {
			t.Fatal("round trip did not return the original chat id")
		}
	})
	t.Run("open with another id fails", func(t *testing.T) {
		ct, err := sealBotChatID(id, in)
		if err != nil {
			t.Fatalf("sealBotChatID failed: %v", err)
		}
		if _, err := openBotChatID("66666666-6666-6666-6666-666666666666", ct); err == nil {
			t.Fatal("opening a bot chat id with another id must fail")
		}
	})
	t.Run("flipped ciphertext byte fails", func(t *testing.T) {
		ct, err := sealBotChatID(id, in)
		if err != nil {
			t.Fatalf("sealBotChatID failed: %v", err)
		}
		ct[len(ct)-1] ^= 0xff
		if _, err := openBotChatID(id, ct); err == nil {
			t.Fatal("opening a bot chat id with a flipped ciphertext byte must fail")
		}
	})
	t.Run("different key fails", func(t *testing.T) {
		ct, err := sealBotChatID(id, in)
		if err != nil {
			t.Fatalf("sealBotChatID failed: %v", err)
		}
		setOtherFakeKey(t)
		if _, err := openBotChatID(id, ct); err == nil {
			t.Fatal("opening a bot chat id with a different key must fail")
		}
	})
	t.Run("two seals give different ciphertext", func(t *testing.T) {
		a, err := sealBotChatID(id, in)
		if err != nil {
			t.Fatalf("first sealBotChatID failed: %v", err)
		}
		b, err := sealBotChatID(id, in)
		if err != nil {
			t.Fatalf("second sealBotChatID failed: %v", err)
		}
		if bytes.Equal(a, b) {
			t.Fatal("two seals of the same bot chat id must differ (random nonce)")
		}
	})
}

func TestReservationSealOpen(t *testing.T) {
	key := append([]byte(nil), fakeKey...)
	const deviceID = "77777777-7777-7777-7777-777777777777"
	plan := reservationPlan{Op: "edit", Section: "host_fake",
		Old: &dhcpHostValues{Name: "old-fake", IP: "192.168.51.10", MACs: []string{"aa:bb:cc:dd:ee:01"}},
		New: &dhcpHostValues{Name: "new-fake", IP: "192.168.51.11", MACs: []string{"aa:bb:cc:dd:ee:01"}}}

	t.Run("round trip", func(t *testing.T) {
		sealed, err := sealReservation(key, deviceID, plan)
		if err != nil {
			t.Fatalf("sealReservation failed: %v", err)
		}
		sec, err := openReservation(key, deviceID, reservationStored{Sealed: sealed})
		if err != nil {
			t.Fatalf("openReservation failed: %v", err)
		}
		if !reflect.DeepEqual(sec.Old, plan.Old) || !reflect.DeepEqual(sec.New, plan.New) {
			t.Fatal("round trip did not return the original values")
		}
	})
	t.Run("open with another device id fails", func(t *testing.T) {
		sealed, err := sealReservation(key, deviceID, plan)
		if err != nil {
			t.Fatalf("sealReservation failed: %v", err)
		}
		if _, err := openReservation(key, "88888888-8888-8888-8888-888888888888", reservationStored{Sealed: sealed}); err == nil {
			t.Fatal("opening a reservation with another device id must fail")
		}
	})
	t.Run("flipped ciphertext byte fails", func(t *testing.T) {
		sealed, err := sealReservation(key, deviceID, plan)
		if err != nil {
			t.Fatalf("sealReservation failed: %v", err)
		}
		raw, err := base64.StdEncoding.DecodeString(sealed)
		if err != nil {
			t.Fatalf("sealed value is not base64: %v", err)
		}
		raw[len(raw)-1] ^= 0xff
		if _, err := openReservation(key, deviceID, reservationStored{Sealed: base64.StdEncoding.EncodeToString(raw)}); err == nil {
			t.Fatal("opening a reservation with a flipped ciphertext byte must fail")
		}
	})
	t.Run("different key fails", func(t *testing.T) {
		sealed, err := sealReservation(key, deviceID, plan)
		if err != nil {
			t.Fatalf("sealReservation failed: %v", err)
		}
		other := bytes.Repeat([]byte{9}, 32)
		if _, err := openReservation(other, deviceID, reservationStored{Sealed: sealed}); err == nil {
			t.Fatal("opening a reservation with a different key must fail")
		}
	})
	t.Run("seal with a wrong-length key fails", func(t *testing.T) {
		if _, err := sealReservation(bytes.Repeat([]byte{7}, 31), deviceID, plan); err == nil {
			t.Fatal("sealing a reservation with a wrong-length key must fail")
		}
	})
	t.Run("two seals give different ciphertext", func(t *testing.T) {
		a, err := sealReservation(key, deviceID, plan)
		if err != nil {
			t.Fatalf("first sealReservation failed: %v", err)
		}
		b, err := sealReservation(key, deviceID, plan)
		if err != nil {
			t.Fatalf("second sealReservation failed: %v", err)
		}
		if a == b {
			t.Fatal("two seals of the same reservation must differ (random nonce)")
		}
	})
}

func TestSealOpenErrorPaths(t *testing.T) {
	t.Run("open chat secret with missing key", func(t *testing.T) {
		t.Setenv("OPENMANAGE_ENCRYPTION_KEY", "")
		t.Setenv("OPENMANAGE_DATA_DIR", t.TempDir())
		if _, err := openChatSecret("99999999-9999-9999-9999-999999999999", []byte("x")); !errors.Is(err, errEncryptionKeyMissing) {
			t.Fatalf("openChatSecret without a key = %v, want errEncryptionKeyMissing", err)
		}
	})
	t.Run("open guest pass key with missing key", func(t *testing.T) {
		t.Setenv("OPENMANAGE_ENCRYPTION_KEY", "")
		t.Setenv("OPENMANAGE_DATA_DIR", t.TempDir())
		if _, err := openGuestPassKey("99999999-9999-9999-9999-999999999999", []byte("x")); !errors.Is(err, errEncryptionKeyMissing) {
			t.Fatalf("openGuestPassKey without a key = %v, want errEncryptionKeyMissing", err)
		}
	})
	t.Run("open bot chat id with missing key", func(t *testing.T) {
		t.Setenv("OPENMANAGE_ENCRYPTION_KEY", "")
		t.Setenv("OPENMANAGE_DATA_DIR", t.TempDir())
		if _, err := openBotChatID("99999999-9999-9999-9999-999999999999", []byte("x")); !errors.Is(err, errEncryptionKeyMissing) {
			t.Fatalf("openBotChatID without a key = %v, want errEncryptionKeyMissing", err)
		}
	})
	t.Run("chat secret that is not json fails to open", func(t *testing.T) {
		setFakeKey(t)
		const id = "a0a0a0a0-a0a0-a0a0-a0a0-a0a0a0a0a0a0"
		ct, err := sealSecret(fakeKey, []byte("not json"), chatDestinationAAD(id))
		if err != nil {
			t.Fatalf("sealSecret failed: %v", err)
		}
		if _, err := openChatSecret(id, ct); err == nil {
			t.Fatal("opening a chat secret that is not json must fail")
		}
	})
	t.Run("reservation with invalid base64 fails to open", func(t *testing.T) {
		_, err := openReservation(fakeKey, "77777777-7777-7777-7777-777777777777", reservationStored{Sealed: "!!not base64!!"})
		if err == nil {
			t.Fatal("opening a reservation whose sealed value is not base64 must fail")
		}
	})
}

func TestSealAADFunctions(t *testing.T) {
	cases := []struct {
		name string
		aad  func(id string) string
		want string
	}{
		{"chat destination", chatDestinationAAD, "openmanage:chat-destination:v1:fake-id"},
		{"guest pass key", guestPassKeyAAD, "openmanage:guest-pass-key:v1:fake-id"},
		{"bot chat", botChatAAD, "openmanage:bot-chat-role:v1:fake-id"},
		{"dhcp reservation", reservationAAD, "openmanage:dhcp-reservation:v1:fake-id"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.aad("fake-id"); got != c.want {
				t.Fatalf("aad = %q, want %q", got, c.want)
			}
			if c.aad("fake-id") == c.aad("other-fake-id") {
				t.Fatal("two ids must give different aad strings")
			}
		})
	}
}

func TestSealWithoutKey(t *testing.T) {
	t.Run("missing key", func(t *testing.T) {
		t.Setenv("OPENMANAGE_ENCRYPTION_KEY", "")
		t.Setenv("OPENMANAGE_DATA_DIR", t.TempDir())
		if _, err := sealChatSecret("99999999-9999-9999-9999-999999999999", chatSecret{}); !errors.Is(err, errEncryptionKeyMissing) {
			t.Fatalf("seal without a key = %v, want errEncryptionKeyMissing", err)
		}
		if _, err := sealGuestPassKey("99999999-9999-9999-9999-999999999999", "x"); !errors.Is(err, errEncryptionKeyMissing) {
			t.Fatalf("guest pass seal without a key = %v, want errEncryptionKeyMissing", err)
		}
		if _, err := sealBotChatID("99999999-9999-9999-9999-999999999999", "x"); !errors.Is(err, errEncryptionKeyMissing) {
			t.Fatalf("bot chat seal without a key = %v, want errEncryptionKeyMissing", err)
		}
	})
	t.Run("short key", func(t *testing.T) {
		t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 16)))
		t.Setenv("OPENMANAGE_DATA_DIR", t.TempDir())
		if _, err := sealChatSecret("99999999-9999-9999-9999-999999999999", chatSecret{}); !errors.Is(err, errEncryptionKeyInvalid) {
			t.Fatalf("seal with a short key = %v, want errEncryptionKeyInvalid", err)
		}
		if _, err := sealGuestPassKey("99999999-9999-9999-9999-999999999999", "x"); !errors.Is(err, errEncryptionKeyInvalid) {
			t.Fatalf("guest pass seal with a short key = %v, want errEncryptionKeyInvalid", err)
		}
		if _, err := sealBotChatID("99999999-9999-9999-9999-999999999999", "x"); !errors.Is(err, errEncryptionKeyInvalid) {
			t.Fatalf("bot chat seal with a short key = %v, want errEncryptionKeyInvalid", err)
		}
	})
}

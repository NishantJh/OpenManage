package main

import "testing"

func TestRefuseLocalDial(t *testing.T) {
	t.Parallel()
	for addr, wantErr := range map[string]bool{
		"127.0.0.1:80": true, "[::1]:80": true, "0.0.0.0:80": true, "169.254.169.254:80": true,
		"192.168.1.20:80": false, "10.0.0.5:8080": false, "8.8.8.8:443": false,
	} {
		if err := refuseLocalDial("tcp", addr, nil); (err != nil) != wantErr {
			t.Errorf("%s: err=%v, want refused=%v", addr, err, wantErr)
		}
	}
}

func TestDeviceKeyBoundToDevice(t *testing.T) {
	t.Parallel()
	key := make([]byte, 32)
	devA, devB := "550e8400-e29b-41d4-a716-446655440000", "550e8400-e29b-41d4-a716-446655440001"
	v1, err := encryptSecret(key, []byte("pem"))
	if err != nil {
		t.Fatal(err)
	}
	plain, resealed, err := openDeviceKey(key, v1, devA)
	if err != nil || string(plain) != "pem" || resealed == nil {
		t.Fatalf("v1 must open and be resealed: %v %q", err, plain)
	}
	if _, again, err := openDeviceKey(key, resealed, devA); err != nil || again != nil {
		t.Fatalf("v2 opens without a reseal: %v", err)
	}
	if _, _, err := openDeviceKey(key, resealed, devB); err == nil {
		t.Fatal("a v2 ciphertext copied to another device must not open")
	}
}

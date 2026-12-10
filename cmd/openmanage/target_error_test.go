package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"syscall"
	"testing"
)

func TestTargetError(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{"not found", errTargetNotFound, http.StatusNotFound, "device not found"},
		{"not private", errTargetNotPrivate, http.StatusUnprocessableEntity, "device operations only permit private IP addresses"},
		{"not enrolled", errTargetNotEnrolled, http.StatusConflict, "device must be enrolled first"},
		{"key unavailable", errTargetKeyUnavailable, http.StatusServiceUnavailable, "SSH operations are disabled: server encryption key is not configured"},
		{"decrypt", errTargetDecrypt, http.StatusInternalServerError, "stored SSH credential could not be decrypted; verify the configured encryption key and restore"},
		{"bad credential", errTargetBadCredential, http.StatusInternalServerError, "stored SSH credential is not a supported private key"},
		{"wrapped not found", fmt.Errorf("x: %w", errTargetNotFound), http.StatusNotFound, "device not found"},
		{"dial refused", &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, http.StatusBadGateway, "cannot reach the device"},
		{"unknown error", errors.New("boom"), http.StatusInternalServerError, "could not load device"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, msg := targetError(c.err)
			if status != c.wantStatus || msg != c.wantMsg {
				t.Fatalf("targetError(%v) = %d, %q; want %d, %q", c.err, status, msg, c.wantStatus, c.wantMsg)
			}
		})
	}
}

func TestSettingsReadError(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
	}{
		{"not found", errTargetNotFound},
		{"not private", errTargetNotPrivate},
		{"not enrolled", errTargetNotEnrolled},
		{"key unavailable", errTargetKeyUnavailable},
		{"decrypt", errTargetDecrypt},
		{"bad credential", errTargetBadCredential},
		{"wrapped not found", fmt.Errorf("x: %w", errTargetNotFound)},
	}
	for _, c := range cases {
		t.Run(c.name+" matches targetError", func(t *testing.T) {
			status, msg := settingsReadError(c.err)
			wantStatus, wantMsg := targetError(c.err)
			if status != wantStatus || msg != wantMsg {
				t.Fatalf("settingsReadError(%v) = %d, %q; want %d, %q", c.err, status, msg, wantStatus, wantMsg)
			}
		})
	}
	t.Run("unknown error", func(t *testing.T) {
		status, msg := settingsReadError(errors.New("boom"))
		if status != http.StatusBadGateway || msg != "could not read current settings from the device over verified SSH" {
			t.Fatalf("settingsReadError = %d, %q", status, msg)
		}
	})
}

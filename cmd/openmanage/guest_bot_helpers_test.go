package main

import (
	"testing"
	"time"
)

func TestNextGuestBotBackoff(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   time.Duration
		want time.Duration
	}{
		{"doubles one second", time.Second, 2 * time.Second},
		{"doubles the retry start", guestBotRetryStart, 2 * guestBotRetryStart},
		{"doubles below the cap", 2 * time.Minute, 4 * time.Minute},
		{"caps at the max", guestBotRetryMax / 2, guestBotRetryMax},
		{"caps a value that doubles past the max", 3 * time.Minute, guestBotRetryMax},
		{"returns the max for the max", guestBotRetryMax, guestBotRetryMax},
		{"returns the max for a value above it", guestBotRetryMax + time.Minute, guestBotRetryMax},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := nextGuestBotBackoff(c.in); got != c.want {
				t.Fatalf("nextGuestBotBackoff(%v) = %v, want %v", c.in, got, c.want)
			}
		})
	}
}

func TestFormatGuestLifetime(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   time.Duration
		want string
	}{
		{"one hour", time.Hour, "1h"},
		{"ninety minutes", 90 * time.Minute, "90m"},
		{"one day", 24 * time.Hour, "24h"},
		{"forty five minutes", 45 * time.Minute, "45m"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := formatGuestLifetime(c.in); got != c.want {
				t.Fatalf("formatGuestLifetime(%v) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

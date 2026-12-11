package main

import (
	"testing"
	"time"
)

func TestAPITokenAllowLimitsPerTokenAndResets(t *testing.T) {
	now := time.Now()
	for i := 0; i < apiTokenRatePerMinute; i++ {
		if !apiTokenAllow("rate-a", now) {
			t.Fatalf("request %d refused", i+1)
		}
	}
	if apiTokenAllow("rate-a", now) {
		t.Fatal("request over the limit allowed")
	}
	if !apiTokenAllow("rate-b", now) {
		t.Fatal("another token must have its own count")
	}
	if !apiTokenAllow("rate-a", now.Add(61*time.Second)) {
		t.Fatal("window did not reset")
	}
}

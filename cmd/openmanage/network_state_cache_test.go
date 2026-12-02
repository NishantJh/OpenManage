package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNetworkStateCacheTTLStartsAfterBuild(t *testing.T) {
	t.Parallel()
	a := &app{}
	started := time.Now()
	_, err := a.cachedNetworkStateWith(context.Background(), func(context.Context) (networkState, error) {
		time.Sleep(40 * time.Millisecond)
		return networkState{GeneratedAt: time.Now().UTC()}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !a.netState.at.After(started.Add(20 * time.Millisecond)) {
		t.Fatalf("cache timestamp %v was not set after the build started at %v", a.netState.at, started)
	}
}

func TestNetworkStateFailureCooldownStartsAfterBuild(t *testing.T) {
	t.Parallel()
	a := &app{}
	calls := 0
	var buildFinished time.Time
	build := func(context.Context) (networkState, error) {
		calls++
		time.Sleep(40 * time.Millisecond)
		buildFinished = time.Now()
		return networkState{}, errors.New("temporary database failure")
	}
	if _, err := a.cachedNetworkStateWith(context.Background(), build); err == nil {
		t.Fatal("expected the first build to fail")
	}
	if a.netState.failedAt.IsZero() || a.netState.failedAt.Before(buildFinished) {
		t.Fatalf("failure cooldown timestamp %v predates build completion %v", a.netState.failedAt, buildFinished)
	}
	if _, err := a.cachedNetworkStateWith(context.Background(), build); err == nil {
		t.Fatal("expected the second call to return the cached failure")
	}
	if calls != 1 {
		t.Fatalf("build called %d times during the retry cooldown, want 1", calls)
	}
}

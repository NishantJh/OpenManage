package main

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// networkStateTTL bounds how long one snapshot is served. Several pages mount at once after a
// sign-in; without the cache each would run the same queries.
const networkStateTTL = 10 * time.Second

// networkStateBuildTimeout stays well under the 30 second server write timeout, even when a
// caller waits behind the build that is already running.
const networkStateBuildTimeout = 10 * time.Second

// networkStateRetryDelay makes a failed build fail fast for a moment, instead of letting every
// queued request start its own attempt against a database that is already struggling.
const networkStateRetryDelay = 2 * time.Second

// networkState is the canonical snapshot pages read instead of fetching and re-deriving the
// same facts. GeneratedAt is when the snapshot was built, not when it was served.
type networkState struct {
	GeneratedAt time.Time        `json:"generated_at"`
	Devices     []device         `json:"devices"`
	Clients     []wifiClientView `json:"clients"`
}

// networkStateCache keeps the newest snapshot in memory. It holds no per-user data, so it is
// not keyed by user. failedAt remembers a failed build for a short retry delay.
type networkStateCache struct {
	mu       sync.Mutex
	at       time.Time
	state    networkState
	failedAt time.Time
	err      error
}

// networkStateFresh reports whether a snapshot built at `at` may still be served at `now`.
// A clock that moved backwards rebuilds rather than serving data stamped in the future.
func networkStateFresh(at, now time.Time, ttl time.Duration) bool {
	return !at.IsZero() && now.After(at) && now.Sub(at) < ttl
}

// loadNetworkState composes the snapshot from the canonical stores. Both loaders are shared
// with the per-entity endpoints, so the snapshot cannot drift from them.
func (a *app) loadNetworkState(ctx context.Context) (networkState, error) {
	devices, err := a.loadDevices(ctx)
	if err != nil {
		return networkState{}, err
	}
	clients, err := a.loadWifiClients(ctx)
	if err != nil {
		return networkState{}, err
	}
	return networkState{GeneratedAt: time.Now().UTC(), Devices: devices, Clients: clients}, nil
}

// cachedNetworkState serves the newest snapshot while it is younger than the TTL. A miss builds
// it while holding the lock, so concurrent callers wait for one build instead of stampeding the
// database. The build uses a detached context: a browser that disconnects mid-build should not
// leave the cache empty for the next caller.
func (a *app) cachedNetworkState(ctx context.Context) (networkState, error) {
	a.netState.mu.Lock()
	defer a.netState.mu.Unlock()
	now := time.Now()
	if networkStateFresh(a.netState.at, now, networkStateTTL) {
		return a.netState.state, nil
	}
	if !a.netState.failedAt.IsZero() && now.Sub(a.netState.failedAt) < networkStateRetryDelay {
		return networkState{}, a.netState.err
	}
	buildCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), networkStateBuildTimeout)
	defer cancel()
	state, err := a.loadNetworkState(buildCtx)
	if err != nil {
		a.netState.failedAt, a.netState.err = now, err
		return networkState{}, err
	}
	a.netState.at = now
	a.netState.state = state
	a.netState.failedAt, a.netState.err = time.Time{}, nil
	return state, nil
}

// getNetworkState serves GET /api/network-state. Read-only and available to every signed-in
// role; the snapshot carries no secrets.
func (a *app) getNetworkState(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, readOnlyRoles...) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	state, err := a.cachedNetworkState(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not build the network state")
		return
	}
	writeJSON(w, http.StatusOK, state)
}

package main

import (
	"context"
	"log"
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

// networkStateUsageHours is the usage window every page of the shell shares.
const networkStateUsageHours = 24

// networkState is the canonical snapshot pages read instead of fetching and re-deriving the
// same facts. GeneratedAt is when the snapshot was built, not when it was served.
type networkState struct {
	GeneratedAt time.Time `json:"generated_at"`
	// StateVersion moves whenever stored device state changes (docs/device-data.md S1).
	StateVersion int64 `json:"state_version"`
	// ReadAt and ReadSource say when and how the newest device read reached the store, so a page
	// can show "Updated 2 min ago, from a Refresh". Nil when nothing has been read yet.
	ReadAt     *time.Time       `json:"read_at"`
	ReadSource string           `json:"read_source"`
	Devices    []device         `json:"devices"`
	Clients    []wifiClientView `json:"clients"`
	// Links is the connections store's answer to "what is plugged into what" (C1-C3): user-set
	// confirmed rows plus the resolver's inferred, unknown and conflict rows.
	Links []networkLink `json:"links"`
	// UserFacts is the newest user edits (who and when), so pages can print "You set this, 3 Nov".
	UserFacts []userFactView `json:"user_facts"`
	// Usage is the last 24 hours of interface traffic with each interface's clients (N3). Null
	// when a read failed and for roles that may not see traffic (the handler removes it).
	Usage *usageView `json:"usage"`
	// NetworkMode is derived from the stored device roles (AP-only mode, AO0). RouterKind is
	// the user's answer about the main router. Both are read-only.
	NetworkMode string `json:"network_mode"`
	RouterKind  string `json:"router_kind"`
	// RouterKindClaim is the one plain question when the user's answer and the fingerprint
	// disagree; empty when they agree or one is unknown (AO2).
	RouterKindClaim string `json:"router_kind_claim,omitempty"`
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
	var version int64
	if err := a.db.QueryRow(ctx, `SELECT COALESCE((SELECT state_version FROM device_state_meta WHERE id=1), 0)`).Scan(&version); err != nil {
		return networkState{}, err
	}
	st := networkState{GeneratedAt: time.Now().UTC(), StateVersion: version, Devices: devices, Clients: clients, Links: []networkLink{}}
	if mode, merr := a.networkMode(ctx); merr == nil {
		st.NetworkMode, st.RouterKind = mode.Mode, mode.RouterKind
		if apOnlyUnlocked {
			st.RouterKindClaim = routerKindClaim(st.RouterKind, a.routerFingerprintKind(ctx))
		}
	} else {
		st.NetworkMode, st.RouterKind = "router", "unknown"
	}
	readAt, source, err := a.newestStateRead(ctx)
	if err != nil {
		return networkState{}, err
	}
	st.ReadAt, st.ReadSource = readAt, source
	if st.UserFacts, err = a.loadUserFacts(ctx); err != nil {
		return networkState{}, err
	}
	// Links are best effort, like traffic: a failure must not blank every page that only needs
	// devices. An empty list means the resolver has not run yet, not "nothing is connected".
	if links, lerr := loadLinks(ctx, a.db); lerr == nil {
		st.Links = links
	} else {
		log.Printf("network state: links could not be read")
	}
	// Traffic is best effort: a failed usage read must not blank every page that only needs devices.
	if u, uerr := a.loadUsageView(ctx, networkStateUsageHours); uerr == nil {
		st.Usage = &u
	} else {
		log.Printf("network state: usage could not be read")
	}
	return st, nil
}

// cachedNetworkState serves the newest snapshot while it is younger than the TTL. A miss builds
// it while holding the lock, so concurrent callers wait for one build instead of stampeding the
// database. The build uses a detached context: a browser that disconnects mid-build should not
// leave the cache empty for the next caller.
func (a *app) cachedNetworkState(ctx context.Context) (networkState, error) {
	return a.cachedNetworkStateWith(ctx, a.loadNetworkState)
}

// cachedNetworkStateWith is split from the production loader so the cache timing and retry
// behavior can be tested with a slow or failing build.
func (a *app) cachedNetworkStateWith(ctx context.Context, build func(context.Context) (networkState, error)) (networkState, error) {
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
	state, err := build(buildCtx)
	if err != nil {
		// Start the cooldown when the failed build finishes, not when it started. A slow
		// failure must not let every queued caller immediately retry the same DB work.
		a.netState.failedAt, a.netState.err = time.Now(), err
		return networkState{}, err
	}
	// The TTL begins when the snapshot is ready, not before its database queries run.
	a.netState.at = time.Now()
	a.netState.state = state
	a.netState.failedAt, a.netState.err = time.Time{}, nil
	return state, nil
}

// getNetworkState serves GET /api/network-state. Read-only and available to every signed-in
// role; the snapshot carries no secrets.
func (a *app) getNetworkState(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_network_state") {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	state, err := a.cachedNetworkState(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not build the network state")
		return
	}
	// The cached snapshot is shared by every user, so traffic is removed per request for roles
	// that may not read it (the same rule as GET /api/usage).
	if user, ok := r.Context().Value(userContextKey).(authUser); !ok || !canDo(user.Role, "get_usage") {
		state.Usage = nil
	}
	// Full MACs are per request too: the cached snapshot never holds them.
	if user, ok := r.Context().Value(userContextKey).(authUser); ok {
		state.Devices = a.withStoredTemperatures(r.Context(), user.Role, state.Devices)
		state.Clients = a.withClientMACs(r.Context(), user.Role, state.Clients)
		if state.Usage != nil {
			u := a.withUsageMACs(r.Context(), user.Role, *state.Usage)
			state.Usage = &u
		}
	}
	writeJSON(w, http.StatusOK, state)
}

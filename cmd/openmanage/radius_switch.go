package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// The Wi-Fi sign-in listener can be switched on from the UI. OPENMANAGE_RADIUS_LISTEN, when
// set, wins: the listener then starts with the server and the UI switch is locked.

// radiusDefaultAddr is where the UI switch listens. A variable so tests can use a free port.
var radiusDefaultAddr = ":1812"

type radiusControl struct {
	// switching keeps two administrators' switch requests from crossing.
	switching sync.Mutex
	mu        sync.Mutex
	base      context.Context
	cancel    context.CancelFunc
	done      chan struct{}
}

func radiusEnvAddr() string { return strings.TrimSpace(env("OPENMANAGE_RADIUS_LISTEN", "")) }

// startRADIUS opens the listener. It does nothing if it is already running.
func (a *app) startRADIUS(ctx context.Context, addr string) error {
	a.radiusCtl.mu.Lock()
	defer a.radiusCtl.mu.Unlock()
	if a.radius.Load() != nil {
		return nil
	}
	key, err := encryptionKey()
	if err != nil {
		return err
	}
	conn, err := net.ListenPacket("udp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on UDP %s: %w", addr, err)
	}
	cert, info, err := ensureRADIUSCertificate(ctx, a.db, key)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("RADIUS certificate: %w", err)
	}
	log.Printf("RADIUS CA fingerprint %s; server certificate valid until %s", info.CAFingerprint, info.ServerNotAfter.Format(time.DateOnly))
	base := a.radiusCtl.base
	if base == nil {
		base = context.Background()
	}
	// The listener outlives the request that switched it on.
	serveCtx, cancel := context.WithCancel(base)
	server := newRADIUSServer(a.db, key, addr, cert)
	done := make(chan struct{})
	go func() {
		defer close(done)
		server.serve(serveCtx, conn)
	}()
	a.radius.Store(server)
	a.radiusCtl.cancel, a.radiusCtl.done = cancel, done
	log.Printf("RADIUS listening on udp %s", addr)
	return nil
}

// stopRADIUS closes the listener and waits for requests in flight.
func (a *app) stopRADIUS() {
	a.radiusCtl.mu.Lock()
	defer a.radiusCtl.mu.Unlock()
	if a.radiusCtl.cancel == nil {
		return
	}
	a.radiusCtl.cancel()
	<-a.radiusCtl.done
	a.radius.Store(nil)
	a.radiusCtl.cancel, a.radiusCtl.done = nil, nil
	log.Printf("RADIUS listener stopped")
}

// startSavedRADIUS starts the listener at boot when the environment or the saved switch asks
// for it. A bad environment setting stops the server, as before; a saved switch that cannot
// start is only logged, so the rest of OpenManage stays reachable to turn it off.
func (a *app) startSavedRADIUS(ctx context.Context) {
	a.radiusCtl.base = ctx
	if addr := radiusEnvAddr(); addr != "" {
		if err := a.startRADIUS(ctx, addr); err != nil {
			log.Fatalf("RADIUS listener: %v", err)
		}
		return
	}
	on, err := a.radiusSwitchOn(ctx)
	if err == nil && on {
		err = a.startRADIUS(ctx, radiusDefaultAddr)
	}
	if err != nil {
		log.Printf("RADIUS listener: %v", err)
	}
}

func (a *app) radiusSwitchOn(ctx context.Context) (bool, error) {
	var on bool
	err := a.db.QueryRow(ctx, `SELECT enabled FROM radius_listener`).Scan(&on)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return on, err
}

// setRADIUSEnabled is the UI switch for the listener.
func (a *app) setRADIUSEnabled(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "set_r_a_d_i_u_s_enabled") {
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSONBody(w, r, monitoringBodyLimit, &in); err != nil || in.Enabled == nil {
		writeError(w, http.StatusBadRequest, "request must set enabled")
		return
	}
	if radiusEnvAddr() != "" {
		writeError(w, http.StatusConflict, "Wi-Fi sign-in is set by OPENMANAGE_RADIUS_LISTEN on the server")
		return
	}
	a.radiusCtl.switching.Lock()
	defer a.radiusCtl.switching.Unlock()
	on := *in.Enabled
	wasRunning := a.radius.Load() != nil
	if on {
		if err := a.startRADIUS(r.Context(), radiusDefaultAddr); err != nil {
			log.Printf("RADIUS switch: %v", err)
			writeError(w, http.StatusConflict, "Wi-Fi sign-in could not start: "+err.Error())
			return
		}
	}
	actor := r.Context().Value(userContextKey).(authUser)
	action := "radius.disable"
	if on {
		action = "radius.enable"
	}
	tx, err := a.db.Begin(r.Context())
	if err == nil {
		defer tx.Rollback(r.Context())
		_, err = tx.Exec(r.Context(), `INSERT INTO radius_listener (id, enabled, updated_by) VALUES (TRUE, $1, $2)
			ON CONFLICT (id) DO UPDATE SET enabled=EXCLUDED.enabled, updated_by=EXCLUDED.updated_by, updated_at=NOW()`, on, actor.ID)
		if err == nil {
			err = insertAuditEvent(r.Context(), tx, actor.ID, action, "radius", "settings", map[string]any{"enabled": on})
		}
		if err == nil {
			err = tx.Commit(r.Context())
		}
	}
	if err != nil {
		if on && !wasRunning {
			a.stopRADIUS()
		}
		writeError(w, http.StatusInternalServerError, "could not save the Wi-Fi sign-in switch")
		return
	}
	if !on {
		a.stopRADIUS()
	}
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": on})
}

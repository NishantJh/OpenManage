package main

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Bandwidth tracking, phase B1b (docs/bandwidth.md). The client poll already reads
// hostapd's per-station byte counters; when usage tracking is on, the change since the previous
// poll is added to that client's hour. A counter that went backwards means the client
// re-associated, so the new value is the traffic since then. A client no longer listed on an AP
// loses its baseline there, so a later reconnect never counts old traffic twice.

const usageClientTop = 100

// applyClientUsage stores one AP's client counters. It does nothing unless usage tracking is on.
// Clients must already be in wifi_clients (applyClientPoll runs first).
func (a *app) applyClientUsage(ctx context.Context, deviceID string, clients []polledClient, now time.Time) error {
	var enabled bool
	if err := a.db.QueryRow(ctx, `SELECT usage_tracking_enabled FROM monitoring_settings WHERE id=TRUE`).Scan(&enabled); err != nil || !enabled {
		return err
	}
	key, err := encryptionKey()
	if err != nil {
		return err
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	hour := now.UTC().Truncate(time.Hour)
	listed := make([][]byte, 0, len(clients))
	for _, c := range clients {
		if c.Up == nil || c.Down == nil {
			continue
		}
		k := clientKey(key, c.MAC)
		listed = append(listed, k)
		var lastUp, lastDown int64
		err := tx.QueryRow(ctx, `SELECT up_bytes, down_bytes FROM usage_client_counters WHERE client_key=$1 AND device_id=$2`,
			k, deviceID).Scan(&lastUp, &lastDown)
		switch {
		case err == nil:
			up, down := counterDelta(lastUp, *c.Up), counterDelta(lastDown, *c.Down)
			if up > 0 || down > 0 {
				if _, err := tx.Exec(ctx, `INSERT INTO usage_client_hourly(client_key,hour,up_bytes,down_bytes) VALUES($1,$2,$3,$4)
					ON CONFLICT (client_key,hour) DO UPDATE SET
						up_bytes=usage_client_hourly.up_bytes+EXCLUDED.up_bytes, down_bytes=usage_client_hourly.down_bytes+EXCLUDED.down_bytes`,
					k, hour, up, down); err != nil {
					return err
				}
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO usage_client_counters(client_key,device_id,up_bytes,down_bytes,read_at) VALUES($1,$2,$3,$4,$5)
			ON CONFLICT (client_key,device_id) DO UPDATE SET up_bytes=EXCLUDED.up_bytes, down_bytes=EXCLUDED.down_bytes, read_at=EXCLUDED.read_at`,
			k, deviceID, *c.Up, *c.Down, now); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM usage_client_counters WHERE device_id=$1 AND NOT (client_key = ANY($2::bytea[]))`, deviceID, listed); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type clientUsage struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	MACHint string `json:"mac_hint"`
	Type    string `json:"type"`
	Vendor  string `json:"vendor,omitempty"`
	MAC     string `json:"mac,omitempty"` // administrators only
	IP      string `json:"ip,omitempty"`  // from the routers' latest leases/neighbours; empty if unknown
	Up      int64  `json:"up_bytes"`
	Down    int64  `json:"down_bytes"`
}

type clientUsageView struct {
	Enabled bool          `json:"enabled"`
	Hours   int           `json:"hours"`
	Clients []clientUsage `json:"clients"`
}

// getClientUsage returns the top clients by bytes over the last ?hours= (1 to 720, default 24).
// Operator and admin. Hidden clients are left out, as on the map.
func (a *app) getClientUsage(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_client_usage") {
		return
	}
	hours := 24
	if v := r.URL.Query().Get("hours"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > usageMaxHours {
			writeError(w, http.StatusBadRequest, "hours must be between 1 and 720")
			return
		}
		hours = n
	}
	out := clientUsageView{Hours: hours, Clients: []clientUsage{}}
	if err := a.db.QueryRow(r.Context(), `SELECT usage_tracking_enabled FROM monitoring_settings WHERE id=TRUE`).Scan(&out.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, "could not read client usage")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT encode(c.client_key,'hex'), COALESCE(NULLIF(c.label,''), c.dhcp_name), c.mac_hint,
			SUM(u.up_bytes)::bigint, SUM(u.down_bytes)::bigint, MAX(c.mac_ciphertext)
		FROM usage_client_hourly u JOIN wifi_clients c ON c.client_key=u.client_key
		WHERE NOT c.hidden AND u.hour >= date_trunc('hour', NOW()) - ($1::int - 1) * INTERVAL '1 hour'
		GROUP BY c.client_key ORDER BY SUM(u.up_bytes+u.down_bytes) DESC LIMIT $2`, hours, usageClientTop)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read client usage")
		return
	}
	defer rows.Close()
	key, _ := encryptionKey()
	ipByKey := map[string]string{}
	if key != nil {
		for mac, ip := range a.clientIPs.all() {
			ipByKey[hex.EncodeToString(clientKey(key, mac))] = ip
		}
	}
	for rows.Next() {
		var c clientUsage
		var macCiphertext []byte
		if err := rows.Scan(&c.ID, &c.Name, &c.MACHint, &c.Up, &c.Down, &macCiphertext); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read client usage")
			return
		}
		c.IP = ipByKey[c.ID]
		c.Type, c.Vendor = classifyClientType(c.Name), vendorForClientRow(key, c.ID, c.Name, c.MACHint, macCiphertext)
		out.Clients = append(out.Clients, c)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read client usage")
		return
	}
	if user, ok := r.Context().Value(userContextKey).(authUser); ok && canDo(user.Role, "see_client_macs") {
		macs := a.clientMACsByID(r.Context())
		for i := range out.Clients {
			out.Clients[i].MAC = macs[out.Clients[i].ID]
		}
	}
	writeJSON(w, http.StatusOK, out)
}

package main

import (
	"context"
	"errors"
	"log"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Bandwidth usage, phase B1 (docs/bandwidth-design.md, plan.md Section 13). Reads interface
// byte counters and hostapd's per-client counters from the devices, stores raw deltas for
// 7 days and hourly rollups for 30 days. The feature is off by default. Per-client samples
// require client tracking; interface totals do not. Nothing here changes a device.

const (
	usageMinInterval = 60
	usageMaxInterval = 3600
	usageOutputLimit = 1 << 20
	usageMaxIfaces   = 128
	usageMaxClients  = 256
	usageMaxDevices  = 50
	usageMaxSeries   = 800
)

var ifaceNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.@-]{1,32}$`)

// usageCountersOperation reads /sys/class/net counters (cheap, no ubus JSON per interface)
// and the hostapd client tables for per-client bytes. The command is fixed; interface names
// and numbers are validated in the parser. The output stays on the server.
var usageCountersOperation = operation{
	Name: "usage_counters", Label: "Interface and Wi-Fi usage counters",
	Class: operationRead, Roles: readOnlyRoles,
	Timeout: healthCheckTimeout, OutputLimit: usageOutputLimit, Audit: auditBestEffort,
	command: `echo "##ifaces"; for d in /sys/class/net/*; do i=${d##*/}; if [ "$i" = lo ]; then continue; fi; ` +
		`r=$(cat "$d/statistics/rx_bytes" 2>/dev/null); t=$(cat "$d/statistics/tx_bytes" 2>/dev/null); ` +
		`case "$r$t" in ''|*[!0-9]*) continue;; esac; echo "$i $r $t"; done | head -n 128; ` +
		`echo "##clients"; for n in $(ubus list 'hostapd.*'); do echo "@@ $n"; ubus call "$n" get_clients; done`,
}

type ifaceCounters struct {
	Name string
	RX   uint64
	TX   uint64
}

// parseIfaceCounters reads the "##ifaces" section. Malformed lines are skipped; the device
// is untrusted, so names are checked and the count is bounded.
func parseIfaceCounters(output string) []ifaceCounters {
	out := []ifaceCounters{}
	in := false
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "##") {
			in = line == "##ifaces"
			continue
		}
		if !in {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 3 || !ifaceNamePattern.MatchString(f[0]) || f[0] == "lo" {
			continue
		}
		rx, err1 := strconv.ParseUint(f[1], 10, 64)
		tx, err2 := strconv.ParseUint(f[2], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		out = append(out, ifaceCounters{Name: f[0], RX: rx, TX: tx})
		if len(out) >= usageMaxIfaces {
			break
		}
	}
	return out
}

// usageDelta returns the bytes since the previous sample. A counter that went backwards was
// reset (reboot, or a client moved AP), so the new value is the traffic since the reset.
func usageDelta(current, previous uint64) int64 {
	if current < previous {
		previous = 0
	}
	d := current - previous
	if d > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(d)
}

func clampBytes(v uint64) int64 {
	if v > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(v)
}

// storeUsage writes one sample for each interface and client, then adds the deltas to the
// hourly rollups. A duplicate timestamp is ignored and does not double-count the rollup.
func (a *app) storeUsage(ctx context.Context, deviceID string, ts time.Time, ifaces []ifaceCounters, clients []polledClient, storeClients bool) error {
	var key []byte
	var err error
	if storeClients {
		key, err = encryptionKey()
		if err != nil {
			return err
		}
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, i := range ifaces {
		var prevRX, prevTX uint64
		err := tx.QueryRow(ctx, `SELECT rx_bytes, tx_bytes FROM usage_samples
			WHERE device_id=$1 AND iface=$2 ORDER BY ts DESC LIMIT 1`, deviceID, i.Name).Scan(&prevRX, &prevTX)
		hasPrev := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var rxd, txd int64
		if hasPrev {
			rxd, txd = usageDelta(i.RX, prevRX), usageDelta(i.TX, prevTX)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO usage_samples(device_id,iface,ts,rx_bytes,tx_bytes,rx_delta,tx_delta)
			VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`,
			deviceID, i.Name, ts, clampBytes(i.RX), clampBytes(i.TX), rxd, txd)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		if _, err = tx.Exec(ctx, `INSERT INTO usage_hourly(device_id,iface,hour,rx_bytes,tx_bytes)
			VALUES($1,$2,date_trunc('hour',$3::timestamptz),$4,$5)
			ON CONFLICT (device_id,iface,hour) DO UPDATE SET
				rx_bytes=usage_hourly.rx_bytes+EXCLUDED.rx_bytes,
				tx_bytes=usage_hourly.tx_bytes+EXCLUDED.tx_bytes`,
			deviceID, i.Name, ts, rxd, txd); err != nil {
			return err
		}
	}
	if storeClients {
		seen := map[string]bool{}
		for _, c := range clients {
			if len(seen) >= usageMaxClients {
				break
			}
			k := clientKey(key, c.MAC)
			ks := string(k)
			if seen[ks] {
				continue
			}
			seen[ks] = true
			var prevRX, prevTX uint64
			err := tx.QueryRow(ctx, `SELECT rx_bytes, tx_bytes FROM usage_client_samples
				WHERE device_id=$1 AND client_key=$2 ORDER BY ts DESC LIMIT 1`, deviceID, k).Scan(&prevRX, &prevTX)
			hasPrev := err == nil
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			var rxd, txd int64
			if hasPrev {
				rxd, txd = usageDelta(c.RXBytes, prevRX), usageDelta(c.TXBytes, prevTX)
			}
			tag, err := tx.Exec(ctx, `INSERT INTO usage_client_samples(device_id,client_key,ts,rx_bytes,tx_bytes,rx_delta,tx_delta)
				VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`,
				deviceID, k, ts, clampBytes(c.RXBytes), clampBytes(c.TXBytes), rxd, txd)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			if _, err = tx.Exec(ctx, `INSERT INTO usage_client_hourly(device_id,client_key,hour,rx_bytes,tx_bytes)
				VALUES($1,$2,date_trunc('hour',$3::timestamptz),$4,$5)
				ON CONFLICT (device_id,client_key,hour) DO UPDATE SET
					rx_bytes=usage_client_hourly.rx_bytes+EXCLUDED.rx_bytes,
					tx_bytes=usage_client_hourly.tx_bytes+EXCLUDED.tx_bytes`,
				deviceID, k, ts, rxd, txd); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

// runUsageBatch finds devices whose last usage sample is older than the configured interval
// and polls them on the monitoring worker pool, so one slow device cannot block the others.
func (a *app) runUsageBatch(ctx context.Context, lockConn *pgxpool.Conn, settings monitoringSettings) {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	ids, err := queryDeviceIDs(queryCtx, lockConn, `SELECT d.id::text
		FROM devices d JOIN device_credentials dc ON dc.device_id=d.id
		LEFT JOIN LATERAL (SELECT MAX(ts) AS last FROM usage_samples us WHERE us.device_id=d.id) u ON TRUE
		WHERE u.last IS NULL OR u.last <= NOW() - ($1 * INTERVAL '1 second')
		ORDER BY COALESCE(u.last, TIMESTAMPTZ 'epoch'), d.created_at LIMIT $2`,
		settings.UsageIntervalSeconds, usageMaxDevices)
	cancel()
	if err != nil {
		log.Printf("usage schedule query failed")
		return
	}
	runBounded(ctx, ids, func(ctx context.Context, id string) {
		a.pollUsage(ctx, id, settings)
	})
}

func (a *app) pollUsage(parent context.Context, deviceID string, settings monitoringSettings) {
	ctx, cancel := context.WithTimeout(parent, healthCheckTimeout+3*time.Second)
	defer cancel()
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		return
	}
	result := session.run(usageCountersOperation)
	session.Close()
	if result.Status != "ok" {
		return
	}
	ifaces := parseIfaceCounters(result.Output)
	clients := parseWifiClients(result.Output)
	if len(ifaces) == 0 && len(clients) == 0 {
		return
	}
	if err := a.storeUsage(ctx, deviceID, time.Now().UTC(), ifaces, clients, settings.ClientTrackingEnabled); err != nil {
		log.Printf("usage: could not store samples for device %s", deviceID)
	}
}

// pruneUsage follows the existing daily maintenance pattern: 7 days of raw samples, 30 days
// of hourly rollups. The Usage page's own range never asks for more.
func (a *app) pruneUsage(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	_, _ = a.db.Exec(ctx, `DELETE FROM usage_samples WHERE ts < NOW() - INTERVAL '7 days'`)
	_, _ = a.db.Exec(ctx, `DELETE FROM usage_client_samples WHERE ts < NOW() - INTERVAL '7 days'`)
	_, _ = a.db.Exec(ctx, `DELETE FROM usage_hourly WHERE hour < NOW() - INTERVAL '30 days'`)
	_, _ = a.db.Exec(ctx, `DELETE FROM usage_client_hourly WHERE hour < NOW() - INTERVAL '30 days'`)
}

// ---- Usage API -------------------------------------------------------------------------

type usageTotals struct {
	RXBytes int64 `json:"rx_bytes"`
	TXBytes int64 `json:"tx_bytes"`
}

type usageSeriesPoint struct {
	TS      time.Time `json:"ts"`
	RXBytes int64     `json:"rx_bytes"`
	TXBytes int64     `json:"tx_bytes"`
}

type usageDeviceTotal struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	RXBytes    int64  `json:"rx_bytes"`
	TXBytes    int64  `json:"tx_bytes"`
}

type usageInterfaceTotal struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Interface  string `json:"interface"`
	RXBytes    int64  `json:"rx_bytes"`
	TXBytes    int64  `json:"tx_bytes"`
}

type usageClientTotal struct {
	ClientID string `json:"client_id"`
	Label    string `json:"label"`
	Name     string `json:"name"`
	MACHint  string `json:"mac_hint"`
	RXBytes  int64  `json:"rx_bytes"`
	TXBytes  int64  `json:"tx_bytes"`
}

type usageOverview struct {
	Enabled               bool                  `json:"enabled"`
	IntervalSeconds       int                   `json:"interval_seconds"`
	ClientTrackingEnabled bool                  `json:"client_tracking_enabled"`
	CollectingSince       *time.Time            `json:"collecting_since"`
	LastSampleAt          *time.Time            `json:"last_sample_at"`
	Samples               int64                 `json:"samples"`
	Series                []usageSeriesPoint    `json:"series"`
	Totals                usageTotals           `json:"totals"`
	Devices               []usageDeviceTotal    `json:"devices"`
	Interfaces            []usageInterfaceTotal `json:"interfaces"`
	Clients               []usageClientTotal    `json:"clients"`
	DevicesWithoutSamples []string              `json:"devices_without_samples"`
	AttributionNote       string                `json:"attribution_note,omitempty"`
	DeviceID              string                `json:"device_id,omitempty"`
}

func usageDeviceWhere(alias, deviceID string) (string, []any) {
	if deviceID == "" {
		return "", nil
	}
	return " AND " + alias + ".device_id=$2", []any{deviceID}
}

// usageOverview serves GET /api/usage?range=24h|7d|30d[&device=<uuid>]. Totals are for
// operators and administrators; per-client rows only exist when client tracking is on.
func (a *app) usageOverview(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin", "operator") {
		return
	}
	interval, ok := usageIntervalForRange(r.URL.Query().Get("range"))
	if !ok {
		writeError(w, http.StatusBadRequest, "range must be 24h, 7d or 30d")
		return
	}
	deviceID := strings.ToLower(r.URL.Query().Get("device"))
	if deviceID != "" && !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	out := usageOverview{
		Series: []usageSeriesPoint{}, Devices: []usageDeviceTotal{},
		Interfaces: []usageInterfaceTotal{}, Clients: []usageClientTotal{},
		DevicesWithoutSamples: []string{}, DeviceID: deviceID,
		AttributionNote: "Per-device WAN attribution needs nlbwmon (B2).",
	}
	var enabled bool
	err := a.db.QueryRow(r.Context(), `SELECT usage_enabled, usage_interval_seconds, client_tracking_enabled
		FROM monitoring_settings WHERE id=TRUE`).Scan(&enabled, &out.IntervalSeconds, &out.ClientTrackingEnabled)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the usage setting")
		return
	}
	out.Enabled = enabled
	if !enabled {
		writeJSON(w, http.StatusOK, out)
		return
	}

	// The first and latest sample overall, so the UI can say "collecting since".
	args := []any{}
	where := ""
	if deviceID != "" {
		where = " WHERE device_id=$1"
		args = append(args, deviceID)
	}
	_ = a.db.QueryRow(r.Context(), `SELECT MIN(ts), MAX(ts), COUNT(*) FROM usage_samples`+where, args...).
		Scan(&out.CollectingSince, &out.LastSampleAt, &out.Samples)

	seriesWhere, seriesArgs := usageDeviceWhere("usage_hourly", deviceID)
	hWhere, hArgs := usageDeviceWhere("h", deviceID)
	rows, err := a.db.Query(r.Context(), `SELECT hour, SUM(rx_bytes), SUM(tx_bytes)
		FROM usage_hourly WHERE hour >= NOW() - $1::interval`+seriesWhere+`
		GROUP BY hour ORDER BY hour LIMIT $`+strconv.Itoa(len(seriesArgs)+2),
		append([]any{interval}, append(seriesArgs, usageMaxSeries)...)...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load usage")
		return
	}
	for rows.Next() {
		var p usageSeriesPoint
		if err := rows.Scan(&p.TS, &p.RXBytes, &p.TXBytes); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not read usage")
			return
		}
		out.Series = append(out.Series, p)
	}
	rows.Close()
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read usage")
		return
	}

	if err := a.db.QueryRow(r.Context(), `SELECT COALESCE(SUM(rx_bytes),0), COALESCE(SUM(tx_bytes),0)
		FROM usage_hourly WHERE hour >= NOW() - $1::interval`+seriesWhere, append([]any{interval}, seriesArgs...)...).
		Scan(&out.Totals.RXBytes, &out.Totals.TXBytes); err != nil {
		writeError(w, http.StatusInternalServerError, "could not read usage totals")
		return
	}

	rows, err = a.db.Query(r.Context(), `SELECT h.device_id::text, d.name, SUM(h.rx_bytes), SUM(h.tx_bytes)
		FROM usage_hourly h JOIN devices d ON d.id=h.device_id
		WHERE h.hour >= NOW() - $1::interval`+hWhere+`
		GROUP BY h.device_id, d.name ORDER BY SUM(h.rx_bytes+h.tx_bytes) DESC LIMIT 8`,
		append([]any{interval}, hArgs...)...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load usage by device")
		return
	}
	for rows.Next() {
		var d usageDeviceTotal
		if err := rows.Scan(&d.DeviceID, &d.DeviceName, &d.RXBytes, &d.TXBytes); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not read usage by device")
			return
		}
		out.Devices = append(out.Devices, d)
	}
	rows.Close()
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read usage by device")
		return
	}

	rows, err = a.db.Query(r.Context(), `SELECT h.device_id::text, d.name, h.iface, SUM(h.rx_bytes), SUM(h.tx_bytes)
		FROM usage_hourly h JOIN devices d ON d.id=h.device_id
		WHERE h.hour >= NOW() - $1::interval`+hWhere+`
		GROUP BY h.device_id, d.name, h.iface ORDER BY SUM(h.rx_bytes+h.tx_bytes) DESC LIMIT 12`,
		append([]any{interval}, hArgs...)...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load usage by interface")
		return
	}
	for rows.Next() {
		var i usageInterfaceTotal
		if err := rows.Scan(&i.DeviceID, &i.DeviceName, &i.Interface, &i.RXBytes, &i.TXBytes); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not read usage by interface")
			return
		}
		out.Interfaces = append(out.Interfaces, i)
	}
	rows.Close()
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read usage by interface")
		return
	}

	if out.ClientTrackingEnabled {
		rows, err = a.db.Query(r.Context(), `SELECT encode(h.client_key,'hex'),
				COALESCE(NULLIF(c.label,''), c.dhcp_name, ''), COALESCE(c.mac_hint, ''),
				SUM(h.rx_bytes), SUM(h.tx_bytes)
			FROM usage_client_hourly h LEFT JOIN wifi_clients c ON c.client_key=h.client_key
			WHERE h.hour >= NOW() - $1::interval`+hWhere+`
			GROUP BY h.client_key, c.label, c.dhcp_name, c.mac_hint
			ORDER BY SUM(h.rx_bytes+h.tx_bytes) DESC LIMIT 10`,
			append([]any{interval}, hArgs...)...)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load usage by client")
			return
		}
		for rows.Next() {
			var c usageClientTotal
			if err := rows.Scan(&c.ClientID, &c.Label, &c.Name, &c.MACHint, &c.RXBytes, &c.TXBytes); err != nil {
				rows.Close()
				writeError(w, http.StatusInternalServerError, "could not read usage by client")
				return
			}
			out.Clients = append(out.Clients, c)
		}
		rows.Close()
		if rows.Err() != nil {
			writeError(w, http.StatusInternalServerError, "could not read usage by client")
			return
		}
	}

	noSampleCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	noSampleQuery := `SELECT d.name FROM devices d JOIN device_credentials dc ON dc.device_id=d.id
		WHERE NOT EXISTS (SELECT 1 FROM usage_samples us WHERE us.device_id=d.id)`
	noSampleArgs := []any{}
	if deviceID != "" {
		noSampleQuery += ` AND d.id=$1`
		noSampleArgs = append(noSampleArgs, deviceID)
	}
	noSampleQuery += ` ORDER BY d.name LIMIT 100`
	rows, err = a.db.Query(noSampleCtx, noSampleQuery, noSampleArgs...)
	if err == nil {
		for rows.Next() {
			var name string
			if rows.Scan(&name) == nil {
				out.DevicesWithoutSamples = append(out.DevicesWithoutSamples, name)
			}
		}
		rows.Close()
	}

	writeJSON(w, http.StatusOK, out)
}

// clearUsage deletes every usage sample and rollup. Admins only; audited with counts only.
func (a *app) clearUsage(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear usage data")
		return
	}
	defer tx.Rollback(r.Context())
	counts := map[string]int64{}
	for _, table := range []string{"usage_client_hourly", "usage_hourly", "usage_client_samples", "usage_samples"} {
		tag, err := tx.Exec(r.Context(), `DELETE FROM `+table)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not clear usage data")
			return
		}
		counts[table] = tag.RowsAffected()
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "usage.clear", "usage", "", counts); err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear usage data")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear usage data")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// usageStatusForTests is a small seam: it returns the exact interval strings the API accepts.
func usageIntervalForRange(rangeKey string) (string, bool) {
	switch rangeKey {
	case "", "24h":
		return "24 hours", true
	case "7d":
		return "7 days", true
	case "30d":
		return "30 days", true
	}
	return "", false
}

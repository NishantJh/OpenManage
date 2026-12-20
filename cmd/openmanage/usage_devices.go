package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// Bandwidth B2b (docs/bandwidth.md): per-device Internet totals. The router that owns the
// WAN runs nlbwmon, which counts bytes per device MAC. When it is installed, OpenManage reads
// those totals (read-only) and adds the change since the last read to that device's hour.
// Nothing is installed or changed on the device. The first read only sets the baseline; a lower
// value than before is a reset (nlbwmon empties its table each accounting period).

const (
	usageDeviceTop     = 100
	usageDeviceMaxRows = 1024
	nlbwTimeout        = 8 * time.Second
)

// nlbwOperation prints nothing when nlbwmon is missing, else its per-MAC totals as JSON.
var nlbwOperation = func() operation {
	op := withTimeout(nlbwTimeout, readOperation("nlbw_totals", "Per-device Internet totals",
		`command -v nlbw >/dev/null 2>&1 || exit 0; nlbw -c json -g mac 2>/dev/null`))
	op.OutputLimit = 256 << 10
	return op
}()

type nlbwRow struct {
	MAC      string
	Down, Up int64
}

// parseNlbw reads `nlbw -c json -g mac` output. found is true when the output is nlbwmon's
// table (even an empty one). Columns are found by name; down is rx_bytes and up is tx_bytes.
// Zero or bad MACs, negative counts and rows past the cap are skipped; repeated MACs are summed.
func parseNlbw(output string) (rows []nlbwRow, found bool) {
	var doc struct {
		Columns []string            `json:"columns"`
		Data    [][]json.RawMessage `json:"data"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(output)), &doc) != nil || len(doc.Columns) == 0 {
		return nil, false
	}
	mi, ri, ti := -1, -1, -1
	for i, c := range doc.Columns {
		switch c {
		case "mac":
			mi = i
		case "rx_bytes":
			ri = i
		case "tx_bytes":
			ti = i
		}
	}
	if mi < 0 || ri < 0 || ti < 0 {
		return nil, false
	}
	index := map[string]int{}
	for _, rec := range doc.Data {
		if len(rec) <= mi || len(rec) <= ri || len(rec) <= ti {
			continue
		}
		var raw string
		if json.Unmarshal(rec[mi], &raw) != nil {
			continue
		}
		mac, ok := normalizeMAC(raw)
		if !ok || mac == "00:00:00:00:00:00" {
			continue
		}
		var down, up int64
		if json.Unmarshal(rec[ri], &down) != nil || json.Unmarshal(rec[ti], &up) != nil || down < 0 || up < 0 {
			continue
		}
		if i, seen := index[mac]; seen {
			rows[i].Down += down
			rows[i].Up += up
			continue
		}
		if len(rows) >= usageDeviceMaxRows {
			continue
		}
		index[mac] = len(rows)
		rows = append(rows, nlbwRow{mac, down, up})
	}
	return rows, true
}

// applyDeviceUsage stores one read from a router in one transaction.
func applyDeviceUsage(ctx context.Context, tx pgx.Tx, deviceID string, key []byte, rows []nlbwRow, now time.Time) error {
	hour := now.UTC().Truncate(time.Hour)
	for _, r := range rows {
		k := clientKey(key, r.MAC)
		var lastDown, lastUp int64
		err := tx.QueryRow(ctx, `SELECT down_bytes, up_bytes FROM usage_device_counters WHERE device_id=$1 AND client_key=$2`,
			deviceID, k).Scan(&lastDown, &lastUp)
		if err == nil {
			down, up := counterDelta(lastDown, r.Down), counterDelta(lastUp, r.Up)
			if down > 0 || up > 0 {
				if _, err := tx.Exec(ctx, `INSERT INTO usage_device_hourly(client_key,hour,mac_hint,down_bytes,up_bytes) VALUES($1,$2,$3,$4,$5)
					ON CONFLICT (client_key,hour) DO UPDATE SET
						down_bytes=usage_device_hourly.down_bytes+EXCLUDED.down_bytes, up_bytes=usage_device_hourly.up_bytes+EXCLUDED.up_bytes`,
					k, hour, maskMAC(r.MAC), down, up); err != nil {
					return err
				}
			}
		} else if err != pgx.ErrNoRows {
			return err
		}
		// Baselines of MACs missing from a read are kept: a reset empties the table, and
		// counterDelta already treats a lower value as a restart.
		if _, err := tx.Exec(ctx, `INSERT INTO usage_device_counters(device_id,client_key,down_bytes,up_bytes,read_at) VALUES($1,$2,$3,$4,$5)
			ON CONFLICT (device_id,client_key) DO UPDATE SET down_bytes=EXCLUDED.down_bytes, up_bytes=EXCLUDED.up_bytes, read_at=EXCLUDED.read_at`,
			deviceID, k, r.Down, r.Up, now); err != nil {
			return err
		}
	}
	return nil
}

// pollDeviceUsage reads nlbwmon on a router that has a WAN, in the open session. Failures are
// quiet: the interface counters are already stored.
func (a *app) pollDeviceUsage(ctx context.Context, session *deviceSession, deviceID string) {
	result := session.run(nlbwOperation)
	if result.Status != "ok" {
		return
	}
	rows, found := parseNlbw(result.Output)
	a.usageNlbw.set(deviceID, found)
	if !found {
		return
	}
	key, err := encryptionKey()
	if err != nil {
		return
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	if err = applyDeviceUsage(ctx, tx, deviceID, key, rows, time.Now()); err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		log.Printf("usage tracking could not store device totals for device %s", deviceID)
	}
}

// usageNlbwCache remembers which routers have nlbwmon (memory only).
type usageNlbwCache struct {
	mu   sync.Mutex
	data map[string]bool
}

func (c *usageNlbwCache) set(id string, found bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.data == nil {
		c.data = map[string]bool{}
	}
	c.data[id] = found
}

func (c *usageNlbwCache) any() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, v := range c.data {
		if v {
			return true
		}
	}
	return false
}

type deviceUsage struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	MACHint string `json:"mac_hint"`
	Type    string `json:"type"`
	Vendor  string `json:"vendor,omitempty"`
	MAC     string `json:"mac,omitempty"` // administrators only
	IP      string `json:"ip,omitempty"`
	WiFi    bool   `json:"wifi"`
	Down    int64  `json:"down_bytes"`
	Up      int64  `json:"up_bytes"`
}

type deviceUsageView struct {
	Enabled        bool          `json:"enabled"`
	Available      bool          `json:"available"`
	Hours          int           `json:"hours"`
	WANBytes       int64         `json:"wan_bytes"`
	MatchedPercent *int          `json:"matched_percent,omitempty"`
	Devices        []deviceUsage `json:"devices"`
}

// getDeviceUsage returns the top devices by Internet bytes over the last ?hours= (1 to 720,
// default 24). Operator and admin. Hidden clients are left out, as on the map.
func (a *app) getDeviceUsage(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_device_usage") {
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
	out := deviceUsageView{Hours: hours, Available: a.usageNlbw.any(), Devices: []deviceUsage{}}
	ctx := r.Context()
	fail := func() { writeError(w, http.StatusInternalServerError, "could not read device usage") }
	if err := a.db.QueryRow(ctx, `SELECT usage_tracking_enabled FROM monitoring_settings WHERE id=TRUE`).Scan(&out.Enabled); err != nil {
		fail()
		return
	}
	const window = `u.hour >= date_trunc('hour', NOW()) - ($1::int - 1) * INTERVAL '1 hour'`
	var matched int64
	if err := a.db.QueryRow(ctx, `SELECT COALESCE(SUM(down_bytes+up_bytes),0)::bigint FROM usage_device_hourly u WHERE `+window, hours).Scan(&matched); err != nil {
		fail()
		return
	}
	if err := a.db.QueryRow(ctx, `SELECT COALESCE(SUM(u.rx_bytes+u.tx_bytes),0)::bigint FROM usage_hourly u
		JOIN usage_counters c ON c.device_id=u.device_id AND c.iface=u.iface AND c.is_wan WHERE `+window, hours).Scan(&out.WANBytes); err != nil {
		fail()
		return
	}
	if out.WANBytes > 0 {
		p := int(matched * 100 / out.WANBytes)
		if p > 100 {
			p = 100
		}
		out.MatchedPercent = &p
	}
	rows, err := a.db.Query(ctx, `SELECT u.client_key, MAX(u.mac_hint), SUM(u.down_bytes)::bigint, SUM(u.up_bytes)::bigint,
			COALESCE(NULLIF(c.label,''), c.dhcp_name, ''), c.client_key IS NOT NULL, COALESCE(c.hidden, FALSE), MAX(c.mac_ciphertext)
		FROM usage_device_hourly u LEFT JOIN wifi_clients c ON c.client_key=u.client_key
		WHERE `+window+` GROUP BY u.client_key, c.client_key, c.label, c.dhcp_name, c.hidden
		ORDER BY SUM(u.down_bytes+u.up_bytes) DESC LIMIT $2`, hours, usageDeviceTop+50)
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	// Lease names and IPs are in memory by MAC; hash them to match the stored keys.
	key, _ := encryptionKey()
	names, ips := map[string]string{}, map[string]string{}
	if key != nil {
		for mac, n := range a.leaseNames.all() {
			names[hex.EncodeToString(clientKey(key, mac))] = n
		}
		for mac, ip := range a.clientIPs.all() {
			ips[hex.EncodeToString(clientKey(key, mac))] = ip
		}
	}
	for rows.Next() {
		var k []byte
		var d deviceUsage
		var hidden bool
		var macCiphertext []byte
		if err := rows.Scan(&k, &d.MACHint, &d.Down, &d.Up, &d.Name, &d.WiFi, &hidden, &macCiphertext); err != nil {
			fail()
			return
		}
		if hidden || len(out.Devices) >= usageDeviceTop {
			continue
		}
		d.ID = hex.EncodeToString(k)
		if d.Name == "" {
			d.Name = names[d.ID]
		}
		d.Type, d.Vendor = classifyClientType(d.Name), vendorForClientRow(key, d.ID, d.Name, d.MACHint, macCiphertext)
		d.IP = ips[d.ID]
		out.Devices = append(out.Devices, d)
	}
	if rows.Err() != nil {
		fail()
		return
	}
	sort.SliceStable(out.Devices, func(i, j int) bool {
		return out.Devices[i].Down+out.Devices[i].Up > out.Devices[j].Down+out.Devices[j].Up
	})
	if user, ok := r.Context().Value(userContextKey).(authUser); ok && canDo(user.Role, "see_client_macs") {
		macs := a.clientMACsByID(r.Context())
		for i := range out.Devices {
			out.Devices[i].MAC = macs[out.Devices[i].ID]
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// forget drops a deleted device's nlbwmon flag.
func (c *usageNlbwCache) forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.data, id)
}

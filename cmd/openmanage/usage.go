package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// Bandwidth tracking, phase B1a (plan.md Section 13, docs/bandwidth.md). Opt-in, run
// from the monitoring loop under its advisory lock. Each device is asked, over one typed
// read-only operation, for the byte counters of its network interfaces. The change since the
// previous read is added to that clock hour's row. A counter that went backwards (reboot) is
// taken as a reset, so a delta is never negative. Hourly rows are kept 30 days. Per-client
// Wi-Fi bytes (B1b, usage_clients.go) ride on the client poll; the Usage page (B1c) comes later.

const (
	usageEvery         = 5 * time.Minute
	usageSecondReadGap = time.Minute
	usageMaxInterfaces = 64
	// usageBatchLimit caps the polls started per scheduler pass, so unreachable devices (up to
	// ~20 s each, three at a time) cannot hold the monitoring lock for long. Devices wait in
	// order of their last poll, so every one is reached.
	usageBatchLimit    = 6
	usageRetentionDays = 30
	usageMaxHours      = 24 * usageRetentionDays
	usageTimeout       = 8 * time.Second
)

// usageOperation prints "wan NAME" when a WAN interface is up, then "if NAME RX TX" per
// interface. Read-only: it only reads sysfs counters and one ubus status.
var usageOperation = withUsageOutput(withTimeout(usageTimeout, readOperation("interface_counters", "Interface byte counters",
	`w=$(ubus call network.interface.wan status 2>/dev/null | jsonfilter -e '@.l3_device' 2>/dev/null); `+
		`[ -n "$w" ] && echo "wan $w"; `+
		// The physical port under the WAN device: software offload hides most traffic from a
		// PPPoE or VLAN device but not from the port. Follow lower_* only while the lower
		// device has a single upper, so a port shared with the LAN is never picked.
		`p=$(ubus call network.interface.wan status 2>/dev/null | jsonfilter -e '@.device' 2>/dev/null); `+
		`while [ -n "$p" ]; do set -- /sys/class/net/$p/lower_*; [ -e "$1" ] || break; l=${1##*/lower_}; `+
		`set -- /sys/class/net/$l/upper_*; [ $# -eq 1 ] && [ -e "$1" ] || break; p=$l; done; `+
		`[ -n "$w" ] && [ -n "$p" ] && echo "wanphys $p"; `+
		`echo "offload $(uci -q get firewall.@defaults[0].flow_offloading || echo 0) $(uci -q get firewall.@defaults[0].flow_offloading_hw || echo 0)"; `+
		`for d in /sys/class/net/*; do n=${d##*/}; [ "$n" = lo ] && continue; `+
		`[ -e "$d/dsa/tagging" ] && echo "conduit $n"; `+
		`echo "if $n $(cat $d/statistics/rx_bytes 2>/dev/null) $(cat $d/statistics/tx_bytes 2>/dev/null)"; done; `+
		portClientsScript+`echo "@@ wifi"; ubus call network.wireless status 2>/dev/null | head -c `+strconv.Itoa(wifiStatusCap)+`; echo; true`)))

// withUsageOutput raises the output limit: the bridge forwarding rows (up to 256 per bridge,
// about 45 bytes each) would exceed the default 8 KiB and fail the whole read.
func withUsageOutput(op operation) operation {
	op.OutputLimit = 64 << 10
	return op
}

var usageIfaceName = regexp.MustCompile(`^[A-Za-z0-9_.@-]{1,32}$`)

// Virtual interfaces (PPPoE, IFB for traffic shaping, tunnels, container links) are not physical
// ports and their counters repeat traffic that a real port already reports. They are skipped,
// except when one is the WAN device itself (a PPPoE uplink), which the Usage page needs.
var usageVirtualIface = regexp.MustCompile(`^(ifb|pppoe|ppp|tun|tap|wg|veth|docker|dummy|macvlan|ipvlan|sit|gre|ip6tnl|ip6gre|6in4|6to4|he-|ip6)`)

func virtualUsageIface(name, wan string) bool {
	return name != wan && usageVirtualIface.MatchString(name)
}

type ifaceCounter struct {
	Name   string
	RX, TX int64
}

// parseUsage reads the operation's output: the WAN device name ("" if none) and the counters.
// Malformed lines, odd names and counters beyond the cap are skipped.
func parseUsage(output string) (wan string, counters []ifaceCounter) {
	for _, line := range strings.Split(output, "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) == 2 && f[0] == "wan" && usageIfaceName.MatchString(f[1]):
			wan = f[1]
		case len(f) == 4 && f[0] == "if" && usageIfaceName.MatchString(f[1]) && len(counters) < usageMaxInterfaces:
			if virtualUsageIface(f[1], wan) {
				continue
			}
			rx, err1 := strconv.ParseInt(f[2], 10, 64)
			tx, err2 := strconv.ParseInt(f[3], 10, 64)
			if err1 == nil && err2 == nil && rx >= 0 && tx >= 0 {
				counters = append(counters, ifaceCounter{f[1], rx, tx})
			}
		}
	}
	return wan, counters
}

// parseWANPhys returns the physical port under the WAN device, or "" when it is absent or the
// same as the WAN device. This is the port whose counters are correct with software offload on.
func parseWANPhys(output string) string {
	wan, phys := "", ""
	for _, line := range strings.Split(output, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && usageIfaceName.MatchString(f[1]) {
			switch f[0] {
			case "wan":
				wan = f[1]
			case "wanphys":
				phys = f[1]
			}
		}
	}
	if wan == "" || phys == wan {
		return ""
	}
	return phys
}

// parseOffload returns the software and hardware flow offload flags the device printed.
func parseOffload(output string) (software, hardware bool) {
	for _, line := range strings.Split(output, "\n") {
		if f := strings.Fields(line); len(f) == 3 && f[0] == "offload" {
			return f[1] == "1", f[2] == "1"
		}
	}
	return false, false
}

// counterDelta is the bytes moved since the last read. A lower value than before means the
// counter restarted from zero, so the new value is the traffic since then.
func counterDelta(last, cur int64) int64 {
	if cur >= last {
		return cur - last
	}
	return cur
}

// wifiIface is one wireless interface from the appended `network.wireless status` JSON.
type wifiIface struct{ ssid, band string }

func parseWifiStatusIfaces(output string) map[string]wifiIface {
	idx := strings.Index(output, "@@ wifi")
	if idx < 0 {
		return nil
	}
	raw := strings.TrimSpace(output[idx+len("@@ wifi"):])
	if raw == "" {
		return nil
	}
	var radios map[string]struct {
		Config struct {
			Band   string `json:"band"`
			Hwmode string `json:"hwmode"`
		} `json:"config"`
		Interfaces []struct {
			Ifname string `json:"ifname"`
			Config struct {
				SSID string `json:"ssid"`
			} `json:"config"`
		} `json:"interfaces"`
	}
	if json.Unmarshal([]byte(raw), &radios) != nil {
		return nil
	}
	out := map[string]wifiIface{}
	for _, radio := range radios {
		band := wifiBandLabel(radio.Config.Band, radio.Config.Hwmode)
		for _, iface := range radio.Interfaces {
			if !usageIfaceName.MatchString(iface.Ifname) || iface.Config.SSID == "" {
				continue
			}
			out[iface.Ifname] = wifiIface{ssid: iface.Config.SSID, band: band}
		}
	}
	return out
}

// parseWifiLabels turns the wireless status into printable labels, so a usage row for
// phy0-ap0 reads "HomeWiFi · 5 GHz" instead of the raw interface name.
func parseWifiLabels(output string) map[string]string {
	ifaces := parseWifiStatusIfaces(output)
	if ifaces == nil {
		return nil
	}
	labels := map[string]string{}
	for name, i := range ifaces {
		labels[name] = i.ssid
		if i.band != "" {
			labels[name] += " · " + i.band
		}
	}
	return labels
}

// parseWifiSSIDs maps each wireless interface to its network name.
func parseWifiSSIDs(output string) map[string]string {
	out := map[string]string{}
	for name, i := range parseWifiStatusIfaces(output) {
		out[name] = i.ssid
	}
	return out
}

func wifiBandLabel(band, hwmode string) string {
	switch band {
	case "2g", "5g", "6g":
		return bandName(band)
	}
	switch hwmode {
	case "11a":
		return "5 GHz"
	case "11g", "11b":
		return "2.4 GHz"
	}
	return ""
}

// usageKind labels an interface for display: the WAN device, Wi-Fi, bridge or other port.
func usageKind(name string, isWAN bool) string {
	switch {
	case isWAN:
		return "wan"
	case strings.HasPrefix(name, "phy") && strings.Contains(name, "-ap"), strings.HasPrefix(name, "wlan"):
		return "wifi"
	case strings.HasPrefix(name, "br-"):
		return "bridge"
	}
	return "port"
}

// applyUsage stores one read for a device in one transaction. The first read of an interface
// only sets its baseline. labels carries human-readable names for Wi-Fi interfaces.
func applyUsage(ctx context.Context, tx pgx.Tx, deviceID, wan string, counters []ifaceCounter, labels map[string]string, now time.Time) error {
	hour := now.UTC().Truncate(time.Hour)
	for _, c := range counters {
		var lastRX, lastTX int64
		err := tx.QueryRow(ctx, `SELECT rx_bytes, tx_bytes FROM usage_counters WHERE device_id=$1 AND iface=$2`,
			deviceID, c.Name).Scan(&lastRX, &lastTX)
		if err == nil {
			rx, tx2 := counterDelta(lastRX, c.RX), counterDelta(lastTX, c.TX)
			if rx > 0 || tx2 > 0 {
				if _, err := tx.Exec(ctx, `INSERT INTO usage_hourly(device_id,iface,hour,rx_bytes,tx_bytes) VALUES($1,$2,$3,$4,$5)
					ON CONFLICT (device_id,iface,hour) DO UPDATE SET
						rx_bytes=usage_hourly.rx_bytes+EXCLUDED.rx_bytes, tx_bytes=usage_hourly.tx_bytes+EXCLUDED.tx_bytes`,
					deviceID, c.Name, hour, rx, tx2); err != nil {
					return err
				}
			}
		} else if err != pgx.ErrNoRows {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO usage_counters(device_id,iface,rx_bytes,tx_bytes,read_at,is_wan,label) VALUES($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (device_id,iface) DO UPDATE SET rx_bytes=EXCLUDED.rx_bytes, tx_bytes=EXCLUDED.tx_bytes,
				read_at=EXCLUDED.read_at, is_wan=EXCLUDED.is_wan, label=EXCLUDED.label`,
			deviceID, c.Name, c.RX, c.TX, now, wan != "" && c.Name == wan, labels[c.Name]); err != nil {
			return err
		}
	}
	return nil
}

// deleteVirtualUsage removes counters and hourly rows that an older version stored for virtual
// interfaces, so they stop counting toward the device totals after the next poll. The current WAN
// interface is kept even when it is virtual (PPPoE).
func deleteVirtualUsage(ctx context.Context, tx pgx.Tx, deviceID, wan string) error {
	const pattern = `^(ifb|pppoe|ppp|tun|tap|wg|veth|docker|dummy|macvlan|ipvlan|sit|gre|ip6tnl|ip6gre|6in4|6to4|he-|ip6)`
	if _, err := tx.Exec(ctx, `DELETE FROM usage_hourly WHERE device_id=$1 AND iface <> $2 AND iface ~ $3`,
		deviceID, wan, pattern); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM usage_counters WHERE device_id=$1 AND iface <> $2 AND iface ~ $3`,
		deviceID, wan, pattern)
	return err
}

// lastPolled is when the device was last polled (zero if never), for oldest-first ordering.
func (t *pollTracker) lastPolled(id string) time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.last[id]
}

func (a *app) runUsageBatch(ctx context.Context, lockConn *pgx.Conn) {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	ids, err := queryDeviceIDs(queryCtx, lockConn, `SELECT d.id::text FROM devices d
		JOIN device_credentials dc ON dc.device_id=d.id
		ORDER BY d.created_at`)
	cancel()
	if err != nil {
		log.Printf("usage schedule query failed")
		return
	}
	now := time.Now()
	var due []string
	for _, id := range ids {
		if a.usageDue(id, now) {
			due = append(due, id)
		}
	}
	sort.SliceStable(due, func(i, j int) bool { return a.usagePolls.lastPolled(due[i]).Before(a.usagePolls.lastPolled(due[j])) })
	if len(due) > usageBatchLimit {
		due = due[:usageBatchLimit]
	}
	runBounded(ctx, due, a.pollUsage)
	if liveFlowsUnlocked {
		a.collectSiteHistory(ctx)
	}
	a.pruneUsage(ctx)
}

// usageDue schedules the second read a minute after the first one, so a fresh device gets an
// hourly row quickly; after two reads the normal five-minute cadence applies. A device that has
// never been read successfully waits the normal interval, so failures do not retry every minute.
func (a *app) usageDue(id string, now time.Time) bool {
	every := usageEvery
	if a.usagePolls.readCount(id) == 1 {
		every = usageSecondReadGap
	}
	return a.usagePolls.due(id, now, every)
}

func (a *app) pollUsage(parent context.Context, deviceID string) {
	if a.scheduledJobBusy(parent, deviceID) {
		return
	}
	ctx, cancel := context.WithTimeout(parent, healthCheckTimeout+usageTimeout)
	defer cancel()
	a.usagePolls.mark(deviceID, time.Now()) // failures wait a full interval too
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return
	}
	session, err := openPooledDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		return
	}
	result := session.run(usageOperation)
	if result.Status != "ok" {
		session.Close()
		return
	}
	wan, counters := parseUsage(result.Output)
	// Only the router that owns the WAN is asked for per-device totals (nlbwmon), so a second
	// cascaded router never counts a device twice.
	if wan != "" && len(counters) > 0 {
		a.pollDeviceUsage(ctx, session, deviceID)
	}
	session.Close()
	if len(counters) == 0 {
		return
	}
	// A PPPoE or VLAN WAN device misses offloaded traffic, so the physical port under it is the
	// WAN. The virtual device is dropped (and its old rows deleted below).
	if phys := parseWANPhys(result.Output); phys != "" {
		kept := counters[:0]
		for _, c := range counters {
			if c.Name != wan {
				kept = append(kept, c)
			}
		}
		counters, wan = kept, phys
	}
	sw, hw := parseOffload(result.Output)
	a.usageOffload.set(deviceID, sw, hw)
	// On a DSA switch the CPU port (eth0) carries every user port's traffic, so it would show
	// each byte twice. Hide it, unless it is the Internet port itself.
	conduits := parseConduits(result.Output)
	counters = dropConduits(counters, conduits, wan)
	ctx, cancelSave := saveContext(parent) // slow reads must not lose the counters
	defer cancelSave()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	// Store where the wired clients are (C8): the same transaction as the counters, so Usage,
	// IPAM and the Map read one answer and a restart keeps it. A failed role/uplink read skips
	// only the client links; the traffic counters still land.
	err = a.storePolledWiredClients(ctx, tx, deviceID, result.Output)
	if err == nil {
		err = applyUsage(ctx, tx, deviceID, wan, counters, parseWifiLabels(result.Output), time.Now())
	}
	if err == nil {
		err = deleteVirtualUsage(ctx, tx, deviceID, wan)
	}
	for name := range conduits {
		if err == nil && name != wan {
			err = deleteUsageIface(ctx, tx, deviceID, name)
		}
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		log.Printf("usage tracking could not store counters for device %s", deviceID)
		return
	}
	a.usagePolls.addRead(deviceID)
}

func (a *app) pruneUsage(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	_, _ = a.db.Exec(ctx, `DELETE FROM usage_hourly WHERE hour < NOW() - $1 * INTERVAL '1 day'`, usageRetentionDays)
	_, _ = a.db.Exec(ctx, `DELETE FROM usage_counters WHERE read_at < NOW() - INTERVAL '7 days'`)
	_, _ = a.db.Exec(ctx, `DELETE FROM usage_client_hourly WHERE hour < NOW() - $1 * INTERVAL '1 day'`, usageRetentionDays)
	_, _ = a.db.Exec(ctx, `DELETE FROM usage_client_counters WHERE read_at < NOW() - INTERVAL '7 days'`)
	_, _ = a.db.Exec(ctx, `DELETE FROM usage_device_hourly WHERE hour < NOW() - $1 * INTERVAL '1 day'`, usageRetentionDays)
	_, _ = a.db.Exec(ctx, `DELETE FROM usage_device_counters WHERE read_at < NOW() - INTERVAL '7 days'`)
	_, _ = a.db.Exec(ctx, `DELETE FROM usage_site_daily WHERE day < CURRENT_DATE - $1::int`, siteHistoryKeepDays)
	_ = a.recordSiteDaily(ctx, time.Now(), nil)
}

type usagePoint struct {
	Hour time.Time `json:"hour"`
	RX   int64     `json:"rx_bytes"`
	TX   int64     `json:"tx_bytes"`
}

type usageInterface struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	RX         int64  `json:"rx_bytes"`
	TX         int64  `json:"tx_bytes"`
	// PortCount is the optional physical port count set on the device page (0 means auto).
	PortCount int `json:"port_count"`
	// UplinkKind/Name/Port describe where this device's uplink goes when set on its page.
	UplinkKind string `json:"uplink_kind"`
	UplinkName string `json:"uplink_name"`
	UplinkPort string `json:"uplink_port"`
	// LocalPort is the local interface carrying the uplink when set on the device page.
	LocalPort string `json:"uplink_local_port"`
	// Label is a human-readable name for the interface, for example "HomeWiFi · 5 GHz".
	Label string `json:"label"`
	// Channel is the channel a Wi-Fi interface is on now, from its connected clients.
	Channel int          `json:"channel,omitempty"`
	Series  []usagePoint `json:"series"`
	// Clients are the connected devices on this interface: wired devices behind a port, or the
	// Wi-Fi clients associated to a radio.
	Clients []portClientView `json:"clients"`
}

type usageView struct {
	Enabled    bool             `json:"enabled"`
	Hours      int              `json:"hours"`
	Interfaces []usageInterface `json:"interfaces"`
	// Collecting says a baseline counter read exists but no hourly row has been written yet,
	// so the page can explain the short wait instead of looking broken.
	Collecting bool `json:"collecting"`
	// OffloadSoftware/Hardware: any device with flow offloading on (from the last read).
	OffloadSoftware bool `json:"offload_software"`
	OffloadHardware bool `json:"offload_hardware"`
	// LiveConnectionsEnabled says whether the admin-only live connections view is on.
	LiveConnectionsEnabled bool `json:"live_connections_enabled"`
}

// usageOffloadCache keeps each device's last offload flags (memory only).
type usageOffloadCache struct {
	mu   sync.Mutex
	data map[string][2]bool
}

func (c *usageOffloadCache) set(id string, sw, hw bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.data == nil {
		c.data = map[string][2]bool{}
	}
	c.data[id] = [2]bool{sw, hw}
}

func (c *usageOffloadCache) any() (sw, hw bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, v := range c.data {
		sw, hw = sw || v[0], hw || v[1]
	}
	return sw, hw
}

// getUsage returns per-interface totals and hourly series for the last ?hours= (1 to 720,
// default 24). Operator and admin; readonly users do not see traffic.
func (a *app) getUsage(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_usage") {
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
	out, err := a.loadUsageView(r.Context(), hours)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read usage")
		return
	}
	if user, ok := r.Context().Value(userContextKey).(authUser); ok {
		out = a.withUsageMACs(r.Context(), user.Role, out)
	}
	writeJSON(w, http.StatusOK, out)
}

// shouldSwapUsageDirection returns true when a non-WAN interface's rx/tx counters should be
// swapped to read from the client side. The router's WAN, a device's configured or auto-detected
// uplink port, and br-lan on a device with an uplink all face upstream and are not swapped.
func shouldSwapUsageDirection(iface string, isWAN bool, uplinkLocalPort, detectedUplinkPort string) bool {
	if isWAN {
		return false
	}
	eff := uplinkLocalPort
	if eff == "" {
		eff = detectedUplinkPort
	}
	if eff != "" && (iface == eff || iface == "br-lan") {
		return false
	}
	return true
}

// loadUsageView builds the usage answer for the last `hours`. Shared by GET /api/usage and the
// network state snapshot (N3), so the two cannot drift.
func (a *app) loadUsageView(ctx context.Context, hours int) (usageView, error) {
	out := usageView{Hours: hours, Interfaces: []usageInterface{}}
	out.LiveConnectionsEnabled = liveFlowsUnlocked
	out.OffloadSoftware, out.OffloadHardware = a.usageOffload.any()
	if err := a.db.QueryRow(ctx, `SELECT usage_tracking_enabled FROM monitoring_settings WHERE id=TRUE`).Scan(&out.Enabled); err != nil {
		return usageView{}, err
	}
	detectedUplink := map[string]string{}
	if urows, uerr := a.db.Query(ctx, `SELECT child_id, child_port FROM network_links WHERE child_kind='device' AND child_port <> ''`); uerr == nil {
		for urows.Next() {
			var cid, cport string
			if urows.Scan(&cid, &cport) == nil && cid != "" && cport != "" {
				detectedUplink[cid] = cport
			}
		}
		urows.Close()
	}
	rows, err := a.db.Query(ctx, `SELECT u.device_id::text, d.name, u.iface, u.hour, u.rx_bytes, u.tx_bytes, COALESCE(c.is_wan, FALSE),
			COALESCE(pc.port_count, 0), COALESCE(ul.kind, 'auto'), COALESCE(ul.name, ''), COALESCE(ul.port, ''), COALESCE(ul.local_port, ''), COALESCE(NULLIF(pl.label, ''), c.label, '')
		FROM usage_hourly u JOIN devices d ON d.id=u.device_id
		LEFT JOIN usage_counters c ON c.device_id=u.device_id AND c.iface=u.iface
		LEFT JOIN device_port_labels pl ON pl.device_id=u.device_id AND pl.port=u.iface
		LEFT JOIN device_port_counts pc ON pc.device_id=u.device_id
		LEFT JOIN device_uplinks ul ON ul.device_id=u.device_id
		WHERE u.hour >= date_trunc('hour', NOW()) - ($1::int - 1) * INTERVAL '1 hour'
		ORDER BY d.name, u.device_id, u.iface, u.hour`, hours)
	if err != nil {
		return usageView{}, err
	}
	defer rows.Close()
	var cur *usageInterface
	for rows.Next() {
		var id, name, iface string
		var p usagePoint
		var isWAN bool
		var portCount int
		var uplinkKind, uplinkName, uplinkPort, uplinkLocalPort, label string
		if err := rows.Scan(&id, &name, &iface, &p.Hour, &p.RX, &p.TX, &isWAN, &portCount, &uplinkKind, &uplinkName, &uplinkPort, &uplinkLocalPort, &label); err != nil {
			return usageView{}, err
		}
		if cur == nil || cur.DeviceID != id || cur.Name != iface {
			out.Interfaces = append(out.Interfaces, usageInterface{DeviceID: id, DeviceName: name, Name: iface, Kind: usageKind(iface, isWAN),
				PortCount: portCount, UplinkKind: uplinkKind, UplinkName: uplinkName, UplinkPort: uplinkPort, LocalPort: uplinkLocalPort, Label: label, Series: []usagePoint{}, Clients: []portClientView{}})
			cur = &out.Interfaces[len(out.Interfaces)-1]
		}
		// Counters are the device's own view: rx is what the port received. On the WAN that is
		// Internet download. On every other port (LAN, Wi-Fi AP, bridge, mesh) rx is what clients
		// sent, so it is upload and tx is download. Swap so every row reads from the client side.
		// The port a device's uplink is set or auto-detected on (and br-lan alongside it) faces
		// upstream, so it reads like the WAN.
		if shouldSwapUsageDirection(iface, isWAN, uplinkLocalPort, detectedUplink[id]) {
			p.RX, p.TX = p.TX, p.RX
		}
		cur.RX += p.RX
		cur.TX += p.TX
		cur.Series = append(cur.Series, p)
	}
	if err := rows.Err(); err != nil {
		return usageView{}, err
	}
	if len(out.Interfaces) == 0 {
		if err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM usage_counters)`).Scan(&out.Collecting); err != nil {
			return usageView{}, err
		}
	}
	a.fillPortClients(ctx, out.Interfaces)
	a.fillWifiClients(ctx, out.Interfaces)
	return out, nil
}

// clearUsage deletes all stored usage data (admin, audited).
func (a *app) clearUsage(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "clear_usage") {
		return
	}
	actor := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete usage data")
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), `DELETE FROM usage_hourly`)
	if err == nil {
		_, err = tx.Exec(r.Context(), `DELETE FROM usage_counters`)
	}
	if err == nil {
		_, err = tx.Exec(r.Context(), `DELETE FROM usage_client_hourly`)
	}
	if err == nil {
		_, err = tx.Exec(r.Context(), `DELETE FROM usage_client_counters`)
	}
	if err == nil {
		_, err = tx.Exec(r.Context(), `DELETE FROM usage_device_hourly`)
	}
	if err == nil {
		_, err = tx.Exec(r.Context(), `DELETE FROM usage_device_counters`)
	}
	if err == nil {
		_, err = tx.Exec(r.Context(), `DELETE FROM usage_site_daily`)
	}
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, actor.ID, "usage.clear", "usage", "", map[string]any{"rows": tag.RowsAffected()})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete usage data")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// forget drops a deleted device's offload flags.
func (c *usageOffloadCache) forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.data, id)
}

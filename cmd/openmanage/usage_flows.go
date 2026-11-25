package main

import (
	"context"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Live connections, phase B3a (docs/bandwidth.md). One read-only operation over the
// router's connection table, grouped by the home device that started each flow. Nothing
// is stored: the answer is held in memory for ten seconds so repeated clicks do not hit
// the router, and an admin view is audited. Offloaded flows and a table without byte
// accounting are reported plainly instead of guessed.

const (
	usageFlowsTimeout   = 8 * time.Second
	usageFlowsOutputCap = 256 << 10
	usageFlowsMaxRows   = 400
	usageFlowsMaxDevice = 50
	usageFlowsTopRows   = 10
	usageFlowsCacheTTL  = 10 * time.Second
)

// connectionTableOperation prints the accounting flag, then one `flow` line per valid
// connection, biggest first, and a total line. It only reads /proc; it never changes a
// setting and never installs a package.
var connectionTableOperation = withFlowsOutput(withTimeout(usageFlowsTimeout, readOperation("connection_table", "Live connections",
	`f=/proc/net/nf_conntrack; [ -r "$f" ] || { echo missing; exit 0; }; `+
		`echo "acct $(cat /proc/sys/net/netfilter/nf_conntrack_acct 2>/dev/null || echo 0)"; `+
		`awk '`+
		`{ total++; proto=$3; if (proto != "tcp" && proto != "udp" && proto != "icmp" && proto != "icmpv6") next; `+
		`tuple=0; src=""; dst=""; dport=0; up=0; down=0; off=0; `+
		`for (i=1;i<=NF;i++) { t=$i; `+
		`if (t=="[OFFLOAD]" || t=="[HW_OFFLOAD]") off=1; `+
		`else if (t ~ /^src=/) { tuple++; if (tuple==1) src=substr(t,5) } `+
		`else if (t ~ /^dst=/) { if (tuple==1) dst=substr(t,5) } `+
		`else if (t ~ /^dport=/) { if (tuple==1) dport=substr(t,7)+0 } `+
		`else if (t ~ /^bytes=/) { v=substr(t,7)+0; if (tuple==1) up=v; else if (tuple==2) down=v } } `+
		`if (src=="" || dst=="") next; `+
		`if (n < `+strconv.Itoa(usageFlowsMaxRows)+`) { n++; idx=n } `+
		`else { small=1; for (k=2;k<=n;k++) if (U[k]+W[k] < U[small]+W[small]) small=k; `+
		`if (up+down <= U[small]+W[small]) next; idx=small } `+
		`S[idx]=src; D[idx]=dst; P[idx]=dport; U[idx]=up; W[idx]=down; O[idx]=off; R[idx]=proto } `+
		`END { for (i=1;i<=n;i++) { best=i; for (j=i+1;j<=n;j++) if (U[j]+W[j] > U[best]+W[best]) best=j; `+
		`if (best!=i) { ts=S[i];S[i]=S[best];S[best]=ts; td=D[i];D[i]=D[best];D[best]=td; `+
		`tp=P[i];P[i]=P[best];P[best]=tp; tu=U[i];U[i]=U[best];U[best]=tu; `+
		`tw=W[i];W[i]=W[best];W[best]=tw; to=O[i];O[i]=O[best];O[best]=to; `+
		`tr=R[i];R[i]=R[best];R[best]=tr } `+
		`printf "flow %s %s %s %d %d %d %d\n", R[i], S[i], D[i], P[i], U[i], W[i], O[i] } `+
		`printf "total %d\n", total }' "$f"`)))

func withFlowsOutput(op operation) operation {
	op.OutputLimit = usageFlowsOutputCap
	return op
}

type usageFlowRow struct {
	Proto     string
	Src       string
	Dst       string
	DPort     int
	Up        int64
	Down      int64
	Offloaded bool
}

// parseConnectionTable reads the operation output. Malformed lines, non-IP addresses,
// unknown protocols and out-of-range ports are dropped. Only flows started by a private
// or link-local address are kept, because a home device started them.
func parseConnectionTable(output string) (available, accounting bool, total int, rows []usageFlowRow) {
	available = true
	for _, line := range strings.Split(output, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "missing":
			return false, false, 0, nil
		case "acct":
			if len(f) == 2 {
				accounting = f[1] == "1"
			}
		case "total":
			if len(f) == 2 {
				if n, err := strconv.Atoi(f[1]); err == nil && n >= 0 {
					total = n
				}
			}
		case "flow":
			if len(f) != 8 {
				continue
			}
			proto := f[1]
			switch proto {
			case "tcp", "udp", "icmp", "icmpv6":
			default:
				continue
			}
			src, dst := net.ParseIP(f[2]), net.ParseIP(f[3])
			if src == nil || dst == nil {
				continue
			}
			if !src.IsPrivate() && !src.IsLinkLocalUnicast() {
				continue
			}
			port, err := strconv.Atoi(f[4])
			if err != nil || port < 0 || port > 65535 {
				continue
			}
			up, err1 := strconv.ParseInt(f[5], 10, 64)
			down, err2 := strconv.ParseInt(f[6], 10, 64)
			if err1 != nil || err2 != nil || up < 0 || down < 0 {
				continue
			}
			rows = append(rows, usageFlowRow{Proto: proto, Src: src.String(), Dst: dst.String(),
				DPort: port, Up: up, Down: down, Offloaded: f[7] == "1"})
		}
	}
	if len(rows) > usageFlowsMaxRows {
		rows = rows[:usageFlowsMaxRows]
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].Up+rows[i].Down > rows[j].Up+rows[j].Down
	})
	return available, accounting, total, rows
}

// usageFlowService names the common destination ports. It is a fixed list, so no DNS
// lookup leaves the server.
var usageFlowService = map[int]string{
	22: "SSH", 25: "SMTP", 53: "DNS", 67: "DHCP", 68: "DHCP", 80: "HTTP", 110: "POP3",
	123: "Time", 143: "IMAP", 443: "HTTPS", 445: "SMB", 554: "RTSP", 587: "SMTP",
	993: "IMAPS", 995: "POP3S", 1194: "OpenVPN", 1883: "MQTT", 3389: "RDP", 5353: "mDNS",
	6053: "ESPHome", 8080: "HTTP", 8123: "Home Assistant", 8443: "HTTPS", 51820: "WireGuard",
}

func usageFlowServiceName(port int) string {
	if name, ok := usageFlowService[port]; ok {
		return name
	}
	return ""
}

type usageFlowTop struct {
	Dst       string `json:"dst"`
	Port      int    `json:"port"`
	Proto     string `json:"proto"`
	Service   string `json:"service,omitempty"`
	Up        int64  `json:"up_bytes"`
	Down      int64  `json:"down_bytes"`
	Offloaded bool   `json:"offloaded"`
}

type usageFlowDevice struct {
	Name        string         `json:"name"`
	IP          string         `json:"ip"`
	Connections int            `json:"connections"`
	Up          int64          `json:"up_bytes"`
	Down        int64          `json:"down_bytes"`
	Top         []usageFlowTop `json:"top"`
}

type usageFlowsView struct {
	Available        bool              `json:"available"`
	Accounting       bool              `json:"accounting"`
	TotalConnections int               `json:"total_connections"`
	ReadAt           time.Time         `json:"read_at"`
	Devices          []usageFlowDevice `json:"devices"`
}

// usageFlowsCache keeps the last answer in memory for ten seconds. It holds no per-user
// data and nothing is written to the database.
type usageFlowsCache struct {
	mu       sync.Mutex
	at       time.Time
	deviceID string
	view     usageFlowsView
}

func (c *usageFlowsCache) get(deviceID string, now time.Time) (usageFlowsView, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.deviceID != deviceID || c.at.IsZero() || !now.After(c.at) || now.Sub(c.at) >= usageFlowsCacheTTL {
		return usageFlowsView{}, false
	}
	return c.view, true
}

func (c *usageFlowsCache) set(deviceID string, view usageFlowsView, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at, c.deviceID, c.view = now, deviceID, view
}

// buildUsageFlows groups the rows by source address and names each device from the
// in-memory lease and neighbour caches. An unknown address keeps its IP as the name.
func (a *app) buildUsageFlows(rows []usageFlowRow, total int, accounting bool, readAt time.Time) usageFlowsView {
	ipName := map[string]string{}
	for mac, ip := range a.clientIPs.all() {
		if name := a.leaseNames.lookup(mac); name != "" {
			ipName[ip] = name
		}
	}
	byIP := map[string]*usageFlowDevice{}
	for _, row := range rows {
		d := byIP[row.Src]
		if d == nil {
			name := ipName[row.Src]
			if name == "" {
				name = row.Src
			}
			d = &usageFlowDevice{Name: name, IP: row.Src, Top: []usageFlowTop{}}
			byIP[row.Src] = d
		}
		d.Connections++
		d.Up += row.Up
		d.Down += row.Down
		d.Top = append(d.Top, usageFlowTop{Dst: row.Dst, Port: row.DPort, Proto: row.Proto,
			Service: usageFlowServiceName(row.DPort), Up: row.Up, Down: row.Down, Offloaded: row.Offloaded})
	}
	out := usageFlowsView{Available: true, Accounting: accounting, TotalConnections: total,
		ReadAt: readAt, Devices: make([]usageFlowDevice, 0, len(byIP))}
	for _, d := range byIP {
		sort.SliceStable(d.Top, func(i, j int) bool {
			return d.Top[i].Up+d.Top[i].Down > d.Top[j].Up+d.Top[j].Down
		})
		if len(d.Top) > usageFlowsTopRows {
			d.Top = d.Top[:usageFlowsTopRows]
		}
		out.Devices = append(out.Devices, *d)
	}
	sort.SliceStable(out.Devices, func(i, j int) bool {
		return out.Devices[i].Up+out.Devices[i].Down > out.Devices[j].Up+out.Devices[j].Down
	})
	if len(out.Devices) > usageFlowsMaxDevice {
		out.Devices = out.Devices[:usageFlowsMaxDevice]
	}
	return out
}

// readUsageFlows reads the WAN router once. Tests replace it through app.usageFlowsRead.
func (a *app) readUsageFlows(ctx context.Context, deviceID string) (string, string) {
	if a.usageFlowsRead != nil {
		return a.usageFlowsRead(ctx, deviceID)
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return "", "could not load the router credential"
	}
	session, err := openDeviceSession(ctx, target, usageFlowsTimeout)
	if err != nil {
		return "", "could not open a verified SSH session to the router"
	}
	defer session.Close()
	res := session.run(connectionTableOperation)
	if res.Status != "ok" {
		return "", "the router did not return its connection table"
	}
	return res.Output, ""
}

// getUsageFlows serves GET /api/usage/flows. Admin only, read-only, nothing stored.
func (a *app) getUsageFlows(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_usage_flows") {
		return
	}
	var deviceID string
	err := a.db.QueryRow(r.Context(), `SELECT device_id::text FROM usage_counters WHERE is_wan ORDER BY read_at DESC LIMIT 1`).Scan(&deviceID)
	if err != nil {
		// No router with an Internet port has been read yet.
		writeJSON(w, http.StatusOK, usageFlowsView{Available: false, Devices: []usageFlowDevice{}})
		return
	}
	now := time.Now().UTC()
	if view, ok := a.flowsCache.get(deviceID, now); ok {
		a.auditUsageFlows(r, deviceID, view)
		writeJSON(w, http.StatusOK, view)
		return
	}
	output, msg := a.readUsageFlows(r.Context(), deviceID)
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	available, accounting, total, rows := parseConnectionTable(output)
	view := usageFlowsView{Available: available, Accounting: accounting, Devices: []usageFlowDevice{}}
	if available {
		view = a.buildUsageFlows(rows, total, accounting, now)
	}
	a.flowsCache.set(deviceID, view, now)
	a.auditUsageFlows(r, deviceID, view)
	writeJSON(w, http.StatusOK, view)
}

// auditUsageFlows records one admin view. A failed audit never hides the answer.
func (a *app) auditUsageFlows(r *http.Request, deviceID string, view usageFlowsView) {
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		return
	}
	defer tx.Rollback(r.Context())
	if err := insertAuditEvent(r.Context(), tx, user.ID, "usage.flows.view", "device", deviceID,
		map[string]any{"connections": view.TotalConnections, "devices": len(view.Devices)}); err != nil {
		return
	}
	_ = tx.Commit(r.Context())
}

package main

import (
	"context"
	"net"
	"net/http"
	"regexp"
	"slices"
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
	usageFlowsMaxDNS    = 1000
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
		`printf "total %d\n", total }' "$f"; `+
		// Names the clients looked up, when dnsmasq query logging is on: "reply|cached NAME is IP".
		// An address that answered for two different names is left out (the log does not say which
		// client asked), names are capped at 100 characters and 1000 lines, so the output stays far
		// under the SSH cap. Read-only; on a device without logread or logging it prints nothing.
		`echo "dnslog $(uci -q get dhcp.@dnsmasq[0].logqueries 2>/dev/null || echo 0)"; `+
		`logread 2>/dev/null | tail -n 4000 | awk '/dnsmasq\[/ { if (!($0 ~ / reply / || $0 ~ / cached /)) { q=""; next } `+
		// A CDN answer is a CNAME chain; its addresses belong to the first name, the one asked for.
		`for (i=1;i<NF;i++) if ($i=="reply" || $i=="cached") { n=$(i+1); v=$(i+3); if ($(i+2)=="is" && n!="" && length(n)<=100) { if (v=="<CNAME>") { if (q=="") q=n } else if (v ~ /^[0-9.]+$/ || v ~ /^[0-9a-fA-F]*:[0-9a-fA-F:]+$/) { if (q!="") n=q; if ((v in N) && N[v]!=n) A[v]=1; N[v]=n } } } } `+
		`END { for (ip in N) if (!(ip in A)) print "dns " ip " " N[ip] }' | head -n `+strconv.Itoa(usageFlowsMaxDNS))))

// parseDNSLogOn reads the "dnslog 0|1" line: whether dnsmasq query logging is on.
func parseDNSLogOn(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "dnslog" {
			return f[1] == "1"
		}
	}
	return false
}

// parseDNSNames reads the "dns IP NAME" lines: the website name a client looked up for an
// address. Names must look like host names; anything else is dropped.
func parseDNSNames(output string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || f[0] != "dns" {
			continue
		}
		ip := net.ParseIP(f[1])
		name := strings.ToLower(strings.TrimSuffix(f[2], "."))
		if ip == nil || len(name) > 253 || !dnsNamePattern.MatchString(name) {
			continue
		}
		out[ip.String()] = name
	}
	return out
}

var dnsNamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]*[a-z0-9])?$`)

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
	Dst string `json:"dst"`
	// DstName is the website or host name for Dst: a name a client looked up (router DNS
	// log), a home device name, or a reverse-DNS name. Empty when none is known.
	DstName   string `json:"dst_name,omitempty"`
	Port      int    `json:"port"`
	Proto     string `json:"proto"`
	Service   string `json:"service,omitempty"`
	Up        int64  `json:"up_bytes"`
	Down      int64  `json:"down_bytes"`
	Offloaded bool   `json:"offloaded"`
	Count     int    `json:"count,omitempty"`
	// Owner is who holds the address ("Google server"), set only when no name is known.
	Owner string `json:"owner,omitempty"`
	// Country fields come from the embedded DB-IP IPv4 database. Empty for IPv6,
	// private and unknown addresses.
	CountryCode string  `json:"country_code,omitempty"`
	CountryName string  `json:"country_name,omitempty"`
	CountryLat  float64 `json:"country_lat,omitempty"`
	CountryLon  float64 `json:"country_lon,omitempty"`
}

// usageFlowCountry is the live view grouped by destination country. It is computed from
// the top rows shown, never stored.
type usageFlowCountry struct {
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Lat         float64  `json:"lat"`
	Lon         float64  `json:"lon"`
	Connections int      `json:"connections"`
	Up          int64    `json:"up_bytes"`
	Down        int64    `json:"down_bytes"`
	Devices     []string `json:"devices,omitempty"`
}

type usageFlowDevice struct {
	Name        string `json:"name"`
	IP          string `json:"ip"`
	Connections int    `json:"connections"`
	Up          int64  `json:"up_bytes"`
	Down        int64  `json:"down_bytes"`
	// TotalUp and TotalDown are the device's full usage over the last TotalHours, from the
	// stored per-device totals (nlbwmon). Nil when none are stored for it, so the page never
	// shows a zero for "unknown".
	TotalUp    *int64             `json:"total_up_bytes,omitempty"`
	TotalDown  *int64             `json:"total_down_bytes,omitempty"`
	TotalHours int                `json:"total_hours,omitempty"`
	Top        []usageFlowTop     `json:"top"`
	Countries  []usageFlowCountry `json:"countries,omitempty"`
}

type usageFlowsView struct {
	Available        bool               `json:"available"`
	Accounting       bool               `json:"accounting"`
	TotalConnections int                `json:"total_connections"`
	ReadAt           time.Time          `json:"read_at"`
	Devices          []usageFlowDevice  `json:"devices"`
	Countries        []usageFlowCountry `json:"countries"`
	// GeoSource is the DB-IP month the embedded country data came from.
	GeoSource string `json:"geo_source,omitempty"`
	// RouterID is the device that was read; DNSLog says whether its DNS query logging is on, which
	// website names need. The page links to the setting when it is off.
	RouterID string `json:"router_id,omitempty"`
	DNSLog   bool   `json:"dns_log"`
	// DNSServer says a DNS server connection is saved; DNSServerError why it could not be read.
	DNSServer        bool   `json:"dns_server"`
	DNSServerError   string `json:"dns_server_error,omitempty"`
	ClientTrackingOn *bool  `json:"client_tracking_on,omitempty"`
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
func (a *app) buildUsageFlows(ctx context.Context, rows []usageFlowRow, total int, accounting bool, readAt time.Time, dns map[string]string, server dnsNames) usageFlowsView {
	ipName := map[string]string{}
	for mac, ip := range a.clientIPs.all() {
		if name := a.leaseNames.lookup(mac); name != "" {
			ipName[ip] = name
		}
	}
	type topKey struct {
		dst   string
		port  int
		proto string
	}
	byIP := map[string]*usageFlowDevice{}
	topByIP := map[string]map[topKey]*usageFlowTop{}
	for _, row := range rows {
		d := byIP[row.Src]
		if d == nil {
			name := ipName[row.Src]
			if name == "" && dns != nil {
				name = dns[row.Src]
			}
			if name == "" {
				name = row.Src
			}
			d = &usageFlowDevice{Name: name, IP: row.Src, Top: []usageFlowTop{}}
			byIP[row.Src] = d
			topByIP[row.Src] = map[topKey]*usageFlowTop{}
		}
		d.Connections++
		d.Up += row.Up
		d.Down += row.Down
		tk := topKey{dst: row.Dst, port: row.DPort, proto: row.Proto}
		if cur, ok := topByIP[row.Src][tk]; ok {
			cur.Up += row.Up
			cur.Down += row.Down
			cur.Count++
			cur.Offloaded = cur.Offloaded || row.Offloaded
		} else {
			entry := &usageFlowTop{Dst: row.Dst, Port: row.DPort, Proto: row.Proto,
				DstName: ipName[row.Dst], Service: usageFlowServiceName(row.DPort), Up: row.Up, Down: row.Down, Offloaded: row.Offloaded, Count: 1}
			if info, ok := geoLookup(row.Dst); ok {
				entry.CountryCode, entry.CountryName = info.Code, info.Name
				entry.CountryLat, entry.CountryLon = info.Lat, info.Lon
			}
			topByIP[row.Src][tk] = entry
		}
	}
	out := usageFlowsView{Available: true, Accounting: accounting, TotalConnections: total,
		ReadAt: readAt, Devices: make([]usageFlowDevice, 0, len(byIP)), Countries: []usageFlowCountry{}, GeoSource: geoDataSource}
	if a.db != nil {
		var trackingOn bool
		if err := a.db.QueryRow(ctx, `SELECT client_tracking_enabled FROM monitoring_settings WHERE id=TRUE`).Scan(&trackingOn); err == nil {
			out.ClientTrackingOn = &trackingOn
		}
	}
	for ip, d := range byIP {
		for _, entry := range topByIP[ip] {
			d.Top = append(d.Top, *entry)
		}
		sort.SliceStable(d.Top, func(i, j int) bool {
			ti, tj := d.Top[i].Up+d.Top[i].Down, d.Top[j].Up+d.Top[j].Down
			if ti != tj {
				return ti > tj
			}
			if d.Top[i].Dst != d.Top[j].Dst {
				return d.Top[i].Dst < d.Top[j].Dst
			}
			if d.Top[i].Port != d.Top[j].Port {
				return d.Top[i].Port < d.Top[j].Port
			}
			return d.Top[i].Proto < d.Top[j].Proto
		})
		if len(d.Top) > usageFlowsTopRows {
			d.Top = d.Top[:usageFlowsTopRows]
		}
		d.Countries = aggregateFlowCountries(d.Top, d.Name)
		out.Devices = append(out.Devices, *d)
	}
	nameDestinations(out.Devices, dns, server)
	a.fillDeviceTotals(ctx, out.Devices)
	sort.SliceStable(out.Devices, func(i, j int) bool {
		ti, tj := out.Devices[i].Up+out.Devices[i].Down, out.Devices[j].Up+out.Devices[j].Down
		if ti != tj {
			return ti > tj
		}
		return out.Devices[i].IP < out.Devices[j].IP
	})
	if len(out.Devices) > usageFlowsMaxDevice {
		out.Devices = out.Devices[:usageFlowsMaxDevice]
	}
	out.Countries = aggregateViewCountries(out.Devices)
	return out
}

// aggregateFlowCountries groups one device's top rows by destination country.
func aggregateFlowCountries(rows []usageFlowTop, deviceName string) []usageFlowCountry {
	byCode := map[string]*usageFlowCountry{}
	for _, t := range rows {
		if t.CountryCode == "" {
			continue
		}
		c := byCode[t.CountryCode]
		if c == nil {
			c = &usageFlowCountry{Code: t.CountryCode, Name: t.CountryName, Lat: t.CountryLat, Lon: t.CountryLon}
			byCode[t.CountryCode] = c
		}
		count := t.Count
		if count < 1 {
			count = 1
		}
		c.Connections += count
		c.Up += t.Up
		c.Down += t.Down
		if deviceName != "" && !slices.Contains(c.Devices, deviceName) {
			c.Devices = append(c.Devices, deviceName)
		}
	}
	out := make([]usageFlowCountry, 0, len(byCode))
	for _, c := range byCode {
		out = append(out, *c)
	}
	sortFlowCountries(out)
	return out
}

// aggregateViewCountries merges the per-device country lists for the map.
func aggregateViewCountries(devices []usageFlowDevice) []usageFlowCountry {
	byCode := map[string]*usageFlowCountry{}
	for _, d := range devices {
		for _, c := range d.Countries {
			cur := byCode[c.Code]
			if cur == nil {
				cur = &usageFlowCountry{Code: c.Code, Name: c.Name, Lat: c.Lat, Lon: c.Lon}
				byCode[c.Code] = cur
			}
			cur.Connections += c.Connections
			cur.Up += c.Up
			cur.Down += c.Down
			for _, name := range c.Devices {
				if name != "" && !slices.Contains(cur.Devices, name) {
					cur.Devices = append(cur.Devices, name)
				}
			}
		}
	}
	out := make([]usageFlowCountry, 0, len(byCode))
	for _, c := range byCode {
		out = append(out, *c)
	}
	sortFlowCountries(out)
	return out
}

func sortFlowCountries(out []usageFlowCountry) {
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Connections != out[j].Connections {
			return out[i].Connections > out[j].Connections
		}
		ti, tj := out[i].Up+out[i].Down, out[j].Up+out[j].Down
		if ti != tj {
			return ti > tj
		}
		return out[i].Name < out[j].Name
	})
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
		writeJSON(w, http.StatusOK, usageFlowsView{Available: false, Devices: []usageFlowDevice{}, Countries: []usageFlowCountry{}, GeoSource: geoDataSource})
		return
	}
	now := time.Now().UTC()
	if view, ok := a.flowsCache.get(deviceID, now); ok {
		a.auditUsageFlows(r, deviceID, view)
		writeJSON(w, http.StatusOK, view)
		return
	}
	view, msg := a.loadUsageFlows(r.Context(), deviceID, now)
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	a.flowsCache.set(deviceID, view, now)
	a.auditUsageFlows(r, deviceID, view)
	writeJSON(w, http.StatusOK, view)
}

// loadUsageFlows reads the router once, names the destinations and records site history.
func (a *app) loadUsageFlows(ctx context.Context, deviceID string, now time.Time) (usageFlowsView, string) {
	output, msg := a.readUsageFlows(ctx, deviceID)
	if msg != "" {
		return usageFlowsView{}, msg
	}
	available, accounting, total, rows := parseConnectionTable(output)
	view := usageFlowsView{Available: available, Accounting: accounting, Devices: []usageFlowDevice{}, Countries: []usageFlowCountry{}, GeoSource: geoDataSource}
	if available {
		server, configured, serverErr := a.dnsServerNames(ctx)
		source := siteNamesState{From: "dns_server"}
		if !configured {
			server, configured = a.routerDNSNames(ctx, deviceID)
			source.From = "adguard"
		}
		view = a.buildUsageFlows(ctx, rows, total, accounting, now, parseDNSNames(output), server)
		view.DNSServer = configured
		if serverErr != nil {
			view.DNSServerError = serverErr.Error()
		}
		view.RouterID, view.DNSLog = deviceID, parseDNSLogOn(output)
		if serverErr != nil {
			source.Error = serverErr.Error()
		}
		if !configured || serverErr != nil {
			if source.From = "off"; view.DNSLog {
				source.From = "router_log"
			}
		}
		source.RouterID, source.Uncounted = deviceID, uncountedReason(accounting, rows)
		a.siteNames.set(source)
		a.recordFlowSiteHistory(ctx, now, view.Devices)
	}
	return view, ""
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

// nameDestinations fills DstName on the rows that will be shown: the name this device asked the
// DNS server for, else the router's DNS log, else a home device name. Without one, Owner says who
// holds the address. No reverse lookups: they give hosting names, not sites, and tell the upstream
// resolver which addresses were visited.
func nameDestinations(devices []usageFlowDevice, dns map[string]string, server dnsNames) {
	for di := range devices {
		for ti := range devices[di].Top {
			t := &devices[di].Top[ti]
			if name := server.name(devices[di].IP, t.Dst); name != "" {
				t.DstName = name
			} else if name := dns[t.Dst]; name != "" {
				t.DstName = name
			} else if t.DstName == "" {
				t.Owner = addressOwner(t.Dst)
			}
		}
	}
}

const usageFlowTotalHours = 24

// fillDeviceTotals adds each device's stored usage for the last day, so the card shows more than
// the bytes of connections open right now. Devices are matched by MAC through the in-memory
// address cache; a device with no stored usage keeps nil totals.
func (a *app) fillDeviceTotals(ctx context.Context, devices []usageFlowDevice) {
	if a.db == nil || len(devices) == 0 {
		return
	}
	key, err := encryptionKey()
	if err != nil {
		return
	}
	idByIP := map[string][]byte{}
	for mac, ip := range a.clientIPs.all() {
		idByIP[ip] = clientKey(key, mac)
	}
	var keys [][]byte
	for _, d := range devices {
		if k := idByIP[d.IP]; k != nil {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return
	}
	rows, err := a.db.Query(ctx, `SELECT client_key, SUM(down_bytes)::bigint, SUM(up_bytes)::bigint FROM usage_device_hourly
		WHERE hour >= date_trunc('hour', NOW()) - ($2::int - 1) * INTERVAL '1 hour' AND client_key = ANY($1::bytea[])
		GROUP BY client_key`, keys, usageFlowTotalHours)
	if err != nil {
		return
	}
	defer rows.Close()
	type tot struct{ down, up int64 }
	byKey := map[string]tot{}
	for rows.Next() {
		var k []byte
		var t tot
		if rows.Scan(&k, &t.down, &t.up) == nil {
			byKey[string(k)] = t
		}
	}
	for i := range devices {
		if t, ok := byKey[string(idByIP[devices[i].IP])]; ok {
			down, up := t.down, t.up
			devices[i].TotalDown, devices[i].TotalUp, devices[i].TotalHours = &down, &up, usageFlowTotalHours
		}
	}
}

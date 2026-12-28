package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// Wi-Fi client tracking for the device location map (docs/wifi.md).
// Opt-in, run from the monitoring loop under its advisory lock. Each enrolled AP is
// asked, over the typed operation below, which clients hostapd has associated. A
// client's place is the AP it is associated with; nothing here measures position.

const (
	clientPollMin         = 60
	clientPollMax         = 600
	clientVisibleFor      = 24 * time.Hour // dots disappear after this
	minRoamHistoryDays    = 1              // roaming history, days; default 30 set by the migration
	maxRoamHistoryDays    = 365
	clientLabelLimit      = 60
	clientBodyLimit       = 4 * 1024
	clientMaxInterfaces   = 16
	clientMaxPerInterface = 256
	// hostapd prints a long block per client (capabilities, counters), so a busy AP needs far more
	// than a few KB; the limit still bounds what a device can make us hold.
	// The usteer table (usteerOutputCap) and the wireless status (wifiStatusCap) are printed too,
	// so the limit adds them on top of the hostapd budget; otherwise a large section could make
	// the whole poll, associated clients included, fail.
	clientOutputLimit = 1<<20 + usteerOutputCap + wifiStatusCap + stationOutputCap
	wifiStatusCap     = 64 << 10
	// `iw station dump` prints one block per associated station; cap it like the usteer table.
	stationOutputCap = 256 << 10
	pollErrorMax     = 120
	noKeyPollError   = "no SSH key is stored. Set one up with the key icon on the Devices page"
)

// wifiClientsOperation reads the hostapd association tables, plus two small side tables
// used only for naming devices: the DHCP lease file (MAC and hostname) and the IPv4
// neighbour table (MAC and IP). Both are capped at 256 lines. When usteer is installed, its
// client table (every AP's signal for each client it hears) is added, capped at 512 KiB (usteerOutputCap); it
// is read-only and absent otherwise. The wireless status (SSID and band per interface) is
// appended last for display names. The command is fixed: it prints those, then lists the
// hostapd ubus objects and asks each for its clients.
var wifiClientsOperation = operation{
	Name: "wifi_clients", Label: "Wi-Fi clients", Class: operationRead, Roles: readOnlyRoles,
	Timeout: healthCheckTimeout, OutputLimit: clientOutputLimit, Audit: auditBestEffort,
	command: `echo "##leases"; awk 'length($4)>0 && length($4)<=60 && $4!="*" {print $2, $4}' /tmp/dhcp.leases 2>/dev/null | head -n 256; ` +
		`echo "##leaseips"; awk 'NF>=3 {print $2, $3}' /tmp/dhcp.leases 2>/dev/null | head -n 256; ` +
		`echo "##hosts"; uci -q show dhcp 2>/dev/null | grep -E '^dhcp[.][^.]+(=host|[.](name|mac)=)' | head -n 512; ` +
		`echo "##neigh"; ip -4 neigh show 2>/dev/null | awk '$4=="lladdr" {print $5, $1, $NF}' | head -n 256; ` +
		`echo "##stations"; for i in $(iw dev 2>/dev/null | awk '$1=="Interface"{print $2}'); do iw dev "$i" station dump 2>/dev/null; done | head -c ` + strconv.Itoa(stationOutputCap) + `; ` +
		`echo "##radar"; for n in $(ubus list 'hostapd.*'); do ubus call "$n" get_status 2>/dev/null | grep -q '"DFS"' && echo "${n#hostapd.}"; done; ` +
		`echo "##usteer"; ubus call usteer get_clients 2>/dev/null | head -c 524288; ` +
		`for n in $(ubus list 'hostapd.*'); do echo "@@ $n"; ubus call "$n" get_clients; done; ` +
		`echo "@@ wifi"; ubus call network.wireless status 2>/dev/null | head -c ` + strconv.Itoa(wifiStatusCap) + `; true`,
}

var hostapdObjectPattern = regexp.MustCompile(`^hostapd\.[A-Za-z0-9_.-]{1,32}$`)

type polledClient struct {
	MAC       string
	Interface string
	SSID      string // network name, empty when the AP did not report it
	Signal    *int
	Freq      int // MHz of the interface, 0 when hostapd did not report it
	// TransitionCapable: the client announced 802.11v BSS transition support.
	TransitionCapable bool
	Name              string // DHCP or reverse DNS hostname, empty when none is known
	// Up and Down are the station's byte counters since it associated (up = sent by the client),
	// nil when this hostapd does not report them.
	Up, Down *int64
	// QS2 (docs/guided-care.md): the negotiated link rate and the station's cumulative retry
	// counters from `iw station dump`. Nil when the device has no `iw` or the field is absent.
	LinkRateMbps *int
	TxPackets    *int64
	TxRetries    *int64
	TxFailed     *int64
	// From `iw station dump`: how long ago the station associated, and how long it has been silent.
	ConnectedSecs *int64
	InactiveMS    *int64
}

// stationSample is one `iw station dump` block, keyed by MAC. Pointers keep "not reported"
// apart from a real zero.
type stationSample struct {
	LinkRateMbps *int
	TxPackets    *int64
	TxRetries    *int64
	TxFailed     *int64
	// ConnectedSecs is how long the station has been associated.
	ConnectedSecs *int64
	InactiveMS    *int64
}

var leaseNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,59}$`)

var uciHostLine = regexp.MustCompile(`^dhcp\.([A-Za-z0-9_@\[\]-]+)(?:=(host)|\.(name|mac)=((?:'[^']*'\s*)+))$`)

var uciQuoted = regexp.MustCompile(`'([^']*)'`)

// parseStaticHosts reads the "##hosts" section: the router's configured static DHCP hosts
// (uci "host" sections with a name and one or more MACs). dnsmasq answers DNS and sets lease
// names from these, so they beat the name a client sent. Anything that is not a plain
// hostname or MAC is dropped.
func parseStaticHosts(preamble string) map[string]string {
	isHost, names, macs := map[string]bool{}, map[string]string{}, map[string][]string{}
	in := false
	for _, line := range strings.Split(preamble, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "##") {
			in = line == "##hosts"
			continue
		}
		m := uciHostLine.FindStringSubmatch(line)
		if !in || m == nil {
			continue
		}
		switch {
		case m[2] == "host":
			isHost[m[1]] = true
		case m[3] == "name":
			// A list value arrives as several quoted tokens; the first one names the host.
			if v := uciQuoted.FindStringSubmatch(m[4]); v != nil && leaseNamePattern.MatchString(v[1]) {
				names[m[1]] = v[1]
			}
		case m[3] == "mac":
			// "option mac 'a b'" is one token with spaces, "list mac" is one token per MAC.
			for _, v := range uciQuoted.FindAllStringSubmatch(m[4], -1) {
				macs[m[1]] = append(macs[m[1]], strings.Fields(v[1])...)
			}
		}
	}
	out := map[string]string{}
	for section, name := range names {
		if !isHost[section] {
			continue
		}
		for _, raw := range macs[section] {
			if mac, ok := normalizeMAC(raw); ok {
				out[mac] = name
			}
		}
	}
	return out
}

// parsePreamble reads the "##leases", "##leaseips" and "##neigh" side tables the operation prints before
// the first hostapd section. Both are "MAC value" lines. Hostnames come from the clients
// themselves, so anything that is not a plain hostname is dropped; neighbour addresses
// must be IPv4 literals.
func parsePreamble(preamble string) (leases map[string]string, neigh map[string]string) {
	t := parseSideTables(preamble)
	neigh = map[string]string{}
	for mac, ip := range t.LeaseIPs {
		neigh[mac] = ip
	}
	for mac, ip := range t.Neigh {
		neigh[mac] = ip // the live neighbour table comes last and wins
	}
	return t.LeaseNames, neigh
}

// sideTables keeps the lease and neighbour tables apart, so the address list can say which
// source reported an address. All maps are keyed by normalised MAC.
type sideTables struct {
	LeaseNames map[string]string // "##leases": MAC -> hostname
	LeaseIPs   map[string]string // "##leaseips": MAC -> IPv4
	Neigh      map[string]string // "##neigh": MAC -> IPv4
	Stale      map[string]bool   // MACs whose Neigh entry is STALE
}

// parseSideTables is the single parser for the "##leases", "##leaseips" and "##neigh" tables.
func parseSideTables(preamble string) sideTables {
	t := sideTables{LeaseNames: map[string]string{}, LeaseIPs: map[string]string{}, Neigh: map[string]string{}, Stale: map[string]bool{}}
	section := ""
	for _, line := range strings.Split(preamble, "\n") {
		switch line = strings.TrimSpace(line); line {
		case "##leases", "##leaseips", "##hosts", "##neigh", "##stations", "##usteer":
			section = line
			continue
		}
		f := strings.Fields(line)
		if len(f) != 2 && !(section == "##neigh" && len(f) == 3) {
			continue
		}
		mac, ok := normalizeMAC(f[0])
		if !ok {
			continue
		}
		switch section {
		case "##leases":
			if leaseNamePattern.MatchString(f[1]) {
				t.LeaseNames[mac] = f[1]
			}
		case "##leaseips", "##neigh":
			if ip := net.ParseIP(f[1]); ip != nil && ip.To4() != nil {
				if section == "##neigh" {
					stale := len(f) == 3 && f[2] == "STALE"
					// A MAC with several entries keeps a confirmed one over an old one.
					if _, ok := t.Neigh[mac]; ok && stale && !t.Stale[mac] {
						continue
					}
					t.Stale[mac] = stale
					t.Neigh[mac] = ip.String()
				} else {
					t.LeaseIPs[mac] = ip.String()
				}
			}
		}
	}
	return t
}

// parseWifiClients turns the operation's output into associated clients. Malformed
// sections are skipped; the device is untrusted, so names and counts are bounded.
func parseWifiClients(output string) []polledClient {
	var out []polledClient
	seen := map[string]bool{}
	interfaces := 0
	for _, section := range strings.Split("\n"+output, "\n@@ ")[1:] {
		name, body, _ := strings.Cut(section, "\n")
		name = strings.TrimSpace(name)
		if !hostapdObjectPattern.MatchString(name) || interfaces >= clientMaxInterfaces {
			continue
		}
		interfaces++
		var parsed struct {
			Freq    int `json:"freq"`
			Clients map[string]struct {
				Assoc  *bool `json:"assoc"`
				Signal *int  `json:"signal"`
				Caps   []int `json:"extended_capabilities"`
				Bytes  *struct {
					RX *int64 `json:"rx"`
					TX *int64 `json:"tx"`
				} `json:"bytes"`
			} `json:"clients"`
		}
		if json.Unmarshal([]byte(body), &parsed) != nil {
			continue
		}
		n := 0
		for rawMAC, c := range parsed.Clients {
			if n++; n > clientMaxPerInterface {
				break
			}
			mac, ok := normalizeMAC(rawMAC)
			if !ok || (c.Assoc != nil && !*c.Assoc) || seen[mac] {
				continue
			}
			seen[mac] = true
			sig := c.Signal
			if sig != nil && (*sig > 0 || *sig < -127) {
				sig = nil
			}
			pc := polledClient{MAC: mac, Interface: strings.TrimPrefix(name, "hostapd."), Signal: sig, Freq: parsed.Freq}
			pc.TransitionCapable = len(c.Caps) > 2 && c.Caps[2]&(1<<3) != 0
			if b := c.Bytes; b != nil && b.RX != nil && b.TX != nil && *b.RX >= 0 && *b.TX >= 0 {
				pc.Up, pc.Down = b.RX, b.TX
			}
			out = append(out, pc)
		}
	}
	return out
}

// parseStationDump reads the "##stations" section: `iw dev <if> station dump` for every
// wireless interface. It returns the negotiated link rate (tx, else rx) and the station's
// cumulative tx packets, retries and failed frames, keyed by MAC. A device without `iw`
// prints nothing, so the map is empty and the score reports "no data".
func parseStationDump(preamble string) map[string]stationSample {
	out := map[string]stationSample{}
	in := false
	var mac string
	var cur stationSample
	var txRate, rxRate *int
	flush := func() {
		if mac == "" {
			return
		}
		if cur.LinkRateMbps == nil {
			if txRate != nil {
				cur.LinkRateMbps = txRate
			} else if rxRate != nil {
				cur.LinkRateMbps = rxRate
			}
		}
		out[mac] = cur
		mac, cur, txRate, rxRate = "", stationSample{}, nil, nil
	}
	for _, line := range strings.Split(preamble, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "##") {
			flush()
			in = line == "##stations"
			continue
		}
		if !in {
			continue
		}
		if strings.HasPrefix(line, "Station ") {
			flush()
			if f := strings.Fields(line); len(f) >= 2 {
				if m, ok := normalizeMAC(f[1]); ok {
					mac = m
				}
			}
			continue
		}
		if mac == "" {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "tx bitrate":
			if v := parseRateMbps(value); v != nil {
				txRate = v
			}
		case "rx bitrate":
			if v := parseRateMbps(value); v != nil {
				rxRate = v
			}
		case "tx packets":
			if v, ok := parseCounter(value); ok {
				cur.TxPackets = &v
			}
		case "tx retries":
			if v, ok := parseCounter(value); ok {
				cur.TxRetries = &v
			}
		case "connected time":
			if v, ok := parseCounter(value); ok {
				cur.ConnectedSecs = &v
			}
		case "inactive time":
			if v, ok := parseCounter(value); ok {
				cur.InactiveMS = &v
			}
		case "tx failed":
			if v, ok := parseCounter(value); ok {
				cur.TxFailed = &v
			}
		}
	}
	flush()
	return out
}

// parseRateMbps reads the number in "866.7 MBit/s VHT-MCS ..." and rounds it to whole Mbps.
// Anything outside 0..100000 is dropped rather than stored as a wild value.
func parseRateMbps(value string) *int {
	f := strings.Fields(value)
	if len(f) == 0 {
		return nil
	}
	rate, err := strconv.ParseFloat(f[0], 64)
	if err != nil || rate < 0 || rate > 100000 {
		return nil
	}
	v := int(rate + 0.5)
	return &v
}

func parseCounter(value string) (int64, bool) {
	f := strings.Fields(value)
	if len(f) == 0 {
		return 0, false
	}
	v, err := strconv.ParseInt(f[0], 10, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

func normalizeMAC(raw string) (string, bool) {
	hw, err := net.ParseMAC(strings.TrimSpace(raw))
	if err != nil || len(hw) != 6 {
		return "", false
	}
	return hw.String(), true
}

// maskMAC keeps the first three octets so the UI can tell devices apart without
// showing a full hardware address.
func maskMAC(mac string) string { return mac[:8] + ":••:••:••" }

func clientKey(key []byte, mac string) []byte {
	sub := hmac.New(sha256.New, key)
	sub.Write([]byte("openmanage:wifi-client-key:v1"))
	m := hmac.New(sha256.New, sub.Sum(nil))
	m.Write([]byte(mac))
	return m.Sum(nil)
}

func clientAAD(k []byte) string { return "openmanage:wifi-client:v1:" + hex.EncodeToString(k) }

type clientState struct {
	DeviceID  string
	Connected bool
}

// classifyAssociation says what event, if any, a client seen on deviceID produces
// given where it was last recorded.
func classifyAssociation(prev *clientState, deviceID string) string {
	switch {
	case prev == nil || !prev.Connected:
		return "connect"
	case prev.DeviceID != deviceID:
		return "roam"
	}
	return ""
}

// leaseCache holds the hostnames each enrolled device's DHCP server last reported, so a
// client seen on one AP can be named from the lease file of a different router. In
// memory: after a restart every device is simply polled once.
type leaseCache struct {
	mu    sync.Mutex
	names map[string]map[string]string // device ID -> MAC -> hostname
	at    map[string]time.Time         // device ID -> when its table was last set
}

func (c *leaseCache) set(deviceID string, leases map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.names == nil {
		c.names = map[string]map[string]string{}
	}
	if c.at == nil {
		c.at = map[string]time.Time{}
	}
	if len(leases) == 0 {
		delete(c.names, deviceID)
		delete(c.at, deviceID)
		return
	}
	c.names[deviceID] = leases
	c.at[deviceID] = time.Now()
}

func (c *leaseCache) lookup(mac string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, leases := range c.names {
		if name := leases[mac]; name != "" {
			return name
		}
	}
	return ""
}

// all returns MAC -> value merged over every device's table; when several devices know the
// same MAC, the table set most recently wins.
func (c *leaseCache) all() map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]string{}
	newest := map[string]time.Time{}
	for id, m := range c.names {
		for mac, v := range m {
			if v != "" && (newest[mac].IsZero() || c.at[id].After(newest[mac])) {
				out[mac] = v
				newest[mac] = c.at[id]
			}
		}
	}
	return out
}

// leaseSection is the part of the operation's output before the first hostapd section.
func leaseSection(output string) string {
	return strings.Split("\n"+output, "\n@@ ")[0]
}

// ifaceLabels names the wireless interfaces an access point reported on its last client poll
// (phy0-ap0 -> "HomeWiFi · 5 GHz"). In memory only: after a restart the next poll fills it.
type ifaceLabels struct {
	mu       sync.RWMutex
	byDevice map[string]map[string]string
}

func (c *ifaceLabels) set(deviceID string, labels map[string]string) {
	if labels == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byDevice == nil {
		c.byDevice = map[string]map[string]string{}
	}
	if len(labels) == 0 {
		// A successful read with no interfaces clears names from an older configuration.
		delete(c.byDevice, deviceID)
		return
	}
	c.byDevice[deviceID] = labels
}

func (c *ifaceLabels) get(deviceID, iface string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.byDevice[deviceID][iface]
}

// every AP is simply polled once.
type pollTracker struct {
	mu     sync.Mutex
	last   map[string]time.Time
	status map[string]pollStatus
	// reads counts successful usage reads per device, so the second read can be scheduled
	// sooner than the steady-state interval.
	reads map[string]int
}

// pollStatus is the outcome of an AP's latest poll, shown in the UI so an AP that cannot be
// read is visible instead of silently having no devices. Error holds a fixed message, never
// device output.
type pollStatus struct {
	DeviceID string    `json:"device_id"`
	PolledAt time.Time `json:"polled_at"`
	OK       bool      `json:"ok"`
	Error    string    `json:"error,omitempty"`
	Clients  int       `json:"clients"`
	// Usteer says whether the AP answered `ubus call usteer get_clients` (usteer is installed and
	// running) and UsteerClients how many clients it heard on its own radios.
	Usteer        bool `json:"usteer"`
	UsteerClients int  `json:"usteer_clients"`
	// UsteerTruncated says usteer answered but its table hit the output cap and was cut off,
	// so it was skipped for this poll (placement falls back to the connected AP).
	UsteerTruncated bool `json:"usteer_truncated,omitempty"`
}

func (t *pollTracker) setUsteer(id string, present, truncated bool, clients int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if s, ok := t.status[id]; ok {
		s.Usteer, s.UsteerClients, s.UsteerTruncated = present, clients, truncated
		t.status[id] = s
	}
}

func (t *pollTracker) setStatus(id string, ok bool, errText string, clients int) {
	if len(errText) > pollErrorMax {
		errText = errText[:pollErrorMax]
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.status == nil {
		t.status = map[string]pollStatus{}
	}
	t.status[id] = pollStatus{DeviceID: id, PolledAt: time.Now(), OK: ok, Error: errText, Clients: clients}
}

func (t *pollTracker) statuses() []pollStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]pollStatus, 0, len(t.status))
	for _, v := range t.status {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DeviceID < out[j].DeviceID })
	return out
}

func (t *pollTracker) due(id string, now time.Time, every time.Duration) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return now.Sub(t.last[id]) >= every
}

func (t *pollTracker) mark(id string, at time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.last == nil {
		t.last = map[string]time.Time{}
	}
	t.last[id] = at
}

// addRead records one successful usage read for a device.
func (t *pollTracker) addRead(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.reads == nil {
		t.reads = map[string]int{}
	}
	t.reads[id]++
}

// readCount is how many successful usage reads a device has had.
func (t *pollTracker) readCount(id string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.reads[id]
}

func (a *app) runClientBatch(ctx context.Context, lockConn *pgx.Conn, settings monitoringSettings) {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	ids, err := queryDeviceIDs(queryCtx, lockConn, `SELECT d.id::text FROM devices d
		JOIN device_credentials dc ON dc.device_id=d.id ORDER BY d.created_at LIMIT 50`)
	cancel()
	if err != nil {
		log.Printf("client tracking schedule query failed")
		return
	}
	every := time.Duration(settings.ClientPollIntervalSeconds) * time.Second
	now := time.Now()
	var due []string
	for _, id := range ids {
		if a.clientPolls.due(id, now, every) {
			due = append(due, id)
		}
	}
	runBounded(ctx, due, a.pollWifiClients)
	a.haAPITick(ctx, time.Now())
	if len(due) > 0 {
		a.updatePlacements(ctx, every, time.Now())
	}
	a.recordRoomStays(ctx, every, time.Now())
	a.publishRoomPresence(ctx, every, time.Now())
	a.pruneWifiClients(ctx)
}

func (a *app) pollWifiClients(parent context.Context, deviceID string) {
	if a.scheduledJobBusy(parent, deviceID) {
		return
	}
	ctx, cancel := context.WithTimeout(parent, healthCheckTimeout+3*time.Second)
	defer cancel()
	a.clientPolls.mark(deviceID, time.Now()) // failures wait a full interval too
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		a.clientPolls.setStatus(deviceID, false, "could not load this device's SSH credentials", 0)
		return
	}
	var dhcpHost bool
	_ = a.db.QueryRow(ctx, `SELECT dhcp_host FROM devices WHERE id=$1`, deviceID).Scan(&dhcpHost)
	session, err := openPooledDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		a.clientPolls.setStatus(deviceID, false, "could not connect over SSH", 0)
		return
	}
	result := session.run(wifiClientsOperation)
	session.Close()
	if result.Status != "ok" {
		a.clientPolls.setStatus(deviceID, false, "poll failed: "+result.Error, 0)
		return // unknown, not "disconnected": leave the recorded state alone
	}
	jobCtx := ctx
	ctx, cancelSave := saveContext(parent) // a slow read must not lose what it returned
	defer cancelSave()
	leases, neigh := parsePreamble(leaseSection(result.Output))
	obs := buildObservation(parseSideTables(leaseSection(result.Output)), dhcpHost, time.Now())
	a.ipamObs.set(deviceID, obs)
	a.ingestObservationsAs(ctx, ingestSourcePoll, deviceID, obs) // persisted: a restart keeps the addresses
	a.recordMACsSeen(ctx, obs)
	if dhcpHost {
		a.wakeAutoRule(deviceID)  // phase I3b: a no-op unless an administrator turned the rule on
		a.wakeStaleRule(deviceID) // opt-in stale-reservation removal: a no-op unless turned on
		a.wakePlanAuto(deviceID)  // phase I5: a no-op unless an administrator turned Auto mode on
	}
	if !dhcpHost {
		leases = nil // only the DHCP host's lease file is trusted for names
	} else {
		for mac, name := range parseStaticHosts(leaseSection(result.Output)) {
			leases[mac] = name // configured names beat the name a client last sent
		}
	}
	a.leaseNames.set(deviceID, leases)
	if labels := parseWifiLabels(result.Output); labels != nil {
		a.wifiLabels.set(deviceID, labels)
	}
	if err := a.storeOnAir(ctx, deviceID, result.Output); err != nil {
		log.Printf("Wi-Fi broadcast check could not store results for device %s", deviceID)
	}
	a.autoRepair(jobCtx, deviceID, result.Output)
	clients := parseWifiClients(result.Output)
	ssids := parseWifiSSIDs(result.Output)
	for i := range clients {
		clients[i].SSID = ssids[clients[i].Interface]
	}
	// QS2: attach the link rate and retry counters `iw station dump` reported for each station.
	attachStations(clients, parseStationDump(leaseSection(result.Output)))
	clients, left := a.dropLeftovers(ctx, deviceID, clients)
	if strings.Contains(result.Output, "@@ hostapd.") {
		a.clientPolls.setStatus(deviceID, true, "", len(clients))
	} else {
		a.clientPolls.setStatus(deviceID, false, "no Wi-Fi (hostapd) interfaces reported by this device", 0)
	}
	heard, usteerPresent, usteerTruncated := parseUsteerClients(leaseSection(result.Output))
	// Nor is the signal of a leftover entry a reading of where the device is now.
	for _, c := range left {
		heard = slices.DeleteFunc(heard, func(h usteerObs) bool { return h.MAC == c.MAC })
	}
	a.clientIPs.set(deviceID, neigh)
	pending := map[string]string{} // MAC -> IP for clients no DHCP host has named
	for i := range clients {
		if name := a.leaseNames.lookup(clients[i].MAC); name != "" {
			clients[i].Name = name
		} else if ip := a.clientIPs.lookup(clients[i].MAC); ip != "" {
			// An AP's own neighbour table rarely holds its clients, so addresses also come
			// from the router's leases and neighbours, remembered from its latest poll.
			pending[clients[i].MAC] = ip
		}
	}
	if err := a.applyClientPoll(ctx, deviceID, clients); err != nil {
		log.Printf("client tracking could not store results for device %s", deviceID)
	} else if err := a.applySignalPoll(ctx, deviceID, mergeSignalObs(clients, heard), time.Now()); err != nil {
		log.Printf("client tracking could not store signals for device %s", deviceID)
	} else if err := a.applyClientUsage(ctx, deviceID, clients, time.Now()); err != nil {
		log.Printf("usage tracking could not store client bytes for device %s", deviceID)
	}
	a.clientPolls.setUsteer(deviceID, usteerPresent, usteerTruncated, len(heard))
	a.applyLeaseNames(ctx, leases)
	// Reverse DNS runs after the poll is stored, with its own budget, so a slow resolver
	// can never cost a poll its results.
	a.applyLeaseNames(parent, a.reverseNames(parent, pending))
}

// reverseNames looks up the IPs of unnamed clients. At most rdnsMaxPerPoll uncached
// lookups run per poll, four at a time, within rdnsPollBudget.
func (a *app) reverseNames(parent context.Context, pending map[string]string) map[string]string {
	if len(pending) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, rdnsPollBudget)
	defer cancel()
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		out   = map[string]string{}
		slots = make(chan struct{}, 4)
		n     = 0
	)
	for mac, ip := range pending {
		if n++; n > rdnsMaxPerPoll {
			break
		}
		slots <- struct{}{}
		wg.Add(1)
		go func(mac, ip string) {
			defer func() { <-slots; wg.Done() }()
			if name := a.rdns.name(ctx, ip); name != "" {
				mu.Lock()
				out[mac] = name
				mu.Unlock()
			}
		}(mac, ip)
	}
	wg.Wait()
	return out
}

// applyLeaseNames names clients that are already tracked from one device's leases. It
// never creates a client: a lease alone (a wired PC, say) is not a Wi-Fi client.
func (a *app) applyLeaseNames(ctx context.Context, leases map[string]string) {
	if len(leases) == 0 {
		return
	}
	key, err := encryptionKey()
	if err != nil {
		return
	}
	for mac, name := range leases {
		if _, err := a.db.Exec(ctx, `UPDATE wifi_clients SET dhcp_name=$2 WHERE client_key=$1 AND dhcp_name <> $2`,
			clientKey(key, mac), name); err != nil {
			log.Printf("client tracking could not store DHCP names")
			return
		}
	}
}

func (a *app) applyClientPoll(ctx context.Context, deviceID string, clients []polledClient) error {
	key, err := encryptionKey()
	if err != nil {
		return err
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// moved: a client connected, left or roamed. Signal alone is not a change pages wait for.
	moved := false
	// Sort by canonical MAC before acquiring FOR UPDATE locks so concurrent AP polls never deadlock.
	ordered := make([]polledClient, len(clients))
	copy(ordered, clients)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].MAC < ordered[j].MAC })
	listed := make([][]byte, 0, len(ordered))
	for _, c := range ordered {
		k := clientKey(key, c.MAC)
		listed = append(listed, k)
		sealed, err := sealSecret(key, []byte(c.MAC), clientAAD(k))
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO wifi_clients(client_key,mac_ciphertext,mac_hint,dhcp_name) VALUES($1,$2,$3,$4)
			ON CONFLICT (client_key) DO UPDATE SET last_seen=NOW(),
				dhcp_name=CASE WHEN $4 <> '' THEN $4 ELSE wifi_clients.dhcp_name END`, k, sealed, maskMAC(c.MAC), c.Name); err != nil {
			return err
		}
		var prev clientState
		var prevPtr *clientState
		var prevFreq int
		err = tx.QueryRow(ctx, `SELECT device_id::text, connected, COALESCE(freq_mhz,0) FROM wifi_client_state WHERE client_key=$1 FOR UPDATE`, k).
			Scan(&prev.DeviceID, &prev.Connected, &prevFreq)
		switch {
		case err == nil:
			prevPtr = &prev
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		kind := classifyAssociation(prevPtr, deviceID)
		if _, err = tx.Exec(ctx, `INSERT INTO wifi_client_state(client_key,device_id,interface,signal_dbm,connected,ssid,freq_mhz,assoc_started_at)
			VALUES($1,$2,$3,$4,TRUE,NULLIF($6,''),NULLIF($7,0),NOW() - make_interval(secs => $8))
			ON CONFLICT (client_key) DO UPDATE SET device_id=$2, interface=$3, signal_dbm=$4, connected=TRUE, last_seen=NOW(),
				ssid=NULLIF($6,''), freq_mhz=NULLIF($7,0), assoc_started_at=NOW() - make_interval(secs => $8), connected_since=CASE WHEN $5 = '' THEN wifi_client_state.connected_since ELSE NOW() END`,
			k, deviceID, c.Interface, c.Signal, kind, c.SSID, c.Freq, c.ConnectedSecs); err != nil {
			return err
		}
		// A channel change is shown next to the client, so open pages must re-read too.
		if prevPtr != nil && prevFreq != c.Freq {
			moved = true
		}
		if kind != "" {
			moved = true
			var from *string
			if prevPtr != nil && kind == "roam" {
				from = &prev.DeviceID
			}
			if _, err = tx.Exec(ctx, `INSERT INTO wifi_client_events(client_key,kind,from_device_id,to_device_id,signal_dbm,ssid)
				VALUES($1,$2,$3,$4,$5,NULLIF($6,''))`, k, kind, from, deviceID, c.Signal, c.SSID); err != nil {
				return err
			}
		}
	}
	// Clients last seen on this AP and not listed now have left it.
	rows, err := tx.Query(ctx, `UPDATE wifi_client_state SET connected=FALSE
		WHERE device_id=$1 AND connected AND NOT (client_key = ANY($2::bytea[])) RETURNING client_key, signal_dbm, ssid`, deviceID, listed)
	if err != nil {
		return err
	}
	type gone struct {
		key  []byte
		sig  *int
		ssid *string
	}
	var left []gone
	for rows.Next() {
		var g gone
		if err := rows.Scan(&g.key, &g.sig, &g.ssid); err != nil {
			rows.Close()
			return err
		}
		left = append(left, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, g := range left {
		if _, err = tx.Exec(ctx, `INSERT INTO wifi_client_events(client_key,kind,from_device_id,signal_dbm,ssid)
			VALUES($1,'disconnect',$2,$3,$4)`, g.key, deviceID, g.sig, g.ssid); err != nil {
			return err
		}
	}
	// Connect, disconnect and roam move the state version, so open pages re-read the client
	// list; an unchanged poll does not (store review R3).
	if moved || len(left) > 0 {
		if err := bumpStateVersion(ctx, tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if moved || len(left) > 0 {
		a.invalidateNetworkState()
	}
	return nil
}

// pruneWifiClients enforces the 24 hour rule for the map and the configurable roam history.
// Labelled clients keep their name but lose their location.
func (a *app) pruneWifiClients(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	_, _ = a.db.Exec(ctx, `DELETE FROM wifi_client_state WHERE last_seen < NOW() - INTERVAL '24 hours'`)
	_, _ = a.db.Exec(ctx, `DELETE FROM wifi_client_signals WHERE observed_at < NOW() - INTERVAL '24 hours'`)
	_, _ = a.db.Exec(ctx, `DELETE FROM wifi_client_events WHERE at < NOW() - (SELECT roam_history_days FROM monitoring_settings WHERE id=TRUE) * INTERVAL '1 day'`)
	_, _ = a.db.Exec(ctx, `DELETE FROM wifi_signal_hourly WHERE hour < NOW() - INTERVAL '30 days'`)
	_, _ = a.db.Exec(ctx, pruneRoomStaysSQL())
	_, _ = a.db.Exec(ctx, `DELETE FROM wifi_clients c WHERE c.label='' AND c.last_seen < NOW() - INTERVAL '30 days'
		AND NOT EXISTS (SELECT 1 FROM wifi_client_state s WHERE s.client_key=c.client_key)`)
}

type wifiClientView struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Name    string `json:"name"` // hostname the router's DHCP server knows, if any
	MACHint string `json:"mac_hint"`
	// Type is a guess from the name (phone, tablet, laptop, tv, smart-home, other), never stored.
	Type string `json:"type"`
	// Vendor is the maker from the MAC prefix when the bundled IEEE OUI database knows it.
	Vendor string `json:"vendor,omitempty"`
	// MAC is the full address. Administrators only: it is never stored in the shared snapshot and
	// is filled per request by withClientMACs.
	MAC            string     `json:"mac,omitempty"`
	Hidden         bool       `json:"hidden"`
	DeviceID       string     `json:"device_id"`
	Interface      string     `json:"interface"`
	SignalDBM      *int       `json:"signal_dbm"`
	Connected      bool       `json:"connected"`
	ConnectedSince *time.Time `json:"connected_since,omitempty"`
	LastSeen       time.Time  `json:"last_seen"`
	// EstimatedDeviceID is the AP whose room the client is placed in: the strongest AP across
	// all access points when usteer data exists, else DeviceID. Signals names devices only.
	EstimatedDeviceID   string           `json:"estimated_device_id"`
	PlacementConfidence string           `json:"placement_confidence"`
	Signals             []wifiSignalView `json:"signals"`
	// InterfaceLabel is "SSID · band" for the client's wireless interface when the AP reported
	// it on its last poll (for example "HomeWiFi · 5 GHz"); empty after a restart until then.
	InterfaceLabel string `json:"interface_label,omitempty"`
	// Band and Channel are what the client is on now, empty once the client is not connected or
	// its last reading is too old: an old channel is left out rather than shown.
	Band    string `json:"band,omitempty"`
	Channel int    `json:"channel,omitempty"`
	// RoomID and RoomSource say which room a Home Assistant area mapping, a calibrated match or a
	// pin forces ("home_assistant", "calibrated" or "pin"). Empty: the room of the estimated AP.
	RoomID       string `json:"room_id"`
	RoomSource   string `json:"room_source"`
	PinnedRoomID string `json:"pinned_room_id"`
}

// wifiPollStatus reports each AP's latest poll outcome (in memory; empty until the first poll),
// plus every access point that is never polled because it has no SSH key. Without that entry a
// device that moved to such an AP just turns red, "last on" the AP it left.
func (a *app) wifiPollStatus(w http.ResponseWriter, r *http.Request) {
	out := a.clientPolls.statuses()
	ids, err := queryDeviceIDs(r.Context(), a.db, `SELECT d.id::text FROM devices d
		WHERE d.role='access_point' AND NOT EXISTS (SELECT 1 FROM device_credentials dc WHERE dc.device_id=d.id)
		ORDER BY d.created_at LIMIT 50`)
	if err != nil {
		log.Printf("client tracking could not list access points without a key")
	}
	for _, id := range ids {
		out = append(out, pollStatus{DeviceID: id, Error: noKeyPollError})
	}
	writeJSON(w, http.StatusOK, out)
}

// loadWifiClients returns clients seen in the last 24 hours. A client counts as connected only
// if its AP was polled recently enough to trust the record. The clients endpoint and the unified
// network snapshot both call this, so the two can never disagree.
func (a *app) loadWifiClients(ctx context.Context) ([]wifiClientView, error) {
	rows, err := a.db.Query(ctx, `SELECT encode(c.client_key,'hex'), c.label, c.dhcp_name, c.mac_hint, c.hidden,
			s.device_id::text, s.interface, s.signal_dbm,
			s.connected AND s.last_seen > NOW() - (2 * m.client_poll_interval_seconds * INTERVAL '1 second'),
			s.connected_since, s.last_seen,
			COALESCE(s.est_device_id, s.device_id)::text, COALESCE(s.est_confidence, 'associated-only'),
			COALESCE(s.est_room_id,''), COALESCE(c.pinned_room_id,''), COALESCE(ha.room_id,''), c.mac_ciphertext, COALESCE(s.freq_mhz,0)
		FROM wifi_client_state s
		JOIN wifi_clients c ON c.client_key=s.client_key
		CROSS JOIN monitoring_settings m
		LEFT JOIN LATERAL (
			SELECT ar.room_id FROM ha_anchors n JOIN ha_areas ar USING (area_id)
			JOIN ha_api_settings st ON st.id=TRUE AND st.enabled
			WHERE n.mac_key=s.client_key AND NOT n.excluded AND ar.room_id IS NOT NULL
		) ha ON TRUE
		WHERE s.last_seen > NOW() - ($1 * INTERVAL '1 second')
		ORDER BY s.last_seen DESC LIMIT 500`, int(clientVisibleFor.Seconds()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	key, _ := encryptionKey()
	out := []wifiClientView{}
	for rows.Next() {
		var v wifiClientView
		var haRoom string
		var macCiphertext []byte
		var freq int
		if err := rows.Scan(&v.ID, &v.Label, &v.Name, &v.MACHint, &v.Hidden, &v.DeviceID, &v.Interface, &v.SignalDBM,
			&v.Connected, &v.ConnectedSince, &v.LastSeen, &v.EstimatedDeviceID, &v.PlacementConfidence, &v.RoomID, &v.PinnedRoomID, &haRoom, &macCiphertext, &freq); err != nil {
			return nil, err
		}
		v.InterfaceLabel = a.wifiLabels.get(v.DeviceID, v.Interface)
		if v.Connected {
			v.Band, v.Channel = wifiBandChannel(freq)
		}
		name := v.Label
		if name == "" {
			name = v.Name
		}
		v.Type, v.Vendor = classifyClientType(name), vendorForClientRow(key, v.ID, name, v.MACHint, macCiphertext)
		// A Home Assistant area mapped to a room and the administrator's "Usually in" pin are both
		// manual choices and win over an automatic match. The pin also applies while connected,
		// so the dot, the room counts and the stays agree.
		switch {
		case haRoom != "":
			v.RoomID, v.RoomSource = haRoom, "home_assistant"
		case v.PinnedRoomID != "":
			v.RoomID, v.RoomSource = v.PinnedRoomID, "pin"
		case v.Connected && v.RoomID != "":
			v.RoomSource = "calibrated"
		default:
			v.RoomID = ""
		}
		out = append(out, v)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	rows.Close()
	signals, err := a.loadClientSignals(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Signals = signals[out[i].ID]; out[i].Signals == nil {
			out[i].Signals = []wifiSignalView{}
		}
	}
	return out, nil
}

// clientMACsByID maps each requested client ID (hex client key) to its full MAC by opening the
// sealed column. When ids are given, only those rows are queried and decrypted (PK index scan).
// Callers must check canDo(role, "see_client_macs") first. Entries that cannot be opened are left
// out, so the caller falls back to the masked hint.
func (a *app) clientMACsByID(ctx context.Context, ids ...string) map[string]string {
	macs := map[string]string{}
	key, err := encryptionKey()
	if err != nil {
		return macs
	}
	var rows pgx.Rows
	if len(ids) > 0 {
		keys := make([][]byte, 0, len(ids))
		seen := make(map[string]bool, len(ids))
		for _, id := range ids {
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			if b, decErr := hex.DecodeString(id); decErr == nil && len(b) > 0 {
				keys = append(keys, b)
			}
		}
		if len(keys) == 0 {
			return macs
		}
		rows, err = a.db.Query(ctx, `SELECT encode(client_key,'hex'), client_key, mac_ciphertext FROM wifi_clients WHERE client_key = ANY($1)`, keys)
	} else {
		rows, err = a.db.Query(ctx, `SELECT encode(client_key,'hex'), client_key, mac_ciphertext FROM wifi_clients`)
	}
	if err != nil {
		return macs
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var k, ct []byte
		if rows.Scan(&id, &k, &ct) != nil {
			continue
		}
		if m, err := openSecret(key, ct, clientAAD(k)); err == nil {
			macs[id] = string(m)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("wifi clients MAC query: %v", err)
	}
	return macs
}

// withClientMACs returns a copy of clients with the full MAC filled in for roles that may see
// it. The input (possibly the shared cached snapshot) is never modified.
func (a *app) withClientMACs(ctx context.Context, role string, clients []wifiClientView) []wifiClientView {
	if !canDo(role, "see_client_macs") || len(clients) == 0 {
		return clients
	}
	ids := make([]string, 0, len(clients))
	for _, c := range clients {
		ids = append(ids, c.ID)
	}
	macs := a.clientMACsByID(ctx, ids...)
	out := make([]wifiClientView, len(clients))
	copy(out, clients)
	for i := range out {
		out[i].MAC = macs[out[i].ID]
	}
	return out
}

// withUsageMACs is withClientMACs for the interface tiles of a usage view. The Interfaces and
// Clients slices are copied, so the shared snapshot stays free of full MACs.
func (a *app) withUsageMACs(ctx context.Context, role string, v usageView) usageView {
	if !canDo(role, "see_client_macs") || len(v.Interfaces) == 0 {
		return v
	}
	var ids []string
	for _, iface := range v.Interfaces {
		for _, c := range iface.Clients {
			if c.ID != "" {
				ids = append(ids, c.ID)
			}
		}
	}
	if len(ids) == 0 {
		return v
	}
	macs := a.clientMACsByID(ctx, ids...)
	ifs := make([]usageInterface, len(v.Interfaces))
	copy(ifs, v.Interfaces)
	for i := range ifs {
		cl := make([]portClientView, len(ifs[i].Clients))
		copy(cl, ifs[i].Clients)
		for j := range cl {
			if cl[j].MAC = cl[j].rawMAC; cl[j].MAC == "" {
				cl[j].MAC = macs[cl[j].ID]
			}
		}
		ifs[i].Clients = cl
	}
	v.Interfaces = ifs
	return v
}

func (a *app) listWifiClients(w http.ResponseWriter, r *http.Request) {
	out, err := a.loadWifiClients(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load Wi-Fi clients")
		return
	}
	if user, ok := r.Context().Value(userContextKey).(authUser); ok {
		out = a.withClientMACs(r.Context(), user.Role, out)
	}
	writeJSON(w, http.StatusOK, out)
}

var clientIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (a *app) updateWifiClient(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "update_wifi_client") {
		return
	}
	id := r.PathValue("id")
	if !clientIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid client ID")
		return
	}
	var in struct {
		Label        *string `json:"label"`
		Hidden       *bool   `json:"hidden"`
		PinnedRoomID *string `json:"pinned_room_id"`
	}
	if err := decodeJSONBody(w, r, clientBodyLimit, &in); err != nil || (in.Label == nil && in.Hidden == nil && in.PinnedRoomID == nil) ||
		(in.PinnedRoomID != nil && *in.PinnedRoomID != "" && !roomIDPattern.MatchString(*in.PinnedRoomID)) {
		writeError(w, http.StatusBadRequest, "request must set label, hidden or pinned_room_id")
		return
	}
	if in.Label != nil {
		trimmed := strings.TrimSpace(*in.Label)
		if len(trimmed) > clientLabelLimit {
			writeError(w, http.StatusBadRequest, "label must be at most 60 characters")
			return
		}
		in.Label = &trimmed
	}
	actor := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update Wi-Fi client")
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), `UPDATE wifi_clients SET label=COALESCE($2,label), hidden=COALESCE($3,hidden)
		WHERE client_key=decode($1,'hex')`, id, in.Label, in.Hidden)
	if err == nil && tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "client not found")
		return
	}
	if err == nil && in.PinnedRoomID != nil {
		if err = a.pinRoom(r.Context(), tx, id, *in.PinnedRoomID); errors.Is(err, errRoomUnknown) {
			writeError(w, http.StatusBadRequest, "room not found on the floor plan")
			return
		}
	}
	if err == nil {
		err = setUserFact(r.Context(), tx, ufClient, id, actor.ID, false)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		// The audit record names the client by its hashed ID prefix, never by MAC or label.
		err = insertAuditEvent(r.Context(), tx, actor.ID, "wifi_client.update", "wifi_client", id[:12],
			map[string]any{"label_changed": in.Label != nil, "hidden": in.Hidden, "room_pinned": in.PinnedRoomID != nil})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update Wi-Fi client")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// clearWifiClients deletes every tracked client, its location and its history.
func (a *app) clearWifiClients(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "clear_wifi_clients") {
		return
	}
	actor := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear Wi-Fi client data")
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), `DELETE FROM wifi_clients`)
	if err == nil {
		_, err = tx.Exec(r.Context(), `DELETE FROM wifi_steer_log`)
	}
	if err == nil {
		err = setUserFact(r.Context(), tx, ufClient, "all", actor.ID, true)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, actor.ID, "wifi_client.clear", "wifi_client", "",
			map[string]any{"clients": tag.RowsAffected()})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not clear Wi-Fi client data")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type wifiClientEvent struct {
	ID         int64     `json:"id"`
	ClientID   string    `json:"client_id"`
	Label      string    `json:"label"`
	MACHint    string    `json:"mac_hint"`
	Vendor     string    `json:"vendor,omitempty"`
	Kind       string    `json:"kind"`
	FromDevice *string   `json:"from_device_id"`
	ToDevice   *string   `json:"to_device_id"`
	SignalDBM  *int      `json:"signal_dbm"`
	At         time.Time `json:"at"`
}

// listWifiClientEvents is the association history, newest first, for roaming tests.
func (a *app) listWifiClientEvents(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 200 {
			writeError(w, http.StatusBadRequest, "limit must be between 1 and 200")
			return
		}
		limit = n
	}
	client := r.URL.Query().Get("client")
	if client != "" && !clientIDPattern.MatchString(client) {
		writeError(w, http.StatusBadRequest, "invalid client ID")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT e.id, encode(e.client_key,'hex'), COALESCE(NULLIF(c.label,''),c.dhcp_name), c.mac_hint, e.kind,
			e.from_device_id::text, e.to_device_id::text, e.signal_dbm, e.at, c.mac_ciphertext
		FROM wifi_client_events e JOIN wifi_clients c ON c.client_key=e.client_key
		WHERE ($1 = '' OR e.client_key = decode($1,'hex'))
		ORDER BY e.at DESC, e.id DESC LIMIT $2`, client, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load Wi-Fi client history")
		return
	}
	defer rows.Close()
	key, _ := encryptionKey()
	out := []wifiClientEvent{}
	for rows.Next() {
		var e wifiClientEvent
		var macCiphertext []byte
		if err := rows.Scan(&e.ID, &e.ClientID, &e.Label, &e.MACHint, &e.Kind, &e.FromDevice, &e.ToDevice, &e.SignalDBM, &e.At, &macCiphertext); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load Wi-Fi client history")
			return
		}
		e.Vendor = vendorForClientRow(key, e.ClientID, e.Label, e.MACHint, macCiphertext)
		out = append(out, e)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not load Wi-Fi client history")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// forget drops everything remembered about a deleted device.
func (t *pollTracker) forget(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.last, id)
	delete(t.status, id)
	delete(t.reads, id)
}

// forget drops a deleted device's lease table.
func (c *leaseCache) forget(deviceID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.names, deviceID)
	delete(c.at, deviceID)
}

// forget drops a deleted device's interface labels.
func (c *ifaceLabels) forget(deviceID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.byDevice, deviceID)
}

// parseIfaceFreqs maps each interface hostapd listed to its frequency in MHz.
func parseIfaceFreqs(output string) map[string]int {
	out := map[string]int{}
	for _, section := range strings.Split("\n"+output, "\n@@ ")[1:] {
		name, body, _ := strings.Cut(section, "\n")
		name = strings.TrimSpace(name)
		var parsed struct {
			Freq int `json:"freq"`
		}
		if !hostapdObjectPattern.MatchString(name) || len(out) >= clientMaxInterfaces || json.Unmarshal([]byte(body), &parsed) != nil {
			continue
		}
		out[strings.TrimPrefix(name, "hostapd.")] = parsed.Freq
	}
	return out
}

package main

// L22 read-only Status: logs, processes, routes, counters and connection counts
// (docs/settings-full.md section 7). Everything here is a read: no write operation, no process
// kill, no shell string from the browser. Routes, counters, the connection count and the process
// summary are stored as volatile records (no change rows, no state-version move); log text is
// NEVER stored and is served from one capped, scrubbed, user-started read.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	entityStatusRoute      = "route"
	entityStatusConnCount  = "connection count"
	entityStatusCounter    = "firewall counter"
	entityStatusProcessSum = "process summary"

	statusLogOutputLimit = 128 * 1024 // per read, both logs
	statusLogTailBytes   = 120000     // the device keeps only this tail (tail -c), under the limit
	statusLogLineCap     = 500
	statusProcessRows    = 10
	statusReadTimeout    = 25 * time.Second
)

// Fixed commands. No flags come from the browser; every word is a stock BusyBox applet or ip.
var (
	statusRoutesOperation = operation{
		Name: "status_routes", Label: "Read routes", Class: operationRead, Roles: rolesOperate,
		Timeout: statusReadTimeout, OutputLimit: 64 * 1024, Audit: auditBestEffort,
		command: `ip -4 route 2>/dev/null; echo @@6; ip -6 route 2>/dev/null`,
	}
	statusConnectionsOperation = operation{
		Name: "status_connections", Label: "Read connection count", Class: operationRead, Roles: rolesOperate,
		Timeout: statusReadTimeout, OutputLimit: 4 * 1024, Audit: auditBestEffort,
		// The @@NAT answer says whether this device translates addresses. An access point does not,
		// and the traffic it only bridges is never tracked, so its own count stays near zero.
		command: `cat /proc/sys/net/netfilter/nf_conntrack_count /proc/sys/net/netfilter/nf_conntrack_max 2>/dev/null; echo @@NAT; ` +
			`{ nft list ruleset; iptables -t nat -S; } 2>/dev/null | grep -qiE 'masquerade|[[:space:]]snat ' && echo 1 || echo 0`,
	}
	statusCountersOperation = operation{
		Name: "status_counters", Label: "Read firewall counters", Class: operationRead, Roles: rolesOperate,
		Timeout: statusReadTimeout, OutputLimit: 64 * 1024, Audit: auditBestEffort,
		// fw4 counts inside its rules, so `nft list counters` (named counters only) is empty on a
		// stock device. Keep each counting rule, with the chain it belongs to. `true` at the end:
		// a device without iptables must not turn the whole read into a failure.
		command: `nft list ruleset 2>/dev/null | awk '$1=="chain"||($1=="counter"&&$3=="{"){c=$2} /counter packets|^[ \t]*packets /{sub(/^[ \t]+/,""); print c": "$0}'; ` +
			`echo @@IPT; iptables -vnL 2>/dev/null; true`,
	}
	statusProcessesOperation = operation{
		Name: "status_processes", Label: "Read process summary", Class: operationRead, Roles: rolesOperate,
		Timeout: statusReadTimeout, OutputLimit: 64 * 1024, Audit: auditBestEffort,
		command: `ps 2>/dev/null`,
	}
	statusSystemLogOperation = operation{
		Name: "status_system_log", Label: "Read the system log", Class: operationRead, Roles: rolesOperate,
		Timeout: statusReadTimeout, OutputLimit: statusLogOutputLimit, Audit: auditBestEffort,
		// A busy device can hold more than the output limit. Keep the newest bytes on the
		// device so the read never fails with "output limit exceeded".
		command: `logread 2>/dev/null | tail -c 120000`,
	}
	statusKernelLogOperation = operation{
		Name: "status_kernel_log", Label: "Read the kernel log", Class: operationRead, Roles: rolesOperate,
		Timeout: statusReadTimeout, OutputLimit: statusLogOutputLimit, Audit: auditBestEffort,
		command: `dmesg 2>/dev/null | tail -c 120000`,
	}
)

// --- scrubbing ------------------------------------------------------------------------------

var (
	// keyword = value / keyword: value, with optional quotes on either side (JSON included)
	statusSecretPair = regexp.MustCompile(`(?i)\b(password|passwd|pass|pwd|psk|passphrase|secret|token|api[_-]?key|private[_-]?key|wpa[_-]?psk|psk[_-]?key|secret[_-]?key|auth[_-]?secret)\b(\s*[=:]\s*)("[^"]*"|'[^']*'|[^"',;\s]+)`)
	// keyword followed by a quoted value without a separator ("option password 'x'")
	statusSecretQuoted = regexp.MustCompile(`(?i)\b(password|passwd|psk|passphrase|secret|token|api[_-]?key|private[_-]?key|wpa[_-]?psk|auth[_-]?secret)\s+("[^"]*"|'[^']*')`)
	// command-line flags: --password hunter2, -psk=x
	statusSecretFlag = regexp.MustCompile(`(?i)(--?(?:password|passwd|pass|psk|token|secret|api[_-]?key)[=\s]\s*)(\S+)`)
	statusBearer     = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)
	// JSON key/value: {"password": "hunter two words"} (runs first so spaces in values are taken)
	statusSecretJSON = regexp.MustCompile(`(?i)("(?:password|passwd|pass|pwd|psk|passphrase|secret|token|api[_-]?key|private[_-]?key|wpa[_-]?psk)"\s*:\s*)("[^"]*")`)
)

// scrubStatusText masks the obvious secret shapes in log text. Best effort: it cannot know a
// bare value is a secret, so it only masks values that sit next to a secret keyword, a quoted
// value, a command-line flag, or bearer/basic credentials. It never logs what it removed.
func scrubStatusText(s string) string {
	s = statusSecretJSON.ReplaceAllString(s, `$1[redacted]`)
	s = statusSecretPair.ReplaceAllString(s, `$1$2[redacted]`)
	s = statusSecretQuoted.ReplaceAllString(s, `$1 [redacted]`)
	s = statusSecretFlag.ReplaceAllString(s, `$1[redacted]`)
	s = statusBearer.ReplaceAllString(s, `[redacted]`)
	return s
}

// --- parsers --------------------------------------------------------------------------------

type statusRoute struct {
	Family  string `json:"family"`
	Target  string `json:"target"`
	Gateway string `json:"gateway,omitempty"`
	Device  string `json:"device,omitempty"`
	Metric  int    `json:"metric,omitempty"`
	Line    string `json:"line"`
}

// parseStatusRoutes reads `ip route` and `ip -6 route` output split by the @@6 marker.
func parseStatusRoutes(out string) []statusRoute {
	parts := strings.SplitN(out, "@@6", 2)
	routes := []statusRoute{}
	for i, block := range parts {
		fam := "ipv4"
		if i == 1 {
			fam = "ipv6"
		}
		for _, line := range strings.Split(block, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "RTNETLINK") {
				continue
			}
			r := statusRoute{Family: fam, Line: line}
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			// `unreachable 10.0.0.0/8` and friends put the type before the prefix.
			switch fields[0] {
			case "unreachable", "blackhole", "prohibit", "throw":
				if len(fields) > 1 {
					r.Target = fields[1]
				}
			default:
				r.Target = fields[0]
			}
			for j := 1; j+1 < len(fields); j++ {
				switch fields[j] {
				case "via":
					r.Gateway = fields[j+1]
				case "dev":
					r.Device = fields[j+1]
				case "metric":
					if n, err := strconv.Atoi(fields[j+1]); err == nil {
						r.Metric = n
					}
				}
			}
			if r.Target != "" {
				routes = append(routes, r)
			}
		}
	}
	if len(routes) > 500 {
		routes = routes[:500]
	}
	return routes
}

type statusConnections struct {
	Used int `json:"used"`
	Max  int `json:"max"`
	// NAT is nil for a snapshot stored before this was read.
	NAT *bool `json:"nat,omitempty"`
}

// parseStatusConnections reads nf_conntrack_count then nf_conntrack_max, then the @@NAT answer.
// A device with no connection table gives neither number, which leaves Max at 0.
func parseStatusConnections(out string) statusConnections {
	var c statusConnections
	table, nat, found := strings.Cut(out, "@@NAT")
	if found {
		on := strings.TrimSpace(nat) == "1"
		c.NAT = &on
	}
	fields := strings.Fields(table)
	if len(fields) > 0 {
		c.Used, _ = strconv.Atoi(fields[0])
	}
	if len(fields) > 1 {
		c.Max, _ = strconv.Atoi(fields[1])
	}
	return c
}

type statusProcess struct {
	Total int      `json:"total"`
	Rows  []string `json:"rows"`
}

// parseStatusProcesses turns `ps` output into a count and the busiest rows by TIME. Rows
// without a numeric PID (the header) are dropped.
func parseStatusProcesses(out string) statusProcess {
	lines := []string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if _, err := strconv.Atoi(fields[0]); err != nil {
			continue
		}
		lines = append(lines, line)
	}
	p := statusProcess{Total: len(lines)}
	rows := append([]string{}, lines...)
	sort.SliceStable(rows, func(i, j int) bool {
		return psTime(rows[i]) > psTime(rows[j])
	})
	if len(rows) > statusProcessRows {
		rows = rows[:statusProcessRows]
	}
	p.Rows = rows
	return p
}

// psTime reads the TIME column (hh:mm:ss, mm:ss or BusyBox's d-hh:mm:ss) as seconds; 0 when
// absent. A leading "d-" is days.
func psTime(line string) int {
	for _, f := range strings.Fields(line) {
		days := 0
		if i := strings.Index(f, "-"); i > 0 && i < 5 {
			if n, err := strconv.Atoi(f[:i]); err == nil {
				days = n
				f = f[i+1:]
			}
		}
		parts := strings.Split(f, ":")
		if len(parts) < 2 || len(parts) > 3 {
			continue
		}
		ok := true
		total := 0
		for _, p := range parts {
			n, err := strconv.Atoi(p)
			if err != nil || n < 0 {
				ok = false
				break
			}
			total = total*60 + n
		}
		if ok {
			return days*86400 + total
		}
	}
	return 0
}

type statusLogLine struct {
	Text string `json:"text"`
}

// filterStatusLog applies the level and search filters the user asked for, in Go: the device
// command stays fixed. Level matches the syslog facility.level token ("daemon.err").
func filterStatusLog(text, search, level string, max int) ([]statusLogLine, bool) {
	search = strings.ToLower(strings.TrimSpace(search))
	level = strings.ToLower(strings.TrimSpace(level))
	out := []statusLogLine{}
	truncated := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if level != "" && !strings.Contains(strings.ToLower(line), "."+level) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(line), search) {
			continue
		}
		if len(line) > 500 {
			line = line[:500]
		}
		if len(out) >= max {
			truncated = true
			break
		}
		out = append(out, statusLogLine{Text: line})
	}
	return out, truncated
}

// tailStatusLog keeps the newest bytes a device returned. A cut that starts mid-line drops
// the partial first line, so the caller never shows half a timestamp.
func tailStatusLog(raw string) (string, bool) {
	// The device already cut to statusLogTailBytes, so a full-size answer means older lines were lost.
	if len(raw) < statusLogTailBytes {
		return raw, false
	}
	raw = raw[len(raw)-statusLogTailBytes:]
	if i := strings.IndexByte(raw, '\n'); i >= 0 {
		raw = raw[i+1:]
	}
	return raw, true
}

// --- store ----------------------------------------------------------------------------------

type statusSnapshot struct {
	ReadAt      time.Time         `json:"read_at"`
	Routes      []statusRoute     `json:"routes"`
	Connections statusConnections `json:"connections"`
	Counters    []string          `json:"counters"`
	Processes   statusProcess     `json:"processes"`
	Services    []statusService   `json:"services"`
	WireGuard   statusWireGuard   `json:"wireguard"`
}

// statusSections says which sub-reads returned ok, so a failed command never overwrites good
// stored data with zeros or an empty list.
type statusSections struct {
	Routes      bool
	Connections bool
	Counters    bool
	Processes   bool
	Services    bool
	WireGuard   bool
}

// statusRecords turns one read into volatile records. Route keys carry the position, so two
// `default` routes (multi-WAN, WireGuard) cannot collide on the primary key.
func statusRecords(s statusSnapshot, ok statusSections) []deviceRecord {
	var recs []deviceRecord
	if ok.Routes {
		for i, r := range s.Routes {
			recs = append(recs, deviceRecord{
				Category: "network", Entity: entityStatusRoute,
				Key:    r.Family + " " + r.Target + " " + r.Gateway + " " + strconv.Itoa(r.Metric) + " " + fmt.Sprintf("%04d", i),
				Fields: map[string]string{"family": r.Family, "target": r.Target, "gateway": r.Gateway, "device": r.Device, "metric": strconv.Itoa(r.Metric), "line": r.Line},
			})
		}
	}
	if ok.Connections {
		f := map[string]string{"used": strconv.Itoa(s.Connections.Used), "max": strconv.Itoa(s.Connections.Max)}
		if s.Connections.NAT != nil {
			f["nat"] = strconv.FormatBool(*s.Connections.NAT)
		}
		recs = append(recs, deviceRecord{Category: "network", Entity: entityStatusConnCount, Key: "conntrack", Fields: f})
	}
	if ok.Counters {
		for i, c := range s.Counters {
			if i >= 200 {
				break
			}
			recs = append(recs, deviceRecord{Category: "network", Entity: entityStatusCounter, Key: fmt.Sprintf("%04d", i), Fields: map[string]string{"text": c}})
		}
	}
	if ok.Processes {
		// ps rows carry full argv, which can hold a password or token; scrub before storing.
		busy := make([]string, 0, len(s.Processes.Rows))
		for _, row := range s.Processes.Rows {
			busy = append(busy, scrubStatusText(row))
		}
		recs = append(recs, deviceRecord{
			Category: "device", Entity: entityStatusProcessSum, Key: "summary",
			Fields: map[string]string{"total": strconv.Itoa(s.Processes.Total), "busy": strings.Join(busy, "\n")},
		})
	}
	if ok.Services {
		recs = append(recs, serviceRecords(s.Services)...)
	}
	if ok.WireGuard {
		recs = append(recs, wireGuardRecords(s.WireGuard)...)
	}
	return recs
}

func (a *app) ingestStatusSnapshot(ctx context.Context, source, deviceID string, s statusSnapshot, ok statusSections) error {
	recs := statusRecords(s, ok)
	return a.ingestRecords(ctx, source, deviceID, recordWrite{
		Records: recs,
		Replace: func(c, e string) bool {
			switch {
			case c == "network" && e == entityStatusRoute:
				return ok.Routes
			case c == "network" && e == entityStatusConnCount:
				return ok.Connections
			case c == "network" && e == entityStatusCounter:
				return ok.Counters
			case c == "device" && e == entityStatusProcessSum:
				return ok.Processes
			case c == "device" && e == entityStatusService:
				return ok.Services
			case c == "network" && (e == entityWGTool || e == entityWGTunnel || e == entityWGPeerStatus):
				return ok.WireGuard
			}
			return false
		},
	})
}

// loadStatusSnapshot reads the last stored snapshot without touching the device.
func (a *app) loadStatusSnapshot(ctx context.Context, deviceID string) (statusSnapshot, error) {
	var snap statusSnapshot
	snap.Routes = []statusRoute{}
	snap.Counters = []string{}
	snap.Services = []statusService{}
	snap.WireGuard = emptyWireGuard()
	rows, err := a.db.Query(ctx, `SELECT entity,key,fields,last_seen FROM device_records
		WHERE device_id=$1 AND (category='network' AND entity IN ($2,$3,$4,$7,$8,$9) OR category='device' AND entity IN ($5,$6))
		ORDER BY entity,key`, deviceID, entityStatusRoute, entityStatusConnCount, entityStatusCounter, entityStatusProcessSum, entityStatusService,
		entityWGTool, entityWGTunnel, entityWGPeerStatus)
	if err != nil {
		return snap, err
	}
	defer rows.Close()
	for rows.Next() {
		var entity, key string
		var f map[string]string
		var seen time.Time
		if err := rows.Scan(&entity, &key, &f, &seen); err != nil {
			return snap, err
		}
		if seen.After(snap.ReadAt) {
			snap.ReadAt = seen
		}
		switch entity {
		case entityStatusRoute:
			metric, _ := strconv.Atoi(f["metric"])
			snap.Routes = append(snap.Routes, statusRoute{Family: f["family"], Target: f["target"], Gateway: f["gateway"], Device: f["device"], Metric: metric, Line: f["line"]})
		case entityStatusConnCount:
			snap.Connections.Used, _ = strconv.Atoi(f["used"])
			snap.Connections.Max, _ = strconv.Atoi(f["max"])
			if on, err := strconv.ParseBool(f["nat"]); err == nil {
				snap.Connections.NAT = &on
			}
		case entityStatusCounter:
			snap.Counters = append(snap.Counters, f["text"])
		case entityStatusService:
			snap.Services = append(snap.Services, statusService{Name: key, Enabled: f["enabled"] == "true", Running: f["running"] == "true", Active: f["active"] == "true" || f["running"] == "true", StopOnly: f["stop_only"] == "true", Locked: serviceLocked[key]})
		case entityWGTool, entityWGTunnel, entityWGPeerStatus:
			snap.WireGuard.addRecord(entity, key, f)
		case entityStatusProcessSum:
			snap.Processes.Total, _ = strconv.Atoi(f["total"])
			if f["busy"] != "" {
				snap.Processes.Rows = strings.Split(f["busy"], "\n")
			}
		}
	}
	return snap, rows.Err()
}

// --- handlers -------------------------------------------------------------------------------

// readDeviceStatus is the user-started read behind the Status tab: one session, fixed commands,
// results stored as volatile records and returned.
func (a *app) readDeviceStatus(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "read_device_status") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	session, err := openDeviceSession(r.Context(), target, statusReadTimeout)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	var snap statusSnapshot
	snap.Routes = []statusRoute{}
	snap.Counters = []string{}
	snap.Processes.Rows = []string{}
	snap.Services = []statusService{}
	snap.WireGuard = emptyWireGuard()
	var got statusSections
	res := session.run(statusRoutesOperation)
	if res.Status == "ok" {
		snap.Routes = parseStatusRoutes(res.Output)
		got.Routes = true
	}
	res = session.run(statusConnectionsOperation)
	if res.Status == "ok" {
		snap.Connections = parseStatusConnections(res.Output)
		got.Connections = true
	}
	res = session.run(statusCountersOperation)
	if res.Status == "ok" {
		snap.Counters = parseStatusCounters(res.Output)
		got.Counters = true
	}
	res = session.run(statusProcessesOperation)
	if res.Status == "ok" {
		snap.Processes = parseStatusProcesses(res.Output)
		got.Processes = true
	}
	res = session.run(statusServicesOperation)
	if res.Status == "ok" {
		// no rc.common script at all is not a read: keep what was stored
		if list := parseStatusServices(res.Output); len(list) > 0 {
			snap.Services = list
			got.Services = true
		}
	}
	res = session.run(statusWireGuardOperation)
	if res.Status == "ok" {
		snap.WireGuard = parseStatusWireGuard(res.Output)
		got.WireGuard = true
	}
	if !got.Routes && !got.Connections && !got.Counters && !got.Processes && !got.Services && !got.WireGuard {
		writeError(w, http.StatusBadGateway, "could not read the device status")
		return
	}
	for i, row := range snap.Processes.Rows {
		snap.Processes.Rows[i] = scrubStatusText(row)
	}
	snap.ReadAt = time.Now().UTC()
	if err := a.ingestStatusSnapshot(r.Context(), ingestSourceManual, deviceID, snap, got); err != nil {
		writeError(w, http.StatusInternalServerError, "read the device, but could not save the summary")
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

// parseStatusCounters prefers nft's named counters and falls back to iptables when nft printed
// nothing: on fw4 `nft list counters` exits 0 with an empty list.
func parseStatusCounters(out string) []string {
	parts := strings.SplitN(out, "@@IPT", 2)
	block := parts[0]
	if strings.TrimSpace(block) == "" && len(parts) == 2 {
		block = parts[1]
	}
	var lines []string
	for _, line := range strings.Split(block, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
		if len(lines) >= 200 {
			break
		}
	}
	if lines == nil {
		lines = []string{}
	}
	return lines
}

// getDeviceStatus serves the stored snapshot. No SSH.
func (a *app) getDeviceStatus(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_device_status") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	snap, err := a.loadStatusSnapshot(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the saved summary")
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

type statusLogRequest struct {
	Kind   string `json:"kind"`
	Search string `json:"search"`
	Level  string `json:"level"`
	Lines  int    `json:"lines"`
}

var statusLogLevels = map[string]bool{"": true, "emerg": true, "alert": true, "crit": true, "err": true, "warning": true, "notice": true, "info": true, "debug": true}

// readDeviceLogs is a user-started read: the text is scrubbed and capped, and never stored.
func (a *app) readDeviceLogs(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "read_device_logs") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	open, err := a.logsOpenToOperators(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the log setting")
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	if !logsAllowed(user.Role, open) {
		writeError(w, http.StatusForbidden, "only an administrator can read the device logs")
		return
	}
	var in statusLogRequest
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid log request")
		return
	}
	if in.Kind != "system" && in.Kind != "kernel" {
		writeError(w, http.StatusBadRequest, "choose the system log or the kernel log")
		return
	}
	if !statusLogLevels[strings.ToLower(in.Level)] {
		writeError(w, http.StatusBadRequest, "unknown log level")
		return
	}
	if strings.ContainsAny(in.Search, "\x00\r\n\t") || len(in.Search) > 120 {
		writeError(w, http.StatusBadRequest, "the search text is too long or has control characters")
		return
	}
	lines := in.Lines
	if lines <= 0 {
		lines = 200
	}
	if lines > statusLogLineCap {
		writeError(w, http.StatusBadRequest, "ask for at most 500 lines")
		return
	}
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	session, err := openDeviceSession(r.Context(), target, statusReadTimeout)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	var res operationResult
	if in.Kind == "kernel" {
		res = session.run(statusKernelLogOperation)
	} else {
		res = session.run(statusSystemLogOperation)
	}
	if res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "could not read the log")
		return
	}
	raw, cut := tailStatusLog(res.Output)
	out, truncated := filterStatusLog(scrubStatusText(raw), in.Search, in.Level, lines)
	truncated = truncated || cut
	writeJSON(w, http.StatusOK, map[string]any{
		"kind": in.Kind, "lines": out, "truncated": truncated, "read_at": time.Now().UTC(),
	})
}

// logsAllowed is the P4 rule: Admin always; Operator only when an administrator opened it.
func logsAllowed(role string, open bool) bool {
	return role == roleAdmin || (role == roleOperator && open)
}

func (a *app) logsOpenToOperators(ctx context.Context) (bool, error) {
	var open bool
	err := a.db.QueryRow(ctx, `SELECT logs_for_operators FROM status_settings WHERE id=TRUE`).Scan(&open)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return open, err
}

func (a *app) getStatusSettings(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_status_settings") {
		return
	}
	open, err := a.logsOpenToOperators(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the status setting")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"logs_for_operators": open})
}

func (a *app) updateStatusSettings(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "update_status_settings") {
		return
	}
	var in struct {
		LogsForOperators *bool `json:"logs_for_operators"`
	}
	if err := decodeJSONBody(w, r, 2*1024, &in); err != nil || in.LogsForOperators == nil {
		writeError(w, http.StatusBadRequest, "invalid status setting")
		return
	}
	user, _ := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the status setting")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `UPDATE status_settings SET logs_for_operators=$1,updated_at=NOW() WHERE id=TRUE`, *in.LogsForOperators); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the status setting")
		return
	}
	if err := insertAuditEvent(r.Context(), tx, user.ID, "status.settings.update", "status", "settings",
		map[string]any{"logs_for_operators": *in.LogsForOperators}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the status setting")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the status setting")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"logs_for_operators": *in.LogsForOperators})
}

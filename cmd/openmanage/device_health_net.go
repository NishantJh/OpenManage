package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Network checks beside the health check (docs/features/devices.md). Four fixed, read-only
// operations; no command text or target comes from the browser or the device. Reach: the
// gateway, 1.1.1.1 and 9.9.9.9 (ping), 2606:4700:4700::1111 (ping6, only when the device has an
// IPv6 default route), the device's own resolver, its first two upstream resolvers and 1.1.1.1
// (DNS lookups for openwrt.org, a .invalid name and, when DNSSEC is on, two test names).
// DHCP and Wi-Fi checks live in their own features and are not repeated here.

const (
	netStateTimeout = 10 * time.Second
	netPingTimeout  = 25 * time.Second
	netDNSTimeout   = 30 * time.Second
	netCheckTimeout = 45 * time.Second
	netOutputLimit  = 64 * 1024
	netSkewWarnS    = 120
	netFlapWarn     = 4
	netHistoryDays  = 7
	netMaxHistory   = 10
	entityNetHealth = "network health"
)

func netOperation(name, label string, timeout time.Duration, command string) operation {
	op := readOperation(name, label, command)
	op.Timeout, op.OutputLimit = timeout, netOutputLimit
	return op
}

// Reads only local state: interfaces, default gateway, uptime, clock, NTP and resolver settings.
var netStateOperation = netOperation("health_net_state", "Network state", netStateTimeout,
	netGatewayShell+`echo "@@dump"; ubus call network.interface dump 2>/dev/null; `+
		`echo "@@gw"; echo "$gw"; `+
		`echo "@@uptime"; cut -d. -f1 /proc/uptime; `+
		`echo "@@date"; date +%s; `+
		`echo "@@ntp"; echo "enabled=$(uci -q get system.ntp.enabled)"; `+
		`[ -x /etc/init.d/sysntpd ] && { /etc/init.d/sysntpd running && echo running=1 || echo running=0; }; `+
		`echo "@@dns"; echo "dnsmasq=$(uci -q get dhcp.@dnsmasq[0])"; echo "noresolv=$(uci -q get dhcp.@dnsmasq[0].noresolv)"; `+
		`echo "servers=$(uci -q get dhcp.@dnsmasq[0].server)"; echo "dnssec=$(uci -q get dhcp.@dnsmasq[0].dnssec)"; `+
		`awk '/^nameserver/{print "isp " $2}' /tmp/resolv.conf.d/resolv.conf.auto 2>/dev/null | head -n 4; true`)

var netPingOperation = netOperation("health_net_ping", "Reach the gateway and internet", netPingTimeout,
	netGatewayShell+
		`echo "@@gw"; [ -n "$gw" ] && ping -c 4 -W 2 "$gw" 2>&1 | tail -n 2; `+
		`echo "@@a"; ping -c 3 -W 2 1.1.1.1 2>&1 | tail -n 2; `+
		`echo "@@b"; ping -c 3 -W 2 9.9.9.9 2>&1 | tail -n 2; `+
		`echo "@@v6"; [ -n "$(route -A inet6 -n 2>/dev/null | awk '$1=="::/0"{print 1; exit}')" ] && ping6 -c 3 -W 2 2606:4700:4700::1111 2>&1 | tail -n 2; true`)

// q prints one lookup between @@q and @@t lines; the times are /proc/uptime centiseconds.
var netDNSOperation = netOperation("health_net_dns", "Look up names", netDNSTimeout,
	`now(){ read u _ </proc/uptime; echo "${u%.*}${u#*.}"; }; `+
		`q(){ echo "@@q $1 $2"; s=$(now); nslookup "$2" "$1" 2>&1 | head -n 8; echo "@@t $s $(now)"; }; `+
		`d=$(uci -q get dhcp.@dnsmasq[0]); `+
		`[ -n "$d" ] && { q 127.0.0.1 openwrt.org; q 127.0.0.1 om-check.invalid; `+
		`[ "$(uci -q get dhcp.@dnsmasq[0].dnssec)" = 1 ] && { q 127.0.0.1 sigfail.verteiltesysteme.net; q 127.0.0.1 sigok.verteiltesysteme.net; }; }; `+
		`for s in $(awk '/^nameserver/{print $2}' /tmp/resolv.conf.d/resolv.conf.auto 2>/dev/null | head -n 2); do q "$s" openwrt.org; done; `+
		`q 1.1.1.1 om-check.invalid; true`)

var netOperations = []operation{netStateOperation, netPingOperation, netDNSOperation}

type netFinding struct {
	ID       string `json:"id"`
	Severity string `json:"severity"` // ok, info, warn, bad
	Title    string `json:"title"`
	Fix      string `json:"fix,omitempty"` // Simple mode text; Expert shows the numbers
}

type netDNSProbe struct {
	Server string `json:"server"`
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Ms     int    `json:"ms"`
}

type netPing struct {
	Sent    bool     `json:"sent"`
	LossPct int      `json:"loss_pct"`
	AvgMs   *float64 `json:"avg_ms,omitempty"`
}

type healthNet struct {
	CheckedAt  time.Time     `json:"checked_at"`
	Findings   []netFinding  `json:"findings"`
	WANIface   string        `json:"wan_iface,omitempty"`
	WANProto   string        `json:"wan_proto,omitempty"`
	WANUp      bool          `json:"wan_up"`
	WANUptimeS int64         `json:"wan_uptime_s,omitempty"`
	WANAddr    string        `json:"wan_addr,omitempty"`
	WANPrivate bool          `json:"wan_private,omitempty"`
	WANv6      bool          `json:"wan_ipv6,omitempty"`
	WANError   string        `json:"wan_error,omitempty"`
	IPChanges  int           `json:"ip_changes_7d"`
	Gateway    string        `json:"gateway,omitempty"`
	GatewayPng netPing       `json:"gateway_ping"`
	Internet   netPing       `json:"internet_ping"`
	IPv6       netPing       `json:"ipv6_ping"`
	DNS        []netDNSProbe `json:"dns,omitempty"`
	DNSSEC     string        `json:"dnssec"` // off, ok, broken, unknown
	NTPSkewS   *int64        `json:"ntp_skew_s,omitempty"`
	NTPRunning *bool         `json:"ntp_running,omitempty"`
	UptimeS    int64         `json:"uptime_s,omitempty"`
	Reboots24h int           `json:"reboots_24h"`
	Reboots7d  int           `json:"reboots_7d"`
}

// ---- parsing ----

// netSections splits tagged output ("@@name" lines) into sections. Unknown text is kept under its
// section and ignored by the readers.
func netSections(out string) map[string][]string {
	sec := map[string][]string{}
	cur := ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "@@") {
			cur = strings.Fields(line[2:] + " ")[0]
			if _, ok := sec[cur]; !ok {
				sec[cur] = nil
			}
			sec[cur] = append(sec[cur], line)
			continue
		}
		if cur != "" {
			sec[cur] = append(sec[cur], line)
		}
	}
	return sec
}

func netBody(sec map[string][]string, name string) []string {
	if l := sec[name]; len(l) > 1 {
		return l[1:]
	}
	return nil
}

func netKV(lines []string) map[string]string {
	m := map[string]string{}
	for _, l := range lines {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			m[k] = strings.TrimSpace(v)
		}
	}
	return m
}

type netDump struct {
	Interface []struct {
		Interface string `json:"interface"`
		Up        bool   `json:"up"`
		Proto     string `json:"proto"`
		Uptime    int64  `json:"uptime"`
		IPv4      []struct {
			Address string `json:"address"`
		} `json:"ipv4-address"`
		IPv6 []struct {
			Address string `json:"address"`
		} `json:"ipv6-address"`
		Route []struct {
			Target string `json:"target"`
			Mask   int    `json:"mask"`
		} `json:"route"`
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
	} `json:"interface"`
}

var netErrorText = map[string]string{
	"AUTH_FAILED":        "the internet provider rejected the login (username or password)",
	"NO_DEVICE":          "the WAN port is not found",
	"CONNECT_FAILED":     "the connection to the internet provider failed",
	"NO_ADDRESS":         "no address was given by the internet provider",
	"LINK_DOWN":          "no cable link on the WAN port",
	"INVALID_ADDRESS":    "the WAN address is not valid",
	"PPPOE_NO_REPLY":     "the internet provider did not answer",
	"USER_REQUEST":       "the connection was stopped",
	"PEER_TERMINATED":    "the internet provider ended the connection",
	"IDLE_TIMEOUT":       "the connection was idle too long",
	"CONNECT_TIMEOUT":    "the connection timed out",
	"NO_ANSWER":          "the other side did not answer",
	"FATAL_ERROR":        "the connection failed",
	"MISSING_DEPENDENCY": "a package for this connection type is missing",
}

// netWAN picks the WAN interface from a network.interface dump: one that holds a default route,
// else the first named wan*. A device with neither (an access point) has no WAN to check.
func netWAN(dump string, h *healthNet) {
	var d netDump
	if json.Unmarshal([]byte(dump), &d) != nil {
		return
	}
	pick := -1
	for i, it := range d.Interface {
		if it.Interface == "loopback" {
			continue
		}
		for _, r := range it.Route {
			if r.Mask == 0 && it.Up && pick < 0 {
				pick = i
			}
		}
	}
	for i, it := range d.Interface {
		if pick < 0 && strings.HasPrefix(it.Interface, "wan") && !strings.HasSuffix(it.Interface, "6") {
			pick = i
		}
	}
	if pick < 0 {
		return
	}
	w := d.Interface[pick]
	h.WANIface, h.WANProto, h.WANUp, h.WANUptimeS = w.Interface, w.Proto, w.Up, w.Uptime
	if len(w.IPv4) > 0 {
		h.WANAddr = w.IPv4[0].Address
		if ip := net.ParseIP(h.WANAddr); ip != nil {
			h.WANPrivate = ip.IsPrivate() || netCGNAT.Contains(ip)
		}
	}
	for _, it := range d.Interface {
		if len(it.IPv6) > 0 && (it.Interface == w.Interface || it.Interface == w.Interface+"6") {
			h.WANv6 = true
		}
	}
	for _, e := range w.Errors {
		if t, ok := netErrorText[e.Code]; ok {
			h.WANError = t
		} else if h.WANError == "" {
			h.WANError = "the connection reported a problem"
		}
	}
}

var netCGNAT = func() *net.IPNet { _, n, _ := net.ParseCIDR("100.64.0.0/10"); return n }()

var (
	netLossRe = regexp.MustCompile(`([0-9]+)% packet loss`)
	netAvgRe  = regexp.MustCompile(`= [0-9.]+/([0-9.]+)/[0-9.]+`)
)

func netParsePing(lines []string) netPing {
	text := strings.Join(lines, "\n")
	m := netLossRe.FindStringSubmatch(text)
	if m == nil {
		return netPing{}
	}
	loss, err := strconv.Atoi(m[1])
	if err != nil || loss < 0 || loss > 100 {
		return netPing{}
	}
	p := netPing{Sent: true, LossPct: loss}
	if a := netAvgRe.FindStringSubmatch(text); a != nil {
		if v, err := strconv.ParseFloat(a[1], 64); err == nil {
			p.AvgMs = &v
		}
	}
	return p
}

// netParseDNS splits the lookup output into probes. A probe is OK when the name resolved to an
// address (dnsAnswered); the .invalid and sigfail names are meant to fail, the caller judges.
func netParseDNS(out string) []netDNSProbe {
	var probes []netDNSProbe
	var cur *netDNSProbe
	var body []string
	flush := func() {
		if cur != nil {
			cur.OK = dnsAnswered(operationResult{Status: "ok", Output: strings.Join(body, "\n")})
			probes = append(probes, *cur)
		}
		cur, body = nil, nil
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) == 3 && f[0] == "@@q":
			flush()
			if len(probes) >= 12 {
				return probes
			}
			cur = &netDNSProbe{Server: f[1], Name: f[2]}
		case len(f) == 3 && f[0] == "@@t" && cur != nil:
			s, e1 := strconv.ParseInt(f[1], 10, 64)
			e, e2 := strconv.ParseInt(f[2], 10, 64)
			if e1 == nil && e2 == nil && e >= s && e-s < 10000 {
				cur.Ms = int((e - s) * 10)
			}
		default:
			if cur != nil {
				body = append(body, line)
			}
		}
	}
	flush()
	return probes
}

func netFindProbe(ps []netDNSProbe, server, name string) *netDNSProbe {
	for i := range ps {
		if ps[i].Server == server && ps[i].Name == name {
			return &ps[i]
		}
	}
	return nil
}

// netPrev is what the last stored check knew; the poll compares against it.
type netPrev struct {
	UptimeS   int64
	WANAddr   string
	Reboots   []int64 // unix times
	IPChanges []int64
}

func parseNetPrev(f map[string]string) netPrev {
	var p netPrev
	p.UptimeS, _ = strconv.ParseInt(f["uptime_s"], 10, 64)
	p.WANAddr = f["wan_addr"]
	p.Reboots = parseTimes(f["reboot_times"])
	p.IPChanges = parseTimes(f["ip_change_times"])
	return p
}

func parseTimes(s string) []int64 {
	var out []int64
	for _, part := range strings.Split(s, ",") {
		if v, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && v > 0 && len(out) < netMaxHistory {
			out = append(out, v)
		}
	}
	return out
}

func joinTimes(ts []int64) string {
	parts := make([]string, len(ts))
	for i, t := range ts {
		parts[i] = strconv.FormatInt(t, 10)
	}
	return strings.Join(parts, ",")
}

// recentTimes keeps times inside the window, newest last, capped.
func recentTimes(ts []int64, now time.Time, days int) []int64 {
	var out []int64
	for _, t := range ts {
		if now.Unix()-t < int64(days)*86400 && t <= now.Unix()+60 {
			out = append(out, t)
		}
	}
	if len(out) > netMaxHistory {
		out = out[len(out)-netMaxHistory:]
	}
	return out
}

func countSince(ts []int64, now time.Time, hours int) int {
	n := 0
	for _, t := range ts {
		if now.Unix()-t < int64(hours)*3600 {
			n++
		}
	}
	return n
}

// ---- judging ----

type netRaw struct {
	State, Ping, DNS    operationResult
	AskedAt, AnsweredAt time.Time
	Hist                netHist
}

// netHist is what the stored internet health samples say about this device, so one check is
// judged against a window and not alone. A nil field means there is not enough history yet.
type netHist struct {
	LossPct30m *float64 // mean loss to the public hosts over the last 30 minutes
	BaselineMs *float64 // 7-day median delay to the public hosts
}

// buildHealthNet turns the three reads and the previous stored check into numbers and findings.
// It never fails: a read that failed leaves its fields empty and adds no finding for them.
func buildHealthNet(raw netRaw, prev netPrev, now time.Time) (healthNet, netPrev) {
	h := healthNet{CheckedAt: now, DNSSEC: "off"}
	next := prev
	next.Reboots = recentTimes(prev.Reboots, now, netHistoryDays)
	next.IPChanges = recentTimes(prev.IPChanges, now, netHistoryDays)

	var dnsmasq, noresolv bool
	var customServers, ispServers []string
	if raw.State.Status == "ok" {
		sec := netSections(raw.State.Output)
		netWAN(strings.Join(netBody(sec, "dump"), "\n"), &h)
		if gw := netBody(sec, "gw"); len(gw) > 0 {
			if ip := net.ParseIP(strings.TrimSpace(gw[0])); ip != nil {
				h.Gateway = ip.String()
			}
		}
		if u := netBody(sec, "uptime"); len(u) > 0 {
			if v, err := strconv.ParseInt(strings.TrimSpace(u[0]), 10, 64); err == nil && v >= 0 {
				h.UptimeS = v
			}
		}
		if dl := netBody(sec, "date"); len(dl) > 0 {
			if v, err := strconv.ParseInt(strings.TrimSpace(dl[0]), 10, 64); err == nil && v > 0 {
				mid := raw.AskedAt.Add(raw.AnsweredAt.Sub(raw.AskedAt) / 2)
				skew := v - mid.Unix()
				h.NTPSkewS = &skew
			}
		}
		ntp := netKV(netBody(sec, "ntp"))
		if r, ok := ntp["running"]; ok {
			v := r == "1"
			h.NTPRunning = &v
		}
		ntpOff := ntp["enabled"] == "0"
		dns := netBody(sec, "dns")
		dk := netKV(dns)
		dnsmasq = dk["dnsmasq"] != ""
		noresolv = dk["noresolv"] == "1"
		customServers = strings.Fields(dk["servers"])
		for _, l := range dns {
			if f := strings.Fields(l); len(f) == 2 && f[0] == "isp" {
				ispServers = append(ispServers, f[1])
			}
		}
		if dk["dnssec"] == "1" {
			h.DNSSEC = "unknown"
		}
		netJudgeClock(&h, ntpOff)
	}
	if raw.Ping.Status == "ok" {
		sec := netSections(raw.Ping.Output)
		h.GatewayPng = netParsePing(netBody(sec, "gw"))
		a, b := netParsePing(netBody(sec, "a")), netParsePing(netBody(sec, "b"))
		h.Internet = a
		if !a.Sent || (b.Sent && b.LossPct < a.LossPct) {
			h.Internet = b
		}
		h.IPv6 = netParsePing(netBody(sec, "v6"))
	}
	if raw.DNS.Status == "ok" {
		h.DNS = netParseDNS(raw.DNS.Output)
	}

	// Restarts and WAN address changes, from the previous stored check.
	if raw.State.Status == "ok" && h.UptimeS > 0 {
		if prev.UptimeS > 0 && h.UptimeS < prev.UptimeS {
			next.Reboots = append(next.Reboots, now.Unix()-h.UptimeS)
		}
		next.UptimeS = h.UptimeS
	}
	if h.WANUp && h.WANAddr != "" {
		if prev.WANAddr != "" && prev.WANAddr != h.WANAddr {
			next.IPChanges = append(next.IPChanges, now.Unix())
		}
		next.WANAddr = h.WANAddr
	}
	next.Reboots = recentTimes(next.Reboots, now, netHistoryDays)
	next.IPChanges = recentTimes(next.IPChanges, now, netHistoryDays)
	h.Reboots24h, h.Reboots7d = countSince(next.Reboots, now, 24), len(next.Reboots)
	h.IPChanges = len(next.IPChanges)

	netJudgeWAN(&h, raw.Hist)
	netJudgeDNS(&h, dnsmasq, noresolv, customServers, ispServers)
	netJudgeRestarts(&h)
	return h, next
}

func (h *healthNet) add(id, sev, title, fix string) {
	h.Findings = append(h.Findings, netFinding{ID: id, Severity: sev, Title: title, Fix: fix})
}

func netJudgeClock(h *healthNet, ntpOff bool) {
	if h.NTPSkewS == nil {
		return
	}
	skew := *h.NTPSkewS
	if skew < 0 {
		skew = -skew
	}
	running := h.NTPRunning == nil || *h.NTPRunning
	switch {
	case skew <= netSkewWarnS:
		h.add("ntp", "ok", "Clock is correct", "")
	case ntpOff:
		h.add("ntp", "warn", "Clock is wrong and time sync is off", "Turn on time sync in the device's system settings so logs, schedules and certificates work.")
	case !running:
		h.add("ntp", "warn", "Clock is wrong: the time service is not running", "Restart the device. If it stays wrong, check that the internet works so it can ask a time server.")
	default:
		h.add("ntp", "warn", "Clock is wrong and not syncing", "The device cannot reach a time server. Check that the internet and DNS work; the clock fixes itself after that.")
	}
}

func netJudgeWAN(h *healthNet, hist netHist) {
	if h.WANIface == "" {
		return // an access point: no WAN to check
	}
	switch {
	case !h.WANUp:
		fix := "Check the cable from the modem to the WAN port, then restart the modem."
		if h.WANProto == "pppoe" {
			fix = "Check the cable to the modem and the internet login (username and password) from your provider."
		}
		title := "The internet connection is down"
		if h.WANError != "" {
			title += ": " + h.WANError
		}
		h.add("wan", "bad", title, fix)
		return
	case h.WANPrivate:
		h.add("wan", "info", "Behind another router or shared address", "Internet works, but apps reached from outside (port forwarding, remote access) need the other router or provider set up too.")
	default:
		h.add("wan", "ok", "Internet connection is up", "")
	}
	if h.IPChanges >= netFlapWarn {
		h.add("ip", "warn", "Internet address changed "+strconv.Itoa(h.IPChanges)+" times this week", "The connection keeps dropping and reconnecting. Check the cable and modem, and ask the provider about line quality.")
	}
	internetOK := h.Internet.Sent && h.Internet.LossPct < 50
	// One lost packet in a single short check is noise. It counts only when the last half hour
	// of samples (or the same check's other target) shows loss too.
	windowLoss := hist.LossPct30m != nil && *hist.LossPct30m >= 2
	if g := h.GatewayPng; g.Sent {
		switch {
		case g.LossPct >= 50 && internetOK:
			h.add("gateway", "info", "The modem or provider does not answer pings", "Many modems ignore pings. The internet works, so nothing to fix.")
		case g.LossPct >= 50:
			h.add("gateway", "bad", "The next device up the line is not answering", "Check the cable to the modem and restart it. Some modems do not answer pings; if internet works, ignore this.")
		case g.LossPct > 0 && (windowLoss || h.Internet.LossPct > 0):
			h.add("gateway", "warn", "Lost "+strconv.Itoa(g.LossPct)+"% of pings to the modem or provider", "Try another cable and check the connectors.")
		}
	}
	slowMs := 150.0
	if hist.BaselineMs != nil {
		slowMs = math.Max(100, 3**hist.BaselineMs)
	}
	if in := h.Internet; in.Sent {
		switch {
		case in.LossPct >= 100:
			h.add("internet", "bad", "Cannot reach the internet", "The line is up but nothing gets through. Restart the modem, wait two minutes, then check again; if it stays down, call the provider.")
		case in.LossPct > 34 || (in.LossPct > 0 && windowLoss):
			h.add("internet", "warn", "Lost "+strconv.Itoa(in.LossPct)+"% of packets to the internet", "The line is unstable. Try another cable and ask the provider to test it.")
		case in.AvgMs != nil && *in.AvgMs > slowMs:
			h.add("internet", "warn", "Internet is slow to answer ("+strconv.Itoa(int(*in.AvgMs))+" ms)", "Pause big downloads and check again. If it stays high, the provider line may be busy.")
		default:
			h.add("internet", "ok", "Internet reachable", "")
		}
	}
	if h.WANv6 && h.IPv6.Sent && h.IPv6.LossPct >= 100 {
		h.add("ipv6", "warn", "IPv6 is set up but does not work", "IPv4 still works. Turn IPv6 off for the internet connection, or ask the provider whether IPv6 is supported.")
	}
}

func netJudgeDNS(h *healthNet, dnsmasq, noresolv bool, custom, isp []string) {
	if len(h.DNS) == 0 {
		return
	}
	var slow []string
	if dnsmasq {
		real, bad := netFindProbe(h.DNS, "127.0.0.1", "openwrt.org"), netFindProbe(h.DNS, "127.0.0.1", "om-check.invalid")
		switch {
		case real != nil && !real.OK:
			h.add("dns", "bad", "The device's own name lookup does not work", "Websites will not open by name. Restart the device. If it stays broken, the internet provider's name servers may be down: set 1.1.1.1 or 9.9.9.9 as DNS in the internet connection settings.")
		case real != nil && real.Ms > 800:
			h.add("dns", "warn", "Name lookups are slow ("+strconv.Itoa(real.Ms)+" ms)", "Try a faster DNS server such as 1.1.1.1 or 9.9.9.9 in the internet connection settings.")
		case real != nil:
			h.add("dns", "ok", "Name lookups work", "")
		}
		if bad != nil && bad.OK {
			h.add("dns-hijack", "warn", "Lookups for names that do not exist return an address", "Your DNS server rewrites failed lookups, often to show ads. Use a different DNS server (1.1.1.1 or 9.9.9.9).")
		}
		if sf, so := netFindProbe(h.DNS, "127.0.0.1", "sigfail.verteiltesysteme.net"), netFindProbe(h.DNS, "127.0.0.1", "sigok.verteiltesysteme.net"); sf != nil && so != nil {
			switch {
			case so.OK && !sf.OK:
				h.DNSSEC = "ok"
				h.add("dnssec", "ok", "DNSSEC is on and checking answers", "")
			case so.OK && sf.OK:
				h.DNSSEC = "broken"
				h.add("dnssec", "warn", "DNSSEC is on but forged answers pass", "Your upstream DNS server strips the signatures. Pick a DNS server that supports DNSSEC (1.1.1.1 or 9.9.9.9) or turn DNSSEC off.")
			case !so.OK:
				h.DNSSEC = "broken"
				h.add("dnssec", "warn", "DNSSEC is on and blocks valid names", "Check the clock first (wrong time breaks DNSSEC), then the upstream DNS server.")
			}
		}
		if len(custom) > 0 && !noresolv && len(isp) > 0 {
			h.add("dns-leak", "warn", "Name lookups may also go to the internet provider", "You set your own DNS server, but the provider's servers are still used too. Turn off \"use provider DNS\" (ignore resolv file) so only your server sees your lookups.")
		}
	}
	for _, p := range h.DNS {
		if p.Server != "127.0.0.1" && p.Server != "1.1.1.1" && p.Name == "openwrt.org" && !p.OK {
			slow = append(slow, p.Server)
		}
	}
	if len(slow) > 0 {
		h.add("dns-upstream", "warn", "Upstream DNS server "+strings.Join(slow, ", ")+" does not answer", "Websites may be slow or fail. Set a different DNS server (1.1.1.1 or 9.9.9.9) in the internet connection settings.")
	}
	if d := netFindProbe(h.DNS, "1.1.1.1", "om-check.invalid"); d != nil && d.OK {
		h.add("dns-intercept", "warn", "DNS requests are redirected by the line", "Even a public DNS server returns made-up answers, so something between you and the internet rewrites lookups. Contact the provider.")
	}
}

func netJudgeRestarts(h *healthNet) {
	switch {
	case h.Reboots24h >= 2:
		h.add("reboots", "warn", "Restarted "+strconv.Itoa(h.Reboots24h)+" times in the last day", "Check the power adapter and socket, and that the device is not overheating. Frequent restarts also come from a bad package or a failing flash.")
	case h.Reboots24h == 1:
		h.add("reboots", "info", "Restarted in the last day", "")
	}
}

// ---- store ----

func netRecord(h healthNet, p netPrev) deviceRecord {
	b, _ := json.Marshal(h)
	f := map[string]string{
		"result": string(b), "checked_at": h.CheckedAt.UTC().Format(time.RFC3339),
		"uptime_s": strconv.FormatInt(p.UptimeS, 10), "wan_addr": p.WANAddr,
		"reboot_times": joinTimes(p.Reboots), "ip_change_times": joinTimes(p.IPChanges),
	}
	return deviceRecord{Category: "device", Entity: entityNetHealth, Key: "network", Fields: f}
}

func (a *app) loadNetRecord(ctx context.Context, deviceID string) (map[string]string, error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	recs, err := loadDeviceRecords(ctx, tx, deviceID, func(c, e string) bool { return c == "device" && e == entityNetHealth })
	if err != nil || len(recs) == 0 {
		return nil, err
	}
	return recs[0].Fields, nil
}

// ingestNetHealth stores one network check and the history the next check compares against.
func (a *app) ingestNetHealth(ctx context.Context, source, deviceID string, h healthNet, p netPrev) {
	a.ingestFactRecord(ctx, source, deviceID, netRecord(h, p), false)
}

// collectHealthNet runs the three reads on an open session. Each read has its own timeout, and
// a failed one leaves its part out instead of failing the check.
func collectHealthNet(ctx context.Context, session triageDevice) netRaw {
	var raw netRaw
	raw.AskedAt = time.Now()
	raw.State = session.run(netStateOperation)
	raw.AnsweredAt = time.Now()
	if ctx.Err() == nil {
		raw.Ping = session.run(netPingOperation)
	}
	if ctx.Err() == nil {
		raw.DNS = session.run(netDNSOperation)
	}
	return raw
}

// runNetworkCheck opens a session, reads, judges and stores. Used by the poll and the endpoint.
func (a *app) runNetworkCheck(ctx context.Context, source, deviceID string) (*healthNet, error) {
	return a.runNetworkCheckWith(ctx, source, deviceID, false)
}

// runNetworkCheckWith uses a fresh login for a manual check so a changed host key is noticed.
func (a *app) runNetworkCheckWith(ctx context.Context, source, deviceID string, fresh bool) (*healthNet, error) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	var session *deviceSession
	if fresh {
		session, err = openDeviceSession(ctx, target, netCheckTimeout)
	} else {
		session, err = openPooledDeviceSession(ctx, target, netCheckTimeout)
	}
	if err != nil {
		return nil, err
	}
	defer session.Close()
	raw := collectHealthNet(ctx, session)
	if raw.State.Status != "ok" && raw.Ping.Status != "ok" && raw.DNS.Status != "ok" {
		return nil, errors.New("the device did not answer the network checks")
	}
	var prev netPrev
	if f, err := a.loadNetRecord(ctx, deviceID); err == nil && f != nil {
		prev = parseNetPrev(f)
	}
	raw.Hist = a.netHistFor(ctx, deviceID)
	h, next := buildHealthNet(raw, prev, time.Now().UTC())
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	a.ingestNetHealth(sctx, source, deviceID, h, next)
	if h.Reboots24h >= watchcatRestartBreakerLimit {
		go func(n int) {
			bctx, bcancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer bcancel()
			a.watchcatBreaker(bctx, deviceID, n)
		}(h.Reboots24h)
	}
	return &h, nil
}

func (a *app) runDeviceNetworkCheck(w http.ResponseWriter, r *http.Request) {
	id, ok := pathDeviceID(w, r)
	if !ok || !requireOperationRoles(w, r, netOperations) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), netCheckTimeout)
	defer cancel()
	h, err := a.runNetworkCheckWith(ctx, ingestSourceManual, id, true)
	var dialErr *sshDialError
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, h)
	case errors.Is(err, errTargetNotFound):
		writeError(w, http.StatusNotFound, "device not found")
	case errors.Is(err, errHostKeyMismatch):
		writeErrorCode(w, http.StatusConflict, hostKeyChangedCode, hostKeyChangedText)
	case errors.Is(err, errTargetNotPrivate), errors.Is(err, errTargetNotEnrolled):
		writeError(w, http.StatusConflict, "device must be enrolled on a private address before a network check")
	case errors.As(err, &dialErr):
		writeError(w, http.StatusBadGateway, "could not connect to the enrolled device over SSH")
	default:
		writeError(w, http.StatusBadGateway, "the network check could not run on the device")
	}
}

// getDeviceNetworkCheck returns the last stored check. It reads only; it never contacts the device.
func (a *app) getDeviceNetworkCheck(w http.ResponseWriter, r *http.Request) {
	id, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	f, err := a.loadNetRecord(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the network check")
		return
	}
	var h healthNet
	if f == nil || json.Unmarshal([]byte(f["result"]), &h) != nil {
		writeJSON(w, http.StatusOK, map[string]any{"result": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": h})
}

// netPollEvery is how often the slow background lane re-checks one device.
const netPollEvery = 15 * time.Minute

// runNetworkBatch is the slow lane: online devices whose stored network check is missing or older
// than netPollEvery, at most two per scheduler tick, one after the other so the checks never pile
// up on the device or the server.
func (a *app) runNetworkBatch(ctx context.Context, lockConn interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) {
	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	ids, err := queryDeviceIDs(qctx, lockConn, `SELECT d.id::text
		FROM devices d
		JOIN device_credentials dc ON dc.device_id=d.id
		LEFT JOIN device_records r ON r.device_id=d.id AND r.category='device' AND r.entity=$1 AND r.key='network'
		WHERE d.status IN ('online','degraded')
		  AND (r.device_id IS NULL OR COALESCE((r.fields->>'checked_at')::timestamptz, 'epoch') <= NOW() - ($2 * INTERVAL '1 second'))
		ORDER BY COALESCE((r.fields->>'checked_at')::timestamptz, 'epoch'), d.created_at
		LIMIT 2`, entityNetHealth, int(netPollEvery.Seconds()))
	cancel()
	if err != nil {
		log.Printf("network check schedule query failed")
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		cctx, cancel := context.WithTimeout(ctx, netCheckTimeout)
		if _, err := a.runNetworkCheck(cctx, ingestSourcePoll, id); err != nil {
			log.Printf("a network check could not run for device %s", id)
			a.markNetworkChecked(ctx, id)
		}
		cancel()
	}
}

// markNetworkChecked stamps a device whose check failed so a broken device is retried after the
// normal wait, not every tick. It keeps the history fields of the previous record.
func (a *app) markNetworkChecked(ctx context.Context, id string) {
	f, _ := a.loadNetRecord(ctx, id)
	if f == nil {
		f = map[string]string{}
	}
	f["checked_at"] = time.Now().UTC().Format(time.RFC3339)
	a.ingestFactRecord(ctx, ingestSourcePoll, id, deviceRecord{Category: "device", Entity: entityNetHealth, Key: "network", Fields: f}, false)
}

// netHistFor reads the stored internet health samples. Too few samples gives nil fields, and the
// judge then falls back to its plain thresholds.
func (a *app) netHistFor(ctx context.Context, deviceID string) netHist {
	var hist netHist
	if a.db == nil {
		return hist
	}
	var loss *float64
	var n int
	if err := a.db.QueryRow(ctx, `SELECT avg(loss_pct)::float8, count(*) FROM internet_health_samples
		WHERE device_id=$1 AND ts >= $2 AND target <> 'gateway'`, deviceID, time.Now().Add(-30*time.Minute)).Scan(&loss, &n); err == nil && n >= 20 {
		hist.LossPct30m = loss
	}
	var base *float64
	if err := a.db.QueryRow(ctx, `SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY avg_ms)::float8, count(*)
		FROM internet_health_samples WHERE device_id=$1 AND ts >= $2 AND target <> 'gateway' AND avg_ms IS NOT NULL`,
		deviceID, time.Now().Add(-internetHealthKeep)).Scan(&base, &n); err == nil && n >= 200 {
		hist.BaselineMs = base
	}
	return hist
}

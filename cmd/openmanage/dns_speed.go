package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/net/dns/dnsmessage"
)

// DNS speed test (Health, Diagnostics). It runs from the OpenManage server, so it needs no
// package on any device. Each server gets a few popular names, which it usually
// has cached, then the same names with a random first label, which it has to look up for real.

const (
	dnsCustomLimit = 10
	dnsSpeedBudget = 45 * time.Second
	dnsParallel    = 6
)

var dnsSpeedNames = []string{"google.com", "youtube.com", "wikipedia.org", "amazon.com", "microsoft.com"}

type dnsSpeedResult struct {
	dnsServer
	MedianMS *float64 `json:"median_ms"`
	// UncachedMS is the median for names no cache can hold: real resolution speed.
	UncachedMS *float64 `json:"uncached_ms"`
	ConnectMS  *float64 `json:"connect_ms"`
	Answered   int      `json:"answered"`
	Total      int      `json:"total"`
	Error      string   `json:"error"`
	// Hijacked: a plain lookup to the internet that something else answered.
	Hijacked bool `json:"hijacked"`
}

// dnsProblem turns a network error into a short reason without addresses or internals.
func dnsProblem(err error) string {
	var ne net.Error
	var ce *tls.CertificateVerificationError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return "no answer in time (may be blocked)"
	case errors.As(err, &ce):
		return "certificate not trusted (may be intercepted)"
	case strings.Contains(err.Error(), "refused"):
		return "connection refused"
	case strings.Contains(err.Error(), "no such host"):
		return "server name not found"
	}
	return "could not get an answer"
}

func millis(d time.Duration) *float64 {
	v := float64(d.Microseconds()/100) / 10
	return &v
}

func measureDNS(ctx context.Context, s dnsServer, tlsBase *tls.Config) dnsSpeedResult {
	out := dnsSpeedResult{dnsServer: s, Total: len(dnsSpeedNames)}
	if ctx.Err() != nil {
		out.Error = "not tested: the test ran out of time"
		return out
	}
	proto, target, err := parseDNSAddress(s.Address)
	if err != nil {
		out.Error = "address is not valid"
		return out
	}
	start := time.Now()
	conn, err := dialDNS(ctx, proto, target, s.IP, tlsBase)
	if err != nil {
		out.Error = dnsProblem(err)
		return out
	}
	defer conn.close()
	if proto == dnsTLS || proto == dnsQUIC {
		out.ConnectMS = millis(time.Since(start))
	}
	var times []time.Duration
	for i, name := range dnsSpeedNames {
		// Two silent tries in a row: stop, the server is not answering.
		if i == 2 && len(times) == 0 {
			break
		}
		start = time.Now()
		m, err := conn.query(ctx, name, dnsmessage.TypeA, dnsmessage.ClassINET)
		if err != nil {
			out.Error = dnsProblem(err)
			continue
		}
		// A refusal or failure is quick, but it is not an answer.
		if m.RCode != dnsmessage.RCodeSuccess {
			out.Error = "server refused or failed the lookup"
			continue
		}
		times = append(times, time.Since(start))
	}
	out.Answered = len(times)
	// Our own time budget ending is not the server's silence.
	if ctx.Err() != nil && len(times) == 0 {
		out.Error = "not tested: the test ran out of time"
	}
	if len(times) == 0 {
		return out
	}
	// The first DNS over HTTPS query carries the handshake; report it as the connect time.
	if proto == dnsHTTPS && len(times) > 1 {
		out.ConnectMS = millis(times[0])
		times = times[1:]
	}
	out.MedianMS = medianMS(times)
	var fresh []time.Duration
	for _, name := range dnsSpeedNames {
		start = time.Now()
		m, err := conn.query(ctx, randomLabel()+"."+name, dnsmessage.TypeA, dnsmessage.ClassINET)
		// "No such name" is the right answer here.
		if err != nil || (m.RCode != dnsmessage.RCodeSuccess && m.RCode != dnsmessage.RCodeNameError) {
			break
		}
		fresh = append(fresh, time.Since(start))
	}
	out.UncachedMS = medianMS(fresh)
	// A lost lookup shows in the answered count; the reason is for a server that never answered.
	out.Error = ""
	return out
}

// medianMS is nil when there is nothing to measure.
func medianMS(times []time.Duration) *float64 {
	if len(times) == 0 {
		return nil
	}
	slices.Sort(times)
	return millis((times[(len(times)-1)/2] + times[len(times)/2]) / 2)
}

func randomLabel() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "om-" + hex.EncodeToString(b[:])
}

// hijackable reports whether a port 53 takeover reaches this server: plain DNS that leaves
// the home network. Private addresses, such as the router's own, are answered as asked.
func hijackable(s dnsServer) bool {
	proto, target, err := parseDNSAddress(s.Address)
	if err != nil || proto != dnsPlain {
		return false
	}
	host, _, err := net.SplitHostPort(target)
	if err != nil {
		host = target
	}
	return !isPrivateDeviceIP(host)
}

// measureAllDNS calls report with a nil result when a server's turn starts, then with its result.
// With port 53 taken over, hijackable servers are not asked at all: one server would answer
// all of them, and the burst can trip its rate limit (AdGuard Home has one per client).
func measureAllDNS(ctx context.Context, servers []dnsServer, tlsBase *tls.Config, intercepted bool, report func(int, *dnsSpeedResult)) []dnsSpeedResult {
	out := make([]dnsSpeedResult, len(servers))
	slots := make(chan struct{}, dnsParallel)
	var wg sync.WaitGroup
	for i, s := range servers {
		if intercepted && hijackable(s) {
			out[i] = dnsSpeedResult{dnsServer: s, Hijacked: true}
			if report != nil {
				report(i, &out[i])
			}
			continue
		}
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			if report != nil {
				report(i, nil)
			}
			out[i] = measureDNS(ctx, s, tlsBase)
			if report != nil {
				report(i, &out[i])
			}
		}()
	}
	wg.Wait()
	return out
}

func (a *app) customDNSServers(ctx context.Context) ([]dnsServer, error) {
	var raw []byte
	err := a.db.QueryRow(ctx, "SELECT servers FROM dns_test_servers").Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return []dnsServer{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []dnsServer{}
	return out, json.Unmarshal(raw, &out)
}

// dnsRouter is the main router's private address, or "" (for example in AP-only setups).
func (a *app) dnsRouter(ctx context.Context) (string, string) {
	var id, address string
	if err := a.db.QueryRow(ctx, "SELECT d.id::text, d.address FROM devices d JOIN device_credentials dc ON dc.device_id=d.id WHERE d.role='router' ORDER BY d.name, d.id LIMIT 1").Scan(&id, &address); err != nil || !isPrivateDeviceIP(address) {
		return "", ""
	}
	return id, address
}

// getDNSTools serves GET /api/dns-tools.
func (a *app) getDNSTools(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "use_dns_tools") {
		return
	}
	custom, err := a.customDNSServers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load your DNS server list")
		return
	}
	list := a.popularDNSList(r.Context())
	_, router := a.dnsRouter(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"servers": list.Servers, "list_updated": list.Updated, "custom": custom, "router_address": router})
}

// putDNSServers serves PUT /api/dns-tools/servers: the user's own saved list.
func (a *app) putDNSServers(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "use_dns_tools") {
		return
	}
	var in struct {
		Servers []struct {
			Name    string `json:"name"`
			Address string `json:"address"`
		} `json:"servers"`
	}
	if err := decodeJSONBody(w, r, 8*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if len(in.Servers) > dnsCustomLimit {
		writeError(w, http.StatusBadRequest, "keep at most "+strconv.Itoa(dnsCustomLimit)+" servers of your own")
		return
	}
	list := []dnsServer{}
	for _, s := range in.Servers {
		address := strings.TrimSpace(s.Address)
		proto, _, err := parseDNSAddress(address)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		name := strings.TrimSpace(s.Name)
		if name == "" {
			name = address
		}
		if len([]rune(name)) > 40 {
			name = string([]rune(name)[:40])
		}
		if slices.ContainsFunc(list, func(x dnsServer) bool { return x.Address == address }) {
			continue
		}
		list = append(list, dnsServer{Name: name, Protocol: proto, Address: address})
	}
	raw, err := json.Marshal(list)
	if err == nil {
		err = a.saveDNSServers(r.Context(), r.Context().Value(userContextKey).(authUser).ID, raw, len(list))
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save your DNS server list")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"custom": list})
}

func (a *app) saveDNSServers(ctx context.Context, userID string, raw []byte, count int) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO dns_test_servers (id, servers) VALUES (TRUE, $1)
		ON CONFLICT (id) DO UPDATE SET servers=EXCLUDED.servers, updated_at=NOW()`, raw); err != nil {
		return err
	}
	if err = insertAuditEvent(ctx, tx, userID, "dns_tools.servers", "settings", "dns_tools", map[string]int{"servers": count}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// The router's own upstream servers, usually the ones the internet provider hands out.
var routerUpstreamDNSOperation = operation{
	Name: "router_upstream_dns", Label: "Read the router's DNS servers", Class: operationRead, Roles: rolesOperate,
	Timeout: 8 * time.Second, OutputLimit: 2048, Audit: auditBestEffort,
	command: `ubus call network.interface dump | jsonfilter -e '@.interface[*]["dns-server"][*]'`,
}

// parseUpstreamDNS keeps up to two distinct unicast addresses.
func parseUpstreamDNS(out string) []string {
	var list []string
	for _, line := range strings.Fields(out) {
		ip := net.ParseIP(line)
		if ip == nil || !ip.IsGlobalUnicast() || slices.Contains(list, ip.String()) {
			continue
		}
		if list = append(list, ip.String()); len(list) == 2 {
			break
		}
	}
	return list
}

func (a *app) upstreamDNSServers(ctx context.Context, routerID string) []dnsServer {
	if routerID == "" {
		return nil
	}
	target, err := a.loadDeviceTarget(ctx, routerID)
	if err != nil {
		return nil
	}
	session, err := openDeviceSession(ctx, target, 8*time.Second)
	if err != nil {
		return nil
	}
	defer session.Close()
	res := session.run(routerUpstreamDNSOperation)
	if res.Status != "ok" {
		return nil
	}
	var out []dnsServer
	for _, ip := range parseUpstreamDNS(res.Output) {
		out = append(out, dnsServer{Name: "Internet provider", Protocol: dnsPlain, Address: ip})
	}
	return out
}

// runDNSSpeed serves POST /api/dns-tools/speed.
func (a *app) runDNSSpeed(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "use_dns_tools") || !allowToolRun(w, r) {
		return
	}
	custom, err := a.customDNSServers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load your DNS server list")
		return
	}
	send := streamJSON(w)
	step := func(text string) { send(map[string]any{"type": "step", "text": text}) }
	step("Getting the server list and reading your router")
	a.refreshDNSList(r.Context())
	list := a.popularDNSList(r.Context())
	ctx, cancel := context.WithTimeout(r.Context(), dnsSpeedBudget)
	defer cancel()
	routerID, router := a.dnsRouter(ctx)
	var servers []dnsServer
	if router != "" {
		servers = append(servers, dnsServer{Name: "Your router", Protocol: dnsPlain, Address: router})
	}
	servers = append(servers, custom...)
	for _, s := range a.upstreamDNSServers(ctx, routerID) {
		if s.Address != router {
			servers = append(servers, s)
		}
	}
	servers = append(servers, list.Servers...)
	step("Checking whether something takes over plain DNS")
	// With port 53 taken over, plain timings are not the named server's.
	intercepted := liveDNSProbe().intercepted(ctx)
	var cause interceptCause
	if intercepted {
		cause = a.dnsInterceptCause(ctx, routerID, router)
	}
	send(map[string]any{"type": "plan", "servers": servers, "intercepted": intercepted, "cause": cause.Cause, "to": cause.To})
	measureAllDNS(ctx, servers, nil, intercepted, func(i int, res *dnsSpeedResult) {
		if res == nil {
			send(map[string]any{"type": "start", "index": i})
			return
		}
		send(map[string]any{"type": "result", "index": i, "result": *res})
	})
	send(map[string]any{"type": "done"})
}

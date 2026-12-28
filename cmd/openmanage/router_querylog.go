package main

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"strings"

	"golang.org/x/net/dns/dnsmessage"
)

// AdGuard Home on the router itself needs no login: its query log file is read over the SSH
// connection OpenManage already has. AdGuard writes the file in batches (every 1000 queries by
// default), so the newest lookups appear a little later. Read-only.
var routerQueryLogOperation = withFlowsOutput(withTimeout(usageFlowsTimeout, readOperation("router_query_log", "AdGuard Home query log",
	`for d in "$(uci -q get adguardhome.config.work_dir)" "$(uci -q get adguardhome.config.workdir)" `+
		`/var/lib/adguardhome /var/adguardhome /opt/AdGuardHome; do `+
		`f="$d/data/querylog.json"; if [ -n "$d" ] && [ -r "$f" ]; then tail -c 240000 "$f"; exit 0; fi; done; true`)))

// parseQueryLogFile reads querylog.json lines, newest last. Damaged lines are skipped.
func parseQueryLogFile(raw string) dnsNames {
	n := dnsNames{byClient: map[string]string{}, any: map[string]string{}}
	lines := strings.Split(raw, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		var e struct {
			Name   string `json:"QH"`
			Client string `json:"IP"`
			Answer []byte
		}
		if json.Unmarshal([]byte(lines[i]), &e) != nil || len(e.Answer) == 0 {
			continue
		}
		var msg dnsmessage.Message
		if msg.Unpack(e.Answer) != nil {
			continue
		}
		var addrs []string
		for _, a := range msg.Answers {
			switch r := a.Body.(type) {
			case *dnsmessage.AResource:
				addrs = append(addrs, netip.AddrFrom4(r.A).String())
			case *dnsmessage.AAAAResource:
				addrs = append(addrs, netip.AddrFrom16(r.AAAA).String())
			}
		}
		n.add(e.Client, e.Name, addrs)
	}
	return n
}

// add records one lookup; call with the newest first.
func (n dnsNames) add(client, name string, addrs []string) {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	if len(name) > 253 || !dnsNamePattern.MatchString(name) {
		return
	}
	if ip := net.ParseIP(client); ip != nil {
		client = ip.String()
	}
	for _, a := range addrs {
		ip := net.ParseIP(a)
		if ip == nil || ip.IsUnspecified() {
			continue
		}
		addr := ip.String()
		if _, ok := n.byClient[client+" "+addr]; !ok {
			n.byClient[client+" "+addr] = name
		}
		if prev, ok := n.any[addr]; !ok {
			n.any[addr] = name
		} else if prev != name {
			n.any[addr] = ""
		}
	}
}

// routerDNSNames reads the router's own AdGuard Home log; found is false without one.
func (a *app) routerDNSNames(ctx context.Context, deviceID string) (names dnsNames, found bool) {
	if a.db == nil {
		return dnsNames{}, false
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return dnsNames{}, false
	}
	session, err := openPooledDeviceSession(ctx, target, usageFlowsTimeout)
	if err != nil {
		return dnsNames{}, false
	}
	defer session.Close()
	res := session.run(routerQueryLogOperation)
	if res.Status != "ok" {
		return dnsNames{}, false
	}
	names = parseQueryLogFile(res.Output)
	return names, len(names.any) > 0
}

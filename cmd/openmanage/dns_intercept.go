package main

import (
	"context"
	"regexp"
	"strings"
	"time"
)

// Who takes over port 53: the managed router's own firewall rules tell whether it is the
// router (a normal ad-blocking setup) or something beyond it.

const (
	interceptRouter = "router" // the router's firewall redirects port 53
	interceptBeyond = "beyond" // the router has no such rule
)

type interceptCause struct {
	Cause string `json:"cause"` // router | beyond | "" when it cannot be told
	// To is the other DNS server the router sends to; empty for its own.
	To string `json:"to"`
}

var routerDNSRedirectOperation = operation{
	Name: "router_dns_redirects", Label: "Read the router's DNS redirect rules", Class: operationRead, Roles: rolesOperate,
	Timeout: 8 * time.Second, OutputLimit: 16 * 1024, Audit: auditBestEffort,
	command: `r=; n=$(nft list ruleset 2>/dev/null) && r=1; i=$(iptables-save -t nat 2>/dev/null) && r=1; ` +
		`[ -n "$r" ] && echo @@ok; printf '%s\n%s\n' "$n" "$i" | grep -E '^[[:space:]]*chain |dport.*53'; true`,
}

var (
	dport53    = regexp.MustCompile(`dport (53\b|\{[^}]*\b53\b[^}]*\})`)
	redirectTo = regexp.MustCompile(`(?:dnat (?:ip6? )?to|--to-destination) \[?([0-9a-fA-F.:]+?)\]?(?::\d+)?(?:\s|$)`)
)

// parseDNSRedirects looks for a rule that takes over DNS from the home side.
func parseDNSRedirects(out, routerAddress string) interceptCause {
	if !strings.Contains(out, "@@ok") {
		return interceptCause{}
	}
	chain := ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if name, ok := strings.CutPrefix(line, "chain "); ok {
			chain = name
			continue
		}
		takes := strings.Contains(line, "redirect") || strings.Contains(line, "dnat") ||
			strings.Contains(line, "-j REDIRECT") || strings.Contains(line, "-j DNAT")
		if !takes || !dport53.MatchString(line) {
			continue
		}
		// A forward from the internet, or one for a single destination, is not a takeover.
		if strings.Contains(chain, "wan") || strings.Contains(line, "zone_wan") ||
			(strings.Contains(line, "daddr ") && !strings.Contains(line, "daddr !=")) ||
			(strings.Contains(line, " -d ") && !strings.Contains(line, "! -d ")) {
			continue
		}
		cause := interceptCause{Cause: interceptRouter}
		if m := redirectTo.FindStringSubmatch(line); m != nil && m[1] != routerAddress {
			cause.To = m[1]
		}
		return cause
	}
	return interceptCause{Cause: interceptBeyond}
}

func (a *app) dnsInterceptCause(ctx context.Context, routerID, routerAddress string) interceptCause {
	if routerID == "" {
		return interceptCause{}
	}
	target, err := a.loadDeviceTarget(ctx, routerID)
	if err != nil {
		return interceptCause{}
	}
	session, err := openDeviceSession(ctx, target, 8*time.Second)
	if err != nil {
		return interceptCause{}
	}
	defer session.Close()
	res := session.run(routerDNSRedirectOperation)
	if res.Status != "ok" {
		return interceptCause{}
	}
	return parseDNSRedirects(res.Output, routerAddress)
}

package main

import (
	"context"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	rdnsTimeout    = time.Second
	rdnsHitTTL     = time.Hour
	rdnsMissTTL    = 5 * time.Minute
	rdnsMaxPerPoll = 16
	rdnsPollBudget = 8 * time.Second
	rdnsCacheLimit = 2048
)

// reverseDNS names a client from the PTR record of its IP, for networks where the DHCP
// host is not enrolled but its DNS publishes lease names. Only private IPv4 addresses are
// looked up, each with a short timeout, and answers are cached in memory.
type reverseDNS struct {
	mu     sync.Mutex
	cache  map[string]rdnsEntry
	lookup func(ctx context.Context, ip string) ([]string, error) // resolverFor(OPENMANAGE_DNS_SERVER).LookupAddr unless set
}

// resolverFor returns the resolver for reverse lookups. With a DNS server configured
// (a bare private IPv4 address, port 53) PTR queries go to that server, for example the
// network's authoritative dnsmasq, instead of whatever the container's resolv.conf names.
func resolverFor(server string) *net.Resolver {
	ip := net.ParseIP(strings.TrimSpace(server))
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
		return net.DefaultResolver
	}
	addr := net.JoinHostPort(ip.String(), "53")
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: rdnsTimeout}).DialContext(ctx, network, addr)
	}}
}

type rdnsEntry struct {
	name string
	till time.Time
}

// hostFromPTR keeps the first label of a PTR answer if it is a plain hostname, which
// strips the internal domain: "phone.internal.lan." becomes "phone".
func hostFromPTR(ptr string) string {
	host, _, _ := strings.Cut(strings.TrimSuffix(strings.TrimSpace(ptr), "."), ".")
	if !leaseNamePattern.MatchString(host) {
		return ""
	}
	return host
}

func (r *reverseDNS) name(ctx context.Context, ip string) string {
	if parsed := net.ParseIP(ip); parsed == nil || parsed.To4() == nil || !parsed.IsPrivate() {
		return ""
	}
	now := time.Now()
	r.mu.Lock()
	if e, ok := r.cache[ip]; ok && now.Before(e.till) {
		r.mu.Unlock()
		return e.name
	}
	r.mu.Unlock()
	lookup := r.lookup
	if lookup == nil {
		lookup = resolverFor(os.Getenv("OPENMANAGE_DNS_SERVER")).LookupAddr
	}
	lctx, cancel := context.WithTimeout(ctx, rdnsTimeout)
	defer cancel()
	name := ""
	if ptrs, err := lookup(lctx, ip); err == nil {
		for _, ptr := range ptrs {
			if name = hostFromPTR(ptr); name != "" {
				break
			}
		}
	}
	ttl := rdnsMissTTL
	if name != "" {
		ttl = rdnsHitTTL
	}
	r.mu.Lock()
	if r.cache == nil || len(r.cache) >= rdnsCacheLimit {
		r.cache = map[string]rdnsEntry{}
	}
	r.cache[ip] = rdnsEntry{name: name, till: now.Add(ttl)}
	r.mu.Unlock()
	return name
}

// publicName is the reverse (PTR) name of a public Internet address, kept whole because a CDN
// name like "ec2-1-2-3-4.compute.amazonaws.com" is the only hint there is. It is the fallback
// when the router has no DNS log for the address. fresh is true when a network lookup ran, so
// the caller can cap how many run per page. Private addresses return "" (see name).
func (r *reverseDNS) publicName(ctx context.Context, ip string) (name string, fresh bool) {
	parsed := net.ParseIP(ip)
	if parsed == nil || !parsed.IsGlobalUnicast() || parsed.IsPrivate() {
		return "", false
	}
	key := "pub:" + ip
	now := time.Now()
	r.mu.Lock()
	if e, ok := r.cache[key]; ok && now.Before(e.till) {
		r.mu.Unlock()
		return e.name, false
	}
	r.mu.Unlock()
	lookup := r.lookup
	if lookup == nil {
		lookup = resolverFor(os.Getenv("OPENMANAGE_DNS_SERVER")).LookupAddr
	}
	lctx, cancel := context.WithTimeout(ctx, rdnsTimeout)
	defer cancel()
	if ptrs, err := lookup(lctx, ip); err == nil && len(ptrs) > 0 {
		n := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(ptrs[0]), "."))
		if len(n) <= 253 && dnsNamePattern.MatchString(n) {
			name = n
		}
	}
	ttl := rdnsMissTTL
	if name != "" {
		ttl = rdnsHitTTL
	}
	r.mu.Lock()
	if r.cache == nil || len(r.cache) >= rdnsCacheLimit {
		r.cache = map[string]rdnsEntry{}
	}
	r.cache[key] = rdnsEntry{name: name, till: now.Add(ttl)}
	r.mu.Unlock()
	return name, true
}

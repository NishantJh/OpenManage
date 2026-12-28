package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

// The popular DNS servers. A copy ships with OpenManage; at most once a month, when someone
// runs the speed test, a newer copy is fetched from the project's repository.

//go:embed dns_servers.json
var embeddedDNSList []byte

const (
	dnsListURL    = "https://raw.githubusercontent.com/NishantJh/OpenManage/main/cmd/openmanage/dns_servers.json"
	dnsListMaxAge = "30 days"
	dnsListLimit  = 100
)

type dnsList struct {
	Updated string      `json:"updated"`
	Servers []dnsServer `json:"servers"`
}

func publicIP(s string) bool {
	ip := net.ParseIP(s)
	return ip != nil && ip.IsGlobalUnicast() && !ip.IsPrivate()
}

// parseDNSList accepts only a dated list of public servers, so a bad download cannot point
// the test at something on the local network.
func parseDNSList(raw []byte) (dnsList, error) {
	bad := errors.New("DNS server list is not valid")
	var l dnsList
	if json.Unmarshal(raw, &l) != nil || len(l.Servers) == 0 || len(l.Servers) > dnsListLimit {
		return dnsList{}, bad
	}
	if _, err := time.Parse(time.DateOnly, l.Updated); err != nil {
		return dnsList{}, bad
	}
	for _, s := range l.Servers {
		proto, target, err := parseDNSAddress(s.Address)
		if err != nil || proto != s.Protocol || s.Name == "" || len(s.Name) > 60 || (s.IP != "" && !publicIP(s.IP)) {
			return dnsList{}, bad
		}
		var host string
		if proto == dnsHTTPS {
			u, _ := url.Parse(target)
			host = u.Hostname()
		} else {
			host, _, _ = net.SplitHostPort(target)
		}
		if net.ParseIP(host) != nil && !publicIP(host) {
			return dnsList{}, bad
		}
	}
	return l, nil
}

// popularDNSList is the newer of the shipped list and the downloaded one.
func (a *app) popularDNSList(ctx context.Context) dnsList {
	list, _ := parseDNSList(embeddedDNSList)
	var raw []byte
	if err := a.db.QueryRow(ctx, "SELECT published FROM dns_test_servers WHERE published IS NOT NULL").Scan(&raw); err == nil {
		if got, err := parseDNSList(raw); err == nil && got.Updated > list.Updated {
			return got
		}
	}
	return list
}

// refreshDNSList tries the download when the last try is a month old. A failure keeps the
// list in use and waits for the next month.
func (a *app) refreshDNSList(ctx context.Context) {
	tag, err := a.db.Exec(ctx, `INSERT INTO dns_test_servers (id, checked_at) VALUES (TRUE, NOW())
		ON CONFLICT (id) DO UPDATE SET checked_at=NOW()
		WHERE dns_test_servers.checked_at IS NULL OR dns_test_servers.checked_at < NOW() - INTERVAL '`+dnsListMaxAge+`'`)
	if err != nil || tag.RowsAffected() == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dnsListURL, nil)
	if err != nil {
		return
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil || res.StatusCode != http.StatusOK {
		return
	}
	if _, err := parseDNSList(raw); err != nil {
		return
	}
	_, _ = a.db.Exec(ctx, "UPDATE dns_test_servers SET published=$1", raw)
}

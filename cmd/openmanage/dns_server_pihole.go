package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// readPiholeLog signs in to Pi-hole 6+ (its password or an app password; no user name), reads
// the DNS server log and signs out again, because Pi-hole has a limited number of sessions.
// Pi-hole keeps only the newest few hundred lines there.
func readPiholeLog(ctx context.Context, base, password string) (dnsNames, error) {
	body, err := json.Marshal(map[string]string{"password": password})
	if err != nil {
		return dnsNames{}, errDNSServerReach
	}
	var auth struct {
		Session *struct {
			Valid bool   `json:"valid"`
			SID   string `json:"sid"`
		} `json:"session"`
	}
	raw, status, err := piholeCall(ctx, http.MethodPost, base+"/api/auth", "", body)
	switch {
	case err != nil:
		return dnsNames{}, errDNSServerReach
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return dnsNames{}, errDNSServerLogin
	case status != http.StatusOK || json.Unmarshal(raw, &auth) != nil || auth.Session == nil:
		return dnsNames{}, errDNSServerReply
	case !auth.Session.Valid:
		return dnsNames{}, errDNSServerLogin
	}
	sid := auth.Session.SID // empty when Pi-hole has no password
	if sid != "" {
		defer func() {
			_, _, _ = piholeCall(context.WithoutCancel(ctx), http.MethodDelete, base+"/api/auth", sid, nil)
		}()
	}
	raw, status, err = piholeCall(ctx, http.MethodGet, base+"/api/logs/dnsmasq", sid, nil)
	if err != nil || status != http.StatusOK {
		return dnsNames{}, errDNSServerReply
	}
	return parsePiholeLog(raw)
}

func piholeCall(ctx context.Context, method, url, sid string, body []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	if sid != "" {
		req.Header.Set("sid", sid)
	}
	res, err := dnsServerClient().Do(req) // #nosec G704 -- admin-set address, dialer refuses public hosts
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, dnsServerBodyCap))
	return raw, res.StatusCode, err
}

// parsePiholeLog reads dnsmasq's lines, oldest first: "query[A] NAME from CLIENT", then
// "reply|cached NAME is ADDRESS". After "NAME is <CNAME>" the next addresses belong to NAME.
func parsePiholeLog(raw []byte) (dnsNames, error) {
	var log struct {
		Log *[]struct {
			Message string `json:"message"`
		} `json:"log"`
	}
	if err := json.Unmarshal(raw, &log); err != nil || log.Log == nil {
		return dnsNames{}, errDNSServerReply
	}
	asked := map[string]map[string]bool{} // name -> devices that asked for it
	type answer struct{ name, addr string }
	var answers []answer
	alias := ""
	for _, l := range *log.Log {
		f := strings.Fields(l.Message)
		if len(f) != 4 {
			alias = ""
			continue
		}
		switch {
		case (f[0] == "query[A]" || f[0] == "query[AAAA]") && f[2] == "from":
			if asked[f[1]] == nil {
				asked[f[1]] = map[string]bool{}
			}
			asked[f[1]][f[3]] = true
			alias = ""
		// "config" and a hosts file path are local DNS records.
		case f[2] == "is" && (f[0] == "reply" || f[0] == "cached" || f[0] == "cached-stale" || f[0] == "config" || strings.HasPrefix(f[0], "/")):
			if f[3] == "<CNAME>" {
				if alias == "" {
					alias = f[1]
				}
				continue
			}
			name := f[1]
			if alias != "" {
				name = alias
			}
			answers = append(answers, answer{name, f[3]})
		default:
			alias = ""
		}
	}
	n := dnsNames{byClient: map[string]string{}, any: map[string]string{}}
	for i := len(answers) - 1; i >= 0; i-- { // newest wins
		a := answers[i]
		if len(asked[a.name]) == 0 { // the question has already left the log
			n.add("", a.name, []string{a.addr})
		}
		for client := range asked[a.name] {
			n.add(client, a.name, []string{a.addr})
		}
	}
	return n, nil
}

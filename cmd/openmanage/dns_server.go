package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// Optional read-only use of the network's DNS server (AdGuard Home) for site names. Devices
// that ask it directly never appear in the router's DNS log. The query log is read only when
// an administrator opens Live connections, held in memory for that answer and not stored.
// Pi-hole is not supported: its query log does not record the addresses in the answers.

const (
	dnsServerAAD        = "openmanage:dns-server:v1"
	dnsServerTimeout    = 5 * time.Second
	dnsServerQueryLimit = "2000"
	dnsServerBodyCap    = 8 << 20
)

var (
	errDNSServerLogin = errors.New("the DNS server refused the user name or password")
	errDNSServerReply = errors.New("the address did not answer like AdGuard Home")
	errDNSServerReach = errors.New("could not reach the DNS server; it must be on your home network")
)

// dnsNames holds looked-up names by address, per asking device and across all devices.
type dnsNames struct {
	byClient map[string]string // client + " " + address
	any      map[string]string // address; "" when devices disagree
}

// name is what this device looked up for the address, or what every other device agrees on.
func (n dnsNames) name(client, ip string) string {
	if v := n.byClient[client+" "+ip]; v != "" {
		return v
	}
	return n.any[ip]
}

// parseQueryLog reads an AdGuard Home query log, newest first.
func parseQueryLog(raw []byte) (dnsNames, error) {
	var log struct {
		Data *[]struct {
			Client   string `json:"client"`
			Question struct {
				Name string `json:"name"`
			} `json:"question"`
			Answer []struct {
				Type  string `json:"type"`
				Value string `json:"value"`
			} `json:"answer"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &log); err != nil || log.Data == nil {
		return dnsNames{}, errDNSServerReply
	}
	n := dnsNames{byClient: map[string]string{}, any: map[string]string{}}
	for _, q := range *log.Data {
		name := strings.ToLower(strings.TrimSuffix(q.Question.Name, "."))
		if len(name) > 253 || !dnsNamePattern.MatchString(name) {
			continue
		}
		client := q.Client
		if ip := net.ParseIP(client); ip != nil {
			client = ip.String()
		}
		for _, a := range q.Answer {
			ip := net.ParseIP(a.Value)
			if (a.Type != "A" && a.Type != "AAAA") || ip == nil || ip.IsUnspecified() {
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
	return n, nil
}

// cleanDNSServerURL accepts http(s)://host[:port][/path] without credentials or query.
func cleanDNSServerURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(raw) > 300 {
		return "", false
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), true
}

// dnsServerClient only connects to private or loopback addresses, so the saved login cannot
// be sent to the Internet, and follows no redirects.
func dnsServerClient() *http.Client {
	dialer := &net.Dialer{Timeout: dnsServerTimeout, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if ip := net.ParseIP(host); err != nil || ip == nil || (!ip.IsPrivate() && !ip.IsLoopback()) {
			return errDNSServerReach
		}
		return nil
	}}
	return &http.Client{
		Timeout:       dnsServerTimeout,
		Transport:     &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func readQueryLog(ctx context.Context, base, username, password string) (dnsNames, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/control/querylog?limit="+dnsServerQueryLimit, nil)
	if err != nil {
		return dnsNames{}, errDNSServerReach
	}
	if username != "" || password != "" {
		req.SetBasicAuth(username, password)
	}
	res, err := dnsServerClient().Do(req) // #nosec G704 -- admin-set address, dialer refuses public hosts
	if err != nil {
		return dnsNames{}, errDNSServerReach
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return dnsNames{}, errDNSServerLogin
	default:
		return dnsNames{}, errDNSServerReply
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, dnsServerBodyCap))
	if err != nil {
		return dnsNames{}, errDNSServerReply
	}
	return parseQueryLog(raw)
}

type dnsServerView struct {
	Configured bool   `json:"configured"`
	URL        string `json:"url"`
	Username   string `json:"username"`
	// Names is how many addresses the query log named at the last save.
	Names int `json:"names,omitempty"`
}

func (a *app) loadDNSServer(ctx context.Context) (view dnsServerView, sealed []byte, err error) {
	err = a.db.QueryRow(ctx, `SELECT url, username, password_ciphertext FROM dns_server_settings WHERE id`).
		Scan(&view.URL, &view.Username, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return view, nil, nil
	}
	view.Configured = err == nil
	return view, sealed, err
}

func openDNSPassword(sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", nil
	}
	key, err := encryptionKey()
	if err != nil {
		return "", err
	}
	plain, err := openSecret(key, sealed, dnsServerAAD)
	return string(plain), err
}

// dnsServerNames reads the saved DNS server's query log; configured is false without one.
func (a *app) dnsServerNames(ctx context.Context) (names dnsNames, configured bool, err error) {
	if a.db == nil {
		return dnsNames{}, false, nil
	}
	view, sealed, err := a.loadDNSServer(ctx)
	if err != nil || !view.Configured {
		return dnsNames{}, false, nil
	}
	password, err := openDNSPassword(sealed)
	if err != nil {
		return dnsNames{}, true, errors.New("the saved password cannot be read; save it again")
	}
	names, err = readQueryLog(ctx, view.URL, view.Username, password)
	return names, true, err
}

func (a *app) getDNSServer(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_dns_server") {
		return
	}
	view, _, err := a.loadDNSServer(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the DNS server settings")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// putDNSServer tests the connection, then saves. An empty address removes it.
func (a *app) putDNSServer(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "update_dns_server") {
		return
	}
	var in struct {
		URL      string `json:"url"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSONBody(w, r, 4096, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	user := currentUser(r)
	ctx := r.Context()
	view := dnsServerView{}
	var sealed []byte
	if strings.TrimSpace(in.URL) != "" {
		base, ok := cleanDNSServerURL(in.URL)
		if !ok {
			writeError(w, http.StatusBadRequest, "enter an address like http://192.168.1.1:3000")
			return
		}
		if len(in.Username) > 128 || len(in.Password) > 256 || strings.ContainsFunc(in.Username+in.Password, unicode.IsControl) {
			writeError(w, http.StatusBadRequest, "the user name or password is not valid")
			return
		}
		old, oldSealed, err := a.loadDNSServer(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not save the DNS server")
			return
		}
		// A stored password is reused only for the same address and user, never sent elsewhere.
		password := in.Password
		if password == "" && old.URL == base && old.Username == in.Username {
			if password, err = openDNSPassword(oldSealed); err != nil {
				writeError(w, http.StatusBadRequest, "type the password again")
				return
			}
		}
		names, err := readQueryLog(ctx, base, in.Username, password)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if password != "" {
			key, err := encryptionKey()
			if err == nil {
				sealed, err = sealSecret(key, []byte(password), dnsServerAAD)
			}
			if err != nil {
				writeError(w, http.StatusServiceUnavailable, "the server encryption key is not configured")
				return
			}
		}
		view = dnsServerView{Configured: true, URL: base, Username: in.Username, Names: len(names.any)}
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the DNS server")
		return
	}
	defer tx.Rollback(ctx)
	if view.Configured {
		_, err = tx.Exec(ctx, `INSERT INTO dns_server_settings (url, username, password_ciphertext) VALUES ($1,$2,$3)
			ON CONFLICT (id) DO UPDATE SET url=$1, username=$2, password_ciphertext=$3, updated_at=NOW()`,
			view.URL, view.Username, sealed)
	} else {
		_, err = tx.Exec(ctx, `DELETE FROM dns_server_settings`)
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "dns_server.update", "dns_server", "settings", map[string]any{"configured": view.Configured})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the DNS server")
		return
	}
	a.flowsCache.set("", usageFlowsView{}, time.Time{})
	writeJSON(w, http.StatusOK, view)
}

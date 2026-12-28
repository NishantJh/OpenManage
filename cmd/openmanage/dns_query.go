package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/quic-go/quic-go"
	"golang.org/x/net/dns/dnsmessage"
)

// DNS client for the speed test and the hijack check. It speaks plain DNS (UDP), DNS over
// HTTPS, TLS (RFC 7858) and QUIC (RFC 9250) from the OpenManage server.

const (
	dnsPlain = "plain"
	dnsHTTPS = "https"
	dnsTLS   = "tls"
	dnsQUIC  = "quic"

	dnsQueryTimeout   = 2 * time.Second
	dnsConnectTimeout = 3 * time.Second
	dnsMaxMessage     = 4096
)

type dnsServer struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Address  string `json:"address"`
	// IP is the address to connect to, so reaching the server does not depend on the DNS
	// setup under test.
	IP string `json:"ip,omitempty"`
}

var errDNSAddress = errors.New("enter an IP address or host name, or start with https://, tls:// or quic://")

// parseDNSAddress reads the address forms AdGuard Home also uses and returns the protocol
// and the dial target (host:port, or the URL for HTTPS).
func parseDNSAddress(raw string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 200 {
		return "", "", errDNSAddress
	}
	proto, port := dnsPlain, "53"
	switch {
	case strings.HasPrefix(raw, "https://"):
		u, err := url.Parse(raw)
		if err != nil || u.User != nil || u.Fragment != "" || !validDNSHost(u.Hostname()) {
			return "", "", errDNSAddress
		}
		return dnsHTTPS, u.String(), nil
	case strings.HasPrefix(raw, "tls://"):
		proto, port, raw = dnsTLS, "853", strings.TrimPrefix(raw, "tls://")
	case strings.HasPrefix(raw, "quic://"):
		proto, port, raw = dnsQUIC, "853", strings.TrimPrefix(raw, "quic://")
	}
	host := raw
	if h, p, err := net.SplitHostPort(raw); err == nil {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", "", errDNSAddress
		}
		host, port = h, p
	}
	if !validDNSHost(host) {
		return "", "", errDNSAddress
	}
	return proto, net.JoinHostPort(host, port), nil
}

func validDNSHost(h string) bool {
	if net.ParseIP(h) != nil {
		return true
	}
	return validToolTarget(h) && !strings.Contains(h, ":")
}

// dnsConn is one open path to a server. Encrypted protocols keep their connection, as
// real clients do, so a query time does not include the handshake.
type dnsConn struct {
	exchange func(ctx context.Context, msg []byte) ([]byte, error)
	close    func()
}

// bootstrapResolver finds a server's own address through public resolvers, not the local one.
var bootstrapResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
	return (&net.Dialer{Timeout: dnsQueryTimeout}).DialContext(ctx, network, "9.9.9.9:53")
}}

// dialAddress swaps a host name for an address: the listed one, else a public lookup, else
// the name as it is (the system resolver then finds it).
func dialAddress(ctx context.Context, host, port, ip string) string {
	if ip == "" && net.ParseIP(host) == nil {
		if ips, err := bootstrapResolver.LookupIP(ctx, "ip4", host); err == nil && len(ips) > 0 {
			ip = ips[0].String()
		}
	}
	if ip == "" {
		ip = host
	}
	return net.JoinHostPort(ip, port)
}

// dialDNS opens a path to a server. ip, when set, is where to connect.
func dialDNS(ctx context.Context, proto, target, ip string, tlsBase *tls.Config) (*dnsConn, error) {
	ctx, cancel := context.WithTimeout(ctx, dnsConnectTimeout)
	defer cancel()
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if tlsBase != nil {
		cfg = tlsBase.Clone()
	}
	address := target
	if proto != dnsHTTPS {
		host, port, err := net.SplitHostPort(target)
		if err != nil {
			return nil, errDNSAddress
		}
		cfg.ServerName = host
		address = dialAddress(ctx, host, port, ip)
	}
	switch proto {
	case dnsPlain:
		c, err := (&net.Dialer{}).DialContext(ctx, "udp", address)
		if err != nil {
			return nil, err
		}
		return &dnsConn{close: func() { _ = c.Close() }, exchange: func(ctx context.Context, msg []byte) ([]byte, error) {
			setDeadline(ctx, c)
			if _, err := c.Write(msg); err != nil {
				return nil, err
			}
			buf := make([]byte, dnsMaxMessage)
			for {
				n, err := c.Read(buf)
				if err != nil {
					return nil, err
				}
				// Skip a late answer to an earlier query on this socket.
				if n >= 2 && bytes.Equal(buf[:2], msg[:2]) {
					return buf[:n], nil
				}
			}
		}}, nil
	case dnsTLS:
		c, err := (&tls.Dialer{Config: cfg}).DialContext(ctx, "tcp", address)
		if err != nil {
			return nil, err
		}
		return &dnsConn{close: func() { _ = c.Close() }, exchange: func(ctx context.Context, msg []byte) ([]byte, error) {
			setDeadline(ctx, c)
			if _, err := c.Write(framed(msg)); err != nil {
				return nil, err
			}
			return readFramed(c)
		}}, nil
	case dnsQUIC:
		cfg.MinVersion, cfg.NextProtos = tls.VersionTLS13, []string{"doq"}
		c, err := quic.DialAddr(ctx, address, cfg, &quic.Config{HandshakeIdleTimeout: dnsConnectTimeout})
		if err != nil {
			return nil, err
		}
		return &dnsConn{close: func() { _ = c.CloseWithError(0, "") }, exchange: func(ctx context.Context, msg []byte) ([]byte, error) {
			stream, err := c.OpenStreamSync(ctx)
			if err != nil {
				return nil, err
			}
			defer stream.CancelRead(0)
			setDeadline(ctx, stream)
			msg = bytes.Clone(msg)
			msg[0], msg[1] = 0, 0 // RFC 9250: the message ID is zero.
			if _, err := stream.Write(framed(msg)); err != nil {
				return nil, err
			}
			if err := stream.Close(); err != nil {
				return nil, err
			}
			return readFramed(stream)
		}}, nil
	case dnsHTTPS:
		transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, ForceAttemptHTTP2: true}
		if tlsBase != nil {
			transport.TLSClientConfig = tlsBase.Clone()
		}
		transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			return (&net.Dialer{Timeout: dnsConnectTimeout}).DialContext(ctx, network, dialAddress(ctx, host, port, ip))
		}
		client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
		return &dnsConn{close: transport.CloseIdleConnections, exchange: func(ctx context.Context, msg []byte) ([]byte, error) {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(msg))
			if err != nil {
				return nil, err
			}
			req.Header.Set("Content-Type", "application/dns-message")
			req.Header.Set("Accept", "application/dns-message")
			res, err := client.Do(req)
			if err != nil {
				return nil, err
			}
			defer res.Body.Close()
			if res.StatusCode != http.StatusOK {
				return nil, errors.New("server returned HTTP " + strconv.Itoa(res.StatusCode))
			}
			return io.ReadAll(io.LimitReader(res.Body, dnsMaxMessage))
		}}, nil
	}
	return nil, errDNSAddress
}

func setDeadline(ctx context.Context, c interface{ SetDeadline(time.Time) error }) {
	if d, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(d)
	}
}

func framed(msg []byte) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(msg))), msg...)
}

func readFramed(r io.Reader) ([]byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(head[:]))
	if n > dnsMaxMessage {
		return nil, errors.New("answer is too long")
	}
	buf := make([]byte, n)
	_, err := io.ReadFull(r, buf)
	return buf, err
}

// query asks one question. Any answer, including "no such name", is a successful reply.
func (c *dnsConn) query(ctx context.Context, name string, qtype dnsmessage.Type, class dnsmessage.Class) (dnsmessage.Message, error) {
	var out dnsmessage.Message
	qname, err := dnsmessage.NewName(strings.TrimSuffix(name, ".") + ".")
	if err != nil {
		return out, err
	}
	var id [2]byte
	_, _ = rand.Read(id[:])
	msg, err := (&dnsmessage.Message{
		Header:    dnsmessage.Header{ID: binary.BigEndian.Uint16(id[:]), RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: qname, Type: qtype, Class: class}},
	}).Pack()
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(ctx, dnsQueryTimeout)
	defer cancel()
	raw, err := c.exchange(ctx, msg)
	if err != nil {
		return out, err
	}
	// A truncated UDP answer still has a valid header, which is all a timing needs.
	var p dnsmessage.Parser
	header, err := p.Start(raw)
	if err != nil || !header.Response {
		return out, errors.New("not a DNS answer")
	}
	if header.Truncated {
		out.Header = header
		return out, nil
	}
	err = out.Unpack(raw)
	return out, err
}

// dnsProbe holds what the check needs from the network, so tests can replace it.
type dnsProbe struct {
	// ask sends one question to a server address.
	ask func(ctx context.Context, address, name string, qtype dnsmessage.Type, class dnsmessage.Class) (dnsmessage.Message, error)
	// owner names the organisation that holds a public address, or "".
	owner func(ip string) string
}

func liveDNSProbe() dnsProbe {
	return dnsProbe{owner: asnLookup, ask: func(ctx context.Context, address, name string, qtype dnsmessage.Type, class dnsmessage.Class) (dnsmessage.Message, error) {
		proto, target, err := parseDNSAddress(address)
		if err != nil {
			return dnsmessage.Message{}, err
		}
		conn, err := dialDNS(ctx, proto, target, "", nil)
		if err != nil {
			return dnsmessage.Message{}, err
		}
		defer conn.close()
		return conn.query(ctx, name, qtype, class)
	}}
}

// Addresses reserved for documentation (RFC 5737): no DNS server can live there, so an
// answer from one was made by something on the way. Two ranges, in case a host uses one.
var dnsNobodyAddresses = []string{"192.0.2.1:53", "198.51.100.1:53"}

func (p dnsProbe) intercepted(ctx context.Context) bool {
	for _, address := range dnsNobodyAddresses {
		if _, err := p.ask(ctx, address, "example.com", dnsmessage.TypeA, dnsmessage.ClassINET); err == nil {
			return true
		}
	}
	return false
}

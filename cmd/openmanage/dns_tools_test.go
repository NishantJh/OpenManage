package main

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func TestParseDNSAddress(t *testing.T) {
	for in, want := range map[string]string{
		"1.1.1.1":                      "plain 1.1.1.1:53",
		"192.168.1.5:5353":             "plain 192.168.1.5:5353",
		"2606:4700:4700::1111":         "plain [2606:4700:4700::1111]:53",
		"tls://dns.google":             "tls dns.google:853",
		"quic://dns.adguard-dns.com":   "quic dns.adguard-dns.com:853",
		"https://dns.google/dns-query": "https https://dns.google/dns-query",
	} {
		proto, target, err := parseDNSAddress(in)
		if err != nil || proto+" "+target != want {
			t.Errorf("%q = %q %q %v, want %q", in, proto, target, err, want)
		}
	}
	for _, bad := range []string{"", "a b", "http://dns.google", "tls://", "https://user:p@dns.google/q", "1.1.1.1:99999", "$(reboot)"} {
		if _, _, err := parseDNSAddress(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// fakeAnswer answers every A question with 10.0.0.1.
func fakeAnswer(q []byte) []byte {
	var m dnsmessage.Message
	if m.Unpack(q) != nil || len(m.Questions) == 0 {
		return nil
	}
	m.Response = true
	m.Answers = []dnsmessage.Resource{{
		Header: dnsmessage.ResourceHeader{Name: m.Questions[0].Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
		Body:   &dnsmessage.AResource{A: [4]byte{10, 0, 0, 1}},
	}}
	out, _ := m.Pack()
	return out
}

func TestMeasureDNS(t *testing.T) {
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := udp.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = udp.WriteTo(fakeAnswer(buf[:n]), from)
		}
	}()
	web := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 512)
		n, _ := r.Body.Read(buf)
		_, _ = w.Write(fakeAnswer(buf[:n]))
	}))
	defer web.Close()
	trust := web.Client().Transport.(*http.Transport).TLSClientConfig
	dot, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: web.TLS.Certificates})
	if err != nil {
		t.Fatal(err)
	}
	defer dot.Close()
	go func() {
		for {
			c, err := dot.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				for {
					q, err := readFramed(c)
					if err != nil {
						return
					}
					_, _ = c.Write(framed(fakeAnswer(q)))
				}
			}()
		}
	}()
	for _, address := range []string{udp.LocalAddr().String(), web.URL + "/dns-query", "tls://" + dot.Addr().String()} {
		got := measureDNS(context.Background(), dnsServer{Name: "fake", Address: address}, trust)
		if got.Answered != len(dnsSpeedNames) || got.MedianMS == nil || got.Error != "" {
			t.Errorf("%s: %+v", address, got)
		}
	}
	// An untrusted certificate is a failure with a reason, never a time.
	got := measureDNS(context.Background(), dnsServer{Address: "tls://" + dot.Addr().String()}, nil)
	if got.MedianMS != nil || !strings.Contains(got.Error, "certificate") {
		t.Errorf("untrusted: %+v", got)
	}
}

func TestParseUpstreamDNS(t *testing.T) {
	got := parseUpstreamDNS("49.45.0.1\n49.45.0.1\nfe80::1\n127.0.0.1\n2405:200:800::1\n8.8.8.8\n")
	if strings.Join(got, ",") != "49.45.0.1,2405:200:800::1" {
		t.Error(got)
	}
}

func TestPublishedDNSList(t *testing.T) {
	list, err := parseDNSList(embeddedDNSList)
	if err != nil || len(list.Servers) < 40 {
		t.Fatalf("shipped list: %d %v", len(list.Servers), err)
	}
	for _, bad := range []string{
		`{"updated":"2027-01-01","servers":[]}`,
		`{"updated":"soon","servers":[{"name":"a","protocol":"plain","address":"1.1.1.1"}]}`,
		`{"updated":"2027-01-01","servers":[{"name":"a","protocol":"plain","address":"192.168.1.1"}]}`,
		`{"updated":"2027-01-01","servers":[{"name":"a","protocol":"tls","address":"1.1.1.1"}]}`,
		`{"updated":"2027-01-01","servers":[{"name":"a","protocol":"tls","address":"tls://x.example","ip":"127.0.0.1"}]}`,
	} {
		if _, err := parseDNSList([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestMeasureDNSRefusalIsNotAnAnswer(t *testing.T) {
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := udp.ReadFrom(buf)
			if err != nil {
				return
			}
			buf[2], buf[3] = 0x81, 0x85 // response, REFUSED
			_, _ = udp.WriteTo(buf[:n], from)
		}
	}()
	got := measureDNS(context.Background(), dnsServer{Address: udp.LocalAddr().String()}, nil)
	if got.Answered != 0 || got.MedianMS != nil || !strings.Contains(got.Error, "refused") {
		t.Errorf("%+v", got)
	}
}

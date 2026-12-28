package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Lines in the form Pi-hole 6.7 (FTL 6.9.1) writes them.
const testPiholeLog = `{"log":[
 {"message":"query[A] nas.lan.test from 192.168.1.10"},
 {"message":"/etc/pihole/hosts/custom.list nas.lan.test is 10.1.2.3"},
 {"message":"query[A] www.example.com from 192.168.1.11"},
 {"message":"forwarded www.example.com to 9.9.9.9"},
 {"message":"reply www.example.com is <CNAME>"},
 {"message":"reply edge.cdn.net is 203.0.113.5"},
 {"message":"query[A] ads.example from 192.168.1.10"},
 {"message":"gravity blocked ads.example is 0.0.0.0"},
 {"message":"query[AAAA] v6.example.com from 192.168.1.10"},
 {"message":"cached v6.example.com is 2001:db8::1"},
 {"message":"reply gone.example.com is 203.0.113.9"}
],"nextID":11}`

func TestPiholeLogNames(t *testing.T) {
	signedOut := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/auth" && r.Method == http.MethodPost:
			if b, _ := io.ReadAll(r.Body); !strings.Contains(string(b), `"test-pass"`) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"session":{"valid":true,"sid":"s1"}}`))
		case r.URL.Path == "/api/auth" && r.Method == http.MethodDelete:
			signedOut = r.Header.Get("sid") == "s1"
		case r.URL.Path == "/api/logs/dnsmasq" && r.Header.Get("sid") == "s1":
			_, _ = w.Write([]byte(testPiholeLog))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	names, err := readQueryLog(context.Background(), srv.URL, "", "test-pass")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ client, ip, want string }{
		{"192.168.1.10", "10.1.2.3", "nas.lan.test"},
		{"192.168.1.11", "203.0.113.5", "www.example.com"},
		{"192.168.1.10", "2001:db8::1", "v6.example.com"},
		{"192.168.1.10", "203.0.113.9", "gone.example.com"},
		{"192.168.1.10", "0.0.0.0", ""},
	} {
		if got := names.name(c.client, c.ip); got != c.want {
			t.Errorf("name(%s, %s) = %q, want %q", c.client, c.ip, got, c.want)
		}
	}
	if !signedOut {
		t.Error("session was not closed")
	}
	if _, err := readQueryLog(context.Background(), srv.URL, "", "wrong"); err != errDNSServerLogin {
		t.Errorf("wrong password: %v", err)
	}
}

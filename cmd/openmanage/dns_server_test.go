package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

const testQueryLog = `{"data":[
 {"client":"192.168.1.10","question":{"name":"video.example.com","type":"A"},"answer":[{"type":"CNAME","value":"edge.cdn.net"},{"type":"A","value":"203.0.113.5"}]},
 {"client":"192.168.1.11","question":{"name":"chat.example.org","type":"A"},"answer":[{"type":"A","value":"203.0.113.5"}]},
 {"client":"192.168.1.10","question":{"name":"older.example.net","type":"A"},"answer":[{"type":"A","value":"203.0.113.5"},{"type":"A","value":"203.0.113.9"}]},
 {"client":"192.168.1.10","question":{"name":"v6.example.com","type":"AAAA"},"answer":[{"type":"AAAA","value":"2001:db8:0:0:0:0:0:1"}]},
 {"client":"192.168.1.10","question":{"name":"<bad>","type":"A"},"answer":[{"type":"A","value":"203.0.113.7"}]}
]}`

// Names are per device; the newest answer wins; a device that never asked gets a name only
// when every device that did agrees.
func TestQueryLogNames(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "admin" || p != "test-pass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/control/querylog" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(testQueryLog))
	}))
	defer srv.Close()
	names, err := readQueryLog(context.Background(), srv.URL, "admin", "test-pass")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ client, ip, want string }{
		{"192.168.1.10", "203.0.113.5", "video.example.com"},
		{"192.168.1.11", "203.0.113.5", "chat.example.org"},
		{"192.168.1.12", "203.0.113.5", ""},
		{"192.168.1.12", "203.0.113.9", "older.example.net"},
		{"192.168.1.10", "2001:db8::1", "v6.example.com"},
		{"192.168.1.10", "203.0.113.7", ""},
	} {
		if got := names.name(c.client, c.ip); got != c.want {
			t.Errorf("name(%s, %s) = %q, want %q", c.client, c.ip, got, c.want)
		}
	}
	if _, err := readQueryLog(context.Background(), srv.URL, "admin", "wrong"); err != errDNSServerLogin {
		t.Errorf("wrong password: %v", err)
	}
}

// The saved login must only ever go to a server on the home network.
func TestDNSServerURL(t *testing.T) {
	for in, ok := range map[string]bool{
		"http://192.168.1.1:3000": true, "https://adguard.lan/": true,
		"ftp://192.168.1.1": false, "http://user:pw@192.168.1.1": false, "": false, "192.168.1.1:3000": false,
	} {
		if _, got := cleanDNSServerURL(in); got != ok {
			t.Errorf("cleanDNSServerURL(%q) ok = %v", in, got)
		}
	}
	if _, err := readQueryLog(context.Background(), "http://8.8.8.8", "a", "b"); err == nil {
		t.Error("public address must be refused")
	}
}

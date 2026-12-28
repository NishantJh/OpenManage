package main

import (
	"os"
	"testing"
)

// Lines written by a real AdGuard Home (testdata), newest last.
func TestParseQueryLogFile(t *testing.T) {
	raw, err := os.ReadFile("testdata/adguard-querylog.json")
	if err != nil {
		t.Fatal(err)
	}
	// A cut first line (tail -c) and junk are skipped.
	names := parseQueryLogFile(`:"x","Answer":"zz"}` + "\nnot json\n" + string(raw))
	for _, c := range []struct{ client, ip, want string }{
		{"192.168.1.10", "203.0.113.5", "video.example.com"},
		{"192.168.1.10", "2001:db8::1", "v6.example.com"},
		{"192.168.1.99", "203.0.113.5", "video.example.com"},
	} {
		if got := names.name(c.client, c.ip); got != c.want {
			t.Errorf("name(%s, %s) = %q, want %q", c.client, c.ip, got, c.want)
		}
	}
}

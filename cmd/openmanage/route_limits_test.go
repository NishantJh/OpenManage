package main

import (
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The web app must wait longer than the server does, or it cancels work still running.
func TestWebRequestLimitsOutlastRoutes(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../../web/src/api.ts")
	if err != nil {
		t.Skip("web/src not found")
	}
	limit := func(name string) time.Duration {
		m := regexp.MustCompile(name + `: (\d+) \* 60_000`).FindSubmatch(source)
		if m == nil {
			t.Fatalf("requestLimitMs.%s not found in api.ts", name)
		}
		n, _ := strconv.Atoi(string(m[1]))
		return time.Duration(n) * time.Minute
	}
	read, write, mesh := limit("read"), limit("write"), limit("mesh")
	checked := 0
	a := &app{longRoute: func(pattern string, timeout time.Duration) {
		method, path, _ := strings.Cut(pattern, " ")
		client := write
		switch {
		case path == "/api/update/installer":
			return // a plain browser download, not a fetch
		case method == http.MethodGet:
			client = read
		case strings.HasPrefix(path, "/api/network/mesh/"):
			client = mesh
		}
		checked++
		if client <= timeout+longWriteGrace {
			t.Errorf("%s may take %s but the web app gives up after %s", pattern, timeout, client)
		}
	}}
	registerRoutes(a, func(string, func(http.ResponseWriter, *http.Request)) {})
	if checked < 50 {
		t.Fatalf("only %d slow routes seen", checked)
	}
}

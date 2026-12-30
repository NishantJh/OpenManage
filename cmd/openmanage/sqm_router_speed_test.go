package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseRouterSpeedResult(t *testing.T) {
	out := "host=Cloudflare\ndown_bytes=100000000\ndown_cs=800\ncpu_pct=40\nidle_ms=12\nloaded_ms=30\nup_bytes=12500000\nup_cs=600\nok=1\n"
	res, err := routerSpeedResult(parseRouterSpeed(out), false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Host != "Cloudflare" || int(res.DownMbps) != 100 || int(res.UpMbps) != 16 || res.IdleMs != 12 || res.LoadedMs != 30 {
		t.Fatalf("unexpected result %+v", res)
	}
}

func TestRouterSpeedFailures(t *testing.T) {
	if _, err := routerSpeedResult(parseRouterSpeed("err=nofetch"), false); !errors.Is(err, errRouterNoFetch) {
		t.Fatalf("want nofetch, got %v", err)
	}
	if _, err := routerSpeedResult(parseRouterSpeed("err=nohost"), false); err == nil {
		t.Fatal("nohost must fail")
	}
	if _, err := routerSpeedResult(parseRouterSpeed("host=x\ndown_bytes=1000\ndown_cs=100\nok=1"), false); err != nil {
		t.Fatalf("small but valid result must pass: %v", err)
	}
	if _, err := routerSpeedResult(parseRouterSpeed("host=x\ndown_bytes=1000000\ndown_cs=100\ncpu_pct=97\nok=1"), false); !errors.Is(err, errRouterCPU) {
		t.Fatalf("CPU-bound run must fail closed, got %v", err)
	}
	if _, err := routerSpeedResult(parseRouterSpeed(""), false); err == nil {
		t.Fatal("empty output must fail")
	}
}

func TestRouterDownURLCapsCloudflare(t *testing.T) {
	if u := speedTestHosts[0].routerDownURL(); !strings.HasSuffix(u, "bytes=25000000") {
		t.Fatalf("Cloudflare must stay at 25 MB, got %s", u)
	}
	if u := speedTestHosts[0].timedURL(2000, 1, time.Minute); !strings.HasSuffix(u, "bytes=25000000") {
		t.Fatalf("timed URL must cap at 25 MB, got %s", u)
	}
}

func TestRouterSpeedScriptIsFixed(t *testing.T) {
	s := routerSpeedScript(speedTestHosts)
	if strings.Contains(s, "@@") {
		t.Fatal("placeholder left in script")
	}
	for _, h := range speedTestHosts {
		if !strings.Contains(s, h.Name+"|") {
			t.Fatalf("host %s missing", h.Name)
		}
	}
}

// TestRouterSpeedScriptRuns runs the script with a stub uclient-fetch (curl) against a local
// server and the loopback counters, to check the control flow: streams start, the byte
// counters give a speed, upload runs, and no stream outlives the script.
func TestRouterSpeedScriptRuns(t *testing.T) {
	if testing.Short() {
		t.Skip("takes ~20 s")
	}
	for _, tool := range []string{"sh", "curl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	if _, err := os.Stat("/sys/class/net/lo/statistics/rx_bytes"); err != nil {
		t.Skip("no sysfs counters")
	}
	chunk := make([]byte, 1<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = io.Copy(io.Discard, r.Body)
			return
		}
		for i := 0; i < 20; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	stub := "#!/bin/sh\nu=; p=\nfor a in \"$@\"; do case \"$a\" in --post-file=*) p=${a#--post-file=};; -*|/dev/null) ;; *) u=$a;; esac; done\nif [ -n \"$p\" ]; then exec curl -s -o /dev/null --data-binary @\"$p\" \"$u\"; fi\nexec curl -s -o /dev/null \"$u\"\n"
	if err := os.WriteFile(filepath.Join(dir, "uclient-fetch"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	hosts := []speedTestHost{{Name: "Local", Down: srv.URL + "/down", Ping: srv.URL + "/ping", Up: srv.URL + "/up"}}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", routerSpeedScript(hosts))
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	cmd.Stdin = bytes.NewBufferString(`{"iface":"lo","metered":false}` + "\n")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("script failed: %v\n%s", err, out)
	}
	o := parseRouterSpeed(string(out))
	t.Logf("script output:\n%s", out)
	if o.OK != 1 || o.Host != "Local" || o.DownBytes <= 0 || o.DownCS < 700 || o.UpBytes <= 0 {
		t.Fatalf("bad output %+v", o)
	}
	// Only this run's directory: a cancelled earlier run can leave one on a shared /tmp.
	if _, err := os.Stat(fmt.Sprintf("/tmp/om-speed.%d", cmd.Process.Pid)); !os.IsNotExist(err) {
		t.Fatalf("temp dir left behind (%v)", err)
	}
	// Bad interface and metered runs.
	cmd = exec.Command("sh", "-c", routerSpeedScript(hosts))
	cmd.Env = cmd.Environ()
	cmd.Stdin = bytes.NewBufferString(`{"iface":"../etc","metered":false}` + "\n")
	bad, _ := cmd.Output()
	if parseRouterSpeed(string(bad)).Err != "iface" {
		t.Fatalf("bad interface must be refused, got %q", bad)
	}
}

// TestRouterSpeedScriptUploadFailure checks that a failed upload probe is reported as not
// measured, not as a near-zero upload speed. Before the fix, pre() left UM set to the last
// method it tried, so the script ran the measurement with a method that did not work.
func TestRouterSpeedScriptUploadFailure(t *testing.T) {
	if testing.Short() {
		t.Skip("takes ~20 s")
	}
	for _, tool := range []string{"sh", "curl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	if _, err := os.Stat("/sys/class/net/lo/statistics/rx_bytes"); err != nil {
		t.Skip("no sysfs counters")
	}
	chunk := make([]byte, 1<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 20; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	stub := "#!/bin/sh\nu=; p=\nfor a in \"$@\"; do case \"$a\" in --post-file=*) p=${a#--post-file=};; -*|/dev/null) ;; *) u=$a;; esac; done\nif [ -n \"$p\" ]; then exec curl -s -o /dev/null --data-binary @\"$p\" \"$u\"; fi\nexec curl -s -o /dev/null \"$u\"\n"
	if err := os.WriteFile(filepath.Join(dir, "uclient-fetch"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	hosts := []speedTestHost{{Name: "Local", Down: srv.URL + "/down", Ping: srv.URL + "/ping", Up: "https://127.0.0.1:1/up"}}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", routerSpeedScript(hosts))
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	cmd.Stdin = bytes.NewBufferString(`{"iface":"lo","metered":false}` + "\n")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("script failed: %v\n%s", err, out)
	}
	o := parseRouterSpeed(string(out))
	t.Logf("script output:\n%s", out)
	if o.OK != 1 || o.UpErr != "post" || o.UpVia != "" || o.UpBytes != 0 {
		t.Fatalf("failed upload must be reported as not measured, got %+v", o)
	}
}

// TestRouterSpeedScriptFallbackKeepsUpload: the nearest server refuses the test (as under a
// rate limit) and the next one only serves downloads. The upload must still be measured, and
// the skipped server named.
func TestRouterSpeedScriptFallbackKeepsUpload(t *testing.T) {
	if testing.Short() {
		t.Skip("takes ~20 s")
	}
	for _, tool := range []string{"sh", "curl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	if _, err := os.Stat("/sys/class/net/lo/statistics/rx_bytes"); err != nil {
		t.Skip("no sysfs counters")
	}
	chunk := make([]byte, 1<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = io.Copy(io.Discard, r.Body)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/limited") {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		for i := 0; i < 20; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	// uclient-fetch prints "HTTP error N" and fails on a refused request.
	stub := `#!/bin/sh
u=; p=
for a in "$@"; do case "$a" in --post-file=*) p=${a#--post-file=};; -*|/dev/null|8) ;; *) u=$a;; esac; done
if [ -n "$p" ]; then exec curl -s -f -o /dev/null --data-binary @"$p" "$u"; fi
c=$(curl -s -o /dev/null -w '%{http_code}' "$u")
[ "$c" = 200 ] || { echo "HTTP error $c" >&2; exit 8; }
`
	if err := os.WriteFile(filepath.Join(dir, "uclient-fetch"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	// List order decides between hosts with the same ping.
	hosts := []speedTestHost{
		{Name: "Limited", Down: srv.URL + "/limited/down", Ping: srv.URL + "/limited/ping", Up: srv.URL + "/up"},
		{Name: "DownOnly", Down: srv.URL + "/down", Ping: srv.URL + "/ping"},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", routerSpeedScript(hosts))
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	cmd.Stdin = bytes.NewBufferString(`{"iface":"lo","metered":false}` + "\n")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("script failed: %v\n%s", err, out)
	}
	t.Logf("script output:\n%s", out)
	o := parseRouterSpeed(string(out))
	o.CPUPct = 0 // an unthrottled loopback keeps the CPU busy; not what this test checks
	res, err := routerSpeedResult(o, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Host != "DownOnly" || res.UpMbps <= 0 || !strings.Contains(res.Skipped, "Limited: answered 429") {
		t.Fatalf("want upload and the skipped host named, got %+v", res)
	}
}

func TestUploadURLForDownloadOnlyHost(t *testing.T) {
	for _, h := range speedTestHosts {
		if uploadURL(h, speedTestHosts) == "" {
			t.Fatalf("%s must still measure upload", h.Name)
		}
	}
	if uploadURL(speedTestHost{Name: "x"}, nil) != "" {
		t.Fatal("no upload host means no upload")
	}
}

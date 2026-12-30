package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// OB4 SQM offer (docs/one-button-setup.md section 7), dark behind sqmUnlocked. The offer
// measures the internet from the app host, checks the CPU from stored facts, installs the
// two official packages after a visible line, and applies the SQM settings through the
// normal settings batch (preview, backup, 60 s rollback, read-back, audit). "Not now" is a
// user fact. SQM Auto is not part of this slice.

const (
	sqmEntityCPU       = "sqm_cpu"
	sqmEntitySpeed     = "speedtest"
	sqmEntityStats     = "sqm_stats"
	sqmOfferFact       = "sqm_offer"
	sqmPackageScripts  = "sqm-scripts"
	sqmPackageCake     = "kmod-sched-cake"
	sqmDefaultOverhead = 44
)

// sqmProbeOperation reads the CPU, the stored SQM configuration, the service state and the
// tc counters. tc comes with sqm-scripts, so the stats section is empty when it is missing.
var sqmProbeOperation = operation{
	Name: "sqm_probe", Label: "SQM check", Class: operationRead, Roles: rolesAdmin,
	Timeout: healthCheckTimeout, OutputLimit: 16 * 1024, Audit: auditBestEffort,
	command: `echo @@cpu
grep -c '^processor' /proc/cpuinfo 2>/dev/null
grep -m1 'model name' /proc/cpuinfo 2>/dev/null | cut -d: -f2-
echo @@sqm
uci -q show sqm 2>/dev/null
echo @@service
if [ -x /etc/init.d/sqm ]; then /etc/init.d/sqm running && echo running=1 || echo running=0; fi
echo @@load
cut -d' ' -f1 /proc/loadavg 2>/dev/null
echo @@tc
tc -s qdisc show 2>/dev/null
true`,
}

type sqmCPU struct {
	Cores int    `json:"cores"`
	Model string `json:"model"`
}

type sqmProbe struct {
	CPU     sqmCPU
	Load1   float64 // 1-minute load average; -1 when not readable
	Running bool
	Stats   tcStats
}

func parseSQMProbe(out string) sqmProbe {
	sections := splitInventorySections(out)
	p := sqmProbe{Load1: -1}
	if l := sections["load"]; len(l) > 0 {
		if v, err := strconv.ParseFloat(strings.TrimSpace(l[0]), 64); err == nil && v >= 0 {
			p.Load1 = v
		}
	}
	cpu := sections["cpu"]
	if len(cpu) > 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(cpu[0])); err == nil && n > 0 && n <= 256 {
			p.CPU.Cores = n
		}
	}
	if len(cpu) > 1 {
		p.CPU.Model = cleanInventoryField(strings.Join(cpu[1:], " "))
	}
	for _, line := range sections["service"] {
		if strings.TrimSpace(line) == "running=1" {
			p.Running = true
		}
	}
	p.Stats = parseTCStats(strings.Join(sections["tc"], "\n"))
	return p
}

// tcStats is what `tc -s qdisc` reports for one shaped interface. Unknown output leaves
// Known false so nothing bogus is stored.
type tcStats struct {
	Known          bool   `json:"known"`
	Interface      string `json:"interface,omitempty"`
	SentBytes      int64  `json:"sent_bytes"`
	SentPackets    int64  `json:"sent_packets"`
	Dropped        int64  `json:"dropped"`
	Overlimits     int64  `json:"overlimits"`
	Requeues       int64  `json:"requeues"`
	BacklogBytes   int64  `json:"backlog_bytes"`
	BacklogPackets int64  `json:"backlog_packets"`
	PeakDelayMs    int    `json:"peak_delay_ms,omitempty"`
}

// parseTCStats reads the first qdisc block of `tc -s qdisc show`. It accepts the cake,
// fq_codel and htb shapes and ignores lines it does not know.
func parseTCStats(out string) tcStats {
	var s tcStats
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch {
		case f[0] == "qdisc" && len(f) >= 2:
			if s.Interface == "" && len(f) >= 6 {
				// qdisc cake 8001: root refcnt 2 ... (no interface in this line)
			}
			s.Known = true
		case f[0] == "Sent" && len(f) >= 6:
			s.SentBytes, _ = strconv.ParseInt(f[1], 10, 64)
			s.SentPackets, _ = strconv.ParseInt(f[3], 10, 64)
			rest := strings.Join(f[4:], " ")
			s.Dropped = intAfter(rest, "dropped ")
			s.Overlimits = intAfter(rest, "overlimits ")
			s.Requeues = intAfter(rest, "requeues ")
		case f[0] == "backlog" && len(f) >= 3:
			s.BacklogBytes = intAfter(f[1], "")
			s.BacklogPackets = intAfter(f[2], "")
		case strings.HasPrefix(line, "  peak") || strings.HasPrefix(line, " peak"):
			s.PeakDelayMs = int(intAfter(line, "peak "))
		}
	}
	return s
}

// intAfter returns the integer that follows prefix in s, or 0.
func intAfter(s, prefix string) int64 {
	if prefix != "" {
		i := strings.Index(s, prefix)
		if i < 0 {
			return 0
		}
		s = s[i+len(prefix):]
	}
	s = strings.TrimSpace(s)
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	n, _ := strconv.ParseInt(s[:end], 10, 64)
	return n
}

type speedTestResult struct {
	DownMbps float64   `json:"down_mbps"`
	UpMbps   float64   `json:"up_mbps"`
	IdleMs   int       `json:"idle_ms"`
	LoadedMs int       `json:"loaded_ms"`
	Host     string    `json:"host"`
	Metered  bool      `json:"metered"`
	TestedAt time.Time `json:"tested_at"`
	Varies   bool      `json:"varies"`
	// Skipped names the hosts that failed before this one answered, so a fall-back to a far
	// host is visible instead of silent.
	Skipped string `json:"skipped,omitempty"`
	// Shaped is true when SQM was on for the test, so the result reads the capped rate.
	Shaped bool `json:"shaped"`
}

type speedTestHost struct {
	Name string
	Down string // %d is the byte count
	Up   string
	Ping string
	// Files is a ladder of fixed-size download files, smallest first, for hosts that cannot
	// take a byte count. The test picks the smallest file that lasts the window.
	Files []speedTestFile
	// MaxBytes caps one request for hosts that refuse big byte counts (0 = no cap). The
	// timed test loops requests, so a cap only means more requests, not a lower reading.
	MaxBytes int64
}

type speedTestFile struct {
	Bytes int64
	URL   string
}

// speedTestHosts is the fallback list. Cloudflare is the only host with a public upload
// endpoint; the others are download-only test files. The first host that answers wins.
var speedTestHosts = []speedTestHost{
	{Name: "Cloudflare", Down: "https://speed.cloudflare.com/__down?bytes=%d", Up: "https://speed.cloudflare.com/__up", Ping: "https://speed.cloudflare.com/__down?bytes=0", MaxBytes: 25_000_000},
	{Name: "Hetzner", Down: "https://speed.hetzner.de/100MB.bin", Ping: "https://speed.hetzner.de/1MB.bin", Files: []speedTestFile{{10 << 20, "https://speed.hetzner.de/10MB.bin"}, {100 << 20, "https://speed.hetzner.de/100MB.bin"}, {1 << 30, "https://speed.hetzner.de/1GB.bin"}}},
	{Name: "OVH", Down: "https://proof.ovh.net/files/100Mb.dat", Ping: "https://proof.ovh.net/files/1Mb.dat", Files: []speedTestFile{{1250000, "https://proof.ovh.net/files/10Mb.dat"}, {12500000, "https://proof.ovh.net/files/100Mb.dat"}, {125000000, "https://proof.ovh.net/files/1Gb.dat"}}},
	{Name: "Tele2", Down: "https://speedtest.tele2.net/100MB.zip", Ping: "https://speedtest.tele2.net/1MB.zip", Files: []speedTestFile{{10 << 20, "https://speedtest.tele2.net/10MB.zip"}, {100 << 20, "https://speedtest.tele2.net/100MB.zip"}, {1 << 30, "https://speedtest.tele2.net/1GB.zip"}}},
}

// uploadURL is where the upload is measured: the chosen host, or, when it only serves
// downloads, the first host that takes uploads. A slow or refused download server must not
// lose the upload figure.
func uploadURL(chosen speedTestHost, hosts []speedTestHost) string {
	if chosen.Up != "" {
		return chosen.Up
	}
	for _, h := range hosts {
		if h.Up != "" {
			return h.Up
		}
	}
	return ""
}

// speedTestClient is the small surface the speed test needs, so tests use a fake.
type speedTestClient interface {
	Download(ctx context.Context, url string, limit int64) (int64, time.Duration, error)
	Upload(ctx context.Context, url string, size int64) (int64, time.Duration, error)
	Latency(ctx context.Context, url string) (time.Duration, error)
}

// runSpeedTest measures one host from the list. A metered line gets a short run and no
// loaded-latency pass. The result is stored by the caller.
func runSpeedTest(ctx context.Context, client speedTestClient, hosts []speedTestHost, metered bool) (speedTestResult, error) {
	// One short stream measures TCP slow start, not the line: a 10 MB file on a 200 Mbit/s
	// link ends in under half a second and reads far too low, and the offer sets 90% of
	// it. Parallel streams fill the pipe; a metered line keeps one tiny stream.
	streams := speedTestStreams
	downBytes, upBytes := int64(16<<20), int64(4<<20)
	if metered {
		streams = 1
		downBytes, upBytes = 2<<20, 512<<10
	}
	var lastErr error
	var skipped []string
	hosts = hostsByLatency(ctx, client, hosts)
	for _, h := range hosts {
		downURL := h.Down
		if strings.Contains(downURL, "%d") {
			downURL = fmt.Sprintf(downURL, downBytes)
		}
		var n int64
		var d time.Duration
		var err error
		timed, canTime := client.(timedSpeedClient)
		useTimed := canTime && !metered
		if useTimed {
			// A short probe estimates the speed; the file is then sized so one stream lasts
			// about the window. A slow line never asks for a huge file, a fast one does not
			// restart its streams every second.
			probeURL := h.timedURL(0, speedTestDownStreams, speedTestDownWindow)
			pn, pd, _ := timedTransfer(ctx, speedTestDownStreams, speedTestProbeWindow, func(c context.Context, count *atomic.Int64) error {
				return timed.DownloadCount(c, probeURL, count)
			})
			est := mbps(pn, pd)
			testURL := h.timedURL(est, speedTestDownStreams, speedTestDownWindow)
			n, d, err = timedTransfer(ctx, speedTestDownStreams, speedTestDownWindow, func(c context.Context, count *atomic.Int64) error {
				return timed.DownloadCount(c, testURL, count)
			})
		} else {
			n, d, err = parallelTransfer(streams, func() (int64, time.Duration, error) {
				return client.Download(ctx, downURL, downBytes)
			})
		}
		if err != nil || n <= 0 || d <= 0 {
			lastErr = err
			skipped = append(skipped, skipNote(h.Name, err))
			continue
		}
		res := speedTestResult{Host: h.Name, Metered: metered, TestedAt: time.Now().UTC(), Skipped: strings.Join(skipped, "; ")}
		res.DownMbps = mbps(n, d)
		if up := uploadURL(h, hosts); up != "" {
			var un int64
			var ud time.Duration
			var uerr error
			if useTimed {
				un, ud, uerr = timedTransfer(ctx, speedTestUpStreams, speedTestUpWindow, func(c context.Context, count *atomic.Int64) error {
					return timed.UploadCount(c, up, count)
				})
			} else {
				un, ud, uerr = parallelTransfer(streams, func() (int64, time.Duration, error) {
					return client.Upload(ctx, up, upBytes)
				})
			}
			if uerr == nil && un > 0 && ud > 0 {
				res.UpMbps = mbps(un, ud)
			}
		}
		if h.Ping != "" {
			if idle, lerr := idleLatency(ctx, client, h.Ping); lerr == nil {
				res.IdleMs = int(idle.Milliseconds())
			}
			if !metered {
				if loaded, lerr := loadedLatency(ctx, client, h); lerr == nil {
					res.LoadedMs = int(loaded.Milliseconds())
				}
			}
		}
		return res, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no speed test host answered")
	}
	return speedTestResult{}, lastErr
}

// Timed speed test. A fixed-size transfer ends before TCP has filled a fast line, so the
// result reads the slow-start ramp instead of the line. The timed test keeps several
// streams busy for a fixed window, drops the ramp-up, and reports the steady rate over the
// rest of the window, the way browser speed tests do.
const (
	speedTestDownStreams = 6
	speedTestUpStreams   = 4
	minTimedBytes        = int64(8 << 20)
	maxTimedBytes        = int64(256 << 20)
)

// speedTestRamp is the start of each window that is not counted.
var (
	speedTestDownWindow  = 8 * time.Second
	speedTestUpWindow    = 6 * time.Second
	speedTestRamp        = 2 * time.Second
	speedTestProbeWindow = 1500 * time.Millisecond
)

// timedSpeedClient is the optional streaming side of a speed client. The counter gets
// every byte as it moves, so the caller can read the rate over any part of the window.
type timedSpeedClient interface {
	DownloadCount(ctx context.Context, url string, count *atomic.Int64) error
	UploadCount(ctx context.Context, url string, count *atomic.Int64) error
}

// timedURL picks the download file for a timed run. estMbps is the probe's reading (0 =
// unknown, use the smallest file). Each stream should be able to run for the whole window,
// so the file is the smallest one holding that many bytes, capped at maxTimedBytes.
func (h speedTestHost) timedURL(estMbps float64, streams int, window time.Duration) string {
	need := int64(estMbps * 1e6 / 8 * window.Seconds() / float64(streams))
	if need < minTimedBytes {
		need = minTimedBytes
	}
	if need > maxTimedBytes {
		need = maxTimedBytes
	}
	// Cloudflare answers 403 above about 25 MB (checked 2026-12-17: 25 MB ok, 100 MB 403).
	if h.MaxBytes > 0 && need > h.MaxBytes {
		need = h.MaxBytes
	}
	if strings.Contains(h.Down, "%d") {
		// Cloudflare answers 403 above 25 MB; the streams loop over the file instead.
		if need > cloudflareMaxBytes {
			need = cloudflareMaxBytes
		}
		return fmt.Sprintf(h.Down, need)
	}
	for _, f := range h.Files {
		if f.Bytes >= need {
			return f.URL
		}
	}
	if n := len(h.Files); n > 0 {
		return h.Files[n-1].URL
	}
	return h.Down
}

// timedTransfer runs streams that loop run() until the window ends and returns the bytes
// and time of the steady part (after speedTestRamp). A window shorter than the ramp is
// measured whole. It fails when no byte moved.
func timedTransfer(ctx context.Context, streams int, window time.Duration, run func(context.Context, *atomic.Int64) error) (int64, time.Duration, error) {
	if streams < 1 {
		streams = 1
	}
	wctx, stop := context.WithTimeout(ctx, window)
	defer stop()
	var count atomic.Int64
	var failed atomic.Int64
	var firstErr atomic.Value
	var wg sync.WaitGroup
	for i := 0; i < streams; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for wctx.Err() == nil {
				if err := run(wctx, &count); err != nil && wctx.Err() == nil {
					failed.Add(1)
					firstErr.CompareAndSwap(nil, err)
					return
				}
			}
		}()
	}
	ramp := speedTestRamp
	if ramp >= window {
		ramp = 0
	}
	start := time.Now()
	select {
	case <-time.After(ramp):
	case <-wctx.Done():
	}
	rampBytes, rampAt := count.Load(), time.Since(start)
	<-wctx.Done()
	endBytes, endAt := count.Load(), time.Since(start)
	wg.Wait()
	moved, span := endBytes-rampBytes, endAt-rampAt
	if endBytes <= 0 || span <= 0 || moved <= 0 {
		if e, ok := firstErr.Load().(error); ok {
			return 0, 0, e
		}
		return 0, 0, errors.New("no data moved during the speed test")
	}
	return moved, span, nil
}

type countingReader struct {
	r     io.Reader
	count *atomic.Int64
}

func (c countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.count.Add(int64(n))
	return n, err
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func (h httpSpeedClient) DownloadCount(ctx context.Context, url string, count *atomic.Int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := h.c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("speed host answered %d", resp.StatusCode)
	}
	_, err = io.Copy(io.Discard, countingReader{r: resp.Body, count: count})
	return err
}

// UploadCount counts a body only once the host has answered. Counting bytes as the
// transport reads them would include what is still in the socket buffer and read high.
func (h httpSpeedClient) UploadCount(ctx context.Context, url string, count *atomic.Int64) error {
	const size = 2 << 20
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, io.LimitReader(zeroReader{}, size))
	if err != nil {
		return err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := h.c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("speed host answered %d", resp.StatusCode)
	}
	count.Add(size)
	return nil
}

// skipNote is one short, secret-free line about a host that failed.
func skipNote(name string, err error) string {
	if err == nil {
		return name + ": no data"
	}
	msg := err.Error()
	if len(msg) > 80 {
		msg = msg[:80]
	}
	return name + ": " + msg
}

// hostsByLatency puts the hosts in order of round-trip time, nearest first. A far host
// (a 150 ms round trip) cannot fill a fast line with a few streams, so the nearest host
// that answers is tried first. Hosts that did not answer a ping keep their list order after
// the ones that did. With one host there is nothing to order.
func hostsByLatency(ctx context.Context, client speedTestClient, hosts []speedTestHost) []speedTestHost {
	if len(hosts) < 2 {
		return hosts
	}
	rtt := make([]time.Duration, len(hosts))
	var wg sync.WaitGroup
	for i, h := range hosts {
		if h.Ping == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			_, _ = client.Latency(pctx, h.Ping) // warm-up: DNS, TCP, TLS
			if d, err := client.Latency(pctx, h.Ping); err == nil && d > 0 {
				rtt[i] = d
			}
		}()
	}
	wg.Wait()
	idx := make([]int, len(hosts))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		ra, rb := rtt[idx[a]], rtt[idx[b]]
		if (ra > 0) != (rb > 0) {
			return ra > 0
		}
		return ra < rb
	})
	out := make([]speedTestHost, len(hosts))
	for i, j := range idx {
		out[i] = hosts[j]
	}
	return out
}

// speedTestStreams is how many transfers run at once on a non-metered line.
const speedTestStreams = 4

// parallelTransfer runs the same transfer on several streams at once. The result is the
// bytes of every stream that finished and the longest stream time, so the speed is the
// sum over the window. It fails only when every stream failed.
func parallelTransfer(streams int, run func() (int64, time.Duration, error)) (int64, time.Duration, error) {
	if streams < 1 {
		streams = 1
	}
	type result struct {
		n   int64
		d   time.Duration
		err error
	}
	results := make([]result, streams)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, d, err := run()
			results[i] = result{n, d, err}
		}()
	}
	wg.Wait()
	var total int64
	var longest time.Duration
	var firstErr error
	for _, r := range results {
		if r.err != nil || r.n <= 0 || r.d <= 0 {
			if firstErr == nil {
				firstErr = r.err
			}
			continue
		}
		total += r.n
		if r.d > longest {
			longest = r.d
		}
	}
	if total <= 0 {
		if firstErr == nil {
			firstErr = errors.New("no stream finished")
		}
		return 0, 0, firstErr
	}
	return total, longest, nil
}

func mbps(bytes int64, d time.Duration) float64 {
	if d <= 0 {
		return 0
	}
	return float64(bytes) * 8 / d.Seconds() / 1e6
}

// loadedWindow is how long the link is kept busy while latency is sampled. A variable so
// tests can shorten it.
var loadedWindow = 6 * time.Second

// idleLatency is the median of five pings after one warm-up ping, so a cold connection
// (DNS, TCP and TLS set-up) does not inflate the "quiet link" number.
func idleLatency(ctx context.Context, client speedTestClient, pingURL string) (time.Duration, error) {
	_, _ = client.Latency(ctx, pingURL)
	var samples []time.Duration
	for i := 0; i < 5; i++ {
		if d, err := client.Latency(ctx, pingURL); err == nil {
			samples = append(samples, d)
		}
	}
	if len(samples) == 0 {
		return 0, errors.New("no idle latency sample")
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	return samples[len(samples)/2], nil
}

// loadedLatency measures latency while the link is really busy: a sustained download (and
// upload when the host has an upload endpoint) runs for loadedWindow while pings are sampled
// on a reused connection. The first second is ramp-up and is not sampled. A zero-byte "ping"
// file is not load, so the load comes from the host's download and upload URLs.
func loadedLatency(ctx context.Context, client speedTestClient, h speedTestHost) (time.Duration, error) {
	loadCtx, stop := context.WithTimeout(ctx, loadedWindow)
	defer stop()
	downURL := h.Down
	if strings.Contains(downURL, "%d") {
		downURL = fmt.Sprintf(downURL, int64(50<<20))
	}
	var wg sync.WaitGroup
	loop := func(run func() (int64, error)) {
		defer wg.Done()
		for loadCtx.Err() == nil {
			started := time.Now()
			if _, err := run(); err != nil {
				return
			}
			if time.Since(started) < 10*time.Millisecond {
				time.Sleep(10 * time.Millisecond)
			}
		}
	}
	wg.Add(1)
	go loop(func() (int64, error) {
		n, _, err := client.Download(loadCtx, downURL, 50<<20)
		return n, err
	})
	if h.Up != "" {
		wg.Add(1)
		go loop(func() (int64, error) {
			n, _, err := client.Upload(loadCtx, h.Up, 4<<20)
			return n, err
		})
	}
	ramp := loadedWindow / 6
	time.Sleep(ramp)
	var total time.Duration
	var n int
	for loadCtx.Err() == nil {
		if d, err := client.Latency(loadCtx, h.Ping); err == nil {
			total += d
			n++
		}
		time.Sleep(150 * time.Millisecond)
	}
	stop()
	wg.Wait()
	if n == 0 {
		return 0, errors.New("no loaded latency sample")
	}
	return total / time.Duration(n), nil
}

// safeSpeedHTTPClient refuses private, loopback and link-local addresses at dial time, so a
// speed-test host cannot be pointed at the server or the home network.
func safeSpeedHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || !isPublicIP(ip) {
				return errors.New("refused a non-public speed-test address")
			}
			return nil
		},
	}
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			DialContext:         dialer.DialContext,
			MaxIdleConnsPerHost: 4,
			IdleConnTimeout:     5 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if req.URL.Host != via[0].URL.Host {
				return errors.New("refused a redirect to another host")
			}
			return nil
		},
	}
}

func isPublicIP(ip net.IP) bool {
	return ip != nil && !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() && !ip.IsUnspecified() && !ip.IsMulticast()
}

type httpSpeedClient struct{ c *http.Client }

func (h httpSpeedClient) Download(ctx context.Context, url string, limit int64) (int64, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, 0, err
	}
	start := time.Now()
	resp, err := h.c.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return 0, 0, fmt.Errorf("speed host answered %d", resp.StatusCode)
	}
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, limit))
	return n, time.Since(start), err
}

func (h httpSpeedClient) Upload(ctx context.Context, url string, size int64) (int64, time.Duration, error) {
	body := bytes.NewReader(make([]byte, size))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	start := time.Now()
	resp, err := h.c.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return 0, 0, fmt.Errorf("speed host answered %d", resp.StatusCode)
	}
	return size, time.Since(start), nil
}

func (h httpSpeedClient) Latency(ctx context.Context, url string) (time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	resp, err := h.c.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return time.Since(start), nil
}

// sqmPlan is the offer's typed plan. It uses the same catalog keys as the SQM settings page.
type sqmPlan struct {
	Interface     string      `json:"interface"`
	DownloadKbps  int         `json:"download_kbps"`
	UploadKbps    int         `json:"upload_kbps"`
	Qdisc         string      `json:"qdisc"`
	Script        string      `json:"script"`
	Overhead      int         `json:"overhead"`
	LinkLayer     string      `json:"link_layer"`
	NeedsPackages []string    `json:"needs_packages"`
	Warnings      []string    `json:"warnings"`
	Notes         []string    `json:"notes"`
	Items         []setupItem `json:"items"`
	// CreateSection is true when the device has no queue section yet, so applying creates
	// one instead of editing an existing section.
	CreateSection bool `json:"create_section"`
	// CPUCapped is true when DownloadKbps was lowered to the router's CPU ceiling.
	CPUCapped bool `json:"cpu_capped,omitempty"`
}

// buildSQMPlan turns a measurement and stored facts into the settings the offer applies.
// The rates are 90% of the measured speed (85% when the runs vary), never above the CPU
// table's safe ceiling. It never invents a measurement.
func buildSQMPlan(cfg uciConfig, speed speedTestResult, cpu sqmCPU, packages map[string]bool) sqmPlan {
	p := sqmPlan{
		Qdisc: "cake", Script: "piece_of_cake.qos", Overhead: sqmDefaultOverhead, LinkLayer: "ethernet",
		NeedsPackages: []string{}, Warnings: []string{}, Notes: []string{}, Items: []setupItem{},
	}
	p.Interface = sqmWANInterface(cfg)
	if p.Interface == "" {
		p.Warnings = append(p.Warnings, "The internet interface is not known yet; refresh the device first.")
	}
	if speed.DownMbps <= 0 {
		p.Warnings = append(p.Warnings, "Run the speed test first: the offer needs a measured speed.")
		return p
	}
	ratio := 0.90
	if speed.Varies {
		ratio = 0.85
	}
	down := int(speed.DownMbps * ratio * 1000)
	up := int(speed.UpMbps * ratio * 1000)
	if cap, ok := sqmCPUCeiling(cpu); ok && down > cap {
		p.Warnings = append(p.Warnings, fmt.Sprintf("This CPU shapes about %d Mbit/s; the target is lowered to that.", cap/1000))
		down = cap
		p.CPUCapped = true
	}
	if up <= 0 {
		// Not measured: keep what the owner already set rather than guess from the download.
		if _, priorUp := currentSQMRates(cfg); priorUp > 0 {
			p.Warnings = append(p.Warnings, "The upload speed was not measured; the upload rate you already set is kept.")
			up = priorUp
		} else {
			p.Warnings = append(p.Warnings, "The upload speed was not measured; the upload rate is left at the download rate's share.")
			up = down / 4
		}
	}
	p.DownloadKbps, p.UploadKbps = down, up
	for _, name := range []string{sqmPackageScripts, sqmPackageCake} {
		if !packages[name] {
			p.NeedsPackages = append(p.NeedsPackages, name)
		}
	}
	// Stock sqm-scripts ships a named queue section (for example sqm.eth1); a device may
	// also have an anonymous @queue[0] or none at all. Write the section that exists.
	section, found := sqmQueueSection(cfg)
	p.CreateSection = !found
	queueKey := func(option string) string {
		if found {
			return "sqm." + section + "." + option
		}
		return "sqm.queue." + option
	}
	queueBefore := func(option string) string {
		if found {
			return cfg["sqm."+section+"."+option]
		}
		return ""
	}
	queueLabel := "Edit smart queue"
	if !found {
		queueLabel = "Create smart queue"
	}
	p.Items = []setupItem{
		{Key: queueKey("enabled"), Group: queueLabel, Label: "SQM on", Before: queueBefore("enabled"), After: "1", Reason: "Keeps lag low when someone downloads a lot."},
		{Key: queueKey("interface"), Group: queueLabel, Label: "Internet interface", Before: queueBefore("interface"), After: p.Interface, Reason: "Shape the traffic on the interface that carries it."},
		{Key: queueKey("download"), Group: queueLabel, Label: "Download speed", Before: queueBefore("download"), After: strconv.Itoa(down), Reason: "About 90% of the measured speed leaves headroom so the queue stays on the router."},
		{Key: queueKey("upload"), Group: queueLabel, Label: "Upload speed", Before: queueBefore("upload"), After: strconv.Itoa(up), Reason: "About 90% of the measured speed."},
		{Key: queueKey("qdisc"), Group: queueLabel, Label: "Queue type", Before: queueBefore("qdisc"), After: "cake", Reason: "Simple and robust."},
		{Key: queueKey("script"), Group: queueLabel, Label: "Shaping script", Before: queueBefore("script"), After: "piece_of_cake.qos", Reason: "Simple and robust."},
		{Key: queueKey("overhead"), Group: queueLabel, Label: "Overhead", Before: queueBefore("overhead"), After: strconv.Itoa(sqmDefaultOverhead), Reason: "44 bytes is safe for most links."},
		{Key: queueKey("linklayer"), Group: queueLabel, Label: "Link layer", Before: queueBefore("linklayer"), After: "ethernet", Reason: "Safe for most links."},
		{Key: "firewall.@defaults[0].flow_offloading", Group: "Speed", Label: "Flow offloading", Before: cfg["firewall.@defaults[0].flow_offloading"], After: "0", Reason: "Offloading bypasses the shaper; this is the trade-off of smooth internet."},
		{Key: "firewall.@defaults[0].flow_offloading_hw", Group: "Speed", Label: "Hardware flow offloading", Before: cfg["firewall.@defaults[0].flow_offloading_hw"], After: "0", Reason: "Hardware offloading also bypasses the shaper."},
	}
	if !found {
		p.Notes = append(p.Notes, "This device has no smart queue section yet; applying creates one.")
	}
	p.Notes = append(p.Notes, "Applying restarts SQM: the internet pauses for a few seconds and Wi-Fi stays connected.")
	return p
}

// sqmQueueSection finds the first queue section in the stored configuration. Anonymous
// sections win because @queue[0] is the one uci resolves first; named sections follow in
// name order so the choice is stable across reads.
func sqmQueueSection(cfg uciConfig) (string, bool) {
	var named []string
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "sqm" || typ != "queue" {
			continue
		}
		if strings.HasPrefix(parts[1], "@") {
			return parts[1], true
		}
		named = append(named, parts[1])
	}
	if len(named) == 0 {
		return "", false
	}
	sort.Strings(named)
	return named[0], true
}

// sqmAlreadyOn reports a queue section that is enabled in the live configuration.
func sqmAlreadyOn(cfg uciConfig) bool {
	section, found := sqmQueueSection(cfg)
	return found && cfg["sqm."+section+".enabled"] == "1"
}

// sqmWANInterface is the Linux network device that carries WAN traffic. On PPPoE the shaped
// device is pppoe-wan, not the Ethernet port. Prefer the section's device (resolving any UCI
// @iface alias), then ifname; if neither is set, keep an existing physical SQM queue device
// before falling back to "wan" (a DSA port named "wan").
func sqmWANInterface(cfg uciConfig) string {
	iface := "wan"
	for hops := 0; hops < 4; hops++ {
		if cfg["network."+iface+".proto"] == "pppoe" {
			return "pppoe-" + iface
		}
		d := strings.TrimSpace(cfg["network."+iface+".device"])
		if d == "" {
			d = strings.TrimSpace(cfg["network."+iface+".ifname"])
		}
		if d == "" {
			break
		}
		if alias, ok := strings.CutPrefix(d, "@"); ok && alias != "" && alias != iface {
			iface = alias
			continue
		}
		return d
	}
	if sec, ok := sqmQueueSection(cfg); ok {
		if existing := strings.TrimSpace(cfg["sqm."+sec+".interface"]); existing != "" && existing != "wan" {
			return existing
		}
	}
	if cfg["network.wan"] == "interface" {
		return "wan"
	}
	return ""
}

// sqmRateBelowHalfUnshaped reports whether downKbps is below 50% of the best unshaped speed
// measurement (when one exists). Setting a rate that low requires explicit plain-words confirm.
func sqmRateBelowHalfUnshaped(downKbps, bestUnshapedKbps int) bool {
	return bestUnshapedKbps > 0 && downKbps > 0 && downKbps < int(float64(bestUnshapedKbps)*sqmTunerMinRatio)
}

// sqmCPUCeiling is the conservative shaping ceiling per known CPU family. Values are
// starting points for the lab, not promises.
func sqmCPUCeiling(cpu sqmCPU) (int, bool) {
	model := strings.ToLower(cpu.Model)
	switch {
	case strings.Contains(model, "mt7621"):
		return 500000, true
	case strings.Contains(model, "mt7622"), strings.Contains(model, "mt7981"):
		return 900000, true
	case strings.Contains(model, "mt7986"), strings.Contains(model, "mt7988"):
		return 2000000, true
	case cpu.Cores > 0 && cpu.Cores <= 1:
		return 300000, true
	}
	return 0, false
}

// sqmGrade turns the loaded-latency increase into a plain A-F grade.
type sqmGrade struct {
	Letter   string `json:"letter"`
	Increase int    `json:"increase_ms"`
	Detail   string `json:"detail"`
}

func gradeSQM(before, after speedTestResult) sqmGrade {
	if before.LoadedMs <= 0 || after.LoadedMs <= 0 {
		return sqmGrade{Letter: "", Detail: "Run a speed test before and after to see the grade."}
	}
	inc := after.LoadedMs - before.LoadedMs
	switch {
	case inc <= 5:
		return sqmGrade{"A", inc, "Calls and games stay smooth under load."}
	case inc <= 15:
		return sqmGrade{"B", inc, "Little lag under load."}
	case inc <= 30:
		return sqmGrade{"C", inc, "Some lag under load."}
	case inc <= 60:
		return sqmGrade{"D", inc, "Noticeable lag under load."}
	case inc <= 100:
		return sqmGrade{"E", inc, "Heavy lag under load."}
	default:
		return sqmGrade{"F", inc, "The link is still congested under load."}
	}
}

type sqmOfferState struct {
	Enabled   bool             `json:"enabled"`
	Installed bool             `json:"installed"`
	Packages  []string         `json:"packages"`
	Speed     *speedTestResult `json:"speed,omitempty"`
	CPU       sqmCPU           `json:"cpu"`
	Stats     tcStats          `json:"stats"`
	Plan      sqmPlan          `json:"plan"`
	Grade     sqmGrade         `json:"grade"`
	NotNow    bool             `json:"not_now"`
	OffloadOn bool             `json:"offload_on"`
	Warnings  []string         `json:"warnings"`
	// CurrentDownKbps and CurrentUpKbps are the rates the device shapes with now (0 when
	// SQM is off), read from the stored queue section, not from the offer plan.
	CurrentDownKbps int `json:"current_down_kbps"`
	CurrentUpKbps   int `json:"current_up_kbps"`
}

// loadSQMState reads only the store: packages, CPU, the latest speed test, the latest tc
// stats, the stored SQM config and the "not now" fact.
func (a *app) loadSQMState(ctx context.Context, deviceID string) (sqmOfferState, error) {
	out := sqmOfferState{Enabled: sqmUnlocked, Packages: []string{}, Warnings: []string{}}
	packages := map[string]bool{}
	rows, err := a.db.Query(ctx, `SELECT key FROM device_records WHERE device_id=$1 AND category='device' AND entity='package'`, deviceID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return out, err
		}
		packages[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	out.Installed = packages[sqmPackageScripts] && packages[sqmPackageCake]
	for _, name := range []string{sqmPackageScripts, sqmPackageCake} {
		if packages[name] {
			out.Packages = append(out.Packages, name)
		}
	}
	if raw, err := a.recordFields(ctx, deviceID, "system", sqmEntityCPU, "cpu"); err == nil {
		out.CPU.Cores, _ = strconv.Atoi(raw["cores"])
		out.CPU.Model = raw["model"]
	}
	if raw, err := a.recordFields(ctx, deviceID, "probe", sqmEntitySpeed, "latest"); err == nil {
		s := speedTestResult{
			DownMbps: parseFloat(raw["down_mbps"]), UpMbps: parseFloat(raw["up_mbps"]),
			IdleMs: atoi(raw["idle_ms"]), LoadedMs: atoi(raw["loaded_ms"]), Host: raw["host"], Skipped: raw["skipped"],
			Metered: raw["metered"] == "true", Varies: raw["varies"] == "true", Shaped: raw["shaped"] == "true",
		}
		// Records written before the shaped marker existed have no field. Treat a missing
		// marker as shaped, the same as the history reader, so the recommendation the UI
		// shows is one Apply will accept.
		if _, ok := raw["shaped"]; !ok {
			s.Shaped = true
		}
		if t, err := time.Parse(time.RFC3339, raw["tested_at"]); err == nil {
			s.TestedAt = t
		}
		out.Speed = &s
	}
	if raw, err := a.recordFields(ctx, deviceID, "probe", sqmEntityStats, "latest"); err == nil {
		out.Stats = tcStats{
			Known: raw["known"] == "true", Interface: raw["interface"],
			SentBytes: atoi64(raw["sent_bytes"]), SentPackets: atoi64(raw["sent_packets"]),
			Dropped: atoi64(raw["dropped"]), Overlimits: atoi64(raw["overlimits"]),
			Requeues: atoi64(raw["requeues"]), BacklogBytes: atoi64(raw["backlog_bytes"]),
			BacklogPackets: atoi64(raw["backlog_packets"]), PeakDelayMs: atoi(raw["peak_delay_ms"]),
		}
	}
	sc, found, err := a.stateConfigOf(ctx, deviceID)
	if err != nil {
		return out, err
	}
	cfg := uciConfig{}
	if found {
		cfg = sc.Cfg
	}
	out.CurrentDownKbps, out.CurrentUpKbps = currentSQMRates(cfg)
	out.OffloadOn = cfg["firewall.@defaults[0].flow_offloading"] == "1" || cfg["firewall.@defaults[0].flow_offloading_hw"] == "1"
	if out.Speed != nil {
		out.Plan = buildSQMPlan(cfg, *out.Speed, out.CPU, packages)
		out.Warnings = append(out.Warnings, out.Plan.Warnings...)
	} else {
		out.Plan = buildSQMPlan(cfg, speedTestResult{}, out.CPU, packages)
	}
	if out.Speed != nil {
		before := *out.Speed
		if raw, err := a.recordFields(ctx, deviceID, "probe", sqmEntitySpeed, "before"); err == nil {
			before = speedTestResult{LoadedMs: atoi(raw["loaded_ms"])}
		}
		out.Grade = gradeSQM(before, *out.Speed)
	}
	var exists bool
	if err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM user_facts WHERE kind=$1 AND key=$2)`, sqmOfferFact, deviceID).Scan(&exists); err == nil {
		out.NotNow = exists
	}
	return out, nil
}

func (a *app) recordFields(ctx context.Context, deviceID, category, entity, key string) (map[string]string, error) {
	var raw []byte
	if err := a.db.QueryRow(ctx, `SELECT fields FROM device_records WHERE device_id=$1 AND category=$2 AND entity=$3 AND key=$4`,
		deviceID, category, entity, key).Scan(&raw); err != nil {
		return nil, err
	}
	var f map[string]string
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	return f, nil
}

func parseFloat(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }
func atoi(s string) int           { v, _ := strconv.Atoi(s); return v }

func (a *app) getSQM(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_sqm") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	state, err := a.loadSQMState(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the SQM state")
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (a *app) checkSQM(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "check_sqm") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if status, msg := a.readSQMLive(r.Context(), deviceID); status != 0 {
		writeError(w, status, msg)
		return
	}
	state, err := a.loadSQMState(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the SQM state")
		return
	}
	writeJSON(w, http.StatusOK, state)
}

// readSQMLive reads the device now: the SQM probe (CPU, service, tc counters) and the full
// configuration, so the stored queue rates are live too. It returns a non-zero HTTP status
// and a plain message when the device could not be read; stale data is never shown as fresh.
func (a *app) readSQMLive(ctx context.Context, deviceID string) (int, string) {
	if _, err := a.probeSQM(ctx, deviceID); err != nil {
		status, msg := targetError(err)
		if status == 0 {
			status = http.StatusBadGateway
		}
		return status, msg
	}
	if res := a.refreshDeviceWith(ctx, deviceID, a.readDeviceNow); !res.OK {
		msg := res.Error
		if msg == "" {
			msg = "could not read the device"
		}
		return http.StatusBadGateway, msg
	}
	return 0, ""
}

// probeSQM runs the read-only SQM check and ingests its CPU and tc facts. It is used by
// the Check button and by the scheduled tuner tests.
func (a *app) probeSQM(ctx context.Context, deviceID string) (sqmProbe, error) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return sqmProbe{}, err
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		return sqmProbe{}, errors.New("could not open a verified SSH session to the device")
	}
	defer session.Close()
	res := session.run(sqmProbeOperation)
	if res.Status != "ok" {
		return sqmProbe{}, errors.New("the SQM check failed: " + res.Error)
	}
	p := parseSQMProbe(res.Output)
	a.ingestFactRecord(ctx, ingestSourceRefresh, deviceID, deviceRecord{
		Category: "system", Entity: sqmEntityCPU, Key: "cpu",
		Fields: map[string]string{"cores": strconv.Itoa(p.CPU.Cores), "model": p.CPU.Model},
	}, false)
	if p.Stats.Known {
		a.ingestFactRecord(ctx, ingestSourceRefresh, deviceID, deviceRecord{
			Category: "probe", Entity: sqmEntityStats, Key: "latest",
			Fields: map[string]string{
				"known": "true", "interface": p.Stats.Interface,
				"sent_bytes": strconv.FormatInt(p.Stats.SentBytes, 10), "sent_packets": strconv.FormatInt(p.Stats.SentPackets, 10),
				"dropped": strconv.FormatInt(p.Stats.Dropped, 10), "overlimits": strconv.FormatInt(p.Stats.Overlimits, 10),
				"requeues": strconv.FormatInt(p.Stats.Requeues, 10), "backlog_bytes": strconv.FormatInt(p.Stats.BacklogBytes, 10),
				"backlog_packets": strconv.FormatInt(p.Stats.BacklogPackets, 10), "peak_delay_ms": strconv.Itoa(p.Stats.PeakDelayMs),
			},
		}, false)
	}
	return p, nil
}

func (a *app) runSQMSpeedTest(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "run_sqm_speedtest") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		Metered bool `json:"metered"`
	}
	_ = decodeJSONBody(w, r, 1024, &in)
	// Other devices using the line make the test read low and lag them. Counter unreadable
	// = cannot tell, go on.
	if rate, ok := a.wanRate(r.Context(), deviceID); ok && rate > a.sqmBusyLimit(r.Context(), deviceID) {
		writeError(w, http.StatusConflict, fmt.Sprintf("the internet line is busy (%.1f Mbit/s in use). Try again when it is quiet, so the test does not read low or lag other devices.", rate*8/1e6))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	res, _, err := sqmSpeedTest(ctx, a, deviceID, in.Metered)
	if err != nil {
		writeError(w, http.StatusBadGateway, "the speed test did not finish: "+err.Error())
		return
	}
	// SQM on means the test read the capped rate; mark it so nothing sets rates from it.
	if before, err := a.loadSQMState(r.Context(), deviceID); err == nil && before.CurrentDownKbps > 0 {
		res.Shaped = true
	}
	a.storeSpeedLatest(r.Context(), deviceID, res)
	// Keep the test in the history too, so the tuner's Recent speed tests shows it with the
	// "capped by smart queue" note. bestMeasuredKbps skips shaped tests.
	a.storeSpeedHistory(r.Context(), deviceID, res)
	state, err := a.loadSQMState(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the SQM state")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"speed": res, "state": state})
}

// storeSpeedLatest writes the newest measurement the offer and the tuner read.
func (a *app) storeSpeedLatest(ctx context.Context, deviceID string, res speedTestResult) {
	a.ingestFactKey(ctx, ingestSourceRefresh, deviceID, deviceRecord{
		Category: "probe", Entity: sqmEntitySpeed, Key: "latest",
		Fields: map[string]string{
			"down_mbps": strconv.FormatFloat(res.DownMbps, 'f', 2, 64),
			"up_mbps":   strconv.FormatFloat(res.UpMbps, 'f', 2, 64),
			"idle_ms":   strconv.Itoa(res.IdleMs), "loaded_ms": strconv.Itoa(res.LoadedMs),
			"host": res.Host, "skipped": res.Skipped, "metered": strconv.FormatBool(res.Metered), "varies": strconv.FormatBool(res.Varies), "shaped": strconv.FormatBool(res.Shaped),
			"tested_at": res.TestedAt.Format(time.RFC3339),
		},
	})
}

func (a *app) notNowSQM(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "not_now_sqm") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	user := currentUser(r)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not remember the answer")
		return
	}
	defer tx.Rollback(r.Context())
	if err := setUserFact(r.Context(), tx, sqmOfferFact, deviceID, user.ID, false); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remember the answer")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remember the answer")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"not_now": true})
}

func (a *app) previewSQM(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_sqm") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	state, err := a.loadSQMState(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the SQM state")
		return
	}
	writeJSON(w, http.StatusOK, state)
}

// applySQM installs the two official packages when needed, then applies the plan through
// the settings batch engine. The package install is a fixed, typed operation.
func (a *app) applySQM(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_sqm") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		AcknowledgeDisconnect bool `json:"acknowledge_disconnect"`
		ConfirmLowRate        bool `json:"confirm_low_rate"`
	}
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil || !in.AcknowledgeDisconnect {
		writeError(w, http.StatusBadRequest, "tick the confirmation: applying SQM restarts the shaper and the internet pauses for a few seconds")
		return
	}
	state, err := a.loadSQMState(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the SQM state")
		return
	}
	if state.Speed == nil {
		writeError(w, http.StatusConflict, "run the speed test first: the offer needs a measured speed")
		return
	}
	if state.Speed.Shaped {
		writeError(w, http.StatusConflict, "that speed test ran while smart queue was on and measured the capped rate; pause smart queue or use Find best settings first")
		return
	}
	if history, err := a.loadSpeedHistory(r.Context(), deviceID); err == nil {
		bestUnshaped := bestMeasuredKbps(history, nil)
		if !state.Plan.CPUCapped && sqmRateBelowHalfUnshaped(state.Plan.DownloadKbps, bestUnshaped) && !in.ConfirmLowRate {
			writeError(w, http.StatusConflict, "this would set download below half of your last unshaped speed test; confirm that you want this lower rate")
			return
		}
	}
	user := currentUser(r)
	// Keep the measurement taken before SQM so the result card can grade before and after.
	a.ingestFactKey(r.Context(), ingestSourceApply, deviceID, deviceRecord{
		Category: "probe", Entity: sqmEntitySpeed, Key: "before",
		Fields: map[string]string{
			"down_mbps": strconv.FormatFloat(state.Speed.DownMbps, 'f', 2, 64),
			"up_mbps":   strconv.FormatFloat(state.Speed.UpMbps, 'f', 2, 64),
			"idle_ms":   strconv.Itoa(state.Speed.IdleMs), "loaded_ms": strconv.Itoa(state.Speed.LoadedMs),
			"host": state.Speed.Host, "tested_at": state.Speed.TestedAt.Format(time.RFC3339),
		},
	})
	if len(state.Plan.NeedsPackages) > 0 {
		if status, msg := a.installSQMPackages(r.Context(), deviceID, user.ID); status != 0 {
			writeError(w, status, msg)
			return
		}
	}
	// Rebuild the plan from the live configuration so every old value is current.
	_, cfg, err := readDeviceUCIExport(r.Context(), a, deviceID)
	if err != nil {
		status, msg := settingsReadError(err)
		writeError(w, status, msg)
		return
	}
	// The live config wins over the stored one: never overwrite a queue the owner already runs.
	if sqmAlreadyOn(cfg) {
		writeError(w, http.StatusConflict, "smooth internet is already on for this router; change its speeds in Settings instead")
		return
	}
	packages := map[string]bool{}
	for _, name := range state.Packages {
		packages[name] = true
	}
	plan := buildSQMPlan(cfg, *state.Speed, state.CPU, packages)
	items := make([]configBatchItem, 0, len(plan.Items))
	if plan.CreateSection {
		values := map[string]string{}
		for _, it := range plan.Items {
			if option, ok := strings.CutPrefix(it.Key, "sqm.queue."); ok {
				values[option] = it.After
			}
		}
		items = append(items, configBatchItem{
			Setting: "sqm.queue.add", Label: "Create smart queue",
			NewValue: formatValuesSummary(values),
			Op:       "add_section", Config: "sqm", SectionType: "queue", Values: values,
		})
	}
	for _, it := range plan.Items {
		if plan.CreateSection && strings.HasPrefix(it.Key, "sqm.queue.") {
			continue
		}
		f, ok := settingsField(it.Key)
		if !ok || !batchEditableField(f) {
			writeError(w, http.StatusConflict, "the SQM settings are not available on this device")
			return
		}
		items = append(items, configBatchItem{Setting: f.Key, Label: f.Label, OldValue: it.Before, NewValue: it.After,
			UnlockExisting: requiresExistingValueUnlock(f, it.Before)})
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "SQM is disabled: server encryption key is not configured")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the SQM preview")
		return
	}
	defer tx.Rollback(r.Context())
	rec, err := insertConfigBatchPreview(r.Context(), tx, user.ID, deviceID, items, settingsVersionMap(cfg, key), true)
	if err == nil {
		// Same flag the settings editor sets: it makes the batch undoable (settings_undo.go).
		_, err = tx.Exec(r.Context(), `UPDATE config_changes SET editor_batch=TRUE WHERE id=$1`, rec.ID)
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the SQM preview")
		return
	}
	batch, code, msg := a.executeConfigChangeBatch(r.Context(), deviceID, rec.ID, user.ID)
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": batch.Status, "detail": batch.Detail, "change_id": batch.ID})
}

// opInstallSQMPackages installs only the two official SQM packages. The package names are
// constants, never from the browser.
var opInstallSQMPackages = packageOperation("sqm_packages", "Install SQM packages",
	feedInstallScript("sqm-scripts kmod-sched-cake"),
	packageInstallTTL)

func (a *app) installSQMPackages(ctx context.Context, deviceID, userID string) (int, string) {
	release, busy, err := claimDirectOp(ctx, a.db, deviceID, "sqm_install")
	if err != nil {
		return http.StatusInternalServerError, "could not lock the device"
	}
	if busy != "" {
		return http.StatusConflict, "the device is busy (" + busy + "); try again when that finishes"
	}
	defer release()
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		status, msg := targetError(err)
		return status, msg
	}
	session, err := openDeviceSession(ctx, target, packageInstallTTL)
	if err != nil {
		return http.StatusBadGateway, "could not open a verified SSH session to the device"
	}
	defer session.Close()
	res := session.runWriteRaw(opInstallSQMPackages, nil)
	if res.Status != "ok" {
		return http.StatusBadGateway, "the SQM packages could not be installed: " + res.Error
	}
	if tx, err := a.db.Begin(ctx); err == nil {
		_ = insertAuditEvent(ctx, tx, userID, "device.sqm.packages", "device", deviceID, map[string]any{"packages": []string{sqmPackageScripts, sqmPackageCake}})
		_ = tx.Commit(ctx)
	}
	return 0, ""
}

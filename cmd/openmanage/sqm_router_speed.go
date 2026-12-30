package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// On-router speed test. The SQM rates are set from this test, so it has to measure the
// router's own line. A test run from the app host reads the host's link instead: a weak
// Wi-Fi hop or a busy host would set the wrong rates for the whole network. The router
// fetches test files itself and the speed is the change of its WAN byte counters, so
// traffic from other devices shows up as well.

const (
	// cloudflareMaxBytes is the largest __down request Cloudflare answers; 100 MB gets a 403.
	cloudflareMaxBytes = 25_000_000
	routerSpeedStreams = 6
	routerUpStreams    = 6
	// routerCPULimitPct: above this the router's own CPU, not the line, set the result.
	routerCPULimitPct = 90
)

var (
	errRouterNoFetch = errors.New("the device has no uclient-fetch")
	errRouterCPU     = errors.New("the device CPU was too busy to test the line (the test would read low); try again when it is quiet")
)

// routerSpeedInput is the one JSON line sent on stdin. The script reads only these two
// values and strips everything but interface-name characters from the first.
type routerSpeedInput struct {
	Iface   string `json:"iface"`
	Metered bool   `json:"metered"`
}

// routerDownURL is the file a router stream loops over.
func (h speedTestHost) routerDownURL() string {
	if strings.Contains(h.Down, "%d") {
		return fmt.Sprintf(h.Down, cloudflareMaxBytes)
	}
	best := h.Down
	var bestN int64
	for _, f := range h.Files {
		if f.Bytes <= 128<<20 && f.Bytes > bestN {
			best, bestN = f.URL, f.Bytes
		}
	}
	return best
}

func urlHost(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	if i := strings.IndexAny(u, "/:?"); i >= 0 {
		u = u[:i]
	}
	return u
}

// shq single-quotes a server-owned constant for the script.
func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// routerSpeedScript builds the fixed script. The hosts are server constants; nothing from
// a browser or a device reaches it except the interface name read on stdin.
func routerSpeedScript(hosts []speedTestHost) string {
	var list strings.Builder
	for i, h := range hosts {
		fmt.Fprintf(&list, "H%d=%s\n", i, shq(strings.Join([]string{h.Name, h.routerDownURL(), h.Ping, h.Up, urlHost(h.Ping)}, "|")))
	}
	var names strings.Builder
	for i := range hosts {
		fmt.Fprintf(&names, " %d", i)
	}
	return strings.NewReplacer("@@HOSTS@@", list.String(), "@@IDX@@", strings.TrimSpace(names.String()), "@@UPALT@@", shq(uploadURL(speedTestHost{}, hosts))).Replace(routerSpeedBody)
}

const routerSpeedBody = `read -r L
IF=$(echo "$L" | sed -n 's/.*"iface":"\([A-Za-z0-9_.@-]*\)".*/\1/p' | cut -c1-15)
M=0; case "$L" in *'"metered":true'*) M=1;; esac
case "$IF" in ''|*[!A-Za-z0-9_.@-]*) echo err=iface; exit 0;; esac
S=/sys/class/net/$IF/statistics
[ -r "$S/rx_bytes" ] || { echo err=iface; exit 0; }
F=$(command -v uclient-fetch) || { echo err=nofetch; exit 0; }
D=/tmp/om-speed.$$
mkdir -p "$D" || { echo err=tmp; exit 0; }
stop() { rm -f "$D/run"; for f in "$D"/p*; do [ -f "$f" ] && kill $(cat "$f") 2>/dev/null; done; rm -f "$D"/p*; }
trap 'stop; rm -rf "$D"' EXIT HUP INT TERM
@@HOSTS@@
now() { read u _ < /proc/uptime; echo "${u%.*}${u#*.}"; }
cpu() { read _ a b c d e f g h _ < /proc/stat; echo "$((a+b+c+d+e+f+g+h)) $((d+e))"; }
avg() { sed -n 's|.*= [0-9.]*/\([0-9.]*\)/.*|\1|p'; }
streams() { # count url
  k=0; touch "$D/run"
  while [ $k -lt $1 ]; do
    n=$k
    ( while [ -e "$D/run" ]; do
        $F -q $CERT -O /dev/null "$2" &
        echo $! > "$D/p$n"; wait $! || break
      done ) &
    k=$((k+1))
  done
}
# Upload. uclient-fetch posts chunked and buffers the whole body; on some builds
# (OpenWrt 25.12, libustream-openssl) an HTTPS body over ~64 KB fails. So several ways are
# tried and the first that really moves 1 MB out of the WAN port (tx_bytes) is used. The
# measurement then uses 4 MB per request for uclient-fetch (it buffers the body) and 8 MB
# for curl/openssl (they stream the file), so 1 Gbps lines are not limited by request setup.
CK=""
cat > "$D/ssl.sh" <<'EOS'
u=${1#https://}; h=${u%%/*}; p=/${u#*/}
{ printf 'POST %s HTTP/1.1\r\nHost: %s\r\nContent-Type: application/octet-stream\r\nContent-Length: %s\r\nConnection: close\r\n\r\n' "$p" "$h" "$(wc -c < "$2")"; cat "$2"; } | openssl s_client -quiet -connect "$h:443" -servername "$h" >/dev/null 2>&1
EOS
upone() { # url file; runs in the background, exec so the pid is the real process
  case "$UM" in
    curl) exec curl -s -f -m 20 $CK -H "Expect:" -o /dev/null --data-binary @"$2" "$1";;
    uf) exec $F -q -T 8 $CERT -O /dev/null --post-file="$2" "$1";;
    http) exec $F -q -T 8 -O /dev/null --post-file="$2" "http:${1#https:}";;
    ssl) exec sh "$D/ssl.sh" "$1" "$2";;
  esac
}
pre() { # method: one 1 MB post must exit 0 within 15 s and move the WAN tx counter
  UM=$1; CK=""; [ -n "$CERT" ] && CK=-k
  q0=$(cat "$S/tx_bytes"); upone "$UURL" "$D/up" & pp=$!
  ( sleep 15; kill $pp 2>/dev/null ) & ww=$!
  wait $pp; rr=$?; kill $ww 2>/dev/null
  if [ $rr = 0 ] && [ $(( $(cat "$S/tx_bytes") - q0 )) -gt 900000 ]; then
    return 0
  fi
  UM=""
  return 1
}
upstreams() { # count
  k=0; touch "$D/run"
  while [ $k -lt $1 ]; do
    n=$k
    ( while [ -e "$D/run" ]; do upone "$UURL" "$UPFILE" & echo $! > "$D/p$n"; wait $! || sleep 1; done ) &
    k=$((k+1))
  done
}
ORDER=$(for i in @@IDX@@; do eval "h=\$H$i"; t=${h##*|}; r=$(ping -c 2 -W 2 -q "$t" 2>/dev/null | avg); r=${r%.*}; echo "${r:-9000} $i"; done | sort -n | cut -d' ' -f2)
if [ "$M" = 1 ]; then STR=1; RAMP=1; WIN=3; else STR=6; RAMP=2; WIN=8; fi
UPALT=@@UPALT@@
# A host left out is reported, so a fall-back to a far server is not silent.
skip() { echo "skip=$NAME: $1"; }
for i in $ORDER; do
  eval "h=\$H$i"; OLDIFS=$IFS; IFS='|'; set -- $h; IFS=$OLDIFS
  NAME=$1; DURL=$2; PURL=$3; UURL=$4; PT=$5
  CERT=""; $F -q -T 8 -O /dev/null "$PURL" 2>/dev/null || { CERT=--no-check-certificate; e=$($F -T 8 $CERT -O /dev/null "$PURL" 2>&1) || { c=$(echo "$e" | sed -n 's/.*HTTP error \([0-9][0-9]*\).*/\1/p' | head -n 1); if [ -n "$c" ]; then skip "answered $c"; else skip "no answer"; fi; continue; }; }
  idle=$(ping -c 3 -W 2 -q "$PT" 2>/dev/null | avg)
  streams $STR "$DURL"
  sleep $RAMP
  r0=$(cat "$S/rx_bytes"); t0=$(now); set -- $(cpu); a0=$1; i0=$2
  [ "$M" = 1 ] || ping -c 3 -W 2 -q "$PT" 2>/dev/null | avg > "$D/loaded" &
  PP=$!
  sleep $WIN
  r1=$(cat "$S/rx_bytes"); t1=$(now); set -- $(cpu); a1=$1; i1=$2
  wait $PP
  stop; sleep 1
  [ $((r1-r0)) -gt 100000 ] || { skip "no data"; continue; }
  # Download-only hosts have no upload address; the upload is measured on one that has.
  UURL=${UURL:-$UPALT}
  echo host=$NAME
  echo down_bytes=$((r1-r0)); echo down_cs=$((t1-t0))
  [ $((a1-a0)) -gt 0 ] && echo cpu_pct=$((100*(a1-a0-(i1-i0))/(a1-a0)))
  echo idle_ms=${idle:-0}; echo loaded_ms=$(cat "$D/loaded" 2>/dev/null)
  if [ "$M" != 1 ] && [ -n "$UURL" ] && [ -r "$S/tx_bytes" ]; then
    dd if=/dev/zero of="$D/up" bs=1024 count=1024 2>/dev/null
    dd if=/dev/zero of="$D/upbig" bs=1024 count=4096 2>/dev/null
    dd if=/dev/zero of="$D/uphuge" bs=1024 count=8192 2>/dev/null
    UM=""; for m in curl uf http ssl; do
      case "$m" in
        curl) command -v curl >/dev/null || continue;;
        http) case "$UURL" in https://*) ;; *) continue;; esac;;
        ssl) command -v openssl >/dev/null || continue;;
      esac
      pre $m && { UM=$m; break; }
    done
    if [ -n "$UM" ]; then
      echo up_via=$UM
      case "$UM" in curl|ssl) UPFILE="$D/uphuge";; *) UPFILE="$D/upbig";; esac
      upstreams 6
      sleep 2
      x0=$(cat "$S/tx_bytes"); u0=$(now)
      sleep 6
      x1=$(cat "$S/tx_bytes"); u1=$(now)
      stop
      echo up_bytes=$((x1-x0)); echo up_cs=$((u1-u0))
    else
      echo up_err=post
    fi
  fi
  echo ok=1
  exit 0
done
echo err=nohost
`

var routerSpeedOperation = operation{
	Name: "sqm_router_speedtest", Label: "Speed test on the device", Class: operationRead, Roles: rolesAdmin,
	Timeout: 110 * time.Second, OutputLimit: 2048, Audit: auditBestEffort,
	command: routerSpeedScript(speedTestHosts),
}

// routerSpeedOutput is the parsed script answer.
type routerSpeedOutput struct {
	Err, UpErr, UpVia            string
	Host                         string
	Skips                        []string
	DownBytes, DownCS            int64
	UpBytes, UpCS                int64
	CPUPct, IdleMs, LoadedMs, OK int
}

func parseRouterSpeed(out string) routerSpeedOutput {
	var o routerSpeedOutput
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		n, _ := strconv.ParseFloat(v, 64)
		switch k {
		case "skip":
			if len(o.Skips) < len(speedTestHosts) {
				o.Skips = append(o.Skips, cleanInventoryField(v))
			}
		case "err":
			o.Err = v
		case "up_via":
			o.UpVia = cleanInventoryField(v)
		case "up_err":
			o.UpErr = v
		case "host":
			o.Host = cleanInventoryField(v)
		case "down_bytes":
			o.DownBytes = int64(n)
		case "down_cs":
			o.DownCS = int64(n)
		case "up_bytes":
			o.UpBytes = int64(n)
		case "up_cs":
			o.UpCS = int64(n)
		case "cpu_pct":
			o.CPUPct = int(n)
		case "idle_ms":
			o.IdleMs = int(n)
		case "loaded_ms":
			o.LoadedMs = int(n)
		case "ok":
			o.OK = int(n)
		}
	}
	return o
}

// routerSpeedResult turns the script answer into a result, or says why it cannot.
func routerSpeedResult(o routerSpeedOutput, metered bool) (speedTestResult, error) {
	switch o.Err {
	case "nofetch":
		return speedTestResult{}, errRouterNoFetch
	case "iface":
		return speedTestResult{}, errors.New("the device WAN port was not found")
	case "nohost":
		return speedTestResult{}, errors.New("the device could not reach any speed test host")
	case "":
	default:
		return speedTestResult{}, errors.New("the device speed test failed")
	}
	if o.OK != 1 || o.DownBytes <= 0 || o.DownCS <= 0 {
		return speedTestResult{}, errors.New("the device speed test returned no data")
	}
	if o.CPUPct >= routerCPULimitPct {
		return speedTestResult{}, errRouterCPU
	}
	res := speedTestResult{Host: o.Host, Metered: metered, TestedAt: time.Now().UTC(), IdleMs: o.IdleMs, LoadedMs: o.LoadedMs}
	res.DownMbps = float64(o.DownBytes) * 8 / (float64(o.DownCS) / 100) / 1e6
	if o.UpBytes > 0 && o.UpCS > 0 {
		res.UpMbps = float64(o.UpBytes) * 8 / (float64(o.UpCS) / 100) / 1e6
	} else if o.UpErr != "" {
		// Said in plain words in the result; the plan keeps the owner's upload rate.
		o.Skips = append(o.Skips, "upload not measured: the device could not send test data to the speed host")
	}
	res.Skipped = strings.Join(o.Skips, "; ")
	return res, nil
}

// routerSpeedTest runs the test on the device. The WAN interface is the one the queue or
// the WAN uses, as for the night tune.
func (a *app) routerSpeedTest(ctx context.Context, deviceID string, metered bool) (speedTestResult, error) {
	iface, _, err := a.nightWANCounter(ctx, deviceID)
	if err != nil {
		return speedTestResult{}, errors.New("the device WAN port was not found")
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return speedTestResult{}, err
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		return speedTestResult{}, errors.New("could not open a verified SSH session to the device")
	}
	defer session.Close()
	res := session.runReadInput(routerSpeedOperation, routerSpeedInput{Iface: iface, Metered: metered})
	if res.Status != "ok" {
		return speedTestResult{}, errors.New("the device speed test did not finish")
	}
	return routerSpeedResult(parseRouterSpeed(res.Output), metered)
}

// sqmSpeedTest is replaceable in tests. It measures on the router. Only when the router
// has no uclient-fetch does it fall back to the app host; the result then says so and the
// caller keeps its path check, because the host may sit behind another line.
var sqmSpeedTest = func(ctx context.Context, a *app, deviceID string, metered bool) (res speedTestResult, viaRouter bool, err error) {
	res, err = a.routerSpeedTest(ctx, deviceID, metered)
	if err == nil {
		return res, true, nil
	}
	if !errors.Is(err, errRouterNoFetch) {
		return speedTestResult{}, true, err
	}
	res, err = runSpeedTest(ctx, httpSpeedClient{c: safeSpeedHTTPClient()}, speedTestHosts, metered)
	if err == nil {
		res.Skipped = strings.TrimSpace("the device cannot run the test (no uclient-fetch): measured from the app host. " + res.Skipped)
	}
	return res, false, err
}

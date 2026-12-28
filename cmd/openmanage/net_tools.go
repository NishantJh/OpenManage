package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Diagnostics beyond ping and traceroute (docs/dev/design/diagnostics.md): path test, port
// check and packet size (MTU) test. All run from the chosen device with what a stock OpenWrt
// image already has. Nothing is installed, changed or stored except the audit event.

const (
	pathTestTimeout = 40 * time.Second
	// The page runs a path test as a series of rounds, so rounds have their own budget.
	pathRoundsPerMinute = 30
	pathMaxHops         = 20

	portCheckTimeout = 8 * time.Second

	mtuMin     = 576
	mtuMax     = 1500
	mtuTimeout = 80 * time.Second
)

var pathRounds = newSendRateLimiter(pathRoundsPerMinute, time.Minute)

// pathTestOperation is one round: two probes to every hop, then two pings to the address
// itself, because many addresses answer ping but not the traceroute probe.
var pathTestOperation = func() operation {
	op := deviceToolOperation("tool_path", "Test the path to an address",
		`tr=traceroute; p=ping; case "$t" in *:*) tr=traceroute6; p=ping6 ;; esac; `+
			`$tr -n -q 2 -w 1 -m `+strconv.Itoa(pathMaxHops)+` "$t" 2>/dev/null; echo @@ping; $p -c 2 -W 2 "$t" 2>&1; true`)
	op.Timeout = pathTestTimeout
	return op
}()

// mtuProbeOperation sends one ping of one size. BusyBox shows neither "don't fragment" for
// ping nor the packet sizes the kernel has learned, and a learned size makes the device split
// the packet so it is answered anyway. So the route cache is cleared before each send (the
// kernel learns it again; no setting changes), and traceroute -F asks which router, if any,
// refuses the size and what size it names.
var mtuProbeOperation = operation{
	Name: "tool_mtu", Label: "Test packet size", Class: operationRead, Roles: rolesOperate,
	Timeout: 10 * time.Second, OutputLimit: 8 * 1024, Audit: auditBestEffort,
	command: `read -r p && t=$(printf '%s' "$p" | jsonfilter -e '@.target' 2>/dev/null) && ` +
		`s=$(printf '%s' "$p" | jsonfilter -e '@.size' 2>/dev/null) && ` + toolTargetGate +
		`case "$s" in ""|*[!0-9]*) exit 2 ;; esac; ` +
		`ip=$(ping -4 -c 1 -W 1 "$t" 2>&1 | sed -n '1s/^PING [^(]*(\([0-9.]*\)).*/\1/p'); [ -n "$ip" ] || exit 0; ` +
		`d=$(ip -4 route get "$ip" 2>/dev/null | sed -n 's/.* dev \([^ ]*\).*/\1/p' | head -n 1); ` +
		`[ -n "$d" ] && echo "devmtu=$(cat "/sys/class/net/$d/mtu" 2>/dev/null)"; ` +
		`ip route flush cache 2>/dev/null; traceroute -F -n -q 1 -w 1 -f 64 -m 64 "$ip" "$s" 2>/dev/null; ` +
		`ip route flush cache 2>/dev/null; ping -4 -c 1 -W 1 -s $((s-28)) "$ip" 2>&1; true`,
}

type pathHop struct {
	Hop  int       `json:"hop"`
	Addr string    `json:"addr"`
	Sent int       `json:"sent"`
	RTTs []float64 `json:"rtts"`
}

type pathRound struct {
	Hops        []pathHop `json:"hops"`
	Destination pathHop   `json:"destination"`
}

var (
	pathHopLine  = regexp.MustCompile(`^\s*(\d{1,2})\s+(.*)$`)
	pathPingTime = regexp.MustCompile(`time=([0-9.]+) ms`)
	mtuRefused   = regexp.MustCompile(`!F-(\d+)`)
)

// parsePathRound reads traceroute lines and the trailing ping replies.
func parsePathRound(out string) pathRound {
	trace, ping, _ := strings.Cut(out, "@@ping")
	round := pathRound{Hops: []pathHop{}, Destination: pathHop{Sent: 2, RTTs: []float64{}}}
	for _, line := range strings.Split(trace, "\n") {
		m := pathHopLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		h := pathHop{RTTs: []float64{}}
		h.Hop, _ = strconv.Atoi(m[1])
		fields := strings.Fields(m[2])
		for i, f := range fields {
			switch {
			case f == "*":
				h.Sent++
			case net.ParseIP(f) != nil:
				if h.Addr == "" {
					h.Addr = f
				}
			case i+1 < len(fields) && fields[i+1] == "ms":
				if v, err := strconv.ParseFloat(f, 64); err == nil {
					h.Sent++
					h.RTTs = append(h.RTTs, v)
				}
			}
		}
		if h.Sent > 0 {
			round.Hops = append(round.Hops, h)
		}
	}
	// A destination that ignores the probe leaves a run of silent hops up to the limit.
	last := len(round.Hops)
	for last > 0 && len(round.Hops[last-1].RTTs) == 0 {
		last--
	}
	round.Hops = round.Hops[:last]
	for _, m := range pathPingTime.FindAllStringSubmatch(ping, -1) {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil && len(round.Destination.RTTs) < 2 {
			round.Destination.RTTs = append(round.Destination.RTTs, v)
		}
	}
	return round
}

type mtuProbe struct {
	Replied  bool
	Resolved bool
	DevMTU   int
	RouteMTU int
}

func parseMTUProbe(out string) mtuProbe {
	var p mtuProbe
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "PING ") {
			p.Resolved = true
		} else if strings.Contains(line, " bytes from ") {
			p.Replied = true
		} else if v, ok := strings.CutPrefix(line, "devmtu="); ok {
			p.DevMTU = atoi(v)
		} else if m := mtuRefused.FindStringSubmatch(line); m != nil {
			p.RouteMTU = atoi(m[1])
		}
	}
	return p
}

type mtuResult struct {
	Status string `json:"status"` // ok | no_answer | no_address
	MTU    int    `json:"mtu"`
	// Silent: bigger packets vanished without any router saying why, the usual cause of
	// pages that half load.
	Silent bool `json:"silent"`
}

// findPathMTU searches for the largest packet that crosses the path unfragmented. A size the
// device already knows to be too big is never counted as a success: the device would split
// it into fragments and the ping would answer anyway.
// report, when set, hears each size before it is sent (got nil) and then how it went.
func findPathMTU(probe func(size int) (mtuProbe, error), report func(size int, got *bool)) (mtuResult, error) {
	ceiling := mtuMax
	resolved := true
	// try sends a size twice before calling it lost.
	try := func(size int) (ok bool, err error) {
		if report != nil {
			report(size, nil)
			defer func() {
				if err == nil && resolved {
					report(size, &ok)
				}
			}()
		}
		for range 2 {
			p, err := probe(size)
			if err != nil {
				return false, err
			}
			resolved = p.Resolved
			for _, known := range []int{p.DevMTU, p.RouteMTU} {
				if known >= mtuMin && known < ceiling {
					ceiling = known
				}
			}
			if !resolved || size > ceiling {
				return false, nil
			}
			if p.Replied {
				return true, nil
			}
		}
		return false, nil
	}

	replied, err := try(mtuMin)
	switch {
	case err != nil:
		return mtuResult{}, err
	case !resolved:
		return mtuResult{Status: "no_address"}, nil
	case !replied:
		return mtuResult{Status: "no_answer"}, nil
	}
	// good is the largest size that got through, bad the smallest that was lost.
	good, bad := mtuMin, mtuMax+1
	for good < min(bad-1, ceiling) {
		size := ceiling // the most likely answer, until something at or below it is lost
		if bad <= ceiling {
			size = (good + bad) / 2
		}
		ok, err := try(size)
		if err != nil {
			return mtuResult{}, err
		}
		if ok {
			good = size
		} else if size <= ceiling {
			bad = size
		}
	}
	return mtuResult{Status: "ok", MTU: good, Silent: good < ceiling}, nil
}

// startNetTool does the shared checks of a diagnostic after the role: target, rate limit,
// device and audit. It writes the error reply itself.
func (a *app) startNetTool(w http.ResponseWriter, r *http.Request, tool, target string, limit *sendRateLimiter) (deviceID string, dev deviceTarget, user authUser, ok bool) {
	deviceID, found := pathDeviceID(w, r)
	if !found {
		return
	}
	if !validToolTarget(target) {
		writeError(w, http.StatusBadRequest, "enter an address or host name (letters, digits, dots, hyphens or colons)")
		return
	}
	user = r.Context().Value(userContextKey).(authUser)
	if allowed, retryAfter := limit.allow(user.ID, time.Now()); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(retryAfter.Seconds()+0.5))))
		writeError(w, http.StatusTooManyRequests, "too many diagnostics; wait a moment and try again")
		return
	}
	dev, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	if !a.recordToolRun(r.Context(), user.ID, deviceID, tool, target, "started", "") {
		writeError(w, http.StatusInternalServerError, "could not record the target in the audit log; nothing was run")
		return
	}
	return deviceID, dev, user, true
}

type netToolRequest struct {
	Target string `json:"target"`
	Port   int    `json:"port,omitempty"`
}

// runPathTest serves POST /api/devices/{id}/path-test: one round of hop probes.
func (a *app) runPathTest(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "run_device_tool") {
		return
	}
	var in netToolRequest
	if err := decodeJSONBody(w, r, 2*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	in.Target = strings.TrimSpace(in.Target)
	_, dev, _, ok := a.startNetTool(w, r, "path", in.Target, pathRounds)
	if !ok {
		return
	}
	session, err := openDeviceSession(r.Context(), dev, pathTestTimeout)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	res := session.runReadInput(pathTestOperation, map[string]string{"target": in.Target})
	if res.Status != "ok" {
		writeError(w, http.StatusBadGateway, res.Error)
		return
	}
	writeJSON(w, http.StatusOK, parsePathRound(res.Output))
}

type portCheckResult struct {
	State  string `json:"state"` // open | closed | no_answer | blocked
	Millis int64  `json:"millis"`
}

// portState classifies the answer of a TCP connect that the device made for us.
func portState(err error, timedOut bool) (string, bool) {
	var open *ssh.OpenChannelError
	switch {
	case err == nil:
		return "open", true
	case timedOut:
		return "no_answer", true
	case errors.As(err, &open) && open.Reason == ssh.ConnectionFailed:
		return "closed", true
	case errors.As(err, &open) && open.Reason == ssh.Prohibited:
		return "blocked", true
	}
	return "", false
}

// runPortCheck serves POST /api/devices/{id}/port-check. The device opens a TCP connection
// over the existing SSH link (port forwarding), so no command or package is needed and no
// data is sent to the port.
func (a *app) runPortCheck(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "run_device_tool") {
		return
	}
	var in netToolRequest
	if err := decodeJSONBody(w, r, 2*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	in.Target = strings.TrimSpace(in.Target)
	if in.Port < 1 || in.Port > 65535 {
		writeError(w, http.StatusBadRequest, "enter a port from 1 to 65535")
		return
	}
	address := net.JoinHostPort(in.Target, strconv.Itoa(in.Port))
	_, dev, _, ok := a.startNetTool(w, r, "port", in.Target, toolRuns)
	if !ok {
		return
	}
	session, err := openDeviceSession(r.Context(), dev, deviceToolTimeout)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	ctx, cancel := context.WithTimeout(r.Context(), portCheckTimeout)
	defer cancel()
	start := time.Now()
	conn, err := session.client.DialContext(ctx, "tcp", address)
	if conn != nil {
		_ = conn.Close()
	}
	state, known := portState(err, ctx.Err() != nil)
	if !known {
		writeError(w, http.StatusBadGateway, "the device could not run the port check")
		return
	}
	writeJSON(w, http.StatusOK, portCheckResult{State: state, Millis: time.Since(start).Milliseconds()})
}

// runMTUTest serves POST /api/devices/{id}/mtu-test (IPv4).
func (a *app) runMTUTest(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "run_device_tool") {
		return
	}
	var in netToolRequest
	if err := decodeJSONBody(w, r, 2*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	in.Target = strings.TrimSpace(in.Target)
	if strings.Contains(in.Target, ":") {
		writeError(w, http.StatusBadRequest, "the packet size test works with IPv4 addresses and host names")
		return
	}
	_, dev, _, ok := a.startNetTool(w, r, "mtu", in.Target, toolRuns)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), mtuTimeout)
	defer cancel()
	session, err := openDeviceSession(ctx, dev, mtuTimeout)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	send := streamJSON(w)
	result, err := findPathMTU(func(size int) (mtuProbe, error) {
		res := session.runReadInput(mtuProbeOperation, map[string]string{"target": in.Target, "size": strconv.Itoa(size)})
		if res.Status != "ok" {
			return mtuProbe{}, errors.New(res.Error)
		}
		return parseMTUProbe(res.Output), nil
	}, func(size int, got *bool) {
		send(map[string]any{"type": "size", "size": size, "got": got})
	})
	if err != nil {
		send(map[string]any{"type": "error", "error": err.Error()})
		return
	}
	send(map[string]any{"type": "done", "result": result})
}

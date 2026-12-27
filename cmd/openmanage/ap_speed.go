package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// AP-to-AP speed test (docs/dev/design/ap-speed-test.md), dark behind apSpeedUnlocked.
// iperf3 runs between two enrolled devices over whatever path joins them (cable or Wi-Fi
// link). The admin starts it, types the device name to install iperf3 the first time, and
// confirms the short slowdown. All device commands are fixed text; the peer address travels
// on stdin and is validated as a private IP first. Nothing runs on its own.

const (
	apSpeedPort       = 5201
	apSpeedSeconds    = 8
	apSpeedServerTTL  = 45
	apSpeedRunTimeout = 90 * time.Second
	apSpeedPackage    = "iperf3"
	apSpeedEntity     = "ap_speed"
	apSpeedToolEntity = "ap_speed_tool"
	apSpeedPIDFile    = "/tmp/.om-iperf3.pid"
)

var opAPSpeedCheck = readOperation("ap_speed_check", "Check iperf3",
	`if command -v iperf3 >/dev/null 2>&1; then echo installed; iperf3 --version 2>/dev/null | head -1; else echo missing; fi; true`)

// opAPSpeedInstall installs only the iperf3 package from the device's own feeds. The name is
// a constant, never from the browser.
var opAPSpeedInstall = packageOperation("ap_speed_install", "Install iperf3",
	feedInstallScript(apSpeedPackage),
	packageInstallTTL)

// The daemonised server takes both directions (up then down) and a background sleep+kill, bound to its PID, ends it after apSpeedServerTTL
// seconds even if the stop step never runs. No `timeout` applet: stock OpenWrt BusyBox lacks it.
var opAPSpeedServe = packageOperation("ap_speed_serve", "Start speed test listener",
	`iperf3 -s -D -p `+strconv.Itoa(apSpeedPort)+` --pidfile `+apSpeedPIDFile+` </dev/null >/dev/null 2>&1; `+
		`p=$(cat `+apSpeedPIDFile+` 2>/dev/null); ( sleep `+strconv.Itoa(apSpeedServerTTL)+`; [ -n "$p" ] && kill $p 2>/dev/null ) </dev/null >/dev/null 2>&1 & `+
		`sleep 1; echo started`,
	healthCheckTimeout)

var opAPSpeedStop = packageOperation("ap_speed_stop", "Stop speed test listener",
	`[ -f `+apSpeedPIDFile+` ] && kill $(cat `+apSpeedPIDFile+`) 2>/dev/null; rm -f `+apSpeedPIDFile+`; true`,
	healthCheckTimeout)

// The peer address is read from stdin; -R reverses the direction (server sends).
func apSpeedClientOp(reverse bool) operation {
	flag, name := "", "ap_speed_up"
	if reverse {
		flag, name = " -R", "ap_speed_down"
	}
	op := packageOperation(name, "Run speed test",
		`read ip; iperf3 -c "$ip" -p `+strconv.Itoa(apSpeedPort)+` -t `+strconv.Itoa(apSpeedSeconds)+` --connect-timeout 10000 -i 0 -J`+flag+` </dev/null 2>&1`,
		time.Minute)
	op.OutputLimit = 16 * 1024
	return op
}

var (
	opAPSpeedUp   = apSpeedClientOp(false)
	opAPSpeedDown = apSpeedClientOp(true)
)

var apSpeedOperations = []operation{opAPSpeedCheck, opAPSpeedInstall, opAPSpeedServe, opAPSpeedStop, opAPSpeedUp, opAPSpeedDown}

// iperfJSON is the part of `iperf3 -J` the app reads.
type iperfJSON struct {
	Error string `json:"error"`
	End   struct {
		SumSent struct {
			BitsPerSecond float64 `json:"bits_per_second"`
			Retransmits   int     `json:"retransmits"`
		} `json:"sum_sent"`
		SumReceived struct {
			BitsPerSecond float64 `json:"bits_per_second"`
		} `json:"sum_received"`
	} `json:"end"`
}

// parseIperf returns the received rate in Mbps and the sender's retransmits.
func parseIperf(out string) (mbps float64, retr int, err error) {
	start := strings.Index(out, "{")
	if start < 0 {
		return 0, 0, fmt.Errorf("no result from iperf3")
	}
	var j iperfJSON
	if e := json.Unmarshal([]byte(out[start:]), &j); e != nil {
		return 0, 0, fmt.Errorf("iperf3 result could not be read")
	}
	if j.Error != "" {
		return 0, 0, fmt.Errorf("iperf3: %s", cleanInventoryField(j.Error))
	}
	if j.End.SumReceived.BitsPerSecond <= 0 {
		return 0, 0, fmt.Errorf("iperf3 measured no traffic")
	}
	return j.End.SumReceived.BitsPerSecond / 1e6, j.End.SumSent.Retransmits, nil
}

// apSpeedVerdict is a plain-words grade of the slower direction.
func apSpeedVerdict(medium string, down, up float64) string {
	worst := down
	if up < worst {
		worst = up
	}
	switch {
	case worst >= 500:
		return "great"
	case worst >= 150:
		return "good"
	case worst >= 50:
		return "ok"
	}
	if medium == mediumCable {
		return "slow: a cable should do better, check the cable and port"
	}
	return "slow"
}

type apSpeedResult struct {
	PeerID     string    `json:"peer_id"`
	PeerName   string    `json:"peer_name"`
	Link       string    `json:"link"` // wired | wifi | unknown
	DownMbps   float64   `json:"down_mbps"`
	UpMbps     float64   `json:"up_mbps"`
	Retransmit int       `json:"retransmits"`
	Verdict    string    `json:"verdict"`
	TestedAt   time.Time `json:"tested_at"`
}

type apSpeedState struct {
	Enabled   bool            `json:"enabled"`
	Installed bool            `json:"installed"`
	Results   []apSpeedResult `json:"results"`
}

func linkWord(medium string) string {
	switch medium {
	case mediumCable:
		return "wired"
	case mediumWifiBackhaul, mediumWifi:
		return "wifi"
	}
	return "unknown"
}

// apSpeedLink reads the stored path between two devices; no path means "unknown". A cabled AP
// usually hangs off a switch or the router through other nodes, so the path is walked up the tree:
// any Wi-Fi hop makes it "wifi", all cable hops make it "wired".
func (a *app) apSpeedLink(ctx context.Context, x, y string) string {
	links, err := loadLinks(ctx, a.db)
	if err != nil {
		return "unknown"
	}
	return apSpeedPathLink(links, x, y)
}

func apSpeedPathLink(links []networkLink, x, y string) string {
	up := map[string]networkLink{}
	for _, l := range links {
		if l.ChildKind == linkClient || l.ParentKind == linkInternet {
			continue
		}
		up[l.ChildKind+":"+l.ChildID] = l
	}
	// climb returns each ancestor key with the hops taken to reach it.
	climb := func(id string) (order []string, hops map[string][]string) {
		hops = map[string][]string{}
		key, path := linkDevice+":"+id, []string{}
		for i := 0; i < 32; i++ {
			order = append(order, key)
			hops[key] = append([]string{}, path...)
			l, ok := up[key]
			if !ok {
				break
			}
			path = append(path, l.Medium)
			key = l.ParentKind + ":" + l.ParentID
		}
		return order, hops
	}
	ox, hx := climb(x)
	oy, hy := climb(y)
	for _, k := range oy {
		px, ok := hx[k]
		if !ok {
			continue
		}
		all := append(append([]string{}, px...), hy[k]...)
		if len(all) == 0 {
			return "unknown"
		}
		word := "wired"
		for _, m := range all {
			switch linkWord(m) {
			case "wifi":
				return "wifi"
			case "unknown":
				word = "unknown"
			}
		}
		return word
	}
	// No shared ancestor: both sit behind something the inventory does not hold (an unmanaged
	// switch, say). If each has a known uplink and every known hop is cable, the path is cable.
	topX, topY := hx[ox[len(ox)-1]], hy[oy[len(oy)-1]]
	if len(topX) > 0 && len(topY) > 0 {
		for _, m := range append(append([]string{}, topX...), topY...) {
			if linkWord(m) != "wired" {
				return "unknown"
			}
		}
		return "wired"
	}
	return "unknown"
}

// loadAPSpeedState reads only the store.
func (a *app) loadAPSpeedState(ctx context.Context, deviceID string) (apSpeedState, error) {
	out := apSpeedState{Enabled: apSpeedUnlocked, Results: []apSpeedResult{}}
	if raw, err := a.recordFields(ctx, deviceID, "probe", apSpeedToolEntity, apSpeedPackage); err == nil {
		out.Installed = raw["installed"] == "true"
	} else {
		var n int
		_ = a.db.QueryRow(ctx, `SELECT count(*) FROM device_records WHERE device_id=$1 AND category='device' AND entity='package' AND key=$2`,
			deviceID, apSpeedPackage).Scan(&n)
		out.Installed = n > 0
	}
	rows, err := a.db.Query(ctx, `SELECT r.key, r.fields, COALESCE(d.name,'') FROM device_records r
		LEFT JOIN devices d ON d.id::text=r.key WHERE r.device_id=$1 AND r.category='probe' AND r.entity=$2`, deviceID, apSpeedEntity)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, name string
		var raw []byte
		if err := rows.Scan(&key, &raw, &name); err != nil {
			return out, err
		}
		var f map[string]string
		if json.Unmarshal(raw, &f) != nil {
			continue
		}
		res := apSpeedResult{PeerID: key, PeerName: name, Link: f["link"], DownMbps: parseFloat(f["down_mbps"]),
			UpMbps: parseFloat(f["up_mbps"]), Retransmit: atoi(f["retransmits"]), Verdict: f["verdict"]}
		res.TestedAt, _ = time.Parse(time.RFC3339, f["tested_at"])
		out.Results = append(out.Results, res)
	}
	sort.Slice(out.Results, func(i, j int) bool { return out.Results[i].TestedAt.After(out.Results[j].TestedAt) })
	return out, rows.Err()
}

func (a *app) getAPSpeed(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_ap_speed") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	st, err := a.loadAPSpeedState(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read speed test results")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// apSpeedBusy keeps one speed test per device at a time.
var apSpeedBusy sync.Map

func apSpeedClaim(ids ...string) bool {
	claimed := []string{}
	for _, id := range ids {
		if _, loaded := apSpeedBusy.LoadOrStore(id, true); loaded {
			for _, c := range claimed {
				apSpeedBusy.Delete(c)
			}
			return false
		}
		claimed = append(claimed, id)
	}
	return true
}

func apSpeedRelease(ids ...string) {
	for _, id := range ids {
		apSpeedBusy.Delete(id)
	}
}

func (a *app) storeAPSpeedTool(ctx context.Context, deviceID string, installed bool, version string) {
	a.ingestFactRecord(ctx, ingestSourceManual, deviceID, deviceRecord{
		Category: "probe", Entity: apSpeedToolEntity, Key: apSpeedPackage,
		Fields: map[string]string{"installed": strconv.FormatBool(installed), "version": cleanInventoryField(version),
			"checked_at": time.Now().UTC().Format(time.RFC3339)},
	}, true)
}

// installAPSpeed installs iperf3 on one device. First-time test only; the admin types the
// device name and the install is audited.
func (a *app) installAPSpeed(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "install_ap_speed") || !requireOperationRoles(w, r, apSpeedOperations) {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		ConfirmName string `json:"confirm_name"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid install request")
		return
	}
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	if strings.TrimSpace(in.ConfirmName) != target.Name {
		writeError(w, http.StatusBadRequest, "type the device name to confirm the install")
		return
	}
	if !apSpeedClaim(deviceID) {
		writeError(w, http.StatusConflict, "a speed test is running on this device; wait for it to finish")
		return
	}
	defer apSpeedRelease(deviceID)
	releaseOp, claimed := a.claimOpsOrReply(w, r, "ap_speed_install", deviceID)
	if !claimed {
		return
	}
	defer releaseOp()
	w, r, end, tracked := a.trackDevice(w, r, "ap_speed_install", deviceID, target.Name, "Installing the test tool")
	if !tracked {
		return
	}
	defer end()
	ctx, cancel := context.WithTimeout(r.Context(), packageJobTimeout)
	defer cancel()
	session, err := openDeviceSession(ctx, target, packageInstallTTL)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to the device")
		return
	}
	defer session.Close()
	if res := session.runWriteFixed(opAPSpeedInstall); res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "iperf3 could not be installed: "+res.Error)
		return
	}
	chk := session.run(opAPSpeedCheck)
	installed, version := parseAPSpeedCheck(chk.Output)
	a.storeAPSpeedTool(ctx, deviceID, installed, version)
	user := currentUser(r)
	if tx, err := a.db.Begin(ctx); err == nil {
		_ = insertAuditEvent(ctx, tx, user.ID, "device.ap_speed.install", "device", deviceID, map[string]any{"package": apSpeedPackage})
		_ = tx.Commit(ctx)
	}
	if !installed {
		writeError(w, http.StatusBadGateway, "the install finished but iperf3 was not found on the device")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"installed": true, "version": version})
}

func parseAPSpeedCheck(out string) (bool, string) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "installed" {
		return false, ""
	}
	if len(lines) > 1 {
		return true, strings.TrimSpace(lines[1])
	}
	return true, ""
}

type apSpeedRunRequest struct {
	PeerID              string `json:"peer_id"`
	AcknowledgeSlowdown bool   `json:"acknowledge_slowdown"`
}

// runAPSpeed tests from device {id} (client) to peer_id (listener), both directions.
func (a *app) runAPSpeed(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "run_ap_speed") || !requireOperationRoles(w, r, apSpeedOperations) {
		return
	}
	clientID := strings.ToLower(r.PathValue("id"))
	var in apSpeedRunRequest
	if err := decodeJSONBody(w, r, 1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid speed test request")
		return
	}
	peerID := strings.ToLower(in.PeerID)
	if !validUUID(clientID) || !validUUID(peerID) || clientID == peerID {
		writeError(w, http.StatusBadRequest, "pick two different devices")
		return
	}
	if !in.AcknowledgeSlowdown {
		writeError(w, http.StatusBadRequest, "tick the confirmation: the test uses the whole link for about 20 seconds")
		return
	}
	ct, err := a.loadDeviceTarget(r.Context(), clientID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	st, err := a.loadDeviceTarget(r.Context(), peerID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	if ip := net.ParseIP(st.Address); ip == nil || !isPrivateDeviceIP(st.Address) {
		writeError(w, http.StatusConflict, "the other device has no private address")
		return
	}
	w, r, end, tracked := a.trackDevice(w, r, "ap_speed", clientID, ct.Name, "Testing the link")
	if !tracked {
		return
	}
	defer end()
	if !apSpeedClaim(clientID, peerID) {
		writeError(w, http.StatusConflict, "a speed test is already running on one of these devices")
		return
	}
	defer apSpeedRelease(clientID, peerID)
	ctx, cancel := context.WithTimeout(r.Context(), apSpeedRunTimeout)
	defer cancel()
	cs, err := openDeviceSession(ctx, ct, apSpeedRunTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to "+ct.Name)
		return
	}
	defer cs.Close()
	ss, err := openDeviceSession(ctx, st, apSpeedRunTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open a verified SSH session to "+st.Name)
		return
	}
	defer ss.Close()
	// Both ends must have iperf3: tell the page which one needs the first-time install.
	missing := []string{}
	for _, p := range []struct {
		id string
		s  *deviceSession
	}{{clientID, cs}, {peerID, ss}} {
		installed, version := parseAPSpeedCheck(p.s.run(opAPSpeedCheck).Output)
		a.storeAPSpeedTool(ctx, p.id, installed, version)
		if !installed {
			missing = append(missing, p.id)
		}
	}
	if len(missing) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "iperf3 is not installed on every device yet", "needs_install": missing})
		return
	}
	if res := ss.runWriteFixed(opAPSpeedServe); res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "the listener on "+st.Name+" did not start: "+res.Error)
		return
	}
	defer ss.runWriteFixed(opAPSpeedStop)
	peerIP := []byte(st.Address + "\n")
	upRes := cs.runWriteRaw(opAPSpeedUp, peerIP)
	if upRes.Status != "ok" {
		writeError(w, http.StatusBadGateway, "the speed test did not finish: "+upRes.Error)
		return
	}
	up, retr, err := parseIperf(upRes.Output)
	if err != nil {
		writeError(w, http.StatusBadGateway, "the speed test failed: "+err.Error()+" (check the other device's firewall allows port "+strconv.Itoa(apSpeedPort)+")")
		return
	}
	downRes := cs.runWriteRaw(opAPSpeedDown, peerIP)
	if downRes.Status != "ok" {
		writeError(w, http.StatusBadGateway, "the speed test did not finish: "+downRes.Error)
		return
	}
	down, _, err := parseIperf(downRes.Output)
	if err != nil {
		writeError(w, http.StatusBadGateway, "the speed test failed: "+err.Error())
		return
	}
	link := a.apSpeedLink(ctx, clientID, peerID)
	medium := map[string]string{"wired": mediumCable, "wifi": mediumWifi}[link]
	res := apSpeedResult{PeerID: peerID, PeerName: st.Name, Link: link, DownMbps: down, UpMbps: up, Retransmit: retr,
		Verdict: apSpeedVerdict(medium, down, up), TestedAt: time.Now().UTC()}
	a.ingestFactRecord(ctx, ingestSourceManual, clientID, deviceRecord{
		Category: "probe", Entity: apSpeedEntity, Key: peerID,
		Fields: map[string]string{"link": link, "down_mbps": strconv.FormatFloat(down, 'f', 1, 64),
			"up_mbps": strconv.FormatFloat(up, 'f', 1, 64), "retransmits": strconv.Itoa(retr), "verdict": res.Verdict,
			"tested_at": res.TestedAt.Format(time.RFC3339)},
	}, true)
	user := currentUser(r)
	if tx, err := a.db.Begin(ctx); err == nil {
		_ = insertAuditEvent(ctx, tx, user.ID, "device.ap_speed.run", "device", clientID, map[string]any{"peer": peerID, "link": link})
		_ = tx.Commit(ctx)
	}
	writeJSON(w, http.StatusOK, res)
}

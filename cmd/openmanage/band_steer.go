package main

// Band steering by OpenManage. usteer moves a 2.4 GHz client only after its signal rose 5 dB since
// it joined (a setting its ubus API ignores), so a device that joined right beside an access point
// stays on 2.4 GHz for good. Every 30 s OpenManage reads each access point and asks such a device
// itself, with an 802.11v BSS transition request. It only asks: the device decides, and nothing is
// disconnected. Every decision is stored in wifi_steer_log, which also sets the wait between asks.

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	bandSteerEvery      = 30 * time.Second
	bandSteerSettle     = 10  // seconds since joining before a device is asked
	bandSteerMinHighDBM = -70 // a 5 GHz signal usteer measured below this is too weak
	bandSteerWeakDBM    = -75 // a client this weak on 5 GHz is logged as such
	bandSteerPerPass    = 4
	bandSteerMaxMoves   = 3 // accepted asks in an hour before a device that keeps coming back is left alone
	bandSteerLogDays    = 7
	bandSteerSlow       = 5 * time.Second
	bandSteerMaxBackoff = 10 * time.Minute
	highBandMHz         = 4000
)

const (
	steerAccepted = "accepted"
	steerRefused  = "refused"
	steerNoAnswer = "no_answer"
	steerFailed   = "failed"
	steerSkipped  = "skipped"
	steerOnHigh   = "on_5ghz"
)

// The wait after an ask, by how many times in a row it got that answer. A sleeping phone often
// does not answer, so it is tried again soon; a refusal is taken seriously.
var (
	steerSilentWaits  = []time.Duration{2 * time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 6 * time.Hour}
	steerRefusedWaits = []time.Duration{30 * time.Minute, 6 * time.Hour, 24 * time.Hour}
)

type bandSteerAsk struct {
	MAC, Interface, Target string
	Signal                 int
}

// bandSteerReadOperation is the small read behind each pass: who is on which radio, for how long,
// what usteer heard and the network names. It changes nothing.
var bandSteerReadOperation = operation{
	Name: "wifi_band_steer_read", Label: "Read Wi-Fi clients for 5 GHz steering",
	Class: operationRead, Roles: readOnlyRoles,
	Timeout: healthCheckTimeout, OutputLimit: clientOutputLimit, Audit: auditBestEffort,
	command: `echo "##stations"; for i in $(iw dev 2>/dev/null | awk '$1=="Interface"{print $2}'); do iw dev "$i" station dump 2>/dev/null; done | head -c ` + strconv.Itoa(stationOutputCap) + `; ` +
		`echo "##usteer"; ubus call usteer get_clients 2>/dev/null | head -c 524288; ` +
		`for n in $(ubus list 'hostapd.*'); do echo "@@ $n"; ubus call "$n" get_clients; done; ` +
		`echo "@@ wifi"; ubus call network.wireless status 2>/dev/null | head -c ` + strconv.Itoa(wifiStatusCap) + `; true`,
}

// bandSteerOperation sends one transition request naming the 5 GHz copy of the same network on
// this access point. disassociation_imminent stays false, so a device that says no stays.
var bandSteerOperation = operation{
	Name: "wifi_band_steer", Label: "Ask a Wi-Fi client to use 5 GHz", Class: operationWrite, Roles: rolesAdmin,
	Timeout: kickTimeout, OutputLimit: 4096, Audit: auditBestEffort,
	command: `read -r p && i=$(printf '%s' "$p" | jsonfilter -e '@.iface' 2>/dev/null) && ` +
		`t=$(printf '%s' "$p" | jsonfilter -e '@.target' 2>/dev/null) && ` +
		`m=$(printf '%s' "$p" | jsonfilter -e '@.mac' 2>/dev/null) || exit 2; ` +
		`case "$i$t" in ""|*[!A-Za-z0-9_.-]*) exit 2 ;; esac; ` +
		`case "$m" in ""|*[!0-9a-f:]*) exit 2 ;; esac; ` +
		`n=$(ubus -t 3 call "hostapd.$t" rrm_nr_get_own 2>/dev/null | jsonfilter -e '@.value[2]' 2>/dev/null); ` +
		`case "$n" in ""|*[!0-9a-fA-F]*) exit 3 ;; esac; ` +
		// hostapd reports the device's answer only to subscribers, so listen while asking.
		`f=/tmp/om-steer.$$; ubus -S subscribe "hostapd.$i" >"$f" 2>/dev/null & s=$!; sleep 1; ` +
		`ubus -t 3 call "hostapd.$i" bss_transition_request "{\"addr\":\"$m\",\"disassociation_imminent\":false,` +
		`\"abridged\":true,\"validity_period\":100,\"neighbors\":[\"$n\"]}" || { kill $s; rm -f "$f"; exit 4; }; ` +
		`echo asked; k=0; while [ $k -lt 6 ]; do grep bss-transition-response "$f" | grep -i "$m" && break; sleep 1; k=$((k+1)); done; ` +
		`kill $s 2>/dev/null; rm -f "$f"`,
}

// highSightings reads the 5/6 GHz signals usteer heard on this access point's own radios.
func highSightings(output string, high map[string]string) map[string]int {
	out := map[string]int{}
	var clients map[string]map[string]struct {
		Signal *int `json:"signal"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(usteerSection(leaseSection(output)))), &clients) != nil {
		return out
	}
	for raw, nodes := range clients {
		mac, ok := normalizeMAC(raw)
		if !ok || len(out) >= usteerMaxClients {
			continue
		}
		for name, n := range nodes {
			iface, own := strings.CutPrefix(name, "hostapd.")
			if _, isHigh := high[iface]; !own || !isHigh || n.Signal == nil || *n.Signal >= 0 || *n.Signal < -127 {
				continue
			}
			if best, seen := out[mac]; !seen || *n.Signal > best {
				out[mac] = *n.Signal
			}
		}
	}
	return out
}

// logSteer stores one decision. A repeat of the newest skip for this client is not stored again.
func (a *app) logSteer(ctx context.Context, deviceID, mac, decision, reason string, signal *int, at time.Time) {
	key, err := encryptionKey()
	if err != nil {
		return
	}
	k := clientKey(key, mac)
	// A leftover entry sits beside the real access point's entries: once an hour is enough.
	if reason == steerLeftoverReason {
		var seen bool
		if err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM wifi_steer_log WHERE client_key=$1 AND device_id=$2 AND reason=$3
			AND at > $4)`, k, deviceID, reason, at.Add(-time.Hour)).Scan(&seen); err != nil || seen {
			return
		}
	}
	if decision == steerSkipped || decision == steerOnHigh {
		var last bool
		err := a.db.QueryRow(ctx, `SELECT device_id=$2 AND decision=$3 AND reason=$4 FROM wifi_steer_log
			WHERE client_key=$1 ORDER BY id DESC LIMIT 1`, k, deviceID, decision, reason).Scan(&last)
		if err == nil && last {
			return
		}
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_steer_log(at,device_id,client_key,decision,reason,signal_dbm)
		VALUES($1,$2,$3,$4,$5,$6)`, at, deviceID, k, decision, reason, signal); err != nil {
		log.Printf("band steering could not store a decision")
	}
}

// steerWaiting says whether the client's earlier asks call for leaving it alone for now. Being on
// 5 GHz clears the counts, except for a client that keeps moving and coming back.
func (a *app) steerWaiting(ctx context.Context, clientKey []byte, now time.Time) (bool, error) {
	rows, err := a.db.Query(ctx, `SELECT decision, at FROM wifi_steer_log
		WHERE client_key=$1 AND decision = ANY($2) ORDER BY id DESC LIMIT 20`,
		clientKey, []string{steerAccepted, steerRefused, steerNoAnswer, steerOnHigh})
	if err != nil {
		return false, err
	}
	type entry struct {
		Decision string
		At       time.Time
	}
	past, err := pgx.CollectRows(rows, pgx.RowToStructByPos[entry])
	if err != nil || len(past) == 0 {
		return false, err
	}
	moves := 0
	var lastMove time.Time
	for _, e := range past {
		if e.Decision == steerAccepted && now.Sub(e.At) < time.Hour {
			moves++
			if e.At.After(lastMove) {
				lastMove = e.At
			}
		}
	}
	// A device seen on 5 GHz since it agreed to move still gets a short rest if it came straight back.
	if moves > 0 && now.Sub(lastMove) < 5*time.Minute || moves >= bandSteerMaxMoves && now.Sub(lastMove) < time.Hour {
		return true, nil
	}
	newest := past[0]
	same := 0
	for _, e := range past {
		if e.Decision != newest.Decision {
			break
		}
		same++
	}
	var wait time.Duration
	switch newest.Decision {
	case steerRefused:
		wait = steerRefusedWaits[min(same, len(steerRefusedWaits))-1]
	case steerNoAnswer:
		wait = steerSilentWaits[min(same, len(steerSilentWaits))-1]
	}
	return now.Sub(newest.At) < wait, nil
}

// planBandSteer records why each 2.4 GHz client is left alone and returns the requests to send
// now. It does not need to have seen a client on 5 GHz: the client itself answers that, and a
// 2.4 GHz only device just says no or nothing, which makes the wait longer.
func (a *app) planBandSteer(ctx context.Context, deviceID, output string, now time.Time) ([]bandSteerAsk, error) {
	set, err := a.loadUsteerSettings(ctx)
	if err != nil || !set.Enabled || !set.BandSteering {
		return nil, err
	}
	key, err := encryptionKey()
	if err != nil {
		return nil, err
	}
	excluded := map[string]bool{}
	rows, err := a.db.Query(ctx, `SELECT ssid FROM wifi_roaming_excluded`)
	if err != nil {
		return nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		excluded[n] = true
	}
	ssids := parseWifiSSIDs(output)
	high := map[string]string{}    // 5/6 GHz interface -> network
	targets := map[string]string{} // network -> 5/6 GHz interface
	low := map[string]bool{}
	for iface, mhz := range parseIfaceFreqs(output) {
		switch {
		case mhz > highBandMHz && ssids[iface] != "":
			high[iface] = ssids[iface]
			if t, ok := targets[ssids[iface]]; !ok || iface < t {
				targets[ssids[iface]] = iface
			}
		case mhz > 0 && mhz <= highBandMHz:
			low[iface] = true
		}
	}
	heard := highSightings(output, high)
	stations := parseStationDump(leaseSection(output))
	var asks []bandSteerAsk
	clients := parseWifiClients(output)
	attachStations(clients, stations)
	clients, left := a.dropLeftovers(ctx, deviceID, clients)
	for _, c := range left {
		a.logSteer(ctx, deviceID, c.MAC, steerSkipped, steerLeftoverReason, c.Signal, now)
	}
	for _, c := range clients {
		if _, isHigh := high[c.Interface]; isHigh {
			reason := ""
			if c.Signal != nil && *c.Signal < bandSteerWeakDBM {
				reason = "the signal here is weak"
			}
			a.logSteer(ctx, deviceID, c.MAC, steerOnHigh, reason, c.Signal, now)
			continue
		}
		ssid := ssids[c.Interface]
		target := targets[ssid]
		if !low[c.Interface] || ssid == "" {
			continue
		}
		skip := func(reason string) { a.logSteer(ctx, deviceID, c.MAC, steerSkipped, reason, c.Signal, now) }
		secs := stations[c.MAC].ConnectedSecs
		highSignal, wasHeard := heard[c.MAC]
		switch {
		case excluded[ssid]:
			skip("the network is set to never roam")
		case target == "":
			skip("this access point has no 5 GHz copy of the network on air")
		case !c.TransitionCapable:
			skip("does not accept move requests (802.11v)")
		case c.Signal == nil || *c.Signal < set.BandSteeringMinSNR:
			skip("2.4 GHz signal is weak")
		case wasHeard && highSignal < bandSteerMinHighDBM:
			skip("5 GHz signal is weak")
		case secs != nil && *secs < bandSteerSettle:
			skip("just joined")
		default:
			waiting, err := a.steerWaiting(ctx, clientKey(key, c.MAC), now)
			if err != nil {
				return nil, err
			}
			if waiting {
				skip("asked recently")
			} else if len(asks) < bandSteerPerPass {
				asks = append(asks, bandSteerAsk{MAC: c.MAC, Interface: c.Interface, Target: target, Signal: *c.Signal})
			}
		}
	}
	return asks, nil
}

// steerAnswer reads what the device replied to the request.
func steerAnswer(output, mac string) (decision, reason string) {
	for _, line := range strings.Split(output, "\n") {
		var event struct {
			Response *struct {
				Address string `json:"address"`
				Status  int    `json:"status-code"`
			} `json:"bss-transition-response"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(line)), &event) != nil || event.Response == nil || !strings.EqualFold(event.Response.Address, mac) {
			continue
		}
		if event.Response.Status == 0 {
			return steerAccepted, ""
		}
		return steerRefused, "the device said no (status " + strconv.Itoa(event.Response.Status) + ")"
	}
	return steerNoAnswer, ""
}

// steerBackoff leaves a slow or unreachable access point alone for longer each time, up to
// bandSteerMaxBackoff, so it is not loaded every pass. In memory: a restart tries everyone once.
type steerBackoff struct {
	mu    sync.Mutex
	fails map[string]int
	next  map[string]time.Time
}

func (b *steerBackoff) due(id string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !now.Before(b.next[id])
}

func (b *steerBackoff) done(id string, ok bool, took time.Duration, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ok && took < bandSteerSlow {
		delete(b.fails, id)
		delete(b.next, id)
		return
	}
	if b.fails == nil {
		b.fails, b.next = map[string]int{}, map[string]time.Time{}
	}
	b.fails[id]++
	b.next[id] = now.Add(min(bandSteerEvery<<min(b.fails[id], 8), bandSteerMaxBackoff))
}

// steerDevice reads one access point, asks the clients that should move and records each answer.
// A request that could not be sent does not count towards the wait.
func (a *app) steerDevice(parent context.Context, deviceID string) {
	if !a.steerSlow.due(deviceID, time.Now()) || !a.deviceHasWifiRadios(parent, deviceID) || a.scheduledJobBusy(parent, deviceID) {
		return
	}
	ctx, cancel := context.WithTimeout(parent, healthCheckTimeout+bandSteerPerPass*kickTimeout)
	defer cancel()
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return
	}
	started := time.Now()
	// The pooled connection: no new SSH login, so no new lines in the device's log.
	session, err := openPooledDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		a.steerSlow.done(deviceID, false, time.Since(started), time.Now())
		return
	}
	defer session.Close()
	read := session.run(bandSteerReadOperation)
	a.steerSlow.done(deviceID, read.Status == "ok", time.Since(started), time.Now())
	if read.Status != "ok" {
		return
	}
	asks, err := a.planBandSteer(ctx, deviceID, read.Output, time.Now())
	if err != nil {
		log.Printf("band steering could not plan for device %s", deviceID)
		return
	}
	if len(asks) == 0 {
		return
	}
	release, busy, err := claimDirectOp(ctx, a.db, deviceID, "band steering")
	if err != nil || busy != "" {
		for _, ask := range asks {
			a.logSteer(ctx, deviceID, ask.MAC, steerSkipped, "another change is running on the access point", &ask.Signal, time.Now())
		}
		return
	}
	defer release()
	for _, ask := range asks {
		res := session.runWrite(bandSteerOperation, map[string]any{"iface": ask.Interface, "target": ask.Target, "mac": ask.MAC})
		decision, reason := steerFailed, "the request could not be sent"
		if res.Status == "ok" {
			decision, reason = steerAnswer(res.Output, ask.MAC)
		}
		a.logSteer(ctx, deviceID, ask.MAC, decision, reason, &ask.Signal, time.Now())
		// The audit row carries the masked hint, never the full MAC.
		a.recordToolRun(ctx, "", deviceID, "wifi_band_steer", maskMAC(ask.MAC), decision, reason)
	}
}

// bandSteerLoop is its own lane: a phone can sleep and rejoin between two client polls.
func (a *app) bandSteerLoop(ctx context.Context) {
	ticker := time.NewTicker(bandSteerEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.runDueBandSteer(ctx)
		}
	}
}

func (a *app) runDueBandSteer(ctx context.Context) {
	a.withMonitorLock(ctx, bandSteerAdvisoryLock, func(lockConn *pgx.Conn, _ monitoringSettings) {
		if _, err := lockConn.Exec(ctx, `DELETE FROM wifi_steer_log WHERE at < NOW() - make_interval(days => $1)`, bandSteerLogDays); err != nil {
			log.Printf("band steering could not prune its history")
		}
		set, err := a.loadUsteerSettings(ctx)
		if err != nil || !set.Enabled || !set.BandSteering {
			return
		}
		ids, err := queryDeviceIDs(ctx, lockConn, `SELECT d.id::text FROM devices d
			JOIN device_credentials dc ON dc.device_id=d.id ORDER BY d.created_at LIMIT 50`)
		if err != nil {
			log.Printf("band steering schedule query failed")
			return
		}
		runBounded(ctx, ids, a.steerDevice)
	})
}

type steerEntry struct {
	At          time.Time `json:"at"`
	AccessPoint string    `json:"access_point"`
	Decision    string    `json:"decision"`
	Reason      string    `json:"reason,omitempty"`
	Signal      *int      `json:"signal_dbm,omitempty"`
}

// wifiClientSteering handles GET /api/wifi-clients/{id}/steering.
func (a *app) wifiClientSteering(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !clientIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid client ID")
		return
	}
	entries, err := a.loadSteerEntries(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read steering history")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (a *app) loadSteerEntries(ctx context.Context, id string) ([]steerEntry, error) {
	rows, err := a.db.Query(ctx, `SELECT l.at, d.name, l.decision, l.reason, l.signal_dbm
		FROM wifi_steer_log l JOIN devices d ON d.id=l.device_id
		WHERE encode(l.client_key,'hex')=$1 ORDER BY l.id DESC LIMIT 50`, id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[steerEntry])
	if out == nil {
		out = []steerEntry{}
	}
	return out, err
}

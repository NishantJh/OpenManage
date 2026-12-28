package main

// Band steering by OpenManage. usteer moves a 2.4 GHz client only after its signal rose 5 dB since
// it joined (a setting its ubus API ignores), so a device that joined right beside an access point
// stays on 2.4 GHz for good. After each client poll OpenManage asks such a device itself, with an
// 802.11v BSS transition request. It only asks: the device decides, and nothing is disconnected.

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	bandSteerMinStay    = 2 * time.Minute // let a device settle before asking
	bandSteerMinHighDBM = -70             // a 5 GHz signal usteer measured below this is too weak
	bandSteerPerPoll    = 4
	highBandMHz         = 4000
)

// bandSteerGaps is the wait after the last ask, by the asks counted: a day after one, then a
// week. A device that moved and then went back by itself keeps its count, so it is not pushed back
// and forth. The count starts again once it is on 5 GHz a day or more after the last ask.
var bandSteerGaps = []time.Duration{0, 24 * time.Hour, 7 * 24 * time.Hour}

type bandSteerAsk struct {
	MAC, Interface, Target string
}

// bandSteerOperation sends one transition request naming the 5 GHz copy of the same network on
// this access point. disassociation_imminent stays false, so a device that says no stays.
var bandSteerOperation = operation{
	Name: "wifi_band_steer", Label: "Ask a Wi-Fi client to use 5 GHz", Class: operationWrite, Roles: rolesAdmin,
	Timeout: kickTimeout, OutputLimit: 1024, Audit: auditBestEffort,
	command: `read -r p && i=$(printf '%s' "$p" | jsonfilter -e '@.iface' 2>/dev/null) && ` +
		`t=$(printf '%s' "$p" | jsonfilter -e '@.target' 2>/dev/null) && ` +
		`m=$(printf '%s' "$p" | jsonfilter -e '@.mac' 2>/dev/null) || exit 2; ` +
		`case "$i$t" in ""|*[!A-Za-z0-9_.-]*) exit 2 ;; esac; ` +
		`case "$m" in ""|*[!0-9a-f:]*) exit 2 ;; esac; ` +
		`n=$(ubus -t 3 call "hostapd.$t" rrm_nr_get_own 2>/dev/null | jsonfilter -e '@.value[2]' 2>/dev/null); ` +
		`case "$n" in ""|*[!0-9a-fA-F]*) exit 3 ;; esac; ` +
		`ubus -t 3 call "hostapd.$i" bss_transition_request "{\"addr\":\"$m\",\"disassociation_imminent\":false,` +
		`\"abridged\":true,\"validity_period\":100,\"neighbors\":[\"$n\"]}" && echo asked`,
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

// planBandSteer records which clients can use 5 GHz and returns the requests to send now. The
// asks are recorded before they are sent, so a failed send is not retried at once.
func (a *app) planBandSteer(ctx context.Context, deviceID string, clients []polledClient, output string, now time.Time) ([]bandSteerAsk, error) {
	key, err := encryptionKey()
	if err != nil {
		return nil, err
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
	for mac, signal := range highSightings(output, high) {
		if _, err := a.db.Exec(ctx, `INSERT INTO wifi_band_steer(client_key,seen_high_at,high_signal_dbm)
			SELECT client_key,$2,$3 FROM wifi_clients WHERE client_key=$1
			ON CONFLICT (client_key) DO UPDATE SET seen_high_at=$2, high_signal_dbm=$3`, clientKey(key, mac), now, signal); err != nil {
			return nil, err
		}
	}
	for _, c := range clients {
		if _, isHigh := high[c.Interface]; !isHigh {
			continue
		}
		if _, err := a.db.Exec(ctx, `INSERT INTO wifi_band_steer(client_key,seen_high_at) VALUES($1,$2)
			ON CONFLICT (client_key) DO UPDATE SET seen_high_at=$2, high_signal_dbm=NULL,
				asks=CASE WHEN wifi_band_steer.asked_at < $3 THEN 0 ELSE wifi_band_steer.asks END`,
			clientKey(key, c.MAC), now, now.Add(-24*time.Hour)); err != nil {
			return nil, err
		}
	}
	set, err := a.loadUsteerSettings(ctx)
	if err != nil || !set.Enabled || !set.BandSteering {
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
	var asks []bandSteerAsk
	for _, c := range clients {
		target := targets[c.SSID]
		if len(asks) >= bandSteerPerPoll || !low[c.Interface] || target == "" || excluded[c.SSID] ||
			!c.TransitionCapable || c.Signal == nil || *c.Signal < set.BandSteeringMinSNR {
			continue
		}
		k := clientKey(key, c.MAC)
		var highSignal *int
		var askedAt *time.Time
		var count int
		var since time.Time
		err := a.db.QueryRow(ctx, `SELECT b.high_signal_dbm, b.asked_at, b.asks, s.connected_since
			FROM wifi_band_steer b JOIN wifi_client_state s ON s.client_key=b.client_key WHERE b.client_key=$1`, k).
			Scan(&highSignal, &askedAt, &count, &since)
		if err == pgx.ErrNoRows {
			continue // never seen on 5 GHz: it may not have it
		}
		if err != nil {
			return nil, err
		}
		if now.Sub(since) < bandSteerMinStay || (highSignal != nil && *highSignal < bandSteerMinHighDBM) ||
			(askedAt != nil && now.Sub(*askedAt) < bandSteerGaps[min(count, len(bandSteerGaps)-1)]) {
			continue
		}
		if _, err := a.db.Exec(ctx, `UPDATE wifi_band_steer SET asked_at=$2, asks=asks+1 WHERE client_key=$1`, k, now); err != nil {
			return nil, err
		}
		asks = append(asks, bandSteerAsk{MAC: c.MAC, Interface: c.Interface, Target: target})
	}
	return asks, nil
}

// steerBands runs after a stored client poll. It costs a device connection only when there is
// someone to ask.
func (a *app) steerBands(ctx context.Context, deviceID string, target deviceTarget, clients []polledClient, output string) {
	asks, err := a.planBandSteer(ctx, deviceID, clients, output, time.Now())
	if err != nil {
		log.Printf("band steering could not plan for device %s", deviceID)
		return
	}
	if len(asks) == 0 {
		return
	}
	release, busy, err := claimDirectOp(ctx, a.db, deviceID, "band steering")
	if err != nil || busy != "" {
		return
	}
	defer release()
	session, err := openPooledDeviceSession(ctx, target, kickTimeout)
	if err != nil {
		return
	}
	defer session.Close()
	for _, ask := range asks {
		res := session.runWrite(bandSteerOperation, map[string]any{"iface": ask.Interface, "target": ask.Target, "mac": ask.MAC})
		outcome := "asked"
		if res.Status != "ok" {
			outcome = "failed"
		}
		// The audit row carries the masked hint, never the full MAC.
		a.recordToolRun(ctx, "", deviceID, "wifi_band_steer", maskMAC(ask.MAC), outcome, "")
	}
}

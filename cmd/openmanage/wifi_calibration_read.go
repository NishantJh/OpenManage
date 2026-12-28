package main

// A calibration capture asks every access point right now. The client poll can be ten minutes old,
// and an access point the phone is not connected to remembers it (through usteer) only for a couple
// of minutes, so the stored signals often name a single access point.

import (
	"bytes"
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
)

const (
	calHeard    = "heard"
	calNotHeard = "not_heard" // usteer answered and does not know the device
	calNoUsteer = "no_usteer" // without usteer an access point only sees its own clients
	calFailed   = "failed"
)

// calibrationHearing is what one access point said about the captured device.
type calibrationHearing struct {
	id     string
	Name   string   `json:"name"`
	Status string   `json:"status"`
	DBM    *float64 `json:"dbm,omitempty"`
}

// readCalibrationAP runs the small read-only client read on one access point.
func (a *app) readCalibrationAP(ctx context.Context, deviceID string) (string, error) {
	if a.calRead != nil {
		return a.calRead(ctx, deviceID)
	}
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return "", err
	}
	session, err := openPooledDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		return "", err
	}
	defer session.Close()
	res := session.run(bandSteerReadOperation)
	if res.Status != "ok" {
		return "", errors.New("read failed")
	}
	return res.Output, nil
}

// hearingFrom picks the captured device out of one access point's answer.
func (a *app) hearingFrom(ctx context.Context, deviceID, output string, key, clientID []byte) (status string, dbm int) {
	clients := parseWifiClients(output)
	attachStations(clients, parseStationDump(leaseSection(output)))
	clients, left := a.dropLeftovers(ctx, deviceID, clients)
	heard, usteer, truncated := parseUsteerClients(leaseSection(output))
	for _, c := range left {
		heard = slices.DeleteFunc(heard, func(h usteerObs) bool { return h.MAC == c.MAC })
	}
	for _, o := range mergeSignalObs(clients, heard) {
		if bytes.Equal(clientKey(key, o.MAC), clientID) {
			return calHeard, max(o.Signal, signalFloorDBM)
		}
	}
	switch {
	case truncated:
		return calFailed, 0
	case !usteer:
		return calNoUsteer, 0
	}
	return calNotHeard, 0
}

// readHearing asks every device with Wi-Fi radios at once, sorted by name.
func (a *app) readHearing(ctx context.Context, clientID []byte) ([]calibrationHearing, error) {
	key, err := encryptionKey()
	if err != nil {
		return nil, err
	}
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name FROM devices d
		WHERE EXISTS (SELECT 1 FROM device_credentials dc WHERE dc.device_id=d.id) AND NOT d.wifi_absent
		ORDER BY d.created_at LIMIT 50`)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	var ids []string
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, err
		}
		names[id], ids = name, append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ids = slices.DeleteFunc(ids, func(id string) bool { return !a.deviceHasWifiRadios(ctx, id) })
	var mu sync.Mutex
	out := []calibrationHearing{}
	runBounded(ctx, ids, func(ctx context.Context, id string) {
		h := calibrationHearing{id: id, Name: names[id], Status: calFailed}
		if output, err := a.readCalibrationAP(ctx, id); err == nil && strings.Contains(output, "@@ hostapd.") {
			status, dbm := a.hearingFrom(ctx, id, output, key, clientID)
			h.Status = status
			if status == calHeard {
				v := math.Round(float64(dbm)*10) / 10
				h.DBM = &v
			}
		}
		mu.Lock()
		defer mu.Unlock()
		out = append(out, h)
	})
	slices.SortFunc(out, func(x, y calibrationHearing) int { return strings.Compare(x.Name, y.Name) })
	return out, nil
}

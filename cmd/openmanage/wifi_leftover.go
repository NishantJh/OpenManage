package main

// A device is on one access point at a time, but one it left without saying goodbye can go on
// listing it. Believing both made the device "roam" back and forth, showed it on the far access
// point and advised that it was clinging there.

import (
	"context"
	"log"
)

// steerLeftoverReason is why the steering log did not ask for such an entry.
const steerLeftoverReason = "old entry: the device has moved to another access point"

const (
	// An older association that moved data this recently is real (a fast transition keeps it).
	leftoverIdleMS = 30_000
	// Two reads are not taken at the same moment.
	leftoverSlackSecs = 15
)

// dropLeftovers splits off the clients this access point still lists although they have since
// associated with another one: the newer association wins, unless the older one is still busy.
// Without `iw` (no times) the access point is believed, as before.
func (a *app) dropLeftovers(ctx context.Context, deviceID string, clients []polledClient) (kept, left []polledClient) {
	key, err := encryptionKey()
	if err != nil {
		return clients, nil
	}
	for _, c := range clients {
		var newer bool
		if c.ConnectedSecs != nil && (c.InactiveMS == nil || *c.InactiveMS > leftoverIdleMS) {
			if err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM wifi_client_state WHERE client_key=$1 AND device_id<>$2
				AND assoc_started_at > NOW() - make_interval(secs => $3))`,
				clientKey(key, c.MAC), deviceID, float64(*c.ConnectedSecs-leftoverSlackSecs)).Scan(&newer); err != nil {
				log.Printf("client tracking could not check for leftover entries")
			}
		}
		if newer {
			left = append(left, c)
		} else {
			kept = append(kept, c)
		}
	}
	return kept, left
}

func attachStations(clients []polledClient, stations map[string]stationSample) {
	for i := range clients {
		if s, ok := stations[clients[i].MAC]; ok {
			clients[i].LinkRateMbps = s.LinkRateMbps
			clients[i].TxPackets = s.TxPackets
			clients[i].TxRetries = s.TxRetries
			clients[i].TxFailed = s.TxFailed
			clients[i].ConnectedSecs = s.ConnectedSecs
			clients[i].InactiveMS = s.InactiveMS
		}
	}
}

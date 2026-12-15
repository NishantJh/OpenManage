package main

import (
	"context"
	"time"
)

// Post-flash internet check for routers (audit M6). A flash can leave a router that boots,
// answers SSH and reports the right release but has no internet: a missing PPP kernel module,
// a changed interface name, a bad migration. A senior admin tests the line before calling the
// upgrade done, so for a router with a WAN the flash is not "done" until the WAN is up, a
// public address answers a ping and a name resolves. A failure marks the job needs_attention,
// which stops the rollout like any other failed check. Access points are skipped.

var (
	flashWANWait     = 3 * time.Minute // PPPoE and DHCP need a moment after boot
	flashWANInterval = 15 * time.Second
)

// judgePostFlashInternet turns one network read into a check. settled is true when the answer
// is final (good, or the wait is over); a bad read before that is retried.
func judgePostFlashInternet(h healthNet) (upgradeCheck, bool) {
	name := "Internet"
	if h.WANIface == "" {
		return upgradeCheck{name, "ok", "no internet connection is set up on this router, nothing to test"}, true
	}
	if !h.WANUp {
		d := "the " + h.WANIface + " connection is down after the flash"
		if h.WANError != "" {
			d += " (" + h.WANError + ")"
		}
		return upgradeCheck{name, "failed", d}, false
	}
	if !h.Internet.Sent || h.Internet.LossPct >= 100 {
		return upgradeCheck{name, "failed", "the connection is up but no public address answers a ping"}, false
	}
	resolved := len(h.DNS) == 0
	for _, p := range h.DNS {
		if p.Name == "openwrt.org" && p.OK {
			resolved = true
		}
	}
	if !resolved {
		return upgradeCheck{name, "failed", "the internet answers pings but names do not resolve"}, false
	}
	return upgradeCheck{name, "ok", "connection up, a public address answers and names resolve"}, true
}

// postFlashInternet runs for routers only and waits up to flashWANWait for the line to settle.
func (a *app) postFlashInternet(ctx context.Context, deviceID string) (upgradeCheck, bool) {
	var role string
	if a.db.QueryRow(ctx, `SELECT role FROM devices WHERE id=$1`, deviceID).Scan(&role) != nil || role != "router" {
		return upgradeCheck{}, false
	}
	deadline := time.Now().Add(flashWANWait)
	last := upgradeCheck{"Internet", "warning", "could not read the internet connection after the flash"}
	for {
		if c, final, ok := a.readPostFlashInternet(ctx, deviceID); ok {
			last = c
			if final {
				return c, true
			}
		}
		if time.Now().After(deadline) {
			return last, true
		}
		select {
		case <-time.After(flashWANInterval):
		case <-ctx.Done():
			return last, true
		}
	}
}

func (a *app) readPostFlashInternet(ctx context.Context, deviceID string) (upgradeCheck, bool, bool) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return upgradeCheck{}, false, false
	}
	session, err := openDeviceSession(ctx, target, netCheckTimeout)
	if err != nil {
		return upgradeCheck{}, false, false
	}
	defer session.Close()
	raw := collectHealthNet(ctx, session)
	if raw.State.Status != "ok" {
		return upgradeCheck{}, false, false
	}
	h, _ := buildHealthNet(raw, netPrev{}, time.Now().UTC())
	c, final := judgePostFlashInternet(h)
	return c, final, true
}

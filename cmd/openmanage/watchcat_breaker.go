package main

import (
	"context"
	"fmt"
	"log"
	"time"
)

// Watchcat restart cap (audit M2). Watchcat reboots the device itself, so OpenManage cannot
// see "a watchcat restart" directly. It sees uptime resets: every network check compares the
// device uptime with the last one and stores the boot times (netPrev.Reboots). When a device
// that runs watchcat restarts watchcatRestartBreakerLimit times in 24 hours, the next check
// turns watchcat off and records one change row (source "watchcat") for the attention feed.
// A restart OpenManage started (flash, restore, user reboot) counts too: three in a day is a
// problem worth a pause either way.

// deviceRestarts24h counts the stored boots of the last 24 hours (no SSH).
func (a *app) deviceRestarts24h(ctx context.Context, deviceID string) int {
	f, err := a.loadNetRecord(ctx, deviceID)
	if err != nil || f == nil {
		return 0
	}
	return countSince(parseNetPrev(f).Reboots, time.Now().UTC(), 24)
}

// watchcatBreaker is called after a stored network check. It turns watchcat off through the
// normal reversible apply when the cap is reached. A failed attempt is not retried until the
// next check, which finds the device busy or watchcat already off.
func (a *app) watchcatBreaker(ctx context.Context, deviceID string, restarts24h int) {
	if restarts24h < watchcatRestartBreakerLimit || !a.deviceHasPackage(ctx, deviceID, "watchcat") {
		return
	}
	configs, err := a.stateConfigs(ctx, []string{deviceID})
	if err != nil {
		return
	}
	sc, ok := configs[deviceID]
	if !ok {
		return
	}
	if sec, _, _, _, _, enabled := currentWatchcatSection(sc.Cfg); sec == "" || !enabled {
		return
	}
	releaseOp, busyMsg, bErr := claimDirectOp(ctx, a.db, deviceID, "watchcat")
	if bErr != nil || busyMsg != "" {
		return
	}
	defer releaseOp()
	cfg, msg := a.readVLANApplyConfig(ctx, deviceID)
	if msg != "" {
		return
	}
	var role string
	_ = a.db.QueryRow(ctx, `SELECT role FROM devices WHERE id=$1`, deviceID).Scan(&role)
	plan, pMsg := planWatchcat(cfg, role, true, 0, watchcatRequest{Enabled: false})
	if pMsg != "" {
		return
	}
	detail, digests := a.applyVLANOps(ctx, deviceID, plan.Ops, "", "")
	if digests == nil {
		log.Printf("watchcat breaker: could not turn watchcat off for device %s", deviceID)
		return
	}
	_ = detail
	if tx, err := a.db.Begin(ctx); err == nil {
		_, e1 := tx.Exec(ctx, `INSERT INTO device_changes(device_id,category,entity,key,kind,summary,new_value,source,own_change)
			VALUES($1,'services','watchcat','watchcat','removed',$2,$3,'watchcat',true)`,
			deviceID, fmt.Sprintf("Watchcat turned off after %d restarts in 24 hours", restarts24h), fmt.Sprint(restarts24h))
		e2 := insertAuditEvent(ctx, tx, "", "device.watchcat", "device", deviceID,
			map[string]any{"enabled": false, "auto_off": true, "restarts_24h": restarts24h})
		if e1 == nil && e2 == nil {
			_ = tx.Commit(ctx)
		} else {
			_ = tx.Rollback(ctx)
		}
	}
}

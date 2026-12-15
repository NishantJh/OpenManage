package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// busyKind names one group of jobs the device gate looks at. A claim can skip the group
// it is itself part of.
type busyKind int

const (
	busyRestore busyKind = iota
	busyUpgrade
	busyPackage
	busyPackageBatch
	busyWifiChange
	busyConfigChange
	busyVLAN
	busyTemplate
	busySetup
	busyDirectOp
)

type busyCheck struct {
	kind busyKind
	sql  string
	msg  string
}

// applyingNotStaleSQL is "busy" for config_changes and wifi_secret_changes: applying, and
// claimed less than staleApplyAfter ago. The claim sweeps mark older rows failed with the same
// age test, so a row is never both stale and busy, and a row stuck applying (a crash between
// claim and finish) stops blocking the device after five minutes without a restart.
var applyingNotStaleSQL = fmt.Sprintf("status='applying' AND COALESCE(applied_at,created_at) >= NOW() - INTERVAL '%d seconds'", int(staleApplyAfter.Seconds()))

// deviceBusyChecks is the one list of jobs that must not overlap on a device. Every claim
// of a device for a long job calls deviceBusy after taking lockDeviceSQL, so two claims
// cannot both see the device as idle. Add a new job table here and nowhere else.
var deviceBusyChecks = []busyCheck{
	{busyRestore, `SELECT EXISTS(SELECT 1 FROM device_restores WHERE device_id=$1 AND status='running')`, "a backup restore is running on this device"},
	{busyUpgrade, `SELECT EXISTS(SELECT 1 FROM firmware_upgrades WHERE device_id=$1
		AND status IN ('preparing','ready','flashing','verifying'))`, openUpgradeMessage},
	{busyPackage, `SELECT EXISTS(SELECT 1 FROM package_installs WHERE device_id=$1 AND status='running')
		OR EXISTS(SELECT 1 FROM package_removals WHERE device_id=$1 AND status='running')
		OR EXISTS(SELECT 1 FROM wifi_package_upgrades WHERE device_id=$1 AND status='running')`, packageInstallBusyMessage},
	{busyPackageBatch, `SELECT EXISTS(SELECT 1 FROM package_reinstall_batches WHERE device_id=$1 AND status='running')`, packageInstallBusyMessage},
	{busyWifiChange, `SELECT EXISTS(SELECT 1 FROM wifi_secret_changes WHERE device_id=$1 AND ` + applyingNotStaleSQL + `)`, wifiChangeBusyMessage},
	{busyConfigChange, `SELECT EXISTS(SELECT 1 FROM config_changes WHERE device_id=$1 AND ` + applyingNotStaleSQL + `)`, "another configuration change is running on this device"},
	{busyVLAN, `SELECT EXISTS(SELECT 1 FROM vlan_apply_runs WHERE router_device_id=$1 AND status IN ('applying','undoing'))`, "a router VLAN apply is running on this device"},
	{busyVLAN, `SELECT EXISTS(SELECT 1 FROM vlan_ap_apply_runs WHERE ap_device_id=$1 AND status IN ('applying','undoing'))`, "an access-point VLAN apply is running on this device"},
	{busyVLAN, `SELECT EXISTS(SELECT 1 FROM vlan_ssid_runs WHERE ap_device_id=$1 AND status IN ('applying','undoing'))`, "a Wi-Fi mapping change is running on this device"},
	{busyVLAN, `SELECT EXISTS(SELECT 1 FROM vlan2_runs WHERE device_id=$1 AND status IN ('applying','undoing'))`, "a VLAN phase 2 change is running on this device"},
	{busyVLAN, `SELECT EXISTS(SELECT 1 FROM vlan_path_tests WHERE status='running' AND (router_device_id=$1 OR ap_device_id=$1))`, "a tagged-path test is running on this device"},
	{busyTemplate, `SELECT EXISTS(SELECT 1 FROM template_runs WHERE target_id=$1 AND status='applying')`, "a template copy is running on this device"},
	{busySetup, `SELECT EXISTS(SELECT 1 FROM setup_runs WHERE device_id=$1 AND status='applying')`, "a device setup is running on this device"},
	{busyDirectOp, `SELECT EXISTS(SELECT 1 FROM device_direct_ops WHERE device_id=$1)`, "another device operation is running on this device"},
}

// deviceBusy returns the reason the device cannot take a new job, or "". Call it after
// lockDeviceSQL (or claimDevice). Pass the kinds the caller's own job belongs to in skip:
// the firmware flash skips busyUpgrade because its upgrade row is already open, and a
// package-batch step skips busyPackageBatch because its batch is running.
func deviceBusy(ctx context.Context, tx pgx.Tx, deviceID string, skip ...busyKind) (string, error) {
next:
	for _, q := range deviceBusyChecks {
		for _, k := range skip {
			if k == q.kind {
				continue next
			}
		}
		var busy bool
		if err := tx.QueryRow(ctx, q.sql, deviceID).Scan(&busy); err != nil {
			return "", err
		}
		if busy {
			return q.msg, nil
		}
	}
	return "", nil
}

// claimDevice takes the per-device lock, runs sweep (clean-up of stale rows that would
// otherwise block the claim; may be nil), then runs the busy check. It returns
// pgx.ErrNoRows when the device does not exist.
func claimDevice(ctx context.Context, tx pgx.Tx, deviceID string, sweep func() error, skip ...busyKind) (string, error) {
	var locked int
	if err := tx.QueryRow(ctx, lockDeviceSQL, deviceID).Scan(&locked); err != nil {
		return "", err
	}
	if sweep != nil {
		if err := sweep(); err != nil {
			return "", err
		}
	}
	return deviceBusy(ctx, tx, deviceID, skip...)
}

// claimDirectOp claims a device for a synchronous direct-write handler (such as HTTPS cert,
// watchcat, IGMP snooping, flow offload, or avahi install) by committing a live row in
// device_direct_ops under claimDevice. Call the returned release func in defer.
func claimDirectOp(ctx context.Context, db *pgxpool.Pool, deviceID, kind string) (func(), string, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback(ctx)
	busyMsg, err := claimDevice(ctx, tx, deviceID, nil)
	if err != nil {
		return nil, "", err
	}
	if busyMsg != "" {
		return nil, busyMsg, nil
	}
	var opID int64
	if err := tx.QueryRow(ctx, `INSERT INTO device_direct_ops(device_id, kind) VALUES($1, $2) RETURNING id`, deviceID, kind).Scan(&opID); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, "another device operation is running on this device", nil
		}
		return nil, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, "", err
	}
	return func() {
		rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = db.Exec(rctx, `DELETE FROM device_direct_ops WHERE id=$1`, opID)
	}, "", nil
}

// claimOpsOrReply claims every listed device for one synchronous write handler (reboot,
// mesh apply, SSH keys, package installs) so nothing else can start on them meanwhile. On a
// busy or missing device it writes the error reply itself and returns ok=false. Call the
// returned release func in defer. Devices are claimed in sorted order; a failed claim
// releases the ones already taken.
func (a *app) claimOpsOrReply(w http.ResponseWriter, r *http.Request, kind string, ids ...string) (func(), bool) {
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	var releases []func()
	releaseAll := func() {
		for _, f := range releases {
			f()
		}
	}
	for i, id := range sorted {
		if i > 0 && id == sorted[i-1] {
			continue
		}
		rel, busy, err := claimDirectOp(r.Context(), a.db, id, kind)
		if err != nil {
			releaseAll()
			if errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusNotFound, "device not found")
			} else {
				writeError(w, http.StatusInternalServerError, "could not lock the device")
			}
			return nil, false
		}
		if busy != "" {
			releaseAll()
			writeError(w, http.StatusConflict, "the device is busy ("+busy+"); try again when that finishes")
			return nil, false
		}
		releases = append(releases, rel)
	}
	return releaseAll, true
}

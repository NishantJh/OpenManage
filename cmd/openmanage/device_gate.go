package main

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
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

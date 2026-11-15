package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"strings"
)

// Outside-change check (docs/device-data.md S3). The status poll already holds one SSH session.
// In it we read a stamp of /etc/config (file names, modification times, sizes; no content). If
// the stamp differs from the stored one, the same session also runs `uci export`, and the export
// is ingested with source outside_change. Everything here is read-only toward the device.
var configStampOperation = operation{
	Name: "config_stamp", Label: "Configuration stamp", Class: operationRead,
	Roles: readOnlyRoles, Timeout: healthCheckTimeout, OutputLimit: healthOutputLimit,
	Audit: auditBestEffort, command: "stat -c '%n %Y %s' /etc/config/*",
}

// configCheck is what the poll session read for the outside-change check. Export is empty when
// the stamp matched, the device was busy, or a read failed.
type configCheck struct {
	Stamp  string
	Export string
}

// configStampDigest turns the stat output into a short stable value. Empty output gives "".
func configStampDigest(out string) string {
	out = strings.TrimSpace(out)
	if out == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(out))
	return hex.EncodeToString(sum[:16])
}

// readConfigCheck runs in the poll session. It skips the export while a change, restore or
// flash holds the device, so a read inside a rollback window is never stored.
func (a *app) readConfigCheck(ctx context.Context, session *deviceSession, deviceID string) configCheck {
	if ctx.Err() != nil {
		return configCheck{}
	}
	res := session.run(configStampOperation)
	if res.Status != "ok" {
		return configCheck{}
	}
	stamp := configStampDigest(res.Output)
	if stamp == "" {
		return configCheck{}
	}
	var stored string
	if err := a.db.QueryRow(ctx, `SELECT config_stamp FROM devices WHERE id=$1`, deviceID).Scan(&stored); err != nil || stored == stamp {
		return configCheck{}
	}
	if a.scheduledJobBusy(ctx, deviceID) {
		return configCheck{}
	}
	exp := session.run(configExportOperation)
	if exp.Status != "ok" {
		return configCheck{}
	}
	return configCheck{Stamp: stamp, Export: exp.Output}
}

// ingestOutsideChange stores the export taken by the poll and remembers the stamp. The stamp is
// saved only after the export is stored, so a failed store is retried on the next poll. An
// unchanged export (our own change, already captured) only refreshes the verified time.
func (a *app) ingestOutsideChange(ctx context.Context, deviceID string, c configCheck) {
	if c.Export == "" || c.Stamp == "" {
		return
	}
	source := ingestSourceOutsideChange
	var have bool
	if err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM config_snapshots WHERE device_id=$1)`, deviceID).Scan(&have); err != nil {
		return
	}
	if !have {
		source = ingestSourcePoll // first read is a baseline, not a change
	}
	if _, fail := a.ingestConfigExportAs(ctx, source, deviceID, "", false, c.Export); fail != nil {
		log.Printf("outside-change check: could not store the export")
		return
	}
	if _, err := a.db.Exec(ctx, `UPDATE devices SET config_stamp=$2 WHERE id=$1`, deviceID, c.Stamp); err != nil {
		log.Printf("outside-change check: could not save the stamp")
	}
}

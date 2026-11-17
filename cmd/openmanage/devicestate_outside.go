package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"net/http"
	"strings"
	"time"
)

// Outside-change check (docs/device-data.md S3). The status poll already holds one SSH session.
// In it we read a stamp of /etc/config: one content digest per file (no content leaves the
// device). If the stamp differs from the stored one, the same session also runs `uci export`,
// and the export is ingested with source outside_change. Everything here is read-only toward
// the device.
//
// The command uses only what stock OpenWrt has: shell builtins plus the BusyBox sha256sum
// applet, with md5sum as fallback (both default y in OpenWrt 23.05, 24.10 and 25.12; `stat` is
// default n, store review R1). A file no tool could digest prints a "nohash" line, so a missing
// tool is reported and never looks like "nothing changed".
const configStampDir = "/etc/config"

// One line is about 85 bytes (digest, path), so this holds some 700 config files.
const configStampOutputLimit = 64 * 1024

var configStampOperation = operation{
	Name: "config_stamp", Label: "Configuration stamp", Class: operationRead,
	Roles: readOnlyRoles, Timeout: healthCheckTimeout, OutputLimit: configStampOutputLimit,
	Audit: auditBestEffort,
	command: `for f in ` + configStampDir + `/*; do [ -f "$f" ] || continue; ` +
		`sha256sum "$f" 2>/dev/null || md5sum "$f" 2>/dev/null || echo "nohash $f"; done`,
}

// Why the outside-change check could not run. Stored in the device/config check record.
const (
	configCheckNoTool       = "no_tool"       // neither sha256sum nor md5sum on the device
	configCheckNoFiles      = "no_files"      // no file under /etc/config
	configCheckBadOutput    = "bad_output"    // the stamp command printed something else
	configCheckStampFailed  = "stamp_failed"  // the stamp command did not finish
	configCheckExportFailed = "export_failed" // changed, but `uci export` did not finish
	configCheckStoreFailed  = "store_failed"  // changed, but the export could not be stored
)

// configCheck is what the poll session read for the outside-change check. Ran is false when
// the check was skipped (poll out of time, device busy with a change): the stored check state
// is then left alone. Problem names why a check that ran did not work. Export is set only when
// the stamp changed and the export was read.
type configCheck struct {
	Ran     bool
	Problem string
	Stamp   string
	Export  string
	// ExportAt is when the export read began.
	ExportAt time.Time
}

// parseConfigStamp reads the stamp command output: lines of "<digest>  <path>" as BusyBox
// sha256sum and md5sum print them. It returns a short stable stamp, or the reason there is none.
func parseConfigStamp(out string) (stamp, problem string) {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "nohash ") {
			return "", configCheckNoTool
		}
		digest, path, ok := strings.Cut(line, " ")
		path = strings.TrimLeft(path, " *")
		if !ok || !isHexDigest(digest) || !strings.HasPrefix(path, configStampDir+"/") {
			return "", configCheckBadOutput
		}
		lines = append(lines, digest+" "+path)
	}
	if len(lines) == 0 {
		return "", configCheckNoFiles
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:16]), ""
}

// isHexDigest reports an md5 (32) or sha256 (64) digest in lower-case hex.
func isHexDigest(s string) bool {
	if len(s) != 32 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// readConfigCheck runs in the poll session. It skips the export while a change, restore or
// flash holds the device, so a read inside a rollback window is never stored. Every way the
// check can fail is named in Problem; the poll stores it (storeConfigCheckState).
func (a *app) readConfigCheck(ctx context.Context, session *deviceSession, deviceID string) configCheck {
	if ctx.Err() != nil {
		return configCheck{}
	}
	res := session.run(configStampOperation)
	if res.Status != "ok" {
		if ctx.Err() != nil {
			return configCheck{} // the poll ran out of time, not a broken check
		}
		return configCheck{Ran: true, Problem: configCheckStampFailed}
	}
	stamp, problem := parseConfigStamp(res.Output)
	if problem != "" {
		return configCheck{Ran: true, Problem: problem}
	}
	var stored string
	if err := a.db.QueryRow(ctx, `SELECT config_stamp FROM devices WHERE id=$1`, deviceID).Scan(&stored); err != nil {
		log.Printf("outside-change check: could not read the stored stamp")
		return configCheck{}
	}
	if stored == stamp {
		return configCheck{Ran: true, Stamp: stamp}
	}
	if a.scheduledJobBusy(ctx, deviceID) {
		return configCheck{}
	}
	exportAt := time.Now()
	exp := session.run(configExportOperation)
	if exp.Status != "ok" || strings.TrimSpace(exp.Output) == "" {
		if ctx.Err() != nil {
			return configCheck{}
		}
		return configCheck{Ran: true, Problem: configCheckExportFailed}
	}
	return configCheck{Ran: true, Stamp: stamp, Export: exp.Output, ExportAt: exportAt}
}

// ingestOutsideChange stores the export taken by the poll and remembers the stamp. The stamp is
// saved only after the export is stored, so a failed store is retried on the next poll. An
// unchanged export (our own change, already captured) only refreshes the verified time. It
// returns false when a changed export could not be stored.
func (a *app) ingestOutsideChange(ctx context.Context, deviceID string, c configCheck) bool {
	if c.Export == "" || c.Stamp == "" {
		return true
	}
	source := ingestSourceOutsideChange
	var have bool
	if err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM config_snapshots WHERE device_id=$1)`, deviceID).Scan(&have); err != nil {
		log.Printf("outside-change check: could not read the stored snapshots")
		return false
	}
	if !have {
		source = ingestSourcePoll // first read is a baseline, not a change
	}
	res, fail := a.ingestConfigRead(ctx, configRead{Source: source, DeviceID: deviceID, Text: c.Export, StartedAt: c.ExportAt})
	if fail != nil {
		log.Printf("outside-change check: could not store the export")
		return false
	}
	if res.Stale {
		// A newer read is stored already. Leave the old stamp so the next poll reads again.
		return true
	}
	if _, err := a.db.Exec(ctx, `UPDATE devices SET config_stamp=$2 WHERE id=$1`, deviceID, c.Stamp); err != nil {
		log.Printf("outside-change check: could not save the stamp")
		return false
	}
	return true
}

// entityConfigCheck is the stored state of the outside-change check: device / config check
// (key "check"), fields state (ok, failed) and reason. A fact, so it never deletes config.
const entityConfigCheck = "config check"

// storeConfigCheckState records whether the outside-change check worked on this poll, so a
// check that cannot run is shown (attention card, device page) and never fails silently.
func (a *app) storeConfigCheckState(ctx context.Context, deviceID string, c configCheck, stored bool) {
	if !c.Ran {
		return
	}
	f := map[string]string{"state": "ok", "reason": ""}
	switch {
	case c.Problem != "":
		f["state"], f["reason"] = "failed", c.Problem
	case !stored:
		f["state"], f["reason"] = "failed", configCheckStoreFailed
	}
	// Unchanged state is not rewritten: read_at then says since when the check has been failing.
	var state, reason string
	err := a.db.QueryRow(ctx, `SELECT COALESCE(fields->>'state',''), COALESCE(fields->>'reason','') FROM device_records
		WHERE device_id=$1 AND category='device' AND entity=$2 AND key='check'`, deviceID, entityConfigCheck).Scan(&state, &reason)
	if err == nil && state == f["state"] && reason == f["reason"] {
		return
	}
	rec := deviceRecord{Category: "device", Entity: entityConfigCheck, Key: "check", Fields: f}
	if err := a.ingestRecords(ctx, ingestSourcePoll, deviceID, recordWrite{Records: []deviceRecord{rec}}); err != nil {
		log.Printf("outside-change check: could not store the check state for device %s", deviceID)
	}
}

// configCheckProblem is one device whose outside-change check did not work on its last poll.
type configCheckProblem struct {
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	Reason     string    `json:"reason"`
	Detail     string    `json:"detail"`
	At         time.Time `json:"at"`
}

// configCheckProblems reads the stored check state. deviceID "" means every device. Devices
// that are not answering are left out: their own card already says so.
func (a *app) configCheckProblems(ctx context.Context, deviceID string) ([]configCheckProblem, error) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, COALESCE(r.fields->>'reason',''), r.read_at
		FROM device_records r JOIN devices d ON d.id=r.device_id
		WHERE r.category='device' AND r.entity=$2 AND r.key='check' AND r.fields->>'state'='failed'
			AND d.status IN ('online','degraded') AND ($1 = '' OR d.id::text = $1)
		ORDER BY d.name, d.id`, deviceID, entityConfigCheck)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []configCheckProblem{}
	for rows.Next() {
		var p configCheckProblem
		if err := rows.Scan(&p.DeviceID, &p.DeviceName, &p.Reason, &p.At); err != nil {
			return nil, err
		}
		p.Detail = configCheckDetail(p.Reason)
		out = append(out, p)
	}
	return out, rows.Err()
}

// configCheckDetail says in plain words why the check did not work and what to do.
func configCheckDetail(reason string) string {
	switch reason {
	case configCheckNoTool:
		return "This device has no sha256sum or md5sum tool, so OpenManage cannot notice settings changed outside OpenManage. Standard OpenWrt has both; install one on the device."
	case configCheckNoFiles:
		return "OpenManage found no settings files in /etc/config on this device, so it cannot notice settings changed outside OpenManage."
	case configCheckExportFailed:
		return "The settings on this device changed, but OpenManage could not read them. It tries again at the next check."
	case configCheckStoreFailed:
		return "The settings on this device changed, but OpenManage could not save what it read. It tries again at the next check."
	}
	return "The check for settings changed outside OpenManage did not work on the last try. It tries again at the next check."
}

// noteReadStored records the outcome of storing a read that is not the poll (Refresh, backup,
// editor and Wi-Fi reads) in the same device / config check record, so a device whose reads
// cannot be stored shows the card instead of failing in the log only (store review R20). A good
// store clears only a failure of this kind.
func (a *app) noteReadStored(ctx context.Context, deviceID string, fail *captureFailure) {
	ctx = context.WithoutCancel(ctx)
	if fail != nil {
		if fail.status == http.StatusInternalServerError {
			a.storeConfigCheckState(ctx, deviceID, configCheck{Ran: true}, false)
		}
		return
	}
	var reason string
	err := a.db.QueryRow(ctx, `SELECT COALESCE(fields->>'reason','') FROM device_records
		WHERE device_id=$1 AND category='device' AND entity=$2 AND key='check' AND fields->>'state'='failed'`, deviceID, entityConfigCheck).Scan(&reason)
	if err == nil && reason == configCheckStoreFailed {
		a.storeConfigCheckState(ctx, deviceID, configCheck{Ran: true}, true)
	}
}

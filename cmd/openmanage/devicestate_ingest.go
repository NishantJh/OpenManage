package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Sources: where a read of a device came from (docs/device-data.md section 3.1).
const (
	ingestSourcePoll          = "poll"
	ingestSourceScheduled     = "scheduled"
	ingestSourceManual        = "manual"
	ingestSourceBackup        = "backup"
	ingestSourceRefresh       = "refresh"
	ingestSourceApply         = "apply"
	ingestSourceRestore       = "restore"
	ingestSourceFlash         = "flash"
	ingestSourceOutsideChange = "outside_change"
	// ingestSourceRebuild marks records rebuilt from a stored snapshot, with no device read.
	ingestSourceRebuild = "rebuild"
)

const deviceChangesKeepDays = 90

// defaultIngestSource names the source when a caller did not say: OpenManage's own change is
// "apply", a signed-in user's read is "manual", a scheduler's is "scheduled".
func defaultIngestSource(userID string, ownChange bool) string {
	switch {
	case ownChange:
		return ingestSourceApply
	case userID == "":
		return ingestSourceScheduled
	}
	return ingestSourceManual
}

// deviceIngestLockSQL serialises every store write for one device (store review R6): two reads
// of the same device stored at once would both diff against the same "previous" and write
// duplicate snapshots and change rows. An advisory lock, so it never waits on a device row that
// a long job holds. Held until the transaction ends.
const deviceIngestLockSQL = `SELECT pg_advisory_xact_lock(hashtextextended('device-ingest:'||$1::text, 0))`

// configRead is one full `uci export` text read from a device, on its way into the store.
type configRead struct {
	Source, DeviceID, UserID string
	// OwnChange marks a read taken right after OpenManage applied a change, which is not drift.
	OwnChange bool
	Text      string
	// StartedAt is when the read of the device began. Zero means "just now". A read that began
	// before the newest stored read is older news: it is not stored (see captureResult.Stale).
	StartedAt time.Time
}

// ingestConfigExportAs stores a read whose start time the caller does not know.
func (a *app) ingestConfigExportAs(ctx context.Context, source, deviceID, userID string, ownChange bool, output string) (captureResult, *captureFailure) {
	return a.ingestConfigRead(ctx, configRead{Source: source, DeviceID: deviceID, UserID: userID, OwnChange: ownChange, Text: output})
}

// ingestConfigRead is the one place a `uci export` text becomes stored device state (design:
// docs/device-data.md, slices S0 and S1). Every path that reads a device's full configuration
// ends here. In one transaction, under the per-device ingest lock, it stores the snapshot
// (history, for diffs and restore), rewrites the typed records, adds a plain change row per
// difference, bumps the state version, and drops the network-state cache. It never touches a
// device.
func (a *app) ingestConfigRead(ctx context.Context, read configRead) (captureResult, *captureFailure) {
	source, deviceID, userID, ownChange, output := read.Source, read.DeviceID, read.UserID, read.OwnChange, read.Text
	var out captureResult
	cfg, err := parseUCIExport(output)
	if err != nil {
		return out, &captureFailure{http.StatusBadGateway, "the device did not return a UCI configuration export", "not_uci"}
	}
	if !fullUCIExport(cfg) {
		return out, &captureFailure{http.StatusBadGateway, "the device returned only part of its configuration", "partial_export"}
	}
	key, err := encryptionKey()
	if err != nil {
		return out, &captureFailure{status: http.StatusServiceUnavailable, msg: "SSH operations are disabled: server encryption key is not configured"}
	}
	digest := configDigest(key, output)
	storeFailed := &captureFailure{status: http.StatusInternalServerError, msg: "could not store the configuration snapshot"}
	newRecords := buildDeviceRecords(cfg, key)

	tx, err := a.db.Begin(ctx)
	if err != nil {
		return out, storeFailed
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, deviceIngestLockSQL, deviceID); err != nil {
		return out, storeFailed
	}
	// readAt is NULL (the database's NOW()) unless the caller said when the read began.
	var readAt *time.Time
	if !read.StartedAt.IsZero() {
		t := read.StartedAt.Truncate(time.Microsecond)
		readAt = &t
	}
	var prevID int64
	var prevDigest string
	var prevCiphertext []byte
	var prevReadAt time.Time
	err = tx.QueryRow(ctx, `SELECT id, digest, ciphertext, read_at FROM config_snapshots WHERE device_id=$1
		ORDER BY captured_at DESC, id DESC LIMIT 1`, deviceID).Scan(&prevID, &prevDigest, &prevCiphertext, &prevReadAt)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		out.First = true
	case err != nil:
		return out, &captureFailure{status: http.StatusInternalServerError, msg: "could not load the previous snapshot"}
	}
	if !out.First && readAt != nil && readAt.Before(prevReadAt) {
		// A newer read is already stored (for example the read taken after an apply, while this
		// one was taken before it). Storing this one would put old settings back as "newest".
		out.Stale = true
		if err := scanConfigSnapshot(tx.QueryRow(ctx, `SELECT `+configSnapshotColumns+` FROM config_snapshots WHERE id=$1`, prevID), &out.Snapshot); err != nil {
			return out, storeFailed
		}
		return out, nil
	}
	// A read that is not OpenManage's own change, taken while a change, restore or flash holds the
	// device, can see a half-applied state that is then undone. It would store a false "changed
	// outside OpenManage" row (store review R5). Skip it like a stale read; the next read after
	// the job stores it.
	if !ownChange && !out.First && prevDigest != digest {
		if reason, berr := deviceBusy(ctx, tx, deviceID); berr != nil || reason != "" {
			out.Stale = true
			if err := scanConfigSnapshot(tx.QueryRow(ctx, `SELECT `+configSnapshotColumns+` FROM config_snapshots WHERE id=$1`, prevID), &out.Snapshot); err != nil {
				return out, storeFailed
			}
			return out, nil
		}
	}

	var changes []deviceChange
	var devName string
	if !out.First && prevDigest == digest {
		err = scanConfigSnapshot(tx.QueryRow(ctx, `UPDATE config_snapshots SET last_verified_at=NOW(), read_at=LEAST(COALESCE($3, NOW()), NOW()), source=$2 WHERE id=$1
			RETURNING `+configSnapshotColumns, prevID, source, readAt), &out.Snapshot)
	} else {
		if !out.First {
			out.Changed = true
			if prevText, derr := openSecret(key, prevCiphertext, configSnapshotAAD(deviceID)); derr == nil {
				if prevCfg, perr := parseUCIExport(string(prevText)); perr == nil {
					diffs := diffUCI(prevCfg, cfg)
					out.ChangeCount = len(diffs)
					if source == ingestSourceOutsideChange && onlyScheduledWifiToggle(ctx, tx, prevCfg, cfg, diffs) {
						source = ingestSourceScheduled
						ownChange = true
					}
					_ = tx.QueryRow(ctx, `SELECT name FROM devices WHERE id=$1`, deviceID).Scan(&devName)
					changes = diffDeviceRecords(devName, buildDeviceRecords(prevCfg, key), newRecords)
				}
			}
		}
		var ciphertext []byte
		ciphertext, err = sealSecret(key, []byte(output), configSnapshotAAD(deviceID))
		if err == nil {
			err = scanConfigSnapshot(tx.QueryRow(ctx, `INSERT INTO config_snapshots(device_id,captured_by,digest,size_bytes,option_count,ciphertext,drift,source,read_at)
				VALUES($1,NULLIF($2,'')::uuid,$3,$4,$5,$6,$7,$8,LEAST(COALESCE($9, NOW()), NOW()))
				RETURNING `+configSnapshotColumns,
				deviceID, userID, digest, len(output), len(cfg), ciphertext, out.Changed && !ownChange, source, readAt), &out.Snapshot)
		}
		if err == nil {
			_, err = tx.Exec(ctx, `DELETE FROM config_snapshots WHERE device_id=$1 AND id NOT IN (
				SELECT id FROM config_snapshots WHERE device_id=$1 ORDER BY captured_at DESC, id DESC
				LIMIT (SELECT snapshot_retention FROM monitoring_settings WHERE id=TRUE))`,
				deviceID)
		}
	}
	if err == nil {
		err = writeDeviceChanges(ctx, tx, deviceID, out.Snapshot.ID, source, ownChange, changes)
	}
	recordsWritten := false
	if err == nil {
		// Records are rewritten when the config changed, and also when the stored ones were built
		// from another snapshot or by an older parser (store review R2), so the store catches up
		// on the next read.
		var builtFrom int64
		var builtVersion int
		err = tx.QueryRow(ctx, `SELECT COALESCE(records_snapshot_id,0), records_version FROM devices WHERE id=$1`, deviceID).Scan(&builtFrom, &builtVersion)
		if err == nil && (out.First || out.Changed || builtFrom != out.Snapshot.ID || builtVersion != recordsVersion) {
			err = writeDeviceRecords(ctx, tx, deviceID, source, newRecords)
			recordsWritten = true
		}
		if err == nil && recordsWritten {
			err = markRecordsBuilt(ctx, tx, deviceID, out.Snapshot.ID)
		}
	}
	if err == nil && (recordsWritten || len(changes) > 0) {
		err = bumpStateVersion(ctx, tx)
	}
	if err == nil && (userID != "" || out.First || out.Changed) {
		err = insertAuditEvent(ctx, tx, userID, "device.config_snapshot", "device", deviceID, map[string]any{
			"snapshot_id": out.Snapshot.ID, "first": out.First, "changed": out.Changed, "change_count": out.ChangeCount,
			"size_bytes": out.Snapshot.SizeBytes, "scheduled": userID == "", "source": source,
		})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		log.Printf("config ingest: the read of device %s (source %s) could not be stored: %s", deviceID, source, storeErrClass(err))
		return out, storeFailed
	}
	a.invalidateNetworkState()
	return out, nil
}

// onlyScheduledWifiToggle reports whether every changed UCI option between prevCfg and cfg is
// wireless.<sec>.disabled for an SSID currently governed by a Wi-Fi schedule or pause. When true,
// the change came from OpenManage's cron block rather than an unrecorded outside edit.
func onlyScheduledWifiToggle(ctx context.Context, tx pgx.Tx, prevCfg, cfg uciConfig, diffs []configChange) bool {
	if len(diffs) == 0 {
		return false
	}
	checked := map[string]bool{}
	for _, d := range diffs {
		parts := strings.Split(d.Path, ".")
		if len(parts) != 3 || parts[0] != "wireless" || parts[2] != "disabled" {
			return false
		}
		secPath := parts[0] + "." + parts[1]
		ssid := cfg[secPath+".ssid"]
		if ssid == "" {
			ssid = prevCfg[secPath+".ssid"]
		}
		if ssid == "" {
			return false
		}
		if checked[ssid] {
			continue
		}
		var active bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(
			SELECT 1 FROM wifi_schedules
			WHERE ssid=$1 AND (enabled OR (paused_until IS NOT NULL AND paused_until > NOW() - INTERVAL '1 hour'))
		)`, ssid).Scan(&active); err != nil || !active {
			return false
		}
		checked[ssid] = true
	}
	return true
}

// fullUCIExport says whether a parsed export looks like a whole device configuration. Every
// OpenWrt device has the network and system packages; text without them is a partial export,
// and storing it would delete records and raise false "Removed ..." rows (store review R28).
func fullUCIExport(cfg uciConfig) bool {
	var network, system bool
	for path := range cfg {
		network = network || strings.HasPrefix(path, "network.")
		system = system || strings.HasPrefix(path, "system.")
		if network && system {
			return true
		}
	}
	return false
}

// markRecordsBuilt notes which snapshot and parser version a device's config records now match.
func markRecordsBuilt(ctx context.Context, tx pgx.Tx, deviceID string, snapshotID int64) error {
	_, err := tx.Exec(ctx, `UPDATE devices SET records_snapshot_id=$2, records_version=$3 WHERE id=$1`, deviceID, snapshotID, recordsVersion)
	return err
}

// staleRecordsSQL lists devices whose newest snapshot is not the one their config records were
// built from, or whose records were built by another parser version.
const staleRecordsSQL = `SELECT d.id, s.id, s.ciphertext FROM devices d
	JOIN LATERAL (SELECT id, ciphertext FROM config_snapshots WHERE device_id=d.id
		ORDER BY captured_at DESC, id DESC LIMIT 1) s ON true
	WHERE d.records_snapshot_id IS DISTINCT FROM s.id OR d.records_version <> $1`

// rebuildStaleRecords rebuilds typed config records from each device's newest stored snapshot
// where they are missing or out of date (store review R2). It runs once at startup, reads only
// the database, never contacts a device, and writes no change rows: the config did not change.
func (a *app) rebuildStaleRecords(ctx context.Context) {
	key, err := encryptionKey()
	if err != nil {
		return
	}
	type stale struct {
		deviceID   string
		snapshotID int64
		ciphertext []byte
	}
	rows, err := a.db.Query(ctx, staleRecordsSQL, recordsVersion)
	if err != nil {
		log.Printf("device records: could not list devices to rebuild")
		return
	}
	var todo []stale
	for rows.Next() {
		var s stale
		if err := rows.Scan(&s.deviceID, &s.snapshotID, &s.ciphertext); err != nil {
			rows.Close()
			log.Printf("device records: could not list devices to rebuild")
			return
		}
		todo = append(todo, s)
	}
	if err := rows.Err(); err != nil {
		log.Printf("device records rebuild query: %v", err)
	}
	rows.Close()
	rebuilt := 0
	for _, s := range todo {
		text, err := openSecret(key, s.ciphertext, configSnapshotAAD(s.deviceID))
		if err != nil {
			log.Printf("device records: snapshot of device %s could not be opened; records not rebuilt", s.deviceID)
			continue
		}
		cfg, err := parseUCIExport(string(text))
		if err != nil || !fullUCIExport(cfg) {
			log.Printf("device records: snapshot of device %s is not a full configuration; records not rebuilt", s.deviceID)
			continue
		}
		if err := a.rebuildRecordsFromSnapshot(ctx, s.deviceID, s.snapshotID, buildDeviceRecords(cfg, key)); err != nil {
			log.Printf("device records: could not rebuild records of device %s", s.deviceID)
			continue
		}
		rebuilt++
	}
	if rebuilt > 0 {
		log.Printf("device records: rebuilt for %d device(s) from stored snapshots", rebuilt)
		a.invalidateNetworkState()
	}
}

func (a *app) rebuildRecordsFromSnapshot(ctx context.Context, deviceID string, snapshotID int64, recs []deviceRecord) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, deviceIngestLockSQL, deviceID); err != nil {
		return err
	}
	// Skip when a newer read arrived since the list was taken: that ingest wrote the records.
	var newest int64
	if err := tx.QueryRow(ctx, `SELECT id FROM config_snapshots WHERE device_id=$1 ORDER BY captured_at DESC, id DESC LIMIT 1`, deviceID).Scan(&newest); err != nil {
		return err
	}
	if newest != snapshotID {
		return nil
	}
	if err := writeDeviceRecords(ctx, tx, deviceID, ingestSourceRebuild, recs); err != nil {
		return err
	}
	if err := markRecordsBuilt(ctx, tx, deviceID, snapshotID); err != nil {
		return err
	}
	if err := bumpStateVersion(ctx, tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// invalidateNetworkState drops the cached network snapshot so the next page load sees what was
// just stored.
func (a *app) invalidateNetworkState() {
	a.netState.mu.Lock()
	a.netState.at = time.Time{}
	a.netState.mu.Unlock()
}

// writeDeviceRecords makes the stored config records match the newest read: upsert what is
// present, delete config records that are gone. first_seen survives; the raw history stays in
// config_snapshots. Facts and observations are other domains and are left alone.
func writeDeviceRecords(ctx context.Context, tx pgx.Tx, deviceID, source string, recs []deviceRecord) error {
	if err := upsertDeviceRecords(ctx, tx, deviceID, source, recs, false); err != nil {
		return err
	}
	return deleteMissingRecords(ctx, tx, deviceID, recs, isConfigRecord)
}

// upsertDeviceRecords writes records in one statement. merge keeps fields an earlier source
// stored and only overwrites the ones named now (facts come from several sources).
func upsertDeviceRecords(ctx context.Context, tx pgx.Tx, deviceID, source string, recs []deviceRecord, merge bool) error {
	if len(recs) == 0 {
		return nil
	}
	cats, ents, keys, fields := make([]string, len(recs)), make([]string, len(recs)), make([]string, len(recs)), make([]string, len(recs))
	for i, r := range recs {
		b, err := json.Marshal(r.Fields)
		if err != nil {
			return err
		}
		cats[i], ents[i], keys[i], fields[i] = r.Category, r.Entity, r.Key, string(b)
	}
	set := "fields=EXCLUDED.fields"
	if merge {
		set = "fields=device_records.fields || EXCLUDED.fields"
	}
	_, err := tx.Exec(ctx, `INSERT INTO device_records(device_id,category,entity,key,fields,source,read_at)
		SELECT $1,t.c,t.e,t.k,t.f::jsonb,$6,NOW() FROM unnest($2::text[],$3::text[],$4::text[],$5::text[]) AS t(c,e,k,f)
		ON CONFLICT (device_id,category,entity,key) DO UPDATE
		SET `+set+`, source=EXCLUDED.source, read_at=NOW(), last_seen=NOW()`,
		deviceID, cats, ents, keys, fields, source)
	return err
}

// deleteMissingRecords removes stored records the caller owns (owns says which) that the newest
// read no longer has.
func deleteMissingRecords(ctx context.Context, tx pgx.Tx, deviceID string, recs []deviceRecord, owns func(category, entity string) bool) error {
	keep := map[string]bool{}
	for _, r := range recs {
		keep[r.id()] = true
	}
	rows, err := tx.Query(ctx, `SELECT category,entity,key FROM device_records WHERE device_id=$1`, deviceID)
	if err != nil {
		return err
	}
	var dc, de, dk []string
	for rows.Next() {
		var r deviceRecord
		if err := rows.Scan(&r.Category, &r.Entity, &r.Key); err != nil {
			rows.Close()
			return err
		}
		if owns(r.Category, r.Entity) && !keep[r.id()] {
			dc, de, dk = append(dc, r.Category), append(de, r.Entity), append(dk, r.Key)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(dc) == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM device_records WHERE device_id=$1 AND (category,entity,key) IN (
		SELECT * FROM unnest($2::text[],$3::text[],$4::text[]))`, deviceID, dc, de, dk)
	return err
}

// writeDeviceChanges adds one row per change. Each row is written under its own savepoint: a row
// PostgreSQL will not take is logged and skipped, so it can never fail the snapshot and records
// stored in the same transaction (store review R7).
func writeDeviceChanges(ctx context.Context, tx pgx.Tx, deviceID string, snapshotID int64, source string, ownChange bool, changes []deviceChange) error {
	for _, c := range changes {
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := sp.Exec(ctx, `INSERT INTO device_changes(device_id,snapshot_id,category,entity,key,field,kind,summary,old_value,new_value,source,own_change)
			VALUES($1,NULLIF($2::bigint,0),$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
			deviceID, snapshotID, c.Category, c.Entity, cleanText(c.Key), cleanText(c.Field), c.Kind,
			cleanText(c.Summary), cleanText(c.Old), cleanText(c.New), source, ownChange); err != nil {
			if rerr := sp.Rollback(ctx); rerr != nil {
				return rerr
			}
			log.Printf("device changes: one change row for device %s could not be stored (%s); the read is kept", deviceID, storeErrClass(err))
			continue
		}
		if err := sp.Commit(ctx); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `DELETE FROM device_changes WHERE device_id=$1 AND created_at < NOW() - make_interval(days => $2)`, deviceID, deviceChangesKeepDays)
	return err
}

// cleanText makes any device text safe to store: PostgreSQL refuses invalid UTF-8 and NUL bytes
// in text and JSON, and one refused value would fail the whole read (store review R7).
func cleanText(v string) string {
	if utf8.ValidString(v) && !strings.ContainsRune(v, 0) {
		return v
	}
	return strings.ReplaceAll(strings.ToValidUTF8(v, "\uFFFD"), "\x00", "\uFFFD")
}

// storeErrClass names a store failure for the log without quoting any value: the PostgreSQL
// error code, a timeout, or "other".
func storeErrClass(err error) string {
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr):
		return "database error " + pgErr.Code
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "timed out"
	}
	return "other error"
}

// deviceChange is one difference between two reads, in plain words. Old and New never hold a
// secret: secret options are digests, and digest changes are summarised without values.
type deviceChange struct {
	Category, Entity, Key, Field, Kind string
	Summary, Old, New                  string
}

// diffDeviceRecords lists what differs between two sets of records, sorted by address.
func diffDeviceRecords(devName string, before, after []deviceRecord) []deviceChange {
	if devName == "" {
		devName = "the device"
	}
	old := map[string]deviceRecord{}
	for _, r := range before {
		old[r.id()] = r
	}
	cur := map[string]deviceRecord{}
	for _, r := range after {
		cur[r.id()] = r
	}
	var out []deviceChange
	for id, n := range cur {
		o, ok := old[id]
		if !ok {
			out = append(out, deviceChange{n.Category, n.Entity, n.Key, "", "added",
				"New " + recordLabel(n) + " on " + devName, "", ""})
			continue
		}
		for _, f := range changedFields(o.Fields, n.Fields) {
			out = append(out, fieldChange(devName, o, n, f))
		}
	}
	for id, o := range old {
		if _, ok := cur[id]; !ok {
			out = append(out, deviceChange{o.Category, o.Entity, o.Key, "", "removed",
				"Removed " + recordLabel(o) + " from " + devName, "", ""})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return a.Category+a.Entity+a.Key+a.Field+a.Kind < b.Category+b.Entity+b.Key+b.Field+b.Kind
	})
	return out
}

func changedFields(a, b map[string]string) []string {
	seen := map[string]bool{}
	var out []string
	for f, v := range a {
		if b[f] != v {
			seen[f] = true
			out = append(out, f)
		}
	}
	for f := range b {
		if _, ok := a[f]; !ok && !seen[f] {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}

func fieldChange(dev string, o, n deviceRecord, field string) deviceChange {
	c := deviceChange{Category: n.Category, Entity: n.Entity, Key: n.Key, Field: field, Kind: "changed"}
	ov, nv := o.Fields[field], n.Fields[field]
	switch {
	case strings.HasSuffix(field, "_digest"):
		opt := strings.TrimSuffix(field, "_digest")
		what := "Setting " + opt
		if opt == "key" || strings.Contains(opt, "psk") || strings.Contains(opt, "pass") {
			what = "Password"
		}
		c.Summary = fmt.Sprintf("%s changed for %s on %s (value not shown)", what, recordLabel(n), dev)
	case n.Category == "wifi" && n.Entity == "radio" && field == "channel":
		c.Summary = fmt.Sprintf("Channel %s → %s on %s %s radio", showVal(ov), showVal(nv), dev, bandName(n.Fields["band"]))
		c.Old, c.New = ov, nv
	case n.Category == "wifi" && n.Entity == "network on AP" && field == "disabled":
		state := "on"
		if nv == "1" {
			state = "off"
		}
		c.Summary = fmt.Sprintf("%s turned %s (%s)", recordLabel(n), state, dev)
		c.Old, c.New = ov, nv
	case n.Category == "device" && n.Entity == "device" && field == "release":
		c.Summary = fmt.Sprintf("Release %s → %s on %s", showVal(ov), showVal(nv), dev)
		c.Old, c.New = ov, nv
	case n.Category == "device" && n.Entity == "package" && field == "version":
		c.Summary = fmt.Sprintf("Package %s %s → %s on %s", n.Key, showVal(ov), showVal(nv), dev)
		c.Old, c.New = ov, nv
	default:
		c.Summary = fmt.Sprintf("%s: %s %s → %s on %s", capFirst(recordLabel(n)), field, showVal(ov), showVal(nv), dev)
		c.Old, c.New = clipValue(ov), clipValue(nv)
	}
	return c
}

// changeLineWithoutValues is the change line for roles that may not see setting values (every
// role but Admin): what changed and where, never from what to what. Added and removed lines
// name only the record; secret changes already say "value not shown".
func changeLineWithoutValues(dev, category, entity, key, field, kind, summary string) string {
	if kind != "changed" || field == "" || strings.HasSuffix(field, "_digest") {
		return summary
	}
	if dev == "" {
		dev = "the device"
	}
	r := deviceRecord{Category: category, Entity: entity, Key: key}
	label := recordLabel(r)
	if ssid, _, ok := strings.Cut(key, "@"); ok && category == "wifi" && entity == "network on AP" {
		label = "Wi-Fi network " + ssid
	}
	return fmt.Sprintf("Setting %s changed for %s on %s", field, label, dev)
}

func showVal(v string) string {
	if v == "" {
		return "(none)"
	}
	return clipValue(v)
}

// clipValue shortens a value for a change line. It cuts between characters, never inside one.
func clipValue(v string) string {
	v = strings.ReplaceAll(cleanText(v), "\n", ", ")
	if len(v) > 60 {
		cut := 57
		for cut > 0 && !utf8.RuneStart(v[cut]) {
			cut--
		}
		return v[:cut] + "..."
	}
	return v
}

func capFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// recordLabel names a record the way a person would.
func recordLabel(r deviceRecord) string {
	switch r.Category + "/" + r.Entity {
	case "wifi/network on AP":
		if r.Fields["ssid"] != "" {
			return "Wi-Fi network " + r.Fields["ssid"]
		}
	case "wifi/radio":
		if b := r.Fields["band"]; b != "" {
			return bandName(b) + " radio"
		}
		return "radio " + r.Key
	case "network/interface":
		return "network interface " + r.Key
	case "network/VLAN":
		return "VLAN " + r.Key
	case "network/route":
		return "route " + r.Key
	case "addresses/subnet":
		return "address pool " + r.Key
	case "addresses/reservation":
		if n := r.Fields["name"]; n != "" {
			return "address reservation " + n
		}
		return "address reservation " + r.Key
	case "firewall/zone":
		return "firewall zone " + r.Key
	case "firewall/forwarding":
		return "firewall forwarding " + r.Key
	case "firewall/rule":
		return "firewall rule " + r.Key
	case "firewall/redirect":
		return "port forward " + r.Key
	case "system/settings":
		return "system settings"
	case "device/device":
		return "device details"
	case "device/package":
		return "package " + r.Key
	}
	return "setting " + r.Key
}

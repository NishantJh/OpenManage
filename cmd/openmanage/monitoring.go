package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	monitorPollInterval       = 15 * time.Second
	monitorBatchLimit         = 5
	monitorWorkers            = 3
	monitorAdvisoryLock int64 = 0x4f50454e4d4f4e
	// bandSteerAdvisoryLock guards the 5 GHz steering lane the same way.
	bandSteerAdvisoryLock int64 = 0x4f50454e425354
	// trackingAdvisoryLock is the same guard for the tracking lane (client and usage polls),
	// which runs on its own ticker so a slow backup cannot delay client tracking.
	trackingAdvisoryLock int64 = 0x4f50454e545243
	monitorCheckTimeout        = 20 * time.Second
)

type monitoringSettings struct {
	Enabled         bool `json:"enabled"`
	IntervalSeconds int  `json:"interval_seconds"`
	// SnapshotsEnabled turns on scheduled configuration snapshots, independently of
	// health monitoring; SnapshotIntervalSeconds is how often each device is exported.
	SnapshotsEnabled        bool `json:"snapshots_enabled"`
	SnapshotIntervalSeconds int  `json:"snapshot_interval_seconds"`
	// SnapshotRetention is how many configuration snapshots are kept per device (5 to 500).
	// It is independent of BackupRetention: snapshots and backups are separate stores.
	SnapshotRetention int `json:"snapshot_retention"`
	// BackupsEnabled turns on scheduled device configuration backups (archives);
	// BackupIntervalSeconds is at least one day.
	BackupsEnabled        bool `json:"backups_enabled"`
	BackupIntervalSeconds int  `json:"backup_interval_seconds"`
	// BackupRetention is how many unpinned backups are kept per device (1 to 20).
	BackupRetention int `json:"backup_retention"`
	// BackupRetentionManual and BackupRetentionChange are the same limit (1 to 20) for
	// backups taken by hand and for automatic before-a-change backups. Each source has its own.
	BackupRetentionManual int `json:"backup_retention_manual"`
	BackupRetentionChange int `json:"backup_retention_change"`
	// ClientTrackingEnabled turns on Wi-Fi client tracking for the device location
	// map; ClientPollIntervalSeconds is how often each AP is asked for its clients.
	ClientTrackingEnabled     bool      `json:"client_tracking_enabled"`
	ClientPollIntervalSeconds int       `json:"client_poll_interval_seconds"`
	UpdatedAt                 time.Time `json:"updated_at"`
	// RoamHistoryDays is how long Wi-Fi association (roam) events are kept, 1 to 365.
	RoamHistoryDays int `json:"roam_history_days"`
	// AlertDestinationID names the chat/push destination for device status alerts; nil means off.
	AlertDestinationID *string `json:"alert_destination_id"`
	// UsageTrackingEnabled turns on per-interface byte counting (bandwidth tracking).
	UsageTrackingEnabled bool `json:"usage_tracking_enabled"`
	// SiteHistoryEnabled is opt-in (default off) daily top-domain rollup per device.
	SiteHistoryEnabled bool `json:"site_history_enabled"`
	// Weekly digest schedule. Weekday is ISO 1=Monday ... 7=Sunday; Hour is 0-23 on the
	// server clock. ServerTime is a display-only formatted server time, not a column.
	DigestEnabled    bool       `json:"digest_enabled"`
	DigestWeekday    int        `json:"digest_weekday"`
	DigestHour       int        `json:"digest_hour"`
	DigestLastSentAt *time.Time `json:"digest_last_sent_at,omitempty"`
	// DigestTZ is the IANA zone the digest day and hour use; empty = server clock.
	DigestTZ   string `json:"digest_tz"`
	ServerTime string `json:"server_time,omitempty"`
}

const monitoringSettingsColumns = `enabled, interval_seconds, snapshots_enabled, snapshot_interval_seconds,
	client_tracking_enabled, client_poll_interval_seconds, updated_at, backups_enabled, backup_interval_seconds, backup_retention, roam_history_days, alert_destination_id::text, usage_tracking_enabled,
	digest_enabled, digest_weekday, digest_hour, digest_last_sent_at, site_history_enabled, snapshot_retention, backup_retention_manual, backup_retention_change`

func scanMonitoringSettings(row pgx.Row, s *monitoringSettings) error {
	return row.Scan(&s.Enabled, &s.IntervalSeconds, &s.SnapshotsEnabled, &s.SnapshotIntervalSeconds,
		&s.ClientTrackingEnabled, &s.ClientPollIntervalSeconds, &s.UpdatedAt, &s.BackupsEnabled, &s.BackupIntervalSeconds, &s.BackupRetention, &s.RoamHistoryDays, &s.AlertDestinationID, &s.UsageTrackingEnabled,
		&s.DigestEnabled, &s.DigestWeekday, &s.DigestHour, &s.DigestLastSentAt, &s.SiteHistoryEnabled, &s.SnapshotRetention, &s.BackupRetentionManual, &s.BackupRetentionChange)
}

type monitoringCheck struct {
	ID         int64     `json:"id"`
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	Status     string    `json:"status"`
	Reason     string    `json:"reason"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	DurationMS int64     `json:"duration_ms"`
}

func (a *app) getMonitoringSettings(w http.ResponseWriter, r *http.Request) {
	var settings monitoringSettings
	err := scanMonitoringSettings(a.db.QueryRow(r.Context(), `SELECT `+monitoringSettingsColumns+`
		FROM monitoring_settings WHERE id=TRUE`), &settings)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load monitoring settings")
		return
	}
	settings.ServerTime = digestServerTime(time.Now())
	_ = a.db.QueryRow(r.Context(), `SELECT digest_tz FROM monitoring_settings WHERE id=TRUE`).Scan(&settings.DigestTZ)
	writeJSON(w, http.StatusOK, settings)
}

func (a *app) updateMonitoringSettings(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "update_monitoring_settings") {
		return
	}
	// The snapshot fields are optional so older clients keep the current values.
	var in struct {
		Enabled                   bool    `json:"enabled"`
		IntervalSeconds           int     `json:"interval_seconds"`
		SnapshotsEnabled          *bool   `json:"snapshots_enabled"`
		SnapshotIntervalSeconds   *int    `json:"snapshot_interval_seconds"`
		ClientTrackingEnabled     *bool   `json:"client_tracking_enabled"`
		ClientPollIntervalSeconds *int    `json:"client_poll_interval_seconds"`
		BackupsEnabled            *bool   `json:"backups_enabled"`
		BackupIntervalSeconds     *int    `json:"backup_interval_seconds"`
		BackupRetention           *int    `json:"backup_retention"`
		SnapshotRetention         *int    `json:"snapshot_retention"`
		BackupRetentionManual     *int    `json:"backup_retention_manual"`
		BackupRetentionChange     *int    `json:"backup_retention_change"`
		RoamHistoryDays           *int    `json:"roam_history_days"`
		UsageTrackingEnabled      *bool   `json:"usage_tracking_enabled"`
		SiteHistoryEnabled        *bool   `json:"site_history_enabled"`
		DigestEnabled             *bool   `json:"digest_enabled"`
		DigestWeekday             *int    `json:"digest_weekday"`
		DigestHour                *int    `json:"digest_hour"`
		DigestTZ                  *string `json:"digest_tz"`
		// AlertDestinationID: absent keeps the value, "" turns alerts off.
		AlertDestinationID *string `json:"alert_destination_id"`
	}
	if err := decodeJSONBody(w, r, monitoringBodyLimit, &in); err != nil {
		if errors.Is(err, errTrailingJSON) {
			writeError(w, http.StatusBadRequest, "request must contain a single JSON object")
		} else {
			writeError(w, http.StatusBadRequest, "invalid monitoring settings")
		}
		return
	}
	if in.IntervalSeconds < 60 || in.IntervalSeconds > 3600 {
		writeError(w, http.StatusBadRequest, "monitoring interval must be between 60 and 3600 seconds")
		return
	}
	if in.SnapshotIntervalSeconds != nil && (*in.SnapshotIntervalSeconds < 900 || *in.SnapshotIntervalSeconds > 86400) {
		writeError(w, http.StatusBadRequest, "snapshot interval must be between 900 and 86400 seconds")
		return
	}
	if in.ClientPollIntervalSeconds != nil && (*in.ClientPollIntervalSeconds < clientPollMin || *in.ClientPollIntervalSeconds > clientPollMax) {
		writeError(w, http.StatusBadRequest, "client poll interval must be between 60 and 600 seconds")
		return
	}
	if in.BackupIntervalSeconds != nil && (*in.BackupIntervalSeconds < 86400 || *in.BackupIntervalSeconds > 2592000) {
		writeError(w, http.StatusBadRequest, "backup interval must be between 1 and 30 days")
		return
	}
	if in.BackupRetention != nil && (*in.BackupRetention < minBackupRetention || *in.BackupRetention > maxBackupRetention) {
		writeError(w, http.StatusBadRequest, "backup retention must be between 1 and 20")
		return
	}
	for _, v := range []*int{in.BackupRetentionManual, in.BackupRetentionChange} {
		if v != nil && (*v < minBackupRetention || *v > maxBackupRetention) {
			writeError(w, http.StatusBadRequest, "backup retention must be between 1 and 20")
			return
		}
	}
	if in.SnapshotRetention != nil && (*in.SnapshotRetention < minSnapshotRetention || *in.SnapshotRetention > maxSnapshotRetention) {
		writeError(w, http.StatusBadRequest, "snapshot retention must be between 5 and 500")
		return
	}
	if in.RoamHistoryDays != nil && (*in.RoamHistoryDays < minRoamHistoryDays || *in.RoamHistoryDays > maxRoamHistoryDays) {
		writeError(w, http.StatusBadRequest, "roam history must be kept between 1 and 365 days")
		return
	}
	if in.AlertDestinationID != nil && *in.AlertDestinationID != "" && !validUUID(strings.ToLower(*in.AlertDestinationID)) {
		writeError(w, http.StatusBadRequest, "invalid alert destination")
		return
	}
	if in.DigestTZ != nil && *in.DigestTZ != "" && !validNightZone(*in.DigestTZ) {
		writeError(w, http.StatusBadRequest, "unknown time zone for the digest")
		return
	}
	if in.DigestWeekday != nil && (*in.DigestWeekday < 1 || *in.DigestWeekday > 7) {
		writeError(w, http.StatusBadRequest, "digest weekday must be between 1 (Monday) and 7 (Sunday)")
		return
	}
	if in.DigestHour != nil && (*in.DigestHour < 0 || *in.DigestHour > 23) {
		writeError(w, http.StatusBadRequest, "digest hour must be between 0 and 23")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save monitoring settings")
		return
	}
	defer tx.Rollback(r.Context())
	var settings monitoringSettings
	err = scanMonitoringSettings(tx.QueryRow(r.Context(), `UPDATE monitoring_settings
		SET enabled=$1, interval_seconds=$2, snapshots_enabled=COALESCE($3, snapshots_enabled),
			snapshot_interval_seconds=COALESCE($4, snapshot_interval_seconds),
			client_tracking_enabled=COALESCE($5, client_tracking_enabled),
			client_poll_interval_seconds=COALESCE($6, client_poll_interval_seconds),
			backups_enabled=COALESCE($7, backups_enabled), backup_interval_seconds=COALESCE($8, backup_interval_seconds),
			backup_retention=COALESCE($9, backup_retention),
			roam_history_days=COALESCE($10, roam_history_days),
			alert_destination_id=CASE WHEN $11::text IS NULL THEN alert_destination_id ELSE NULLIF($11::text,'')::uuid END,
			usage_tracking_enabled=COALESCE($12, usage_tracking_enabled),
			digest_enabled=COALESCE($13, digest_enabled),
			digest_weekday=COALESCE($14, digest_weekday),
			digest_hour=COALESCE($15, digest_hour),
			site_history_enabled=COALESCE($16, site_history_enabled),
			snapshot_retention=COALESCE($17, snapshot_retention),
			backup_retention_manual=COALESCE($18, backup_retention_manual),
			backup_retention_change=COALESCE($19, backup_retention_change), updated_at=NOW()
		WHERE id=TRUE
		RETURNING `+monitoringSettingsColumns, in.Enabled, in.IntervalSeconds, in.SnapshotsEnabled, in.SnapshotIntervalSeconds,
		in.ClientTrackingEnabled, in.ClientPollIntervalSeconds, in.BackupsEnabled, in.BackupIntervalSeconds, in.BackupRetention, in.RoamHistoryDays, in.AlertDestinationID, in.UsageTrackingEnabled,
		in.DigestEnabled, in.DigestWeekday, in.DigestHour, in.SiteHistoryEnabled, in.SnapshotRetention, in.BackupRetentionManual, in.BackupRetentionChange), &settings)
	if err == nil && in.DigestTZ != nil {
		_, err = tx.Exec(r.Context(), `UPDATE monitoring_settings SET digest_tz=$1 WHERE id=TRUE`, *in.DigestTZ)
	}
	if err == nil {
		err = tx.QueryRow(r.Context(), `SELECT digest_tz FROM monitoring_settings WHERE id=TRUE`).Scan(&settings.DigestTZ)
	}
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, user.ID, "monitoring.settings.update", "monitoring", "settings",
			map[string]any{"enabled": settings.Enabled, "interval_seconds": settings.IntervalSeconds,
				"snapshots_enabled": settings.SnapshotsEnabled, "snapshot_interval_seconds": settings.SnapshotIntervalSeconds,
				"client_tracking_enabled": settings.ClientTrackingEnabled, "client_poll_interval_seconds": settings.ClientPollIntervalSeconds,
				"roam_history_days": settings.RoamHistoryDays, "backups_enabled": settings.BackupsEnabled, "backup_interval_seconds": settings.BackupIntervalSeconds,
				"backup_retention": settings.BackupRetention, "snapshot_retention": settings.SnapshotRetention, "backup_retention_manual": settings.BackupRetentionManual, "backup_retention_change": settings.BackupRetentionChange, "alerts_enabled": settings.AlertDestinationID != nil,
				"usage_tracking_enabled": settings.UsageTrackingEnabled,
				"digest_enabled":         settings.DigestEnabled, "digest_weekday": settings.DigestWeekday, "digest_hour": settings.DigestHour, "digest_tz": settings.DigestTZ})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save monitoring settings and audit event")
		return
	}
	settings.ServerTime = digestServerTime(time.Now())
	writeJSON(w, http.StatusOK, settings)
}

func (a *app) listMonitoringHistory(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			writeError(w, http.StatusBadRequest, "limit must be between 1 and 100")
			return
		}
		limit = n
	}
	rows, err := a.db.Query(r.Context(), `SELECT c.id, c.device_id::text, d.name, c.status,
		c.reason, c.started_at, c.finished_at, c.duration_ms
		FROM monitoring_checks c JOIN devices d ON d.id=c.device_id
		ORDER BY c.finished_at DESC, c.id DESC LIMIT $1`, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load monitoring history")
		return
	}
	defer rows.Close()
	out := make([]monitoringCheck, 0, limit)
	for rows.Next() {
		var c monitoringCheck
		if err := rows.Scan(&c.ID, &c.DeviceID, &c.DeviceName, &c.Status, &c.Reason,
			&c.StartedAt, &c.FinishedAt, &c.DurationMS); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read monitoring history")
			return
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not read monitoring history")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *app) monitorLoop(ctx context.Context) {
	ticker := time.NewTicker(monitorPollInterval)
	defer ticker.Stop()
	lastPrune := time.Time{}
	lastSQMTuner := time.Time{}
	log.Printf("persistent monitoring scheduler started")
	var trackingWG sync.WaitGroup
	trackingWG.Add(1)
	go func() {
		defer trackingWG.Done()
		a.trackingLoop(ctx)
	}()
	trackingWG.Add(1)
	go func() {
		defer trackingWG.Done()
		a.internetHealthLoop(ctx)
	}()
	trackingWG.Add(1)
	go func() {
		defer trackingWG.Done()
		a.bandSteerLoop(ctx)
	}()
	defer trackingWG.Wait()
	for {
		select {
		case <-ctx.Done():
			log.Printf("persistent monitoring scheduler stopped")
			return
		case <-ticker.C:
			if lastPrune.IsZero() || time.Since(lastPrune) >= 24*time.Hour {
				a.pruneMonitoringHistory(ctx)
				lastPrune = time.Now()
			}
			if lastSQMTuner.IsZero() || time.Since(lastSQMTuner) >= time.Hour {
				a.runDueSQMTests(ctx)
				a.runDueSQMNight(ctx)
				lastSQMTuner = time.Now()
			}
			a.runDueMonitoringChecks(ctx)
		}
	}
}

func (a *app) pruneMonitoringHistory(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	// Keep a bounded, useful history without requiring a separate maintenance service.
	_, _ = a.db.Exec(ctx, "DELETE FROM monitoring_checks WHERE finished_at < NOW() - INTERVAL '30 days'")
	_, _ = a.db.Exec(ctx, "DELETE FROM sessions WHERE expires_at <= NOW()")
	a.pruneWifiClients(ctx)
	a.pruneAuditEvents(parent)
	a.pruneLinkEvidence(parent)
	a.pruneClientLinks(parent)
	a.pruneInternetHealth(ctx)
}

// auditRetentionDays is how long the audit log is kept (decided 2026-11-23). The list route pages
// by time, so older rows simply stop appearing; nothing else reads them.
const auditRetentionDays = 90

// pruneAuditEvents deletes audit events older than auditRetentionDays and returns how many went.
func (a *app) pruneAuditEvents(parent context.Context) int64 {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	tag, err := a.db.Exec(ctx, `DELETE FROM audit_events WHERE created_at < NOW() - make_interval(days => $1)`, auditRetentionDays)
	if err != nil {
		return 0
	}
	return tag.RowsAffected()
}

// trackingLoop is the second lane: client and usage polls. They feed the map and roaming
// history, so they must not wait behind health checks, snapshots or backups.
func (a *app) trackingLoop(ctx context.Context) {
	ticker := time.NewTicker(monitorPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.runDueTracking(ctx)
		}
	}
}

// withMonitorLock takes a PostgreSQL session-level advisory lock on a dedicated connection
// outside the pool, so a second OpenManage instance started during an upgrade or recovery
// does not poll twice and slow SSH sweeps never hold a pooled connection (AUD-025).
func (a *app) withMonitorLock(ctx context.Context, lockID int64, fn func(*pgx.Conn, monitoringSettings)) {
	lockCtx, lockCancel := context.WithTimeout(ctx, 3*time.Second)
	lockConn, err := pgx.ConnectConfig(lockCtx, a.db.Config().ConnConfig.Copy())
	lockCancel()
	if err != nil {
		return
	}
	var locked bool
	if err := lockConn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", lockID).Scan(&locked); err != nil || !locked {
		closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = lockConn.Close(closeCtx)
		cancel()
		return
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var unlocked bool
		if err := lockConn.QueryRow(unlockCtx, "SELECT pg_advisory_unlock($1)", lockID).Scan(&unlocked); err != nil || !unlocked {
			log.Printf("monitoring advisory lock release failed; closing backend connection")
		}
		_ = lockConn.Close(unlockCtx)
	}()

	var settings monitoringSettings
	settingsCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	err = scanMonitoringSettings(lockConn.QueryRow(settingsCtx, `SELECT `+monitoringSettingsColumns+`
		FROM monitoring_settings WHERE id=TRUE`), &settings)
	cancel()
	if err != nil {
		return
	}
	fn(lockConn, settings)
}

// runDueMonitoringChecks runs due health checks and, separately opt-in, due
// configuration snapshots and backups.
func (a *app) runDueMonitoringChecks(ctx context.Context) {
	a.withMonitorLock(ctx, monitorAdvisoryLock, func(lockConn *pgx.Conn, settings monitoringSettings) {
		if settings.Enabled {
			a.runMonitoringBatch(ctx, lockConn, settings)
			a.runNetworkBatch(ctx, lockConn)
		}
		if settings.SnapshotsEnabled {
			a.runSnapshotBatch(ctx, lockConn, settings)
		}
		if settings.BackupsEnabled {
			a.runBackupBatch(ctx, lockConn, settings)
		}
		a.maybeRunAutoChannel(ctx)
		a.maybeRunUsteerAutoTune(ctx)
		a.maybeSendDigest(ctx)
	})
}

// runDueTracking runs the usage and client polls (the tracking lane).
func (a *app) runDueTracking(ctx context.Context) {
	a.withMonitorLock(ctx, trackingAdvisoryLock, func(lockConn *pgx.Conn, settings monitoringSettings) {
		if settings.UsageTrackingEnabled {
			a.runUsageBatch(ctx, lockConn)
		} else {
			a.pruneUsage(ctx) // stored data still expires while collection is off
		}
		if settings.ClientTrackingEnabled {
			a.runClientBatch(ctx, lockConn, settings)
		} else {
			a.closeOpenStays(ctx)
		}
	})
}

// scheduledJobBusy says whether a change, restore, flash or other long job holds the
// device. Scheduled snapshots, backups and polls skip a busy device and try again on the
// next tick: a read taken inside a rollback window can store a state that is then undone
// and later shows as drift. A failed check counts as busy (skip, do not guess).
func (a *app) scheduledJobBusy(ctx context.Context, deviceID string) bool {
	qctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := a.db.Begin(qctx)
	if err != nil {
		return true
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	reason, err := deviceBusy(qctx, tx, deviceID)
	return err != nil || reason != ""
}

func (a *app) runMonitoringBatch(ctx context.Context, lockConn *pgx.Conn, settings monitoringSettings) {
	queryCtx, queryCancel := context.WithTimeout(ctx, 5*time.Second)
	ids, err := queryDeviceIDs(queryCtx, lockConn, `SELECT d.id::text
		FROM devices d
		JOIN device_credentials dc ON dc.device_id=d.id
		LEFT JOIN LATERAL (
			SELECT finished_at FROM monitoring_checks mc
			WHERE mc.device_id=d.id ORDER BY mc.finished_at DESC, mc.id DESC LIMIT 1
		) last_check ON TRUE
		WHERE last_check.finished_at IS NULL
		   OR last_check.finished_at <= NOW() - ($1 * INTERVAL '1 second')
		ORDER BY COALESCE(last_check.finished_at, TIMESTAMPTZ 'epoch'), d.created_at
		LIMIT $2`, settings.IntervalSeconds, monitorBatchLimit)
	queryCancel()
	if err != nil {
		log.Printf("monitoring schedule query failed")
		return
	}
	runBounded(ctx, ids, a.runPersistentCheck)
}

// queryDeviceIDs runs a query that returns one device ID per row, on a pool or a held connection.
func queryDeviceIDs(ctx context.Context, conn interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, sql string, args ...any) ([]string, error) {
	rows, err := conn.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// runBounded runs fn for each device on a small bounded worker pool, so one slow
// router does not delay every other router in the batch, without opening an
// unbounded number of SSH sessions.
func runBounded(ctx context.Context, ids []string, fn func(context.Context, string)) {
	if len(ids) == 0 {
		return
	}
	workers := monitoringWorkerCount(len(ids))
	jobs := make(chan string)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range jobs {
				if ctx.Err() != nil {
					continue
				}
				fn(ctx, id)
			}
		}()
	}
dispatch:
	for _, id := range ids {
		select {
		case <-ctx.Done():
			break dispatch
		case jobs <- id:
		}
	}
	close(jobs)
	wg.Wait()
}

func monitoringWorkerCount(batchSize int) int {
	if batchSize <= 0 {
		return 0
	}
	if batchSize < monitorWorkers {
		return batchSize
	}
	return monitorWorkers
}

func (a *app) runPersistentCheck(parent context.Context, deviceID string) {
	started := time.Now().UTC()
	ctx, cancel := context.WithTimeout(parent, monitorJobTimeout)
	defer cancel()

	var devName string
	_ = a.db.QueryRow(ctx, `SELECT name FROM devices WHERE id=$1`, deviceID).Scan(&devName)
	status, reason, inv, cfg := a.monitorDevice(ctx, deviceID)
	finished := time.Now().UTC()
	duration := finished.Sub(started).Milliseconds()
	ctx, cancelSave := saveContext(parent) // the check may have used up its own limit
	defer cancelSave()
	// A device that is busy with a flash, restore, package swap or watchcat change is expected
	// to drop. Mark that check as held so alerts ignore it (audit M5).
	held := monitorStatusBad(status) && a.scheduledJobBusy(ctx, deviceID)
	if held {
		reason = monitorHeldPrefix + reason
	}

	tx, err := a.db.Begin(ctx)
	if err != nil {
		log.Printf("monitoring result transaction could not start")
		return
	}
	defer tx.Rollback(ctx)
	statusChanged := false
	if status != "error" {
		statusChanged, err = bumpIfStatusChanges(ctx, tx, deviceID, status)
	}
	if err == nil && status != "error" {
		if status == "online" || status == "degraded" {
			_, err = tx.Exec(ctx, `UPDATE devices SET status=$1,last_seen_at=$2,updated_at=NOW() WHERE id=$3`,
				status, finished, deviceID)
		} else {
			_, err = tx.Exec(ctx, `UPDATE devices SET status=$1,updated_at=NOW() WHERE id=$2`, status, deviceID)
		}
	}
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO monitoring_checks(device_id,status,reason,started_at,finished_at,duration_ms)
			VALUES($1,$2,$3,$4,$5,$6)`, deviceID, status, reason, started, finished, duration)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		log.Printf("monitoring result persistence failed")
		return
	}
	if statusChanged {
		a.invalidateNetworkState()
	}
	if status == "online" || status == "degraded" {
		a.ingestFactsAs(ctx, ingestSourcePoll, deviceID, inv) // model and release: devices.model/firmware follow the stored facts
		stored := a.ingestOutsideChange(ctx, deviceID, cfg)
		a.storeConfigCheckState(ctx, deviceID, cfg, stored)
	}
	if status != "error" && !held {
		a.alertMonitoredStatus(ctx, deviceID, devName, status)
	}
}

// monitorDevice returns the device status, a short reason, any inventory it reported, and the
// outside-change read (docs/device-data.md S3) taken in the same SSH session.
func (a *app) monitorDevice(ctx context.Context, deviceID string) (string, string, deviceInventory, configCheck) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	switch {
	case err == nil:
	case errors.Is(err, errTargetNotFound), errors.Is(err, errTargetNotEnrolled):
		return "error", "device is not enrolled", deviceInventory{}, configCheck{}
	case errors.Is(err, errTargetNotPrivate):
		return "error", "device address is not an allowed private IP", deviceInventory{}, configCheck{}
	case errors.Is(err, errTargetKeyUnavailable):
		return "error", "server encryption key is unavailable", deviceInventory{}, configCheck{}
	case errors.Is(err, errTargetDecrypt):
		return "error", "stored credential could not be decrypted", deviceInventory{}, configCheck{}
	case errors.Is(err, errTargetBadCredential):
		return "error", "stored credential is invalid", deviceInventory{}, configCheck{}
	default:
		return "error", "could not load device credentials", deviceInventory{}, configCheck{}
	}

	session, err := openPooledDeviceSession(ctx, target, monitorCheckTimeout)
	var dialErr *sshDialError
	if errors.As(err, &dialErr) {
		// One dropped connection is not an outage: look again before saying so, and tell a
		// dead device from a broken SSH service by trying the web interface ports.
		select {
		case <-ctx.Done():
		case <-time.After(monitorRetryDelay):
			session, err = openDeviceSession(ctx, target, monitorCheckTimeout)
		}
		if errors.As(err, &dialErr) {
			if monitorWebAnswers(ctx, target.Address) {
				return "degraded", "SSH unreachable but the web interface answers", deviceInventory{}, configCheck{}
			}
			return "offline", "SSH port unreachable", deviceInventory{}, configCheck{}
		}
	}
	if signInRefused(err) {
		// The device answered but refused the sign-in (reset, key removed, new host key). That
		// is not an outage, and it is not a healthy device either.
		return "degraded", monitorSignInFailed, deviceInventory{}, configCheck{}
	}
	if err != nil {
		// A dropped or slow handshake proves nothing either way: keep the last status.
		return "error", "SSH handshake did not finish", deviceInventory{}, configCheck{}
	}
	defer session.Close()

	failures := 0
	results := make([]operationResult, 0, len(healthOperations))
	for _, op := range healthOperations {
		if ctx.Err() != nil {
			return "degraded", "health check timed out", inventoryFromResults(results), configCheck{}
		}
		result := session.run(op)
		if result.Status != "ok" {
			failures++
		}
		results = append(results, result)
	}
	inv := inventoryFromResults(results)
	// The LAN address rides the same session (C9). It is best effort: a missing br-lan is not a
	// health failure and its raw answer never reaches the health response.
	if res := session.run(bridgeMACOperation); res.Status == "ok" {
		inv.MAC = parseBridgeMAC(res.Output)
	}
	// Board layout and offload state ride the same session (S14, NO0); a failed read is not a health failure.
	if res := session.run(boardFactsOperation); res.Status == "ok" {
		l := parseBoardFacts(res.Output)
		inv.Layout = &l
	}
	if res := session.run(offloadDetectOperation); res.Status == "ok" {
		if off := parseOffloadDetect(res.Output); off.Known {
			inv.Offload = &off
		}
	}
	// Temperature and resource detail ride the same session so the device page has them without
	// a manual check. A failed read is not a health failure and keeps the earlier stored read.
	a.ingestHealthDetail(ctx, ingestSourcePoll, deviceID, collectHealthDetail(ctx, session))
	// With client tracking off nothing else looks at Wi-Fi, so this check does: the alert and
	// the repair must not depend on that setting.
	var tracking bool
	if err := a.db.QueryRow(ctx, `SELECT client_tracking_enabled FROM monitoring_settings`).Scan(&tracking); err == nil && !tracking {
		if _, output, ok := a.checkWifiOnAir(ctx, session, deviceID); ok {
			a.autoRepair(ctx, deviceID, output)
		}
	}
	cfg := a.readConfigCheck(ctx, session, deviceID)
	if failures > 0 {
		a.ledStatusTick(ctx, session, deviceID, "degraded", inv.Layout)
		return "degraded", strings.TrimSpace(strconv.Itoa(failures) + " read-only health command(s) failed"), inv, cfg
	}
	a.ledStatusTick(ctx, session, deviceID, "online", inv.Layout)
	return "online", "SSH and read-only health checks passed", inv, cfg
}

const (
	monitorHeldPrefix   = "held: "
	monitorSignInFailed = "SSH authentication or pinned host-key verification failed"
	monitorRetryDelay   = 4 * time.Second
	// monitorAlertMisses is how many checks in a row must be bad before an alert goes out.
	monitorAlertMisses = 2
)

// signInRefused reports that the device itself turned the stored identity down.
func signInRefused(err error) bool {
	return err != nil && (errors.Is(err, errHostKeyMismatch) || errors.Is(err, errKeyNotUsed) ||
		strings.Contains(err.Error(), "unable to authenticate"))
}

func monitorStatusBad(s string) bool { return s == "offline" || s == "degraded" }

// monitorWebAnswers says whether the device still answers on the LuCI ports. It separates a
// device that is down from one whose SSH service stopped.
func monitorWebAnswers(ctx context.Context, address string) bool {
	host := address
	if h, _, err := net.SplitHostPort(address); err == nil {
		host = h
	}
	for _, port := range []string{"80", "443"} {
		dctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		c, err := (&net.Dialer{}).DialContext(dctx, "tcp", net.JoinHostPort(host, port))
		cancel()
		if err == nil {
			_ = c.Close()
			return true
		}
	}
	return false
}

// alertMonitoredStatus alerts from the stored checks, not from one reading. Down: the latest
// two counted checks are bad and the one before was not. Recovered: the latest check is good
// and the two before were bad, so a recovery never follows a blip that sent no alert. Checks
// taken during planned work are marked held and left out.
func (a *app) alertMonitoredStatus(ctx context.Context, deviceID, name, status string) {
	qctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	rows, err := a.db.Query(qctx, `SELECT status FROM monitoring_checks
		WHERE device_id=$1 AND status <> 'error' AND reason NOT LIKE $2
		ORDER BY finished_at DESC, id DESC LIMIT 3`, deviceID, monitorHeldPrefix+"%")
	if err != nil {
		cancel()
		return
	}
	var hist []string
	for rows.Next() {
		var s string
		if rows.Scan(&s) == nil {
			hist = append(hist, s)
		}
	}
	rows.Close()
	cancel()
	prev, ok := monitorAlertDecision(hist)
	if !ok {
		return
	}
	a.alertDeviceStatus(ctx, deviceID, name, prev, hist[0])
}

// monitorAlertDecision returns the status to report as "was" and whether an alert is due.
// hist is newest first, at most 3 entries.
func monitorAlertDecision(hist []string) (string, bool) {
	if len(hist) == 0 {
		return "", false
	}
	bad := func(i int) bool { return i < len(hist) && monitorStatusBad(hist[i]) }
	switch {
	case bad(0) && bad(1) && !bad(2) && len(hist) >= monitorAlertMisses:
		prev := "online"
		if len(hist) > 2 {
			prev = hist[2]
		}
		return prev, true
	case !bad(0) && bad(1) && bad(2):
		return hist[1], true
	}
	return "", false
}

// monitorJobTimeout bounds one device's scheduled check. A var so tests can shorten it.
var monitorJobTimeout = 2*monitorCheckTimeout + monitorRetryDelay + 3*time.Second

// saveTimeout bounds storing what a background job read from a device.
const saveTimeout = 10 * time.Second

// saveContext is for storing a background job's result. A slow device can use up the job's own
// time limit, and the result must still be stored. Server shutdown still cancels it.
func saveContext(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, saveTimeout)
}

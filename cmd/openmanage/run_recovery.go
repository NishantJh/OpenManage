package main

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// recoverInterruptedRuns settles every run a restart or crash left in flight. No background
// worker survives a restart, so any run still marked applying, undoing, running or preparing
// is dead. A device that was mid-change has already been put back by its own rollback timer.
// It runs once at start-up, before any list handler can read the tables, so a stuck row never
// blocks a restore, a firmware flash or a device delete. List handlers never write.
func (a *app) recoverInterruptedRuns(ctx context.Context) {
	sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	steps := []struct {
		name string
		sql  string
	}{
		// VLAN runs. The detail text depends on whether an apply or an undo was running.
		{"vlan router applies", `UPDATE vlan_apply_runs SET status='failed',
			detail=CASE WHEN status='undoing' THEN 'interrupted; the applied change may still be live and its rollback timer only restored the undo attempt'
				ELSE 'interrupted; the router rollback timer restored the old configuration' END,
			finished_at=NOW() WHERE status IN ('applying','undoing')`},
		{"vlan AP applies", `UPDATE vlan_ap_apply_runs SET status='failed',
			detail=CASE WHEN status='undoing' THEN 'interrupted; the applied AP change may still be live'
				ELSE 'interrupted; the access point rollback timer restored the old configuration' END,
			finished_at=NOW() WHERE status IN ('applying','undoing')`},
		{"vlan SSID runs", `UPDATE vlan_ssid_runs SET status='failed',
			detail=CASE WHEN status='undoing' THEN 'interrupted; the applied SSID may still be live'
				ELSE 'interrupted; the access point rollback timer may have restored the old configuration' END,
			secret_ciphertext=NULL, finished_at=NOW() WHERE status IN ('applying','undoing')`},
		{"vlan path tests", `UPDATE vlan_path_tests SET status='failed',
			detail='interrupted; the device rollback timers restored the old configuration',
			finished_at=NOW() WHERE status='running'`},
		{"vlan phase 2 runs", `UPDATE vlan2_runs SET status='failed',
			detail=CASE WHEN status='undoing' THEN 'interrupted; the applied change may still be live'
				ELSE 'interrupted; the device rollback timer restored the old configuration' END,
			secret_ciphertext=NULL, finished_at=NOW() WHERE status IN ('applying','undoing')`},
		{"guest network runs", `UPDATE guest_network_runs SET status='failed',
			detail='interrupted by a server restart', finished_at=NOW()
			WHERE status IN ('previewing','applying')`},
		{"direct device operations", `DELETE FROM device_direct_ops`},
		// Fleet and Wi-Fi runs.
		{"shared Wi-Fi runs", `UPDATE shared_wifi_runs SET status='failed', detail='interrupted by a server restart', finished_at=NOW()
			WHERE status IN ('previewing','applying')`},
		{"template runs", `UPDATE template_runs SET status='failed', detail='interrupted by a server restart', finished_at=NOW()
			WHERE status='applying'`},
		{"shared settings runs", `UPDATE shared_settings_runs SET status='failed',finished_at=NOW(),
			detail=CASE WHEN status='applying' THEN 'interrupted while applying; check each device'
				ELSE 'interrupted while preparing; preview again' END
			WHERE status IN ('previewing','preparing','applying')`},
		{"roaming profile runs", `UPDATE roaming_profile_runs SET status='failed',finished_at=NOW(),
			detail=CASE WHEN status='applying' THEN 'interrupted while applying; check each access point'
				ELSE 'interrupted while preparing; preview again' END
			WHERE status IN ('previewing','preparing','applying')`},
		{"Wi-Fi optimize runs", `UPDATE wifi_optimize_runs SET status='failed',finished_at=NOW(),
			detail=CASE WHEN status='previewing' THEN 'interrupted while preparing; preview again'
				ELSE 'interrupted while applying; check each access point' END
			WHERE status IN ('previewing','applying','undoing')`},
		// Per-device changes.
		{"configuration changes", `UPDATE config_changes SET status='failed', finished_at=NOW(),
			detail='interrupted by a server restart; check the device' WHERE status='applying'`},
		{"passphrase changes", `UPDATE wifi_secret_changes SET status='failed', finished_at=NOW(),
			detail='interrupted by a server restart; check the device',
			new_ciphertext=NULL, old_ciphertext=NULL WHERE status='applying'`},
		{"setup runs", `UPDATE setup_runs SET status='failed',finished_at=NOW(),
			detail='interrupted by a server restart; check the device' WHERE status='applying'`},
		{"backup restores", `UPDATE device_restores SET status='interrupted', finished_at=NOW(),
			detail='the server stopped before this restore finished' WHERE status='running'`},
		{"automatic address rules", `UPDATE ipam_auto_changes SET status='failed', updated_at=NOW(),
			detail='interrupted while applying; check the reservations on the router, then re-enable if needed' WHERE status='applying'`},
		{"automatic address rules (undo)", `UPDATE ipam_auto_changes SET status='applied', updated_at=NOW(),
			detail='an undo was interrupted; try it again' WHERE status='undoing'`},
		{"address plan rules", `UPDATE ipam_plan_auto_changes SET status='failed', updated_at=NOW(),
			detail='interrupted while applying; check the reservation on the router, then remove this row to retry' WHERE status='applying'`},
	}
	for _, step := range steps {
		tag, err := a.db.Exec(sctx, step.sql)
		if err != nil {
			log.Printf("startup recovery: %s could not be settled: %v", step.name, err)
			continue
		}
		if n := tag.RowsAffected(); n > 0 {
			log.Printf("startup recovery: %d interrupted %s ended", n, step.name)
		}
	}
	a.expireStalePreviews(sctx)
}

// expireStalePreviews ends previews nobody applied and wipes the sealed passphrase working
// copy kept with an SSID preview. It never touches a run that is applying.
func (a *app) expireStalePreviews(ctx context.Context) {
	if _, err := a.db.Exec(ctx, `UPDATE vlan_ssid_runs SET status='expired', detail='preview expired before it was applied',
		secret_ciphertext=NULL, finished_at=NOW() WHERE status='previewed' AND expires_at < NOW()`); err != nil {
		log.Printf("preview clean-up: SSID previews could not be expired: %v", err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE wifi_secret_changes SET status='expired', finished_at=NOW(), new_ciphertext=NULL, old_ciphertext=NULL
		WHERE status='previewed' AND created_at < NOW() - ($1 * INTERVAL '1 second')`, int(changePreviewTTL.Seconds())); err != nil {
		log.Printf("preview clean-up: passphrase previews could not be expired: %v", err)
	}
	a.pruneExpiredFirstContactRuns(ctx)
}

// previewCleanupLoop expires old previews and runs that can no longer finish, once a minute,
// so that GET handlers never have to write.
func (a *app) previewCleanupLoop(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.expireStalePreviews(ctx)
			for name, reap := range map[string]func(context.Context, runResultExec) error{
				"roaming runs":  func(c context.Context, q runResultExec) error { return reapRoamingRuns(c, q) },
				"shared runs":   func(c context.Context, q runResultExec) error { return reapSharedRuns(c, q) },
				"optimize runs": func(c context.Context, q runResultExec) error { return reapWifiOptimizeRuns(c, q) },
			} {
				if err := reap(ctx, a.db); err != nil {
					log.Printf("clean-up: %s could not be settled: %v", name, err)
				}
			}
		}
	}
}

// runResultExec is what both a transaction and the pool offer for plain statements.
type runResultExec interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// errRunNotActive means another path already settled the run, so the finish has nothing to
// record and must not add an audit event for work it did not end.
var errRunNotActive = errors.New("run is no longer active")

// finishRun saves a run's final status and its audit event in one transaction. If the audit
// insert fails, PostgreSQL aborts the transaction and the commit fails, which used to leave the
// run "applying" for good. In that case the status update is retried alone, without the audit
// row, and the failure is logged.
func (a *app) finishRun(ctx context.Context, what string, update func(context.Context, runResultExec) error, audit func(context.Context, pgx.Tx) error) {
	tx, err := a.db.Begin(ctx)
	if err == nil {
		err = update(ctx, tx)
		if err == nil {
			err = audit(ctx, tx)
		}
		if err == nil {
			err = tx.Commit(ctx)
		}
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}
	if errors.Is(err, errRunNotActive) {
		return
	}
	if err == nil {
		return
	}
	log.Printf("%s: could not record result with its audit event (%v); saving the status alone", what, err)
	if err := update(ctx, a.db); err != nil {
		log.Printf("%s: could not save result: %v", what, err)
	}
}

// commitRunFinish commits the transaction that ends a background run. A failed commit leaves
// the run looking busy, so it is logged instead of dropped; the interrupted-run cleanup then
// picks the run up.
func commitRunFinish(ctx context.Context, tx pgx.Tx, what string) {
	if err := tx.Commit(ctx); err != nil {
		log.Printf("%s: could not save the finished run", what)
	}
}

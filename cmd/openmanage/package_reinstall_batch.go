package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// One-click reinstall (docs/firmware-upgrades.md, "Reinstalling everything that is missing").
// An administrator asks for it from the app, after a flash, by typing the device name and
// acknowledging that install scripts run as root. The server then installs the confirmed
// sources that fit, one at a time through the ordinary install job, and stops at the first
// failure. Nothing here runs on its own: a flash never starts a batch.
//
// The list of sources is fixed from the server's own candidate lookup when the request is
// made; the request carries no package or source names. Each step re-checks the source and
// the device exactly as a single install does.

const (
	reinstallBatchMax     = 20
	reinstallBatchListMax = 5
	reinstallBatchBodyMax = 512
	// Every step may take the full install timeout, plus time to record each result.
	reinstallBatchTimeout = reinstallBatchMax * (packageJobTimeout + time.Minute)
)

type packageReinstallBatch struct {
	ID         int64      `json:"id"`
	DeviceID   string     `json:"device_id"`
	SourceIDs  []int64    `json:"source_ids"`
	Completed  int        `json:"completed"`
	Status     string     `json:"status"`
	Detail     string     `json:"detail"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

const packageReinstallBatchColumns = `id, device_id::text, source_ids, completed, status, detail, created_at, finished_at`

func scanPackageReinstallBatch(row pgx.Row, b *packageReinstallBatch) error {
	var ids []byte
	if err := row.Scan(&b.ID, &b.DeviceID, &ids, &b.Completed, &b.Status, &b.Detail, &b.CreatedAt, &b.FinishedAt); err != nil {
		return err
	}
	b.SourceIDs = []int64{}
	return json.Unmarshal(ids, &b.SourceIDs)
}

type packageReinstallBatchRequest struct {
	// SourceIDs is the list the administrator was shown. The server works out its own list
	// and refuses the request if they differ; the client never chooses what is installed.
	SourceIDs          []int64 `json:"source_ids"`
	ConfirmName        string  `json:"confirm_name"`
	AcknowledgeScripts bool    `json:"acknowledge_scripts"`
}

// newestReinstallCandidates is the candidate lookup behind GET package-reinstalls: what the
// newest finished upgrade left missing, matched against the newest inventory.
func (a *app) newestReinstallCandidates(ctx context.Context, deviceID string) ([]reinstallCandidate, int, string) {
	var id int64
	err := a.db.QueryRow(ctx, `SELECT id FROM firmware_upgrades WHERE device_id=$1
		AND status IN ('done','done_with_warnings','needs_attention') ORDER BY created_at DESC, id DESC LIMIT 1`, deviceID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return []reinstallCandidate{}, http.StatusOK, ""
	}
	if err != nil {
		return nil, http.StatusInternalServerError, "could not load the upgrade"
	}
	rec, err := a.loadUpgradeRecord(ctx, id)
	if err != nil {
		return nil, http.StatusInternalServerError, "could not load the upgrade"
	}
	var inv firmwareInventory
	err = scanFirmwareInventory(a.db.QueryRow(ctx, `SELECT `+firmwareInventoryColumns+`
		FROM firmware_inventories WHERE device_id=$1 ORDER BY captured_at DESC, id DESC LIMIT 1`, deviceID), &inv)
	if err != nil {
		return nil, http.StatusConflict, "read the device's firmware inventory first"
	}
	candidates, err := a.reinstallCandidatesWithDesired(ctx, rec.Plan.Unavailable, rec.Plan.DesiredSources, inv.Manifest)
	if err != nil {
		return nil, http.StatusInternalServerError, "could not look up package sources"
	}
	return candidates, http.StatusOK, ""
}

func sameSourceIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// startPackageReinstallBatch claims the device and starts the batch. It returns at once.
func (a *app) startPackageReinstallBatch(w http.ResponseWriter, r *http.Request) {
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !requireOperationRoles(w, r, packageInstallOperations) {
		return
	}
	var in packageReinstallBatchRequest
	if err := decodeJSONBody(w, r, reinstallBatchBodyMax, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid reinstall request")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)

	candidates, status, msg := a.newestReinstallCandidates(r.Context(), deviceID)
	if msg != "" {
		writeError(w, status, msg)
		return
	}
	sourceIDs := []int64{}
	for _, c := range candidates {
		if c.SourceID != nil {
			sourceIDs = append(sourceIDs, *c.SourceID)
		}
	}
	if len(sourceIDs) == 0 {
		writeError(w, http.StatusConflict, "no missing package has a confirmed source that fits this device")
		return
	}
	if !sameSourceIDs(in.SourceIDs, sourceIDs) {
		writeError(w, http.StatusConflict, "the list of packages changed since you opened this; reload it and confirm again")
		return
	}
	if len(sourceIDs) > reinstallBatchMax {
		writeError(w, http.StatusConflict, "too many packages to reinstall in one go; install them one at a time")
		return
	}

	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the reinstall")
		return
	}
	defer tx.Rollback(r.Context())
	var deviceName string
	err = tx.QueryRow(r.Context(), `SELECT name FROM devices WHERE id=$1 FOR NO KEY UPDATE`, deviceID).Scan(&deviceName)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the reinstall")
		return
	}
	if in.ConfirmName != deviceName {
		writeError(w, http.StatusBadRequest, "type the device name exactly to confirm the reinstall")
		return
	}
	if !in.AcknowledgeScripts {
		writeError(w, http.StatusBadRequest, "acknowledge that the packages' install scripts run as root on the device")
		return
	}
	var busy string
	err = tx.QueryRow(r.Context(), `SELECT `+packageStepBusySQL(true), deviceID).Scan(&busy)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the reinstall")
		return
	}
	if busy != "" {
		writeError(w, http.StatusConflict, busy)
		return
	}
	encoded, _ := json.Marshal(sourceIDs)
	var batch packageReinstallBatch
	err = scanPackageReinstallBatch(tx.QueryRow(r.Context(), `INSERT INTO package_reinstall_batches (device_id, source_ids, created_by)
		VALUES ($1,$2,$3) RETURNING `+packageReinstallBatchColumns, deviceID, encoded, user.ID), &batch)
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, user.ID, "device.package_reinstall_batch", "device", deviceID,
			map[string]any{"batch_id": batch.ID, "source_ids": sourceIDs})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the reinstall")
		return
	}
	go a.runPackageReinstallBatch(batch.ID, user.ID)
	writeJSON(w, http.StatusAccepted, batch)
}

// packageStepBusySQL is the reason the device cannot take a package install now, or ”. A
// batch's own steps pass withBatch=false: the batch itself is running, which blocks other
// jobs, but must not block its own next step.
func packageStepBusySQL(withBatch bool) string {
	other := `EXISTS(SELECT 1 FROM package_installs WHERE device_id=$1 AND status='running')
		OR EXISTS(SELECT 1 FROM package_removals WHERE device_id=$1 AND status='running')
		OR EXISTS(SELECT 1 FROM wifi_package_upgrades WHERE device_id=$1 AND status='running')`
	if withBatch {
		other += `
		OR EXISTS(SELECT 1 FROM package_reinstall_batches WHERE device_id=$1 AND status='running')`
	}
	return `CASE
		WHEN EXISTS(SELECT 1 FROM device_restores WHERE device_id=$1 AND status='running') THEN 'a backup restore is running on this device'
		WHEN EXISTS(SELECT 1 FROM config_changes WHERE device_id=$1 AND status='applying') THEN 'a configuration change is being applied to this device'
		WHEN EXISTS(SELECT 1 FROM wifi_secret_changes WHERE device_id=$1 AND status='applying') THEN '` + wifiSecretBusyMessage + `'
		WHEN EXISTS(SELECT 1 FROM firmware_upgrades WHERE device_id=$1 AND status IN ('preparing','ready','flashing','verifying')) THEN 'a firmware upgrade is open on this device; cancel or finish it first'
		WHEN ` + other + ` THEN 'a package operation is already running on this device'
		ELSE '' END`
}

// finishPackageReinstallBatch ends the batch. A running batch blocks the device's other jobs,
// so a failed update is retried for a while rather than left for the next restart.
func (a *app) finishPackageReinstallBatch(id int64, status, detail string) {
	for attempt := 0; attempt < 5; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		_, err := a.db.Exec(ctx, `UPDATE package_reinstall_batches SET status=$2, detail=$3, finished_at=NOW()
			WHERE id=$1 AND status='running'`, id, status, cleanPackageText(detail, packageDetailLimit))
		cancel()
		if err == nil {
			return
		}
		log.Printf("package reinstall batch %d: could not record the result; retrying", id)
		time.Sleep(time.Duration(attempt+1) * 3 * time.Second)
	}
	log.Printf("package reinstall batch %d: gave up recording the result; a restart ends it", id)
}

// startBatchStep records the next install of a batch, re-checking the device and the
// source. It returns the install id, or a reason the batch must stop.
func (a *app) startBatchStep(ctx context.Context, batchID int64, deviceID string, sourceID int64, userID string) (int64, string) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return 0, "could not record the next install"
	}
	defer tx.Rollback(ctx)
	var lockedID string
	err = tx.QueryRow(ctx, `SELECT id::text FROM devices WHERE id=$1 FOR NO KEY UPDATE`, deviceID).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "the device was removed"
	}
	if err != nil {
		return 0, "could not lock the device"
	}
	var name, version, hash string
	err = tx.QueryRow(ctx, `SELECT name, version, sha256 FROM package_sources WHERE id=$1 AND status='confirmed'`, sourceID).Scan(&name, &version, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Sprintf("package source %d is no longer confirmed", sourceID)
	}
	if err != nil {
		return 0, "could not look up the next package source"
	}
	var busy string
	if err = tx.QueryRow(ctx, `SELECT `+packageStepBusySQL(false), deviceID).Scan(&busy); err != nil {
		return 0, "could not check the device"
	}
	if busy != "" {
		return 0, busy
	}
	job, err := insertPackageInstall(ctx, tx, deviceID, sourceID, name, version, hash, userID, &batchID)
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return 0, "could not record the next install"
	}
	return job.ID, ""
}

func (a *app) runPackageReinstallBatch(id int64, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), reinstallBatchTimeout)
	defer cancel()
	var batch packageReinstallBatch
	if err := scanPackageReinstallBatch(a.db.QueryRow(ctx, `SELECT `+packageReinstallBatchColumns+` FROM package_reinstall_batches WHERE id=$1`, id), &batch); err != nil {
		a.finishPackageReinstallBatch(id, "stopped", "could not load the reinstall")
		return
	}
	for i, sourceID := range batch.SourceIDs {
		installID, why := a.startBatchStep(ctx, id, batch.DeviceID, sourceID, userID)
		if why != "" {
			a.finishPackageReinstallBatch(id, "stopped", fmt.Sprintf("stopped after %d of %d: %s", i, len(batch.SourceIDs), why))
			return
		}
		if a.installStep != nil {
			a.installStep(installID)
		} else {
			a.runPackageInstall(installID)
		}
		var status, name, detail string
		if err := a.db.QueryRow(ctx, `SELECT status, name, detail FROM package_installs WHERE id=$1`, installID).Scan(&status, &name, &detail); err != nil || status != "done" {
			if name == "" {
				name = fmt.Sprintf("source %d", sourceID)
			}
			a.finishPackageReinstallBatch(id, "stopped", fmt.Sprintf("stopped after %d of %d: installing %s failed. %s", i, len(batch.SourceIDs), name, detail))
			return
		}
		if _, err := a.db.Exec(ctx, `UPDATE package_reinstall_batches SET completed=$2 WHERE id=$1`, id, i+1); err != nil {
			log.Printf("package reinstall batch %d: could not record progress", id)
		}
	}
	a.finishPackageReinstallBatch(id, "done", fmt.Sprintf("all %d packages were reinstalled", len(batch.SourceIDs)))
}

func (a *app) listPackageReinstallBatches(w http.ResponseWriter, r *http.Request) {
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !requireAnyRole(w, r, "admin", "operator") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+packageReinstallBatchColumns+` FROM package_reinstall_batches WHERE device_id=$1
		ORDER BY created_at DESC, id DESC LIMIT $2`, deviceID, reinstallBatchListMax)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list reinstalls")
		return
	}
	defer rows.Close()
	out := []packageReinstallBatch{}
	for rows.Next() {
		var b packageReinstallBatch
		if err := scanPackageReinstallBatch(rows, &b); err != nil {
			writeError(w, http.StatusInternalServerError, "could not list reinstalls")
			return
		}
		out = append(out, b)
	}
	writeJSON(w, http.StatusOK, out)
}

// recoverPackageReinstallBatches ends batches left running by a server restart. The
// interrupted install is ended by recoverPackageInstalls; the batch does not carry on.
func (a *app) recoverPackageReinstallBatches(ctx context.Context, startedAt time.Time) error {
	_, err := a.db.Exec(ctx, `UPDATE package_reinstall_batches SET status='stopped',
		detail='the server restarted during this reinstall; check which packages are installed and start it again if needed',
		finished_at=NOW() WHERE status='running' AND created_at < $1`, startedAt)
	return err
}

func (a *app) recoverPackageReinstallBatchesAtStartup(ctx context.Context) {
	startedAt := time.Now()
	for attempt := 0; attempt < 20; attempt++ {
		if err := a.recoverPackageReinstallBatches(ctx, startedAt); err == nil {
			return
		}
		log.Printf("package reinstall batches: could not look for interrupted batches; retrying")
		select {
		case <-time.After(30 * time.Second):
		case <-ctx.Done():
			return
		}
	}
}
